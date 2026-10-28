package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/config"
	"github.com/EStude-IUH/estude-backend/internal/platform/database"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/security"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/EStude-IUH/estude-backend/internal/transport/httpapi"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestMobileSaaSAuth(t *testing.T) {
	dsn := os.Getenv("ESTUDE_TEST_OWNER_URL")
	if dsn == "" {
		t.Skip("run isolated scripts/test-g01.sh")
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
	a := provision(t, owner, "mobile-a-"+uuid.NewString()[:8], "Mobile A")
	b := provision(t, owner, "mobile-b-"+uuid.NewString()[:8], "Mobile B")
	for _, tenant := range []tenancy.Tenant{a, b} {
		must(t, tenancy.NewStore(owner).Within(ctx, tenant, func(tx *gorm.DB) error {
			for _, entry := range []struct{ name, role string }{{"student", "STUDENT"}, {"firstlogin", "STUDENT"}, {"teacher", "TEACHER"}} {
				u, e := identity.CreateUser(tx, entry.name, entry.name, password, entry.role)
				if e != nil {
					return e
				}
				if e = tx.Model(&u).Update("must_change_password", entry.name == "firstlogin").Error; e != nil {
					return e
				}
			}
			return nil
		}))
	}
	runtimeURL := *parsed
	runtimeURL.User = url.UserPassword("estude_api", "local_api_password")
	runtime, err := database.Open(runtimeURL.String())
	must(t, err)
	defer database.Close(runtime)
	store := tenancy.NewStore(runtime)
	cache, _, err := jobs.Redis(os.Getenv("ESTUDE_TEST_REDIS_URL"))
	must(t, err)
	defer cache.Close()
	cfg := config.Config{Environment: "development", JWTSecret: strings.Repeat("mobile-jwt-", 5), JWTIssuer: "mobile", JWTAudience: "school", AccessTTL: time.Hour, SessionTTL: time.Hour}
	service := &identity.Service{Store: store, Config: cfg, Tokens: security.Tokens{Config: cfg}}
	router := (&httpapi.Server{Config: cfg, DB: runtime, Redis: cache, Tenants: store, Identity: service}).Router()
	call := func(tenant tenancy.Tenant, portal, method, path, token string, body any, want int) *httptest.ResponseRecorder {
		t.Helper()
		data, _ := json.Marshal(body)
		req := httptest.NewRequest(method, "https://"+portal+"-"+tenant.Slug+".localhost/api/v1"+path, bytes.NewReader(data))
		req.Header.Set("Origin", "https://"+portal+"-"+tenant.Slug+".localhost")
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s got %d want %d: %s", method, path, rec.Code, want, rec.Body.String())
		}
		return rec
	}
	type session struct {
		AccessToken      string        `json:"accessToken"`
		RefreshToken     string        `json:"refreshToken"`
		User             identity.User `json:"user"`
		RefreshExpiresAt time.Time     `json:"refreshExpiresAt"`
	}
	decode := func(rec *httptest.ResponseRecorder) session {
		t.Helper()
		var envelope struct {
			Data session `json:"data"`
		}
		must(t, json.Unmarshal(rec.Body.Bytes(), &envelope))
		return envelope.Data
	}
	login := func(tenant tenancy.Tenant, account string) session {
		rec := call(tenant, "student", "POST", "/auth/student/mobile/login", "", map[string]string{"accountName": account, "password": password}, 200)
		if len(rec.Result().Cookies()) != 0 || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("native credentials must not create cookies or be cached")
		}
		s := decode(rec)
		if s.AccessToken == "" || len(s.RefreshToken) < 32 || !s.RefreshExpiresAt.After(time.Now()) {
			t.Fatal("missing native credentials")
		}
		return s
	}
	t.Run("tenant selection precedes login and accounts remain separate", func(t *testing.T) {
		x := login(a, "student")
		y := login(b, "student")
		if x.User.ID == y.User.ID {
			t.Fatal("accounts must be tenant-local")
		}
		call(b, "student", "GET", "/auth/me", x.AccessToken, nil, 401)
		call(a, "student", "GET", "/auth/me", x.AccessToken, nil, 200)
	})
	t.Run("native rotation cross-tenant rejection and replay revocation", func(t *testing.T) {
		x := login(a, "student")
		call(b, "student", "POST", "/auth/student/mobile/refresh-token", "", map[string]string{"refreshToken": x.RefreshToken}, 401)
		rec := call(a, "student", "POST", "/auth/student/mobile/refresh-token", "", map[string]string{"refreshToken": x.RefreshToken}, 200)
		y := decode(rec)
		if y.RefreshToken == x.RefreshToken || len(y.RefreshToken) < 32 || y.RefreshExpiresAt.UnixMicro() != x.RefreshExpiresAt.UnixMicro() {
			t.Fatal("rotation must preserve absolute expiry")
		}
		call(a, "student", "POST", "/auth/student/mobile/refresh-token", "", map[string]string{"refreshToken": x.RefreshToken}, 401)
		call(a, "student", "GET", "/auth/me", y.AccessToken, nil, 401)
	})
	t.Run("first login does not require email or OTP", func(t *testing.T) {
		x := login(b, "firstlogin")
		if !x.User.RequiresFirstLoginSetup {
			t.Fatal("setup flag missing")
		}
		call(b, "student", "POST", "/auth/student/first-login/complete", x.AccessToken, map[string]string{"newPassword": "NewMobile@123", "confirmNewPassword": "NewMobile@123"}, 200)
		call(b, "student", "POST", "/auth/student/mobile/refresh-token", "", map[string]string{"refreshToken": x.RefreshToken}, 401)
	})
	t.Run("student-only native routes and web cookie contract", func(t *testing.T) {
		call(b, "teacher", "POST", "/auth/teacher/mobile/login", "", map[string]string{"accountName": "teacher", "password": password}, 403)
		call(b, "student", "POST", "/auth/student/mobile/login", "", map[string]string{"accountName": "teacher", "password": password}, 401)
		rec := call(b, "student", "POST", "/auth/student/login", "", map[string]string{"accountName": "student", "password": password}, 200)
		if decode(rec).RefreshToken != "" || len(rec.Result().Cookies()) != 1 {
			t.Fatal("web refresh must remain an HttpOnly cookie")
		}
	})
}
