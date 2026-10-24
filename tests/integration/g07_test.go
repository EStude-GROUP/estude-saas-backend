package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/exams"
	"github.com/EStude-IUH/estude-backend/internal/modules/gradebook"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/modules/questionbank"
	"github.com/EStude-IUH/estude-backend/internal/platform/config"
	"github.com/EStude-IUH/estude-backend/internal/platform/database"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/security"
	"github.com/EStude-IUH/estude-backend/internal/platform/storage"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/EStude-IUH/estude-backend/internal/transport/httpapi"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"gorm.io/gorm"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestG07Exams(t *testing.T) {
	dsn := os.Getenv("ESTUDE_TEST_OWNER_URL")
	if dsn == "" {
		t.Skip("run scripts/test-g07.sh")
	}
	u, e := url.Parse(dsn)
	if e != nil || u.Path != "/estude_saas_test" || os.Getenv("ESTUDE_INTEGRATION_ISOLATED") != "1" {
		t.Fatal("refusing non-isolated exam test")
	}
	ctx := context.Background()
	owner, e := database.Open(dsn)
	must(t, e)
	defer database.Close(owner)
	must(t, tenancy.MigrateControl(ctx, owner))
	a := provision(t, owner, "g07-a-"+uuid.NewString()[:8], "G07 A")
	b := provision(t, owner, "g07-b-"+uuid.NewString()[:8], "G07 B")
	u.User = url.UserPassword("estude_api", "local_api_password")
	db, e := database.Open(u.String())
	must(t, e)
	defer database.Close(db)
	store := tenancy.NewStore(db)
	cache, _, e := jobs.Redis(os.Getenv("ESTUDE_TEST_REDIS_URL"))
	must(t, e)
	defer cache.Close()
	cfg := config.Config{Environment: "development", JWTSecret: strings.Repeat("g07-jwt-", 5), JWTIssuer: "g07", JWTAudience: "school", AccessTTL: time.Hour, SessionTTL: time.Hour}
	auth := &identity.Service{Store: store, Config: cfg, Tokens: security.Tokens{Config: cfg}}
	users := map[string]identity.User{}
	ps := map[string]identity.Principal{}
	tokens := map[string]string{}
	must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
		for name, role := range map[string]string{"teacher": "TEACHER", "other": "TEACHER", "student": "STUDENT", "late": "STUDENT", "parent": "PARENT"} {
			v, e := identity.CreateUser(tx, name, name, password, role)
			if e != nil {
				return e
			}
			if e = tx.Model(&v).Update("must_change_password", false).Error; e != nil {
				return e
			}
			users[name] = v
		}
		return nil
	}))
	for _, name := range []string{"admin", "teacher", "other", "student", "late", "parent"} {
		role := "admin"
		if name != "admin" {
			role = strings.ToLower(users[name].Role)
		}
		l, e := auth.Login(ctx, a, role, name, password, "g07", "127.0.0.1")
		must(t, e)
		tokens[name] = l.AccessToken
		ps[name], e = auth.Authenticate(ctx, a, l.AccessToken)
		must(t, e)
	}
	ac := &academic.Service{Store: store}
	now := time.Now().UTC().Truncate(time.Microsecond)
	start := now.AddDate(0, 0, -10)
	end := start.AddDate(1, 0, 0)
	mid := start.AddDate(0, 6, 0)
	format := func(v time.Time) string { return v.Format("2006-01-02") }
	year, e := ac.SaveYear(ctx, a, ps["admin"], uuid.Nil, academic.YearInput{Name: g03ptr("G07 Year"), StartsAt: g03ptr(format(start)), EndsAt: g03ptr(format(end)), Status: g03ptr("ACTIVE"), Terms: []academic.Dates{{StartsAt: format(start), EndsAt: format(mid)}, {StartsAt: format(mid.AddDate(0, 0, 1)), EndsAt: format(end)}}}, false)
	must(t, e)
	sub, e := ac.SaveSubject(ctx, a, ps["admin"], uuid.Nil, academic.SubjectInput{Code: g03ptr("G07-MATH"), Name: g03ptr("Mathematics"), VietnameseName: g03ptr("Toán học")}, false)
	must(t, e)
	cl, e := ac.SaveClass(ctx, a, ps["admin"], uuid.Nil, academic.ClassInput{AcademicYearID: &year.ID, Code: g03ptr("G07-10A1"), Name: g03ptr("Lớp G07")}, false)
	must(t, e)
	_, e = ac.ClassMember(ctx, a, ps["admin"], cl.ID, users["student"].ID, false, false)
	must(t, e)
	assignment, e := ac.SaveAssignment(ctx, a, ps["admin"], uuid.Nil, academic.AssignmentInput{ClassID: &cl.ID, SubjectID: &sub.ID, TeacherID: g03ptr(users["teacher"].ID)}, false)
	must(t, e)
	_ = assignment
	var term academic.Term
	must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
		return tx.Where("academic_year_id=? AND display_order=1", year.ID).Take(&term).Error
	}))
	term, e = ac.SaveTerm(ctx, a, ps["admin"], term.ID, academic.TermInput{Status: g03ptr("ACTIVE")}, false)
	must(t, e)
	backend, e := storage.NewS3(os.Getenv("ESTUDE_TEST_S3_URL"), os.Getenv("ESTUDE_TEST_S3_URL"), "g01-fixture", "us-east-1", "S3RVER", "S3RVER")
	must(t, e)
	files := &storage.Service{Store: store, Backend: backend}
	qb := &questionbank.Service{Store: store, Storage: files}
	options := []questionbank.Option{{ID: "a", Label: "A", Text: "1"}, {ID: "b", Label: "B", Text: "2"}}
	correct := []string{"a"}
	bank, e := qb.Save(ctx, a, ps["teacher"], uuid.Nil, questionbank.Input{SubjectID: &sub.ID, Content: g03ptr("Đạo hàm của x?"), Type: g03ptr("SINGLE_CHOICE"), Difficulty: g03ptr("MEDIUM"), Options: &options, CorrectOptionIDs: &correct})
	must(t, e)
	var clock atomic.Int64
	now = time.Now().UTC().Truncate(time.Microsecond)
	clock.Store(now.UnixMicro())
	svc := &exams.Service{Store: store, Storage: files, Now: func() time.Time { return time.UnixMicro(clock.Load()).UTC() }}
	router := (&httpapi.Server{Config: cfg, DB: db, Redis: cache, Tenants: store, Identity: auth, Storage: files, Academic: ac, Exams: svc}).Router()
	var seq atomic.Int64
	request := func(method, path, actor string, body any, tenant tenancy.Tenant) *httptest.ResponseRecorder {
		var r io.Reader
		if body != nil {
			data, e := json.Marshal(body)
			must(t, e)
			r = bytes.NewReader(data)
		}
		req := httptest.NewRequest(method, "http://school.localhost/api/v1"+path, r)
		role := "admin"
		if actor != "admin" && actor != "" {
			role = strings.ToLower(users[actor].Role)
		}
		req.Host = role + "-" + tenant.Slug + ".localhost"
		req.RemoteAddr = fmt.Sprintf("192.0.2.%d:3210", seq.Add(1)%250+1)
		req.Header.Set("Content-Type", "application/json")
		if actor != "" {
			req.Header.Set("Authorization", "Bearer "+tokens[actor])
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	call := func(tb *testing.T, method, path, actor string, body any, status int, target any) *httptest.ResponseRecorder {
		tb.Helper()
		w := request(method, path, actor, body, a)
		if w.Code != status {
			tb.Fatalf("%s %s: %d want %d: %s", method, path, w.Code, status, w.Body)
		}
		if target != nil {
			var env struct{ Data json.RawMessage }
			must(tb, json.Unmarshal(w.Body.Bytes(), &env))
			must(tb, json.Unmarshal(env.Data, target))
		}
		return w
	}
	input := func(title string) exams.Input {
		return exams.Input{Title: title, SubjectID: sub.ID, ClassID: cl.ID, TermID: term.ID, Questions: []exams.ItemInput{{QuestionID: bank.ID, Points: 10, Order: 0}}, Settings: exams.Settings{StartsAt: now.Add(-time.Minute), EndsAt: now.Add(time.Hour), DurationMinutes: 30, AttemptsAllowed: 2, ExamVersionCount: 2, ShowScoreImmediately: true, AnswerReleasePolicy: "NEVER"}}
	}
	var exam exams.Exam
	t.Run("g071_defaults_draft_scope_and_server_taxonomy", func(t *testing.T) {
		call(t, "GET", "/teacher-settings/exam-defaults", "teacher", nil, 200, nil)
		call(t, "PUT", "/teacher-settings/exam-defaults", "teacher", exams.Defaults{DurationMinutes: 60, AttemptsAllowed: 3, AvailabilityDays: 10}, 200, nil)
		call(t, "PUT", "/teacher-settings/exam-defaults", "teacher", exams.Defaults{DurationMinutes: 0, AttemptsAllowed: 1, AvailabilityDays: 7}, 400, nil)
		call(t, "POST", "/exams", "other", input("Không có phân công"), 404, nil)
		if _, err := svc.Save(ctx, a, ps["teacher"], uuid.Nil, input("Fixture source")); err != nil {
			t.Fatalf("direct create: %+v", err)
		}
		call(t, "POST", "/exams", "teacher", input("Đề G07"), 201, &exam)
		if exam.SubjectName != "Toán học" || exam.ClassName != "Lớp G07" || exam.TotalPoints != 10 {
			t.Fatal(exam)
		}
		call(t, "GET", "/exams/"+exam.ID.String(), "other", nil, 404, nil)
		call(t, "GET", "/exams", "student", nil, 200, nil)
		if w := request("GET", "/exams", "teacher", nil, b); w.Code != 401 {
			t.Fatal("cross tenant", w.Code)
		}
	})
	t.Run("g071_publish_freezes_recipients_questions_and_grade_source", func(t *testing.T) {
		call(t, "POST", "/exams/"+exam.ID.String()+"/publish", "teacher", nil, 201, &exam)
		call(t, "POST", "/exams/"+exam.ID.String()+"/publish", "teacher", nil, 201, nil)
		_, e := qb.Save(ctx, a, ps["teacher"], bank.ID, questionbank.Input{Content: g03ptr("Câu gốc đã sửa")})
		must(t, e)
		must(t, qb.Delete(ctx, a, ps["teacher"], bank.ID))
		w := call(t, "GET", "/exams/"+exam.ID.String(), "teacher", nil, 200, nil)
		if !bytes.Contains(w.Body.Bytes(), []byte("Đạo hàm của x?")) {
			t.Fatal("exam depended on live bank")
		}
		w = call(t, "GET", "/exams/"+exam.ID.String(), "student", nil, 200, nil)
		for _, secret := range []string{"correctOptionIds", "explanation", "imageRef", "accessCodeHash", "Đạo hàm của x?"} {
			if bytes.Contains(w.Body.Bytes(), []byte(secret)) {
				t.Fatal("student exam leak", secret)
			}
		}
		_, e = ac.ClassMember(ctx, a, ps["admin"], cl.ID, users["late"].ID, false, false)
		must(t, e)
		call(t, "GET", "/exams/"+exam.ID.String(), "late", nil, 404, nil)
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			var n int64
			if e := tx.Table("grade_items").Where("source_type='EXAM' AND source_id=? AND status='PENDING_GRADEBOOK_CONFIGURATION'", exam.ID).Count(&n).Error; e != nil {
				return e
			}
			if n != 1 {
				t.Fatal("grade source", n)
			}
			return nil
		}))
	})
	var active exams.Attempt
	t.Run("g072_concurrent_start_resume_and_stable_student_presentation", func(t *testing.T) {
		var wg sync.WaitGroup
		responses := make(chan *httptest.ResponseRecorder, 2)
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				responses <- request("POST", "/exams/"+exam.ID.String()+"/attempts", "student", map[string]any{}, a)
			}()
		}
		wg.Wait()
		close(responses)
		for w := range responses {
			if w.Code != 201 {
				t.Fatalf("start: %d %s", w.Code, w.Body)
			}
			var env struct{ Data exams.Attempt }
			must(t, json.Unmarshal(w.Body.Bytes(), &env))
			if active.ID != uuid.Nil && active.ID != env.Data.ID {
				t.Fatal("two active attempts")
			}
			active = env.Data
		}
		w := call(t, "GET", "/exam-attempts/"+active.ID.String(), "student", nil, 200, nil)
		for _, secret := range []string{"correctOptionIds", "explanation", "imageRef", "questionSnapshot", "accessCodeHash", "manualGrades"} {
			if bytes.Contains(w.Body.Bytes(), []byte(secret)) {
				t.Fatal("attempt leak", secret)
			}
		}
		call(t, "GET", "/exam-attempts/"+active.ID.String(), "late", nil, 404, nil)
	})
	t.Run("g072_autosave_sequences_ignore_stale_and_reject_forged_answers", func(t *testing.T) {
		call(t, "PATCH", "/exam-attempts/"+active.ID.String()+"/answer", "student", exams.Answer{QuestionID: bank.ID, SelectedOptionIDs: []string{"b"}, ClientSequence: g03ptr(int64(2))}, 200, &active)
		call(t, "PATCH", "/exam-attempts/"+active.ID.String()+"/answer", "student", exams.Answer{QuestionID: bank.ID, SelectedOptionIDs: []string{"a"}, ClientSequence: g03ptr(int64(1))}, 200, &active)
		if len(active.Answers) != 1 || active.Answers[0].SelectedOptionIDs[0] != "b" {
			t.Fatal("stale save won")
		}
		call(t, "PATCH", "/exam-attempts/"+active.ID.String()+"/answer", "student", exams.Answer{QuestionID: bank.ID, SelectedOptionIDs: []string{"forged"}}, 400, nil)
		call(t, "PATCH", "/exam-attempts/"+active.ID.String()+"/answer", "student", map[string]any{"questionId": bank.ID, "selectedOptionIds": []string{"a"}, "flagged": false, "score": 10}, 400, nil)
	})
	t.Run("g072_deadline_rejects_late_payload_and_timer_submit_race_is_atomic", func(t *testing.T) {
		clock.Store(active.ExpiresAt.UnixMicro())
		var wg sync.WaitGroup
		errs := make(chan error, 2)
		wg.Add(2)
		go func() { defer wg.Done(); _, e := svc.Expire(ctx, a, active.ID); errs <- e }()
		go func() {
			defer wg.Done()
			_, e := svc.Submit(ctx, a, ps["student"], active.ID, []exams.Answer{{QuestionID: bank.ID, SelectedOptionIDs: []string{"a"}}})
			errs <- e
		}()
		wg.Wait()
		close(errs)
		for e := range errs {
			must(t, e)
		}
		call(t, "GET", "/exam-attempts/"+active.ID.String(), "teacher", nil, 200, &active)
		if active.Score == nil || *active.Score != 0 || active.Status != "SUBMITTED" || active.SubmittedAt == nil || !active.SubmittedAt.Equal(active.ExpiresAt) {
			t.Fatal(active)
		}
		call(t, "POST", "/exam-attempts/"+active.ID.String()+"/submit", "student", map[string]any{"answers": []exams.Answer{{QuestionID: bank.ID, SelectedOptionIDs: []string{"a"}}}}, 201, nil)
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			var n int64
			if e := tx.Table("exam_audits").Where("attempt_id=? AND action='ATTEMPT_SUBMITTED'", active.ID).Count(&n).Error; e != nil {
				return e
			}
			if n != 1 {
				t.Fatal("double submit audit", n)
			}
			return nil
		}))
	})

	newBank := func(tb *testing.T, kind string) questionbank.Question {
		tb.Helper()
		keys := correct
		if kind == "ESSAY" {
			keys = []string{}
		}
		q, e := qb.Save(ctx, a, ps["teacher"], uuid.Nil, questionbank.Input{SubjectID: &sub.ID, Content: g03ptr("Câu mới " + kind), Type: &kind, Difficulty: g03ptr("MEDIUM"), Options: &options, CorrectOptionIDs: &keys})
		must(tb, e)
		return q
	}
	freshInput := func(tb *testing.T, title string, items []exams.ItemInput) exams.Input {
		in := input(title)
		in.Questions = items
		at := time.UnixMicro(clock.Load()).UTC()
		in.Settings.StartsAt = at.Add(-time.Minute)
		in.Settings.EndsAt = at.Add(2 * time.Hour)
		return in
	}
	t.Run("g073_highest_finalized_zero_is_published_and_new_draft_is_private", func(t *testing.T) {
		call(t, "POST", "/exams/"+exam.ID.String()+"/results/publish", "teacher", nil, 201, nil)
		call(t, "GET", "/exam-attempts/"+active.ID.String(), "student", nil, 200, &active)
		if active.Score == nil || *active.Score != 0 {
			t.Fatal("zero became missing")
		}
		var second exams.Attempt
		call(t, "POST", "/exams/"+exam.ID.String()+"/attempts", "student", map[string]any{}, 201, &second)
		call(t, "POST", "/exam-attempts/"+second.ID.String()+"/submit", "student", map[string]any{"answers": []exams.Answer{{QuestionID: bank.ID, SelectedOptionIDs: []string{"a"}}}}, 201, &second)
		if second.Score == nil || *second.Score != 10 {
			t.Fatal(second)
		}
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			var g gradebook.Grade
			if e := tx.Joins("JOIN grade_items i ON i.id=student_grades.grade_item_id").Where("i.source_id=? AND student_grades.student_id=?", exam.ID, users["student"].ID).Take(&g).Error; e != nil {
				return e
			}
			if g.PublishedRawScore == nil || *g.PublishedRawScore != 0 || g.RawScore == nil || *g.RawScore != 10 || g.PublicationStatus != "DRAFT" {
				t.Fatal(g)
			}
			return nil
		}))
		call(t, "POST", "/exams/"+exam.ID.String()+"/results/publish", "teacher", nil, 201, nil)
		call(t, "POST", "/exams/"+exam.ID.String()+"/attempts", "student", map[string]any{}, 400, nil)
	})
	var mixed exams.Exam
	var essayBank questionbank.Question
	var mixedAttempt exams.Attempt
	t.Run("g073_mixed_objective_essay_partial_finalize_and_publication", func(t *testing.T) {
		objective := newBank(t, "SINGLE_CHOICE")
		essayBank = newBank(t, "ESSAY")
		in := freshInput(t, "Đề tự luận", []exams.ItemInput{{QuestionID: objective.ID, Points: 5, Order: 0}, {QuestionID: essayBank.ID, Points: 5, Order: 1}})
		in.Settings.AnswerReleasePolicy = "AFTER_RESULT_PUBLISHED"
		call(t, "POST", "/exams", "teacher", in, 201, &mixed)
		call(t, "POST", "/exams/"+mixed.ID.String()+"/publish", "teacher", nil, 201, &mixed)
		call(t, "POST", "/exams/"+mixed.ID.String()+"/attempts", "student", map[string]any{}, 201, &mixedAttempt)
		call(t, "POST", "/exam-attempts/"+mixedAttempt.ID.String()+"/submit", "student", map[string]any{"answers": []exams.Answer{{QuestionID: objective.ID, SelectedOptionIDs: []string{"a"}}, {QuestionID: essayBank.ID, SelectedOptionIDs: []string{}, EssayText: "Lời giải tự luận"}}}, 201, &mixedAttempt)
		if mixedAttempt.Score != nil || mixedAttempt.GradingStatus != "PARTIAL" {
			t.Fatal("partial leaked", mixedAttempt)
		}
		call(t, "POST", "/exam-attempts/"+mixedAttempt.ID.String()+"/finalize", "teacher", map[string]any{"reason": "Kiểm tra hoàn tất"}, 400, nil)
		call(t, "PATCH", "/exam-attempts/"+mixedAttempt.ID.String()+"/essay-grades/"+essayBank.ID.String(), "teacher", exams.GradeInput{Score: g03ptr(3.0), Feedback: "Nhận xét cũ", Reason: "Đã kiểm tra"}, 200, nil)
		call(t, "POST", "/exam-attempts/"+mixedAttempt.ID.String()+"/finalize", "teacher", map[string]any{"reason": "Đã chấm đủ"}, 201, nil)
		w := call(t, "GET", "/exam-attempts/"+mixedAttempt.ID.String(), "student", nil, 200, &mixedAttempt)
		if mixedAttempt.Score != nil || bytes.Contains(w.Body.Bytes(), []byte("Nhận xét cũ")) {
			t.Fatal("draft leaked")
		}
		call(t, "POST", "/exams/"+mixed.ID.String()+"/results/publish", "teacher", nil, 201, nil)
		call(t, "GET", "/exam-attempts/"+mixedAttempt.ID.String(), "student", nil, 200, &mixedAttempt)
		if mixedAttempt.Score == nil || *mixedAttempt.Score != 8 {
			t.Fatal(mixedAttempt)
		}
	})
	t.Run("g073_regrading_keeps_returned_score_feedback_until_republish", func(t *testing.T) {
		call(t, "PATCH", "/exam-attempts/"+mixedAttempt.ID.String()+"/essay-grades/"+essayBank.ID.String(), "teacher", exams.GradeInput{Score: g03ptr(4.0), Feedback: "Nhận xét nháp mới", Reason: "Chấm lại theo rubric"}, 200, nil)
		w := call(t, "GET", "/exam-attempts/"+mixedAttempt.ID.String(), "student", nil, 200, &mixedAttempt)
		if mixedAttempt.Score == nil || *mixedAttempt.Score != 8 || bytes.Contains(w.Body.Bytes(), []byte("Nhận xét nháp mới")) {
			t.Fatal("draft replaced public result")
		}
		call(t, "POST", "/exam-attempts/"+mixedAttempt.ID.String()+"/finalize", "teacher", map[string]any{"reason": "Đã kiểm tra lại"}, 201, nil)
		call(t, "POST", "/exams/"+mixed.ID.String()+"/results/publish", "teacher", nil, 201, nil)
		call(t, "GET", "/exam-attempts/"+mixedAttempt.ID.String(), "student", nil, 200, &mixedAttempt)
		if mixedAttempt.Score == nil || *mixedAttempt.Score != 9 {
			t.Fatal(mixedAttempt)
		}
	})
	t.Run("g073_deterministic_report_excludes_partial_from_averages", func(t *testing.T) {
		var report struct {
			Summary struct {
				AverageScore          *float64
				FinalizedStudentCount int
				EnrolledStudentCount  int
			}
			Students            []any
			QuestionPerformance []any
		}
		call(t, "GET", "/exams/"+mixed.ID.String()+"/class-report", "teacher", nil, 200, &report)
		if report.Summary.AverageScore == nil || *report.Summary.AverageScore != 9 || report.Summary.FinalizedStudentCount != 1 || len(report.QuestionPerformance) != 2 {
			t.Fatal(report)
		}
		call(t, "GET", "/exams/"+mixed.ID.String()+"/submissions", "teacher", nil, 200, nil)
		call(t, "GET", "/exams/"+mixed.ID.String()+"/class-report", "student", nil, 403, nil)
	})
	t.Run("g073_transaction_failure_rolls_back_attempt_source_audit_and_publication", func(t *testing.T) {
		q := newBank(t, "SINGLE_CHOICE")
		in := freshInput(t, "Rollback", []exams.ItemInput{{QuestionID: q.ID, Points: 10, Order: 0}})
		var v exams.Exam
		var a1 exams.Attempt
		call(t, "POST", "/exams", "teacher", in, 201, &v)
		call(t, "POST", "/exams/"+v.ID.String()+"/publish", "teacher", nil, 201, nil)
		call(t, "POST", "/exams/"+v.ID.String()+"/attempts", "student", map[string]any{}, 201, &a1)
		svc.BeforeCommit = func(_ *gorm.DB, action string) error {
			if action == "ATTEMPT_SUBMITTED" {
				return errors.New("injected submit rollback")
			}
			return nil
		}
		call(t, "POST", "/exam-attempts/"+a1.ID.String()+"/submit", "student", map[string]any{"answers": []exams.Answer{{QuestionID: q.ID, SelectedOptionIDs: []string{"a"}}}}, 500, nil)
		svc.BeforeCommit = nil
		call(t, "GET", "/exam-attempts/"+a1.ID.String(), "teacher", nil, 200, &a1)
		if a1.Status != "IN_PROGRESS" {
			t.Fatal("partial submit committed")
		}
		call(t, "POST", "/exam-attempts/"+a1.ID.String()+"/submit", "student", map[string]any{"answers": []exams.Answer{{QuestionID: q.ID, SelectedOptionIDs: []string{"a"}}}}, 201, nil)
		svc.BeforeCommit = func(_ *gorm.DB, action string) error {
			if action == "EXAM_RESULTS_PUBLISHED" {
				return errors.New("injected publish rollback")
			}
			return nil
		}
		call(t, "POST", "/exams/"+v.ID.String()+"/results/publish", "teacher", nil, 500, nil)
		svc.BeforeCommit = nil
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			var n int64
			if e := tx.Model(&exams.Publication{}).Where("exam_id=?", v.ID).Count(&n).Error; e != nil {
				return e
			}
			if n != 0 {
				t.Fatal("publication committed on rollback")
			}
			return nil
		}))
		call(t, "POST", "/exams/"+v.ID.String()+"/results/publish", "teacher", nil, 201, nil)
	})
	t.Run("g072_expiration_outbox_critical_queue_inbox_and_catch_up", func(t *testing.T) {
		q := newBank(t, "SINGLE_CHOICE")
		in := freshInput(t, "Hết giờ", []exams.ItemInput{{QuestionID: q.ID, Points: 10, Order: 0}})
		in.Settings.DurationMinutes = 1
		var v exams.Exam
		var a1 exams.Attempt
		call(t, "POST", "/exams", "teacher", in, 201, &v)
		call(t, "POST", "/exams/"+v.ID.String()+"/publish", "teacher", nil, 201, nil)
		call(t, "POST", "/exams/"+v.ID.String()+"/attempts", "student", map[string]any{}, 201, &a1)
		var event jobs.Event
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			if e := tx.Where("aggregate_id=? AND event_type=?", a1.ID, exams.Expiration).Take(&event).Error; e != nil {
				return e
			}
			return tx.Model(&event).Update("available_at", time.Now().Add(-time.Minute)).Error
		}))
		if jobs.Queue(event) != "critical" {
			t.Fatal("wrong queue")
		}
		_, opt, e := jobs.Redis(os.Getenv("ESTUDE_TEST_REDIS_URL"))
		must(t, e)
		client := asynq.NewClient(opt)
		defer client.Close()
		inspector := asynq.NewInspector(opt)
		defer inspector.Close()
		dispatcher := &jobs.Dispatcher{DB: owner, Client: client, Inspector: inspector}
		_, e = dispatcher.Once(ctx)
		must(t, e)
		_, e = inspector.GetTaskInfo("critical", jobs.TaskID(a.ID, event.ID))
		must(t, e)
		clock.Store(a1.ExpiresAt.UnixMicro())
		consumer := &jobs.Consumer{Store: store, ExternalHandlers: map[string]jobs.ExternalHandler{exams.Expiration: svc.HandleExpiration}}
		payload, _ := json.Marshal(jobs.Reference{TenantID: a.ID, EventID: event.ID, Version: 1, OperationID: event.OperationID})
		task := asynq.NewTask(jobs.TaskType, payload)
		must(t, consumer.ProcessTask(ctx, task))
		must(t, consumer.ProcessTask(ctx, task))
		n, e := svc.Sweep(ctx, a)
		must(t, e)
		if n != 0 {
			t.Fatal("duplicate catch-up")
		}
		call(t, "GET", "/exam-attempts/"+a1.ID.String(), "teacher", nil, 200, &a1)
		if a1.Status != "SUBMITTED" {
			t.Fatal("worker did not submit")
		}
		var missed exams.Attempt
		call(t, "POST", "/exams/"+v.ID.String()+"/attempts", "student", map[string]any{}, 201, &missed)
		call(t, "PATCH", "/exam-attempts/"+missed.ID.String()+"/answer", "student", exams.Answer{QuestionID: q.ID, SelectedOptionIDs: []string{"a"}}, 200, nil)
		clock.Store(missed.ExpiresAt.UnixMicro())
		n, e = svc.Sweep(ctx, a)
		must(t, e)
		if n != 1 {
			t.Fatal("missed expiration not caught up", n)
		}
		call(t, "GET", "/exam-attempts/"+missed.ID.String(), "teacher", nil, 200, &missed)
		if missed.Score == nil || *missed.Score != 10 || missed.Status != "SUBMITTED" {
			t.Fatal("catchup lost autosave")
		}
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			if e := exams.ScheduleSweepTx(tx, a, time.Now()); e != nil {
				return e
			}
			return exams.ScheduleSweepTx(tx, a, time.Now())
		}))
	})

	var recovered exams.Exam
	var recoveredAttempt exams.Attempt
	var q1, q2 questionbank.Question
	t.Run("g074_correct_key_preserves_old_publication", func(t *testing.T) {
		q1 = newBank(t, "SINGLE_CHOICE")
		q2 = newBank(t, "SINGLE_CHOICE")
		in := freshInput(t, "Câu lỗi", []exams.ItemInput{{QuestionID: q1.ID, Points: 5, Order: 0}, {QuestionID: q2.ID, Points: 5, Order: 1}})
		call(t, "POST", "/exams", "teacher", in, 201, &recovered)
		call(t, "POST", "/exams/"+recovered.ID.String()+"/publish", "teacher", nil, 201, &recovered)
		call(t, "POST", "/exams/"+recovered.ID.String()+"/attempts", "student", map[string]any{}, 201, &recoveredAttempt)
		call(t, "POST", "/exam-attempts/"+recoveredAttempt.ID.String()+"/submit", "student", map[string]any{"answers": []exams.Answer{{QuestionID: q1.ID, SelectedOptionIDs: []string{"b"}}, {QuestionID: q2.ID, SelectedOptionIDs: []string{"a"}}}}, 201, nil)
		call(t, "POST", "/exams/"+recovered.ID.String()+"/results/publish", "teacher", nil, 201, nil)
		clock.Store(recovered.Settings.EndsAt.Add(time.Second).UnixMicro())
		call(t, "POST", "/exams/"+recovered.ID.String()+"/regrade-answer-key", "teacher", map[string]any{"questionId": q1.ID, "correctOptionIds": []string{"b"}, "reason": "Nhập sai đáp án"}, 201, nil)
		call(t, "GET", "/exam-attempts/"+recoveredAttempt.ID.String(), "teacher", nil, 200, &recoveredAttempt)
		if recoveredAttempt.Score == nil || *recoveredAttempt.Score != 10 {
			t.Fatal("regrade incorrect")
		}
		call(t, "GET", "/exam-attempts/"+recoveredAttempt.ID.String(), "student", nil, 200, &recoveredAttempt)
		if recoveredAttempt.Score == nil || *recoveredAttempt.Score != 5 {
			t.Fatal("draft leaked")
		}
		call(t, "POST", "/exams/"+recovered.ID.String()+"/results/publish", "teacher", nil, 201, nil)
	})
	t.Run("g074_fault_full_credit_exclude_normalize_and_stale_revision", func(t *testing.T) {
		call(t, "GET", "/exams/"+recovered.ID.String(), "teacher", nil, 200, &recovered)
		old := recovered.UpdatedAt
		r := exams.Resolution{QuestionID: q2.ID, Mode: "FULL_CREDIT", Reason: "Câu không rõ", ExpectedUpdatedAt: &old}
		call(t, "POST", "/exams/"+recovered.ID.String()+"/question-resolution", "teacher", r, 201, nil)
		call(t, "POST", "/exams/"+recovered.ID.String()+"/question-resolution", "teacher", r, 409, nil)
		call(t, "GET", "/exams/"+recovered.ID.String(), "teacher", nil, 200, &recovered)
		r.Mode = "EXCLUDE"
		r.ExpectedUpdatedAt = &recovered.UpdatedAt
		call(t, "POST", "/exams/"+recovered.ID.String()+"/question-resolution", "teacher", r, 201, nil)
		call(t, "GET", "/exam-attempts/"+recoveredAttempt.ID.String(), "teacher", nil, 200, &recoveredAttempt)
		if recoveredAttempt.Score == nil || *recoveredAttempt.Score != 10 || recoveredAttempt.MaxScore != 10 {
			t.Fatal("wrong normalization")
		}
		call(t, "GET", "/exams/"+recovered.ID.String(), "teacher", nil, 200, &recovered)
		r.QuestionID = q1.ID
		r.ExpectedUpdatedAt = &recovered.UpdatedAt
		call(t, "POST", "/exams/"+recovered.ID.String()+"/question-resolution", "teacher", r, 400, nil)
		call(t, "POST", "/exams/"+recovered.ID.String()+"/archive", "teacher", nil, 409, nil)
		call(t, "POST", "/exams/"+recovered.ID.String()+"/results/publish", "teacher", nil, 201, nil)
	})
	t.Run("g074_makeup_idempotency_selected_audience_shared_grade_and_archive", func(t *testing.T) {
		book := uuid.New()
		var originalItem gradebook.Item
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			if e := tx.Exec("INSERT INTO gradebooks(id,class_id,subject_id,term_id,result_mode) VALUES(?,?,?,?,'INTERNAL')", book, cl.ID, sub.ID, term.ID).Error; e != nil {
				return e
			}
			if _, e := gradebook.ReconcileConfiguredBookTx(tx, book, users["teacher"].ID); e != nil {
				return e
			}
			return tx.Where("source_type='EXAM' AND source_id=?", recovered.ID).Take(&originalItem).Error
		}))
		q := newBank(t, "SINGLE_CHOICE")
		in := freshInput(t, "Thi bù", []exams.ItemInput{{QuestionID: q.ID, Points: 8, Order: 0}})
		start := time.UnixMicro(clock.Load()).Add(time.Minute)
		in.Settings.StartsAt = start
		in.Settings.EndsAt = start.Add(time.Hour)
		in.StudentIDs = []uuid.UUID{users["student"].ID}
		in.Reason = "Vắng có phép"
		in.RequestKey = "makeup-unique-request"
		var child, repeat exams.Exam
		call(t, "POST", "/exams/"+recovered.ID.String()+"/makeup", "teacher", in, 201, &child)
		call(t, "POST", "/exams/"+recovered.ID.String()+"/makeup", "teacher", in, 201, &repeat)
		if child.ID != repeat.ID {
			t.Fatal("duplicate makeup")
		}
		changed := in
		changed.Title = "Changed"
		call(t, "POST", "/exams/"+recovered.ID.String()+"/makeup", "teacher", changed, 409, nil)
		call(t, "POST", "/exams/"+child.ID.String()+"/publish", "teacher", nil, 201, nil)
		call(t, "GET", "/exams/"+child.ID.String(), "late", nil, 404, nil)
		clock.Store(start.UnixMicro())
		var attempt exams.Attempt
		call(t, "POST", "/exams/"+child.ID.String()+"/attempts", "student", map[string]any{}, 201, &attempt)
		call(t, "POST", "/exam-attempts/"+attempt.ID.String()+"/submit", "student", map[string]any{"answers": []exams.Answer{{QuestionID: q.ID, SelectedOptionIDs: []string{"a"}}}}, 201, nil)
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			var n int64
			if e := tx.Table("grade_items").Where("source_type='EXAM' AND source_id=?", child.ID).Count(&n).Error; e != nil {
				return e
			}
			if n != 0 {
				t.Fatal("duplicate grade item")
			}
			var linked gradebook.Item
			if e := tx.Where("source_type='EXAM' AND source_id=?", recovered.ID).Take(&linked).Error; e != nil {
				return e
			}
			if linked.ID != originalItem.ID || linked.GradebookID == nil || *linked.GradebookID != book {
				t.Fatal("configured family mapping changed")
			}
			return nil
		}))
		call(t, "POST", "/exams/"+child.ID.String()+"/results/publish", "teacher", nil, 201, nil)
		clock.Store(in.Settings.EndsAt.Add(time.Second).UnixMicro())
		call(t, "POST", "/exams/"+recovered.ID.String()+"/archive", "teacher", nil, 409, nil)
		call(t, "POST", "/exams/"+child.ID.String()+"/archive", "teacher", nil, 201, nil)
		call(t, "POST", "/exams/"+recovered.ID.String()+"/archive", "teacher", nil, 201, nil)
		call(t, "DELETE", "/exams/"+child.ID.String(), "teacher", nil, 409, nil)
	})
	t.Run("g074_late_enrollment_explicit_exception_and_withdrawn_continuation", func(t *testing.T) {
		_, e := ac.ClassMember(ctx, a, ps["admin"], cl.ID, users["late"].ID, false, true)
		must(t, e)
		clock.Store(time.Now().UTC().Truncate(time.Microsecond).UnixMicro())
		q := newBank(t, "SINGLE_CHOICE")
		in := freshInput(t, "Lịch riêng", []exams.ItemInput{{QuestionID: q.ID, Points: 10, Order: 0}})
		var v exams.Exam
		call(t, "POST", "/exams", "teacher", in, 201, &v)
		call(t, "POST", "/exams/"+v.ID.String()+"/publish", "teacher", nil, 201, nil)
		_, e = ac.ClassMember(ctx, a, ps["admin"], cl.ID, users["late"].ID, false, false)
		must(t, e)
		call(t, "POST", "/exams/"+v.ID.String()+"/attempts", "late", map[string]any{}, 404, nil)
		ex := map[string]any{"kind": "LATE_ENROLLMENT", "reason": "Chuyển lớp", "startsAt": in.Settings.StartsAt, "endsAt": in.Settings.EndsAt.Add(time.Hour), "durationMinutes": 30, "attemptsAllowed": 2, "revision": 0}
		call(t, "POST", "/exams/"+v.ID.String()+"/students/"+users["late"].ID.String()+"/exception", "teacher", ex, 201, nil)
		call(t, "POST", "/exams/"+v.ID.String()+"/students/"+users["late"].ID.String()+"/exception", "teacher", ex, 409, nil)
		call(t, "GET", "/exams/"+v.ID.String()+"/learning-exceptions", "teacher", nil, 200, nil)
		var attempt exams.Attempt
		call(t, "POST", "/exams/"+v.ID.String()+"/attempts", "late", map[string]any{}, 201, &attempt)
		_, e = ac.ClassMember(ctx, a, ps["admin"], cl.ID, users["late"].ID, false, true)
		must(t, e)
		call(t, "PATCH", "/exam-attempts/"+attempt.ID.String()+"/answer", "late", exams.Answer{QuestionID: q.ID, SelectedOptionIDs: []string{"a"}}, 200, nil)
		call(t, "POST", "/exam-attempts/"+attempt.ID.String()+"/submit", "late", map[string]any{"answers": []exams.Answer{{QuestionID: q.ID, SelectedOptionIDs: []string{"a"}}}}, 201, nil)
		call(t, "POST", "/exams/"+v.ID.String()+"/attempts", "late", map[string]any{}, 404, nil)
	})
	t.Run("g071_pin_update_delete_started_edit_guard", func(t *testing.T) {
		q := newBank(t, "SINGLE_CHOICE")
		in := freshInput(t, "Mã vào thi", []exams.ItemInput{{QuestionID: q.ID, Points: 10, Order: 0}})
		decimal := in
		decimal.Questions = append([]exams.ItemInput(nil), in.Questions...)
		decimal.Questions[0].Points = 9.999999
		var rounded exams.Exam
		var roundedAttempt exams.Attempt
		call(t, "POST", "/exams", "teacher", decimal, 201, &rounded)
		if rounded.TotalPoints != 10 {
			t.Fatal("source decimal rounding", rounded.TotalPoints)
		}
		call(t, "POST", "/exams/"+rounded.ID.String()+"/publish", "teacher", nil, 201, nil)
		call(t, "POST", "/exams/"+rounded.ID.String()+"/attempts", "student", map[string]any{}, 201, &roundedAttempt)
		call(t, "POST", "/exam-attempts/"+roundedAttempt.ID.String()+"/submit", "student", map[string]any{"answers": []exams.Answer{{QuestionID: q.ID, SelectedOptionIDs: []string{"a"}}}}, 201, nil)
		in.RequiresAccessCode = g03ptr(true)
		in.AccessCode = g03ptr("1234")
		var v exams.Exam
		call(t, "POST", "/exams", "teacher", in, 201, &v)
		in.Title = "Đề đã sửa"
		call(t, "PATCH", "/exams/"+v.ID.String(), "teacher", in, 200, &v)
		call(t, "POST", "/exams/"+v.ID.String()+"/publish", "teacher", nil, 201, nil)
		call(t, "POST", "/exams/"+v.ID.String()+"/attempts", "student", map[string]any{"accessCode": "wrong"}, 403, nil)
		call(t, "POST", "/exams/"+v.ID.String()+"/attempts", "student", map[string]any{"accessCode": "1234"}, 201, nil)
		call(t, "PATCH", "/exams/"+v.ID.String(), "teacher", in, 409, nil)
		call(t, "DELETE", "/exams/"+v.ID.String(), "teacher", nil, 409, nil)
		call(t, "POST", "/exams", "teacher", freshInput(t, "Xóa nháp", []exams.ItemInput{{QuestionID: q.ID, Points: 10, Order: 0}}), 201, &v)
		call(t, "DELETE", "/exams/"+v.ID.String(), "teacher", nil, 200, nil)
		call(t, "GET", "/exams/"+v.ID.String(), "teacher", nil, 404, nil)
	})

	t.Run("g071_sc033_private_image_published_attempt_survives_bank_delete", func(t *testing.T) {
		clock.Store(time.Now().UTC().Truncate(time.Microsecond).UnixMicro())
		q := newBank(t, "SINGLE_CHOICE")
		var pngBytes bytes.Buffer
		must(t, png.Encode(&pngBytes, image.NewRGBA(image.Rect(0, 0, 3, 3))))
		_, e := qb.UploadImage(ctx, a, ps["teacher"], q.ID, pngBytes.Bytes())
		must(t, e)
		in := freshInput(t, "Ảnh snapshot", []exams.ItemInput{{QuestionID: q.ID, Points: 10, Order: 0}})
		var v exams.Exam
		call(t, "POST", "/exams", "teacher", in, 201, &v)
		call(t, "POST", "/exams/"+v.ID.String()+"/publish", "teacher", nil, 201, nil)
		must(t, qb.Delete(ctx, a, ps["teacher"], q.ID))
		var attempt exams.Attempt
		w := call(t, "POST", "/exams/"+v.ID.String()+"/attempts", "student", map[string]any{}, 201, &attempt)
		var env struct {
			Data struct {
				Exam struct {
					Questions []struct{ Question struct{ ImageURL string } }
				}
			}
		}
		must(t, json.Unmarshal(w.Body.Bytes(), &env))
		imageURL := env.Data.Exam.Questions[0].Question.ImageURL
		r, e := http.Get(imageURL)
		must(t, e)
		defer r.Body.Close()
		data, e := io.ReadAll(r.Body)
		must(t, e)
		if r.StatusCode != 200 || !bytes.Equal(data, pngBytes.Bytes()) {
			t.Fatal("snapshot image lost")
		}
		for _, secret := range []string{"correctOptionIds", "explanation", "imageRef", "ImageObjectID"} {
			if bytes.Contains(w.Body.Bytes(), []byte(secret)) {
				t.Fatal("leak", secret)
			}
		}
		call(t, "GET", "/exam-attempts/"+attempt.ID.String(), "late", nil, 404, nil)
		parsed, e := url.Parse(imageURL)
		must(t, e)
		parsed.RawQuery = ""
		r2, e := http.Get(parsed.String())
		must(t, e)
		defer r2.Body.Close()
		if r2.StatusCode == 200 {
			t.Fatal("image is public")
		}
	})
	t.Run("g074_current_permission_and_assignment_rechecked", func(t *testing.T) {
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Exec("INSERT INTO user_permission_assignments(user_id) VALUES(?)", users["teacher"].ID).Error
		}))
		if _, e := svc.Get(ctx, a, ps["teacher"], mixed.ID); !errors.Is(e, identity.ErrForbidden) {
			t.Fatal("stale principal", e)
		}
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Exec("DELETE FROM user_permission_assignments WHERE user_id=?", users["teacher"].ID).Error
		}))
		assignment, e = ac.SaveAssignment(ctx, a, ps["admin"], assignment.ID, academic.AssignmentInput{TeacherID: g03ptr(users["other"].ID)}, false)
		must(t, e)
		call(t, "GET", "/exams/"+mixed.ID.String(), "teacher", nil, 404, nil)
		call(t, "GET", "/exams/"+mixed.ID.String(), "other", nil, 200, nil)
		_, e = ac.SaveAssignment(ctx, a, ps["admin"], assignment.ID, academic.AssignmentInput{TeacherID: g03ptr(users["teacher"].ID)}, false)
		must(t, e)
	})
	t.Run("g074_term_closure_and_attempt_provenance_guards", func(t *testing.T) {
		if _, e := ac.SaveTerm(ctx, a, ps["admin"], term.ID, academic.TermInput{Status: g03ptr("COMPLETED")}, false); e == nil {
			t.Fatal("closed term with unsettled exam")
		}
		err := store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Exec("UPDATE exam_attempts SET started_at=started_at-interval '1 second' WHERE id=?", active.ID).Error
		})
		if err == nil {
			t.Fatal("immutable provenance changed")
		}
		err = store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Exec("UPDATE exam_result_publications SET score=1 WHERE attempt_id=?", mixedAttempt.ID).Error
		})
		if err == nil {
			t.Fatal("historical publication changed")
		}
	})

	t.Run("g071_change_notifications_frozen_students_and_active_parent_links", func(t *testing.T) {
		clock.Store(time.Now().UTC().Truncate(time.Microsecond).UnixMicro())
		_, e := ac.CreateLinks(ctx, a, ps["admin"], academic.LinkInput{ParentID: users["parent"].ID, StudentIDs: []uuid.UUID{users["student"].ID}, RelationshipType: "GUARDIAN"})
		must(t, e)
		q := newBank(t, "SINGLE_CHOICE")
		in := freshInput(t, "Thông báo", []exams.ItemInput{{QuestionID: q.ID, Points: 10, Order: 0}})
		in.Settings.StartsAt = time.UnixMicro(clock.Load()).Add(time.Hour)
		var v exams.Exam
		call(t, "POST", "/exams", "teacher", in, 201, &v)
		call(t, "POST", "/exams/"+v.ID.String()+"/publish", "teacher", nil, 201, nil)
		call(t, "POST", "/exams/"+v.ID.String()+"/publish", "teacher", nil, 201, nil)
		in.Title = "Lịch thi đã sửa"
		call(t, "PATCH", "/exams/"+v.ID.String(), "teacher", in, 200, nil)
		must(t, ac.ChangeLink(ctx, a, ps["admin"], users["parent"].ID, users["student"].ID, "REVOKED", academic.LinkMetadata{}))
		call(t, "DELETE", "/exams/"+v.ID.String(), "teacher", nil, 200, nil)
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			var students, parents int64
			if e := tx.Table("notifications").Where("source_id=? AND recipient_id=?", v.ID, users["student"].ID).Count(&students).Error; e != nil {
				return e
			}
			if e := tx.Table("notifications").Where("source_id=? AND recipient_id=?", v.ID, users["parent"].ID).Count(&parents).Error; e != nil {
				return e
			}
			if students != 3 || parents != 2 {
				t.Fatal("notification audience/dedup/revoke", students, parents)
			}
			return nil
		}))
	})

	t.Run("g072_attempt_exposes_server_clock_for_countdown", func(t *testing.T) {
		clock.Store(time.Now().UTC().Truncate(time.Microsecond).UnixMicro())
		q := newBank(t, "SINGLE_CHOICE")
		in := freshInput(t, "Đồng hồ server", []exams.ItemInput{{QuestionID: q.ID, Points: 10, Order: 0}})
		var v exams.Exam
		var at exams.Attempt
		call(t, "POST", "/exams", "teacher", in, 201, &v)
		call(t, "POST", "/exams/"+v.ID.String()+"/publish", "teacher", nil, 201, nil)
		call(t, "POST", "/exams/"+v.ID.String()+"/attempts", "student", map[string]any{}, 201, &at)
		var view struct {
			ServerNow time.Time `json:"serverNow"`
			ExpiresAt time.Time `json:"expiresAt"`
		}
		call(t, "GET", "/exam-attempts/"+at.ID.String(), "student", nil, 200, &view)
		if want := time.UnixMicro(clock.Load()).UTC(); !view.ServerNow.Equal(want) {
			t.Fatalf("serverNow %v, want the service clock %v", view.ServerNow, want)
		}
		if !view.ExpiresAt.After(view.ServerNow) {
			t.Fatal("deadline must be measurable against serverNow")
		}
	})

	// Kept last: it forces the term to COMPLETED behind the closure validators'
	// back, which no later subtest should have to live with.
	t.Run("g072_expired_attempt_is_scored_even_if_term_completed_meanwhile", func(t *testing.T) {
		clock.Store(time.Now().UTC().Truncate(time.Microsecond).UnixMicro())
		q := newBank(t, "SINGLE_CHOICE")
		in := freshInput(t, "Học kỳ đóng khi đang làm", []exams.ItemInput{{QuestionID: q.ID, Points: 10, Order: 0}})
		in.Settings.DurationMinutes = 1
		var v exams.Exam
		var at exams.Attempt
		call(t, "POST", "/exams", "teacher", in, 201, &v)
		call(t, "POST", "/exams/"+v.ID.String()+"/publish", "teacher", nil, 201, nil)
		call(t, "POST", "/exams/"+v.ID.String()+"/attempts", "student", map[string]any{}, 201, &at)
		call(t, "PATCH", "/exam-attempts/"+at.ID.String()+"/answer", "student", exams.Answer{QuestionID: q.ID, SelectedOptionIDs: []string{"a"}}, 200, nil)
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Exec("UPDATE terms SET status='COMPLETED', is_active=false WHERE id=?", term.ID).Error
		}))
		clock.Store(at.ExpiresAt.UnixMicro())
		changed, e := svc.Expire(ctx, a, at.ID)
		must(t, e)
		if !changed {
			t.Fatal("expired attempt was left IN_PROGRESS after the term completed")
		}
		var got exams.Attempt
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error { return tx.Where("id=?", at.ID).Take(&got).Error }))
		if got.Status != "SUBMITTED" || got.Score == nil || *got.Score != 10 {
			t.Fatal("autosaved answer was not scored", got.Status, got.Score)
		}
	})

}
