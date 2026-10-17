package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/control"
	"github.com/EStude-IUH/estude-backend/internal/platform/config"
	"github.com/EStude-IUH/estude-backend/internal/platform/database"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/EStude-IUH/estude-backend/internal/transport/httpapi"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"gorm.io/gorm"
)

func TestSaaSConsole(t *testing.T) {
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
	ctlURL := *u
	ctlURL.User = url.UserPassword("estude_control", "local_control_password")
	ctl, err := database.Open(ctlURL.String())
	must(t, err)
	defer database.Close(ctl)
	cache, queueOpt, err := jobs.Redis(os.Getenv("ESTUDE_TEST_REDIS_URL"))
	must(t, err)
	defer cache.Close()
	account := "console." + uuid.NewString()[:8]
	must(t, owner.Transaction(func(tx *gorm.DB) error { return control.CreateOperator(tx, account, password) }))
	inspector := asynq.NewInspector(queueOpt)
	defer inspector.Close()
	svc := &control.Service{Inspector: inspector, DB: ctl, Secret: strings.Repeat("console-secret-", 3), Issuer: "console-test"}
	cfg := config.Config{Environment: "development", PlatformHost: "platform.localhost"}
	router := (&httpapi.Server{Config: cfg, DB: ctl, Redis: cache, Control: svc}).Router()
	call := func(method, path string, body any, cookie *http.Cookie, origin, host string) *httptest.ResponseRecorder {
		var content bytes.Buffer
		if body != nil {
			must(t, json.NewEncoder(&content).Encode(body))
		}
		req := httptest.NewRequest(method, "http://"+host+"/api/platform/v1"+path, &content)
		req.Host = host
		req.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	check := func(rec *httptest.ResponseRecorder, want int) {
		t.Helper()
		if rec.Code != want {
			t.Fatalf("got %d want %d: %s", rec.Code, want, rec.Body.String())
		}
	}
	origin := "http://platform.localhost"
	var cookie *http.Cookie
	var request control.ProvisionRequest
	slug := "console-" + uuid.NewString()[:8]
	t.Run("operator_cookie_origin_host_and_auth_boundary", func(t *testing.T) {
		rec := call("POST", "/login", map[string]string{"accountName": account, "password": password}, nil, origin, "platform.localhost")
		check(rec, 200)
		cookies := rec.Result().Cookies()
		if len(cookies) != 1 {
			t.Fatal("missing independent cookie")
		}
		cookie = cookies[0]
		if !cookie.HttpOnly || cookie.Domain != "" || cookie.Path != "/api/platform/v1" || cookie.SameSite != http.SameSiteStrictMode {
			t.Fatal("unsafe platform cookie")
		}
		check(call("GET", "/me", nil, cookie, "", "platform.localhost"), 200)
		check(call("GET", "/me", nil, nil, "", "platform.localhost"), 401)
		check(call("GET", "/me", nil, cookie, "", "admin.demo-school.localhost"), 404)
		check(call("POST", "/logout", nil, cookie, "", "platform.localhost"), 403)
		check(call("POST", "/logout", nil, cookie, "http://admin.demo-school.localhost", "platform.localhost"), 403)
	})
	t.Run("onboarding_validation_queue_privacy_and_atomic_worker", func(t *testing.T) {
		check(call("POST", "/tenants", control.ProvisionInput{Slug: "platform", Name: "Invalid", AdminAccount: "admin", AdminPassword: password}, cookie, origin, "platform.localhost"), 400)
		rec := call("POST", "/tenants", control.ProvisionInput{Slug: slug, Name: "Console School", AdminAccount: "admin", AdminPassword: password}, cookie, origin, "platform.localhost")
		check(rec, 202)
		var envelope struct{ Data control.ProvisionRequest }
		must(t, json.Unmarshal(rec.Body.Bytes(), &envelope))
		request = envelope.Data
		if request.ID == uuid.Nil || request.Status != "PENDING" || strings.Contains(rec.Body.String(), "password") {
			t.Fatal("unsafe request response")
		}
		var stored control.ProvisionRequest
		must(t, owner.Where("id=?", request.ID).Take(&stored).Error)
		if stored.PasswordHash == nil || !strings.HasPrefix(*stored.PasswordHash, "$argon2id$") {
			t.Fatal("password must be hashed before persistence")
		}
		var hidden string
		if err := ctl.Raw(`SELECT password_hash FROM platform.provision_requests WHERE id=?`, request.ID).Scan(&hidden).Error; err == nil {
			t.Fatal("control can retrieve pending credential")
		}
		var wg sync.WaitGroup
		errs := make(chan error, 2)
		for range 2 {
			wg.Add(1)
			go func() { defer wg.Done(); _, err := control.ProcessProvision(ctx, owner, "localhost"); errs <- err }()
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			must(t, err)
		}
		must(t, owner.Where("id=?", request.ID).Take(&stored).Error)
		if stored.Status != "SUCCEEDED" || stored.TenantID == nil || stored.PasswordHash != nil {
			t.Fatal("provision not committed/credential not erased")
		}
		request = stored
		var tenant tenancy.Tenant
		must(t, owner.Where("id=?", *request.TenantID).Take(&tenant).Error)
		var n int64
		must(t, owner.Table(`"`+tenant.SchemaName+`".users`).Where("account_name='admin' AND role='ADMIN'").Count(&n).Error)
		if n != 1 {
			t.Fatal("missing initial administrator")
		}
		check(call("POST", "/tenants", control.ProvisionInput{Slug: slug, Name: "Duplicate School", AdminAccount: "admin", AdminPassword: password}, cookie, origin, "platform.localhost"), 409)
	})
	t.Run("directory_search_pagination_plan_detail_usage_and_audit", func(t *testing.T) {
		rec := call("GET", "/tenants?q="+slug+"&limit=1&offset=0", nil, cookie, "", "platform.localhost")
		check(rec, 200)
		if rec.Header().Get("X-Total-Count") != "1" || !strings.Contains(rec.Body.String(), slug) {
			t.Fatal("directory filter/count wrong")
		}
		check(call("GET", "/tenants?limit=101", nil, cookie, "", "platform.localhost"), 400)
		for _, path := range []string{"/overview", "/plans", "/provision-requests", "/audits", "/tenants/" + request.TenantID.String(), "/tenants/" + request.TenantID.String() + "/usage"} {
			rec := call("GET", path, nil, cookie, "", "platform.localhost")
			check(rec, 200)
			if strings.Contains(rec.Body.String(), "passwordHash") || strings.Contains(rec.Body.String(), "$argon2id$") {
				t.Fatal("credential leak")
			}
			if path == "/plans" && !strings.Contains(rec.Body.String(), "storage_bytes") {
				t.Fatal("plan limits missing")
			}
		}
		var n int64
		must(t, owner.Table("platform.operator_audits").Where("operation_id=? AND action='TENANT_PROVISION_SUCCEEDED'", request.ID).Count(&n).Error)
		if n != 1 {
			t.Fatal("worker audit missing or duplicated")
		}
	})
	t.Run("domain_settings_snapshot_validation_privileges_and_existing_domains", func(t *testing.T) {
		read := func() control.DomainSettings {
			rec := call("GET", "/domain-settings", nil, cookie, "", "platform.localhost")
			check(rec, 200)
			var envelope struct{ Data control.DomainSettings }
			must(t, json.Unmarshal(rec.Body.Bytes(), &envelope))
			return envelope.Data
		}
		settings := read()
		if settings.BaseDomain != "localhost" {
			t.Fatal("initial default", settings)
		}
		check(call("GET", "/domain-settings", nil, nil, "", "platform.localhost"), 401)
		check(call("PUT", "/domain-settings", control.DomainSettingsInput{BaseDomain: "schools.example.test", ExpectedRevision: settings.Revision}, cookie, "", "platform.localhost"), 403)
		for _, bad := range []string{"https://schools.example.test", "*.example.test", "example.test:443", "example.test/path", "127.0.0.1", "bad..test"} {
			check(call("PUT", "/domain-settings", control.DomainSettingsInput{BaseDomain: bad, ExpectedRevision: settings.Revision}, cookie, origin, "platform.localhost"), 400)
			check(call("POST", "/tenants", control.ProvisionInput{Slug: "bad-domain", Name: "Bad domain", BaseDomain: bad, AdminAccount: "admin", AdminPassword: password}, cookie, origin, "platform.localhost"), 400)
		}
		update := control.DomainSettingsInput{BaseDomain: " Schools.Example.Test. ", ExpectedRevision: settings.Revision}
		check(call("PUT", "/domain-settings", update, cookie, origin, "platform.localhost"), 200)
		check(call("PUT", "/domain-settings", update, cookie, origin, "platform.localhost"), 409)
		settings = read()
		if settings.BaseDomain != "schools.example.test" || settings.Revision != update.ExpectedRevision+1 {
			t.Fatal("settings not saved", settings)
		}
		p, err := svc.Authenticate(ctx, cookie.Value)
		must(t, err)
		pending, err := svc.RequestTenant(ctx, p, control.ProvisionInput{Slug: "domain-" + uuid.NewString()[:8], Name: "Domain School", AdminAccount: "admin", AdminPassword: password})
		must(t, err)
		if pending.BaseDomain == nil || *pending.BaseDomain != settings.BaseDomain {
			t.Fatal("missing immutable domain snapshot")
		}
		check(call("PUT", "/domain-settings", control.DomainSettingsInput{BaseDomain: "next.example.test", ExpectedRevision: settings.Revision}, cookie, origin, "platform.localhost"), 200)
		_, err = control.ProcessProvision(ctx, owner, "worker-fallback.example.test")
		must(t, err)
		must(t, owner.Where("id=?", pending.ID).Take(&pending).Error)
		if pending.Status != "SUCCEEDED" || pending.TenantID == nil {
			t.Fatal("provision failed", pending.Status)
		}
		for _, portal := range []string{"admin", "teacher", "student", "parent"} {
			resolved, err := tenancy.NewStore(owner).Resolve(ctx, portal+"."+pending.Slug+".schools.example.test", "")
			must(t, err)
			if resolved.Tenant.ID != *pending.TenantID || resolved.Portal != portal {
				t.Fatal("wrong tenant/portal", resolved)
			}
		}
		if _, err := tenancy.NewStore(owner).Resolve(ctx, "admin."+pending.Slug+".next.example.test", ""); err == nil {
			t.Fatal("queued request used changed defaults")
		}
		_, err = tenancy.NewStore(owner).Resolve(ctx, "admin."+slug+".localhost", "")
		must(t, err)
		explicit, err := svc.RequestTenant(ctx, p, control.ProvisionInput{Slug: "override-" + uuid.NewString()[:8], Name: "Custom Domain School", BaseDomain: "own.example.test", AdminAccount: "admin", AdminPassword: password})
		must(t, err)
		_, err = control.ProcessProvision(ctx, owner, "localhost")
		must(t, err)
		_, err = tenancy.NewStore(owner).Resolve(ctx, "admin."+explicit.Slug+".own.example.test", "")
		must(t, err)
		legacy, err := svc.RequestTenant(ctx, p, control.ProvisionInput{Slug: "legacy-" + uuid.NewString()[:8], Name: "Previously Queued School", AdminAccount: "admin", AdminPassword: password})
		must(t, err)
		// A NULL snapshot represents a request created before control migration 007.
		must(t, owner.Exec(`UPDATE platform.provision_requests SET base_domain=NULL WHERE id=?`, legacy.ID).Error)
		_, err = control.ProcessProvision(ctx, owner, "legacy.example.test")
		must(t, err)
		_, err = tenancy.NewStore(owner).Resolve(ctx, "admin."+legacy.Slug+".legacy.example.test", "")
		must(t, err)
		cliSlug := "cli-" + uuid.NewString()[:8]
		cmd := exec.Command("go", "run", "../../cmd/estude", "tenant-create", "--slug", cliSlug, "--name", "CLI Domain School", "--account", "admin", "--operator", "domain-test")
		cmd.Env = append(os.Environ(), "MIGRATION_DATABASE_URL="+dsn, "BASE_DOMAIN=ignored-fallback.example.test", "BOOTSTRAP_ADMIN_PASSWORD="+password)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("CLI tenant creation failed: %v: %s", err, output)
		}
		_, err = tenancy.NewStore(owner).Resolve(ctx, "admin."+cliSlug+".next.example.test", "")
		must(t, err)
		if err := ctl.Exec(`UPDATE platform.domain_settings SET base_domain='hijack.example.test'`).Error; err == nil {
			t.Fatal("control has direct domain settings write")
		}
		if err := ctl.Exec(`INSERT INTO platform.tenant_domains(hostname,tenant_id,portal) VALUES('hijack.example.test',?,'admin')`, request.TenantID).Error; err == nil {
			t.Fatal("control has direct tenant domain write")
		}
		if err := ctl.Exec(`SELECT platform.console_set_domain_settings('hijack.example.test',0,?)`, uuid.New()).Error; err == nil {
			t.Fatal("domain settings accepted fabricated session")
		}
		var count int64
		must(t, owner.Table("platform.domain_settings_history").Count(&count).Error)
		if count != 2 {
			t.Fatal("missing settings history", count)
		}
		must(t, owner.Table("platform.operator_audits").Where("action='DOMAIN_SETTINGS_UPDATED'").Count(&count).Error)
		if count != 2 {
			t.Fatal("missing audit", count)
		}
		settings = read()
		check(call("PUT", "/domain-settings", control.DomainSettingsInput{BaseDomain: "localhost", ExpectedRevision: settings.Revision}, cookie, origin, "platform.localhost"), 200)
	})
	t.Run("status_conflict_tenant_revocation_and_reactivation", func(t *testing.T) {
		path := "/tenants/" + request.TenantID.String() + "/status"
		check(call("PUT", path, control.StatusInput{Status: "SUSPENDED", ExpectedStatus: "ACTIVE"}, cookie, origin, "platform.localhost"), 200)
		if _, err := tenancy.NewStore(owner).Resolve(ctx, "admin."+slug+".localhost", ""); err == nil {
			t.Fatal("suspended tenant resolved")
		}
		check(call("PUT", path, control.StatusInput{Status: "ACTIVE", ExpectedStatus: "ACTIVE"}, cookie, origin, "platform.localhost"), 409)
		check(call("PUT", path, control.StatusInput{Status: "ACTIVE", ExpectedStatus: "SUSPENDED"}, cookie, origin, "platform.localhost"), 200)
		_, err := tenancy.NewStore(owner).Resolve(ctx, "admin."+slug+".localhost", "")
		must(t, err)
		if err := ctl.Exec(`UPDATE platform.tenants SET status='ACTIVE' WHERE id=?`, *request.TenantID).Error; err == nil {
			t.Fatal("control has broad lifecycle UPDATE")
		}
		if err := ctl.Exec(`CREATE SCHEMA console_illegal`).Error; err == nil {
			t.Fatal("control has DDL")
		}
	})
	t.Run("failure_rolls_back_schema_and_erases_hash", func(t *testing.T) {
		badSlug := "fail-" + uuid.NewString()[:8]
		p, err := svc.Authenticate(ctx, cookie.Value)
		must(t, err)
		req, err := svc.RequestTenant(ctx, p, control.ProvisionInput{Slug: badSlug, Name: "Failed School", AdminAccount: "admin", AdminPassword: password})
		must(t, err)
		// Corrupt the server-side hash as an owner-only fault injection. Bootstrap
		// fails after schema/migrations, which must roll back before marking FAILED.
		must(t, owner.Exec(`UPDATE platform.provision_requests SET password_hash='broken' WHERE id=?`, req.ID).Error)
		_, err = control.ProcessProvision(ctx, owner, "localhost")
		must(t, err)
		var row control.ProvisionRequest
		must(t, owner.Where("id=?", req.ID).Take(&row).Error)
		if row.Status != "FAILED" || row.PasswordHash != nil {
			t.Fatal("failed request not sanitized")
		}
		var n int64
		must(t, owner.Model(&tenancy.Tenant{}).Where("slug=?", badSlug).Count(&n).Error)
		if n != 0 {
			t.Fatal("partial tenant committed")
		}
		// A failed request can be submitted again with a fresh hash.
		_, err = svc.RequestTenant(ctx, p, control.ProvisionInput{Slug: badSlug, Name: "Recovered School", AdminAccount: "admin", AdminPassword: password})
		must(t, err)
		_, err = control.ProcessProvision(ctx, owner, "localhost")
		must(t, err)
	})
	if os.Getenv("ESTUDE_CONSOLE_BROWSER") == "1" {
		t.Run("real_chrome_console", func(t *testing.T) {
			server := httptest.NewServer(router)
			defer server.Close()
			workerCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			done := make(chan struct{})
			go func() {
				defer close(done)
				for {
					select {
					case <-workerCtx.Done():
						return
					case <-time.After(100 * time.Millisecond):
						_, _ = control.ProcessProvision(workerCtx, owner, "localhost")
					}
				}
			}()
			defer func() { cancel(); <-done }()
			if os.Getenv("ESTUDE_G12_BROWSER") == "1" {
				var tenant tenancy.Tenant
				must(t, owner.Take(&tenant, "id=?", request.TenantID).Error)
				id := uuid.New()
				schema := `"` + tenant.SchemaName + `"`
				must(t, owner.Exec("INSERT INTO "+schema+".outbox_events(id,event_type,aggregate_id,payload,consumer,dead_letter_at,last_error_code) VALUES(?,'learning.review-reminder.v1',?,'{}','learning.v1',now(),'DEAD_LETTER')", id, uuid.New()).Error)
				t.Setenv("ESTUDE_CONSOLE_JOB_ID", id.String())
				t.Setenv("ESTUDE_CONSOLE_JOB_SLUG", tenant.Slug)
			}
			cmd := exec.Command("node", "../../scripts/console/browser.cjs")
			cmd.Env = append(os.Environ(), "ESTUDE_CONSOLE_API="+server.URL, "ESTUDE_CONSOLE_ACCOUNT="+account, "ESTUDE_CONSOLE_PASSWORD="+password)
			output, err := cmd.CombinedOutput()
			t.Log(string(output))
			must(t, err)
		})
	}
	t.Run("logout_revokes_cookie_session", func(t *testing.T) {
		check(call("POST", "/logout", nil, cookie, origin, "platform.localhost"), 200)
		check(call("GET", "/me", nil, cookie, "", "platform.localhost"), 401)
	})
	if !t.Failed() {
		fmt.Println("PASS: SaaS console host/cookie/CSRF, onboarding isolation, concurrent provisioner, rollback, lifecycle, plans and audits")
	}
}
