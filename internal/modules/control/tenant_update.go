package control

import (
	"context"

	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// UpdateTenant commits one popup's changes, revisions and audits together.
// Existing narrow operations still enforce all quota and lifecycle rules.
type TenantUpdateInput struct {
	Profile      *TenantProfileInput `json:"profile"`
	Settings     *SettingsInput      `json:"settings"`
	Subscription *SubscriptionInput  `json:"subscription"`
	Status       *StatusInput        `json:"status"`
	Renewal      *RenewInput         `json:"renewal"`
	Quota        *TenantQuotaInput   `json:"quota"`
}

func (s *Service) UpdateTenant(ctx context.Context, p Principal, id uuid.UUID, in TenantUpdateInput) error {
	if id == uuid.Nil || (in.Profile == nil && in.Settings == nil && in.Subscription == nil && in.Status == nil && in.Renewal == nil && in.Quota == nil) {
		return saas.ErrInvalid
	}
	if in.Renewal != nil && in.Subscription != nil && (in.Subscription.Status != "ACTIVE" || in.Subscription.ExpectedRevision != in.Renewal.ExpectedRevision) {
		return saas.ErrInvalid
	}
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var operator struct{ ID uuid.UUID }
		r := tx.Raw(`SELECT o.id FROM platform.operator_sessions s JOIN platform.operators o ON o.id=s.operator_id WHERE s.id=? AND s.operator_id=? AND s.revoked_at IS NULL AND s.expires_at>now() AND o.active FOR SHARE OF s,o`, p.Session.ID, p.Operator.ID).Scan(&operator)
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return ErrAuth
		}
		var tenant tenancy.Tenant
		if err := tx.Where("id=?", id).Take(&tenant).Error; err != nil {
			return err
		}
		slug := tenant.Slug
		if in.Profile != nil {
			slug = in.Profile.Slug
		}
		// Match the provisioning/profile lock order before locking quota/settings rows.
		// Holding the school lock also prevents a worker from waiting for a quota row
		// while a status change waits for that worker's school transaction.
		if err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtextextended(?,0))`, "estude:tenant:"+slug).Error; err != nil {
			return err
		}
		if err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtextextended(?,0))`, "estude:tenant-id:"+id.String()).Error; err != nil {
			return err
		}
		if in.Profile == nil {
			var current tenancy.Tenant
			if err := tx.Where("id=?", id).Take(&current).Error; err != nil {
				return err
			}
			if current.Slug != slug {
				return saas.ErrConflict
			}
		}
		scoped := *s
		scoped.DB = tx
		if in.Profile != nil {
			if err := scoped.SetTenantProfile(ctx, p, id, *in.Profile); err != nil {
				return err
			}
		}
		if in.Settings != nil {
			if err := scoped.SetSettings(ctx, p, id, *in.Settings); err != nil {
				return err
			}
		}
		if in.Quota != nil {
			if err := scoped.SetTenantQuota(ctx, p, id, *in.Quota, in.Subscription); err != nil {
				return err
			}
		} else if in.Subscription != nil {
			if err := scoped.SetSubscription(ctx, p, id, *in.Subscription); err != nil {
				return err
			}
		}
		if in.Renewal != nil {
			renewal := *in.Renewal
			if in.Subscription != nil {
				renewal.ExpectedRevision++
			}
			if err := scoped.Renew(ctx, p, id, renewal); err != nil {
				return err
			}
		}
		if in.Status != nil {
			if err := scoped.SetTenantStatus(ctx, p, id, *in.Status); err != nil {
				return err
			}
		}
		return nil
	})
}
