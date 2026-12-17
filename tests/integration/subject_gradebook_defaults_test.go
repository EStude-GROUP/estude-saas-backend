package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/gradebook"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/config"
	"github.com/EStude-IUH/estude-backend/internal/platform/database"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/security"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/EStude-IUH/estude-backend/internal/transport/httpapi"
	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
)

func TestSubjectGradebookDefaults(t *testing.T) {
	dsn := os.Getenv("ESTUDE_TEST_OWNER_URL")
	if dsn == "" {
		t.Skip("run ESTUDE_TEST_RUN=TestSubjectGradebookDefaults bash scripts/test-g01.sh")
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
	tenant := provision(t, owner, "subjectbook-"+uuid.NewString()[:8], "Course admin fixture")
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
	router := (&httpapi.Server{Config: cfg, DB: runtime, Redis: cache, Tenants: store, Identity: ids, Academic: ac, Gradebook: &gradebook.Service{Store: store}}).Router()
	send := func(method, path, contentType string, data []byte, want int, target any) {
		t.Helper()
		req := httptest.NewRequest(method, "http://admin-"+tenant.Slug+".localhost/api/v1"+path, bytes.NewReader(data))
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
	now := time.Now().UTC()
	date := func(at time.Time) string { return at.Format("2006-01-02") }
	start, mid, end := now.AddDate(0, -1, 0), now.AddDate(0, 4, 0), now.AddDate(0, 10, 0)
	year, err := ac.SaveYear(ctx, tenant, admin, uuid.Nil, academic.YearInput{Name: ptr("Template year"), StartsAt: ptr(date(start)), EndsAt: ptr(date(end)), Status: ptr("ACTIVE"), Terms: []academic.Dates{{StartsAt: date(start), EndsAt: date(mid)}, {StartsAt: date(mid.AddDate(0, 0, 1)), EndsAt: date(end)}}}, false)
	must(t, err)
	terms, err := ac.Terms(ctx, tenant, admin, &year.ID)
	must(t, err)
	_, err = ac.SaveTerm(ctx, tenant, admin, terms[0].ID, academic.TermInput{Status: ptr("ACTIVE")}, false)
	must(t, err)
	class, err := ac.SaveClass(ctx, tenant, admin, uuid.Nil, academic.ClassInput{AcademicYearID: &year.ID, Code: ptr("TPL1"), Name: ptr("Template class")}, false)
	must(t, err)
	var subject academic.Subject
	call("POST", "/subjects", map[string]any{"code": "TPL", "name": "Template subject"}, 201, &subject)
	if subject.GradebookPolicy != academic.DefaultSubjectGradebookPolicy() {
		t.Fatalf("new subject lacks usable defaults: %+v", subject.GradebookPolicy)
	}
	var list []academic.Subject
	call("GET", "/subjects", nil, 200, &list)
	if len(list) != 1 || list[0].GradebookPolicy != subject.GradebookPolicy {
		t.Fatal("template was not persisted")
	}
	create := func(section string, override *gradebook.Policy) academic.CourseView {
		t.Helper()
		body := map[string]any{"termId": terms[0].ID, "primaryClassId": class.ID, "subjectId": subject.ID, "sectionKey": section, "enrollmentMode": "CLASS_ROSTER"}
		if override != nil {
			body["gradebook"] = override
		}
		var course academic.CourseView
		call("POST", "/course-offerings", body, 201, &course)
		return course
	}
	readBook := func(course academic.CourseView) gradebook.Book {
		t.Helper()
		var book gradebook.Book
		must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error { return tx.Where("course_offering_id=?", course.ID).Take(&book).Error }))
		return book
	}
	first := create("FIRST", nil)
	firstBook := readBook(first)
	if firstBook.AssessmentMode != "NUMERIC" || firstBook.RegularColumns != 2 || firstBook.RegularWeight != 1 || firstBook.MidtermWeight != 2 || firstBook.FinalWeight != 3 {
		t.Fatalf("default inheritance: %+v", firstBook.Policy)
	}
	template := academic.SubjectGradebookPolicy{AssessmentMode: "COMMENT", RegularColumns: 4, RegularWeight: 1, MidtermWeight: 2, FinalWeight: 3}
	path := "/subjects/" + subject.ID.String()
	call("PATCH", path, map[string]any{"gradebookPolicy": template}, 200, &subject)
	call("PATCH", path, map[string]any{"description": "Retain template on ordinary updates"}, 200, &subject)
	if subject.GradebookPolicy != template {
		t.Fatal("ordinary edit reset template")
	}
	secondBook := readBook(create("SECOND", nil))
	if secondBook.AssessmentMode != "COMMENT" || secondBook.RegularColumns != 4 {
		t.Fatal("new course did not inherit updated template")
	}
	if book := readBook(first); book.Policy != firstBook.Policy || book.Revision != firstBook.Revision {
		t.Fatal("template change rewrote an existing book")
	}
	for _, bad := range []academic.SubjectGradebookPolicy{
		{AssessmentMode: "NUMERIC", RegularColumns: 0, RegularWeight: 1, MidtermWeight: 2, FinalWeight: 3},
		{AssessmentMode: "NUMERIC", RegularColumns: 2, RegularWeight: -1, MidtermWeight: 2, FinalWeight: 3},
		{AssessmentMode: "OTHER", RegularColumns: 2, RegularWeight: 1, MidtermWeight: 2, FinalWeight: 3},
	} {
		call("PATCH", path, map[string]any{"gradebookPolicy": bad}, 400, nil)
	}
	call("GET", "/subjects", nil, 200, &list)
	if list[0].GradebookPolicy != template {
		t.Fatal("rejected update changed template")
	}
	// Existing API clients may still send an explicit course policy.
	override := gradebook.Policy{AssessmentMode: "NUMERIC", RegularColumns: 3, RegularWeight: 2, MidtermWeight: 3, FinalWeight: 4}
	if book := readBook(create("OVERRIDE", &override)); book.RegularColumns != 3 || book.AssessmentMode != "NUMERIC" || book.FinalWeight != 4 {
		t.Fatal("legacy explicit policy was lost")
	}
	// Excel import inherits the individual subject, including COMMENT grading.
	file := excelize.NewFile()
	defer file.Close()
	rows := [][]any{{"CLASS_CODE", "SUBJECT_CODE", "PRIMARY_TEACHER", "DISPLAY_NAME", "REGULAR_COLUMNS"}, {class.Code, subject.Code, "", "", ""}}
	for i, row := range rows {
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		must(t, file.SetSheetRow("Sheet1", cell, &row))
	}
	workbook, err := file.WriteToBuffer()
	must(t, err)
	var upload bytes.Buffer
	form := multipart.NewWriter(&upload)
	part, err := form.CreateFormFile("file", "courses.xlsx")
	must(t, err)
	_, err = part.Write(workbook.Bytes())
	must(t, err)
	must(t, form.WriteField("termId", terms[1].ID.String()))
	must(t, form.Close())
	var imported academic.ImportResult
	send("POST", "/course-offerings/import", form.FormDataContentType(), upload.Bytes(), 201, &imported)
	if imported.CreatedCount != 1 {
		t.Fatalf("import failed: %+v", imported)
	}
	var importedBook gradebook.Book
	must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
		return tx.Where("class_id=? AND subject_id=? AND term_id=?", class.ID, subject.ID, terms[1].ID).Take(&importedBook).Error
	}))
	if importedBook.AssessmentMode != "COMMENT" || importedBook.RegularColumns != 4 {
		t.Fatal("Excel did not inherit the subject template")
	}
	// Imported subjects also receive the same baseline without form configuration.
	subjectsFile := excelize.NewFile()
	defer subjectsFile.Close()
	subjectRows := [][]any{{"SUBJECT_CODE", "SUBJECT_NAME", "VIETNAMESE_NAME", "DESCRIPTION", "STATUS"}, {"IMPTPL", "Imported template", "Môn nhập mẫu", "", "ACTIVE"}}
	for i, row := range subjectRows {
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		must(t, subjectsFile.SetSheetRow("Sheet1", cell, &row))
	}
	subjectData, err := subjectsFile.WriteToBuffer()
	must(t, err)
	result, err := ac.ImportSubjects(ctx, tenant, admin, subjectData.Bytes())
	must(t, err)
	if result.CreatedCount != 1 {
		t.Fatalf("subject import failed: %+v", result)
	}
	call("GET", "/subjects", nil, 200, &list)
	for _, s := range list {
		if s.Code == "IMPTPL" && s.GradebookPolicy != academic.DefaultSubjectGradebookPolicy() {
			t.Fatal("imported subject lacks defaults")
		}
	}
}
