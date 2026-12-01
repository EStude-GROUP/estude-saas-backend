package integration

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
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
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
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
	var refreshCookie *http.Cookie
	var request control.ProvisionRequest
	slug := "console-" + uuid.NewString()[:8]
	t.Run("operator_cookie_origin_host_and_auth_boundary", func(t *testing.T) {
		rec := call("POST", "/login", map[string]string{"accountName": account, "password": password}, nil, origin, "platform.localhost")
		check(rec, 200)
		cookies := rec.Result().Cookies()
		if len(cookies) != 2 {
			t.Fatal("missing independent access/refresh cookies")
		}
		for _, item := range cookies {
			if !item.HttpOnly || item.Domain != "" || item.Path != "/api/platform/v1" || item.SameSite != http.SameSiteStrictMode {
				t.Fatal("unsafe platform cookie")
			}
			switch item.Name {
			case "estude_platform_session":
				cookie = item
			case "estude_platform_refresh":
				refreshCookie = item
			}
		}
		if cookie == nil || cookie.MaxAge != int(control.AccessTTL.Seconds()) || refreshCookie == nil || refreshCookie.MaxAge < int(control.SessionTTL.Seconds())-5 {
			t.Fatal("incorrect platform cookie lifetimes")
		}
		check(call("GET", "/me", nil, cookie, "", "platform.localhost"), 200)
		check(call("GET", "/me", nil, nil, "", "platform.localhost"), 401)
		check(call("GET", "/me", nil, cookie, "", "admin-demo-school.localhost"), 404)
		check(call("POST", "/logout", nil, cookie, "", "platform.localhost"), 403)
		check(call("POST", "/logout", nil, cookie, "http://admin.demo-school.localhost", "platform.localhost"), 403)
	})
	t.Run("refresh_route_rotation_and_reuse_revocation", func(t *testing.T) {
		check(call("POST", "/refresh-token", nil, nil, origin, "platform.localhost"), 401)
		login, err := svc.Login(ctx, account, password)
		must(t, err)
		original, err := svc.Authenticate(ctx, login.AccessToken)
		must(t, err)
		refresh := &http.Cookie{Name: "estude_platform_refresh", Value: login.RefreshToken}
		check(call("POST", "/refresh-token", nil, refresh, "", "platform.localhost"), 403)
		rec := call("POST", "/refresh-token", nil, refresh, origin, "platform.localhost")
		check(rec, 200)
		var envelope struct {
			Data struct {
				AccessToken string `json:"accessToken"`
				ExpiresIn   int    `json:"expiresIn"`
			}
		}
		must(t, json.Unmarshal(rec.Body.Bytes(), &envelope))
		current, err := svc.Authenticate(ctx, envelope.Data.AccessToken)
		must(t, err)
		if current.Session.ID != original.Session.ID || !current.Session.ExpiresAt.Equal(original.Session.ExpiresAt) || envelope.Data.ExpiresIn != int(control.AccessTTL.Seconds()) {
			t.Fatal("refresh changed the session or its absolute deadline")
		}
		var rotated *http.Cookie
		for _, item := range rec.Result().Cookies() {
			if item.Name == refresh.Name {
				rotated = item
			}
		}
		if rotated == nil || rotated.Value == refresh.Value || strings.Contains(rec.Body.String(), rotated.Value) {
			t.Fatal("refresh must rotate in an HttpOnly cookie without exposing it in JSON")
		}
		check(call("POST", "/refresh-token", nil, refresh, origin, "platform.localhost"), 401)
		check(call("POST", "/refresh-token", nil, rotated, origin, "platform.localhost"), 401)
		check(call("GET", "/me", nil, &http.Cookie{Name: "estude_platform_session", Value: envelope.Data.AccessToken}, "", "platform.localhost"), 401)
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
		revenue := call("GET", "/billing/revenue", nil, cookie, "", "platform.localhost")
		check(revenue, 200)
		for _, field := range []string{`"range"`, `"summary"`, `"series"`, `"byPlan"`, `"byKind"`, `"topSchools"`, `"previousTotal"`, `"granularity":"month"`} {
			if !strings.Contains(revenue.Body.String(), field) {
				t.Fatalf("revenue report misses %s", field)
			}
		}
		check(call("GET", "/billing/revenue?granularity=day&kind=RENEW&plan=starter", nil, cookie, "", "platform.localhost"), 200)
		for _, bad := range []string{"granularity=week", "kind=OTHER", "plan=Bad%20Code", "from=2026-13-01", "from=2026-05-02&to=2026-05-01", "from=2020-01-01&to=2026-01-01", "granularity=day&from=2025-01-01&to=2026-11-01"} {
			check(call("GET", "/billing/revenue?"+bad, nil, cookie, "", "platform.localhost"), 400)
		}
		for _, field := range []string{`"planName"`, `"subscriptionStatus"`, `"periodEnd"`, `"adminHost"`, `"domainCount"`, `"domains"`, `"portal":"admin"`} {
			if !strings.Contains(rec.Body.String(), field) {
				t.Fatalf("directory item misses %s", field)
			}
		}
		for _, sortQuery := range []string{"sort=name&order=asc", "sort=plan&order=desc", "sort=status&order=asc", "sort=createdAt&order=desc"} {
			check(call("GET", "/tenants?"+sortQuery, nil, cookie, "", "platform.localhost"), 200)
		}
		for _, sortQuery := range []string{"sort=password&order=asc", "sort=name&order=sideways", "sort=name%3BDROP&order=asc"} {
			check(call("GET", "/tenants?"+sortQuery, nil, cookie, "", "platform.localhost"), 400)
		}
		for _, path := range []string{"/overview", "/plans", "/provision-requests", "/audits", "/tenants/" + request.TenantID.String(), "/tenants/" + request.TenantID.String() + "/usage"} {
			rec := call("GET", path, nil, cookie, "", "platform.localhost")
			check(rec, 200)
			if strings.Contains(rec.Body.String(), "passwordHash") || strings.Contains(rec.Body.String(), "$argon2id$") {
				t.Fatal("credential leak")
			}
			if path == "/plans" && !strings.Contains(rec.Body.String(), "storage_bytes") {
				t.Fatal("plan limits missing")
			}
			if path == "/plans" {
				var plans struct {
					Data []struct {
						TenantCount int64 `json:"tenantCount"`
					} `json:"data"`
				}
				must(t, json.Unmarshal(rec.Body.Bytes(), &plans))
				var subscribed int64
				for _, plan := range plans.Data {
					subscribed += plan.TenantCount
				}
				if subscribed < 1 {
					t.Fatal("plan tenant counts missing")
				}
			}
		}
		var n int64
		must(t, owner.Table("platform.operator_audits").Where("operation_id=? AND action='TENANT_PROVISION_SUCCEEDED'", request.ID).Count(&n).Error)
		if n != 1 {
			t.Fatal("worker audit missing or duplicated")
		}
	})
	t.Run("school_logo_updates_are_atomic_and_public_reads_are_tenant_scoped", func(t *testing.T) {
		id := *request.TenantID
		path := "/tenants/" + id.String()
		var tenant tenancy.Tenant
		must(t, owner.Where("id=?", id).Take(&tenant).Error)
		var initial struct {
			Data struct {
				DisplayName, PrimaryColor, LogoDataURL string
				Revision                               int64
			}
		}
		rec := call("GET", path+"/settings", nil, cookie, "", "platform.localhost")
		check(rec, 200)
		must(t, json.Unmarshal(rec.Body.Bytes(), &initial))
		img := image.NewNRGBA(image.Rect(0, 0, 32, 32))
		img.Set(10, 10, color.NRGBA{R: 255, A: 255})
		var buf bytes.Buffer
		must(t, png.Encode(&buf, img))
		raw := "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
		settings := control.SettingsInput{DisplayName: initial.Data.DisplayName, PrimaryColor: initial.Data.PrimaryColor, ExpectedRevision: initial.Data.Revision, LogoDataURL: &raw}
		change := control.TenantUpdateInput{Settings: &settings, Status: &control.StatusInput{Status: "SUSPENDED", ExpectedStatus: "SUSPENDED"}}
		check(call("PUT", path, change, cookie, origin, "platform.localhost"), 409)
		var stored struct {
			LogoData []byte
			Revision int64
		}
		must(t, owner.Table("platform.tenant_settings").Where("tenant_id=?", id).Take(&stored).Error)
		if len(stored.LogoData) != 0 || stored.Revision != initial.Data.Revision {
			t.Fatal("logo partially committed")
		}
		change.Status = nil
		check(call("PUT", path, change, cookie, origin, "platform.localhost"), 200)
		check(call("PUT", path, change, cookie, origin, "platform.localhost"), 409)
		rec = call("GET", path+"/settings", nil, cookie, "", "platform.localhost")
		check(rec, 200)
		var saved struct {
			Data struct {
				LogoDataURL string
				Revision    int64
			}
		}
		must(t, json.Unmarshal(rec.Body.Bytes(), &saved))
		if !strings.HasPrefix(saved.Data.LogoDataURL, "data:image/png;base64,") {
			t.Fatal("logo preview missing")
		}
		runtimeURL := *u
		runtimeURL.User = url.UserPassword("estude_api", "local_api_password")
		runtime, e := database.Open(runtimeURL.String())
		must(t, e)
		defer database.Close(runtime)
		store := tenancy.NewStore(runtime)
		tenantRouter := (&httpapi.Server{Config: cfg, DB: runtime, Redis: cache, Tenants: store, Identity: &identity.Service{Store: store}}).Router()
		public := func(host, path string) *httptest.ResponseRecorder {
			req := httptest.NewRequest("GET", "http://"+host+"/api/v1"+path, nil)
			req.Host = host
			rec := httptest.NewRecorder()
			tenantRouter.ServeHTTP(rec, req)
			return rec
		}
		host := "admin-" + tenant.Slug + ".localhost"
		rec = public(host, "/tenant")
		check(rec, 200)
		var branding struct {
			Data struct {
				Branding struct {
					LogoURL string `json:"logoUrl"`
				}
			}
		}
		must(t, json.Unmarshal(rec.Body.Bytes(), &branding))
		if !strings.HasPrefix(branding.Data.Branding.LogoURL, "/api/v1/tenant/logo?v=") {
			t.Fatal("logo URL missing", rec.Body)
		}
		rec = public(host, strings.TrimPrefix(branding.Data.Branding.LogoURL, "/api/v1"))
		check(rec, 200)
		if rec.Header().Get("Content-Type") != "image/png" {
			t.Fatal("logo MIME not PNG")
		}
		if _, e = png.Decode(bytes.NewReader(rec.Body.Bytes())); e != nil {
			t.Fatal("invalid public logo", e)
		}
		cover := image.NewNRGBA(image.Rect(0, 0, 2400, 1200))
		cover.Set(5, 5, color.NRGBA{G: 255, A: 255})
		buf.Reset()
		must(t, png.Encode(&buf, cover))
		coverRaw := "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
		coverSettings := control.SettingsInput{DisplayName: initial.Data.DisplayName, PrimaryColor: initial.Data.PrimaryColor, ExpectedRevision: saved.Data.Revision, CoverDataURL: &coverRaw}
		check(call("PUT", path, control.TenantUpdateInput{Settings: &coverSettings}, cookie, origin, "platform.localhost"), 200)
		rec = public(host, "/tenant")
		check(rec, 200)
		var withCover struct {
			Data struct {
				Branding struct {
					CoverURL string `json:"coverUrl"`
				}
			}
		}
		must(t, json.Unmarshal(rec.Body.Bytes(), &withCover))
		if !strings.HasPrefix(withCover.Data.Branding.CoverURL, "/api/v1/tenant/cover?v=") {
			t.Fatal("cover URL missing", rec.Body)
		}
		rec = public(host, "/tenant/cover")
		check(rec, 200)
		if config, e := jpeg.DecodeConfig(bytes.NewReader(rec.Body.Bytes())); e != nil || rec.Header().Get("Content-Type") != "image/jpeg" || config.Width != 1600 {
			t.Fatal("invalid public cover", config, e)
		}
		saved.Data.Revision++
		coverSettings.ExpectedRevision = saved.Data.Revision
		coverSettings.CoverDataURL = ptr("")
		check(call("PUT", path, control.TenantUpdateInput{Settings: &coverSettings}, cookie, origin, "platform.localhost"), 200)
		check(public(host, "/tenant/cover"), 404)
		saved.Data.Revision++
		contactSettings := control.SettingsInput{DisplayName: initial.Data.DisplayName, PrimaryColor: initial.Data.PrimaryColor, ExpectedRevision: saved.Data.Revision,
			Address: ptr(" 12  Lê Lợi, Quy Nhơn "), Phone: ptr("0256 3822 123"), LoginNotice: ptr("Lịch nghỉ lễ 2/9")}
		check(call("PUT", path, control.TenantUpdateInput{Settings: &contactSettings}, cookie, origin, "platform.localhost"), 200)
		saved.Data.Revision++
		var withContact struct {
			Data struct {
				Branding struct {
					Address     string `json:"address"`
					Phone       string `json:"phone"`
					LoginNotice string `json:"loginNotice"`
				}
			}
		}
		rec = public(host, "/tenant")
		check(rec, 200)
		must(t, json.Unmarshal(rec.Body.Bytes(), &withContact))
		if b := withContact.Data.Branding; b.Address != "12 Lê Lợi, Quy Nhơn" || b.Phone != "0256 3822 123" || b.LoginNotice != "Lịch nghỉ lễ 2/9" {
			t.Fatal("contact details missing", rec.Body)
		}
		contactSettings.ExpectedRevision = saved.Data.Revision
		contactSettings.Phone = ptr("not a phone")
		check(call("PUT", path, control.TenantUpdateInput{Settings: &contactSettings}, cookie, origin, "platform.localhost"), 400)
		check(public(host, "/tenant/logo"), 200)
		other := provision(t, owner, "logo-other-"+uuid.NewString()[:8], "Other logo school")
		check(public("student-"+other.Slug+".localhost", "/tenant/logo"), 404)
		bad := "data:image/svg+xml;base64,PHN2Zz4="
		settings.ExpectedRevision = saved.Data.Revision
		settings.LogoDataURL = &bad
		check(call("PUT", path, change, cookie, origin, "platform.localhost"), 400)
		settings.LogoDataURL = nil
		check(call("PUT", path, change, cookie, origin, "platform.localhost"), 200)
		check(public(host, "/tenant/logo"), 200)
		settings.ExpectedRevision++
		settings.LogoDataURL = ptr("")
		check(call("PUT", path, change, cookie, origin, "platform.localhost"), 200)
		check(public(host, "/tenant/logo"), 404)
		if e := store.Within(ctx, tenant, func(tx *gorm.DB) error {
			return tx.Exec(`UPDATE platform.tenant_settings SET logo_data=NULL WHERE tenant_id=?`, id).Error
		}); e == nil {
			t.Fatal("tenant runtime changed branding")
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
			resolved, err := tenancy.NewStore(owner).Resolve(ctx, portal+"-"+pending.Slug+".schools.example.test", "")
			must(t, err)
			if resolved.Tenant.ID != *pending.TenantID || resolved.Portal != portal {
				t.Fatal("wrong tenant/portal", resolved)
			}
		}
		if _, err := tenancy.NewStore(owner).Resolve(ctx, "admin-"+pending.Slug+".next.example.test", ""); err == nil {
			t.Fatal("queued request used changed defaults")
		}
		_, err = tenancy.NewStore(owner).Resolve(ctx, "admin-"+slug+".localhost", "")
		must(t, err)
		explicit, err := svc.RequestTenant(ctx, p, control.ProvisionInput{Slug: "override-" + uuid.NewString()[:8], Name: "Custom Domain School", BaseDomain: "own.example.test", AdminAccount: "admin", AdminPassword: password})
		must(t, err)
		_, err = control.ProcessProvision(ctx, owner, "localhost")
		must(t, err)
		_, err = tenancy.NewStore(owner).Resolve(ctx, "admin-"+explicit.Slug+".own.example.test", "")
		must(t, err)
		legacy, err := svc.RequestTenant(ctx, p, control.ProvisionInput{Slug: "legacy-" + uuid.NewString()[:8], Name: "Previously Queued School", AdminAccount: "admin", AdminPassword: password})
		must(t, err)
		// A NULL snapshot represents a request created before control migration 007.
		must(t, owner.Exec(`UPDATE platform.provision_requests SET base_domain=NULL WHERE id=?`, legacy.ID).Error)
		_, err = control.ProcessProvision(ctx, owner, "legacy.example.test")
		must(t, err)
		_, err = tenancy.NewStore(owner).Resolve(ctx, "admin-"+legacy.Slug+".legacy.example.test", "")
		must(t, err)
		cliSlug := "cli-" + uuid.NewString()[:8]
		cmd := exec.Command("go", "run", "../../cmd/estude", "tenant-create", "--slug", cliSlug, "--name", "CLI Domain School", "--account", "admin", "--operator", "domain-test")
		cmd.Env = append(os.Environ(), "MIGRATION_DATABASE_URL="+dsn, "BASE_DOMAIN=ignored-fallback.example.test", "BOOTSTRAP_ADMIN_PASSWORD="+password)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("CLI tenant creation failed: %v: %s", err, output)
		}
		_, err = tenancy.NewStore(owner).Resolve(ctx, "admin-"+cliSlug+".next.example.test", "")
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
	t.Run("tenant_profile_atomic_domains_conflicts_auth_and_history", func(t *testing.T) {
		id := *request.TenantID
		path := "/tenants/" + id.String() + "/profile"
		read := func() control.TenantProfile {
			rec := call("GET", path, nil, cookie, "", "platform.localhost")
			check(rec, 200)
			var envelope struct{ Data control.TenantProfile }
			must(t, json.Unmarshal(rec.Body.Bytes(), &envelope))
			return envelope.Data
		}
		original := read()
		if original.Name != "Console School" || original.Slug != slug || original.BaseDomain != "localhost" || original.Revision != 0 {
			t.Fatal("profile did not infer existing domains", original)
		}
		input := control.TenantProfileInput{Name: "Trường Nguyễn Trãi", Slug: "renamed-" + uuid.NewString()[:8], BaseDomain: " Schools.Example.Test. ", ExpectedRevision: original.Revision}
		check(call("GET", path, nil, nil, "", "platform.localhost"), 401)
		check(call("PUT", path, input, nil, origin, "platform.localhost"), 401)
		check(call("PUT", path, input, cookie, "", "platform.localhost"), 403)
		for _, bad := range []control.TenantProfileInput{
			{Name: "x", Slug: input.Slug, BaseDomain: "localhost"},
			{Name: input.Name, Slug: "admin", BaseDomain: "localhost"},
			{Name: input.Name, Slug: input.Slug, BaseDomain: "https://example.test"},
			{Name: input.Name, Slug: input.Slug, BaseDomain: "127.0.0.1"},
			{Name: input.Name, Slug: input.Slug, BaseDomain: "localhost", ExpectedRevision: -1},
		} {
			check(call("PUT", path, bad, cookie, origin, "platform.localhost"), 400)
		}
		var before tenancy.Tenant
		must(t, owner.Take(&before, "id=?", id).Error)
		check(call("PUT", path, input, cookie, origin, "platform.localhost"), 200)
		profile := read()
		if profile.Name != input.Name || profile.Slug != input.Slug || profile.BaseDomain != "schools.example.test" || profile.Revision != 1 {
			t.Fatal("profile not saved", profile)
		}
		for _, portal := range []string{"admin", "teacher", "student", "parent"} {
			resolved, err := tenancy.NewStore(owner).Resolve(ctx, portal+"-"+input.Slug+".schools.example.test", "")
			must(t, err)
			if resolved.Tenant.ID != id || resolved.Portal != portal || resolved.Tenant.SchemaName != before.SchemaName {
				t.Fatal("profile crossed school/schema boundary")
			}
			if _, err := tenancy.NewStore(owner).Resolve(ctx, portal+"-"+slug+".localhost", ""); err == nil {
				t.Fatal("old domain still resolves")
			}
		}
		check(call("PUT", path, input, cookie, origin, "platform.localhost"), 409)
		check(call("GET", "/tenants?q="+input.Slug, nil, cookie, "", "platform.localhost"), 200)
		var other tenancy.Tenant
		must(t, owner.Where("id<>?", id).Take(&other).Error)
		conflict := control.TenantProfileInput{Name: "Conflict", Slug: other.Slug, BaseDomain: "localhost", ExpectedRevision: profile.Revision}
		check(call("PUT", path, conflict, cookie, origin, "platform.localhost"), 409)
		collisionSlug := "collision-" + uuid.NewString()[:8]
		must(t, owner.Exec(`INSERT INTO platform.tenant_domains(hostname,tenant_id,portal) VALUES(?,?,'teacher')`, "teacher-"+collisionSlug+".localhost", other.ID).Error)
		conflict.Slug = collisionSlug
		check(call("PUT", path, conflict, cookie, origin, "platform.localhost"), 409)
		if after := read(); after != profile {
			t.Fatal("collision partially updated profile", after)
		}
		var domains int64
		must(t, owner.Table("platform.tenant_domains").Where("tenant_id=?", id).Count(&domains).Error)
		if domains != 4 {
			t.Fatal("collision removed domain mappings")
		}
		pendingSlug := "reserved-" + uuid.NewString()[:8]
		check(call("POST", "/tenants", control.ProvisionInput{Slug: pendingSlug, Name: "Reserved school", AdminAccount: "admin", AdminPassword: password}, cookie, origin, "platform.localhost"), 202)
		conflict.Slug = pendingSlug
		check(call("PUT", path, conflict, cookie, origin, "platform.localhost"), 409)
		_, err := control.ProcessProvision(ctx, owner, "localhost")
		must(t, err)
		// Competing edits use the same revision: precisely one succeeds.
		codes := make(chan int, 2)
		var edits sync.WaitGroup
		for _, name := range []string{"Concurrent One", "Concurrent Two"} {
			edits.Add(1)
			go func(name string) {
				defer edits.Done()
				codes <- call("PUT", path, control.TenantProfileInput{Name: name, Slug: profile.Slug, BaseDomain: profile.BaseDomain, ExpectedRevision: profile.Revision}, cookie, origin, "platform.localhost").Code
			}(name)
		}
		edits.Wait()
		close(codes)
		counts := map[int]int{}
		for code := range codes {
			counts[code]++
		}
		if counts[200] != 1 || counts[409] != 1 {
			t.Fatal("profile revision race", counts)
		}
		for _, sql := range []string{
			`UPDATE platform.tenants SET name='bypass' WHERE id='` + id.String() + `'`,
			`DELETE FROM platform.tenant_domains WHERE tenant_id='` + id.String() + `'`,
			`DELETE FROM platform.tenant_profile_history WHERE tenant_id='` + id.String() + `'`,
		} {
			if err := ctl.Exec(sql).Error; err == nil {
				t.Fatal("control has broad profile writes")
			}
		}
		if err := ctl.Exec(`SELECT platform.console_set_tenant_profile(?,?,?,?,?,?)`, id, "Forged", profile.Slug, profile.BaseDomain, 2, uuid.New()).Error; err == nil {
			t.Fatal("fabricated operator accepted")
		}
		current := read()
		check(call("PUT", path, control.TenantProfileInput{Name: original.Name, Slug: original.Slug, BaseDomain: original.BaseDomain, ExpectedRevision: current.Revision}, cookie, origin, "platform.localhost"), 200)
		var audits, history int64
		must(t, owner.Table("platform.tenant_profile_history").Where("tenant_id=?", id).Count(&history).Error)
		must(t, owner.Table("platform.operator_audits").Where("tenant_id=? AND action='TENANT_PROFILE_UPDATED'", id).Count(&audits).Error)
		if history != 3 || audits != history {
			t.Fatal("profile audit mismatch", history, audits)
		}
		var users int64
		must(t, owner.Table(`"`+before.SchemaName+`".users`).Where("account_name='admin' AND role='ADMIN'").Count(&users).Error)
		if users != 1 {
			t.Fatal("profile update changed school data")
		}
		var stored control.ProvisionRequest
		must(t, owner.Take(&stored, "id=?", request.ID).Error)
		if stored.Slug != slug || stored.Name != "Console School" {
			t.Fatal("profile update rewrote onboarding history")
		}
	})
	t.Run("unified_update_rolls_back_every_section_and_its_audits", func(t *testing.T) {
		id := *request.TenantID
		path := "/tenants/" + id.String()
		profile, err := svc.TenantProfile(ctx, id)
		must(t, err)
		var branding struct {
			DisplayName  string
			PrimaryColor string
			Revision     int64
		}
		must(t, owner.Table("platform.tenant_settings").Where("tenant_id=?", id).Take(&branding).Error)
		var subscription control.Subscription
		must(t, owner.Take(&subscription, "tenant_id=?", id).Error)
		snapshot := func() string {
			var result string
			must(t, owner.Raw(`SELECT md5(jsonb_build_object('tenant',to_jsonb(t),'domains',(SELECT jsonb_agg(to_jsonb(d) ORDER BY hostname) FROM platform.tenant_domains d WHERE d.tenant_id=t.id),'settings',(SELECT to_jsonb(s) FROM platform.tenant_settings s WHERE s.tenant_id=t.id),'subscription',(SELECT to_jsonb(s) FROM platform.tenant_subscriptions s WHERE s.tenant_id=t.id),'profileHistory',(SELECT jsonb_agg(to_jsonb(h) ORDER BY revision) FROM platform.tenant_profile_history h WHERE h.tenant_id=t.id),'operatorAudits',(SELECT jsonb_agg(to_jsonb(a) ORDER BY id) FROM platform.operator_audits a WHERE a.tenant_id=t.id),'tenantAudits',(SELECT jsonb_agg(to_jsonb(a) ORDER BY id) FROM platform.tenant_audits a WHERE a.tenant_id=t.id))::text) FROM platform.tenants t WHERE id=?`, id).Scan(&result).Error)
			return result
		}
		original := snapshot()
		change := control.TenantUpdateInput{
			Profile:      &control.TenantProfileInput{Name: "Unified school", Slug: "unified-" + uuid.NewString()[:8], BaseDomain: "unified.example.test", ExpectedRevision: profile.Revision},
			Settings:     &control.SettingsInput{DisplayName: "Unified branding", PrimaryColor: "#102030", ExpectedRevision: branding.Revision},
			Subscription: &control.SubscriptionInput{PlanID: subscription.PlanID, Status: "ACTIVE", ExpectedRevision: subscription.Revision + 1},
			Status:       &control.StatusInput{Status: "SUSPENDED", ExpectedStatus: "ACTIVE"},
		}
		check(call("PUT", path, change, nil, origin, "platform.localhost"), 401)
		check(call("PUT", path, change, cookie, "", "platform.localhost"), 403)
		check(call("PUT", path, control.TenantUpdateInput{}, cookie, origin, "platform.localhost"), 400)
		check(call("PUT", path, change, cookie, origin, "platform.localhost"), 409)
		if snapshot() != original {
			t.Fatal("stale subscription partially committed profile/settings/audits")
		}
		change.Subscription.ExpectedRevision = subscription.Revision
		change.Status.ExpectedStatus = "SUSPENDED"
		check(call("PUT", path, change, cookie, origin, "platform.localhost"), 409)
		if snapshot() != original {
			t.Fatal("status conflict partially committed other sections/audits")
		}
		change.Status.ExpectedStatus = "ACTIVE"
		change.Settings.PrimaryColor = "invalid"
		check(call("PUT", path, change, cookie, origin, "platform.localhost"), 400)
		if snapshot() != original {
			t.Fatal("validation failure partially committed profile")
		}
		change.Settings.PrimaryColor = "#102030"
		check(call("PUT", path, change, cookie, origin, "platform.localhost"), 200)
		var current tenancy.Tenant
		must(t, owner.Take(&current, "id=?", id).Error)
		if current.Name != change.Profile.Name || current.Slug != change.Profile.Slug || current.Status != "SUSPENDED" {
			t.Fatal("combined update incomplete")
		}
		var afterBranding struct {
			DisplayName  string
			PrimaryColor string
			Revision     int64
		}
		must(t, owner.Table("platform.tenant_settings").Where("tenant_id=?", id).Take(&afterBranding).Error)
		if afterBranding.DisplayName != "Unified branding" || afterBranding.PrimaryColor != "#102030" || afterBranding.Revision != branding.Revision+1 {
			t.Fatal("branding not committed")
		}
		var afterSub control.Subscription
		must(t, owner.Take(&afterSub, "tenant_id=?", id).Error)
		if afterSub.Status != "ACTIVE" || afterSub.Revision != subscription.Revision+1 {
			t.Fatal("subscription not committed")
		}
		check(call("PUT", path, change, cookie, origin, "platform.localhost"), 409)
		restore := control.TenantUpdateInput{
			Profile:      &control.TenantProfileInput{Name: profile.Name, Slug: profile.Slug, BaseDomain: profile.BaseDomain, ExpectedRevision: profile.Revision + 1},
			Settings:     &control.SettingsInput{DisplayName: branding.DisplayName, PrimaryColor: branding.PrimaryColor, ExpectedRevision: afterBranding.Revision},
			Subscription: &control.SubscriptionInput{PlanID: subscription.PlanID, Status: subscription.Status, ExpectedRevision: afterSub.Revision},
			Status:       &control.StatusInput{Status: "ACTIVE", ExpectedStatus: "SUSPENDED"},
		}
		check(call("PUT", path, restore, cookie, origin, "platform.localhost"), 200)
		// Renewal and plan/status edits share a subscription revision on input.
		must(t, owner.Take(&afterSub, "tenant_id=?", id).Error)
		must(t, owner.Exec(`UPDATE platform.tenant_subscriptions SET period_start=current_date-31,period_end=now()-interval '1 day' WHERE tenant_id=?`, id).Error)
		renewal := control.TenantUpdateInput{
			Subscription: &control.SubscriptionInput{PlanID: subscription.PlanID, Status: "ACTIVE", ExpectedRevision: afterSub.Revision},
			Renewal:      &control.RenewInput{PeriodStart: time.Now().UTC().Format("2006-01-02"), PeriodEnd: time.Now().Add(30 * 24 * time.Hour), ExpectedRevision: afterSub.Revision},
		}
		check(call("PUT", path, renewal, cookie, origin, "platform.localhost"), 200)
		var renewed control.Subscription
		must(t, owner.Take(&renewed, "tenant_id=?", id).Error)
		if renewed.Revision != afterSub.Revision+2 || renewed.Status != "ACTIVE" || !renewed.PeriodEnd.After(time.Now()) {
			t.Fatal("combined renewal lost subscription revision")
		}
		must(t, owner.Model(&control.Subscription{}).Where("tenant_id=?", id).Updates(map[string]any{"status": afterSub.Status, "period_start": afterSub.PeriodStart, "period_end": afterSub.PeriodEnd, "revision": renewed.Revision}).Error)
		if err := svc.UpdateTenant(ctx, control.Principal{Session: control.Session{ID: uuid.New()}, Operator: control.Operator{ID: uuid.New()}}, id, change); err != control.ErrAuth {
			t.Fatal("forged combined session accepted", err)
		}
	})
	t.Run("status_conflict_tenant_revocation_and_reactivation", func(t *testing.T) {
		path := "/tenants/" + request.TenantID.String() + "/status"
		check(call("PUT", path, control.StatusInput{Status: "SUSPENDED", ExpectedStatus: "ACTIVE"}, cookie, origin, "platform.localhost"), 200)
		if _, err := tenancy.NewStore(owner).Resolve(ctx, "admin-"+slug+".localhost", ""); err == nil {
			t.Fatal("suspended tenant resolved")
		}
		check(call("PUT", path, control.StatusInput{Status: "ACTIVE", ExpectedStatus: "ACTIVE"}, cookie, origin, "platform.localhost"), 409)
		check(call("PUT", path, control.StatusInput{Status: "ACTIVE", ExpectedStatus: "SUSPENDED"}, cookie, origin, "platform.localhost"), 200)
		_, err := tenancy.NewStore(owner).Resolve(ctx, "admin-"+slug+".localhost", "")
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
	t.Run("logout_revokes_cookie_session", func(t *testing.T) {
		rec := call("POST", "/logout", nil, cookie, origin, "platform.localhost")
		check(rec, 200)
		cookies := rec.Result().Cookies()
		if len(cookies) != 2 || cookies[0].MaxAge != -1 || cookies[1].MaxAge != -1 {
			t.Fatal("logout must clear both platform cookies")
		}
		check(call("GET", "/me", nil, cookie, "", "platform.localhost"), 401)
		check(call("POST", "/refresh-token", nil, refreshCookie, origin, "platform.localhost"), 401)
	})
	if !t.Failed() {
		fmt.Println("PASS: SaaS console host/cookie/CSRF, onboarding isolation, concurrent provisioner, rollback, lifecycle, plans and audits")
	}
}
