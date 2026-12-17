package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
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

func TestPermissionAccountFilters(t *testing.T) {
	dsn := os.Getenv("ESTUDE_TEST_OWNER_URL")
	if dsn == "" {
		t.Skip("run ESTUDE_TEST_RUN=TestPermissionAccountFilters bash scripts/test-g01.sh")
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
	tenant := provision(t, owner, "permusers-"+uuid.NewString()[:8], "Permission account fixture")
	runtimeURL := *parsed
	runtimeURL.User = url.UserPassword("estude_api", "local_api_password")
	runtime, err := database.Open(runtimeURL.String())
	must(t, err)
	defer database.Close(runtime)
	store := tenancy.NewStore(runtime)
	cache, _, err := jobs.Redis(os.Getenv("ESTUDE_TEST_REDIS_URL"))
	must(t, err)
	defer cache.Close()
	cfg := config.Config{Environment: "development", JWTSecret: strings.Repeat("course-admin-fix-", 3), JWTIssuer: "course-admin", JWTAudience: "school", AccessTTL: time.Hour, SessionTTL: time.Hour}
	ids := &identity.Service{Store: store, Config: cfg, Tokens: security.Tokens{Config: cfg}}
	login, err := ids.Login(ctx, tenant, "admin", "admin", password, "fixture", "127.0.0.1")
	must(t, err)
	_, err = ids.Authenticate(ctx, tenant, login.AccessToken)
	must(t, err)
	ac := &academic.Service{Store: store}
	router := (&httpapi.Server{Config: cfg, DB: runtime, Redis: cache, Tenants: store, Identity: ids, Academic: ac}).Router()
	requestPortal := "admin"
	send := func(method, path, contentType string, data []byte, want int, target any) {
		t.Helper()
		req := httptest.NewRequest(method, "http://"+requestPortal+"-"+tenant.Slug+".localhost/api/v1"+path, bytes.NewReader(data))
		req.Header.Set("Content-Type", contentType)
		req.Header.Set("Authorization", "Bearer "+login.AccessToken)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s: got %d want %d: %s", method, path, rec.Code, want, rec.Body.String())
		}
		if target != nil {
			var response struct {
				Data json.RawMessage `json:"data"`
			}
			must(t, json.Unmarshal(rec.Body.Bytes(), &response))
			must(t, json.Unmarshal(response.Data, target))
		}
	}
	call := func(method, path string, body any, want int, target any) {
		t.Helper()
		data, err := json.Marshal(body)
		must(t, err)
		send(method, path, "application/json", data, want, target)
	}

	var teacher, otherTeacher, student identity.User
	must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
		var err error
		teacher, err = identity.CreateUser(tx, "Nguyễn Thùy Trang", "gv001", password, "TEACHER")
		if err != nil {
			return err
		}
		otherTeacher, err = identity.CreateUser(tx, "Trần Bình", "gv002", password, "TEACHER")
		if err != nil {
			return err
		}
		for i := 0; i < 55; i++ {
			u := identity.User{ID: uuid.New(), FullName: fmt.Sprintf("Học sinh %02d", i), AccountName: fmt.Sprintf("hs%03d", i), PasswordHash: teacher.PasswordHash, Role: "STUDENT", Status: "ACTIVE", Keyword: fmt.Sprintf("hoc sinh %02d hs%03d", i, i)}
			if err := tx.Create(&u).Error; err != nil {
				return err
			}
			student = u
		}
		if err := tx.Model(&otherTeacher).Update("must_change_password", false).Error; err != nil {
			return err
		}
		email, phone := "trang@example.test", "0901234567"
		return tx.Model(&teacher).Updates(map[string]any{"email": email, "phone_number": phone}).Error
	}))
	var policy identity.Snapshot
	call("GET", "/permissions/policy", nil, 200, &policy)
	var teacherGroup, studentGroup uuid.UUID
	for _, g := range policy.Policy.Groups {
		if g.DefaultFor != nil && *g.DefaultFor == "TEACHER" {
			teacherGroup = g.ID
		}
		if g.DefaultFor != nil && *g.DefaultFor == "STUDENT" {
			studentGroup = g.ID
		}
	}
	assign := func(id uuid.UUID, groups any) {
		t.Helper()
		var changed identity.PolicyChange
		call("PATCH", "/permissions/users/"+id.String(), map[string]any{"groupIds": groups, "revision": policy.Revision}, 200, &changed)
		policy = changed.Snapshot
	}
	assign(teacher.ID, []uuid.UUID{studentGroup})
	assign(student.ID, []uuid.UUID{})
	list := func(query string, total int64) identity.PermissionUsersPage {
		t.Helper()
		var result identity.PermissionUsersPage
		call("GET", "/permissions/users?"+query, nil, 200, &result)
		if result.Meta.Total != total {
			t.Fatalf("query %s: total %d want %d: %+v", query, result.Meta.Total, total, result)
		}
		return result
	}
	first := list("page=1&limit=20&role=STUDENT", 55)
	last := list("page=3&limit=20&role=STUDENT", 55)
	if len(first.Items) != 20 || len(last.Items) != 15 || last.Meta.TotalPages != 3 {
		t.Fatal("pagination lost accounts beyond the original 50", last.Meta)
	}
	seen := map[string]bool{}
	for _, item := range first.Items {
		seen[item["id"].(string)] = true
	}
	for _, item := range last.Items {
		if seen[item["id"].(string)] {
			t.Fatal("pagination repeats rows")
		}
	}
	list("page=1&search=nguyen+thuy+trang&role=TEACHER", 1)
	list("page=1&search=trang%40example.test", 1)
	list("page=1&search=0901234567", 1)
	list("page=1&search=%25", 0)
	list("page=1&role=TEACHER&assignment=default", 1)
	custom := list("page=1&assignment=custom", 2)
	for _, row := range custom.Items {
		if row["custom"] != true {
			t.Fatal("explicit empty assignment is not custom")
		}
	}
	list("page=1&groupId="+teacherGroup.String(), 1)
	list("page=1&groupId="+studentGroup.String(), 55) // 54 default students plus the explicitly assigned teacher.
	list("page=1&groupId="+studentGroup.String()+"&assignment=custom&role=TEACHER", 1)
	list("page=1&groupId="+studentGroup.String()+"&assignment=default&role=STUDENT", 54)
	list("page=1&groupId="+uuid.NewString(), 0)
	assign(teacher.ID, nil)
	list("page=1&groupId="+teacherGroup.String(), 2)
	list("page=1&assignment=custom", 1)
	var legacy []map[string]any
	call("GET", "/permissions/users?search=gv001", nil, 200, &legacy)
	if len(legacy) != 1 {
		t.Fatal("legacy API no longer returns an array")
	}
	for _, query := range []string{"page=0", "page=no", "page=1&limit=101", "page=1&role=UNKNOWN", "page=1&assignment=all", "page=1&groupId=invalid"} {
		call("GET", "/permissions/users?"+query, nil, 400, nil)
	}
	// Authentication and authorization are still enforced by the endpoint.
	teacherLogin, err := ids.Login(ctx, tenant, "teacher", "gv002", password, "fixture", "127.0.0.1")
	must(t, err)
	login = teacherLogin
	requestPortal = "teacher"
	call("GET", "/permissions/users?page=1", nil, 403, nil)
}
