package billing

import (
	"context"
	"errors"

	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/domainprovision"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const maxFulfilAttempts = 5

// ProcessPaidOrders creates the school for one paid new-school order. It must run
// with the owner (provisioner) credentials, like control.ProcessProvision. The
// order row stays locked through schema creation, so a crash rolls back both the
// school and the order state; competing provisioners skip the locked row.
//
// Permanent problems (the address was taken in the meantime) mark the order
// FAILED for an operator; transient errors retry up to maxFulfilAttempts times.
func ProcessPaidOrders(ctx context.Context, db *gorm.DB, baseDomain string) (bool, error) {
	processed := false
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var order struct {
			ID                 uuid.UUID
			OrderCode          int64
			Slug, SchoolName   *string
			AdminAccount       *string
			AdminPasswordHash  *string
			FulfilmentAttempts int
		}
		err := tx.Table("platform.billing_orders").Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("kind='NEW' AND status='PAID' AND fulfilment_status='PENDING'").Order("paid_at,id").Take(&order).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		processed = true
		fail := func(code string) error {
			return tx.Exec(`SELECT platform.billing_fail(?,?)`, order.ID, code).Error
		}
		if order.Slug == nil || order.SchoolName == nil || order.AdminAccount == nil || order.AdminPasswordHash == nil {
			return fail("NO_CREDENTIAL")
		}
		var taken int64
		if err := tx.Table("platform.tenants").Where("slug=?", *order.Slug).Count(&taken).Error; err != nil {
			return err
		}
		if taken > 0 {
			return fail("SLUG_TAKEN")
		}
		var storedBase *string
		if err := tx.Raw(`SELECT base_domain FROM platform.domain_settings WHERE id='current'`).Scan(&storedBase).Error; err != nil {
			return err
		}
		base := baseDomain
		if storedBase != nil {
			base = *storedBase
		}
		base, err = domainprovision.NewSchoolBase(base)
		if err != nil {
			return err
		}
		tenant, provisionErr := tenancy.Provision(ctx, tx, tenancy.ProvisionInput{Slug: *order.Slug, Name: *order.SchoolName, BaseDomain: base, Operator: "billing"}, func(scoped *gorm.DB, _ tenancy.Tenant) error {
			return identity.BootstrapHashed(scoped, "Quản trị trường", *order.AdminAccount, *order.AdminPasswordHash)
		})
		if provisionErr != nil {
			if order.FulfilmentAttempts+1 >= maxFulfilAttempts {
				return fail("PROVISION_FAILED")
			}
			return tx.Exec(`UPDATE platform.billing_orders SET fulfilment_attempts=fulfilment_attempts+1,updated_at=now() WHERE id=?`, order.ID).Error
		}
		return tx.Exec(`SELECT platform.billing_finish_new(?,?)`, order.ID, tenant.ID).Error
	})
	return processed, err
}

// Sweep expires unpaid orders and lapsed subscriptions. Safe to run repeatedly.
func Sweep(ctx context.Context, db *gorm.DB) (orders, subscriptions int, err error) {
	err = db.WithContext(ctx).Raw(`SELECT expired_orders,expired_subscriptions FROM platform.billing_sweep()`).Row().Scan(&orders, &subscriptions)
	return
}
