package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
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
	"github.com/hibiken/asynq"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
)

func g03ptr[T any](v T) *T { return &v }

func g03BrowserSeed(t *testing.T, ctx context.Context, store *tenancy.Store, tenant tenancy.Tenant, admin identity.Principal) {
	t.Helper()
	svc := &academic.Service{Store: store}
	var users []identity.User
	must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
		var e error
		users, e = identity.DirectoryTx(tx, identity.DirectoryQuery{})
		return e
	}))
	byRole := map[string]uuid.UUID{}
	for _, u := range users {
		byRole[u.Role] = u.ID
	}
	year, e := svc.SaveYear(ctx, tenant, admin, uuid.Nil, academic.YearInput{Name: g03ptr("Browser 2026–2027"), StartsAt: g03ptr("2026-08-01"), EndsAt: g03ptr("2027-07-31"), Status: g03ptr("ACTIVE"), Terms: []academic.Dates{{StartsAt: "2026-08-01", EndsAt: "2026-12-31"}, {StartsAt: "2027-01-01", EndsAt: "2027-05-31"}}}, false)
	must(t, e)
	subject, e := svc.SaveSubject(ctx, tenant, admin, uuid.Nil, academic.SubjectInput{Code: g03ptr("BROWSER-MATH"), Name: g03ptr("Browser Mathematics"), VietnameseName: g03ptr("Toán học Browser")}, false)
	must(t, e)
	class, e := svc.SaveClass(ctx, tenant, admin, uuid.Nil, academic.ClassInput{AcademicYearID: &year.ID, Code: g03ptr("BROWSER-10A1"), Name: g03ptr("Lớp Browser 10A1")}, false)
	must(t, e)
	_, e = svc.ClassMember(ctx, tenant, admin, class.ID, byRole["TEACHER"], true, false)
	must(t, e)
	_, e = svc.ClassMember(ctx, tenant, admin, class.ID, byRole["STUDENT"], false, false)
	must(t, e)
	_, e = svc.SaveAssignment(ctx, tenant, admin, uuid.Nil, academic.AssignmentInput{ClassID: &class.ID, SubjectID: &subject.ID, TeacherID: g03ptr(byRole["TEACHER"])}, false)
	must(t, e)
	_, e = svc.LinkSettings(ctx, tenant, admin, g03ptr(true))
	must(t, e)
	_, e = svc.CreateLinks(ctx, tenant, admin, academic.LinkInput{ParentID: byRole["PARENT"], StudentIDs: []uuid.UUID{byRole["STUDENT"]}, RelationshipType: "GUARDIAN"})
	must(t, e)
}
func TestG03Academic(t *testing.T) {
	dsn := os.Getenv("ESTUDE_TEST_OWNER_URL")
	if dsn == "" {
		t.Skip("run scripts/test-g03.sh")
	}
	u, e := url.Parse(dsn)
	if e != nil || u.Path != "/estude_saas_test" || os.Getenv("ESTUDE_INTEGRATION_ISOLATED") != "1" {
		t.Fatal("refusing non-isolated academic tests")
	}
	ctx := context.Background()
	owner, e := database.Open(dsn)
	must(t, e)
	defer database.Close(owner)
	must(t, tenancy.MigrateControl(ctx, owner))
	a := provision(t, owner, "g03-a-"+uuid.NewString()[:8], "G03 school A")
	b := provision(t, owner, "g03-b-"+uuid.NewString()[:8], "G03 school B")
	runtimeURL := *u
	runtimeURL.User = url.UserPassword("estude_api", "local_api_password")
	runtime, e := database.Open(runtimeURL.String())
	must(t, e)
	defer database.Close(runtime)
	store := tenancy.NewStore(runtime)
	cache, _, e := jobs.Redis(os.Getenv("ESTUDE_TEST_REDIS_URL"))
	must(t, e)
	defer cache.Close()
	cfg := config.Config{Environment: "development", JWTSecret: strings.Repeat("g03-jwt-", 5), JWTIssuer: "g03", JWTAudience: "school", AccessTTL: time.Hour, SessionTTL: time.Hour}
	auth := &identity.Service{Store: store, Tokens: security.Tokens{Config: cfg}, Config: cfg, ClassProjection: academic.ClassProjection}
	svc := &academic.Service{Store: store}
	users := map[string]identity.User{}
	logins := map[string]identity.LoginResult{}
	principals := map[string]identity.Principal{}
	must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
		for name, role := range map[string]string{"teacher1": "TEACHER", "teacher2": "TEACHER", "student1": "STUDENT", "student2": "STUDENT", "student3": "STUDENT", "parent1": "PARENT", "parent2": "PARENT"} {
			user, e := identity.CreateUser(tx, name, name, password, role)
			if e != nil {
				return e
			}
			if role == "STUDENT" {
				if e = tx.Model(&user).Update("must_change_password", false).Error; e != nil {
					return e
				}
			}
			users[name] = user
		}
		return nil
	}))
	for name, user := range users {
		l, e := auth.Login(ctx, a, strings.ToLower(user.Role), name, password, "g03", "127.0.0.1")
		must(t, e)
		logins[name] = l
		p, e := auth.Authenticate(ctx, a, l.AccessToken)
		must(t, e)
		principals[name] = p
	}
	l, e := auth.Login(ctx, a, "admin", "admin", password, "g03", "127.0.0.1")
	must(t, e)
	logins["admin"] = l
	admin, e := auth.Authenticate(ctx, a, l.AccessToken)
	must(t, e)
	principals["admin"] = admin
	router := (&httpapi.Server{Config: cfg, DB: runtime, Redis: cache, Tenants: store, Identity: auth, Academic: svc}).Router()
	var sequence atomic.Int64
	request := func(method, path, actor string, body any, tenant tenancy.Tenant) *httptest.ResponseRecorder {
		var reader io.Reader
		contentType := "application/json"
		if body != nil {
			if raw, ok := body.([]byte); ok {
				var buf bytes.Buffer
				w := multipart.NewWriter(&buf)
				file, _ := w.CreateFormFile("file", "subjects.xlsx")
				_, _ = file.Write(raw)
				_ = w.Close()
				reader = &buf
				contentType = w.FormDataContentType()
			} else {
				data, e := json.Marshal(body)
				if e != nil {
					panic(e)
				}
				reader = bytes.NewReader(data)
			}
		}
		req := httptest.NewRequest(method, "http://school.localhost/api/v1"+path, reader)
		portal := "admin"
		if user, ok := users[actor]; ok {
			portal = strings.ToLower(user.Role)
		}
		req.Host = portal + "." + tenant.Slug + ".localhost"
		req.RemoteAddr = fmt.Sprintf("192.0.2.%d:4321", sequence.Add(1)%250+1)
		req.Header.Set("Content-Type", contentType)
		if actor != "" {
			req.Header.Set("Authorization", "Bearer "+logins[actor].AccessToken)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	decode := func(w *httptest.ResponseRecorder, target any) {
		t.Helper()
		var envelope struct{ Data json.RawMessage }
		must(t, json.Unmarshal(w.Body.Bytes(), &envelope))
		must(t, json.Unmarshal(envelope.Data, target))
	}
	call := func(tb *testing.T, method, path, actor string, body any, status int, target any) *httptest.ResponseRecorder {
		tb.Helper()
		w := request(method, path, actor, body, a)
		if w.Code != status {
			tb.Fatalf("%s %s as %s: HTTP %d want %d: %s", method, path, actor, w.Code, status, w.Body.String())
		}
		if target != nil {
			decode(w, target)
		}
		return w
	}
	yearBody := func(name, status string) map[string]any {
		return map[string]any{"name": name, "startsAt": "2026-08-01", "endsAt": "2027-07-31", "status": status, "terms": []any{map[string]any{"startsAt": "2026-08-01", "endsAt": "2026-12-31"}, map[string]any{"startsAt": "2027-01-01", "endsAt": "2027-05-31"}}}
	}
	var year academic.Year
	var terms []academic.Term
	var subject, subjectB academic.Subject
	var class, classB academic.Class
	var assignment academic.Assignment

	t.Run("calendar_local_boundaries_unique_active_and_crud", func(t *testing.T) {
		call(t, "POST", "/academic-years", "admin", yearBody("2026–2027", "ACTIVE"), 201, &year)
		if year.StartsAt.Format(time.RFC3339) != "2026-07-31T17:00:00Z" || year.EndsAt.Format(time.RFC3339) != "2027-07-31T17:00:00Z" {
			t.Fatal("Vietnam date boundary wrong")
		}
		call(t, "GET", "/academic-years", "teacher1", nil, 200, nil)
		call(t, "PATCH", "/academic-years/"+year.ID.String(), "admin", map[string]any{"name": "Năm học 2026–2027"}, 200, nil)
		call(t, "POST", "/academic-years", "admin", yearBody("Duplicate active", "ACTIVE"), 409, nil)
		call(t, "GET", "/terms?academicYearId="+year.ID.String(), "admin", nil, 200, &terms)
		if len(terms) != 2 {
			t.Fatal("year must atomically create two terms")
		}
		call(t, "PATCH", "/terms/"+terms[0].ID.String(), "admin", map[string]any{"status": "ACTIVE"}, 200, nil)
		call(t, "PATCH", "/terms/"+terms[1].ID.String(), "admin", map[string]any{"status": "ACTIVE"}, 409, nil)
		call(t, "PATCH", "/terms/"+terms[1].ID.String(), "admin", map[string]any{"startsAt": "2026-12-31"}, 400, nil)
		call(t, "PATCH", "/academic-years/"+year.ID.String(), "admin", map[string]any{"endsAt": "2026-12-01"}, 400, nil)
		call(t, "PATCH", "/academic-years/"+year.ID.String(), "admin", map[string]any{"status": "COMPLETED"}, 409, nil)
		var temp academic.Year
		call(t, "POST", "/academic-years", "admin", yearBody("Temporary", "UPCOMING"), 201, &temp)
		var tt []academic.Term
		call(t, "GET", "/terms?academicYearId="+temp.ID.String(), "admin", nil, 200, &tt)
		call(t, "DELETE", "/terms/"+tt[1].ID.String(), "admin", nil, 200, nil)
		call(t, "POST", "/terms", "admin", map[string]any{"academicYearId": temp.ID, "name": "Học kỳ 2", "startsAt": "2027-01-01", "endsAt": "2027-05-31", "displayOrder": 2}, 201, nil)
		call(t, "DELETE", "/academic-years/"+temp.ID.String(), "admin", nil, 200, nil)
	})
	t.Run("subjects_thpt_components_and_atomic_import_effects", func(t *testing.T) {
		call(t, "POST", "/subjects", "admin", map[string]any{"code": "TOAN-G03", "name": "Mathematics", "vietnameseName": "Toán học"}, 201, &subject)
		call(t, "POST", "/subjects", "admin", map[string]any{"code": "VAN-G03", "name": "Ngữ văn"}, 201, &subjectB)
		call(t, "PATCH", "/subjects/"+subject.ID.String(), "admin", map[string]any{"description": "Đại số và hình học"}, 200, nil)
		var matches []academic.Subject
		call(t, "GET", "/subjects?search=toan&limit=5", "teacher1", nil, 200, &matches)
		if len(matches) != 1 || matches[0].ID != subject.ID {
			t.Fatal("accent search wrong")
		}
		call(t, "POST", "/subjects", "admin", map[string]any{"code": "toan-g03", "name": "Duplicate"}, 409, nil)
		var grades []academic.GradeComponent
		for _, g := range []map[string]any{{"code": "TX", "name": "Thường xuyên", "requiredColumns": 2, "weight": 1}, {"code": "GK", "name": "Giữa kỳ", "requiredColumns": 1, "weight": 2}, {"code": "CK", "name": "Cuối kỳ", "requiredColumns": 1, "weight": 3}} {
			g["subjectId"] = subject.ID
			var result academic.GradeComponent
			call(t, "POST", "/grade-components", "admin", g, 201, &result)
			grades = append(grades, result)
		}
		call(t, "GET", "/grade-components?subjectId="+subject.ID.String(), "teacher1", nil, 200, nil)
		call(t, "POST", "/grade-components/validate", "admin", map[string]any{"subjectId": subject.ID}, 201, nil)
		call(t, "PATCH", "/grade-components/"+grades[0].ID.String(), "admin", map[string]any{"requiredColumns": 4}, 200, nil)
		call(t, "PATCH", "/grade-components/"+grades[0].ID.String(), "admin", map[string]any{"teacherCanConfigureCalculation": true}, 400, nil)
		call(t, "DELETE", "/grade-components/"+grades[2].ID.String(), "admin", nil, 200, nil)
		call(t, "POST", "/grade-components/validate", "admin", map[string]any{"subjectId": subject.ID}, 400, nil)
		call(t, "PATCH", "/grade-components/"+grades[1].ID.String(), "admin", map[string]any{"weight": 40}, 400, nil)
		w := call(t, "GET", "/subjects/import-template", "admin", nil, 200, nil)
		var upload bytes.Buffer
		writer := multipart.NewWriter(&upload)
		file, e := writer.CreateFormFile("file", "subjects.csv")
		must(t, e)
		_, e = file.Write(w.Body.Bytes())
		must(t, e)
		must(t, writer.Close())
		req := httptest.NewRequest("POST", "http://admin."+a.Slug+".localhost/api/v1/subjects/import", &upload)
		req.Header.Set("Content-Type", writer.FormDataContentType())
		req.Header.Set("Authorization", "Bearer "+logins["admin"].AccessToken)
		wrongExtension := httptest.NewRecorder()
		router.ServeHTTP(wrongExtension, req)
		if wrongExtension.Code != 400 {
			t.Fatalf("XLSX with non-XLSX filename accepted: %d", wrongExtension.Code)
		}
		book, e := excelize.OpenReader(bytes.NewReader(w.Body.Bytes()))
		must(t, e)
		sheet := book.GetSheetName(0)
		must(t, book.SetCellStr(sheet, "A2", "IMPORT-G03"))
		must(t, book.SetCellStr(sheet, "A3", "IMPORT-G03"))
		must(t, book.SetCellStr(sheet, "B3", "Duplicate"))
		must(t, book.SetCellStr(sheet, "C3", "Trùng"))
		must(t, book.SetCellFormula(sheet, "A4", "1+1"))
		must(t, book.SetCellStr(sheet, "B4", "Formula"))
		buf, e := book.WriteToBuffer()
		must(t, e)
		_ = book.Close()
		var imported academic.ImportResult
		call(t, "POST", "/subjects/import", "admin", buf.Bytes(), 201, &imported)
		if imported.TotalRows != 3 || imported.CreatedCount != 1 || imported.FailedCount != 2 {
			t.Fatalf("import %+v", imported)
		}
		var importedSubjects []academic.Subject
		call(t, "GET", "/subjects?search=import", "admin", nil, 200, &importedSubjects)
		call(t, "DELETE", "/subjects/"+importedSubjects[0].ID.String(), "admin", nil, 200, nil)
	})
	t.Run("classes_roster_homeroom_and_enrollment_history", func(t *testing.T) {
		for i, out := range []*academic.Class{&class, &classB} {
			call(t, "POST", "/classes", "admin", map[string]any{"academicYearId": year.ID, "code": fmt.Sprintf("10A%d", i+1), "name": fmt.Sprintf("Lớp 10A%d", i+1)}, 201, out)
		}
		call(t, "GET", "/classes?academicYearId="+year.ID.String(), "teacher1", nil, 200, nil)
		call(t, "PATCH", "/classes/"+class.ID.String(), "admin", map[string]any{"name": "Lớp 10A1 G03"}, 200, nil)
		call(t, "GET", "/classes/"+class.ID.String()+"/available-students?search=student&limit=2", "admin", nil, 200, nil)
		var first academic.Enrollment
		call(t, "POST", "/classes/"+class.ID.String()+"/students", "admin", map[string]any{"userId": users["student1"].ID}, 201, &first)
		call(t, "POST", "/classes/"+classB.ID.String()+"/students", "admin", map[string]any{"userId": users["student1"].ID}, 409, nil)
		call(t, "POST", "/classes/"+class.ID.String()+"/students", "admin", map[string]any{"userId": users["student1"].ID}, 201, nil)
		var closed academic.Enrollment
		call(t, "DELETE", "/classes/"+class.ID.String()+"/students/"+users["student1"].ID.String(), "admin", nil, 200, &closed)
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			if e := academic.RequireCurrentStudentTx(tx, users["student1"].ID, class.ID); !errors.Is(e, gorm.ErrRecordNotFound) {
				return fmt.Errorf("withdrawn student got new content scope: %v", e)
			}
			snapshot, e := academic.ScopeAtTx(tx, users["student1"].ID, *closed.LeftAt)
			if e != nil {
				return e
			}
			if len(snapshot.Enrollments) != 0 {
				return errors.New("end of enrollment was inclusive")
			}
			return nil
		}))
		var second academic.Enrollment
		call(t, "POST", "/classes/"+class.ID.String()+"/students", "admin", map[string]any{"userId": users["student1"].ID}, 201, &second)
		if first.ID == second.ID {
			t.Fatal("rejoin overwrote interval")
		}
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			snapshot, e := academic.ScopeAtTx(tx, users["student1"].ID, first.JoinedAt)
			if e != nil {
				return e
			}
			if len(snapshot.Enrollments) != 1 || snapshot.Enrollments[0].ID != first.ID {
				return errors.New("past membership lost")
			}
			return nil
		}))
		call(t, "POST", "/classes/"+class.ID.String()+"/teachers", "admin", map[string]any{"userId": users["teacher1"].ID}, 201, nil)
		call(t, "POST", "/classes/"+class.ID.String()+"/teachers", "admin", map[string]any{"userId": users["teacher2"].ID}, 201, nil)
		call(t, "DELETE", "/classes/"+class.ID.String()+"/teachers/"+users["teacher2"].ID.String(), "admin", nil, 200, nil)
		call(t, "POST", "/classes/"+class.ID.String()+"/teachers", "admin", map[string]any{"userId": users["teacher1"].ID}, 201, nil)
		var roster academic.Roster
		call(t, "GET", "/classes/"+class.ID.String()+"/roster", "admin", nil, 200, &roster)
		if len(roster.Teachers) != 1 || len(roster.Students) != 1 {
			t.Fatalf("roster %+v", roster)
		}
		call(t, "DELETE", "/academic-years/"+year.ID.String(), "admin", nil, 409, nil)
		var temp academic.Class
		call(t, "POST", "/classes", "admin", map[string]any{"academicYearId": year.ID, "code": "TEMP", "name": "Temporary"}, 201, &temp)
		call(t, "DELETE", "/classes/"+temp.ID.String(), "admin", nil, 200, nil)
	})
	t.Run("subject_teacher_intervals_role_scope_and_identity_projection", func(t *testing.T) {
		call(t, "POST", "/subject-teacher-assignments", "admin", map[string]any{"classId": class.ID, "subjectId": subject.ID, "teacherId": users["teacher1"].ID}, 201, &assignment)
		call(t, "GET", "/subject-teacher-assignments?search=toan", "admin", nil, 200, nil)
		var assigned []academic.TeacherClass
		call(t, "GET", "/teacher/assigned-classes", "teacher1", nil, 200, &assigned)
		if len(assigned) != 1 || len(assigned[0].Subjects) != 1 || assigned[0].StudentCount != 1 {
			t.Fatal("incorrect teacher scope")
		}
		call(t, "GET", "/teacher/assigned-classes/"+class.ID.String(), "teacher1", nil, 200, nil)
		call(t, "GET", "/teacher/assigned-classes/"+class.ID.String()+"/roster", "teacher1", nil, 200, nil)
		var managed []academic.TeacherStudent
		call(t, "GET", "/teacher/students", "teacher1", nil, 200, &managed)
		if len(managed) != 1 || !strings.Contains(managed[0].Keyword, "10a1") {
			t.Fatal("teacher student search lost its class keyword")
		}
		call(t, "GET", "/teacher/assigned-classes/"+classB.ID.String()+"/roster", "teacher1", nil, 404, nil)
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			if e := academic.RequireTeacherTx(tx, users["teacher1"].ID, class.ID, subject.ID, time.Now()); e != nil {
				return e
			}
			if e := academic.RequireTeacherTx(tx, users["teacher1"].ID, class.ID, subjectB.ID, time.Now()); !errors.Is(e, gorm.ErrRecordNotFound) {
				return errors.New("homeroom granted unrelated subject")
			}
			return nil
		}))
		var teacher, student identity.User
		call(t, "GET", "/auth/me", "teacher1", nil, 200, &teacher)
		call(t, "GET", "/auth/me", "student1", nil, 200, &student)
		if len(teacher.AssignedClasses) != 1 || student.AssignedClass == nil {
			t.Fatal("identity class DTO not hydrated")
		}
		var replacement academic.Assignment
		call(t, "PATCH", "/subject-teacher-assignments/"+assignment.ID.String(), "admin", map[string]any{"teacherId": users["teacher2"].ID}, 200, &replacement)
		if replacement.ID == assignment.ID {
			t.Fatal("assignment history overwritten")
		}
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			if e := academic.RequireCurrentTeacherTx(tx, users["teacher1"].ID, class.ID, subject.ID); !errors.Is(e, gorm.ErrRecordNotFound) {
				return fmt.Errorf("replaced teacher still has subject scope: %v", e)
			}
			return nil
		}))
		call(t, "DELETE", "/subject-teacher-assignments/"+replacement.ID.String(), "admin", nil, 200, nil)
		call(t, "POST", "/subject-teacher-assignments", "admin", map[string]any{"classId": class.ID, "subjectId": subject.ID, "teacherId": users["teacher1"].ID}, 201, &assignment)
		call(t, "GET", "/teacher/assigned-classes/"+class.ID.String()+"/roster", "teacher2", nil, 404, nil)
	})
	t.Run("parent_pending_approve_revoke_reject_reactivate_metadata_redaction", func(t *testing.T) {
		call(t, "GET", "/users/parent-link-settings", "admin", nil, 200, nil)
		call(t, "PATCH", "/users/parent-link-settings", "admin", map[string]any{"requireApproval": true}, 200, nil)
		body := map[string]any{"parentId": users["parent1"].ID, "studentIds": []uuid.UUID{users["student1"].ID}, "relationshipType": "MOTHER", "note": "G03 test"}
		var result academic.LinkResult
		call(t, "POST", "/users/parent-student-links", "admin", body, 201, &result)
		if result.Status != "PENDING" {
			t.Fatal("approval bypass")
		}
		var children []identity.User
		call(t, "GET", "/users/me/children", "parent1", nil, 200, &children)
		if len(children) != 0 {
			t.Fatal("pending link visible")
		}
		path := "/users/" + users["parent1"].ID.String() + "/children/" + users["student1"].ID.String()
		call(t, "PATCH", path+"/approve", "admin", nil, 200, nil)
		call(t, "PATCH", path+"/approve", "admin", nil, 409, nil)
		call(t, "GET", "/users/me/children", "parent1", nil, 200, &children)
		if len(children) != 1 || children[0].AssignedClass == nil || children[0].Email != nil || children[0].Cccd != nil {
			t.Fatal("children projection/redaction wrong")
		}
		call(t, "GET", "/users/"+users["parent1"].ID.String()+"/children", "admin", nil, 200, nil)
		call(t, "PATCH", path, "admin", map[string]any{"relationshipType": "GUARDIAN", "note": "Updated"}, 200, nil)
		var page academic.LinkPage
		call(t, "GET", "/users/parent-student-links?status=ACTIVE&classId="+class.ID.String()+"&search=student", "admin", nil, 200, &page)
		if page.Meta.Total != 1 || len(page.Items) != 1 {
			t.Fatal("link filters wrong")
		}
		call(t, "DELETE", path, "admin", nil, 200, nil)
		call(t, "GET", "/users/me/children", "parent1", nil, 200, &children)
		if len(children) != 0 {
			t.Fatal("revoked link visible")
		}
		call(t, "POST", path, "admin", nil, 201, nil)
		call(t, "PATCH", path+"/reject", "admin", nil, 200, nil)
		call(t, "POST", path, "admin", nil, 201, nil)
		call(t, "PATCH", path+"/approve", "admin", nil, 200, nil)
		call(t, "POST", "/users/parent-student-links", "parent1", body, 403, nil)
		call(t, "GET", "/users/me/children", "parent2", nil, 200, &children)
		if len(children) > 0 {
			t.Fatal("other parent sees child")
		}
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			var link academic.Link
			if e := tx.Where("parent_id=? AND student_id=?", users["parent1"].ID, users["student1"].ID).Take(&link).Error; e != nil {
				return e
			}
			var n int64
			if e := tx.Table("parent_student_link_audits").Where("link_id=?", link.ID).Count(&n).Error; e != nil {
				return e
			}
			if n != link.Revision || n < 8 {
				return fmt.Errorf("audit gap n=%d revision=%d", n, link.Revision)
			}
			return academic.RequireParentTx(tx, users["parent1"].ID, users["student1"].ID)
		}))
	})
	t.Run("all_fifteen_course_routes_stay_paused", func(t *testing.T) {
		var readiness map[string]bool
		call(t, "GET", "/course-offerings/readiness", "admin", nil, 200, &readiness)
		if readiness["dbPrepared"] || readiness["cutoverReady"] {
			t.Fatal("course unexpectedly activated")
		}
		call(t, "GET", "/course-offerings", "admin", nil, 200, nil)
		call(t, "GET", "/course-offerings/my-history", "student1", nil, 200, nil)
		call(t, "GET", "/course-offerings/my-history", "admin", nil, 403, nil)
		id := uuid.NewString()
		base := "/course-offerings/" + id
		call(t, "GET", base, "admin", nil, 404, nil)
		call(t, "GET", base+"/members", "admin", nil, 404, nil)
		call(t, "POST", "/course-offerings", "admin", map[string]any{"termId": terms[0].ID, "primaryClassId": class.ID, "subjectId": subject.ID, "enrollmentMode": "CLASS_ROSTER"}, 409, nil)
		call(t, "PATCH", base, "admin", map[string]any{"displayNameOverride": "New name"}, 409, nil)
		call(t, "POST", base+"/teachers", "admin", map[string]any{"teacherId": users["teacher1"].ID, "role": "PRIMARY_TEACHER"}, 409, nil)
		call(t, "POST", base+"/primary-teacher", "admin", map[string]any{"teacherId": users["teacher2"].ID}, 409, nil)
		call(t, "DELETE", base+"/teachers/"+users["teacher1"].ID.String(), "admin", nil, 409, nil)
		call(t, "POST", base+"/students", "admin", map[string]any{"studentId": users["student1"].ID}, 409, nil)
		call(t, "DELETE", base+"/students/"+users["student1"].ID.String(), "admin", nil, 409, nil)
		for _, transition := range []string{"open", "close", "archive"} {
			call(t, "POST", base+"/"+transition, "admin", map[string]any{}, 409, nil)
		}
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			var n int64
			if e := tx.Table("course_offerings").Count(&n).Error; e != nil {
				return e
			}
			if n != 0 {
				return errors.New("paused writes created rows")
			}
			return nil
		}))
	})
	t.Run("concurrent_enrollment_and_parent_decisions_are_serialized", func(t *testing.T) {
		start := make(chan struct{})
		results := make(chan error, 2)
		var wg sync.WaitGroup
		for _, id := range []uuid.UUID{class.ID, classB.ID} {
			wg.Add(1)
			go func(id uuid.UUID) {
				defer wg.Done()
				<-start
				_, e := svc.ClassMember(ctx, a, admin, id, users["student2"].ID, false, false)
				results <- e
			}(id)
		}
		close(start)
		wg.Wait()
		close(results)
		success, conflicts := 0, 0
		for e := range results {
			if e == nil {
				success++
			} else {
				var business *academic.Error
				if errors.As(e, &business) && business.Status == 409 {
					conflicts++
				} else {
					t.Fatal(e)
				}
			}
		}
		if success != 1 || conflicts != 1 {
			t.Fatalf("enrollment race %d/%d", success, conflicts)
		}
		in := academic.LinkInput{ParentID: users["parent2"].ID, StudentIDs: []uuid.UUID{users["student3"].ID}, RelationshipType: "GUARDIAN"}
		_, e := svc.CreateLinks(ctx, a, admin, in)
		must(t, e)
		start = make(chan struct{})
		results = make(chan error, 2)
		for _, action := range []string{"APPROVED", "REJECTED"} {
			wg.Add(1)
			go func(action string) {
				defer wg.Done()
				<-start
				results <- svc.ChangeLink(ctx, a, admin, in.ParentID, in.StudentIDs[0], action, academic.LinkMetadata{})
			}(action)
		}
		close(start)
		wg.Wait()
		close(results)
		success = 0
		conflicts = 0
		for e := range results {
			if e == nil {
				success++
			} else {
				var business *academic.Error
				if errors.As(e, &business) && business.Status == 409 {
					conflicts++
				} else {
					t.Fatal(e)
				}
			}
		}
		if success != 1 || conflicts != 1 {
			t.Fatalf("parent race %d/%d", success, conflicts)
		}
	})
	t.Run("term_gate_shared_writer_excludes_close_and_checks_scope", func(t *testing.T) {
		scope := academic.AcademicScope{ClassID: class.ID, SubjectID: subject.ID, TermID: terms[0].ID}
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return academic.RequireWritableTx(tx, scope, time.Date(2026, 10, 15, 0, 0, 0, 0, time.UTC))
		}))
		held, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
		go func() {
			done <- store.Within(ctx, a, func(tx *gorm.DB) error {
				if _, e := identity.AuthorizeTx(tx, admin, "academic.update"); e != nil {
					return e
				}
				if e := academic.RequireWritableTx(tx, scope, time.Date(2026, 10, 15, 0, 0, 0, 0, time.UTC)); e != nil {
					return e
				}
				close(held)
				<-release
				return nil
			})
		}()
		<-held
		closed := make(chan error, 1)
		go func() {
			_, e := svc.SaveTerm(ctx, a, admin, terms[0].ID, academic.TermInput{Status: g03ptr("COMPLETED")}, false)
			closed <- e
		}()
		select {
		case e := <-closed:
			t.Fatalf("closure passed active writer %v", e)
		case <-time.After(80 * time.Millisecond):
		}
		close(release)
		must(t, <-done)
		must(t, <-closed)
		e := store.Within(ctx, a, func(tx *gorm.DB) error {
			return academic.RequireWritableTx(tx, scope, time.Date(2026, 10, 15, 0, 0, 0, 0, time.UTC))
		})
		if e == nil {
			t.Fatal("completed term writable")
		}
		call(t, "PATCH", "/terms/"+terms[0].ID.String(), "admin", map[string]any{"status": "LOCKED"}, 200, nil)
		call(t, "PATCH", "/terms/"+terms[0].ID.String(), "admin", map[string]any{"name": "Reopen"}, 409, nil)
	})
	t.Run("tenant_rbac_schema_and_immutable_audit_boundaries", func(t *testing.T) {
		// Dynamic permission: the legacy single-link command needs assign only.
		// A stale principal must not retain its read grant at the service boundary.
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Exec(`DELETE FROM group_permissions WHERE group_id IN(SELECT id FROM permission_groups WHERE default_for='ADMIN') AND permission='parent_links.read'`).Error
		}))
		defer func() {
			must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
				return tx.Exec(`INSERT INTO group_permissions(group_id,permission) SELECT id,'parent_links.read' FROM permission_groups WHERE default_for='ADMIN' ON CONFLICT DO NOTHING`).Error
			}))
		}()
		call(t, "POST", "/users/"+users["parent2"].ID.String()+"/children/"+users["student1"].ID.String(), "admin", nil, 201, nil)
		if _, e := svc.Children(ctx, a, admin, users["parent1"].ID, false); !errors.Is(e, identity.ErrForbidden) {
			t.Fatalf("stale parent read permission accepted: %v", e)
		}
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Exec(`INSERT INTO group_permissions(group_id,permission) SELECT id,'parent_links.read' FROM permission_groups WHERE default_for='ADMIN' ON CONFLICT DO NOTHING`).Error
		}))
		w := request("GET", "/classes/"+class.ID.String()+"/roster", "admin", nil, b)
		if w.Code != 401 {
			t.Fatalf("cross tenant token %d", w.Code)
		}
		call(t, "POST", "/classes/"+class.ID.String()+"/students", "teacher1", map[string]any{"userId": users["student3"].ID}, 403, nil)
		call(t, "GET", "/classes?academicYearId=not-an-id", "admin", nil, 400, nil)
		call(t, "GET", "/users/parent-student-links?createdFrom=2026-02-30", "admin", nil, 400, nil)
		call(t, "POST", "/subjects", "admin", map[string]any{"code": "XX", "name": "Bad", "tenantId": b.ID}, 400, nil)
		for _, table := range []string{"academic_audits", "parent_student_link_audits", "course_offering_audits"} {
			e := store.Within(ctx, a, func(tx *gorm.DB) error { return tx.Exec("DELETE FROM " + table).Error })
			if e == nil {
				t.Fatal("runtime can erase audit " + table)
			}
		}
		must(t, store.Within(ctx, b, func(tx *gorm.DB) error {
			var n int64
			if e := tx.Model(&academic.Class{}).Count(&n).Error; e != nil {
				return e
			}
			if n > 0 {
				return errors.New("tenant class leak")
			}
			return nil
		}))
	})
	t.Run("parent_read_gate_revocation_and_interval_constraints", func(t *testing.T) {
		parentID, studentID := users["parent1"].ID, users["student1"].ID
		held, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
		go func() {
			done <- store.Within(ctx, a, func(tx *gorm.DB) error {
				if _, e := identity.AuthorizeTx(tx, principals["parent1"], "children.read"); e != nil {
					return e
				}
				if e := academic.RequireParentTx(tx, parentID, studentID); e != nil {
					return e
				}
				close(held)
				<-release
				return nil
			})
		}()
		<-held
		revoked := make(chan error, 1)
		go func() {
			revoked <- svc.ChangeLink(ctx, a, admin, parentID, studentID, "REVOKED", academic.LinkMetadata{})
		}()
		select {
		case e := <-revoked:
			t.Fatalf("revoke passed read gate: %v", e)
		case <-time.After(80 * time.Millisecond):
		}
		close(release)
		must(t, <-done)
		must(t, <-revoked)
		e := store.Within(ctx, a, func(tx *gorm.DB) error { return academic.RequireParentTx(tx, parentID, studentID) })
		if !errors.Is(e, gorm.ErrRecordNotFound) {
			t.Fatalf("revoked scope still readable: %v", e)
		}
		for _, sql := range []string{`UPDATE class_student_enrollments SET joined_at=joined_at-interval '1 day' WHERE student_id='` + studentID.String() + `'`, `DELETE FROM class_student_enrollments WHERE student_id='` + studentID.String() + `'`} {
			if e := store.Within(ctx, a, func(tx *gorm.DB) error { return tx.Exec(sql).Error }); e == nil {
				t.Fatal("history was mutable")
			}
		}
		duplicate := academic.Enrollment{Record: academic.Record{ID: uuid.New(), CreatedAt: time.Now(), UpdatedAt: time.Now()}, ClassID: classB.ID, AcademicYearID: year.ID, StudentID: studentID, JoinedAt: time.Now(), IsActive: true}
		if e := store.Within(ctx, a, func(tx *gorm.DB) error { return tx.Create(&duplicate).Error }); e == nil {
			t.Fatal("database allowed a second current enrollment")
		}
	})
	t.Run("subject_import_1000_row_boundary_and_reject_1001_without_writes", func(t *testing.T) {
		call(t, "POST", "/subjects/import", "admin", []byte("SUBJECT_CODE,SUBJECT_NAME\nCSV,CSV data"), 400, nil)
		book := excelize.NewFile()
		defer book.Close()
		sheet := book.GetSheetName(0)
		must(t, book.SetCellStr(sheet, "A1", "SUBJECT_CODE"))
		must(t, book.SetCellStr(sheet, "B1", "SUBJECT_NAME"))
		for i := 1; i <= 1000; i++ {
			must(t, book.SetCellStr(sheet, fmt.Sprintf("A%d", i+1), fmt.Sprintf("BULK-G03-%04d", i)))
			must(t, book.SetCellStr(sheet, fmt.Sprintf("B%d", i+1), fmt.Sprintf("Môn học %04d", i)))
		}
		data, e := book.WriteToBuffer()
		must(t, e)
		var result academic.ImportResult
		call(t, "POST", "/subjects/import", "admin", data.Bytes(), 201, &result)
		if result.CreatedCount != 1000 || result.FailedCount != 0 {
			t.Fatalf("1000-row boundary %+v", result)
		}
		must(t, book.SetCellStr(sheet, "A1002", "OVER-G03"))
		must(t, book.SetCellStr(sheet, "B1002", "Overflow"))
		data, e = book.WriteToBuffer()
		must(t, e)
		call(t, "POST", "/subjects/import", "admin", data.Bytes(), 400, nil)
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			var n int64
			if e := tx.Model(&academic.Subject{}).Where("code='OVER-G03'").Count(&n).Error; e != nil {
				return e
			}
			if n != 0 {
				return errors.New("oversize import partially committed")
			}
			return nil
		}))
	})
	t.Run("prepared_fixture_course_reads_respect_role_status_and_membership", func(t *testing.T) {
		// Fixture-only model data verifies reads. No endpoint or flag creates/opens it.
		course := academic.Course{Record: academic.Record{ID: uuid.New(), CreatedAt: time.Now(), UpdatedAt: time.Now()}, AcademicYearID: year.ID, TermID: terms[1].ID, PrimaryClassID: class.ID, SubjectID: subject.ID, SectionKey: "MAIN", EnrollmentMode: "MANUAL", Status: "DRAFT", CreatedByID: admin.User.ID, Revision: 1}
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			if e := tx.Create(&course).Error; e != nil {
				return e
			}
			teacher := academic.CourseTeacher{Record: academic.Record{ID: uuid.New(), CreatedAt: time.Now(), UpdatedAt: time.Now()}, CourseOfferingID: course.ID, TeacherID: users["teacher1"].ID, Role: "PRIMARY_TEACHER", EffectiveFrom: time.Now(), AssignedByID: admin.User.ID}
			if e := tx.Create(&teacher).Error; e != nil {
				return e
			}
			return tx.Create(&academic.CourseEnrollment{ID: uuid.New(), CourseOfferingID: course.ID, StudentID: users["student1"].ID, Status: "ACTIVE", EnrolledAt: time.Now(), EnrollmentSource: "MANUAL"}).Error
		}))
		path := "/course-offerings/" + course.ID.String()
		var view academic.CourseView
		call(t, "GET", path, "admin", nil, 200, &view)
		if view.ReadyForOpen || view.SchoolClass.ID != class.ID || view.ActiveStudentCount != 1 {
			t.Fatalf("course projection %+v", view)
		}
		call(t, "GET", path, "teacher1", nil, 200, nil)
		call(t, "GET", path, "teacher2", nil, 404, nil)
		call(t, "GET", path, "student1", nil, 404, nil)
		call(t, "GET", path+"/members", "teacher1", nil, 200, nil)
		call(t, "GET", path+"/members", "student1", nil, 403, nil)
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Model(&academic.Course{}).Where("id=?", course.ID).Update("status", "OPEN").Error
		}))
		call(t, "GET", path, "student1", nil, 200, nil)
		call(t, "GET", path, "student2", nil, 404, nil)
		var history []academic.CourseView
		call(t, "GET", "/course-offerings/my-history", "student1", nil, 200, &history)
		if len(history) != 0 {
			t.Fatal("active open course leaked into history")
		}
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Model(&academic.Course{}).Where("id=?", course.ID).Update("status", "CLOSED").Error
		}))
		call(t, "GET", "/course-offerings/my-history", "student1", nil, 200, &history)
		if len(history) != 1 {
			t.Fatal("closed course missing from history")
		}
		call(t, "POST", path+"/open", "admin", map[string]any{}, 409, nil)
	})
	t.Run("closure_checklist_and_registered_source_validator_share_transaction", func(t *testing.T) {
		path := "/terms/" + terms[1].ID.String() + "/closure-checklist?target=COMPLETED"
		var checklist academic.ClosureChecklist
		call(t, "GET", path, "admin", nil, 200, &checklist)
		if !checklist.CanProceed {
			t.Fatal("fresh term has academic blockers")
		}
		withDependency := &academic.Service{Store: store, ClosureValidators: []academic.ClosureValidator{func(tx *gorm.DB, id uuid.UUID, target string) error {
			if id != terms[1].ID {
				return errors.New("wrong term context")
			}
			return &academic.Error{Status: 409, Message: "Test source is not settled"}
		}}}
		_, e := svc.SaveTerm(ctx, a, admin, terms[1].ID, academic.TermInput{Status: g03ptr("ACTIVE")}, false)
		must(t, e)
		_, e = withDependency.SaveTerm(ctx, a, admin, terms[1].ID, academic.TermInput{Status: g03ptr("COMPLETED")}, false)
		var business *academic.Error
		if !errors.As(e, &business) || business.Status != 409 {
			t.Fatalf("closure ignored source validator: %v", e)
		}
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			var term academic.Term
			if e := tx.Where("id=?", terms[1].ID).Take(&term).Error; e != nil {
				return e
			}
			if term.Status != "ACTIVE" {
				return errors.New("rejected closure committed")
			}
			return nil
		}))
	})
	t.Run("transactional_outbox_inbox_invalidation_and_rollback", func(t *testing.T) {
		var event jobs.Event
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Where("event_type=?", academic.Changed).Order("occurred_at,id").Take(&event).Error
		}))
		consumer := jobs.Consumer{Store: store, Handlers: map[string]jobs.Handler{academic.Changed: academic.HandleChanged, academic.EnrollmentChanged: academic.HandleChanged, academic.ParentLinkChanged: academic.HandleChanged}}
		payload, _ := json.Marshal(jobs.Reference{TenantID: a.ID, EventID: event.ID, Version: 1, OperationID: event.OperationID})
		task := asynq.NewTask(jobs.TaskType, payload)
		must(t, consumer.ProcessTask(ctx, task))
		must(t, consumer.ProcessTask(ctx, task))
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			var revision int64
			if e := tx.Table("academic_projection_versions").Where("aggregate_id=?", event.AggregateID).Pluck("revision", &revision).Error; e != nil {
				return e
			}
			if revision != 1 {
				return errors.New("duplicate event advanced projection")
			}
			return nil
		}))
		for _, eventType := range []string{academic.EnrollmentChanged, academic.ParentLinkChanged} {
			var domainEvent jobs.Event
			must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
				return tx.Where("event_type=?", eventType).Order("occurred_at,id").Take(&domainEvent).Error
			}))
			if bytes.Contains(domainEvent.Payload, []byte("note")) || bytes.Contains(domainEvent.Payload, []byte("email")) {
				t.Fatal("domain event copied private profile data")
			}
			ref, _ := json.Marshal(jobs.Reference{TenantID: a.ID, EventID: domainEvent.ID, Version: 1, OperationID: domainEvent.OperationID})
			domainTask := asynq.NewTask(jobs.TaskType, ref)
			must(t, consumer.ProcessTask(ctx, domainTask))
			must(t, consumer.ProcessTask(ctx, domainTask))
			must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
				var n int64
				if e := tx.Table("academic_projection_versions").Where("aggregate_id=?", domainEvent.AggregateID).Pluck("revision", &n).Error; e != nil {
					return e
				}
				if n != 1 {
					return errors.New("canonical event dedupe failed")
				}
				return nil
			}))
		}
		t.Log("Canonical academic domain events validated with atomic inbox invalidation")
		invalid := yearBody("Rollback year", "UPCOMING")
		invalid["terms"] = []any{map[string]any{"startsAt": "2026-08-01", "endsAt": "2027-02-01"}, map[string]any{"startsAt": "2027-01-01", "endsAt": "2027-05-31"}}
		call(t, "POST", "/academic-years", "admin", invalid, 400, nil)
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			var n int64
			if e := tx.Model(&academic.Year{}).Where("name='Rollback year'").Count(&n).Error; e != nil {
				return e
			}
			if n != 0 {
				return errors.New("invalid year partially committed")
			}
			return nil
		}))
	})
}
