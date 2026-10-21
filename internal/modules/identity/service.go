package identity

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/platform/config"
	"github.com/EStude-IUH/estude-backend/internal/platform/mailer"
	"github.com/EStude-IUH/estude-backend/internal/platform/security"
	"github.com/EStude-IUH/estude-backend/internal/platform/storage"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// DummyHash keeps unknown-account login on the Argon2 verification path.
const dummyHash = "$argon2id$v=19$m=65536,t=3,p=1$MDEyMzQ1Njc4OWFiY2RlZg$A7YdlOgBKtFmMvq/Y6wH/O16zY9/u8gLT8LF0LZ3/gM"

type Service struct {
	Store           *tenancy.Store
	Tokens          security.Tokens
	Config          config.Config
	Mail            *mailer.Service
	Storage         *storage.Service
	OTPSecret       string
	ClassProjection func(*gorm.DB, ...*User) error
}

func (s *Service) Login(ctx context.Context, tenant tenancy.Tenant, portal, account, password, userAgent, ip string) (LoginResult, error) {
	var result LoginResult
	if PortalRole(portal) == "" || len(password) > 128 || len(account) > 50 {
		return result, ErrCredentials
	}
	account = strings.ToLower(strings.TrimSpace(account))
	err := s.Store.Within(ctx, tenant, func(tx *gorm.DB) error {
		if err := identityReadLock(tx); err != nil {
			return err
		}
		var user User
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("account_name = ? AND deleted_at IS NULL", account).Take(&user).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			security.VerifyPassword(dummyHash, password)
			return ErrCredentials
		}
		if err != nil {
			return err
		}
		if !security.VerifyPassword(user.PasswordHash, password) || user.Status != "ACTIVE" || user.Role != PortalRole(portal) {
			return ErrCredentials
		}
		refresh, err := security.RandomToken()
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		session := Session{ID: uuid.New(), UserID: user.ID, Portal: portal, TokenHash: security.TokenHash(refresh), ExpiresAt: now.Add(s.Config.SessionTTL), UserAgent: truncate(userAgent, 512), IPAddress: truncate(ip, 64), CreatedAt: now, LastUsedAt: now}
		if err := tx.Create(&session).Error; err != nil {
			return err
		}
		if err := tx.Model(&user).Update("last_login_at", now).Error; err != nil {
			return err
		}
		access, err := s.Tokens.Issue(tenant.ID, user.ID, session.ID, user.Role)
		if err != nil {
			return err
		}
		user.RequiresFirstLoginSetup = requiresFirstLogin(user.Role, user.MustChangePassword)
		user.AssignedClasses = []any{}
		if err := s.hydrate(tx, &user); err != nil {
			return err
		}
		result = LoginResult{AccessToken: access, User: user, RefreshToken: refresh, RefreshExpiresAt: session.ExpiresAt}
		return nil
	})
	return result, err
}

func (s *Service) Refresh(ctx context.Context, tenant tenancy.Tenant, portal, token string) (LoginResult, error) {
	var result LoginResult
	if PortalRole(portal) == "" || len(token) < 32 || len(token) > 128 {
		return result, ErrSession
	}
	var refused bool
	err := s.Store.Within(ctx, tenant, func(tx *gorm.DB) error {
		if err := identityReadLock(tx); err != nil {
			return err
		}
		hash := security.TokenHash(token)
		if err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtextextended(?,0))`, "refresh:"+hash).Error; err != nil {
			return err
		}
		var sessions []Session
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("token_hash = ?", hash).Find(&sessions).Error; err != nil {
			return err
		}
		if len(sessions) == 0 {
			// A reused retired token revokes its session. Return the denial only
			// after commit so error handling cannot roll back the revocation.
			if err := tx.Exec(`UPDATE refresh_sessions SET revoked_at = now() WHERE portal = ? AND id IN (SELECT session_id FROM retired_refresh_tokens WHERE token_hash = ? AND expires_at > now())`, portal, hash).Error; err != nil {
				return err
			}
			refused = true
			return nil
		}
		session := sessions[0]
		if session.RevokedAt != nil || !session.ExpiresAt.After(time.Now()) || session.Portal != portal {
			return ErrSession
		}
		var user User
		if err := tx.Where("id = ? AND deleted_at IS NULL AND status = 'ACTIVE'", session.UserID).Take(&user).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrSession
			}
			return err
		}
		if user.Role != PortalRole(portal) {
			return ErrSession
		}
		refresh, err := security.RandomToken()
		if err != nil {
			return err
		}
		if err := tx.Exec(`INSERT INTO retired_refresh_tokens (token_hash, session_id, expires_at) VALUES (?, ?, ?)`, hash, session.ID, session.ExpiresAt).Error; err != nil {
			return err
		}
		if err := tx.Model(&Session{}).Where("id = ?", session.ID).Updates(map[string]any{"token_hash": security.TokenHash(refresh), "last_used_at": time.Now().UTC()}).Error; err != nil {
			return err
		}
		access, err := s.Tokens.Issue(tenant.ID, user.ID, session.ID, user.Role)
		if err != nil {
			return err
		}
		user.RequiresFirstLoginSetup = requiresFirstLogin(user.Role, user.MustChangePassword)
		user.AssignedClasses = []any{}
		if err := s.hydrate(tx, &user); err != nil {
			return err
		}
		result = LoginResult{AccessToken: access, User: user, RefreshToken: refresh, RefreshExpiresAt: session.ExpiresAt}
		return nil
	})
	if err == nil && refused {
		err = ErrSession
	}
	return result, err
}

func (s *Service) Authenticate(ctx context.Context, tenant tenancy.Tenant, token string) (Principal, error) {
	var principal Principal
	claims, err := s.Tokens.Parse(token, tenant.ID)
	if err != nil {
		return principal, ErrSession
	}
	err = s.Store.Within(ctx, tenant, func(tx *gorm.DB) error {
		if err := identityReadLock(tx); err != nil {
			return err
		}
		if err := tx.Where("id = ? AND user_id = ? AND revoked_at IS NULL AND expires_at > now()", claims.SessionID, claims.Subject).Take(&principal.Session).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrSession
			}
			return err
		}
		if err := tx.Where("id = ? AND status = 'ACTIVE' AND deleted_at IS NULL", claims.Subject).Take(&principal.User).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrSession
			}
			return err
		}
		if principal.User.Role != claims.Role {
			return ErrSession
		}
		var err error
		principal.Permissions, err = permissions(tx, principal.User)
		if err != nil {
			return err
		}
		return s.hydrate(tx, &principal.User)
	})
	return principal, err
}

func (s *Service) Sessions(ctx context.Context, tenant tenancy.Tenant, p Principal) ([]Session, error) {
	result := []Session{}
	err := s.Store.Within(ctx, tenant, func(tx *gorm.DB) error {
		return tx.Where("user_id = ? AND revoked_at IS NULL AND expires_at > now()", p.User.ID).Order("created_at DESC").Find(&result).Error
	})
	return result, err
}

func (s *Service) Revoke(ctx context.Context, tenant tenancy.Tenant, p Principal, id *uuid.UUID) error {
	return s.Store.Within(ctx, tenant, func(tx *gorm.DB) error {
		if err := identityLock(tx); err != nil {
			return err
		}
		if _, err := liveActorSetup(tx, p, "", true); err != nil {
			return err
		}
		query := tx.Model(&Session{}).Where("user_id = ? AND revoked_at IS NULL", p.User.ID)
		if id != nil {
			query = query.Where("id = ?", *id)
		}
		return query.Update("revoked_at", time.Now().UTC()).Error
	})
}

func truncate(value string, max int) string {
	if len(value) > max {
		return value[:max]
	}
	return value
}
