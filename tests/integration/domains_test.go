package integration

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/control"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/config"
	"github.com/EStude-IUH/estude-backend/internal/platform/database"
	"github.com/EStude-IUH/estude-backend/internal/platform/domainprovision"
	"github.com/EStude-IUH/estude-backend/internal/platform/security"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/EStude-IUH/estude-backend/internal/transport/httpapi"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type domainTransport func(*http.Request) (*http.Response, error)

func (f domainTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestDomainAutomation(t *testing.T) {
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
	suffix := strings.ReplaceAll(uuid.NewString(), "-", "")[:10]
	slug := "domain-" + suffix
	tenant, err := tenancy.Provision(ctx, owner, tenancy.ProvisionInput{Slug: slug, Name: "Domain school", BaseDomain: "example.test", Operator: "fixture"}, func(tx *gorm.DB, _ tenancy.Tenant) error {
		return identity.Bootstrap(tx, "Admin", "admin", "Domain-Fixture-123!")
	})
	must(t, err)
	var count int64
	must(t, ctl.Table("platform.domain_provision_jobs").Where("tenant_id=? AND status='PENDING'", tenant.ID).Count(&count).Error)
	if count != 4 {
		t.Fatalf("expected four jobs committed with school: %d", count)
	}
	account := "domain-" + suffix
	must(t, control.CreateOperator(owner, account, "Domain-Operator-123!"))
	op := &control.Service{DB: ctl, Secret: strings.Repeat("domain-operator-key", 3), Issuer: "domain-test"}
	login, err := op.Login(ctx, account, "Domain-Operator-123!")
	must(t, err)
	principal, err := op.Authenticate(ctx, login.AccessToken)
	must(t, err)

	t.Run("signed_proxy_restores_host_before_origin_and_auth", func(t *testing.T) {
		secret := strings.Repeat("portal-key", 4)
		router := (&httpapi.Server{DB: ctl, Control: op, Config: config.Config{PlatformHost: "saas-admin.example.test", Environment: "production", PortalProxySecret: secret}}).Router()
		request := func() *http.Request {
			r := httptest.NewRequest("GET", "https://saas-api.example.test/api/platform/v1/me", nil)
			r.Header.Set("Origin", "https://saas-admin.example.test")
			r.Header.Set("Authorization", "Bearer "+login.AccessToken)
			r.Header.Set("X-Estude-Portal-Host", "saas-admin.example.test")
			r.Header.Set("X-Estude-Proxy-Time", strconv.FormatInt(time.Now().Unix(), 10))
			mac := hmac.New(sha256.New, []byte(secret))
			mac.Write([]byte(security.PortalProxyMessage(r)))
			r.Header.Set("X-Estude-Proxy-Signature", hex.EncodeToString(mac.Sum(nil)))
			return r
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, request())
		if rec.Code != 200 {
			t.Fatalf("proxy request failed %d: %s", rec.Code, rec.Body.String())
		}
		r := request()
		r.Header.Set("X-Estude-Portal-Host", "evil.example.test")
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, r)
		if rec.Code != 403 {
			t.Fatal("forged host not rejected", rec.Code)
		}
		r = request()
		r.Header.Set("Origin", "https://evil.example.test")
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, r)
		if rec.Code != 403 {
			t.Fatal("foreign Origin not rejected", rec.Code)
		}
	})

	t.Run("convert_legacy_school_uses_zone_instead_of_stale_default", func(t *testing.T) {
		settings, err := op.DomainSettings(ctx)
		must(t, err)
		originalBase := settings.BaseDomain
		must(t, op.SetDomainSettings(ctx, principal, control.DomainSettingsInput{BaseDomain: "saas.example.test", ExpectedRevision: settings.Revision}))
		t.Cleanup(func() {
			current, err := op.DomainSettings(ctx)
			must(t, err)
			must(t, op.SetDomainSettings(ctx, principal, control.DomainSettingsInput{BaseDomain: originalBase, ExpectedRevision: current.Revision}))
		})
		t.Setenv("DOMAIN_AUTO_ENABLED", "true")
		t.Setenv("DOMAIN_ZONE_NAME", " Example.Test. ")
		settings, err = op.DomainSettings(ctx)
		must(t, err)
		if settings.BaseDomain != "saas.example.test" || settings.AutomationBaseDomain != "example.test" || !settings.AutomationEnabled {
			t.Fatalf("managed zone must be independent of the old default: %+v", settings)
		}
		legacy, err := tenancy.Provision(ctx, owner, tenancy.ProvisionInput{Slug: "legacy-" + suffix, Name: "Legacy school", BaseDomain: "saas.example.test", Operator: "fixture"}, func(tx *gorm.DB, _ tenancy.Tenant) error {
			return identity.Bootstrap(tx, "Admin", "admin", "Domain-Fixture-123!")
		})
		must(t, err)
		profile, err := op.TenantProfile(ctx, legacy.ID)
		must(t, err)
		must(t, op.UpdateTenant(ctx, principal, legacy.ID, control.TenantUpdateInput{Profile: &control.TenantProfileInput{Name: profile.Name, Slug: profile.Slug, BaseDomain: settings.AutomationBaseDomain, ExpectedRevision: profile.Revision}}))
		profile, err = op.TenantProfile(ctx, legacy.ID)
		must(t, err)
		if profile.BaseDomain != "example.test" || profile.Revision != 1 {
			t.Fatalf("legacy school was not converted: %+v", profile)
		}
		for _, portal := range []string{"admin", "teacher", "student", "parent"} {
			resolved, err := tenancy.NewStore(owner).Resolve(ctx, portal+"-"+legacy.Slug+".example.test", "")
			must(t, err)
			if resolved.Tenant.ID != legacy.ID || resolved.Portal != portal {
				t.Fatal("conversion changed the tenant or portal")
			}
			if _, err := tenancy.NewStore(owner).Resolve(ctx, portal+"-"+legacy.Slug+".saas.example.test", ""); err == nil {
				t.Fatal("old address still resolves after conversion")
			}
		}
	})

	// Profile updates schedule new hostnames in the very same transaction.
	must(t, op.SetTenantProfile(ctx, principal, tenant.ID, control.TenantProfileInput{Name: "Updated school", Slug: slug + "-new", BaseDomain: "example.test", ExpectedRevision: 0}))
	must(t, ctl.Table("platform.domain_provision_jobs").Where("tenant_id=? AND status='REMOVED'", tenant.ID).Count(&count).Error)
	if count != 4 {
		t.Fatalf("old jobs not fenced: %d", count)
	}
	must(t, ctl.Table("platform.domain_provision_jobs").Where("tenant_id=? AND status='PENDING'", tenant.ID).Count(&count).Error)
	if count != 4 {
		t.Fatalf("new jobs not queued: %d", count)
	}
	// Restrict due jobs to this fixture; no real provider network is used.
	must(t, owner.Exec(`UPDATE platform.domain_provision_jobs SET next_attempt_at=now()+interval '1 day' WHERE tenant_id<>?`, tenant.ID).Error)
	c := domainprovision.New(domainprovision.Config{Enabled: true, ZoneName: "example.test", ZoneID: "zone", ProjectID: "project", CNAMETarget: "project.vercel-dns.com", Proxied: true})
	ready := false
	c.HTTP.Transport = domainTransport(func(r *http.Request) (*http.Response, error) {
		body := `{"name":"` + strings.TrimPrefix(r.URL.Path, "/v9/projects/project/domains/") + `","verified":true}`
		status := 200
		if r.URL.Host == "api.cloudflare.com" {
			if r.Method == "GET" {
				body = `{"success":true,"result":[]}`
			} else {
				body = `{"success":true}`
			}
		}
		if strings.HasSuffix(r.URL.Host, ".example.test") {
			body = `{"service":"estude-tenant-frontend"}`
			if !ready {
				status = 503
			}
		}
		return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	worked, err := domainprovision.Process(ctx, owner, c)
	must(t, err)
	if !worked {
		t.Fatal("no job processed")
	}
	must(t, ctl.Table("platform.domain_provision_jobs").Where("tenant_id=? AND status='WAITING'", tenant.ID).Count(&count).Error)
	if count != 1 {
		t.Fatal("premature readiness without HTTPS", count)
	}
	must(t, op.RetryDomains(ctx, principal, tenant.ID))
	ready = true
	for i := 0; i < 4; i++ {
		worked, err = domainprovision.Process(ctx, owner, c)
		must(t, err)
		if !worked {
			t.Fatal("missing retry job")
		}
	}
	must(t, ctl.Table("platform.domain_provision_jobs").Where("tenant_id=? AND status='READY'", tenant.ID).Count(&count).Error)
	if count != 4 {
		t.Fatal("domains not ready", count)
	}
	// The restricted runtime must not be able to claim or mark provider jobs.
	if err := ctl.Exec(`UPDATE platform.domain_provision_jobs SET status='READY' WHERE tenant_id=?`, tenant.ID).Error; err == nil {
		t.Fatal("control can bypass provider checks")
	}
}
