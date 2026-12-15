package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/assignments"
	"github.com/EStude-IUH/estude-backend/internal/modules/attendance"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/EStude-IUH/estude-backend/internal/modules/exams"
	"github.com/EStude-IUH/estude-backend/internal/modules/gradebook"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/modules/learning"
	"github.com/EStude-IUH/estude-backend/internal/modules/progress"
	"github.com/EStude-IUH/estude-backend/internal/modules/questionbank"
	"github.com/EStude-IUH/estude-backend/internal/platform/config"
	"github.com/EStude-IUH/estude-backend/internal/platform/database"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/security"
	"github.com/EStude-IUH/estude-backend/internal/platform/storage"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/EStude-IUH/estude-backend/internal/transport/httpapi"
	"github.com/EStude-IUH/estude-backend/migrations"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Exercises real restricted-role PostgreSQL policies, HTTP routes, source
// publishing and recipient snapshots rather than mocking workspace readiness.
func TestCourseWorkspace(t *testing.T) {
	dsn := os.Getenv("ESTUDE_TEST_OWNER_URL")
	if dsn == "" {
		t.Skip("run ESTUDE_TEST_RUN=TestCourseWorkspace bash scripts/test-g01.sh")
	}
	parsed, e := url.Parse(dsn)
	if e != nil || parsed.Path != "/estude_saas_test" || os.Getenv("ESTUDE_INTEGRATION_ISOLATED") != "1" {
		t.Fatal("requires isolated fixture")
	}
	ctx := context.Background()
	owner, e := database.Open(dsn)
	must(t, e)
	defer database.Close(owner)
	must(t, tenancy.MigrateControl(ctx, owner))
	tenant := provision(t, owner, "course-"+uuid.NewString()[:8], "Course school")
	other := provision(t, owner, "course-other-"+uuid.NewString()[:8], "Other school")
	runtimeURL := *parsed
	runtimeURL.User = url.UserPassword("estude_api", "local_api_password")
	runtime, e := database.Open(runtimeURL.String())
	must(t, e)
	defer database.Close(runtime)
	store := tenancy.NewStore(runtime)
	cache, _, e := jobs.Redis(os.Getenv("ESTUDE_TEST_REDIS_URL"))
	must(t, e)
	defer cache.Close()
	cfg := config.Config{Environment: "development", JWTSecret: strings.Repeat("course-jwt-", 5), JWTIssuer: "course", JWTAudience: "school", AccessTTL: time.Hour, SessionTTL: time.Hour}
	auth := &identity.Service{Store: store, Config: cfg, Tokens: security.Tokens{Config: cfg}, ClassProjection: academic.ClassProjection}
	users := map[string]identity.User{}
	must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
		for name, role := range map[string]string{"teacher1": "TEACHER", "teacher2": "TEACHER", "teacher3": "TEACHER", "student1": "STUDENT", "student2": "STUDENT", "student3": "STUDENT"} {
			u, err := identity.CreateUser(tx, name, name, password, role)
			if err != nil {
				return err
			}
			if err = tx.Model(&u).Update("must_change_password", false).Error; err != nil {
				return err
			}
			users[name] = u
		}
		return nil
	}))
	ps := map[string]identity.Principal{}
	tokens := map[string]string{}
	for _, name := range []string{"admin", "teacher1", "teacher2", "teacher3", "student1", "student2", "student3"} {
		role := "admin"
		if name != "admin" {
			role = strings.ToLower(users[name].Role)
		}
		l, err := auth.Login(ctx, tenant, role, name, password, "course-test", "127.0.0.1")
		must(t, err)
		p, err := auth.Authenticate(ctx, tenant, l.AccessToken)
		must(t, err)
		ps[name] = p
		tokens[name] = l.AccessToken
	}
	ac := &academic.Service{Store: store}
	now := time.Now().UTC().Truncate(time.Microsecond)
	start := now.AddDate(0, -1, 0)
	mid := now.AddDate(0, 4, 0)
	end := now.AddDate(0, 10, 0)
	date := func(d time.Time) string { return d.Format("2006-01-02") }
	year, e := ac.SaveYear(ctx, tenant, ps["admin"], uuid.Nil, academic.YearInput{Name: ptr("Course year"), StartsAt: ptr(date(start)), EndsAt: ptr(date(end)), Status: ptr("ACTIVE"), Terms: []academic.Dates{{StartsAt: date(start), EndsAt: date(mid)}, {StartsAt: date(mid.AddDate(0, 0, 1)), EndsAt: date(end)}}}, false)
	must(t, e)
	terms, e := ac.Terms(ctx, tenant, ps["admin"], &year.ID)
	must(t, e)
	term, e := ac.SaveTerm(ctx, tenant, ps["admin"], terms[0].ID, academic.TermInput{Status: ptr("ACTIVE")}, false)
	must(t, e)
	sub, e := ac.SaveSubject(ctx, tenant, ps["admin"], uuid.Nil, academic.SubjectInput{Code: ptr("MATH"), Name: ptr("Math"), VietnameseName: ptr("Toán")}, false)
	must(t, e)
	cl, e := ac.SaveClass(ctx, tenant, ps["admin"], uuid.Nil, academic.ClassInput{AcademicYearID: &year.ID, Code: ptr("12A1"), Name: ptr("Lớp 12A1")}, false)
	must(t, e)
	for _, name := range []string{"student1", "student2"} {
		_, e = ac.ClassMember(ctx, tenant, ps["admin"], cl.ID, users[name].ID, false, false)
		must(t, e)
	}
	cs := &content.Service{Store: store}
	as := &assignments.Service{Store: store}
	es := &exams.Service{Store: store}
	gs := &gradebook.Service{Store: store}
	ats := &attendance.Service{Store: store}
	prs := &progress.Service{Store: store}
	qs := &questionbank.Service{Store: store}
	ls := &learning.Service{Store: store, Exams: es}
	router := (&httpapi.Server{Config: cfg, DB: runtime, Redis: cache, Tenants: store, Identity: auth, Academic: ac, Content: cs, Assignments: as, Exams: es, Gradebook: gs, Attendance: ats, Progress: prs, QuestionBank: qs, Learning: ls}).Router()
	seq := 0
	request := func(method, path, actor string, workspace uuid.UUID, body any, want int, out any) {
		t.Helper()
		data, _ := json.Marshal(body)
		var fields map[string]json.RawMessage
		if json.Unmarshal(data, &fields) == nil {
			for k, v := range fields {
				if string(v) == "null" || string(v) == `""` || string(v) == `"00000000-0000-0000-0000-000000000000"` {
					delete(fields, k)
				}
			}
			data, _ = json.Marshal(fields)
		}
		req := httptest.NewRequest(method, "http://school.localhost/api/v1"+path, bytes.NewReader(data))
		role := strings.ToLower(ps[actor].User.Role)
		req.Host = role + "-" + tenant.Slug + ".localhost"
		seq++
		req.RemoteAddr = fmt.Sprintf("192.0.2.%d:3000", seq%250+1)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+tokens[actor])
		if workspace != uuid.Nil {
			req.Header.Set("X-Course-Offering-ID", workspace.String())
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s %s: %d want %d: %s", method, path, w.Code, want, w.Body)
		}
		if out != nil {
			var envelope struct {
				Data json.RawMessage `json:"data"`
			}
			must(t, json.Unmarshal(w.Body.Bytes(), &envelope))
			must(t, json.Unmarshal(envelope.Data, out))
		}
	}
	create := func(section, mode string) academic.CourseView {
		t.Helper()
		var c academic.CourseView
		request("POST", "/course-offerings", "admin", uuid.Nil, academic.CourseInput{TermID: term.ID, PrimaryClassID: cl.ID, SubjectID: sub.ID, SectionKey: section, EnrollmentMode: mode}, 201, &c)
		return c
	}
	first := create("GROUP_A", "MANUAL")
	second := create("GROUP_B", "MANUAL")
	firstPath := "/course-offerings/" + first.ID.String()
	secondPath := "/course-offerings/" + second.ID.String()
	t.Run("old_contract_admin_draft_context_primary_and_members", func(t *testing.T) {
		if first.Status != "DRAFT" || first.AcademicYearID != year.ID || !first.ReadyForOpen {
			t.Fatal(first)
		}
		request("POST", "/course-offerings", "teacher1", uuid.Nil, academic.CourseInput{TermID: term.ID, PrimaryClassID: cl.ID, SubjectID: sub.ID, EnrollmentMode: "MANUAL"}, 403, nil)
		request("POST", "/course-offerings", "admin", uuid.Nil, academic.CourseInput{TermID: term.ID, PrimaryClassID: cl.ID, SubjectID: sub.ID, SectionKey: "GROUP_A", EnrollmentMode: "MANUAL"}, 409, nil)
		request("POST", firstPath+"/open", "admin", uuid.Nil, map[string]any{}, 409, nil)
		request("POST", firstPath+"/teachers", "admin", uuid.Nil, academic.CourseChange{TeacherID: users["teacher1"].ID, Role: "PRIMARY_TEACHER"}, 200, nil)
		request("POST", firstPath+"/teachers", "admin", uuid.Nil, academic.CourseChange{TeacherID: users["teacher2"].ID, Role: "PRIMARY_TEACHER"}, 409, nil)
		request("POST", secondPath+"/teachers", "admin", uuid.Nil, academic.CourseChange{TeacherID: users["teacher2"].ID, Role: "PRIMARY_TEACHER"}, 200, nil)
		request("POST", firstPath+"/students", "admin", uuid.Nil, academic.CourseChange{StudentID: users["student3"].ID}, 400, nil)
		request("POST", firstPath+"/students", "admin", uuid.Nil, academic.CourseChange{StudentID: users["student1"].ID}, 200, nil)
		request("POST", firstPath+"/students", "admin", uuid.Nil, academic.CourseChange{StudentID: users["student1"].ID}, 200, nil)
		request("POST", secondPath+"/students", "admin", uuid.Nil, academic.CourseChange{StudentID: users["student2"].ID}, 200, nil)
		request("PATCH", firstPath, "admin", uuid.Nil, academic.CourseChange{DisplayNameOverride: ptr("Toán nhóm A")}, 200, nil)
		request("POST", firstPath+"/open", "admin", uuid.Nil, map[string]any{}, 200, nil)
		request("POST", secondPath+"/open", "admin", uuid.Nil, map[string]any{}, 200, nil)
		request("DELETE", firstPath+"/teachers/"+users["teacher1"].ID.String(), "admin", uuid.Nil, nil, 409, nil)
		request("PATCH", firstPath, "admin", uuid.Nil, academic.CourseChange{DisplayNameOverride: ptr("Changed")}, 409, nil)
		request("GET", firstPath, "teacher2", uuid.Nil, nil, 404, nil)
		request("GET", firstPath, "student2", uuid.Nil, nil, 404, nil)
	})
	var topic content.TopicView
	var lesson content.Lesson
	t.Run("native_content_and_student_course_cards_are_group_scoped", func(t *testing.T) {
		request("POST", "/teacher/assigned-classes/"+cl.ID.String()+"/topics", "teacher1", first.ID, content.Input{SubjectID: sub.ID, Name: ptr("Chương 1")}, 201, &topic)
		// Actual route spelling is asserted rather than calling the service only.
		if topic.CourseOfferingID == nil || *topic.CourseOfferingID != first.ID {
			t.Fatal("missing topic workspace", topic)
		}
		request("POST", "/teacher/class-topics/"+topic.ID.String()+"/lessons", "teacher1", first.ID, content.Input{Title: ptr("Bài 1")}, 201, &lesson)
		request("PATCH", "/teacher/class-topics/"+topic.ID.String()+"/lifecycle", "teacher1", first.ID, content.Input{Status: "PUBLISHED"}, 200, nil)
		request("PATCH", "/teacher/lessons/"+lesson.ID.String()+"/lifecycle", "teacher1", first.ID, content.Input{Status: "PUBLISHED"}, 200, nil)
		request("GET", "/student/lessons/"+lesson.ID.String(), "student1", uuid.Nil, nil, 200, nil)
		request("GET", "/student/lessons/"+lesson.ID.String(), "student2", uuid.Nil, nil, 404, nil)
		request("GET", "/teacher/class-topics/"+topic.ID.String()+"/preview", "teacher2", uuid.Nil, nil, 404, nil)
		var cards []academic.AssignmentView
		request("GET", "/student/courses", "student1", uuid.Nil, nil, 200, &cards)
		if len(cards) != 1 || cards[0].CourseOfferingID == nil || *cards[0].CourseOfferingID != first.ID {
			t.Fatal(cards)
		}
		var roster academic.Roster
		request("GET", "/teacher/assigned-classes/"+cl.ID.String()+"/roster", "teacher1", first.ID, nil, 200, &roster)
		request("GET", "/teacher/assigned-classes/"+cl.ID.String()+"/roster", "teacher1", uuid.Nil, nil, 200, &roster)
		if len(roster.Students) != 1 || roster.Students[0].ID != users["student1"].ID {
			t.Fatal("roster leaked", roster)
		}
	})
	var task assignments.Assignment
	t.Run("assignment_recipients_gradebooks_attendance_and_progress_use_course", func(t *testing.T) {
		revision := int64(0)
		request("POST", "/teacher/lessons/"+lesson.ID.String()+"/assignments", "teacher1", first.ID, assignments.Input{Title: ptr("Bài tập nhóm A"), TermID: &term.ID}, 201, &task)
		revision = task.Revision
		request("PATCH", "/teacher/assignments/"+task.ID.String()+"/lifecycle", "teacher1", first.ID, assignments.Input{Revision: &revision, Status: "PUBLISHED"}, 200, &task)
		if task.CourseOfferingID == nil || *task.CourseOfferingID != first.ID {
			t.Fatal("assignment not scoped")
		}
		request("GET", "/student/assignments/"+task.ID.String(), "student2", uuid.Nil, nil, 404, nil)
		request("POST", "/student/assignments/"+task.ID.String()+"/submissions", "student1", uuid.Nil, assignments.SubmitInput{IdempotencyKey: "course_submission_123456", TextContent: "Bài làm nhóm A", FileIDs: []uuid.UUID{}}, 201, nil)
		var aBook, bBook gradebook.Book
		request("POST", "/gradebooks/configure", "admin", first.ID, gradebook.ConfigureInput{CourseOfferingID: &first.ID, Scope: gradebook.Scope{ClassID: cl.ID, SubjectID: sub.ID, TermID: term.ID}, Policy: gradebook.Policy{ResultMode: "INTERNAL", AssessmentMode: "NUMERIC"}}, 201, &aBook)
		request("POST", "/gradebooks/configure", "admin", second.ID, gradebook.ConfigureInput{CourseOfferingID: &second.ID, Scope: gradebook.Scope{ClassID: cl.ID, SubjectID: sub.ID, TermID: term.ID}, Policy: gradebook.Policy{ResultMode: "INTERNAL", AssessmentMode: "NUMERIC"}}, 201, &bBook)
		if aBook.ID == bBook.ID {
			t.Fatal("groups share a gradebook")
		}
		// The teacher must read the same configured book through both the
		// explicit workspace header and the unique class/subject/term route.
		bookURL := fmt.Sprintf("/gradebooks?classId=%s&subjectId=%s&termId=%s", cl.ID, sub.ID, term.ID)
		for _, scope := range []struct {
			path   string
			course uuid.UUID
		}{
			{bookURL, first.ID},
			{bookURL + "&courseOfferingId=" + first.ID.String(), uuid.Nil},
			{bookURL, uuid.Nil},
		} {
			var view struct {
				Book *gradebook.Book `json:"book"`
			}
			request("GET", scope.path, "teacher1", scope.course, nil, 200, &view)
			if view.Book == nil || view.Book.ID != aBook.ID || view.Book.CourseOfferingID == nil || *view.Book.CourseOfferingID != first.ID {
				t.Fatalf("teacher cannot see admin-configured book: %+v", view.Book)
			}
		}
		var session attendance.Session
		request("POST", "/attendance/classes/"+cl.ID.String()+"/sessions", "teacher1", first.ID, attendance.Create{SubjectID: sub.ID, TermID: term.ID, Date: date(now)}, 201, &session)
		if session.RecipientCount != 1 || session.CourseOfferingID == nil || *session.CourseOfferingID != first.ID {
			t.Fatal("attendance roster leaked", session)
		}
		request("GET", "/attendance/sessions/"+session.ID.String(), "teacher2", uuid.Nil, nil, 404, nil)
		request("GET", "/teacher/assigned-classes/"+cl.ID.String()+"/subjects/"+sub.ID.String()+"/progress", "teacher1", first.ID, nil, 200, nil)
	})
	var exam exams.Exam
	t.Run("exam_publish_and_attempts_keep_group_recipients", func(t *testing.T) {
		options := []questionbank.Option{{ID: "a", Label: "A", Text: "1"}, {ID: "b", Label: "B", Text: "2"}}
		correct := []string{"a"}
		question, err := qs.Save(ctx, tenant, ps["teacher1"], uuid.Nil, questionbank.Input{SubjectID: &sub.ID, Content: ptr("Một cộng không bằng bao nhiêu?"), Type: ptr("SINGLE_CHOICE"), Difficulty: ptr("MEDIUM"), Options: &options, CorrectOptionIDs: &correct})
		must(t, err)
		request("POST", "/exams", "teacher1", first.ID, exams.Input{CourseOfferingID: &first.ID, ClassID: cl.ID, SubjectID: sub.ID, TermID: term.ID, Title: "Đề nhóm A", Questions: []exams.ItemInput{{QuestionID: question.ID, Points: 10, Order: 0}}, Settings: exams.Settings{StartsAt: now.Add(-time.Minute), EndsAt: now.Add(time.Hour), DurationMinutes: 30, AttemptsAllowed: 1, ExamVersionCount: 1, AnswerReleasePolicy: "AFTER_EXAM_END"}}, 201, &exam)
		calendarURL := "/teacher/calendar?from=" + date(now.AddDate(0, 0, -1)) + "&to=" + date(now.AddDate(0, 0, 1))
		var calendar struct{ Events []academic.CalendarEvent }
		request("GET", calendarURL, "teacher1", uuid.Nil, nil, 200, &calendar)
		if len(calendar.Events) != 0 {
			t.Fatal("teacher calendar displayed a draft exam")
		}
		request("POST", "/exams/"+exam.ID.String()+"/publish", "teacher1", first.ID, map[string]any{}, 201, &exam)
		if exam.CourseOfferingID == nil || *exam.CourseOfferingID != first.ID {
			t.Fatal("missing exam workspace")
		}
		request("GET", calendarURL, "teacher1", uuid.Nil, nil, 200, &calendar)
		if len(calendar.Events) != 1 || calendar.Events[0].Type != "EXAM" || calendar.Events[0].SourceID != exam.ID || calendar.Events[0].SourceURL != "/teacher/exams/"+exam.ID.String() || !calendar.Events[0].StartAt.Equal(exam.Settings.StartsAt) || calendar.Events[0].EndAt == nil || !calendar.Events[0].EndAt.Equal(exam.Settings.EndsAt) {
			t.Fatal("teacher calendar lost the published exam schedule", calendar)
		}
		request("GET", calendarURL, "teacher2", uuid.Nil, nil, 200, &calendar)
		if len(calendar.Events) != 0 {
			t.Fatal("teacher calendar disclosed a parallel course's exam")
		}
		request("GET", "/teacher/calendar?from="+date(now.AddDate(0, 0, 3))+"&to="+date(now.AddDate(0, 0, 4)), "teacher1", uuid.Nil, nil, 200, &calendar)
		if len(calendar.Events) != 0 {
			t.Fatal("teacher calendar ignored its date range")
		}
		request("GET", "/exams/"+exam.ID.String(), "student2", uuid.Nil, nil, 404, nil)
		request("POST", "/exams/"+exam.ID.String()+"/attempts", "student1", uuid.Nil, map[string]any{}, 201, nil)
		request("POST", "/exams/"+exam.ID.String()+"/attempts", "student2", uuid.Nil, map[string]any{}, 404, nil)
	})
	t.Run("learning_support_separates_parallel_groups_and_terms", func(t *testing.T) {
		sibling := create("SUPPORT_GROUP", "MANUAL")
		path := "/course-offerings/" + sibling.ID.String()
		request("POST", path+"/teachers", "admin", uuid.Nil, academic.CourseChange{TeacherID: users["teacher1"].ID, Role: "PRIMARY_TEACHER"}, 200, nil)
		request("POST", path+"/students", "admin", uuid.Nil, academic.CourseChange{StudentID: users["student2"].ID}, 200, nil)
		request("POST", path+"/open", "admin", uuid.Nil, map[string]any{}, 200, nil)
		var upcoming academic.CourseView
		request("POST", "/course-offerings", "admin", uuid.Nil, academic.CourseInput{TermID: terms[1].ID, PrimaryClassID: cl.ID, SubjectID: sub.ID, SectionKey: "SUPPORT_NEXT", EnrollmentMode: "MANUAL"}, 201, &upcoming)
		request("POST", "/course-offerings/"+upcoming.ID.String()+"/teachers", "admin", uuid.Nil, academic.CourseChange{TeacherID: users["teacher1"].ID, Role: "PRIMARY_TEACHER"}, 200, nil)

		options := []questionbank.Option{{ID: "a", Label: "A", Text: "1"}, {ID: "b", Label: "B", Text: "2"}}
		correct := []string{"a"}
		question, err := qs.Save(ctx, tenant, ps["teacher1"], uuid.Nil, questionbank.Input{SubjectID: &sub.ID, Content: ptr("Câu hỏi nhóm theo dõi"), Type: ptr("SINGLE_CHOICE"), Difficulty: ptr("MEDIUM"), Options: &options, CorrectOptionIDs: &correct})
		must(t, err)
		var siblingExam exams.Exam
		request("POST", "/exams", "teacher1", sibling.ID, exams.Input{CourseOfferingID: &sibling.ID, ClassID: cl.ID, SubjectID: sub.ID, TermID: term.ID, Title: "Đề nhóm theo dõi", Questions: []exams.ItemInput{{QuestionID: question.ID, Points: 10, Order: 0}}, Settings: exams.Settings{StartsAt: now.Add(-time.Minute), EndsAt: now.Add(time.Hour), DurationMinutes: 30, AttemptsAllowed: 1, ExamVersionCount: 1, AnswerReleasePolicy: "AFTER_EXAM_END"}}, 201, &siblingExam)
		request("POST", "/exams/"+siblingExam.ID.String()+"/publish", "teacher1", sibling.ID, map[string]any{}, 201, &siblingExam)
		// A newer published exam that has not opened must not become the anchor.
		var future exams.Exam
		request("POST", "/exams", "teacher1", sibling.ID, exams.Input{CourseOfferingID: &sibling.ID, ClassID: cl.ID, SubjectID: sub.ID, TermID: term.ID, Title: "Đề chưa mở", Questions: []exams.ItemInput{{QuestionID: question.ID, Points: 10, Order: 0}}, Settings: exams.Settings{StartsAt: now.Add(24 * time.Hour), EndsAt: now.Add(25 * time.Hour), DurationMinutes: 30, AttemptsAllowed: 1, ExamVersionCount: 1, AnswerReleasePolicy: "AFTER_EXAM_END"}}, 201, &future)
		request("POST", "/exams/"+future.ID.String()+"/publish", "teacher1", sibling.ID, map[string]any{}, 201, nil)
		var overview struct {
			Scopes []struct {
				CourseOfferingID uuid.UUID
				Term             academic.Term
				SectionKey       string
				AnchorExamID     *uuid.UUID
				StudentCount     int
				ExamCount        int
			}
			Totals struct{ ScopeCount, ClassCount int }
		}
		request("GET", "/exams/support/overview", "teacher1", uuid.Nil, nil, 200, &overview)
		if len(overview.Scopes) != 3 || overview.Totals.ScopeCount != 3 || overview.Totals.ClassCount != 1 {
			t.Fatalf("support lost term/group scopes: %+v", overview)
		}
		for _, scope := range overview.Scopes {
			if scope.CourseOfferingID == upcoming.ID {
				if scope.Term.ID != terms[1].ID || scope.AnchorExamID != nil || scope.ExamCount != 0 || scope.StudentCount != 0 {
					t.Fatalf("upcoming term inherited another course: %+v", scope)
				}
			} else if scope.ExamCount != 1 || scope.StudentCount != 1 || scope.Term.ID != term.ID || scope.SectionKey == "" {
				t.Fatalf("support mixed group data: %+v", scope)
			}
			if scope.CourseOfferingID == sibling.ID && (scope.AnchorExamID == nil || *scope.AnchorExamID != siblingExam.ID) {
				t.Fatalf("support anchored an unopened exam: %+v", scope)
			}
		}
		versions := map[uuid.UUID]string{}
		for _, source := range []struct{ exam, course, student uuid.UUID }{{exam.ID, first.ID, users["student1"].ID}, {siblingExam.ID, sibling.ID, users["student2"].ID}, {exam.ID, first.ID, users["student1"].ID}} {
			var report struct {
				CourseOfferingID uuid.UUID
				Version          string
				ExamCount        int
				Students         []struct{ ID uuid.UUID }
			}
			request("GET", "/exams/"+source.exam.String()+"/subject-support", "teacher1", uuid.Nil, nil, 200, &report)
			if report.CourseOfferingID != source.course || report.ExamCount != 1 || len(report.Students) != 1 || report.Students[0].ID != source.student {
				t.Fatalf("support detail/cache crossed group: %+v", report)
			}
			versions[source.course] = report.Version
		}
		if versions[first.ID] == versions[sibling.ID] {
			t.Fatal("support cache version omits workspace")
		}
		must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
			return tx.Model(&learning.SupportCache{}).Where("teacher_id=? AND class_id=? AND subject_id=?", users["teacher1"].ID, cl.ID, sub.ID).Update("expires_at", now.Add(-time.Minute)).Error
		}))
		must(t, ls.RefreshReports(ctx, tenant))
		must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
			var row learning.SupportCache
			if err := tx.Where("teacher_id=? AND class_id=? AND subject_id=?", users["teacher1"].ID, cl.ID, sub.ID).Take(&row).Error; err != nil {
				return err
			}
			var report struct{ CourseOfferingID uuid.UUID }
			if err := json.Unmarshal(row.Result, &report); err != nil {
				return err
			}
			if row.Status != "READY" || row.LeaseToken != nil || report.CourseOfferingID != first.ID {
				return fmt.Errorf("cache refresh lost its workspace: %+v %+v", row, report)
			}
			return nil
		}))
		request("GET", "/exams/support/overview?from=2035-01-01&to=2035-01-02", "teacher1", uuid.Nil, nil, 200, &overview)
		if len(overview.Scopes) != 0 || overview.Totals.ScopeCount != 0 || overview.Totals.ClassCount != 0 {
			t.Fatalf("date filter counted classes without matching exams: %+v", overview)
		}
		request("GET", "/learning-plans/teacher/scopes/"+cl.ID.String()+"/"+sub.ID.String(), "teacher1", first.ID, nil, 200, nil)
		request("GET", "/learning-plans/teacher/exams/"+exam.ID.String()+"/objectives", "teacher1", uuid.Nil, nil, 200, nil)
		request("GET", "/learning-plans/teacher/exams/"+siblingExam.ID.String()+"/objectives", "teacher1", uuid.Nil, nil, 200, nil)
		request("GET", "/learning-plans/teacher/scopes/"+cl.ID.String()+"/"+sub.ID.String(), "teacher2", first.ID, nil, 404, nil)
		request("GET", "/exams/support/overview", "teacher2", uuid.Nil, nil, 200, &overview)
		if len(overview.Scopes) != 1 || overview.Scopes[0].CourseOfferingID != second.ID {
			t.Fatalf("overview crossed teacher assignment: %+v", overview)
		}
	})
	var calendarCourseID uuid.UUID
	t.Run("calendar_notification_and_attendance_keep_exact_workspace", func(t *testing.T) {
		extra := create("CALENDAR_GROUP", "MANUAL")
		calendarCourseID = extra.ID
		path := "/course-offerings/" + extra.ID.String()
		request("POST", path+"/teachers", "admin", uuid.Nil, academic.CourseChange{TeacherID: users["teacher1"].ID, Role: "PRIMARY_TEACHER"}, 200, nil)
		request("POST", path+"/students", "admin", uuid.Nil, academic.CourseChange{StudentID: users["student1"].ID}, 200, nil)
		request("POST", path+"/open", "admin", uuid.Nil, map[string]any{}, 200, nil)
		var top content.Topic
		var currentLesson content.Lesson
		request("POST", "/teacher/assigned-classes/"+cl.ID.String()+"/topics", "teacher1", extra.ID, content.Input{SubjectID: sub.ID, Name: ptr("Lịch nhóm riêng")}, 201, &top)
		request("POST", "/teacher/class-topics/"+top.ID.String()+"/lessons", "teacher1", extra.ID, map[string]any{"title": "Bài lịch nhóm riêng", "availableFrom": now.Add(-time.Minute)}, 201, &currentLesson)
		for _, source := range []string{"class-topics/" + top.ID.String(), "lessons/" + currentLesson.ID.String()} {
			request("PATCH", "/teacher/"+source+"/lifecycle", "teacher1", extra.ID, map[string]any{"status": "PUBLISHED"}, 200, nil)
		}
		request("PATCH", "/teacher/lessons/"+lesson.ID.String(), "teacher1", first.ID, map[string]any{"availableFrom": now.Add(-time.Minute)}, 200, nil)
		var session attendance.Session
		// Body scope must work even without an X-Course-Offering-ID header.
		request("POST", "/attendance/classes/"+cl.ID.String()+"/sessions", "teacher1", uuid.Nil, attendance.Create{CourseOfferingID: &extra.ID, SubjectID: sub.ID, TermID: term.ID, Date: date(now)}, 201, &session)
		if session.CourseOfferingID == nil || *session.CourseOfferingID != extra.ID || session.RecipientCount != 1 {
			t.Fatal("attendance body workspace was ignored", session)
		}
		var sessions []attendance.Session
		request("GET", "/attendance/classes/"+cl.ID.String()+"/sessions?subjectId="+sub.ID.String()+"&date="+date(now), "teacher1", extra.ID, nil, 200, &sessions)
		if len(sessions) != 1 || sessions[0].ID != session.ID {
			t.Fatal("attendance list mixed workspaces", sessions)
		}
		var sent struct{ RecipientCount int }
		request("POST", "/notifications/class", "teacher1", extra.ID, map[string]any{"classId": cl.ID, "subjectId": sub.ID, "audience": "STUDENTS", "title": "Nhóm lịch riêng", "message": "Tin nhắn fixture"}, 201, &sent)
		if sent.RecipientCount != 1 {
			t.Fatal("notification audience crossed group", sent)
		}
		day := now.In(time.FixedZone("school", 7*3600)).Format("2006-01-02")
		var view struct{ Events []academic.CalendarEvent }
		request("GET", "/student/calendar?from="+day+"&to="+day, "student1", uuid.Nil, nil, 200, &view)
		found := map[uuid.UUID]bool{}
		for _, event := range view.Events {
			if event.Type == "LESSON_AVAILABLE" && (event.SourceID == lesson.ID || event.SourceID == currentLesson.ID) {
				expected := first.ID
				if event.SourceID == currentLesson.ID {
					expected = extra.ID
				}
				if !strings.Contains(event.SourceURL, "courseOfferingId="+expected.String()) {
					t.Fatal("calendar lesson lost workspace", event)
				}
				found[event.SourceID] = true
			}
			if event.SourceID == exam.ID {
				found[event.SourceID] = true
				if event.HistoryOnly || !event.CanResume {
					t.Fatal("calendar inherited another lesson workspace", event)
				}
			}
		}
		if !found[lesson.ID] || !found[currentLesson.ID] || !found[exam.ID] {
			t.Fatal("calendar omitted a group source", view)
		}
		request("POST", path+"/primary-teacher", "admin", uuid.Nil, academic.CourseChange{TeacherID: users["teacher3"].ID}, 200, nil)
		request("POST", path+"/close", "admin", uuid.Nil, map[string]any{}, 200, nil)
		// The open attendance session must be settled before this workspace can be archived.
		request("POST", path+"/archive", "admin", uuid.Nil, map[string]any{}, 409, nil)
	})
	t.Run("primary_replacement_and_closed_course_revoke_new_learning", func(t *testing.T) {
		request("POST", firstPath+"/primary-teacher", "admin", uuid.Nil, academic.CourseChange{TeacherID: users["teacher3"].ID}, 200, nil)
		request("GET", "/teacher/class-topics/"+topic.ID.String()+"/preview", "teacher1", uuid.Nil, nil, 404, nil)
		request("GET", "/teacher/class-topics/"+topic.ID.String()+"/preview", "teacher3", first.ID, nil, 200, nil)
		request("POST", firstPath+"/close", "admin", uuid.Nil, map[string]any{}, 200, nil)
		request("GET", "/student/lessons/"+lesson.ID.String(), "student1", uuid.Nil, nil, 404, nil)
		var history []academic.CourseView
		request("GET", "/course-offerings/my-history", "student1", uuid.Nil, nil, 200, &history)
		if len(history) != 2 || (history[0].ID != first.ID && history[1].ID != first.ID) || (history[0].ID != calendarCourseID && history[1].ID != calendarCourseID) {
			t.Fatal(history)
		}
		// This workspace still has unsettled activities; CLOSED preserves grading.
		request("POST", firstPath+"/archive", "admin", uuid.Nil, map[string]any{}, 409, nil)
		empty := create("ARCHIVE_EMPTY", "MANUAL")
		emptyPath := "/course-offerings/" + empty.ID.String()
		request("POST", emptyPath+"/teachers", "admin", uuid.Nil, academic.CourseChange{TeacherID: users["teacher1"].ID, Role: "PRIMARY_TEACHER"}, 200, nil)
		request("POST", emptyPath+"/open", "admin", uuid.Nil, map[string]any{}, 200, nil)
		request("POST", emptyPath+"/close", "admin", uuid.Nil, map[string]any{}, 200, nil)
		request("POST", emptyPath+"/archive", "admin", uuid.Nil, map[string]any{}, 200, nil)
		request("POST", emptyPath+"/primary-teacher", "admin", uuid.Nil, academic.CourseChange{TeacherID: users["teacher1"].ID}, 409, nil)
	})
	t.Run("class_roster_snapshots_join_leave_history_and_tenant_isolation", func(t *testing.T) {
		c := create("ALL", "CLASS_ROSTER")
		base := "/course-offerings/" + c.ID.String()
		request("POST", base+"/teachers", "admin", uuid.Nil, academic.CourseChange{TeacherID: users["teacher1"].ID, Role: "PRIMARY_TEACHER"}, 200, nil)
		request("POST", base+"/open", "admin", uuid.Nil, map[string]any{}, 200, &c)
		if c.ActiveStudentCount != 2 {
			t.Fatal(c)
		}
		_, e = ac.ClassMember(ctx, tenant, ps["admin"], cl.ID, users["student3"].ID, false, false)
		must(t, e)
		_, e = ac.ClassMember(ctx, tenant, ps["admin"], cl.ID, users["student1"].ID, false, true)
		must(t, e)
		var updated academic.CourseView
		request("GET", base, "admin", uuid.Nil, nil, 200, &updated)
		if updated.ActiveStudentCount != 2 {
			t.Fatal(updated)
		}
		_, e = ac.ChangeCourse(ctx, other, ps["admin"], c.ID, uuid.Nil, "close", academic.CourseChange{})
		if e == nil {
			t.Fatal("cross tenant command succeeded")
		}
		must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
			var n int64
			if e := tx.Table("course_offering_audits").Where("course_offering_id=?", c.ID).Count(&n).Error; e != nil {
				return e
			}
			if n < 3 {
				return errors.New("missing audit history")
			}
			return nil
		}))
	})
	t.Run("upgrade_legacy_sources_preserves_ids_and_published_snapshots", func(t *testing.T) {
		schema := "course_upgrade_" + strings.ReplaceAll(uuid.NewString(), "-", "")
		must(t, owner.Transaction(func(tx *gorm.DB) error {
			if e := tx.Exec(`CREATE SCHEMA "` + schema + `"`).Error; e != nil {
				return e
			}
			if e := tx.Exec(`SELECT set_config('search_path',?,true)`, `"`+schema+`",pg_catalog,pg_temp`).Error; e != nil {
				return e
			}
			paths, err := fs.Glob(migrations.Files, "tenant/*.sql")
			if err != nil {
				return err
			}
			for _, path := range paths {
				if path >= "tenant/017_" {
					continue
				}
				body, err := migrations.Files.ReadFile(path)
				if err != nil {
					return err
				}
				if err = tx.Exec(string(body)).Error; err != nil {
					return fmt.Errorf("legacy %s: %w", path, err)
				}
			}
			for _, table := range []string{"users", "academic_years", "terms", "subjects", "school_classes", "class_student_enrollments", "class_topics", "lessons", "lms_assignments", "gradebooks", "grade_items", "exams"} {
				var columns []string
				if err = tx.Raw(`SELECT column_name FROM information_schema.columns WHERE table_schema=? AND table_name=? ORDER BY ordinal_position`, schema, table).Scan(&columns).Error; err != nil {
					return err
				}
				names := strings.Join(columns, ",")
				selectNames := names
				if table == "gradebooks" {
					selectNames = strings.ReplaceAll(selectNames, "result_mode", "CASE WHEN result_mode='DUAL' THEN 'INTERNAL' ELSE result_mode END")
				}
				query := `INSERT INTO "` + schema + `".` + table + ` (` + names + `) SELECT ` + selectNames + ` FROM "` + tenant.SchemaName + `".` + table
				if table == "gradebooks" || table == "grade_items" {
					query += ` WHERE course_offering_id='` + first.ID.String() + `'`
				}
				if err = tx.Exec(query).Error; err != nil {
					return fmt.Errorf("copy %s: %w", table, err)
				}
			}
			if err = tx.Exec(`INSERT INTO subject_teacher_assignments(id,class_id,subject_id,teacher_id,effective_from,is_active) VALUES(?,?,?,?,now(),true)`, uuid.New(), cl.ID, sub.ID, users["teacher3"].ID).Error; err != nil {
				return err
			}
			body, err := migrations.Files.ReadFile("tenant/017_course_workspaces.sql")
			if err != nil {
				return err
			}
			if err = tx.Exec(string(body)).Error; err != nil {
				return fmt.Errorf("upgrade: %w", err)
			}
			var count int64
			if err = tx.Table("lms_assignments").Where("id=? AND course_offering_id IS NOT NULL", task.ID).Count(&count).Error; err != nil {
				return err
			}
			if count != 1 {
				return errors.New("legacy assignment lost identity or workspace")
			}
			var baseline assignments.Assignment
			if err = tx.Table(`"`+tenant.SchemaName+`".lms_assignments`).Where("id=?", task.ID).Take(&baseline).Error; err != nil {
				return err
			}
			var current assignments.Assignment
			if err = tx.Where("id=?", task.ID).Take(&current).Error; err != nil {
				return err
			}
			if !bytes.Equal(current.PublishedSnapshot, baseline.PublishedSnapshot) {
				return errors.New("published snapshot was rewritten")
			}
			if err = tx.Table("course_topic_scopes").Where("topic_id=?", topic.ID).Count(&count).Error; err != nil {
				return err
			}
			if count != 2 {
				return fmt.Errorf("shared legacy topic lost semester scopes: %d", count)
			}
			return nil
		}))
		must(t, owner.Exec(`DROP SCHEMA "`+schema+`" CASCADE`).Error)
	})

	t.Run("create_with_teachers_and_gradebook_is_atomic", func(t *testing.T) {
		setupClass, err := ac.SaveClass(ctx, tenant, ps["admin"], uuid.Nil, academic.ClassInput{AcademicYearID: &year.ID, Code: ptr("SETUP"), Name: ptr("Lớp cấu hình")}, false)
		must(t, err)
		input := map[string]any{
			"termId": term.ID, "primaryClassId": setupClass.ID, "subjectId": sub.ID,
			"sectionKey": "MAIN", "enrollmentMode": "CLASS_ROSTER", "displayNameOverride": "Toán nâng cao",
			"teachers":  []academic.CourseTeacherInput{{TeacherID: users["teacher1"].ID, Role: "PRIMARY_TEACHER"}},
			"gradebook": gradebook.Policy{ResultMode: "INTERNAL", AssessmentMode: "NUMERIC"},
		}
		counts := func() map[string]int64 {
			t.Helper()
			out := map[string]int64{}
			must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
				if _, err := identity.AuthorizeTx(tx, ps["admin"]); err != nil {
					return err
				}
				for _, table := range []string{"course_offerings", "course_teacher_assignments", "course_offering_audits", "gradebooks", "outbox_events"} {
					var n int64
					if err := tx.Table(table).Count(&n).Error; err != nil {
						return err
					}
					out[table] = n
				}
				return nil
			}))
			return out
		}
		before := counts()
		unchanged := func() {
			t.Helper()
			for table, n := range counts() {
				if n != before[table] {
					t.Fatalf("partial setup retained in %s: %d want %d", table, n, before[table])
				}
			}
		}
		for _, invalidTeachers := range [][]academic.CourseTeacherInput{
			{{TeacherID: users["teacher2"].ID, Role: "CO_TEACHER"}},
			{{TeacherID: users["teacher1"].ID, Role: "PRIMARY_TEACHER"}, {TeacherID: users["teacher2"].ID, Role: "CO_TEACHER"}},
			{{TeacherID: users["student1"].ID, Role: "PRIMARY_TEACHER"}},
			{{TeacherID: users["teacher1"].ID, Role: "PRIMARY_TEACHER"}, {TeacherID: users["teacher1"].ID, Role: "CO_TEACHER"}},
			{{TeacherID: users["teacher1"].ID, Role: "PRIMARY_TEACHER"}, {TeacherID: users["teacher2"].ID, Role: "PRIMARY_TEACHER"}},
		} {
			bad := make(map[string]any)
			for k, v := range input {
				bad[k] = v
			}
			bad["teachers"] = invalidTeachers
			request("POST", "/course-offerings", "admin", uuid.Nil, bad, 400, nil)
			unchanged()
		}
		input["gradebook"] = gradebook.Policy{ResultMode: "INTERNAL", AssessmentMode: "INVALID"}
		request("POST", "/course-offerings", "admin", uuid.Nil, input, 400, nil)
		unchanged()
		input["gradebook"] = gradebook.Policy{ResultMode: "INTERNAL", AssessmentMode: "NUMERIC"}
		input["gradebook"] = gradebook.Policy{ResultMode: "INVALID", AssessmentMode: "NUMERIC", Specialized: true}
		request("POST", "/course-offerings", "admin", uuid.Nil, input, 400, nil)
		unchanged()
		input["gradebook"] = gradebook.Policy{ResultMode: "INTERNAL", AssessmentMode: "NUMERIC"}
		gs.BeforeCommit = func(*gorm.DB, string) error { return errors.New("setup commit failure") }
		t.Cleanup(func() { gs.BeforeCommit = nil })
		request("POST", "/course-offerings", "admin", uuid.Nil, input, 500, nil)
		gs.BeforeCommit = nil
		unchanged()
		var created academic.CourseView
		request("POST", "/course-offerings", "admin", uuid.Nil, input, 201, &created)
		if created.DisplayName != "Toán nâng cao" || len(created.ActiveTeachers) != 1 || created.Status != "DRAFT" {
			t.Fatal(created)
		}
		var members struct {
			Teachers []academic.CourseTeacher `json:"teachers"`
		}
		request("GET", "/course-offerings/"+created.ID.String()+"/members", "admin", uuid.Nil, nil, 200, &members)
		if len(members.Teachers) != 1 {
			t.Fatal(members)
		}
		var view struct {
			Book *gradebook.Book `json:"book"`
		}
		request("GET", fmt.Sprintf("/gradebooks?classId=%s&subjectId=%s&termId=%s&courseOfferingId=%s", setupClass.ID, sub.ID, term.ID, created.ID), "admin", uuid.Nil, nil, 200, &view)
		if view.Book == nil || view.Book.CourseOfferingID == nil || *view.Book.CourseOfferingID != created.ID || view.Book.ResultMode != "DUAL" || view.Book.Specialized {
			t.Fatal(view.Book)
		}
		request("POST", "/course-offerings", "admin", uuid.Nil, input, 409, nil)
	})

	t.Run("configuration_is_atomic_and_preserves_assignment_history", func(t *testing.T) {
		setupClass := cl
		var c academic.CourseView
		request("POST", "/course-offerings", "admin", uuid.Nil, map[string]any{
			"termId": term.ID, "primaryClassId": setupClass.ID, "subjectId": sub.ID,
			"sectionKey": "EDIT_CONFIGURATION", "enrollmentMode": "CLASS_ROSTER", "displayNameOverride": "Tên cũ",
			"teachers":  []academic.CourseTeacherInput{{TeacherID: users["teacher1"].ID, Role: "PRIMARY_TEACHER"}},
			"gradebook": gradebook.Policy{ResultMode: "INTERNAL", AssessmentMode: "NUMERIC"},
		}, 201, &c)
		// Seed a historical co-teacher directly: new writes must no longer create it.
		must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
			return tx.Create(&academic.CourseTeacher{Record: academic.Record{ID: uuid.New(), CreatedAt: now, UpdatedAt: now}, CourseOfferingID: c.ID, TeacherID: users["teacher2"].ID, Role: "CO_TEACHER", EffectiveFrom: now, AssignedByID: ps["admin"].User.ID}).Error
		}))
		base := "/course-offerings/" + c.ID.String()
		endpoint := base + "/configuration"
		bookURL := fmt.Sprintf("/gradebooks?classId=%s&subjectId=%s&termId=%s&courseOfferingId=%s", setupClass.ID, sub.ID, term.ID, c.ID)
		var view struct {
			Book *gradebook.Book `json:"book"`
		}
		request("GET", bookURL, "admin", uuid.Nil, nil, 200, &view)
		beforeBook := *view.Book
		// Snapshot histories and audit/outbox counts to detect partial writes.
		snapshot := func() string {
			t.Helper()
			state := map[string]any{}
			must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
				if _, err := identity.AuthorizeTx(tx, ps["admin"]); err != nil {
					return err
				}
				for _, table := range []string{"course_offerings", "course_teacher_assignments", "course_enrollments", "gradebooks", "course_offering_audits", "outbox_events"} {
					var rows []map[string]any
					if err := tx.Table(table).Order("id").Find(&rows).Error; err != nil {
						return err
					}
					state[table] = rows
				}
				return nil
			}))
			data, err := json.Marshal(state)
			must(t, err)
			return string(data)
		}
		before := snapshot()
		unchanged := func() {
			t.Helper()
			if snapshot() != before {
				t.Fatal("failed configuration retained partial changes")
			}
		}
		request("POST", base+"/teachers", "admin", uuid.Nil, academic.CourseChange{TeacherID: users["teacher3"].ID, Role: "CO_TEACHER"}, 400, nil)
		unchanged()
		request("POST", base+"/primary-teacher", "admin", uuid.Nil, academic.CourseChange{TeacherID: users["teacher1"].ID}, 409, nil)
		unchanged()
		var loads []academic.TeacherLoad
		request("GET", "/teacher-loads?termId="+term.ID.String(), "admin", uuid.Nil, nil, 200, &loads)
		for _, load := range loads {
			if (load.TeacherID == users["teacher1"].ID || load.TeacherID == users["teacher2"].ID) && load.ReviewCourses < 1 {
				t.Fatal("legacy multi-teacher assignments must be flagged", load)
			}
		}
		badTeachers := map[string]any{"revision": c.Revision, "teachers": []academic.CourseTeacherInput{{TeacherID: users["teacher1"].ID, Role: "PRIMARY_TEACHER"}, {TeacherID: users["teacher2"].ID, Role: "CO_TEACHER"}}}
		request("PATCH", endpoint, "admin", uuid.Nil, badTeachers, 400, nil)
		unchanged()
		input := map[string]any{
			"revision": c.Revision, "displayNameOverride": "Tên mới", "status": "OPEN",
			"teachers":  []academic.CourseTeacherInput{{TeacherID: users["teacher2"].ID, Role: "PRIMARY_TEACHER"}},
			"gradebook": map[string]any{"resultMode": "INTERNAL", "assessmentMode": "COMMENT", "annualPeriods": 35, "specialized": false, "revision": beforeBook.Revision},
		}
		request("PATCH", endpoint, "teacher1", uuid.Nil, input, 403, nil)
		unchanged()
		input["gradebook"].(map[string]any)["assessmentMode"] = "INVALID"
		request("PATCH", endpoint, "admin", uuid.Nil, input, 400, nil)
		unchanged()
		input["gradebook"].(map[string]any)["assessmentMode"] = "COMMENT"
		input["gradebook"].(map[string]any)["revision"] = beforeBook.Revision + 1
		request("PATCH", endpoint, "admin", uuid.Nil, input, 409, nil)
		unchanged()
		input["gradebook"].(map[string]any)["revision"] = beforeBook.Revision
		gs.BeforeCommit = func(*gorm.DB, string) error { return errors.New("configuration commit failure") }
		request("PATCH", endpoint, "admin", uuid.Nil, input, 500, nil)
		gs.BeforeCommit = nil
		unchanged()
		input["status"] = "CLOSED"
		request("PATCH", endpoint, "admin", uuid.Nil, input, 409, nil)
		unchanged()
		input["status"] = "OPEN"
		input["teachers"] = []academic.CourseTeacherInput{}
		request("PATCH", endpoint, "admin", uuid.Nil, input, 409, nil)
		unchanged()
		input["teachers"] = []academic.CourseTeacherInput{{TeacherID: users["teacher2"].ID, Role: "PRIMARY_TEACHER"}}
		input["subjectId"] = sub.ID
		request("PATCH", endpoint, "admin", uuid.Nil, input, 400, nil)
		unchanged()
		delete(input, "subjectId")
		input["revision"] = c.Revision + 1
		request("PATCH", endpoint, "admin", uuid.Nil, input, 409, nil)
		unchanged()
		input["revision"] = c.Revision
		var updated academic.CourseView
		request("PATCH", endpoint, "admin", uuid.Nil, input, 200, &updated)
		if updated.Status != "OPEN" || updated.DisplayName != "Tên mới" || updated.Revision != c.Revision+1 || updated.ActiveStudentCount != 2 || len(updated.ActiveTeachers) != 1 {
			t.Fatal(updated)
		}
		var members struct {
			Teachers []academic.CourseTeacher `json:"teachers"`
		}
		request("GET", base+"/members", "admin", uuid.Nil, nil, 200, &members)
		ended := 0
		for _, teacher := range members.Teachers {
			if teacher.EffectiveTo != nil {
				ended++
			}
		}
		if len(members.Teachers) != 3 || ended != 2 {
			t.Fatal("teacher replacement lost history", members)
		}
		request("GET", bookURL, "admin", uuid.Nil, nil, 200, &view)
		if view.Book.ID != beforeBook.ID || view.Book.AssessmentMode != "COMMENT" || view.Book.Revision != beforeBook.Revision+1 {
			t.Fatal(view.Book)
		}
		before = snapshot()
		request("PATCH", endpoint, "admin", uuid.Nil, input, 409, nil)
		unchanged()
		request("PATCH", endpoint, "admin", uuid.Nil, map[string]any{"revision": updated.Revision, "teachers": []academic.CourseTeacherInput{}}, 409, nil)
		unchanged()
		request("PATCH", endpoint, "admin", uuid.Nil, map[string]any{"revision": updated.Revision, "displayNameOverride": "Không cho sửa tên"}, 409, nil)
		unchanged()
		request("PATCH", endpoint, "admin", uuid.Nil, map[string]any{"revision": updated.Revision, "status": "CLOSED"}, 200, &updated)
		request("PATCH", endpoint, "admin", uuid.Nil, map[string]any{"revision": updated.Revision, "status": "ARCHIVED"}, 200, &updated)
		request("PATCH", endpoint, "admin", uuid.Nil, map[string]any{"revision": updated.Revision, "teachers": []academic.CourseTeacherInput{}}, 409, nil)
	})

	t.Run("manual_students_save_with_configuration", func(t *testing.T) {
		c := create("EDIT_MANUAL", "MANUAL")
		endpoint := "/course-offerings/" + c.ID.String() + "/configuration"
		input := map[string]any{"revision": c.Revision, "teachers": []academic.CourseTeacherInput{{TeacherID: users["teacher1"].ID, Role: "PRIMARY_TEACHER"}}, "studentIds": []uuid.UUID{users["student1"].ID}, "status": "OPEN"}
		request("PATCH", endpoint, "admin", uuid.Nil, input, 400, nil)
		input["studentIds"] = []uuid.UUID{users["student2"].ID}
		var updated academic.CourseView
		request("PATCH", endpoint, "admin", uuid.Nil, input, 200, &updated)
		if updated.ActiveStudentCount != 1 || updated.Revision != c.Revision+1 {
			t.Fatal(updated)
		}
		request("PATCH", endpoint, "admin", uuid.Nil, map[string]any{"revision": updated.Revision, "studentIds": []uuid.UUID{}}, 200, &updated)
		if updated.ActiveStudentCount != 0 {
			t.Fatal(updated)
		}
		var members struct {
			Enrollments []academic.CourseEnrollment `json:"enrollments"`
		}
		request("GET", "/course-offerings/"+c.ID.String()+"/members", "admin", uuid.Nil, nil, 200, &members)
		if len(members.Enrollments) != 1 || members.Enrollments[0].Status != "WITHDRAWN" || members.Enrollments[0].WithdrawnAt == nil {
			t.Fatal(members)
		}
	})

	t.Run("material_library_resolves_each_term_and_group_and_assigns_atomically", func(t *testing.T) {
		backend, err := storage.NewS3(os.Getenv("ESTUDE_TEST_S3_URL"), os.Getenv("ESTUDE_TEST_S3_URL"), "g01-fixture", "us-east-1", "S3RVER", "S3RVER")
		must(t, err)
		cs.Storage = &storage.Service{Store: store, Backend: backend}
		pdf := []byte("%PDF-1.4\nworkspace library fixture\n%%EOF")
		var upload content.Upload
		request("POST", "/teacher/material-library/upload-url", "teacher1", uuid.Nil, content.UploadInput{FileName: "workspace.pdf", ContentType: "application/pdf", FileSize: int64(len(pdf))}, 201, &upload)
		req, err := http.NewRequestWithContext(ctx, "PUT", upload.UploadURL, bytes.NewReader(pdf))
		must(t, err)
		req.Header.Set("Content-Type", "application/pdf")
		res, err := http.DefaultClient.Do(req)
		must(t, err)
		res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("upload returned %d", res.StatusCode)
		}
		request("POST", "/teacher/materials/"+upload.Material.ID.String()+"/confirm", "teacher1", uuid.Nil, nil, 201, nil)

		one := create("LIBRARY_A", "CLASS_ROSTER")
		two := create("LIBRARY_B", "CLASS_ROSTER")
		var nextTerm academic.CourseView
		request("POST", "/course-offerings", "admin", uuid.Nil, academic.CourseInput{TermID: terms[1].ID, PrimaryClassID: cl.ID, SubjectID: sub.ID, SectionKey: "LIBRARY_NEXT", EnrollmentMode: "CLASS_ROSTER"}, 201, &nextTerm)
		for _, c := range []academic.CourseView{one, two, nextTerm} {
			request("POST", "/course-offerings/"+c.ID.String()+"/teachers", "admin", uuid.Nil, academic.CourseChange{TeacherID: users["teacher1"].ID, Role: "PRIMARY_TEACHER"}, 200, nil)
		}
		input := content.AssignInput{MaterialIDs: []uuid.UUID{upload.Material.ID}}
		for _, c := range []academic.CourseView{one, two, nextTerm} {
			id := c.ID
			input.Targets = append(input.Targets, content.Target{CourseOfferingID: &id, ClassID: cl.ID, SubjectID: sub.ID, TopicName: "Tài liệu học kỳ"})
		}
		var result content.AssignResult
		request("POST", "/teacher/material-library/assign", "teacher1", uuid.Nil, input, 201, &result)
		if result.AssignedCount != 3 || result.TopicCount != 3 {
			t.Fatal("did not assign to distinct workspaces", result)
		}
		request("POST", "/teacher/material-library/assign", "teacher1", uuid.Nil, input, 201, &result)
		if result.AssignedCount != 0 || result.SkippedCount != 3 {
			t.Fatal("duplicate assignments", result)
		}
		var library []content.LibraryMaterial
		request("GET", "/teacher/material-library", "teacher1", uuid.Nil, nil, 200, &library)
		if len(library) != 1 || len(library[0].Assignments) != 3 {
			t.Fatal("library lost assignments", library)
		}
		var all []content.TopicView
		path := "/teacher/assigned-classes/" + cl.ID.String() + "/topics"
		request("GET", path, "teacher1", uuid.Nil, nil, 200, &all)
		if len(all) != 3 {
			t.Fatal("unscoped listing lost topics", all)
		}
		var scoped []content.TopicView
		request("GET", path, "teacher1", one.ID, nil, 200, &scoped)
		if len(scoped) != 1 || scoped[0].CourseOfferingID == nil || *scoped[0].CourseOfferingID != one.ID {
			t.Fatal("topic selector crossed groups", scoped)
		}
		request("GET", "/teacher/materials/"+upload.Material.ID.String()+"/preview-url", "teacher1", uuid.Nil, nil, 200, nil)
		request("GET", "/teacher/material-library", "teacher2", uuid.Nil, nil, 200, &library)
		if len(library) != 0 {
			t.Fatal("library exposed another teacher's material", library)
		}
		// A later invalid target must roll back the earlier valid target too.
		bad := content.AssignInput{MaterialIDs: []uuid.UUID{upload.Material.ID}, Targets: []content.Target{
			{CourseOfferingID: &one.ID, ClassID: cl.ID, SubjectID: sub.ID, TopicName: "Phải rollback"},
			{CourseOfferingID: &two.ID, ClassID: cl.ID, SubjectID: sub.ID, TopicID: &scoped[0].ID},
		}}
		request("POST", "/teacher/material-library/assign", "teacher1", uuid.Nil, bad, 400, nil)
		request("GET", path, "teacher1", one.ID, nil, 200, &scoped)
		if len(scoped) != 1 {
			t.Fatal("partial assignment committed", scoped)
		}
		bad.Targets = []content.Target{{CourseOfferingID: &second.ID, ClassID: cl.ID, SubjectID: sub.ID, TopicName: "Forbidden group"}}
		request("POST", "/teacher/material-library/assign", "teacher1", uuid.Nil, bad, 404, nil)

		// Migrated topics can be shared across terms without a direct source ID.
		shared := content.Topic{Record: content.Record{ID: uuid.New(), CreatedAt: now, UpdatedAt: now}, State: content.State{Status: "DRAFT", Revision: 1}, ClassID: cl.ID, SubjectID: sub.ID, TeacherID: users["teacher1"].ID, Name: "Chủ đề dùng chung"}
		must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
			if err := tx.Create(&shared).Error; err != nil {
				return err
			}
			return tx.Exec("INSERT INTO course_topic_scopes(topic_id,course_offering_id) VALUES(?,?),(?,?)", shared.ID, one.ID, shared.ID, nextTerm.ID).Error
		}))
		sharedInput := content.AssignInput{MaterialIDs: []uuid.UUID{upload.Material.ID}, Targets: []content.Target{{CourseOfferingID: &one.ID, ClassID: cl.ID, SubjectID: sub.ID, TopicID: &shared.ID}}}
		request("POST", "/teacher/material-library/assign", "teacher1", uuid.Nil, sharedInput, 201, nil)
		request("GET", "/teacher/material-library", "teacher1", uuid.Nil, nil, 200, &library)
		if len(library) != 1 || len(library[0].Assignments) != 5 {
			t.Fatal("shared topic terms not resolved", library)
		}
		request("GET", path, "teacher1", uuid.Nil, nil, 200, &all)
		if len(all) != 4 {
			t.Fatal("shared topic duplicated or missing", all)
		}

		t.Run("learning_objectives_expose_only_published_workspace_pdfs_with_topic_names", func(t *testing.T) {
			options := []questionbank.Option{{ID: "a", Label: "A", Text: "1"}, {ID: "b", Label: "B", Text: "2"}}
			correct := []string{"a"}
			question, err := qs.Save(ctx, tenant, ps["teacher1"], uuid.Nil, questionbank.Input{SubjectID: &sub.ID, Content: ptr("Câu hỏi ôn theo tài liệu"), Type: ptr("SINGLE_CHOICE"), Difficulty: ptr("MEDIUM"), Options: &options, CorrectOptionIDs: &correct})
			must(t, err)
			var source exams.Exam
			request("POST", "/exams", "teacher1", one.ID, exams.Input{CourseOfferingID: &one.ID, ClassID: cl.ID, SubjectID: sub.ID, TermID: term.ID, Title: "Ôn theo tài liệu", Questions: []exams.ItemInput{{QuestionID: question.ID, Points: 10}}, Settings: exams.Settings{StartsAt: now.Add(time.Hour), EndsAt: now.Add(2 * time.Hour), DurationMinutes: 30, AttemptsAllowed: 1, ExamVersionCount: 1, AnswerReleasePolicy: "AFTER_EXAM_END"}}, 201, &source)
			endpoint := "/learning-plans/teacher/exams/" + source.ID.String() + "/objectives"
			materials := func() []learning.ObjectiveView {
				var views []learning.ObjectiveView
				// No course header: the exam must bind its own workspace.
				request("GET", endpoint, "teacher1", uuid.Nil, nil, 200, &views)
				out := []learning.ObjectiveView{}
				for _, view := range views {
					if view.Granularity == "MATERIAL" {
						out = append(out, view)
					}
				}
				return out
			}
			if views := materials(); len(views) != 0 {
				t.Fatal("draft content exposed", views)
			}
			must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
				// Deliberately publish all four topics, including parallel/next-term
				// workspaces. Only the two eligible names may reach this exam.
				ids := map[string][]uuid.UUID{}
				for _, topic := range all {
					ids["class_topics"] = append(ids["class_topics"], topic.ID)
					for _, lesson := range topic.Lessons {
						ids["lessons"] = append(ids["lessons"], lesson.ID)
						for _, resource := range lesson.Resources {
							ids["lesson_resources"] = append(ids["lesson_resources"], resource.ID)
						}
					}
				}
				for table, keys := range ids {
					if err := tx.Table(table).Where("id IN ?", keys).Updates(map[string]any{"status": "PUBLISHED", "published_at": gorm.Expr("coalesce(published_at, ?)", now)}).Error; err != nil {
						return err
					}
				}
				stale := learning.Objective{ID: uuid.New(), ClassID: cl.ID, SubjectID: sub.ID, Key: "material:" + uuid.NewString(), Title: "PDF riêng tư cũ.pdf", Granularity: "MATERIAL", Version: 1}
				return tx.Create(&stale).Error
			}))
			views := materials()
			if len(views) != 1 || views[0].MaterialID == nil || *views[0].MaterialID != upload.Material.ID || views[0].Title != "workspace.pdf" || strings.Join(views[0].TopicNames, "|") != "Chủ đề dùng chung|Tài liệu học kỳ" {
				t.Fatalf("missing material identity/topic labels or duplicate PDFs: %+v", views)
			}
			// Give another workspace a distinct name. It must not leak through
			// the material shared by the class and subject.
			must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
				return tx.Model(&content.Topic{}).Where("course_offering_id=?", two.ID).Update("name", "Chủ đề nhóm khác").Error
			}))
			if views := materials(); len(views) != 1 || strings.Contains(strings.Join(views[0].TopicNames, "|"), "nhóm khác") {
				t.Fatal("topic labels crossed workspaces", views)
			}
			must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
				return tx.Model(&content.Resource{}).Where("material_id=?", upload.Material.ID).Update("status", "DRAFT").Error
			}))
			if views := materials(); len(views) != 0 {
				t.Fatal("cached objective exposed a withdrawn PDF", views)
			}
			request("GET", endpoint, "teacher2", uuid.Nil, nil, 404, nil)
			request("GET", endpoint, "student1", uuid.Nil, nil, 403, nil)
		})
	})

	t.Run("topic_plans_prepare_individual_practice_and_recover_old_drafts", func(t *testing.T) {
		_, err := ac.ClassMember(ctx, tenant, ps["admin"], cl.ID, users["student1"].ID, false, false)
		must(t, err)
		course := create("PLAN_PRACTICE", "MANUAL")
		base := "/course-offerings/" + course.ID.String()
		request("POST", base+"/teachers", "admin", uuid.Nil, academic.CourseChange{TeacherID: users["teacher1"].ID, Role: "PRIMARY_TEACHER"}, 200, nil)
		for _, name := range []string{"student1", "student2"} {
			request("POST", base+"/students", "admin", uuid.Nil, academic.CourseChange{StudentID: users[name].ID}, 200, nil)
		}
		request("POST", base+"/open", "admin", uuid.Nil, map[string]any{}, 200, nil)
		must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
			var material content.Material
			if err := tx.Where("teacher_id=? AND original_name='workspace.pdf'", users["teacher1"].ID).Take(&material).Error; err != nil {
				return err
			}
			published := content.State{Status: "PUBLISHED", PublishedAt: &now, Revision: 1}
			pdfTopic := content.Topic{Record: content.Record{ID: uuid.New(), CreatedAt: now, UpdatedAt: now}, State: published, CourseOfferingID: &course.ID, ClassID: cl.ID, SubjectID: sub.ID, TeacherID: users["teacher1"].ID, Name: "PDF cho lộ trình"}
			if err := tx.Create(&pdfTopic).Error; err != nil {
				return err
			}
			lesson := content.Lesson{Record: content.Record{ID: uuid.New(), CreatedAt: now, UpdatedAt: now}, State: published, TopicID: pdfTopic.ID, Title: "Tài liệu ôn tập", CreatedBy: users["teacher1"].ID, RequirementRevision: 1}
			if err := tx.Create(&lesson).Error; err != nil {
				return err
			}
			resource := content.Resource{Record: content.Record{ID: uuid.New(), CreatedAt: now, UpdatedAt: now}, State: published, LessonID: lesson.ID, MaterialID: &material.ID, Title: "Tài liệu ôn tập", Type: "PDF", CreatedBy: users["teacher1"].ID}
			return tx.Create(&resource).Error
		}))
		topic := content.CatalogTopic{Record: content.Record{ID: uuid.New(), CreatedAt: now, UpdatedAt: now}, SubjectID: sub.ID, Name: "Chủ đề chuẩn bị bài luyện", IsActive: true}
		must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error { return tx.Create(&topic).Error }))
		options := []questionbank.Option{{ID: "a", Label: "A", Text: "1"}, {ID: "b", Label: "B", Text: "2"}}
		correct := []string{"a"}
		questions := []exams.ItemInput{}
		for i := 0; i < 2; i++ {
			q, err := qs.Save(ctx, tenant, ps["teacher1"], uuid.Nil, questionbank.Input{SubjectID: &sub.ID, TopicID: json.RawMessage(fmt.Sprintf("%q", topic.ID.String())), Content: ptr(fmt.Sprintf("Câu luyện nguồn %d", i+1)), Type: ptr("SINGLE_CHOICE"), Difficulty: ptr("MEDIUM"), Options: &options, CorrectOptionIDs: &correct})
			must(t, err)
			questions = append(questions, exams.ItemInput{QuestionID: q.ID, Points: 5, Order: i})
		}
		var source exams.Exam
		request("POST", "/exams", "teacher1", course.ID, exams.Input{CourseOfferingID: &course.ID, ClassID: cl.ID, SubjectID: sub.ID, TermID: term.ID, Title: "Bài nguồn lộ trình", Questions: questions, Settings: exams.Settings{StartsAt: now.Add(-time.Minute), EndsAt: now.Add(time.Hour), DurationMinutes: 30, AttemptsAllowed: 1, ExamVersionCount: 1, AnswerReleasePolicy: "AFTER_EXAM_END"}}, 201, &source)
		request("POST", "/exams/"+source.ID.String()+"/publish", "teacher1", course.ID, map[string]any{}, 201, &source)
		for i, name := range []string{"student1", "student2"} {
			var attempt struct{ ID uuid.UUID }
			request("POST", "/exams/"+source.ID.String()+"/attempts", name, uuid.Nil, map[string]any{}, 201, &attempt)
			answers := []exams.Answer{}
			for j, q := range questions {
				option := "a"
				if i == j {
					option = "b"
				}
				answers = append(answers, exams.Answer{QuestionID: q.QuestionID, SelectedOptionIDs: []string{option}})
			}
			request("POST", "/exam-attempts/"+attempt.ID.String()+"/submit", name, uuid.Nil, map[string]any{"answers": answers}, 201, nil)
		}
		var objectives []learning.ObjectiveView
		endpoint := "/learning-plans/teacher/exams/" + source.ID.String()
		request("GET", endpoint+"/objectives", "teacher1", uuid.Nil, nil, 200, &objectives)
		var objective uuid.UUID
		for _, o := range objectives {
			if o.TopicID != nil && *o.TopicID == topic.ID {
				objective = o.ID
			}
		}
		if objective == uuid.Nil {
			t.Fatal("topic objective missing")
		}
		// Suggesting prepares the first student's practice before any draft exists.
		request("POST", endpoint+"/suggestions", "teacher1", uuid.Nil, map[string]any{"studentId": users["student1"].ID, "objectiveId": objective}, 201, nil)
		var drafts struct {
			CohortID uuid.UUID
			Plans    []learning.Plan
		}
		request("POST", endpoint, "teacher1", uuid.Nil, learning.PlanDraft{StudentIDs: []uuid.UUID{users["student1"].ID, users["student2"].ID}, ObjectiveID: objective, Title: "Ôn lại chủ đề", SuccessCriteria: "Hoàn thành bài luyện và đánh giá lại", TargetAccuracyPercent: ptr(70), Tasks: []learning.TaskDraft{{Kind: "PRACTICE", Title: "Ôn câu đã sai"}}}, 201, &drafts)
		if len(drafts.Plans) != 2 {
			t.Fatal(drafts)
		}
		var delivery struct {
			Published []uuid.UUID
			Failed    []any
		}
		publish := "/learning-plans/teacher/cohorts/" + drafts.CohortID.String() + "/publish"
		// The second draft represents a pre-fix plan with no analysis or set.
		request("POST", publish, "teacher1", uuid.Nil, map[string]any{}, 201, &delivery)
		if len(delivery.Published) != 2 || len(delivery.Failed) != 0 {
			t.Fatal(delivery)
		}
		must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
			var sets []learning.PracticeSet
			if err := tx.Table("study_practice_sets").Where("analysis_id IN (SELECT id FROM study_analyses WHERE exam_id=?)", source.ID).Find(&sets).Error; err != nil {
				return err
			}
			if len(sets) != 2 || sets[0].ID == sets[1].ID {
				t.Fatalf("practice sets not individual: %+v", sets)
			}
			for _, set := range sets {
				expected := questions[0].QuestionID
				if set.StudentID == users["student2"].ID {
					expected = questions[1].QuestionID
				}
				if len(set.Questions) != 1 || set.Questions[0].QuestionID != expected || set.Questions[0].ObjectiveID != objective || set.Questions[0].SourceType != "EXAM_MISTAKE" {
					t.Fatalf("practice leaked another student's mistakes: %+v", set)
				}
			}
			return nil
		}))
		// Retrying is idempotent; no extra plans, tasks or attempts are created.
		request("POST", publish, "teacher1", uuid.Nil, map[string]any{}, 201, &delivery)
		if len(delivery.Published) != 2 || len(delivery.Failed) != 0 {
			t.Fatal(delivery)
		}
		must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
			var count int64
			if err := tx.Model(&learning.Plan{}).Where("cohort_id=?", drafts.CohortID).Count(&count).Error; err != nil {
				return err
			}
			if count != 2 {
				t.Fatal("retry created extra plans", count)
			}
			return nil
		}))
		request("POST", endpoint+"/suggestions", "teacher2", uuid.Nil, map[string]any{"studentId": users["student1"].ID, "objectiveId": objective}, 404, nil)
		request("POST", endpoint+"/suggestions", "teacher1", uuid.Nil, map[string]any{"studentId": users["student3"].ID, "objectiveId": objective}, 404, nil)
	})

}
