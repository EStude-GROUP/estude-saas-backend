package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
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

// Covers the administrator course list (server paging/filters beyond the old
// 200-row cap), cancelling mistaken drafts and bulk creation from Excel.
func TestCourseAdministration(t *testing.T) {
	dsn := os.Getenv("ESTUDE_TEST_OWNER_URL")
	if dsn == "" {
		t.Skip("run ESTUDE_TEST_RUN=TestCourseAdministration bash scripts/test-g01.sh")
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
	tenant := provision(t, owner, "courseadm-"+uuid.NewString()[:8], "Course admin fixture")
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
	var teacher identity.User
	must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
		var err error
		teacher, err = identity.CreateUser(tx, "Course Teacher", "course-teacher", password, "TEACHER")
		return err
	}))
	router := (&httpapi.Server{Config: cfg, DB: runtime, Redis: cache, Tenants: store, Identity: ids, Academic: ac, Gradebook: &gradebook.Service{Store: store}}).Router()
	requests := 0
	send := func(method, path, contentType string, body []byte, want int, target any) {
		t.Helper()
		req := httptest.NewRequest(method, "http://admin-"+tenant.Slug+".localhost/api/v1"+path, bytes.NewReader(body))
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		req.Header.Set("Authorization", "Bearer "+login.AccessToken)
		// Stay under the per-address API rate limit.
		requests++
		req.RemoteAddr = fmt.Sprintf("192.0.2.%d:1000", requests/100+1)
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
	call := func(method, path string, body any, want int, target any) {
		t.Helper()
		data, err := json.Marshal(body)
		must(t, err)
		send(method, path, "application/json", data, want, target)
	}

	now := time.Now().UTC()
	date := func(t time.Time) string { return t.Format("2006-01-02") }
	start, mid, end := now.AddDate(0, -1, 0), now.AddDate(0, 4, 0), now.AddDate(0, 10, 0)
	year, err := ac.SaveYear(ctx, tenant, admin, uuid.Nil, academic.YearInput{Name: ptr("Course admin year"), StartsAt: ptr(date(start)), EndsAt: ptr(date(end)), Status: ptr("ACTIVE"), Terms: []academic.Dates{{StartsAt: date(start), EndsAt: date(mid)}, {StartsAt: date(mid.AddDate(0, 0, 1)), EndsAt: date(end)}}}, false)
	must(t, err)
	terms, err := ac.Terms(ctx, tenant, admin, &year.ID)
	must(t, err)
	_, err = ac.SaveTerm(ctx, tenant, admin, terms[0].ID, academic.TermInput{Status: ptr("ACTIVE")}, false)
	must(t, err)

	// 21 classes x 10 subjects = 210 courses: more than the former silent cap.
	subjects := make([]academic.Subject, 10)
	for i := range subjects {
		call("POST", "/subjects", map[string]any{"code": fmt.Sprintf("SUB%02d", i), "name": fmt.Sprintf("Subject %02d", i)}, 201, &subjects[i])
	}
	classes := make([]academic.Class, 21)
	for i := range classes {
		classes[i], err = ac.SaveClass(ctx, tenant, admin, uuid.Nil, academic.ClassInput{AcademicYearID: &year.ID, Code: ptr(fmt.Sprintf("C%02d", i)), Name: ptr(fmt.Sprintf("Class %02d", i))}, false)
		must(t, err)
	}
	for i, class := range classes {
		for j, subject := range subjects {
			in := academic.CourseInput{TermID: terms[0].ID, PrimaryClassID: class.ID, SubjectID: subject.ID, EnrollmentMode: "CLASS_ROSTER"}
			if i == 0 && j == 0 {
				in.Teachers = []academic.CourseTeacherInput{{TeacherID: teacher.ID, Role: "PRIMARY_TEACHER"}}
			}
			_, err = ac.CreateCourse(ctx, tenant, admin, in)
			must(t, err)
		}
	}
	var page academic.CoursePage
	call("GET", "/course-offerings/page?limit=50&offset=200", nil, 200, &page)
	if page.Total != 210 || len(page.Items) != 10 {
		t.Fatalf("paging must cover every course: total=%d items=%d", page.Total, len(page.Items))
	}
	var all []academic.CourseView
	call("GET", "/course-offerings", nil, 200, &all)
	if len(all) != 210 {
		t.Fatalf("list must not truncate silently: %d", len(all))
	}
	call("GET", "/course-offerings/page?classId="+classes[3].ID.String()+"&subjectId="+subjects[4].ID.String(), nil, 200, &page)
	if page.Total != 1 || page.Items[0].SchoolClass.ID != classes[3].ID || page.Items[0].Subject.ID != subjects[4].ID {
		t.Fatal("class/subject filter is incorrect")
	}
	call("GET", "/course-offerings/page?teacherId="+teacher.ID.String(), nil, 200, &page)
	if page.Total != 1 || len(page.Items[0].ActiveTeachers) != 1 {
		t.Fatal("teacher filter is incorrect")
	}
	call("GET", "/course-offerings/page?noPrimaryTeacher=true&limit=1", nil, 200, &page)
	if page.Total != 209 {
		t.Fatalf("missing primary filter is incorrect: %d", page.Total)
	}
	call("GET", "/course-offerings/page?search=class%2007", nil, 200, &page)
	if page.Total != 10 {
		t.Fatalf("search must match class names: %d", page.Total)
	}
	call("GET", "/course-offerings/page?search=course%20teacher", nil, 200, &page)
	if page.Total != 1 {
		t.Fatalf("search must match teacher names: %d", page.Total)
	}
	call("GET", "/course-offerings/page?limit=501", nil, 400, nil)

	// Cancelling a draft keeps history as ARCHIVED and refuses non-drafts.
	call("GET", "/course-offerings/page?classId="+classes[1].ID.String()+"&subjectId="+subjects[1].ID.String(), nil, 200, &page)
	draft := page.Items[0]
	var cancelled academic.CourseView
	call("POST", "/course-offerings/"+draft.ID.String()+"/cancel", map[string]any{"reason": "Tạo nhầm"}, 200, &cancelled)
	if cancelled.Status != "ARCHIVED" || !cancelled.Cancelled {
		t.Fatal("draft must be cancelled")
	}
	call("POST", "/course-offerings/"+draft.ID.String()+"/cancel", nil, 409, nil)
	call("GET", "/course-offerings/page?cancelled=true", nil, 200, &page)
	if page.Total != 1 || page.Items[0].ID != draft.ID {
		t.Fatal("cancelled filter is incorrect")
	}
	call("GET", "/course-offerings/page?status=ARCHIVED", nil, 200, &page)
	if page.Total != 0 {
		t.Fatal("archived filter must exclude cancelled drafts")
	}
	call("GET", "/course-offerings/page?classId="+classes[0].ID.String()+"&subjectId="+subjects[0].ID.String(), nil, 200, &page)
	_, err = ac.ChangeCourse(ctx, tenant, admin, page.Items[0].ID, uuid.Nil, "open", academic.CourseChange{})
	must(t, err)
	call("POST", "/course-offerings/"+page.Items[0].ID.String()+"/cancel", nil, 409, nil)

	// Excel import: valid rows are created with teachers and gradebooks; bad
	// rows are reported without rolling back the others.
	var template []byte
	{
		req := httptest.NewRequest("GET", "http://admin-"+tenant.Slug+".localhost/api/v1/course-offerings/import-template", nil)
		req.Header.Set("Authorization", "Bearer "+login.AccessToken)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != 200 || rec.Body.Len() == 0 {
			t.Fatalf("template failed: %d", rec.Code)
		}
		template = rec.Body.Bytes()
	}
	book, err := excelize.OpenReader(bytes.NewReader(template))
	must(t, err)
	sheet := book.GetSheetName(0)
	must(t, book.RemoveRow(sheet, 3))
	must(t, book.RemoveRow(sheet, 2))
	for col, header := range []string{"CLASS_CODE", "SUBJECT_CODE", "PRIMARY_TEACHER", "CO_TEACHERS", "DISPLAY_NAME", "REGULAR_COLUMNS"} {
		cell, _ := excelize.CoordinatesToCellName(col+1, 1)
		must(t, book.SetCellStr(sheet, cell, header))
	}
	for r, values := range [][]string{
		{"C00", "SUB00", "", "", "", ""},                             // already exists
		{"C01", "SUB00", "course-teacher", "", "Toán nâng cao", "4"}, // valid
		{"C02", "SUB00", "", "course-teacher", "", ""},               // rejected: legacy co-teacher column
		{"C03", "SUB00", "missing-teacher", "", "", ""},              // unknown teacher
		{"C99", "SUB00", "", "", "", ""},                             // unknown class
		{"C04", "NOPE", "", "", "", ""},                              // unknown subject
		{"C05", "SUB00", "", "", "", "25"},                           // invalid column count
		{"C02", "SUB00", "", "", "", ""},                             // duplicated in file
	} {
		for c, v := range values {
			cell, _ := excelize.CoordinatesToCellName(c+1, r+2)
			must(t, book.SetCellStr(sheet, cell, v))
		}
	}
	file, err := book.WriteToBuffer()
	must(t, err)
	importFile := func(termID string, want int, target any) {
		t.Helper()
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		must(t, form.WriteField("termId", termID))
		must(t, form.WriteField("gradebook", `{"resultMode":"DUAL","assessmentMode":"NUMERIC","annualPeriods":35,"specialized":false,"regularColumns":2,"regularWeight":1,"midtermWeight":2,"finalWeight":3}`))
		part, err := form.CreateFormFile("file", "mon-hoc.xlsx")
		must(t, err)
		_, err = part.Write(file.Bytes())
		must(t, err)
		must(t, form.Close())
		send("POST", "/course-offerings/import", form.FormDataContentType(), body.Bytes(), want, target)
	}
	var result academic.ImportResult
	importFile(terms[1].ID.String(), 201, &result)
	if result.TotalRows != 8 || result.CreatedCount != 3 || result.FailedCount != 5 {
		t.Fatalf("unexpected import result: %+v", result)
	}
	importFile(terms[1].ID.String(), 201, &result)
	if result.CreatedCount != 0 || result.FailedCount != 8 {
		t.Fatalf("re-import must report existing rows: %+v", result)
	}
	call("GET", "/course-offerings/page?termId="+terms[1].ID.String(), nil, 200, &page)
	if page.Total != 3 {
		t.Fatalf("import created %d courses", page.Total)
	}
	for _, course := range page.Items {
		if course.SchoolClass.Code == "C01" {
			if course.DisplayName != "Toán nâng cao" || len(course.ActiveTeachers) != 1 || course.ActiveTeachers[0].Role != "PRIMARY_TEACHER" {
				t.Fatalf("imported teacher or name missing: %+v", course)
			}
			var book struct{ RegularColumns int }
			must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
				return tx.Table("gradebooks").Select("regular_columns").Where("course_offering_id=?", course.ID).Take(&book).Error
			}))
			if book.RegularColumns != 4 {
				t.Fatalf("per-row gradebook overrides were not applied: %+v", book)
			}
		}
		if course.SchoolClass.Code == "C02" && len(course.ActiveTeachers) != 0 {
			t.Fatal("legacy co-teacher data must not be imported")
		}
	}
	importFile(uuid.NewString(), 400, nil)

	// Bulk class enrolment is all-or-nothing and idempotent for students already in the class.
	var students []identity.User
	must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
		for i := 0; i < 3; i++ {
			u, err := identity.CreateUser(tx, fmt.Sprintf("Bulk Student %d", i), fmt.Sprintf("bulk-student-%d", i), password, "STUDENT")
			if err != nil {
				return err
			}
			students = append(students, u)
		}
		return nil
	}))
	bulk := "/classes/" + classes[5].ID.String() + "/students/bulk"
	_, err = ac.ClassMember(ctx, tenant, admin, classes[6].ID, students[2].ID, false, false)
	must(t, err)
	var bulkResult academic.ClassStudentsResult
	call("POST", bulk, map[string]any{"studentIds": []uuid.UUID{students[0].ID, students[1].ID, students[2].ID}}, 409, nil)
	var roster academic.Roster
	call("GET", "/classes/"+classes[5].ID.String()+"/roster", nil, 200, &roster)
	if len(roster.Students) != 0 {
		t.Fatal("blocked bulk enrolment must add nobody")
	}
	call("POST", bulk, map[string]any{"studentIds": []uuid.UUID{students[0].ID, students[1].ID, students[1].ID}}, 201, &bulkResult)
	if bulkResult.AddedCount != 2 || bulkResult.AlreadyInClassCount != 0 {
		t.Fatalf("unexpected bulk result: %+v", bulkResult)
	}
	call("POST", bulk, map[string]any{"studentIds": []uuid.UUID{students[0].ID}}, 201, &bulkResult)
	if bulkResult.AddedCount != 0 || bulkResult.AlreadyInClassCount != 1 {
		t.Fatalf("repeat must be idempotent: %+v", bulkResult)
	}
	call("GET", "/classes/"+classes[5].ID.String()+"/roster", nil, 200, &roster)
	if len(roster.Students) != 2 {
		t.Fatalf("roster has %d students", len(roster.Students))
	}

	// Copying a term: teachers and gradebook policy follow, existing and
	// cancelled courses do not, and repeating the copy creates nothing.
	courseOf := func(term, class, subject uuid.UUID) academic.CourseView {
		t.Helper()
		var found academic.CoursePage
		call("GET", "/course-offerings/page?termId="+term.String()+"&classId="+class.String()+"&subjectId="+subject.String(), nil, 200, &found)
		if found.Total != 1 {
			t.Fatalf("expected one course, got %d", found.Total)
		}
		return found.Items[0]
	}
	source := courseOf(terms[0].ID, classes[7].ID, subjects[0].ID)
	_, err = ac.ChangeCourse(ctx, tenant, admin, source.ID, uuid.Nil, "primary", academic.CourseChange{TeacherID: teacher.ID})
	must(t, err)
	books := &gradebook.Service{Store: store}
	_, err = books.Configure(ctx, tenant, admin, gradebook.ConfigureInput{CourseOfferingID: &source.ID, Scope: gradebook.Scope{ClassID: classes[7].ID, SubjectID: subjects[0].ID, TermID: terms[0].ID}, Policy: gradebook.Policy{ResultMode: "DUAL", AssessmentMode: "NUMERIC", RegularColumns: 5, RegularWeight: 1, MidtermWeight: 2, FinalWeight: 3}})
	must(t, err)
	copyBody := map[string]any{"sourceTermId": terms[0].ID, "targetTermId": terms[1].ID, "classId": classes[7].ID, "copyTeachers": true}
	var copied academic.CopyCoursesResult
	call("POST", "/course-offerings/copy", copyBody, 201, &copied)
	if copied.SourceCount != 10 || copied.CreatedCount != 10 || copied.SkippedCount != 0 || len(copied.Errors) != 0 {
		t.Fatalf("unexpected copy result: %+v", copied)
	}
	target := courseOf(terms[1].ID, classes[7].ID, subjects[0].ID)
	if target.Status != "DRAFT" || len(target.ActiveTeachers) != 1 || target.ActiveTeachers[0].TeacherID != teacher.ID {
		t.Fatalf("copied course must be a draft with the same teacher: %+v", target)
	}
	var copiedBook struct{ RegularColumns int }
	must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
		return tx.Table("gradebooks").Select("regular_columns").Where("course_offering_id=?", target.ID).Take(&copiedBook).Error
	}))
	if copiedBook.RegularColumns != 5 {
		t.Fatalf("gradebook policy was not copied: %+v", copiedBook)
	}
	call("POST", "/course-offerings/copy", copyBody, 201, &copied)
	if copied.CreatedCount != 0 || copied.SkippedCount != 10 {
		t.Fatalf("repeat copy must skip everything: %+v", copied)
	}
	call("POST", "/course-offerings/copy", map[string]any{"sourceTermId": terms[0].ID, "targetTermId": terms[1].ID}, 201, &copied)
	if copied.SourceCount != 209 || copied.SkippedCount != 13 || copied.CreatedCount != 196 || len(copied.Errors) != 0 {
		t.Fatalf("unexpected full copy: source=%d created=%d skipped=%d errors=%d", copied.SourceCount, copied.CreatedCount, copied.SkippedCount, len(copied.Errors))
	}
	call("GET", "/course-offerings/page?limit=1&termId="+terms[1].ID.String()+"&classId="+classes[1].ID.String()+"&subjectId="+subjects[1].ID.String(), nil, 200, &page)
	if page.Total != 0 {
		t.Fatal("cancelled drafts must not be copied")
	}
	call("POST", "/course-offerings/copy", map[string]any{"sourceTermId": terms[0].ID, "targetTermId": terms[0].ID}, 400, nil)

	// Bulk open/close: ready courses change, the others are reported or skipped.
	alreadyOpen := courseOf(terms[0].ID, classes[0].ID, subjects[0].ID)
	noTeacher := courseOf(terms[0].ID, classes[7].ID, subjects[1].ID)
	selection := []uuid.UUID{source.ID, noTeacher.ID, alreadyOpen.ID}
	var changed academic.BulkCourseResult
	call("POST", "/course-offerings/bulk-status", map[string]any{"action": "open", "courseIds": selection}, 200, &changed)
	if changed.ChangedCount != 1 || changed.SkippedCount != 1 || len(changed.Errors) != 1 || changed.Errors[0].CourseID != noTeacher.ID {
		t.Fatalf("unexpected bulk open: %+v", changed)
	}
	if courseOf(terms[0].ID, classes[7].ID, subjects[0].ID).Status != "OPEN" || courseOf(terms[0].ID, classes[7].ID, subjects[1].ID).Status != "DRAFT" {
		t.Fatal("bulk open changed the wrong courses")
	}
	call("POST", "/course-offerings/bulk-status", map[string]any{"action": "open", "courseIds": []uuid.UUID{target.ID}}, 200, &changed)
	if changed.ChangedCount != 0 || len(changed.Errors) != 1 {
		t.Fatalf("an upcoming term must not open: %+v", changed)
	}
	call("POST", "/course-offerings/bulk-status", map[string]any{"action": "close", "courseIds": selection}, 200, &changed)
	// The draft without a teacher is not open, so close skips it.
	if changed.ChangedCount != 2 || changed.SkippedCount != 1 || len(changed.Errors) != 0 {
		t.Fatalf("unexpected bulk close: %+v", changed)
	}
	if courseOf(terms[0].ID, classes[7].ID, subjects[0].ID).Status != "CLOSED" || courseOf(terms[0].ID, classes[7].ID, subjects[1].ID).Status != "DRAFT" {
		t.Fatal("bulk close changed the wrong courses")
	}
	call("POST", "/course-offerings/bulk-status", map[string]any{"action": "archive", "courseIds": selection}, 400, nil)
	tooMany := make([]uuid.UUID, 201)
	for i := range tooMany {
		tooMany[i] = uuid.New()
	}
	call("POST", "/course-offerings/bulk-status", map[string]any{"action": "open", "courseIds": tooMany}, 400, nil)

	// Grade levels are a school-managed catalogue seeded with 10, 11 and 12.
	var levels []academic.GradeLevel
	call("GET", "/grade-levels", nil, 200, &levels)
	if len(levels) != 3 || levels[0].Name != "Khối 10" || levels[2].Name != "Khối 12" {
		t.Fatalf("default grade levels are missing: %+v", levels)
	}
	var level academic.GradeLevel
	call("POST", "/grade-levels", map[string]any{"name": "  Khối   9 ", "sortOrder": 9}, 201, &level)
	if level.Name != "Khối 9" {
		t.Fatalf("name was not normalized: %q", level.Name)
	}
	call("POST", "/grade-levels", map[string]any{"name": "khối 9"}, 409, nil)
	call("POST", "/grade-levels", map[string]any{"name": " "}, 400, nil)
	call("PATCH", "/grade-levels/"+level.ID.String(), map[string]any{"name": "Khối chuyên"}, 200, &level)
	if level.Name != "Khối chuyên" || level.SortOrder != 9 {
		t.Fatalf("rename must keep the order: %+v", level)
	}
	classPath := "/classes/" + classes[7].ID.String()
	var graded academic.Class
	call("PATCH", classPath, map[string]any{"gradeLevelId": level.ID}, 200, &graded)
	if graded.GradeLevelID == nil || *graded.GradeLevelID != level.ID {
		t.Fatalf("grade level was not saved: %+v", graded)
	}
	call("PATCH", classPath, map[string]any{"name": "Class 07"}, 200, &graded)
	if graded.GradeLevelID == nil {
		t.Fatal("omitting the grade level must keep it")
	}
	call("PATCH", classPath, map[string]any{"gradeLevelId": uuid.New()}, 400, nil)
	call("GET", "/course-offerings/page?gradeLevelId="+level.ID.String()+"&termId="+terms[0].ID.String(), nil, 200, &page)
	if page.Total != 10 || page.Items[0].SchoolClass.GradeLevelID == nil {
		t.Fatalf("grade level filter is incorrect: %d", page.Total)
	}
	call("GET", "/course-offerings/page?gradeLevelId=x", nil, 400, nil)
	call("DELETE", "/grade-levels/"+level.ID.String(), nil, 409, nil)
	var cleared academic.Class
	call("PATCH", classPath, map[string]any{"gradeLevelId": uuid.Nil}, 200, &cleared)
	if cleared.GradeLevelID != nil {
		t.Fatal("the nil UUID must clear the grade level")
	}
	call("DELETE", "/grade-levels/"+level.ID.String(), nil, 200, nil)
	call("GET", "/grade-levels", nil, 200, &levels)
	if len(levels) != 3 {
		t.Fatalf("removed level is still listed: %+v", levels)
	}
	// A removed name can be used again.
	call("POST", "/grade-levels", map[string]any{"name": "Khối chuyên"}, 201, nil)

	// Mid-year transfer: atomic, keeps history, moves open course rosters.
	// Students move from classes[5] into classes[0], which has one open course.
	openCourse := courseOf(terms[0].ID, classes[0].ID, subjects[1].ID)
	_, err = ac.ChangeCourse(ctx, tenant, admin, openCourse.ID, uuid.Nil, "primary", academic.CourseChange{TeacherID: teacher.ID})
	must(t, err)
	_, err = ac.ChangeCourse(ctx, tenant, admin, openCourse.ID, uuid.Nil, "open", academic.CourseChange{})
	must(t, err)
	activeIn := func(course, student uuid.UUID) int64 {
		var n int64
		must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
			return tx.Table("course_enrollments").Where("course_offering_id=? AND student_id=? AND status='ACTIVE'", course, student).Count(&n).Error
		}))
		return n
	}
	transfer := func(from, student, to uuid.UUID, want int) {
		t.Helper()
		call("POST", "/classes/"+from.String()+"/students/"+student.String()+"/transfer", map[string]any{"targetClassId": to, "reason": "Đổi tổ hợp"}, want, nil)
	}
	transfer(classes[5].ID, students[0].ID, classes[5].ID, 400)
	transfer(classes[5].ID, students[2].ID, classes[0].ID, 409) // belongs to classes[6]
	transfer(classes[5].ID, students[0].ID, uuid.New(), 404)
	transfer(classes[5].ID, students[0].ID, classes[0].ID, 200)
	if activeIn(openCourse.ID, students[0].ID) != 1 {
		t.Fatal("transfer must add the student to open courses of the new class")
	}
	call("GET", "/classes/"+classes[5].ID.String()+"/roster", nil, 200, &roster)
	if len(roster.Students) != 1 {
		t.Fatalf("old class must lose the student: %d", len(roster.Students))
	}
	transfer(classes[5].ID, students[0].ID, classes[0].ID, 409)
	transfer(classes[0].ID, students[0].ID, classes[5].ID, 200)
	if activeIn(openCourse.ID, students[0].ID) != 0 {
		t.Fatal("transfer must withdraw the student from the old class courses")
	}
	transfer(classes[5].ID, students[0].ID, classes[0].ID, 200) // back again is allowed
	var history struct{ Total, Reasons int64 }
	must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
		return tx.Raw("SELECT count(*) AS total, count(*) FILTER (WHERE reason='Đổi tổ hợp') AS reasons FROM class_student_transfers WHERE student_id=?", students[0].ID).Scan(&history).Error
	}))
	if history.Total != 3 || history.Reasons != 3 {
		t.Fatalf("transfer history is incomplete: %+v", history)
	}
	if err = store.Within(ctx, tenant, func(tx *gorm.DB) error {
		return tx.Exec("UPDATE class_student_transfers SET reason='x'").Error
	}); err == nil {
		t.Fatal("transfer history must be append-only")
	}

	// Marks follow a transferred student: unpublished marks block the move,
	// matching subjects are copied, everything else is reported.
	var mover identity.User
	must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
		var err error
		mover, err = identity.CreateUser(tx, "Moving Student", "moving-student", password, "STUDENT")
		return err
	}))
	oldClass, newClass := classes[10], classes[11]
	_, err = ac.ClassMember(ctx, tenant, admin, oldClass.ID, mover.ID, false, false)
	must(t, err)
	setupCourse := func(class academic.Class, subject academic.Subject, columns int, open bool) (academic.CourseView, gradebook.Book) {
		t.Helper()
		course := courseOf(terms[0].ID, class.ID, subject.ID)
		_, err := ac.ChangeCourse(ctx, tenant, admin, course.ID, uuid.Nil, "primary", academic.CourseChange{TeacherID: teacher.ID})
		must(t, err)
		book, err := books.Configure(ctx, tenant, admin, gradebook.ConfigureInput{CourseOfferingID: &course.ID, Scope: gradebook.Scope{ClassID: class.ID, SubjectID: subject.ID, TermID: terms[0].ID}, Policy: gradebook.Policy{ResultMode: "DUAL", AssessmentMode: "NUMERIC", RegularColumns: columns, RegularWeight: 1, MidtermWeight: 2, FinalWeight: 3}})
		must(t, err)
		if open {
			_, err = ac.ChangeCourse(ctx, tenant, admin, course.ID, uuid.Nil, "open", academic.CourseChange{})
			must(t, err)
		}
		return course, book
	}
	oldBooks, newBooks := map[int]gradebook.Book{}, map[int]gradebook.Book{}
	oldCourses, newCourses := map[int]academic.CourseView{}, map[int]academic.CourseView{}
	for i := 0; i < 4; i++ {
		oldCourses[i], oldBooks[i] = setupCourse(oldClass, subjects[i], 2, true)
	}
	newCourses[0], newBooks[0] = setupCourse(newClass, subjects[0], 2, true)  // matches
	newCourses[1], newBooks[1] = setupCourse(newClass, subjects[1], 2, true)  // ended term subject
	newCourses[2], newBooks[2] = setupCourse(newClass, subjects[2], 2, false) // still a draft
	newCourses[3], newBooks[3] = setupCourse(newClass, subjects[3], 3, true)  // different columns
	record := func(book gradebook.Book, publish bool) {
		t.Helper()
		var revision int64
		must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
			return tx.Table("gradebooks").Select("revision").Where("id=?", book.ID).Scan(&revision).Error
		}))
		_, err := books.SaveRecords(ctx, tenant, admin, book.ID, gradebook.RecordsInput{Publish: &publish, Revision: revision, Records: []gradebook.RowInput{{StudentID: mover.ID, Marks: gradebook.Marks{Regular: []any{8.0, 7.0}, Midterm: 9.0, Final: 6.5}, Comment: "Tiến bộ"}}}, false)
		must(t, err)
	}
	record(oldBooks[0], false)
	for i := 1; i < 4; i++ {
		record(oldBooks[i], true)
	}
	for _, id := range []uuid.UUID{oldCourses[1].ID, newCourses[1].ID} {
		_, err = ac.ChangeCourse(ctx, tenant, admin, id, uuid.Nil, "close", academic.CourseChange{})
		must(t, err)
	}
	move := "/classes/" + oldClass.ID.String() + "/students/" + mover.ID.String() + "/transfer"
	inClass := func(class uuid.UUID) bool {
		var now academic.Roster
		call("GET", "/classes/"+class.String()+"/roster", nil, 200, &now)
		return len(now.Students) == 1
	}
	var moved academic.TransferResult
	call("POST", move, map[string]any{"targetClassId": newClass.ID, "dryRun": true}, 409, nil)
	call("POST", move, map[string]any{"targetClassId": newClass.ID}, 409, nil)
	if !inClass(oldClass.ID) {
		t.Fatal("blocked transfer must leave the student in the old class")
	}
	record(oldBooks[0], true)
	call("POST", move, map[string]any{"targetClassId": newClass.ID, "dryRun": true}, 200, &moved)
	if !moved.DryRun || len(moved.Carried) != 2 || len(moved.Skipped) != 2 || !inClass(oldClass.ID) {
		t.Fatalf("preview must report without changing anything: %+v", moved)
	}
	call("POST", move, map[string]any{"targetClassId": newClass.ID}, 200, &moved)
	if moved.DryRun || len(moved.Carried) != 2 || len(moved.Skipped) != 2 || moved.Carried[0].Marks != 4 || !inClass(newClass.ID) {
		t.Fatalf("unexpected transfer result: %+v", moved)
	}
	published := func(book gradebook.Book) int64 {
		var n int64
		must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
			return tx.Table("student_grades g").Joins("JOIN grade_slot_mappings m ON m.grade_item_id=g.grade_item_id").Where("m.gradebook_id=? AND g.student_id=? AND g.publication_status='PUBLISHED' AND g.published_evaluation_status='GRADED'", book.ID, mover.ID).Count(&n).Error
		}))
		return n
	}
	if published(newBooks[0]) != 4 || published(newBooks[1]) != 4 || published(newBooks[2]) != 0 || published(newBooks[3]) != 0 || published(oldBooks[0]) != 4 {
		t.Fatalf("marks copied wrongly: %d %d %d %d old=%d", published(newBooks[0]), published(newBooks[1]), published(newBooks[2]), published(newBooks[3]), published(oldBooks[0]))
	}
	// The new class gradebook (open and ended courses) lists the student with
	// the same semester result.
	for i := 0; i < 2; i++ {
		view, err := books.Get(ctx, tenant, admin, gradebook.Scope{ClassID: newClass.ID, SubjectID: subjects[i].ID, TermID: terms[0].ID})
		must(t, err)
		encoded, err := json.Marshal(view["students"])
		must(t, err)
		if !strings.Contains(string(encoded), mover.ID.String()) || !strings.Contains(string(encoded), `"average":7.5`) || !strings.Contains(string(encoded), "Tiến bộ") {
			t.Fatalf("new gradebook does not show the carried marks: %s", encoded)
		}
	}
	report, err := books.StudentReport(ctx, tenant, admin, mover.ID, gradebook.ReportQuery{}, false)
	must(t, err)
	encoded, err := json.Marshal(report)
	must(t, err)
	if !strings.Contains(string(encoded), newClass.ID.String()) || !strings.Contains(string(encoded), `"average":7.5`) {
		t.Fatal("student report must include the carried result of the new class")
	}
	// Moving back copies the marks onto the earlier records without duplicates.
	call("POST", "/classes/"+newClass.ID.String()+"/students/"+mover.ID.String()+"/transfer", map[string]any{"targetClassId": oldClass.ID}, 200, &moved)
	if published(oldBooks[0]) != 4 || published(oldBooks[1]) != 4 || len(moved.Carried) != 2 {
		t.Fatalf("moving back is incorrect: %+v", moved)
	}

	checkYearPromotion(t, ctx, call, store, ac, tenant, admin, year)
	checkAdminTools(t, ctx, call, send, store, ac, tenant, admin, year)
}

// The scheduled promotion previews without changes, runs once when due and
// moves every active student one grade level up.
func checkYearPromotion(t *testing.T, ctx context.Context, call func(string, string, any, int, any), store *tenancy.Store, ac *academic.Service, tenant tenancy.Tenant, admin identity.Principal, year academic.Year) {
	t.Helper()
	var levels []academic.GradeLevel
	call("GET", "/grade-levels", nil, 200, &levels)
	level := map[string]uuid.UUID{}
	for _, l := range levels {
		level[l.Name] = l.ID
	}
	students := map[string]uuid.UUID{}
	class := func(code, gradeName string) academic.Class {
		t.Helper()
		in := academic.ClassInput{AcademicYearID: &year.ID, Code: ptr(code), Name: ptr(code)}
		if gradeName != "" {
			id, ok := level[gradeName]
			if !ok {
				t.Fatalf("missing grade level %s in %v", gradeName, levels)
			}
			in.GradeLevelID = &id
		}
		out, err := ac.SaveClass(ctx, tenant, admin, uuid.Nil, in, false)
		must(t, err)
		var student identity.User
		must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
			var err error
			student, err = identity.CreateUser(tx, "Student "+code, "promo-"+strings.ToLower(code), password, "STUDENT")
			return err
		}))
		_, err = ac.AssignClassStudents(ctx, tenant, admin, out.ID, []uuid.UUID{student.ID})
		must(t, err)
		students[code] = student.ID
		return out
	}
	ten := class("10P1", "Khối 10")
	class("12P1", "Khối 12")
	class("FREE1", "")
	count := func(table, where string, args ...any) int64 {
		t.Helper()
		var n int64
		must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error { return tx.Table(table).Where(where, args...).Count(&n).Error }))
		return n
	}
	years := count("academic_years", "true")
	plan := map[string]any{"sourceYearId": year.ID}
	var preview academic.PromotionResult
	call("POST", "/year-promotions/preview", plan, 200, &preview)
	rows := map[string]academic.PromotionClass{}
	for _, row := range preview.Classes {
		rows[row.FromName] = row
	}
	if rows["10P1"].Action != "PROMOTE" || rows["10P1"].ToName != "11P1" || rows["10P1"].Moved != 1 || rows["12P1"].Action != "GRADUATE" || rows["FREE1"].Action != "SKIP" {
		t.Fatalf("unexpected preview: %+v", preview)
	}
	if len(preview.Plan.Terms) != 2 || preview.Plan.Name == "" || count("academic_years", "true") != years {
		t.Fatalf("preview must fill the plan and change nothing: %+v", preview.Plan)
	}

	schedule := func(runAt time.Time, want int, target any) {
		t.Helper()
		call("POST", "/year-promotions", map[string]any{"sourceYearId": year.ID, "runAt": runAt}, want, target)
	}
	schedule(time.Now().Add(-time.Hour), 400, nil)
	var first, second academic.YearPromotion
	schedule(time.Now().Add(time.Hour), 201, &first)
	ran, err := ac.RunDuePromotion(ctx, tenant)
	must(t, err)
	if ran != nil || count("academic_years", "true") != years {
		t.Fatal("a schedule must not run early")
	}
	// Scheduling again replaces the waiting schedule.
	schedule(time.Now(), 201, &second)
	if count("year_promotions", "status='SCHEDULED'") != 1 || count("year_promotions", "id=? AND status='CANCELLED'", first.ID) != 1 {
		t.Fatal("only one schedule may wait per year")
	}
	ran, err = ac.RunDuePromotion(ctx, tenant)
	must(t, err)
	if ran == nil || ran.Status != "COMPLETED" || ran.ID != second.ID || ran.TargetYearID == nil {
		t.Fatalf("due schedule did not complete: %+v", ran)
	}
	target := *ran.TargetYearID
	if count("academic_years", "id=? AND status='UPCOMING'", target) != 1 || count("terms", "academic_year_id=?", target) != 2 {
		t.Fatal("new year and its two terms are missing")
	}
	enrolled := func(code string, yearID uuid.UUID) int64 {
		return count("class_student_enrollments", "student_id=? AND academic_year_id=? AND left_at IS NULL", students[code], yearID)
	}
	if enrolled("10P1", target) != 1 || enrolled("10P1", year.ID) != 1 || enrolled("12P1", target) != 0 || enrolled("FREE1", target) != 0 {
		t.Fatal("students were moved wrongly")
	}
	if count("school_classes", "academic_year_id=? AND code='11P1' AND grade_level_id=?", target, level["Khối 11"]) != 1 || count("school_classes", "id=? AND code='10P1'", ten.ID) != 1 {
		t.Fatal("new class is wrong or the old one changed")
	}
	ran, err = ac.RunDuePromotion(ctx, tenant)
	must(t, err)
	if ran != nil {
		t.Fatal("a completed promotion must not run again")
	}
	schedule(time.Now(), 409, nil)
	call("POST", "/year-promotions/preview", plan, 409, nil)
	call("DELETE", "/year-promotions/"+second.ID.String(), nil, 409, nil)
	var list []academic.YearPromotion
	call("GET", "/year-promotions", nil, 200, &list)
	if len(list) != 2 || list[0].Result == nil || list[0].Result.MovedStudents < 1 {
		t.Fatalf("history is incorrect: %+v", list)
	}

	// A rule broken between scheduling and running fails the schedule with a
	// reason and leaves no partial data; a prepared year is then reused.
	next := map[string]any{"sourceYearId": target}
	var plan2 academic.PromotionResult
	call("POST", "/year-promotions/preview", next, 200, &plan2)
	var third academic.YearPromotion
	call("POST", "/year-promotions", map[string]any{"sourceYearId": target, "runAt": time.Now()}, 201, &third)
	prepare := func(from, to time.Time) academic.Year {
		t.Helper()
		day := func(v time.Time) string { return v.Format("2006-01-02") }
		middle := from.AddDate(0, 3, 0)
		out, err := ac.SaveYear(ctx, tenant, admin, uuid.Nil, academic.YearInput{Name: ptr(plan2.Plan.Name), StartsAt: ptr(day(from)), EndsAt: ptr(day(to)), Terms: []academic.Dates{{StartsAt: day(from), EndsAt: day(middle)}, {StartsAt: day(middle.AddDate(0, 0, 1)), EndsAt: day(to)}}}, false)
		must(t, err)
		return out
	}
	wrong := prepare(year.StartsAt.AddDate(-3, 0, 0), year.StartsAt.AddDate(-3, 8, 0))
	classCount := count("school_classes", "true")
	ran, err = ac.RunDuePromotion(ctx, tenant)
	must(t, err)
	if ran == nil || ran.Status != "FAILED" || ran.ErrorMessage == "" || count("school_classes", "true") != classCount {
		t.Fatalf("broken rule must fail without changes: %+v", ran)
	}
	_, err = ac.SaveYear(ctx, tenant, admin, wrong.ID, academic.YearInput{}, true)
	must(t, err)
	begins, err := time.Parse("2006-01-02", plan2.Plan.StartsAt)
	must(t, err)
	ready := prepare(begins, begins.AddDate(0, 8, 0))
	prepared, err := ac.SaveClass(ctx, tenant, admin, uuid.Nil, academic.ClassInput{AcademicYearID: &ready.ID, Code: ptr("12P1"), Name: ptr("12P1 chuyên")}, false)
	must(t, err)
	call("POST", "/year-promotions", map[string]any{"sourceYearId": target, "runAt": time.Now()}, 201, nil)
	ran, err = ac.RunDuePromotion(ctx, tenant)
	must(t, err)
	if ran == nil || ran.Status != "COMPLETED" || *ran.TargetYearID != ready.ID || !ran.Result.YearExists || ran.Result.CreatedClasses != 0 {
		t.Fatalf("prepared year and class must be reused: %+v", ran)
	}
	if count("class_student_enrollments", "student_id=? AND class_id=? AND left_at IS NULL", students["10P1"], prepared.ID) != 1 {
		t.Fatal("student did not join the prepared class")
	}
}

// Bulk account changes, Excel import and export, activity log, teacher load and
// restoring soft-deleted academic records.
func checkAdminTools(t *testing.T, ctx context.Context, call func(string, string, any, int, any), send func(string, string, string, []byte, int, any), store *tenancy.Store, ac *academic.Service, tenant tenancy.Tenant, admin identity.Principal, year academic.Year) {
	t.Helper()
	count := func(table, where string, args ...any) int64 {
		t.Helper()
		var n int64
		must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error { return tx.Table(table).Where(where, args...).Count(&n).Error }))
		return n
	}
	account := func(name, role string) identity.User {
		t.Helper()
		var out identity.User
		must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
			var err error
			out, err = identity.CreateUser(tx, "Tool "+name, name, password, role)
			return err
		}))
		return out
	}
	one, two := account("tool-s1", "STUDENT"), account("tool-s2", "STUDENT")
	main1, main2, co := account("tool-gv1", "TEACHER"), account("tool-gv2", "TEACHER"), account("tool-gv3", "TEACHER")

	var bulk identity.BulkAccountResult
	call("POST", "/users/bulk", map[string]any{"action": "status", "status": "LOCKED", "ids": []uuid.UUID{one.ID, two.ID, admin.User.ID}}, 200, &bulk)
	if bulk.ChangedCount != 2 || len(bulk.Errors) != 1 || count("users", "id IN ? AND status='LOCKED'", []uuid.UUID{one.ID, two.ID}) != 2 {
		t.Fatalf("bulk lock must skip the own account: %+v", bulk)
	}
	call("POST", "/users/bulk", map[string]any{"action": "status", "status": "ACTIVE", "ids": []uuid.UUID{one.ID, two.ID}}, 200, &bulk)
	call("POST", "/users/bulk", map[string]any{"action": "password", "newPassword": "Temp!Pass2026x", "confirmNewPassword": "Temp!Pass2026x", "ids": []uuid.UUID{one.ID, two.ID}}, 200, &bulk)
	if bulk.ChangedCount != 2 || count("users", "id IN ? AND password_reset_required", []uuid.UUID{one.ID, two.ID}) != 2 {
		t.Fatalf("bulk reset failed: %+v", bulk)
	}
	call("POST", "/users/bulk", map[string]any{"action": "status", "status": "ACTIVE", "ids": []uuid.UUID{}}, 400, nil)

	workbook := func(sheets map[string][][]string) []byte {
		t.Helper()
		book := excelize.NewFile()
		defer book.Close()
		for name, rows := range sheets {
			_, err := book.NewSheet(name)
			must(t, err)
			for r, values := range rows {
				for c, v := range values {
					cell, _ := excelize.CoordinatesToCellName(c+1, r+1)
					must(t, book.SetCellStr(name, cell, v))
				}
			}
		}
		b, err := book.WriteToBuffer()
		must(t, err)
		return b.Bytes()
	}
	upload := func(path, field, value string, data []byte, target any) {
		t.Helper()
		var body bytes.Buffer
		w := multipart.NewWriter(&body)
		must(t, w.WriteField(field, value))
		part, err := w.CreateFormFile("file", "data.xlsx")
		must(t, err)
		_, err = part.Write(data)
		must(t, err)
		must(t, w.Close())
		send("POST", path, w.FormDataContentType(), body.Bytes(), 200, target)
	}
	classFile := workbook(map[string][][]string{
		"LOP":      {{"CLASS_CODE", "CLASS_NAME", "GRADE_LEVEL", "HOMEROOM_TEACHER"}, {"IMP1", "Lớp nhập 1", "10", "tool-gv1"}, {"IMP2", "Lớp nhập 2", "Khối 99", ""}},
		"HOC_SINH": {{"CLASS_CODE", "STUDENT_ACCOUNT"}, {"IMP1", "tool-s1"}, {"IMP1", "tool-s2"}, {"IMP1", "nobody"}},
	})
	var imported academic.ClassImportResult
	upload("/classes/import", "academicYearId", year.ID.String(), classFile, &imported)
	if imported.CreatedCount != 1 || imported.StudentsAddedCount != 2 || len(imported.Errors) != 2 {
		t.Fatalf("class import is incorrect: %+v", imported)
	}
	upload("/classes/import", "academicYearId", year.ID.String(), classFile, &imported)
	if imported.CreatedCount != 0 || imported.ExistingCount != 1 || imported.StudentsAddedCount != 0 || imported.StudentsSkippedCount != 2 {
		t.Fatalf("importing again must change nothing: %+v", imported)
	}
	var class academic.Class
	must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error { return tx.Where("code='IMP1'").Take(&class).Error }))
	if class.GradeLevelID == nil || count("class_teacher_assignments", "class_id=? AND teacher_id=? AND ended_at IS NULL", class.ID, main1.ID) != 1 {
		t.Fatal("imported class must have its grade level and homeroom teacher")
	}

	var subjects []academic.Subject
	call("GET", "/subjects", nil, 200, &subjects)
	terms, err := ac.Terms(ctx, tenant, admin, &year.ID)
	must(t, err)
	term := terms[1]
	course, err := ac.CreateCourse(ctx, tenant, admin, academic.CourseInput{TermID: term.ID, PrimaryClassID: class.ID, SubjectID: subjects[0].ID, EnrollmentMode: "CLASS_ROSTER"})
	must(t, err)
	assign := func(primary, others string) academic.TeacherImportResult {
		t.Helper()
		var out academic.TeacherImportResult
		upload("/course-offerings/import-teachers", "termId", term.ID.String(), workbook(map[string][][]string{"PHAN_CONG": {{"CLASS_CODE", "SUBJECT_CODE", "PRIMARY_TEACHER", "CO_TEACHERS"}, {"IMP1", subjects[0].Code, primary, others}}}), &out)
		return out
	}
	active := func(teacher uuid.UUID, role string) int64 {
		return count("course_teacher_assignments", "course_offering_id=? AND teacher_id=? AND role=? AND effective_to IS NULL", course.ID, teacher, role)
	}
	if r := assign("tool-gv1", "tool-gv3"); len(r.Errors) != 1 || active(main1.ID, "PRIMARY_TEACHER") != 0 || active(co.ID, "CO_TEACHER") != 0 {
		t.Fatalf("co-teacher import must be rejected atomically: %+v", r)
	}
	if r := assign("tool-gv1", ""); r.AssignedCount != 1 || active(main1.ID, "PRIMARY_TEACHER") != 1 {
		t.Fatalf("teacher import is incorrect: %+v", r)
	}
	if r := assign("tool-gv1", ""); r.SkippedCount != 1 || r.AssignedCount != 0 {
		t.Fatalf("unchanged rows must be skipped: %+v", r)
	}
	if r := assign("tool-gv2", "nobody"); len(r.Errors) != 1 || active(main1.ID, "PRIMARY_TEACHER") != 1 || active(main2.ID, "PRIMARY_TEACHER") != 0 {
		t.Fatalf("a wrong row must change nothing: %+v", r)
	}
	if r := assign("tool-gv2", ""); r.AssignedCount != 1 || active(main2.ID, "PRIMARY_TEACHER") != 1 || active(main1.ID, "PRIMARY_TEACHER") != 0 {
		t.Fatalf("primary teacher must be replaced: %+v", r)
	}

	var loads []academic.TeacherLoad
	call("GET", "/teacher-loads?termId="+term.ID.String(), nil, 200, &loads)
	found := map[uuid.UUID]academic.TeacherLoad{}
	for _, l := range loads {
		found[l.TeacherID] = l
	}
	if found[main2.ID].PrimaryCourses != 1 || found[co.ID].CoCourses != 0 || found[main2.ID].Classes != 1 || found[main1.ID].PrimaryCourses != 0 || found[main2.ID].Assignments != 1 || found[main2.ID].ReviewCourses != 0 {
		t.Fatalf("teacher load is incorrect: %+v", found)
	}

	for _, build := range []func() ([]byte, error){academic.ClassTemplate, academic.TeacherAssignmentTemplate, func() ([]byte, error) {
		return ac.ExportCourses(ctx, tenant, admin, academic.CourseFilter{TermID: &term.ID})
	}} {
		data, err := build()
		must(t, err)
		if len(data) == 0 {
			t.Fatal("empty workbook")
		}
	}
	courseExport, err := ac.ExportCourses(ctx, tenant, admin, academic.CourseFilter{TermID: &term.ID, ClassID: &class.ID, SubjectID: &subjects[0].ID})
	must(t, err)
	courseBook, err := excelize.OpenReader(bytes.NewReader(courseExport))
	must(t, err)
	defer courseBook.Close()
	courseRows, err := courseBook.GetRows("MON_HOC")
	must(t, err)
	if len(courseRows) != 2 || len(courseRows[0]) != 8 || len(courseRows[1]) != 8 {
		t.Fatalf("course export must use the eight-column single-teacher format: %v", courseRows)
	}
	if courseRows[0][5] != "Giáo viên phụ trách" || courseRows[0][6] != "Số học sinh" || courseRows[0][7] != "Trạng thái" {
		t.Fatalf("course export headers are incorrect: %v", courseRows[0])
	}
	if courseRows[1][5] != main2.FullName+" ("+main2.AccountName+")" || courseRows[1][6] != "0" || courseRows[1][7] != "Bản nháp" {
		t.Fatalf("teacher/student/status columns shifted or lost data: %v", courseRows[1])
	}

	exported, err := ac.ExportClasses(ctx, tenant, admin, &year.ID, nil)
	must(t, err)
	book, err := excelize.OpenReader(bytes.NewReader(exported))
	must(t, err)
	defer book.Close()
	rows, err := book.GetRows("LOP")
	must(t, err)
	if !strings.Contains(fmt.Sprint(rows), "IMP1") || !strings.Contains(fmt.Sprint(rows), "tool-gv1") {
		t.Fatalf("export is missing data: %v", rows)
	}

	var log academic.ActivityPage
	call("GET", "/activity-log?limit=5", nil, 200, &log)
	if log.Total == 0 || len(log.Items) != 5 || log.Items[0].ActorName == "" {
		t.Fatalf("activity log is empty: %+v", log)
	}
	for _, source := range []string{"ACADEMIC", "ACCOUNT", "COURSE", "PERMISSION", "GRADE", "PARENT_LINK", "ATTENDANCE"} {
		_, err := ac.ActivityLog(ctx, tenant, admin, academic.ActivityFilter{Source: source, From: "2020-01-01", To: "2100-01-01", Search: "a"})
		must(t, err)
	}
	call("GET", "/activity-log?source=ACCOUNT&search=tool-s1", nil, 200, &log)
	if log.Total < 2 || log.Items[0].Source != "ACCOUNT" || !strings.Contains(log.Items[0].Target, "tool-s1") {
		t.Fatalf("activity search is incorrect: %+v", log)
	}
	call("GET", "/activity-log?source=nope", nil, 400, nil)

	// Restore a class, then a whole year with its two terms.
	empty, err := ac.SaveClass(ctx, tenant, admin, uuid.Nil, academic.ClassInput{AcademicYearID: &year.ID, Code: ptr("TRASH1"), Name: ptr("Trash class")}, false)
	must(t, err)
	_, err = ac.SaveClass(ctx, tenant, admin, empty.ID, academic.ClassInput{}, true)
	must(t, err)
	old, err := ac.SaveYear(ctx, tenant, admin, uuid.Nil, academic.YearInput{Name: ptr("Năm đã xóa"), StartsAt: ptr("2010-08-01"), EndsAt: ptr("2011-05-31"), Terms: []academic.Dates{{StartsAt: "2010-08-01", EndsAt: "2010-12-31"}, {StartsAt: "2011-01-01", EndsAt: "2011-05-31"}}}, false)
	must(t, err)
	_, err = ac.SaveYear(ctx, tenant, admin, old.ID, academic.YearInput{}, true)
	must(t, err)
	var trash []academic.TrashItem
	call("GET", "/academic-trash", nil, 200, &trash)
	kinds := map[uuid.UUID]string{}
	for _, item := range trash {
		kinds[item.ID] = item.Kind
	}
	if kinds[empty.ID] != "class" || kinds[old.ID] != "year" {
		t.Fatalf("trash is incorrect: %+v", trash)
	}
	call("POST", "/classes/"+empty.ID.String()+"/restore", nil, 200, nil)
	call("POST", "/classes/"+empty.ID.String()+"/restore", nil, 409, nil)
	call("POST", "/academic-years/"+old.ID.String()+"/restore", nil, 200, nil)
	if count("school_classes", "id=? AND deleted_at IS NULL AND is_active", empty.ID) != 1 || count("academic_years", "id=? AND deleted_at IS NULL AND status='UPCOMING'", old.ID) != 1 || count("terms", "academic_year_id=? AND deleted_at IS NULL AND status='UPCOMING'", old.ID) != 2 {
		t.Fatal("restore did not bring the records back")
	}
	restored, err := ac.Terms(ctx, tenant, admin, &old.ID)
	must(t, err)
	_, err = ac.SaveTerm(ctx, tenant, admin, restored[1].ID, academic.TermInput{}, true)
	must(t, err)
	call("POST", "/terms/"+restored[1].ID.String()+"/restore", nil, 200, nil)
	if count("terms", "id=? AND deleted_at IS NULL", restored[1].ID) != 1 {
		t.Fatal("term was not restored")
	}
}
