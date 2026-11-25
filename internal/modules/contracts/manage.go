package contracts

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// View is a contract as the operator console lists it.
type View struct {
	ID               uuid.UUID  `json:"id"`
	Number           string     `json:"number"`
	OrderCode        int64      `json:"orderCode"`
	Kind             string     `json:"kind"`
	Status           string     `json:"status"`
	TenantID         *uuid.UUID `json:"tenantId,omitempty"`
	SchoolName       *string    `json:"schoolName,omitempty"`
	CustomerName     string     `json:"customerName"`
	CustomerEmail    string     `json:"customerEmail"`
	CustomerPhone    string     `json:"customerPhone,omitempty"`
	PlanName         string     `json:"planName"`
	Cycle            string     `json:"cycle"`
	Amount           int64      `json:"amount"`
	PeriodStart      *time.Time `json:"periodStart,omitempty"`
	PeriodEnd        *time.Time `json:"periodEnd,omitempty"`
	SignedAt         time.Time  `json:"signedAt"`
	TermsVersion     string     `json:"termsVersion"`
	EmailStatus      string     `json:"emailStatus"`
	EmailAttempts    int        `json:"emailAttempts"`
	EmailSentAt      *time.Time `json:"emailSentAt,omitempty"`
	EmailError       *string    `json:"emailError,omitempty"`
	TerminatedAt     *time.Time `json:"terminatedAt,omitempty"`
	TerminatedReason *string    `json:"terminatedReason,omitempty"`
	CreatedAt        time.Time  `json:"createdAt"`
}

// Detail adds the full contract text and the buyer's acceptance record.
type Detail struct {
	View
	AcceptedIP string  `json:"acceptedIp,omitempty"`
	Content    Content `json:"content"`
}

// Summary feeds the console cards.
type Summary struct {
	Total        int64 `json:"total"`
	Active       int64 `json:"active"`
	ExpiringSoon int64 `json:"expiringSoon"`
	Terminated   int64 `json:"terminated"`
	EmailPending int64 `json:"emailPending"`
	EmailFailed  int64 `json:"emailFailed"`
}

const viewColumns = `c.id,c.number,o.order_code,c.kind,
 CASE WHEN c.status='ACTIVE' AND c.period_end IS NOT NULL AND c.period_end<now() THEN 'EXPIRED' ELSE c.status END AS status,
 c.tenant_id,c.school_name,c.customer_name,c.customer_email,c.customer_phone,c.plan_name,c.cycle,c.amount,c.period_start,c.period_end,c.signed_at,c.terms_version,
 c.email_status,c.email_attempts,c.email_sent_at,c.email_error,c.terminated_at,c.terminated_reason,c.created_at`

type Filter struct {
	Q, Status, Email string
	Limit, Offset    int
}

func like(q string) string {
	return "%" + strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(q) + "%"
}

func (f Filter) apply(query *gorm.DB) (*gorm.DB, error) {
	if q := strings.TrimSpace(f.Q); q != "" {
		if len(q) > 150 {
			return nil, saas.ErrInvalid
		}
		pattern := like(q)
		query = query.Where(`c.number ILIKE ? OR c.customer_name ILIKE ? OR c.customer_email ILIKE ? OR c.school_name ILIKE ? OR o.order_code::text = ?`, pattern, pattern, pattern, pattern, q)
	}
	switch f.Status {
	case "":
	case "ACTIVE":
		query = query.Where(`c.status='ACTIVE' AND (c.period_end IS NULL OR c.period_end>=now())`)
	case "EXPIRED":
		query = query.Where(`c.status='ACTIVE' AND c.period_end<now()`)
	case "TERMINATED":
		query = query.Where(`c.status='TERMINATED'`)
	default:
		return nil, saas.ErrInvalid
	}
	switch f.Email {
	case "":
	case "PENDING", "SENT", "FAILED":
		query = query.Where(`c.email_status=?`, f.Email)
	default:
		return nil, saas.ErrInvalid
	}
	return query, nil
}

// List returns one page of contracts, newest first, with the total of the filter.
func List(ctx context.Context, db *gorm.DB, f Filter) ([]View, int64, error) {
	base := db.WithContext(ctx).Table("platform.contracts AS c").Joins("JOIN platform.billing_orders o ON o.id=c.order_id")
	filtered, err := f.apply(base)
	if err != nil {
		return nil, 0, err
	}
	var total int64
	if err := filtered.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := []View{}
	if err := filtered.Select(viewColumns).Order("c.created_at DESC,c.id DESC").Limit(f.Limit).Offset(f.Offset).Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// Stats counts contracts for the console cards.
func Stats(ctx context.Context, db *gorm.DB) (Summary, error) {
	var out Summary
	err := db.WithContext(ctx).Raw(`SELECT count(*) AS total,
 count(*) FILTER (WHERE status='ACTIVE' AND (period_end IS NULL OR period_end>=now())) AS active,
 count(*) FILTER (WHERE status='ACTIVE' AND period_end>=now() AND period_end<now()+interval '30 days') AS expiring_soon,
 count(*) FILTER (WHERE status='TERMINATED') AS terminated,
 count(*) FILTER (WHERE email_status='PENDING') AS email_pending,
 count(*) FILTER (WHERE email_status='FAILED') AS email_failed
FROM platform.contracts`).Scan(&out).Error
	return out, err
}

func load(ctx context.Context, db *gorm.DB, id uuid.UUID) (Detail, error) {
	var row struct {
		View
		AcceptedIP string
		Content    []byte
	}
	result := db.WithContext(ctx).Table("platform.contracts AS c").Joins("JOIN platform.billing_orders o ON o.id=c.order_id").
		Select(viewColumns+",c.accepted_ip,c.content").Where("c.id=?", id).Scan(&row)
	if result.Error != nil {
		return Detail{}, result.Error
	}
	if result.RowsAffected == 0 {
		return Detail{}, ErrNotFound
	}
	detail := Detail{View: row.View, AcceptedIP: row.AcceptedIP}
	if err := json.Unmarshal(row.Content, &detail.Content); err != nil {
		return Detail{}, err
	}
	return detail, nil
}

// Get returns one contract with its full text.
func Get(ctx context.Context, db *gorm.DB, id uuid.UUID) (Detail, error) {
	return load(ctx, db, id)
}

// PDF renders the stored snapshot.
func PDF(ctx context.Context, db *gorm.DB, id uuid.UUID) ([]byte, string, error) {
	detail, err := load(ctx, db, id)
	if err != nil {
		return nil, "", err
	}
	data, err := RenderPDF(detail.Content)
	return data, FileName(detail.Number), err
}

// Resend queues the contract for another delivery attempt.
func Resend(ctx context.Context, db *gorm.DB, id uuid.UUID) error {
	result := db.WithContext(ctx).Exec(`UPDATE platform.contracts SET email_status='PENDING',email_attempts=0,email_next_attempt_at=now(),email_error=NULL,updated_at=now() WHERE id=?`, id)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

var ErrAlreadyTerminated = errors.New("contract already terminated")

// Terminate ends a contract early. A reason is required for the audit trail.
func Terminate(ctx context.Context, db *gorm.DB, id uuid.UUID, reason string) error {
	reason = strings.TrimSpace(reason)
	if len([]rune(reason)) < 5 || len([]rune(reason)) > 500 {
		return saas.ErrInvalid
	}
	result := db.WithContext(ctx).Exec(`UPDATE platform.contracts SET status='TERMINATED',terminated_at=now(),terminated_reason=?,updated_at=now() WHERE id=? AND status='ACTIVE'`, reason, id)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 1 {
		return nil
	}
	var exists bool
	if err := db.WithContext(ctx).Raw(`SELECT EXISTS(SELECT 1 FROM platform.contracts WHERE id=?)`, id).Scan(&exists).Error; err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	return ErrAlreadyTerminated
}
