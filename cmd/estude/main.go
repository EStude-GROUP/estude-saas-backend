package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/control"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/config"
	"github.com/EStude-IUH/estude-backend/internal/platform/database"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/mailer"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"gorm.io/gorm"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "estude:", err)
		os.Exit(1)
	}
}
func run() error {
	if len(os.Args) < 2 {
		return errors.New("commands: migrate-control, migrate-tenants, tenant-create, tenant-list, tenant-status, user-create, operator-create, job-list, job-replay, mail-resolve")
	}
	flags := flag.NewFlagSet("estude", flag.ContinueOnError)
	slug := flags.String("slug", "", "tenant slug")
	name := flags.String("name", "", "tenant/user display name")
	base := flags.String("base-domain", "", "tenant portal base domain (defaults to SaaS domain settings)")
	account := flags.String("account", "", "administrator/user account name")
	role := flags.String("role", "STUDENT", "user role")
	status := flags.String("status", "", "ACTIVE or SUSPENDED")
	eventID := flags.String("event-id", "", "event UUID")
	deliveryID := flags.String("delivery-id", "", "mail delivery UUID")
	reason := flags.String("reason", "", "operator reason, 10-500 characters")
	delivered := flags.Bool("delivered", false, "provider confirmed mail acceptance")
	operator := flags.String("operator", "", "operator identity for platform audit")
	if err := flags.Parse(os.Args[2:]); err != nil {
		return err
	}
	dsn, err := config.DatabaseDSN("MIGRATION_")
	if err != nil {
		return err
	}
	db, err := database.Open(dsn)
	if err != nil {
		return err
	}
	defer database.Close(db)
	ctx := context.Background()
	switch os.Args[1] {
	case "operator-create":
		password := os.Getenv("BOOTSTRAP_OPERATOR_PASSWORD")
		if password == "" {
			return errors.New("BOOTSTRAP_OPERATOR_PASSWORD required")
		}
		return db.Transaction(func(tx *gorm.DB) error { return control.CreateOperator(tx, *account, password) })
	case "job-list", "job-replay", "mail-resolve":
		if !tenancy.ValidSlug(*slug) {
			return errors.New("valid tenant slug required")
		}
		var tenant tenancy.Tenant
		if err := db.Where("slug=? AND status='ACTIVE'", *slug).Take(&tenant).Error; err != nil {
			return err
		}
		store := tenancy.NewStore(db)
		if os.Args[1] == "job-list" {
			var rows []struct {
				ID             uuid.UUID  `json:"eventId"`
				AggregateID    uuid.UUID  `json:"aggregateId"`
				EventType      string     `json:"type"`
				Consumer       string     `json:"consumer"`
				PayloadVersion int        `json:"payloadVersion"`
				OperationID    uuid.UUID  `json:"operationId"`
				OccurredAt     time.Time  `json:"occurredAt"`
				DeadLetterAt   *time.Time `json:"deadLetterAt"`
				LastErrorCode  *string    `json:"lastErrorCode"`
			}
			if err := store.Within(ctx, tenant, func(tx *gorm.DB) error {
				return tx.Table("outbox_events").Select("id,aggregate_id,event_type,consumer,payload_version,operation_id,occurred_at,dead_letter_at,last_error_code").Where("dead_letter_at IS NOT NULL OR NOT EXISTS(SELECT 1 FROM consumed_events i WHERE i.event_id=outbox_events.id AND i.consumer=outbox_events.consumer)").Order("occurred_at DESC,id").Limit(100).Find(&rows).Error
			}); err != nil {
				return err
			}
			return json.NewEncoder(os.Stdout).Encode(rows)
		}
		if os.Args[1] == "mail-resolve" {
			id, err := uuid.Parse(*deliveryID)
			if err != nil {
				return err
			}
			return (&mailer.Service{Store: store}).Resolve(ctx, tenant, id, *delivered, *operator, *reason)
		}
		id, err := uuid.Parse(*eventID)
		if err != nil {
			return err
		}
		address := os.Getenv("REDIS_URL")
		if address == "" {
			return errors.New("REDIS_URL required")
		}
		cache, _, err := jobs.Redis(address)
		if err != nil {
			return err
		}
		defer cache.Close()
		return jobs.Replay(ctx, store, tenant, asynq.NewInspectorFromRedisClient(cache), id, *operator, *reason)
	case "migrate-control":
		return tenancy.MigrateControl(ctx, db)
	case "migrate-tenants":
		return tenancy.UpgradeAll(ctx, db)
	case "tenant-create":
		password := os.Getenv("BOOTSTRAP_ADMIN_PASSWORD")
		if password == "" {
			return errors.New("BOOTSTRAP_ADMIN_PASSWORD is required; do not pass passwords in command arguments")
		}
		if *base == "" {
			settings, err := (&control.Service{DB: db, DefaultBaseDomain: os.Getenv("BASE_DOMAIN")}).DomainSettings(ctx)
			if err != nil {
				return err
			}
			*base = settings.BaseDomain
		}
		tenant, err := tenancy.Provision(ctx, db, tenancy.ProvisionInput{Slug: *slug, Name: *name, BaseDomain: *base, Operator: *operator}, func(tx *gorm.DB, t tenancy.Tenant) error {
			return identity.Bootstrap(tx, "Quản trị "+*name, *account, password)
		})
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(tenant)
	case "tenant-list":
		var result []tenancy.Tenant
		if err := db.Order("created_at").Find(&result).Error; err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(result)
	case "tenant-status":
		return tenancy.SetStatus(ctx, db, *slug, *status, *operator)
	case "user-create":
		if !tenancy.ValidSlug(*slug) || strings.TrimSpace(*operator) == "" {
			return errors.New("valid --slug and --operator are required")
		}
		var tenant tenancy.Tenant
		if err := db.Where("slug = ? AND status = 'ACTIVE'", *slug).Take(&tenant).Error; err != nil {
			return err
		}
		password := os.Getenv("BOOTSTRAP_USER_PASSWORD")
		if password == "" {
			return errors.New("BOOTSTRAP_USER_PASSWORD is required")
		}
		return db.Transaction(func(tx *gorm.DB) error {
			if tenant.SchemaName != tenancy.Schema(tenant.ID) {
				return tenancy.ErrUnavailable
			}
			if err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtextextended(?, 0))`, "estude:tenant-id:"+tenant.ID.String()).Error; err != nil {
				return err
			}
			// Recheck after acquiring the lifecycle lock.
			var current tenancy.Tenant
			if err := tx.Where("id = ? AND status = 'ACTIVE'", tenant.ID).Take(&current).Error; err != nil {
				return err
			}
			if err := tx.Exec(`SELECT set_config('search_path', ?, true)`, `"`+tenant.SchemaName+`", pg_catalog, pg_temp`).Error; err != nil {
				return err
			}
			user, err := identity.CreateUser(tx, *name, *account, password, *role)
			if err != nil {
				return err
			}
			if err := tx.Exec(`INSERT INTO platform.tenant_audits (id, tenant_id, action, operator) VALUES (gen_random_uuid(), ?, 'USER_CREATE', ?)`, tenant.ID, *operator).Error; err != nil {
				return err
			}
			return json.NewEncoder(os.Stdout).Encode(user)
		})
	default:
		return errors.New("unknown command")
	}
}
