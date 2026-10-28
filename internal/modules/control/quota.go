package control

import (
	"context"

	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type TenantQuota struct {
	Additional map[string]int64 `json:"additional"`
	Limits     map[string]int64 `json:"limits"`
	Revision   int64            `json:"revision"`
}

type TenantQuotaInput struct {
	Additional       map[string]int64 `json:"additional"`
	ExpectedRevision int64            `json:"expectedRevision"`
}

func (s *Service) TenantQuota(ctx context.Context, id uuid.UUID) (TenantQuota, error) {
	var rows []struct {
		AITokens, EmailMessages, StorageBytes, Revision int64
		Resource                                        *string
		MaxAmount                                       int64
	}
	r := s.DB.WithContext(ctx).Raw(`SELECT q.ai_tokens,q.email_messages,q.storage_bytes,q.revision,l.resource,coalesce(platform.quota_limit(q.tenant_id,s.plan_id,l.resource),0) AS max_amount FROM platform.tenant_quota_additions q JOIN platform.tenant_subscriptions s ON s.tenant_id=q.tenant_id LEFT JOIN platform.plan_limits l ON l.plan_id=s.plan_id WHERE q.tenant_id=?`, id).Scan(&rows)
	if r.Error != nil {
		return TenantQuota{}, r.Error
	}
	if len(rows) == 0 {
		return TenantQuota{}, gorm.ErrRecordNotFound
	}
	out := TenantQuota{Additional: map[string]int64{"ai_tokens": rows[0].AITokens, "email_messages": rows[0].EmailMessages, "storage_bytes": rows[0].StorageBytes}, Limits: map[string]int64{}, Revision: rows[0].Revision}
	for _, row := range rows {
		if row.Resource != nil {
			out.Limits[*row.Resource] = row.MaxAmount
		}
	}
	return out, nil
}

func (s *Service) SetTenantQuota(ctx context.Context, p Principal, id uuid.UUID, in TenantQuotaInput, subscription *SubscriptionInput) error {
	if id == uuid.Nil || in.ExpectedRevision < 0 || len(in.Additional) != 3 {
		return saas.ErrInvalid
	}
	for key, n := range in.Additional {
		if (key != "ai_tokens" && key != "email_messages" && key != "storage_bytes") || n < 0 || n > 1000000000000 {
			return saas.ErrInvalid
		}
	}
	var plan, status, revision any
	if subscription != nil {
		if subscription.PlanID == uuid.Nil || subscription.ExpectedRevision < 0 || !map[string]bool{"ACTIVE": true, "TRIAL": true, "SUSPENDED": true, "EXPIRED": true}[subscription.Status] {
			return saas.ErrInvalid
		}
		plan, status, revision = subscription.PlanID, subscription.Status, subscription.ExpectedRevision
	}
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if subscription != nil {
			var current Subscription
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id=?", id).Take(&current).Error; err != nil {
				return err
			}
			if err := validateManualSubscription(current, *subscription); err != nil {
				return err
			}
		}
		return tx.Exec(`SELECT platform.console_set_quota_additions(?,?,?,?,?,?,?,?,?)`, id, in.Additional["ai_tokens"], in.Additional["email_messages"], in.Additional["storage_bytes"], in.ExpectedRevision, p.Session.ID, plan, status, revision).Error
	})
}
