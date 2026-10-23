package control

import (
	"context"
	"strings"

	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// PlanSaleInput changes the catalogue; existing orders retain their quoted price.
// Limits are intentionally managed only at creation, since they affect all subscribers.
type PlanSaleInput struct {
	Name             string           `json:"name"`
	Description      string           `json:"description"`
	Active           bool             `json:"active"`
	PublicSale       bool             `json:"publicSale"`
	Tier             int              `json:"tier"`
	SortOrder        int              `json:"sortOrder"`
	Prices           map[string]int64 `json:"prices"`
	ExpectedRevision int64            `json:"expectedRevision"`
}

func validatePlanSale(plan Plan, prices map[string]int64) error {
	if len([]rune(plan.Name)) < 2 || len(plan.Name) > 120 || len([]rune(plan.Description)) > 500 || plan.Tier < 0 || plan.Tier > 100 || plan.SortOrder < 0 || plan.SortOrder > 10000 {
		return saas.ErrInvalid
	}
	if plan.PublicSale && (plan.Code == "starter" || plan.Tier == 0 || len(prices) == 0) {
		return saas.ErrInvalid
	}
	for cycle, amount := range prices {
		if (cycle != "MONTH" && cycle != "YEAR") || amount < 2000 || amount > 1000000000 {
			return saas.ErrInvalid
		}
	}
	return nil
}

func savePlanPrices(tx *gorm.DB, id uuid.UUID, prices map[string]int64) error {
	for _, cycle := range []string{"MONTH", "YEAR"} {
		amount, enabled := prices[cycle]
		if !enabled {
			if err := tx.Exec(`UPDATE platform.plan_prices SET active=false,updated_at=now() WHERE plan_id=? AND cycle=?`, id, cycle).Error; err != nil {
				return err
			}
			continue
		}
		if err := tx.Exec(`INSERT INTO platform.plan_prices(plan_id,cycle,amount_vnd,active) VALUES(?,?,?,true) ON CONFLICT(plan_id,cycle) DO UPDATE SET amount_vnd=EXCLUDED.amount_vnd,active=true,updated_at=now()`, id, cycle, amount).Error; err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) UpdatePlanSale(ctx context.Context, principal Principal, id uuid.UUID, in PlanSaleInput) (Plan, error) {
	var plan Plan
	if id == uuid.Nil || in.ExpectedRevision < 1 {
		return plan, saas.ErrInvalid
	}
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", id).Take(&plan).Error; err != nil {
			return err
		}
		if plan.Revision != in.ExpectedRevision {
			return saas.ErrConflict
		}
		plan.Name, plan.Description = strings.TrimSpace(in.Name), strings.TrimSpace(in.Description)
		plan.Active, plan.PublicSale, plan.Tier, plan.SortOrder = in.Active, in.PublicSale, in.Tier, in.SortOrder
		if err := validatePlanSale(plan, in.Prices); err != nil {
			return err
		}
		plan.Revision++
		if err := tx.Model(&Plan{}).Where("id=?", id).Updates(map[string]any{"name": plan.Name, "description": plan.Description, "active": plan.Active, "public_sale": plan.PublicSale, "tier": plan.Tier, "sort_order": plan.SortOrder, "revision": plan.Revision}).Error; err != nil {
			return err
		}
		if err := savePlanPrices(tx, id, in.Prices); err != nil {
			return err
		}
		return audit(tx, principal.Operator.ID, uuid.Nil, "PLAN_SALE_UPDATE:"+id.String())
	})
	plan.Prices = in.Prices
	return plan, err
}
