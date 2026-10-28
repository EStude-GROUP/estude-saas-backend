package integration

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/config"
	"github.com/EStude-IUH/estude-backend/internal/platform/database"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/EStude-IUH/estude-backend/internal/transport/httpapi"
	"github.com/google/uuid"
	"golang.org/x/text/unicode/norm"
)

func TestSchoolDirectory(t *testing.T) {
	dsn := os.Getenv("ESTUDE_TEST_OWNER_URL")
	if dsn == "" {
		t.Skip("run isolated scripts/test-g01.sh")
	}
	parsed, err := url.Parse(dsn)
	if err != nil || parsed.Path != "/estude_saas_test" || os.Getenv("ESTUDE_INTEGRATION_ISOLATED") != "1" {
		t.Fatal("requires isolated fixture")
	}
	owner, err := database.Open(dsn)
	must(t, err)
	defer database.Close(owner)
	must(t, tenancy.MigrateControl(context.Background(), owner))
	key := uuid.NewString()[:8]
	a := provision(t, owner, "directoryalpha-"+key, "Lê Quý Đôn "+key)
	b := provision(t, owner, "directorybeta-"+key, norm.NFD.String("Nguyễn Trãi "+key))
	hidden := provision(t, owner, "directory-hidden-"+key, "Trường ẩn "+key)
	must(t, tenancy.SetStatus(context.Background(), owner, hidden.Slug, "SUSPENDED", "directory-test"))
	legacy := provision(t, owner, "directory-legacy-"+key, "Trường cũ "+key)
	must(t, owner.Exec(`UPDATE platform.tenant_domains SET hostname=? WHERE tenant_id=? AND portal='student'`, "student."+legacy.Slug+".saas.localhost", legacy.ID).Error)
	// Use the ordinary API login, which has no access to control-plane settings.
	runtimeURL := *parsed
	runtimeURL.User = url.UserPassword("estude_api", "local_api_password")
	runtime, err := database.Open(runtimeURL.String())
	must(t, err)
	defer database.Close(runtime)
	cache, _, err := jobs.Redis(os.Getenv("ESTUDE_TEST_REDIS_URL"))
	must(t, err)
	defer cache.Close()
	store := tenancy.NewStore(runtime)
	router := (&httpapi.Server{Config: config.Config{Environment: "development", BaseDomain: "localhost"}, DB: runtime, Redis: cache, Tenants: store, Identity: &identity.Service{Store: store}}).Router()
	call := func(params url.Values, want int) map[string]json.RawMessage {
		t.Helper()
		req := httptest.NewRequest("GET", "https://saas-api.localhost/api/v1/public/schools?"+params.Encode(), nil)
		// Neither a tenant host, a bearer token nor a valid tenant header is required.
		req.Header.Set("X-Tenant-Slug", "nonexistent-school")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("directory %s: got %d want %d: %s", params.Encode(), rec.Code, want, rec.Body.String())
		}
		var envelope struct{ Data map[string]json.RawMessage }
		must(t, json.Unmarshal(rec.Body.Bytes(), &envelope))
		return envelope.Data
	}
	items := func(data map[string]json.RawMessage) []map[string]string {
		t.Helper()
		var rows []map[string]string
		must(t, json.Unmarshal(data["items"], &rows))
		return rows
	}
	t.Run("active current student portals only and public fields only", func(t *testing.T) {
		rows := items(call(url.Values{"q": {key}}, 200))
		if len(rows) != 2 {
			t.Fatalf("expected active schools only, got %v", rows)
		}
		for _, row := range rows {
			if len(row) != 5 || row["id"] == "" || row["name"] == "" || row["slug"] == "" || row["portalUrl"] != "https://student-"+row["slug"]+".localhost" || row["logoUrl"] != row["portalUrl"]+"/api/v1/tenant/logo" {
				t.Fatalf("invalid public identity: %v", row)
			}
		}
		if rows := items(call(url.Values{"q": {key}, "baseDomain": {"other.example"}}, 200)); len(rows) != 0 {
			t.Fatal("returned a portal outside configured suffix")
		}
	})
	t.Run("Vietnamese accented accentless decomposed and slug searches", func(t *testing.T) {
		for query, expected := range map[string]string{
			"LÊ QUÝ ĐÔN " + key:  a.ID.String(),
			"le don " + key:      a.ID.String(),
			"nguyen trai " + key: b.ID.String(),
			"Nguyễn Trãi " + key: b.ID.String(),
			a.Slug:               a.ID.String(),
		} {
			rows := items(call(url.Values{"q": {query}}, 200))
			if len(rows) != 1 || rows[0]["id"] != expected {
				t.Fatalf("search %q: %v", query, rows)
			}
		}
	})
	t.Run("stable pagination and no duplicate schools", func(t *testing.T) {
		first := call(url.Values{"q": {key}, "limit": {"1"}}, 200)
		second := call(url.Values{"q": {key}, "limit": {"1"}, "offset": {"1"}}, 200)
		if string(first["hasMore"]) != "true" || string(first["nextOffset"]) != "1" || string(second["hasMore"]) != "false" || string(second["nextOffset"]) != "null" {
			t.Fatal("incorrect page metadata")
		}
		if items(first)[0]["id"] == items(second)[0]["id"] {
			t.Fatal("duplicate school across pages")
		}
	})
	t.Run("invalid requests are bounded", func(t *testing.T) {
		for _, params := range []url.Values{
			{"limit": {"0"}}, {"limit": {"51"}}, {"limit": {"abc"}},
			{"offset": {"-1"}}, {"offset": {"100001"}}, {"offset": {"abc"}},
			{"baseDomain": {"https://evil.test/path"}}, {"q": {strings.Repeat("đ", 101)}},
		} {
			call(params, 400)
		}
	})
}
