package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/exams"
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

func TestExamPrintTemplates(t *testing.T) {
	dsn := os.Getenv("ESTUDE_TEST_OWNER_URL")
	if dsn == "" {
		t.Skip("run ESTUDE_TEST_RUN=TestExamPrintTemplates bash scripts/test-g01.sh")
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
	tenant := provision(t, owner, "printtpl-"+uuid.NewString()[:8], "Course admin fixture")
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
	admin, err := ids.Authenticate(ctx, tenant, login.AccessToken)
	must(t, err)
	ac := &academic.Service{Store: store}
	router := (&httpapi.Server{Config: cfg, DB: runtime, Redis: cache, Tenants: store, Identity: ids, Academic: ac, Exams: &exams.Service{Store: store}}).Router()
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
	var templates []exams.PrintTemplate
	call("GET", "/exam-print-templates", nil, 200, &templates)
	if len(templates) != 19 || !templates[0].IsDefault || templates[0].Config.SchoolMode != "CURRENT" {
		t.Fatalf("missing default templates: %+v", templates)
	}
	byCode := map[string]exams.PrintTemplate{}
	for _, row := range templates {
		if row.Config.StructureCode != "" {
			byCode[row.Config.StructureCode] = row
			if len(row.Config.Sections) == 0 {
				t.Fatal("preset has no sections", row.Name)
			}
		}
	}
	if len(byCode) != 16 || byCode["CHECK_15"].Config.DurationMinutes != 15 || byCode["CHECK_30"].Config.Sections[1].Count != 2 || byCode["THPT_GEOGRAPHY"].Config.Sections[0].Count != 18 || byCode["THPT_LITERATURE"].Config.Sections[0].Count != 5 {
		t.Fatal("missing realistic seeded structures", byCode)
	}
	seeded := templates[0]
	config := byCode["THPT_MATH"].Config
	config.SchoolMode = "HIDDEN"
	config.DateMode = "CUSTOM"
	config.CustomDate = "2026-12-18"
	config.TimeMode = "CUSTOM"
	config.CustomTime = "07:30"
	config.DurationMinutes = 60
	config.Title = "KIỂM TRA GIỮA KỲ"
	config.FontSize = 14
	in := exams.PrintTemplateInput{Name: "Mẫu riêng", Config: config}
	var created exams.PrintTemplate
	call("POST", "/exam-print-templates", in, 201, &created)
	if len(created.Config.Sections) != 3 || created.Config.Sections[2].Count != 6 {
		t.Fatal("save lost section counts")
	}
	badStructure := in
	badStructure.Name = "Invalid structure"
	badStructure.Config.Sections = []exams.PrintTemplateSection{{Title: "Invalid", Type: "SINGLE_CHOICE", Count: 201, Points: 10}}
	call("POST", "/exam-print-templates", badStructure, 400, nil)
	if created.Revision != 1 || !reflect.DeepEqual(created.Config, config) || created.IsDefault {
		t.Fatal("create did not persist configuration")
	}
	call("POST", "/exam-print-templates", in, 409, nil)
	bad := in
	bad.Name = "Ngày lỗi"
	bad.Config.CustomDate = "2026-02-30"
	call("POST", "/exam-print-templates", bad, 400, nil)
	bad = in
	bad.Name = "Giờ lỗi"
	bad.Config.CustomTime = "25:00"
	call("POST", "/exam-print-templates", bad, 400, nil)
	bad = in
	bad.Name = "Trường lỗi"
	bad.Config.SchoolMode = "CUSTOM"
	bad.Config.CustomSchoolName = ""
	call("POST", "/exam-print-templates", bad, 400, nil)
	bad = in
	bad.Name = "Thời lượng lỗi"
	bad.Config.DurationMinutes = -1
	call("POST", "/exam-print-templates", bad, 400, nil)
	update := exams.PrintTemplateInput{Name: created.Name, Config: created.Config, IsDefault: true, Revision: created.Revision}
	call("PUT", "/exam-print-templates/"+created.ID.String(), update, 200, &created)
	call("GET", "/exam-print-templates", nil, 200, &templates)
	defaults := 0
	for _, row := range templates {
		if row.IsDefault {
			defaults++
			if row.ID != created.ID {
				t.Fatal("wrong default")
			}
		}
	}
	if defaults != 1 {
		t.Fatalf("expected one default got %d", defaults)
	}
	call("PUT", "/exam-print-templates/"+created.ID.String(), update, 409, nil)
	call("DELETE", "/exam-print-templates/"+created.ID.String(), map[string]any{"revision": created.Revision}, 409, nil)
	call("GET", "/exam-print-templates", nil, 200, &templates)
	var old exams.PrintTemplate
	for _, row := range templates {
		if row.ID == seeded.ID {
			old = row
		}
	}
	if old.IsDefault || old.Revision <= seeded.Revision {
		t.Fatal("old default did not advance revision")
	}
	call("DELETE", "/exam-print-templates/"+old.ID.String(), map[string]any{"revision": old.Revision}, 200, nil)
	call("GET", "/exam-print-templates", nil, 200, &templates)
	if len(templates) != 19 {
		t.Fatal("deleted template remains selectable")
	}
	call("PUT", "/exam-print-templates/"+old.ID.String(), exams.PrintTemplateInput{Name: old.Name, Config: old.Config, Revision: old.Revision}, 404, nil)
	// API roles and live permission checks are required even if the UI hides save.
	var teacher identity.User
	must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
		var e error
		teacher, e = identity.CreateUser(tx, "Template Teacher", "template-teacher", password, "TEACHER")
		return e
	}))
	teacherLogin, err := ids.Login(ctx, tenant, "teacher", teacher.AccountName, password, "fixture", "127.0.0.1")
	must(t, err)
	adminToken := login.AccessToken
	login.AccessToken = teacherLogin.AccessToken
	requestPortal = "teacher"
	call("GET", "/exam-print-templates", nil, 200, &templates)
	call("POST", "/exam-print-templates", exams.PrintTemplateInput{Name: "Teacher write", Config: config}, 403, nil)
	call("PUT", "/exam-print-templates/"+created.ID.String(), exams.PrintTemplateInput{Name: created.Name, Config: config, IsDefault: true, Revision: created.Revision}, 403, nil)
	call("DELETE", "/exam-print-templates/"+created.ID.String(), map[string]any{"revision": created.Revision}, 403, nil)
	login.AccessToken = adminToken
	requestPortal = "admin"
	// Cross-tenant IDs are unavailable; each school has independent seeded data.
	other := provision(t, owner, "printother-"+uuid.NewString()[:8], "Other print school")
	var rows []exams.PrintTemplate
	rows, err = (&exams.Service{Store: store}).PrintTemplates(ctx, other, admin)
	if err == nil {
		t.Fatal("a principal from another tenant must not read settings")
	}
	var auditCount int64
	must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error { return tx.Table("exam_print_template_audits").Count(&auditCount).Error }))
	if auditCount != 3 {
		t.Fatalf("expected create/default/delete audits got %d", auditCount)
	}
	_ = rows
}
