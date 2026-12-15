package integration

import (
	"context"
	"net/url"
	"os"
	"strings"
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

func TestParentLinksOrderingAndReactivation(t *testing.T) {
	dsn := os.Getenv("ESTUDE_TEST_OWNER_URL")
	if dsn == "" {
		t.Skip("run ESTUDE_TEST_RUN=TestParentLinksOrderingAndReactivation bash scripts/test-g01.sh")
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
	tenant := provision(t, owner, "parent-links-"+uuid.NewString()[:8], "Parent links fixture")
	runtimeURL := *parsed
	runtimeURL.User = url.UserPassword("estude_api", "local_api_password")
	runtime, err := database.Open(runtimeURL.String())
	must(t, err)
	defer database.Close(runtime)
	store := tenancy.NewStore(runtime)
	cfg := config.Config{JWTSecret: strings.Repeat("parent-links-", 5), JWTIssuer: "fixture", JWTAudience: "school", AccessTTL: time.Hour, SessionTTL: time.Hour}
	ids := &identity.Service{Store: store, Config: cfg, Tokens: security.Tokens{Config: cfg}}
	login, err := ids.Login(ctx, tenant, "admin", "admin", password, "fixture", "127.0.0.1")
	must(t, err)
	admin, err := ids.Authenticate(ctx, tenant, login.AccessToken)
	must(t, err)
	users := map[string]identity.User{}
	must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
		for _, name := range []string{"parent", "active", "pending", "revoked"} {
			role := "STUDENT"
			if name == "parent" {
				role = "PARENT"
			}
			u, err := identity.CreateUser(tx, name, name, password, role)
			if err != nil {
				return err
			}
			users[name] = u
		}
		return nil
	}))
	ac := &academic.Service{Store: store}
	create := func(name string) academic.LinkResult {
		t.Helper()
		result, err := ac.CreateLinks(ctx, tenant, admin, academic.LinkInput{ParentID: users["parent"].ID, StudentIDs: []uuid.UUID{users[name].ID}, RelationshipType: "MOTHER"})
		must(t, err)
		return result
	}
	create("active")
	create("revoked")
	must(t, ac.ChangeLink(ctx, tenant, admin, users["parent"].ID, users["revoked"].ID, "REVOKED", academic.LinkMetadata{}))
	_, err = ac.LinkSettings(ctx, tenant, admin, ptr(true))
	must(t, err)
	create("pending")
	var old academic.Link
	must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
		// The revoked record is newest, but must be last across page boundaries.
		for index, name := range []string{"active", "pending", "revoked"} {
			if err := tx.Model(&academic.Link{}).Where("student_id=?", users[name].ID).Update("created_at", time.Date(2026, 11, index+1, 0, 0, 0, 0, time.UTC)).Error; err != nil {
				return err
			}
		}
		return tx.Where("student_id=?", users["revoked"].ID).Take(&old).Error
	}))
	for index, status := range []string{"PENDING", "ACTIVE", "REVOKED"} {
		result, err := ac.Links(ctx, tenant, admin, academic.LinkFilter{Page: index + 1, Limit: 1})
		must(t, err)
		if result.Meta.Total != 3 || len(result.Items) != 1 || result.Items[0].Status != status {
			t.Fatalf("page %d: expected %s, got %+v", index+1, status, result)
		}
	}
	for _, status := range []string{"ACTIVE", "REVOKED"} {
		result, err := ac.Links(ctx, tenant, admin, academic.LinkFilter{Page: 1, Limit: 20, Status: status})
		must(t, err)
		if result.Meta.Total != 1 || len(result.Items) != 1 || result.Items[0].Status != status {
			t.Fatalf("filter %s: %+v", status, result)
		}
	}
	result := create("revoked")
	if result.Status != "PENDING" || len(result.CreatedStudentIDs) != 1 {
		t.Fatalf("reactivation must respect approval settings: %+v", result)
	}
	must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
		var restored academic.Link
		if err := tx.Where("student_id=?", users["revoked"].ID).Take(&restored).Error; err != nil {
			return err
		}
		if restored.ID != old.ID || restored.Revision != old.Revision+1 || restored.RevokedAt != nil {
			t.Fatalf("reactivation must reuse the old record: %+v", restored)
		}
		return nil
	}))
	duplicate := create("revoked")
	if len(duplicate.CreatedStudentIDs) != 0 || len(duplicate.DuplicateStudentIDs) != 1 {
		t.Fatalf("pending link must remain duplicate: %+v", duplicate)
	}
}
