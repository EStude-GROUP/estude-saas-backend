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

func TestUserProvinceCity(t *testing.T) {
	dsn := os.Getenv("ESTUDE_TEST_OWNER_URL")
	if dsn == "" {
		t.Skip("run ESTUDE_TEST_RUN=TestUserProvinceCity bash scripts/test-g01.sh")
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
	tenant := provision(t, owner, "province-"+uuid.NewString()[:8], "Province fixture")
	runtimeURL := *parsed
	runtimeURL.User = url.UserPassword("estude_api", "local_api_password")
	runtime, err := database.Open(runtimeURL.String())
	must(t, err)
	defer database.Close(runtime)
	store := tenancy.NewStore(runtime)
	cache, _, err := jobs.Redis(os.Getenv("ESTUDE_TEST_REDIS_URL"))
	must(t, err)
	defer cache.Close()
	cfg := config.Config{Environment: "development", JWTSecret: strings.Repeat("province-fixture-", 3), JWTIssuer: "province", JWTAudience: "school", AccessTTL: time.Hour, SessionTTL: time.Hour}
	ids := &identity.Service{Store: store, Config: cfg, Tokens: security.Tokens{Config: cfg}}
	login, err := ids.Login(ctx, tenant, "admin", "admin", password, "fixture", "127.0.0.1")
	must(t, err)
	router := (&httpapi.Server{Config: cfg, DB: runtime, Redis: cache, Tenants: store, Identity: ids}).Router()
	call := func(method, path string, body any, want int) identity.User {
		t.Helper()
		var content bytes.Buffer
		if body != nil {
			must(t, json.NewEncoder(&content).Encode(body))
		}
		req := httptest.NewRequest(method, "http://admin-"+tenant.Slug+".localhost/api/v1"+path, &content)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+login.AccessToken)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s got %d want %d: %s", method, path, rec.Code, want, rec.Body.String())
		}
		if want != 200 {
			return identity.User{}
		}
		var envelope struct {
			Data identity.User `json:"data"`
		}
		must(t, json.Unmarshal(rec.Body.Bytes(), &envelope))
		return envelope.Data
	}
	for _, role := range []string{"STUDENT", "TEACHER", "PARENT"} {
		t.Run(role, func(t *testing.T) {
			var user identity.User
			must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
				var e error
				user, e = identity.CreateUser(tx, "Fixture "+role, "province-"+strings.ToLower(role), password, role)
				return e
			}))
			path := "/users/" + user.ID.String()
			values := map[string]any{"provinceCity": "  Thành phố Hồ Chí Minh  ", "wardCommune": "  Phường Sài Gòn  ", "specificAddress": "  10 Đường mẫu  "}
			expected := map[string]string{"provinceCity": "Thành phố Hồ Chí Minh", "wardCommune": "Phường Sài Gòn", "specificAddress": "10 Đường mẫu"}
			check := func(got identity.User, cleared bool) {
				t.Helper()
				for key, ptr := range map[string]*string{"provinceCity": got.ProvinceCity, "wardCommune": got.WardCommune, "specificAddress": got.SpecificAddress} {
					if cleared {
						if ptr != nil {
							t.Fatalf("%s was not cleared", key)
						}
						continue
					}
					if ptr == nil || *ptr != expected[key] {
						t.Fatalf("%s was not persisted/preserved", key)
					}
				}
			}
			// A fresh/upgraded schema starts with an unset ward and address.
			check(call("GET", path, nil, 200), true)
			call("PATCH", path, values, 200)
			check(call("GET", path, nil, 200), false)
			call("PATCH", path, map[string]any{"fullName": "Renamed fixture"}, 200)
			check(call("GET", path, nil, 200), false)
			for key := range values {
				for _, invalid := range []any{strings.Repeat("ắ", 501), 123} {
					call("PATCH", path, map[string]any{key: invalid, "fullName": "Must not apply"}, 400)
					got := call("GET", path, nil, 200)
					if got.FullName != "Renamed fixture" {
						t.Fatal("invalid update was not atomic")
					}
					check(got, false)
				}
			}
			for _, empty := range []any{nil, "   "} {
				call("PATCH", path, values, 200)
				call("PATCH", path, map[string]any{"provinceCity": empty, "wardCommune": empty, "specificAddress": empty}, 200)
				check(call("GET", path, nil, 200), true)
			}
		})
	}
}
