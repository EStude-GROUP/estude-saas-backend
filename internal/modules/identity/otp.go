package identity

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/platform/mailer"
	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/EStude-IUH/estude-backend/internal/platform/security"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Challenge struct {
	ID                                    uuid.UUID
	UserID                                *uuid.UUID
	Portal, Purpose, ScopeHash            string
	Email, CodeHash, PasswordHashSnapshot *string
	Attempts, SendCount                   int
	WindowStartedAt, SentAt, ExpiresAt    time.Time
	ConsumedAt                            *time.Time
}

func (Challenge) TableName() string { return "auth_otp_challenges" }

type OTPRequested struct {
	ChallengeID uuid.UUID `json:"challengeId"`
	ExpiresIn   int       `json:"expiresIn"`
	RetryAfter  int       `json:"retryAfter"`
}

func (s *Service) mac(parts ...string) string {
	h := hmac.New(sha256.New, []byte(s.OTPSecret))
	for _, p := range parts {
		fmt.Fprintf(h, "%d:%s", len(p), p)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Unknown accounts receive the same challenge, limits and expiry response. Only
// an eligible account creates an encrypted mail intent in this transaction.
func (s *Service) RequestOTP(ctx context.Context, t tenancy.Tenant, portal, account, email string, p *Principal) (OTPRequested, error) {
	var result OTPRequested
	if portal == "admin" {
		return result, ErrAdminPasswordReset
	}
	if PortalRole(portal) == "" || len(account) > 50 {
		return result, ErrInvalid
	}
	if p == nil && !accountPattern.MatchString(strings.ToLower(strings.TrimSpace(account))) {
		return result, ErrInvalid
	}
	if s.Mail == nil || s.Mail.Sender == nil || len(s.OTPSecret) < 32 {
		return result, ErrMailUnavailable
	}
	purpose := "RESET_PASSWORD"
	scope := strings.ToLower(strings.TrimSpace(account))
	if p != nil {
		if !createRole(p.User.Role) || PortalRole(portal) != p.User.Role {
			return result, ErrForbidden
		}
		var valid bool
		email, valid = normalizedEmail(email)
		if !valid {
			return result, ErrInvalid
		}
		purpose = "FIRST_LOGIN"
		scope = p.User.ID.String()
	}
	scopeHash := s.mac(t.ID.String(), portal, purpose, scope)
	var denied error
	err := s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		if err := identityLock(tx); err != nil {
			return err
		}
		var user User
		eligible := false
		if p != nil {
			actor, err := liveActorSetup(tx, *p, "", true)
			if err != nil {
				return err
			}
			user = actor.User
			if !user.RequiresFirstLoginSetup {
				return ErrForbidden
			}
			eligible = true
		} else {
			err := tx.Where("account_name=? AND role=? AND status IN ('ACTIVE','PENDING') AND deleted_at IS NULL", scope, PortalRole(portal)).Take(&user).Error
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			if err == nil && user.Email != nil {
				var valid bool
				email, valid = normalizedEmail(*user.Email)
				eligible = valid
			}
		}
		now := time.Now().UTC()
		var c Challenge
		err := tx.Where("scope_hash=?", scopeHash).Take(&c).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if err == nil {
			if now.Sub(c.SentAt) < time.Minute || now.Sub(c.WindowStartedAt) < 15*time.Minute && c.SendCount >= 5 {
				denied = ErrOTPThrottled
				return nil
			}
			if now.Sub(c.WindowStartedAt) >= 15*time.Minute {
				c.SendCount = 0
				c.WindowStartedAt = now
			}
		} else {
			c = Challenge{ID: uuid.New(), ScopeHash: scopeHash, Portal: portal, Purpose: purpose, WindowStartedAt: now}
		}
		// The ID is opaque and remains stable within this account/purpose scope;
		// every send replaces the keyed code hash and invalidates the old code.
		c.SentAt = now
		c.ExpiresAt = now.Add(10 * time.Minute)
		c.Attempts = 0
		c.ConsumedAt = nil
		c.SendCount++
		c.UserID = nil
		c.Email = nil
		c.CodeHash = nil
		c.PasswordHashSnapshot = nil
		// Exercise the same quota path for known and unknown accounts. Reusing
		// the mail idempotency key lets EnqueueTx adopt this reservation.
		mailKey := "otp:" + uuid.NewString()
		reservation, err := saas.Reserve(tx, "email_messages", 1, "mail:"+mailKey)
		if err != nil {
			return err
		}
		if eligible {
			n, err := rand.Int(rand.Reader, big.NewInt(1000000))
			if err != nil {
				return err
			}
			code := fmt.Sprintf("%06d", n.Int64())
			digest := s.mac(t.ID.String(), c.ID.String(), portal, purpose, code)
			c.UserID = &user.ID
			c.Email = &email
			c.CodeHash = &digest
			c.PasswordHashSnapshot = &user.PasswordHash
			_, err = s.Mail.EnqueueTx(tx, t, mailer.Input{Recipient: email, Template: "otp", Variables: map[string]string{"code": code}, IdempotencyKey: mailKey, ExpiresAt: c.ExpiresAt})
			if err != nil {
				return err
			}
		} else if err := saas.Settle(tx, reservation, false); err != nil {
			return err
		}
		if err := tx.Save(&c).Error; err != nil {
			return err
		}
		result = OTPRequested{ChallengeID: c.ID, ExpiresIn: 600, RetryAfter: 60}
		return nil
	})
	if err == nil {
		err = denied
	}
	return result, err
}

type ConfirmOTPInput struct {
	ChallengeID        uuid.UUID `json:"challengeId"`
	Code               string    `json:"code"`
	NewPassword        string    `json:"newPassword"`
	ConfirmNewPassword string    `json:"confirmNewPassword"`
	Email              string    `json:"email,omitempty"`
}

func (s *Service) ConfirmOTP(ctx context.Context, t tenancy.Tenant, portal string, in ConfirmOTPInput, p *Principal) error {
	if portal == "admin" {
		return ErrAdminPasswordReset
	}
	if PortalRole(portal) == "" || in.ChallengeID == uuid.Nil || len(in.Code) != 6 || in.NewPassword != in.ConfirmNewPassword || !security.ValidPassword(in.NewPassword) {
		return ErrInvalid
	}
	for _, r := range in.Code {
		if r < '0' || r > '9' {
			return ErrInvalid
		}
	}
	if len(s.OTPSecret) < 32 {
		return ErrMailUnavailable
	}
	hash, err := security.HashPassword(in.NewPassword)
	if err != nil {
		return err
	}
	purpose := "RESET_PASSWORD"
	email := ""
	if p != nil {
		var valid bool
		email, valid = normalizedEmail(in.Email)
		if !valid || !createRole(p.User.Role) || PortalRole(portal) != p.User.Role {
			return ErrInvalid
		}
		purpose = "FIRST_LOGIN"
	}
	denied := false
	err = s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		if err := identityLock(tx); err != nil {
			return err
		}
		if p != nil {
			actor, err := liveActorSetup(tx, *p, "", true)
			if err != nil {
				return err
			}
			if !actor.User.RequiresFirstLoginSetup {
				return ErrForbidden
			}
		}
		var c Challenge
		if err := tx.Where("id=? AND portal=? AND purpose=?", in.ChallengeID, portal, purpose).Take(&c).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				denied = true
				return nil
			}
			return err
		}
		if c.ConsumedAt != nil || !c.ExpiresAt.After(time.Now()) || c.Attempts >= 5 || p != nil && (c.UserID == nil || *c.UserID != p.User.ID) {
			denied = true
			return nil
		}
		// Commit incorrect attempts. Returning a domain error from this callback
		// would roll back the counter and allow unlimited guesses.
		if err := tx.Model(&c).Update("attempts", c.Attempts+1).Error; err != nil {
			return err
		}
		actual := s.mac(t.ID.String(), c.ID.String(), portal, purpose, in.Code)
		if c.CodeHash == nil || subtle.ConstantTimeCompare([]byte(*c.CodeHash), []byte(actual)) != 1 || c.UserID == nil || c.Email == nil || c.PasswordHashSnapshot == nil {
			denied = true
			return nil
		}
		var u User
		if err := tx.Where("id=? AND role=? AND status IN ('ACTIVE','PENDING') AND deleted_at IS NULL", *c.UserID, PortalRole(portal)).Take(&u).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				denied = true
				return nil
			}
			return err
		}
		valid := u.PasswordHash == *c.PasswordHashSnapshot
		if purpose == "FIRST_LOGIN" {
			valid = valid && u.Status == "ACTIVE" && u.RequiresFirstLoginSetup && email == *c.Email
		} else {
			valid = valid && u.Email != nil && *u.Email == *c.Email
		}
		if !valid || security.VerifyPassword(u.PasswordHash, in.NewPassword) {
			denied = true
			return nil
		}
		now := time.Now().UTC()
		changes := map[string]any{"password_hash": hash, "updated_at": now, "email_verified_at": now, "password_reset_required": false}
		if purpose == "FIRST_LOGIN" {
			changes["email"] = email
			changes["must_change_password"] = false
			changes["first_login_completed_at"] = now
		}
		if err := tx.Model(&u).Updates(changes).Error; err != nil {
			return err
		}
		if err := tx.Model(&c).Updates(map[string]any{"consumed_at": now, "code_hash": nil, "password_hash_snapshot": nil}).Error; err != nil {
			return err
		}
		if err := revokeAll(tx, u.ID); err != nil {
			return err
		}
		return audit(tx, u.ID, u.ID, purpose+"_COMPLETED")
	})
	if err == nil && denied {
		return ErrOTP
	}
	return err
}

func Cleanup(tx *gorm.DB) error {
	// Serialize against authorization and creation of new session references.
	if err := identityLock(tx); err != nil {
		return err
	}
	// Bounded batches; scheduler retries are safe. No unexpired replay evidence
	// or current OTP challenge is discarded.
	for _, sql := range []string{
		`DELETE FROM retired_refresh_tokens WHERE token_hash IN (SELECT token_hash FROM retired_refresh_tokens WHERE expires_at<now() LIMIT 500)`,
		// Background jobs retain their originating session for authorization and
		// provenance. An expired referenced session must not block maintenance;
		// keeping its row never makes it valid for authentication again.
		`DELETE FROM refresh_sessions WHERE id IN (
          SELECT s.id FROM refresh_sessions s WHERE s.expires_at<now()
          AND NOT EXISTS(SELECT 1 FROM exam_class_analyses a WHERE a.session_id=s.id)
          AND NOT EXISTS(SELECT 1 FROM study_generation_jobs j WHERE j.session_id=s.id)
          AND NOT EXISTS(SELECT 1 FROM ai_question_jobs j WHERE j.session_id=s.id)
          LIMIT 500
        )`,
		`DELETE FROM auth_otp_challenges WHERE id IN (SELECT id FROM auth_otp_challenges WHERE expires_at<now()-interval '15 minutes' AND sent_at<now()-interval '15 minutes' LIMIT 500)`,
	} {
		if err := tx.Exec(sql).Error; err != nil {
			return err
		}
	}
	return nil
}
