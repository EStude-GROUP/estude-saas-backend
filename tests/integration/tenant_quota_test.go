package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/billing"
	"github.com/EStude-IUH/estude-backend/internal/modules/control"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/config"
	"github.com/EStude-IUH/estude-backend/internal/platform/database"
	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/EStude-IUH/estude-backend/internal/transport/httpapi"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestTenantQuota(t *testing.T) {
	dsn := os.Getenv("ESTUDE_TEST_OWNER_URL")
	if dsn == "" {
		t.Skip("run scripts/test-g01.sh")
	}
	u, err := url.Parse(dsn)
	must(t, err)
	if u.Path != "/estude_saas_test" || os.Getenv("ESTUDE_INTEGRATION_ISOLATED") != "1" {
		t.Fatal("refusing non-isolated database")
	}
	ctx := context.Background()
	owner, err := database.Open(dsn)
	must(t, err)
	defer database.Close(owner)
	must(t, tenancy.MigrateControl(ctx, owner))
	openRole := func(role, password string) *gorm.DB {
		v := *u
		v.User = url.UserPassword(role, password)
		db, err := database.Open(v.String())
		must(t, err)
		t.Cleanup(func() { database.Close(db) })
		return db
	}
	ctl := openRole("estude_control", "local_control_password")
	api := openRole("estude_api", "local_api_password")
	suffix := uuid.NewString()[:8]
	provision := func(slug string) tenancy.Tenant {
		tenant, err := tenancy.Provision(ctx, owner, tenancy.ProvisionInput{Slug: slug + suffix, Name: "Quota school", BaseDomain: "example.test", Operator: "fixture"}, func(tx *gorm.DB, _ tenancy.Tenant) error {
			return identity.Bootstrap(tx, "Admin", "admin", "Quota-Fixture-123!")
		})
		must(t, err)
		return tenant
	}
	a, b := provision("quota-a-"), provision("quota-b-")
	must(t, control.CreateOperator(owner, "quota-"+suffix, "Quota-Operator-123!"))
	svc := &control.Service{DB: ctl, Secret: strings.Repeat("quota-secret", 4), Issuer: "quota-test"}
	login, err := svc.Login(ctx, "quota-"+suffix, "Quota-Operator-123!")
	must(t, err)
	p, err := svc.Authenticate(ctx, login.AccessToken)
	must(t, err)
	router := (&httpapi.Server{DB: ctl, Control: svc, Config: config.Config{PlatformHost: "platform.localhost", Environment: "development"}}).Router()
	call := func(method string, body any, token, origin string) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			must(t, json.NewEncoder(&buf).Encode(body))
		}
		path := "/api/platform/v1/tenants/" + a.ID.String()
		if method == "GET" {
			path += "/quota"
		}
		r := httptest.NewRequest(method, "http://platform.localhost"+path, &buf)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", origin)
		if token != "" {
			r.AddCookie(&http.Cookie{Name: "estude_platform_session", Value: token})
		}
		out := httptest.NewRecorder()
		router.ServeHTTP(out, r)
		return out
	}
	check := func(rec *httptest.ResponseRecorder, want int) {
		t.Helper()
		if rec.Code != want {
			t.Fatalf("got %d want %d: %s", rec.Code, want, rec.Body.String())
		}
	}
	input := func(ai, email, storage, revision int64) control.TenantUpdateInput {
		return control.TenantUpdateInput{Quota: &control.TenantQuotaInput{Additional: map[string]int64{"ai_tokens": ai, "email_messages": email, "storage_bytes": storage}, ExpectedRevision: revision}}
	}
	quota := func(id uuid.UUID) control.TenantQuota { q, err := svc.TenantQuota(ctx, id); must(t, err); return q }
	subscription := func(id uuid.UUID) (control.Subscription, error) {
		var s control.Subscription
		err := ctl.Where("tenant_id=?", id).Take(&s).Error
		return s, err
	}
	base := quota(a.ID)
	store := tenancy.NewStore(api)
	reserve := func(tenant tenancy.Tenant, resource string, n int64, key string) (uuid.UUID, error) {
		var id uuid.UUID
		err := store.Within(ctx, tenant, func(tx *gorm.DB) error { var e error; id, e = saas.Reserve(tx, resource, n, key); return e })
		return id, err
	}

	t.Run("operator_boundary_validation_and_atomic_save", func(t *testing.T) {
		check(call("GET", nil, "", ""), 401)
		check(call("GET", nil, login.AccessToken, ""), 200)
		check(call("PUT", input(100, 2, 1024, 0), login.AccessToken, ""), 403)
		for _, in := range []control.TenantUpdateInput{input(-1, 0, 0, 0), input(1000000000001, 0, 0, 0)} {
			check(call("PUT", in, login.AccessToken, "http://platform.localhost"), 400)
		}
		invalid := input(0, 0, 0, 0)
		invalid.Quota.Additional["unknown"] = 1
		check(call("PUT", invalid, login.AccessToken, "http://platform.localhost"), 400)
		// A later failure rolls back the quota row and its audit/history together.
		in := input(100, 2, 1024, 0)
		in.Status = &control.StatusInput{Status: "SUSPENDED", ExpectedStatus: "SUSPENDED"}
		check(call("PUT", in, login.AccessToken, "http://platform.localhost"), 409)
		if quota(a.ID).Revision != 0 {
			t.Fatal("partial quota commit")
		}
		check(call("PUT", input(100, 2, 1024, 0), login.AccessToken, "http://platform.localhost"), 200)
		check(call("PUT", input(200, 2, 1024, 0), login.AccessToken, "http://platform.localhost"), 409)
		q := quota(a.ID)
		if q.Revision != 1 || q.Limits["ai_tokens"] != base.Limits["ai_tokens"]+100 || q.Limits["email_messages"] != base.Limits["email_messages"]+2 || q.Limits["storage_bytes"] != base.Limits["storage_bytes"]+1024 {
			t.Fatalf("bad effective limits: %+v", q)
		}
		if quota(b.ID).Limits["ai_tokens"] != base.Limits["ai_tokens"] {
			t.Fatal("addition changed another school")
		}
		for _, table := range []string{"platform.tenant_quota_history", "platform.operator_audits"} {
			var count int64
			query := ctl.Table(table).Where("tenant_id=?", a.ID)
			if strings.HasSuffix(table, "audits") {
				query = query.Where("action='QUOTA_UPDATE'")
			}
			must(t, query.Count(&count).Error)
			if count != 1 {
				t.Fatalf("%s count=%d", table, count)
			}
		}
		view, err := (&billing.Service{DB: api}).Overview(ctx, a.ID)
		must(t, err)
		if view.Subscription.Limits["ai_tokens"] != q.Limits["ai_tokens"] {
			t.Fatal("billing shows base instead of effective limit")
		}
	})

	t.Run("real_reservations_enforce_additions_and_usage_floor", func(t *testing.T) {
		for _, resource := range []string{"ai_tokens", "email_messages", "storage_bytes"} {
			limit := quota(a.ID).Limits[resource]
			id, err := reserve(a, resource, limit, "fill-"+resource)
			must(t, err)
			if _, err = reserve(a, resource, 1, "overflow-"+resource); err == nil {
				t.Fatal("accepted over effective limit", resource)
			}
			if _, err = reserve(b, resource, limit, "other-"+resource); err == nil {
				t.Fatal("other school received addition", resource)
			}
			// Reservations as well as captured usage form the minimum editable cap.
			if err = svc.UpdateTenant(ctx, p, a.ID, input(0, 0, 0, 1)); err == nil {
				t.Fatal("reduced below held quota")
			}
			must(t, store.Within(ctx, a, func(tx *gorm.DB) error { return saas.Settle(tx, id, true) }))
		}
		if err = svc.UpdateTenant(ctx, p, a.ID, input(0, 0, 0, 1)); err == nil {
			t.Fatal("reduced below used quota")
		}
		rec := call("PUT", input(0, 0, 0, 1), login.AccessToken, "http://platform.localhost")
		check(rec, 422)
		if !strings.Contains(rec.Body.String(), "đã dùng hoặc đang giữ") {
			t.Fatal("quota floor error is not actionable")
		}
	})

	t.Run("combined_update_cannot_bypass_manual_plan_lock", func(t *testing.T) {
		plan := uuid.New()
		must(t, owner.Exec(`INSERT INTO platform.plans(id,code,name,active) VALUES(?,?,?,true)`, plan, "quota-"+suffix, "Quota fixture").Error)
		for resource, limit := range base.Limits {
			must(t, owner.Exec(`INSERT INTO platform.plan_limits(plan_id,resource,max_amount) VALUES(?,?,?)`, plan, resource, limit-1).Error)
		}
		sub, err := subscription(a.ID)
		must(t, err)
		in := input(101, 3, 1025, 1)
		in.Subscription = &control.SubscriptionInput{PlanID: plan, Status: "ACTIVE", ExpectedRevision: sub.Revision}
		if err := svc.UpdateTenant(ctx, p, a.ID, in); !errors.Is(err, control.ErrManualPlanChange) {
			t.Fatal("combined update changed plan", err)
		}
		if quota(a.ID).Revision != 1 {
			t.Fatal("rejected plan update changed quota")
		}
		in.Subscription.PlanID = sub.PlanID
		must(t, svc.UpdateTenant(ctx, p, a.ID, in))
		q := quota(a.ID)
		if q.Revision != 2 || q.Limits["ai_tokens"] != base.Limits["ai_tokens"]+101 {
			t.Fatalf("final configuration not applied: %+v", q)
		}
		// Without changing additions, the existing subscription endpoint also uses them.
		must(t, svc.SetSubscription(ctx, p, a.ID, control.SubscriptionInput{PlanID: sub.PlanID, Status: "ACTIVE", ExpectedRevision: sub.Revision + 1}))
	})

	t.Run("revision_race_and_expired_cycle_keep_additions", func(t *testing.T) {
		var wg sync.WaitGroup
		results := make(chan error, 2)
		for i := int64(0); i < 2; i++ {
			wg.Add(1)
			go func(n int64) { defer wg.Done(); results <- svc.UpdateTenant(ctx, p, a.ID, input(200+n, 4, 2048, 2)) }(i)
		}
		wg.Wait()
		close(results)
		success := 0
		for err := range results {
			if err == nil {
				success++
			}
		}
		if success != 1 || quota(a.ID).Revision != 3 {
			t.Fatal("concurrent stale edits accepted", success)
		}
		c := provision("quota-renew-")
		must(t, svc.UpdateTenant(ctx, p, c.ID, input(200, 4, 2048, 0)))
		before := quota(c.ID)
		must(t, owner.Exec(`UPDATE platform.tenant_subscriptions SET period_start=current_date-32 WHERE tenant_id=?`, c.ID).Error)
		for _, resource := range []string{"ai_tokens", "storage_bytes"} {
			id, err := reserve(c, resource, before.Limits[resource], "old-cycle-"+resource)
			must(t, err)
			must(t, store.Within(ctx, c, func(tx *gorm.DB) error { return saas.Settle(tx, id, true) }))
		}
		must(t, owner.Exec(`UPDATE platform.tenant_subscriptions SET period_end=now()-interval '1 day' WHERE tenant_id=?`, c.ID).Error)
		sub, err := subscription(c.ID)
		must(t, err)
		must(t, svc.Renew(ctx, p, c.ID, control.RenewInput{PeriodStart: time.Now().UTC().Format("2006-01-02"), PeriodEnd: time.Now().Add(30 * 24 * time.Hour), ExpectedRevision: sub.Revision}))
		if quota(c.ID).Additional["ai_tokens"] != before.Additional["ai_tokens"] {
			t.Fatal("renewal discarded addition")
		}
		_, err = reserve(c, "ai_tokens", before.Limits["ai_tokens"], "new-cycle")
		must(t, err)
		if _, err = reserve(c, "storage_bytes", before.Limits["storage_bytes"], "storage-lifetime"); err == nil {
			t.Fatal("renewal reset storage usage")
		}
	})

	t.Run("restricted_roles_cannot_bypass_operator_function", func(t *testing.T) {
		for _, db := range []*gorm.DB{ctl, api} {
			if err := db.Exec(`UPDATE platform.tenant_quota_additions SET ai_tokens=999 WHERE tenant_id=?`, a.ID).Error; err == nil {
				t.Fatal("runtime directly changed quota")
			}
		}
		if err := ctl.Exec(`SELECT platform.console_set_quota_additions(?,999,0,0,3,?,NULL,NULL,NULL)`, a.ID, uuid.New()).Error; err == nil {
			t.Fatal("unauthenticated SQL write")
		}
		if err := api.Exec(`SELECT platform.console_set_quota_additions(?,999,0,0,3,?,NULL,NULL,NULL)`, a.ID, p.Session.ID).Error; err == nil {
			t.Fatal("API role can edit quotas")
		}
		if err := store.Within(ctx, b, func(tx *gorm.DB) error { return tx.Exec(`SELECT * FROM platform.tenant_quota_additions`).Error }); err == nil {
			t.Fatal("tenant role can read other school additions")
		}
		// Bonus values cannot introduce resources absent from the plan.
		empty := uuid.New()
		must(t, owner.Exec(`INSERT INTO platform.plans(id,code,name,active) VALUES(?,?,?,true)`, empty, "empty-"+suffix, "No resources").Error)
		sub, err := subscription(b.ID)
		must(t, err)
		in := input(100, 100, 100, 0)
		in.Subscription = &control.SubscriptionInput{PlanID: empty, Status: "ACTIVE", ExpectedRevision: sub.Revision}
		if err := svc.UpdateTenant(ctx, p, b.ID, in); !errors.Is(err, control.ErrManualPlanChange) {
			t.Fatal("manual plan replacement accepted", err)
		}
		// Owner fixture installs a plan without resources.
		must(t, owner.Exec(`UPDATE platform.tenant_subscriptions SET plan_id=? WHERE tenant_id=?`, empty, b.ID).Error)
		must(t, svc.UpdateTenant(ctx, p, b.ID, in))
		if _, err := reserve(b, "email_messages", 1, "missing-resource"); err == nil {
			t.Fatal("addition introduced missing resource")
		}
	})
}
