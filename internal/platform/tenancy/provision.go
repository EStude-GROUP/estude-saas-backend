package tenancy

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type ProvisionInput struct{ Slug, Name, BaseDomain, Operator string }

// Bootstrap runs inside the same transaction as schema creation and activation.
// Failing any migration or administrator creation rolls back the whole tenant.
func Provision(ctx context.Context, db *gorm.DB, input ProvisionInput, bootstrap func(*gorm.DB, Tenant) error) (Tenant, error) {
	var result Tenant
	input.Name = strings.TrimSpace(input.Name)
	if !ValidSlug(input.Slug) || len(input.Name) < 2 || len(input.Name) > 150 || input.Operator == "" || bootstrap == nil {
		return result, errors.New("invalid tenant provisioning input")
	}
	base, err := Hostname(input.BaseDomain)
	if err != nil || strings.Contains(input.BaseDomain, ":") {
		return result, errors.New("invalid base domain")
	}
	err = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tenantLock(tx, input.Slug); err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&Tenant{}).Where("slug = ?", input.Slug).Count(&count).Error; err != nil {
			return err
		}
		if count != 0 {
			return errors.New("tenant slug already exists")
		}
		id := uuid.New()
		result = Tenant{ID: id, Slug: input.Slug, Name: input.Name, SchemaName: Schema(id), Status: "PROVISIONING"}
		if err := tx.Create(&result).Error; err != nil {
			return err
		}
		if err := tx.Exec(`CREATE ROLE "` + Role(id) + `" NOLOGIN NOINHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS`).Error; err != nil {
			return err
		}
		if err := tx.Exec(`CREATE SCHEMA "` + result.SchemaName + `"; REVOKE ALL ON SCHEMA "` + result.SchemaName + `" FROM PUBLIC`).Error; err != nil {
			return err
		}
		if err := tx.Exec(`SELECT set_config('search_path', ?, true)`, `"`+result.SchemaName+`", pg_catalog, pg_temp`).Error; err != nil {
			return err
		}
		if err := applyMigrations(tx, "tenant", result.SchemaName); err != nil {
			return err
		}
		if err := tx.Exec(`INSERT INTO platform.tenant_settings(tenant_id,display_name) VALUES(?,?)`, id, input.Name).Error; err != nil {
			return err
		}
		if err := tx.Exec(`INSERT INTO platform.tenant_subscriptions(tenant_id,plan_id,status,period_start,period_end) VALUES(?,'20000000-0000-4000-8000-000000000001','TRIAL',current_date,now()+interval '30 days')`, id).Error; err != nil {
			return err
		}
		if err := bootstrap(tx, result); err != nil {
			return err
		}
		if err := grantTenant(tx, result); err != nil {
			return err
		}
		for _, portal := range []string{"admin", "teacher", "student", "parent"} {
			if err := tx.Exec(`INSERT INTO platform.tenant_domains (hostname, tenant_id, portal) VALUES (?, ?, ?)`, portal+"."+input.Slug+"."+base, id, portal).Error; err != nil {
				return err
			}
		}
		if err := tx.Exec(`INSERT INTO platform.tenant_audits (id, tenant_id, action, operator) VALUES (?, ?, 'PROVISION', ?)`, uuid.New(), id, input.Operator).Error; err != nil {
			return err
		}
		result.Status = "ACTIVE"
		return tx.Model(&Tenant{}).Where("id = ?", id).Update("status", "ACTIVE").Error
	})
	return result, err
}

func SetStatus(ctx context.Context, db *gorm.DB, slug, status, operator string) error {
	if !ValidSlug(slug) || (status != "ACTIVE" && status != "SUSPENDED") || strings.TrimSpace(operator) == "" {
		return errors.New("invalid tenant status input")
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tenantLock(tx, slug); err != nil {
			return err
		}
		var t Tenant
		if err := tx.Where("slug = ?", slug).Take(&t).Error; err != nil {
			return err
		}
		if err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtextextended(?, 0))`, "estude:tenant-id:"+t.ID.String()).Error; err != nil {
			return err
		}
		if err := tx.Model(&t).Update("status", status).Error; err != nil {
			return err
		}
		return tx.Exec(`INSERT INTO platform.tenant_audits (id, tenant_id, action, operator) VALUES (?, ?, ?, ?)`, uuid.New(), t.ID, fmt.Sprintf("STATUS:%s", status), operator).Error
	})
}
