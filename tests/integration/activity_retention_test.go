package integration

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/config"
	"github.com/EStude-IUH/estude-backend/internal/platform/database"
	"github.com/EStude-IUH/estude-backend/internal/platform/security"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestActivityLogRetention(t *testing.T) {
	dsn := os.Getenv("ESTUDE_TEST_OWNER_URL")
	if dsn == "" {
		t.Skip("run ESTUDE_TEST_RUN=TestActivityLogRetention bash scripts/test-g01.sh")
	}
	parsed, err := url.Parse(dsn)
	if err != nil || parsed.Path != "/estude_saas_test" || os.Getenv("ESTUDE_INTEGRATION_ISOLATED") != "1" {
		t.Fatal("requires isolated fixture")
	}
	ctx := context.Background()
	owner, err := database.Open(dsn)
	must(t, err)
	defer database.Close(owner)
	must(t, tenancy.MigrateControl(ctx, owner))
	tenant := provision(t, owner, "journal-"+uuid.NewString()[:8], "Journal fixture")
	other := provision(t, owner, "journal-other-"+uuid.NewString()[:8], "Other school")
	runtimeURL := *parsed
	runtimeURL.User = url.UserPassword("estude_api", "local_api_password")
	runtime, err := database.Open(runtimeURL.String())
	must(t, err)
	defer database.Close(runtime)
	store := tenancy.NewStore(runtime)
	cfg := config.Config{JWTSecret: strings.Repeat("journal-fixture-", 4), JWTIssuer: "fixture", JWTAudience: "school", AccessTTL: time.Hour, SessionTTL: time.Hour}
	ids := &identity.Service{Store: store, Config: cfg, Tokens: security.Tokens{Config: cfg}}
	login, err := ids.Login(ctx, tenant, "admin", "admin", password, "fixture", "127.0.0.1")
	must(t, err)
	admin, err := ids.Authenticate(ctx, tenant, login.AccessToken)
	must(t, err)
	ac := &academic.Service{Store: store}
	now := time.Now().UTC().Truncate(time.Microsecond)
	insert := func(tx *gorm.DB, id uuid.UUID, at time.Time) error {
		return tx.Exec(`INSERT INTO identity_audits(id,actor_id,target_id,action,created_at) VALUES(?,?,?,'ACCOUNT_PROFILE_ADMIN_UPDATED',?)`, id, admin.User.ID, admin.User.ID, at).Error
	}
	insertSystem := func(tx *gorm.DB, id uuid.UUID, at time.Time) error {
		return tx.Exec(`INSERT INTO identity_audits(id,actor_id,target_id,action,created_at) VALUES(?,NULL,?,'PASSWORD_RESET_BY_SAAS',?)`, id, admin.User.ID, at).Error
	}
	old, boundary, recent := uuid.New(), uuid.New(), uuid.New()
	must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
		for id, at := range map[uuid.UUID]time.Time{old: now.Add(-31 * 24 * time.Hour), boundary: now.Add(-30 * 24 * time.Hour), recent: now.Add(-time.Hour)} {
			if err := insert(tx, id, at); err != nil {
				return err
			}
		}
		return insertSystem(tx, uuid.New(), now.Add(-31*24*time.Hour))
	}))
	// Recreate a pre-036 schema inside this isolated fixture, retaining the
	// original audits, then exercise the real upgrade/backfill and grants.
	must(t, owner.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`SELECT set_config('search_path',?,true)`, `"`+tenant.SchemaName+`",pg_catalog,pg_temp`).Error; err != nil {
			return err
		}
		for _, table := range []string{"academic_audits", "identity_audits", "course_offering_audits", "permission_policy_audits", "grade_record_audits", "parent_student_link_audits", "attendance_audits"} {
			if err := tx.Exec(`DROP TRIGGER activity_log_capture ON ` + table).Error; err != nil {
				return err
			}
		}
		if err := tx.Exec(`DROP FUNCTION capture_activity_log_entry(); DROP TABLE activity_log_entries,activity_log_retention`).Error; err != nil {
			return err
		}
		return tx.Exec(`DELETE FROM schema_migrations WHERE version='tenant/036_activity_log_retention.sql'`).Error
	}))
	must(t, tenancy.UpgradeAll(ctx, owner))
	// Capture must also accept platform/system actions after the upgrade,
	// without inventing a tenant actor or blocking the business transaction.
	must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
		return insertSystem(tx, uuid.New(), now.Add(-30*time.Minute))
	}))
	// A failed business transaction must not leave a journal entry behind.
	rolledBack := uuid.New()
	err = store.Within(ctx, tenant, func(tx *gorm.DB) error {
		if err := insert(tx, rolledBack, now); err != nil {
			return err
		}
		return errors.New("rollback fixture")
	})
	if err == nil {
		t.Fatal("expected rollback")
	}
	journal, err := ac.ActivityLog(ctx, tenant, admin, academic.ActivityFilter{Source: "ACCOUNT", Limit: 20})
	must(t, err)
	if journal.Total != 5 {
		t.Fatalf("journal capture changed its contract: %+v", journal)
	}
	var systemEntries int
	for _, item := range journal.Items {
		if item.Target == "" {
			t.Fatal("journal target is missing", item)
		}
		if item.Action == "PASSWORD_RESET_BY_SAAS" {
			systemEntries++
			if item.ActorName != "" {
				t.Fatal("system action was attributed to a tenant user", item)
			}
		} else if item.ActorName == "" {
			t.Fatal("tenant actor is missing", item)
		}
	}
	if systemEntries != 2 {
		t.Fatal("system entries must survive both backfill and live capture", systemEntries)
	}
	deleted, err := ac.CleanupActivityLog(ctx, tenant, now)
	must(t, err)
	if deleted != 0 {
		t.Fatal("cleanup ran before its initial 30-day due date")
	}
	must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
		return tx.Table("activity_log_retention").Where("id=1").Update("next_run_at", now).Error
	}))
	must(t, store.Within(ctx, other, func(tx *gorm.DB) error {
		return tx.Exec(`INSERT INTO activity_log_entries(source,id,action,actor_id,created_at) VALUES('ACCOUNT',?,'ACCOUNT_CREATED',?,?)`, uuid.New(), uuid.New(), now.Add(-90*24*time.Hour)).Error
	}))
	var workers sync.WaitGroup
	results := make(chan int64, 2)
	cleanupErrors := make(chan error, 2)
	for range 2 {
		workers.Add(1)
		go func() {
			defer workers.Done()
			n, err := ac.CleanupActivityLog(ctx, tenant, now)
			results <- n
			cleanupErrors <- err
		}()
	}
	workers.Wait()
	close(results)
	close(cleanupErrors)
	deleted = 0
	for n := range results {
		deleted += n
	}
	for err := range cleanupErrors {
		must(t, err)
	}
	if deleted != 2 {
		t.Fatalf("concurrent workers must delete only the two expired entries, got %d", deleted)
	}
	journal, err = ac.ActivityLog(ctx, tenant, admin, academic.ActivityFilter{Source: "ACCOUNT", Limit: 20})
	must(t, err)
	if journal.Total != 3 {
		t.Fatalf("entries exactly 30 days old and newer must remain: %+v", journal)
	}
	must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
		var count int64
		if err := tx.Table("identity_audits").Count(&count).Error; err != nil {
			return err
		}
		if count != 5 {
			t.Fatal("business audit history was deleted")
		}
		return nil
	}))
	must(t, store.Within(ctx, other, func(tx *gorm.DB) error {
		var count int64
		if err := tx.Table("activity_log_entries").Count(&count).Error; err != nil {
			return err
		}
		if count != 1 {
			t.Fatal("another tenant's journal was affected")
		}
		return nil
	}))
	// A fresh service represents a restarted worker; it must honor the due date.
	restarted := &academic.Service{Store: store}
	deleted, err = restarted.CleanupActivityLog(ctx, tenant, now.Add(29*24*time.Hour))
	must(t, err)
	if deleted != 0 {
		t.Fatal("cleanup repeated before 30 days")
	}
	deleted, err = restarted.CleanupActivityLog(ctx, tenant, now.Add(30*24*time.Hour))
	must(t, err)
	if deleted != 3 {
		t.Fatalf("next due cleanup should delete the newly expired entries, got %d", deleted)
	}

	// Batches resume without advancing the due date until cleanup is complete.
	next := now.Add(60 * 24 * time.Hour)
	must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
		return tx.Exec(`INSERT INTO activity_log_entries(source,id,action,actor_id,created_at)
 SELECT 'ACADEMIC',gen_random_uuid(),'class.save',?,? FROM generate_series(1,1001)`, admin.User.ID, next.Add(-31*24*time.Hour)).Error
	}))
	for _, want := range []int64{1000, 1, 0} {
		deleted, err = restarted.CleanupActivityLog(ctx, tenant, next)
		must(t, err)
		if deleted != want {
			t.Fatalf("batch deleted %d, want %d", deleted, want)
		}
	}
}
