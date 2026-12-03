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

func TestSubjectLifecycle(t *testing.T) {
	dsn := os.Getenv("ESTUDE_TEST_OWNER_URL")
	if dsn == "" {
		t.Skip("run ESTUDE_TEST_RUN=TestSubjectLifecycle bash scripts/test-g01.sh")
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
	tenant := provision(t, owner, "subject-"+uuid.NewString()[:8], "Subject fixture")
	runtimeURL := *parsed
	runtimeURL.User = url.UserPassword("estude_api", "local_api_password")
	runtime, err := database.Open(runtimeURL.String())
	must(t, err)
	defer database.Close(runtime)
	store := tenancy.NewStore(runtime)
	cache, _, err := jobs.Redis(os.Getenv("ESTUDE_TEST_REDIS_URL"))
	must(t, err)
	defer cache.Close()
	cfg := config.Config{Environment: "development", JWTSecret: strings.Repeat("subject-fixture-", 3), JWTIssuer: "subject", JWTAudience: "school", AccessTTL: time.Hour, SessionTTL: time.Hour}
	ids := &identity.Service{Store: store, Config: cfg, Tokens: security.Tokens{Config: cfg}}
	login, err := ids.Login(ctx, tenant, "admin", "admin", password, "fixture", "127.0.0.1")
	must(t, err)
	admin, err := ids.Authenticate(ctx, tenant, login.AccessToken)
	must(t, err)
	ac := &academic.Service{Store: store}
	var teacher1, teacher2 identity.User
	must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
		var err error
		teacher1, err = identity.CreateUser(tx, "Fixture One", "fixture-one", password, "TEACHER")
		if err != nil {
			return err
		}
		teacher2, err = identity.CreateUser(tx, "Fixture Two", "fixture-two", password, "TEACHER")
		return err
	}))
	router := (&httpapi.Server{Config: cfg, DB: runtime, Redis: cache, Tenants: store, Identity: ids, Academic: ac}).Router()
	call := func(method, path string, body any, want int, target any) {
		t.Helper()
		data, err := json.Marshal(body)
		must(t, err)
		req := httptest.NewRequest(method, "http://admin-"+tenant.Slug+".localhost/api/v1"+path, bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+login.AccessToken)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s got %d want %d: %s", method, path, rec.Code, want, rec.Body.String())
		}
		if target != nil {
			var response struct {
				Data json.RawMessage `json:"data"`
			}
			must(t, json.Unmarshal(rec.Body.Bytes(), &response))
			must(t, json.Unmarshal(response.Data, target))
		}
	}
	var subject academic.Subject
	call("POST", "/subjects", map[string]any{"code": "FIX-MATH", "name": "Fixture Math", "vietnameseName": "Toán mẫu"}, 201, &subject)
	path := "/subjects/" + subject.ID.String()
	// Even an unused subject cannot be deleted, and its identity is retained.
	call("DELETE", path, nil, 409, nil)
	call("PATCH", path, map[string]any{"isActive": false}, 200, &subject)
	if subject.DeletedAt != nil || subject.IsActive {
		t.Fatal("unused subject must be disabled without deletion")
	}
	call("PATCH", path, map[string]any{"isActive": true}, 200, &subject)
	now := time.Now().UTC()
	date := func(t time.Time) string { return t.Format("2006-01-02") }
	start, mid, end := now.AddDate(0, -1, 0), now.AddDate(0, 4, 0), now.AddDate(0, 10, 0)
	year, err := ac.SaveYear(ctx, tenant, admin, uuid.Nil, academic.YearInput{Name: ptr("Fixture year"), StartsAt: ptr(date(start)), EndsAt: ptr(date(end)), Status: ptr("ACTIVE"), Terms: []academic.Dates{{StartsAt: date(start), EndsAt: date(mid)}, {StartsAt: date(mid.AddDate(0, 0, 1)), EndsAt: date(end)}}}, false)
	must(t, err)
	terms, err := ac.Terms(ctx, tenant, admin, &year.ID)
	must(t, err)
	_, err = ac.SaveTerm(ctx, tenant, admin, terms[0].ID, academic.TermInput{Status: ptr("ACTIVE")}, false)
	must(t, err)
	class, err := ac.SaveClass(ctx, tenant, admin, uuid.Nil, academic.ClassInput{AcademicYearID: &year.ID, Code: ptr("FIX-01"), Name: ptr("Fixture class")}, false)
	must(t, err)
	makeCourse := func(term uuid.UUID, section string) academic.CourseView {
		t.Helper()
		row, err := ac.CreateCourse(ctx, tenant, admin, academic.CourseInput{TermID: term, PrimaryClassID: class.ID, SubjectID: subject.ID, SectionKey: section, EnrollmentMode: "CLASS_ROSTER", Teachers: []academic.CourseTeacherInput{{TeacherID: teacher1.ID, Role: "PRIMARY_TEACHER"}}})
		must(t, err)
		return row
	}
	first, second := makeCourse(terms[0].ID, "MAIN"), makeCourse(terms[1].ID, "MAIN")
	_, err = ac.ChangeCourse(ctx, tenant, admin, first.ID, uuid.Nil, "open", academic.CourseChange{})
	must(t, err)
	call("PATCH", path, map[string]any{"isActive": false}, 409, nil)
	_, err = ac.ChangeCourse(ctx, tenant, admin, first.ID, uuid.Nil, "close", academic.CourseChange{})
	must(t, err)
	// A closed course in an ACTIVE semester is insufficient.
	call("PATCH", path, map[string]any{"isActive": false, "name": "Must not apply"}, 409, nil)
	_, err = ac.SaveTerm(ctx, tenant, admin, terms[0].ID, academic.TermInput{Status: ptr("COMPLETED")}, false)
	must(t, err)
	// A different UPCOMING semester still blocks disabling the shared catalogue entry.
	call("PATCH", path, map[string]any{"isActive": false}, 409, nil)
	var list []academic.Subject
	call("GET", "/subjects?includeInactive=true", nil, 200, &list)
	if len(list) != 1 || list[0].CanDeactivate == nil || *list[0].CanDeactivate || list[0].Name != "Fixture Math" || list[0].DeactivationBlockedReason == "" {
		t.Fatal("availability or atomic validation is incorrect")
	}
	_, err = ac.SaveTerm(ctx, tenant, admin, terms[1].ID, academic.TermInput{Status: ptr("ACTIVE")}, false)
	must(t, err)
	_, err = ac.ChangeCourse(ctx, tenant, admin, second.ID, uuid.Nil, "open", academic.CourseChange{})
	must(t, err)
	_, err = ac.ChangeCourse(ctx, tenant, admin, second.ID, uuid.Nil, "close", academic.CourseChange{})
	must(t, err)
	for _, status := range []string{"COMPLETED", "LOCKED"} {
		_, err = ac.SaveTerm(ctx, tenant, admin, terms[1].ID, academic.TermInput{Status: &status}, false)
		must(t, err)
	}
	call("GET", "/subjects?includeInactive=true", nil, 200, &list)
	if list[0].CanDeactivate == nil || !*list[0].CanDeactivate {
		t.Fatal("completed/locked semesters must allow disabling")
	}
	call("PATCH", path, map[string]any{"isActive": false}, 200, &subject)
	if subject.IsActive || subject.DeletedAt != nil {
		t.Fatal("disabling must not delete the subject")
	}
	call("DELETE", path, nil, 409, nil)
	call("GET", "/subjects", nil, 200, &list)
	if len(list) != 0 {
		t.Fatal("inactive subject offered for new use")
	}
	call("GET", "/subjects?includeInactive=true", nil, 200, &list)
	if len(list) != 1 || list[0].IsActive {
		t.Fatal("inactive history disappeared")
	}
	var history academic.CourseView
	call("GET", "/course-offerings/"+first.ID.String(), nil, 200, &history)
	if history.Subject.IsActive || history.ID != first.ID {
		t.Fatal("historical course lost its inactive subject")
	}
	// Both dedicated assignment endpoints and the atomic configuration reject new teachers.
	base := "/course-offerings/" + first.ID.String()
	call("POST", base+"/teachers", map[string]any{"teacherId": teacher2.ID, "role": "CO_TEACHER"}, 409, nil)
	call("POST", base+"/primary-teacher", map[string]any{"teacherId": teacher2.ID}, 409, nil)
	call("PATCH", base+"/configuration", map[string]any{"revision": history.Revision, "teachers": []map[string]any{{"teacherId": teacher2.ID, "role": "PRIMARY_TEACHER"}}}, 409, nil)
	call("PATCH", base+"/configuration", map[string]any{"revision": history.Revision, "teachers": []map[string]any{{"teacherId": teacher1.ID, "role": "PRIMARY_TEACHER"}}}, 200, nil)
	call("POST", "/subject-teacher-assignments", map[string]any{"classId": class.ID, "subjectId": subject.ID, "teacherId": teacher2.ID}, 409, nil)
	var members struct {
		Teachers []academic.CourseTeacher `json:"teachers"`
	}
	call("GET", base+"/members", nil, 200, &members)
	if len(members.Teachers) != 1 || members.Teachers[0].TeacherID != teacher1.ID || members.Teachers[0].EffectiveTo != nil {
		t.Fatal("rejected assignment changed historical teachers")
	}
	call("POST", "/course-offerings", map[string]any{"termId": terms[1].ID, "primaryClassId": class.ID, "subjectId": subject.ID, "sectionKey": "NEW", "enrollmentMode": "CLASS_ROSTER"}, 400, nil)
	call("PATCH", path, map[string]any{"isActive": true}, 200, &subject)
	if !subject.IsActive {
		t.Fatal("reactivation failed")
	}
	call("GET", "/subjects", nil, 200, &list)
	if len(list) != 1 {
		t.Fatal("reactivated subject missing")
	}
	call("POST", base+"/teachers", map[string]any{"teacherId": teacher2.ID, "role": "CO_TEACHER"}, 200, nil)
	// Legacy assignments created without a course still respect the class calendar.
	futureYear, err := ac.SaveYear(ctx, tenant, admin, uuid.Nil, academic.YearInput{Name: ptr("Legacy future year"), StartsAt: ptr(date(end.AddDate(0, 1, 0))), EndsAt: ptr(date(end.AddDate(1, 1, 0))), Status: ptr("UPCOMING"), Terms: []academic.Dates{{StartsAt: date(end.AddDate(0, 1, 0)), EndsAt: date(end.AddDate(0, 6, 0))}, {StartsAt: date(end.AddDate(0, 6, 1)), EndsAt: date(end.AddDate(1, 1, 0))}}}, false)
	must(t, err)
	legacyClass, err := ac.SaveClass(ctx, tenant, admin, uuid.Nil, academic.ClassInput{AcademicYearID: &futureYear.ID, Code: ptr("LEGACY"), Name: ptr("Legacy fixture class")}, false)
	must(t, err)
	var legacy academic.Subject
	call("POST", "/subjects", map[string]any{"code": "LEGACY", "name": "Legacy subject"}, 201, &legacy)
	call("POST", "/subject-teacher-assignments", map[string]any{"classId": legacyClass.ID, "subjectId": legacy.ID, "teacherId": teacher1.ID}, 201, nil)
	call("PATCH", "/subjects/"+legacy.ID.String(), map[string]any{"isActive": false}, 409, nil)
}
