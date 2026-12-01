// Package control owns SaaS operator credentials and platform metadata. It never
// selects a tenant schema and cannot impersonate a school account.
package control

import (
	"context"
	"errors"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/EStude-IUH/estude-backend/internal/platform/security"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrAuth = errors.New("invalid platform session")
var ErrManualPlanChange = errors.New("Không thể đổi gói trực tiếp trong cấu hình trường; vui lòng sử dụng quy trình đăng ký và thanh toán")

const AccessTTL = 15 * time.Minute
const SessionTTL = 7 * 24 * time.Hour

type Service struct {
	DB                *gorm.DB
	Inspector         jobs.Inspector
	Secret, Issuer    string
	DefaultBaseDomain string
}
type Operator struct {
	ID           uuid.UUID `json:"id"`
	AccountName  string    `json:"accountName"`
	PasswordHash string    `json:"-"`
	Active       bool      `json:"active"`
}

func (Operator) TableName() string { return "platform.operators" }

type Session struct {
	ID         uuid.UUID
	OperatorID uuid.UUID
	ExpiresAt  time.Time
	RevokedAt  *time.Time
	TokenHash  *string
}

func (Session) TableName() string { return "platform.operator_sessions" }

type Claims struct {
	SessionID uuid.UUID `json:"sessionId"`
	Kind      string    `json:"kind"`
	jwt.RegisteredClaims
}
type Principal struct {
	Operator Operator
	Session  Session
}

type LoginResult struct {
	AccessToken      string
	RefreshToken     string
	RefreshExpiresAt time.Time
}

func (s *Service) issueSession(p Principal, refresh string) (LoginResult, error) {
	now := time.Now()
	expires := now.Add(AccessTTL)
	if p.Session.ExpiresAt.Before(expires) {
		expires = p.Session.ExpiresAt
	}
	claims := Claims{SessionID: p.Session.ID, Kind: "platform_access", RegisteredClaims: jwt.RegisteredClaims{Subject: p.Operator.ID.String(), Issuer: s.Issuer, Audience: jwt.ClaimStrings{"estude-platform"}, ID: uuid.NewString(), IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(expires)}}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(s.Secret))
	return LoginResult{AccessToken: token, RefreshToken: refresh, RefreshExpiresAt: p.Session.ExpiresAt}, err
}

func (s *Service) Login(ctx context.Context, account, password string) (LoginResult, error) {
	var result LoginResult
	if len(account) > 50 || len(password) > 128 {
		return result, ErrAuth
	}
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var op Operator
		if err := tx.Where("account_name = ? AND active", strings.ToLower(strings.TrimSpace(account))).Take(&op).Error; err != nil {
			security.VerifyPassword(security.DummyHash, password)
			return ErrAuth
		}
		if !security.VerifyPassword(op.PasswordHash, password) {
			return ErrAuth
		}
		// Bounded cleanup keeps rotation history only while reuse can matter.
		if err := tx.Exec(`DELETE FROM platform.retired_operator_refresh_tokens WHERE token_hash IN (SELECT token_hash FROM platform.retired_operator_refresh_tokens WHERE expires_at<now() LIMIT 500)`).Error; err != nil {
			return err
		}
		refresh, err := security.RandomToken()
		if err != nil {
			return err
		}
		hash := security.TokenHash(refresh)
		session := Session{ID: uuid.New(), OperatorID: op.ID, ExpiresAt: time.Now().Add(SessionTTL), TokenHash: &hash}
		if err := tx.Create(&session).Error; err != nil {
			return err
		}
		result, err = s.issueSession(Principal{Operator: op, Session: session}, refresh)
		if err != nil {
			return err
		}
		return audit(tx, op.ID, uuid.Nil, "LOGIN")
	})
	return result, err
}

// Refresh rotates an opaque cookie, retaining the original seven-day deadline.
// Reusing a retired token revokes its session; commit that revocation before
// returning ErrAuth so a denied request cannot roll it back.
func (s *Service) Refresh(ctx context.Context, token string) (LoginResult, error) {
	var result LoginResult
	if len(token) != 43 {
		return result, ErrAuth
	}
	refused := false
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		hash := security.TokenHash(token)
		if err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtextextended(?,0))`, "platform-refresh:"+hash).Error; err != nil {
			return err
		}
		var sessions []Session
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("token_hash=?", hash).Find(&sessions).Error; err != nil {
			return err
		}
		if len(sessions) == 0 {
			if err := tx.Exec(`UPDATE platform.operator_sessions SET revoked_at=now() WHERE revoked_at IS NULL AND id IN (SELECT session_id FROM platform.retired_operator_refresh_tokens WHERE token_hash=? AND expires_at>now())`, hash).Error; err != nil {
				return err
			}
			refused = true
			return nil
		}
		session := sessions[0]
		if session.RevokedAt != nil || !session.ExpiresAt.After(time.Now()) {
			return ErrAuth
		}
		var op Operator
		if err := tx.Clauses(clause.Locking{Strength: "SHARE"}).Where("id=? AND active", session.OperatorID).Take(&op).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrAuth
			}
			return err
		}
		refresh, err := security.RandomToken()
		if err != nil {
			return err
		}
		if err := tx.Exec(`INSERT INTO platform.retired_operator_refresh_tokens(token_hash,session_id,expires_at) VALUES(?,?,?)`, hash, session.ID, session.ExpiresAt).Error; err != nil {
			return err
		}
		if err := tx.Model(&session).Update("token_hash", security.TokenHash(refresh)).Error; err != nil {
			return err
		}
		result, err = s.issueSession(Principal{Operator: op, Session: session}, refresh)
		return err
	})
	if err == nil && refused {
		err = ErrAuth
	}
	return result, err
}
func (s *Service) Authenticate(ctx context.Context, token string) (Principal, error) {
	var p Principal
	var c Claims
	t, err := jwt.ParseWithClaims(token, &c, func(*jwt.Token) (any, error) { return []byte(s.Secret), nil }, jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer(s.Issuer), jwt.WithAudience("estude-platform"), jwt.WithExpirationRequired(), jwt.WithIssuedAt())
	if err != nil || !t.Valid || c.Kind != "platform_access" || c.SessionID == uuid.Nil {
		return p, ErrAuth
	}
	id, err := uuid.Parse(c.Subject)
	if err != nil || id == uuid.Nil {
		return p, ErrAuth
	}
	if err := s.DB.WithContext(ctx).Where("id=? AND operator_id=? AND revoked_at IS NULL AND expires_at>now()", c.SessionID, id).Take(&p.Session).Error; err != nil {
		return p, ErrAuth
	}
	if err := s.DB.WithContext(ctx).Where("id=? AND active", id).Take(&p.Operator).Error; err != nil {
		return p, ErrAuth
	}
	return p, nil
}
func (s *Service) Logout(ctx context.Context, p Principal) error {
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&Session{}).Where("id=?", p.Session.ID).Update("revoked_at", time.Now()).Error; err != nil {
			return err
		}
		return audit(tx, p.Operator.ID, uuid.Nil, "LOGOUT")
	})
}
func CreateOperator(tx *gorm.DB, account, password string) error {
	account = strings.ToLower(strings.TrimSpace(account))
	if !regexp.MustCompile(`^[a-z0-9._-]{3,50}$`).MatchString(account) {
		return saas.ErrInvalid
	}
	hash, err := security.HashPassword(password)
	if err != nil {
		return err
	}
	op := Operator{ID: uuid.New(), AccountName: account, PasswordHash: hash, Active: true}
	if err := tx.Create(&op).Error; err != nil {
		return err
	}
	return audit(tx, op.ID, uuid.Nil, "OPERATOR_CREATE")
}
func audit(tx *gorm.DB, operator, tenant uuid.UUID, action string) error {
	var tid any
	if tenant != uuid.Nil {
		tid = tenant
	}
	return tx.Exec(`INSERT INTO platform.operator_audits(id,operator_id,tenant_id,action,operation_id) VALUES(?,?,?,?,?)`, uuid.New(), operator, tid, action, uuid.New()).Error
}

type Plan struct {
	ID          uuid.UUID        `json:"id"`
	Code        string           `json:"code"`
	Name        string           `json:"name"`
	Active      bool             `json:"active"`
	Description string           `json:"description"`
	Tier        int              `json:"tier"`
	PublicSale  bool             `json:"publicSale"`
	SortOrder   int              `json:"sortOrder"`
	Revision    int64            `json:"revision"`
	TenantCount int64            `json:"tenantCount" gorm:"-"`
	Prices      map[string]int64 `json:"prices" gorm:"-"`
	Limits      map[string]int64 `json:"limits" gorm:"-"`
	Features    map[string]bool  `json:"features" gorm:"-"`
}

func (Plan) TableName() string { return "platform.plans" }

type PlanInput struct {
	Code        string           `json:"code"`
	Name        string           `json:"name"`
	Limits      map[string]int64 `json:"limits"`
	Features    map[string]bool  `json:"features"`
	Description string           `json:"description"`
	Tier        int              `json:"tier"`
	PublicSale  bool             `json:"publicSale"`
	SortOrder   int              `json:"sortOrder"`
	Prices      map[string]int64 `json:"prices"`
}

func (s *Service) CreatePlan(ctx context.Context, p Principal, in PlanInput) (Plan, error) {
	plan := Plan{ID: uuid.New(), Code: in.Code, Name: strings.TrimSpace(in.Name), Active: true, Description: strings.TrimSpace(in.Description), Tier: in.Tier, PublicSale: in.PublicSale, SortOrder: in.SortOrder, Revision: 1, Prices: in.Prices}
	if err := validatePlanSale(plan, in.Prices); err != nil {
		return plan, err
	}
	valid := regexp.MustCompile(`^[a-z][a-z0-9_]{1,63}$`)
	if !valid.MatchString(plan.Code) || len(plan.Name) < 2 || len(plan.Name) > 120 || len(in.Limits) > 40 || len(in.Features) > 40 {
		return plan, saas.ErrInvalid
	}
	for k, n := range in.Limits {
		if !valid.MatchString(k) || n < 0 || n > 1000000000000 {
			return plan, saas.ErrInvalid
		}
	}
	for k := range in.Features {
		if !valid.MatchString(k) {
			return plan, saas.ErrInvalid
		}
	}
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&plan).Error; err != nil {
			return err
		}
		for k, n := range in.Limits {
			if err := tx.Exec(`INSERT INTO platform.plan_limits VALUES(?,?,?)`, plan.ID, k, n).Error; err != nil {
				return err
			}
		}
		for k, b := range in.Features {
			if err := tx.Exec(`INSERT INTO platform.plan_features VALUES(?,?,?)`, plan.ID, k, b).Error; err != nil {
				return err
			}
		}
		if err := savePlanPrices(tx, plan.ID, in.Prices); err != nil {
			return err
		}
		return audit(tx, p.Operator.ID, uuid.Nil, "PLAN_CREATE")
	})
	plan.Limits, plan.Features = in.Limits, in.Features
	return plan, err
}

type Subscription struct {
	TenantID    uuid.UUID `json:"tenantId"`
	PlanID      uuid.UUID `json:"planId"`
	Status      string    `json:"status"`
	PeriodStart time.Time `json:"periodStart"`
	PeriodEnd   time.Time `json:"periodEnd"`
	Revision    int64     `json:"revision"`
}

func (Subscription) TableName() string { return "platform.tenant_subscriptions" }

type SubscriptionInput struct {
	PlanID           uuid.UUID `json:"planId"`
	Status           string    `json:"status"`
	ExpectedRevision int64     `json:"expectedRevision"`
}

func (s *Service) SetSubscription(ctx context.Context, p Principal, tenant uuid.UUID, in SubscriptionInput) error {
	if tenant == uuid.Nil || in.PlanID == uuid.Nil || !map[string]bool{"ACTIVE": true, "TRIAL": true, "SUSPENDED": true, "EXPIRED": true}[in.Status] {
		return saas.ErrInvalid
	}
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var sub Subscription
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id=?", tenant).Take(&sub).Error; err != nil {
			return err
		}
		if err := validateManualSubscription(sub, in); err != nil {
			return err
		}
		var plan Plan
		if err := tx.Where("id=? AND active", in.PlanID).Take(&plan).Error; err != nil {
			return err
		}

		if err := tx.Model(&sub).Where("tenant_id=?", tenant).Updates(map[string]any{"status": in.Status, "revision": sub.Revision + 1}).Error; err != nil {
			return err
		}
		return audit(tx, p.Operator.ID, tenant, "SUBSCRIPTION_UPDATE")
	})
}

// Manual console edits may change lifecycle status, never the purchased plan.
func validateManualSubscription(current Subscription, in SubscriptionInput) error {
	if current.Revision != in.ExpectedRevision {
		return saas.ErrConflict
	}
	if current.PlanID != in.PlanID {
		return ErrManualPlanChange
	}
	return nil
}

type SettingsInput struct {
	LogoDataURL  *string `json:"logoDataUrl,omitempty"`
	CoverDataURL *string `json:"coverDataUrl,omitempty"`
	// Contact details and sign-in notice; nil keeps the stored value.
	Address          *string `json:"address,omitempty"`
	Phone            *string `json:"phone,omitempty"`
	LoginNotice      *string `json:"loginNotice,omitempty"`
	DisplayName      string  `json:"displayName"`
	PrimaryColor     string  `json:"primaryColor"`
	ExpectedRevision int64   `json:"expectedRevision"`
}

func (s *Service) SetSettings(ctx context.Context, p Principal, tenant uuid.UUID, in SettingsInput) error {
	var logo []byte
	if in.LogoDataURL != nil {
		var err error
		logo, err = NormalizeLogo(*in.LogoDataURL)
		if err != nil {
			return err
		}
	}
	var cover []byte
	if in.CoverDataURL != nil {
		var err error
		cover, err = NormalizeCover(*in.CoverDataURL)
		if err != nil {
			return err
		}
	}

	contact, err := normalizeContact(in)
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(in.DisplayName)) < 2 || len(in.DisplayName) > 150 || !regexp.MustCompile(`^#[0-9a-fA-F]{6}$`).MatchString(in.PrimaryColor) {
		return saas.ErrInvalid
	}
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		updates := map[string]any{"display_name": in.DisplayName, "primary_color": in.PrimaryColor, "revision": gorm.Expr("revision+1")}
		for column, value := range contact {
			updates[column] = value
		}
		if in.LogoDataURL != nil {
			if len(logo) == 0 {
				updates["logo_data"] = nil
			} else {
				updates["logo_data"] = logo
			}
		}
		if in.CoverDataURL != nil {
			if len(cover) == 0 {
				updates["cover_data"] = nil
			} else {
				updates["cover_data"] = cover
			}
		}
		r := tx.Table("platform.tenant_settings").Where("tenant_id=? AND revision=?", tenant, in.ExpectedRevision).Updates(updates)
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return saas.ErrConflict
		}
		return audit(tx, p.Operator.ID, tenant, "SETTINGS_UPDATE")
	})
}

var contactPhone = regexp.MustCompile(`^[0-9+()\-. ]{0,30}$`)

// normalizeContact trims the optional public contact fields and collapses
// whitespace so the sign-in ticker stays a single line.
func normalizeContact(in SettingsInput) (map[string]string, error) {
	out := map[string]string{}
	for column, field := range map[string]struct {
		value *string
		max   int
	}{"address": {in.Address, 255}, "phone": {in.Phone, 30}, "login_notice": {in.LoginNotice, 500}} {
		if field.value == nil {
			continue
		}
		value := strings.Join(strings.Fields(*field.value), " ")
		if utf8.RuneCountInString(value) > field.max {
			return nil, saas.ErrInvalid
		}
		out[column] = value
	}
	if phone, ok := out["phone"]; ok && !contactPhone.MatchString(phone) {
		return nil, saas.ErrInvalid
	}
	return out, nil
}

type RenewInput struct {
	PeriodStart      string    `json:"periodStart"`
	PeriodEnd        time.Time `json:"periodEnd"`
	ExpectedRevision int64     `json:"expectedRevision"`
}

// Renewal cannot reset an in-flight billing period. Late reservations retain the
// original usage bucket and settle there; persistent storage never resets.
func (s *Service) Renew(ctx context.Context, p Principal, tenant uuid.UUID, in RenewInput) error {
	start, err := time.Parse("2006-01-02", in.PeriodStart)
	if err != nil || !in.PeriodEnd.After(time.Now()) || !in.PeriodEnd.After(start) || in.PeriodEnd.Sub(start) > 367*24*time.Hour {
		return saas.ErrInvalid
	}
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var sub Subscription
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id=?", tenant).Take(&sub).Error; err != nil {
			return err
		}
		if sub.Revision != in.ExpectedRevision || time.Now().Before(sub.PeriodEnd) || start.Before(sub.PeriodEnd) || !start.After(sub.PeriodStart) {
			return saas.ErrConflict
		}
		if err := tx.Model(&sub).Where("tenant_id=?", tenant).Updates(map[string]any{"period_start": start, "period_end": in.PeriodEnd, "status": "ACTIVE", "revision": sub.Revision + 1}).Error; err != nil {
			return err
		}
		return audit(tx, p.Operator.ID, tenant, "SUBSCRIPTION_RENEW")
	})
}
