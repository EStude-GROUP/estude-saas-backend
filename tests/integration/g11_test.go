package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/ailearning"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/EStude-IUH/estude-backend/internal/modules/docqa"
	"github.com/EStude-IUH/estude-backend/internal/modules/exams"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/modules/learning"
	"github.com/EStude-IUH/estude-backend/internal/modules/questionbank"
	"github.com/EStude-IUH/estude-backend/internal/modules/studycoach"
	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
	"github.com/EStude-IUH/estude-backend/internal/platform/config"
	"github.com/EStude-IUH/estude-backend/internal/platform/database"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/security"
	"github.com/EStude-IUH/estude-backend/internal/platform/storage"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/EStude-IUH/estude-backend/internal/transport/httpapi"
	"github.com/google/uuid"
	"gorm.io/gorm"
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

func TestG11Learning(t *testing.T) {
	dsn := os.Getenv("ESTUDE_TEST_OWNER_URL")
	if dsn == "" {
		t.Skip("run scripts/test-g11.sh")
	}
	u, e := url.Parse(dsn)
	if e != nil || u.Path != "/estude_saas_test" || os.Getenv("ESTUDE_INTEGRATION_ISOLATED") != "1" {
		t.Fatal("refusing non-isolated question test")
	}
	ctx := context.Background()
	owner, e := database.Open(dsn)
	must(t, e)
	defer database.Close(owner)
	must(t, tenancy.MigrateControl(ctx, owner))
	a := provision(t, owner, "g11-a-"+uuid.NewString()[:8], "G11 A")
	b := provision(t, owner, "g11-b-"+uuid.NewString()[:8], "G11 B")
	u.User = url.UserPassword("estude_api", "local_api_password")
	db, e := database.Open(u.String())
	must(t, e)
	defer database.Close(db)
	store := tenancy.NewStore(db)
	cache, _, e := jobs.Redis(os.Getenv("ESTUDE_TEST_REDIS_URL"))
	must(t, e)
	defer cache.Close()
	cfg := config.Config{Environment: "development", JWTSecret: strings.Repeat("g11-jwt-", 5), JWTIssuer: "g11", JWTAudience: "school", AccessTTL: time.Hour, SessionTTL: time.Hour}
	auth := &identity.Service{Store: store, Config: cfg, Tokens: security.Tokens{Config: cfg}}
	users := map[string]identity.User{}
	ps := map[string]identity.Principal{}
	tokens := map[string]string{}
	must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
		for name, role := range map[string]string{"teacher": "TEACHER", "other": "TEACHER", "student": "STUDENT", "student2": "STUDENT"} {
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
	for _, name := range []string{"admin", "teacher", "other", "student", "student2"} {
		role := "admin"
		if name != "admin" {
			role = strings.ToLower(users[name].Role)
		}
		l, e := auth.Login(ctx, a, role, name, password, "g11", "127.0.0.1")
		must(t, e)
		tokens[name] = l.AccessToken
		ps[name], e = auth.Authenticate(ctx, a, l.AccessToken)
		must(t, e)
	}
	ac := &academic.Service{Store: store}
	start := time.Now().UTC().AddDate(0, 0, -10)
	end := start.AddDate(1, 0, 0)
	mid := start.AddDate(0, 6, 0)
	format := func(v time.Time) string { return v.Format("2006-01-02") }
	year, e := ac.SaveYear(ctx, a, ps["admin"], uuid.Nil, academic.YearInput{Name: g03ptr("G11 Year"), StartsAt: g03ptr(format(start)), EndsAt: g03ptr(format(end)), Status: g03ptr("ACTIVE"), Terms: []academic.Dates{{StartsAt: format(start), EndsAt: format(mid)}, {StartsAt: format(mid.AddDate(0, 0, 1)), EndsAt: format(end)}}}, false)
	must(t, e)
	sub, e := ac.SaveSubject(ctx, a, ps["admin"], uuid.Nil, academic.SubjectInput{Code: g03ptr("G11-MATH"), Name: g03ptr("Mathematics"), VietnameseName: g03ptr("Toán học")}, false)
	must(t, e)
	cl, e := ac.SaveClass(ctx, a, ps["admin"], uuid.Nil, academic.ClassInput{AcademicYearID: &year.ID, Code: g03ptr("G11-10A1"), Name: g03ptr("Lớp G11")}, false)
	must(t, e)
	_, e = ac.SaveAssignment(ctx, a, ps["admin"], uuid.Nil, academic.AssignmentInput{ClassID: &cl.ID, SubjectID: &sub.ID, TeacherID: g03ptr(users["teacher"].ID)}, false)
	must(t, e)
	backend, e := storage.NewS3(os.Getenv("ESTUDE_TEST_S3_URL"), os.Getenv("ESTUDE_TEST_S3_URL"), "g01-fixture", "us-east-1", "S3RVER", "S3RVER")
	must(t, e)
	files := &storage.Service{Store: store, Backend: backend}
	bank := &questionbank.Service{Store: store, Storage: files}
	provider := &g11Provider{}
	examService := &exams.Service{Store: store, Storage: files}
	learningService := &learning.Service{Store: store, Storage: files, Exams: examService}
	svc := &ailearning.Service{Store: store, Storage: files, Bank: bank, Provider: provider}
	contentService := &content.Service{Store: store, Storage: files}
	learningService.AI = svc
	studyService := &studycoach.Service{Store: store, Storage: files, Provider: provider, AI: svc, InsightsEnabled: true}
	router := (&httpapi.Server{Config: cfg, DB: db, Redis: cache, Tenants: store, Identity: auth, Storage: files, Academic: ac, QuestionBank: bank, AILearning: svc, StudyCoach: studyService, Exams: examService, Learning: learningService, DocQA: &docqa.Service{Store: store, Storage: files, AI: svc, DailyLimit: 3}}).Router()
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

	_ = contentService
	_ = b
	_, e = ac.ClassMember(ctx, a, ps["admin"], cl.ID, users["student"].ID, false, false)
	must(t, e)
	var term academic.Term
	must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
		return tx.Where("academic_year_id=? AND display_order=1", year.ID).Take(&term).Error
	}))
	term, e = ac.SaveTerm(ctx, a, ps["admin"], term.ID, academic.TermInput{Status: g03ptr("ACTIVE")}, false)
	must(t, e)
	topics, e := contentService.Catalog(ctx, a, ps["admin"], sub.ID, &content.Input{SubjectID: sub.ID, Name: g03ptr("Calculus")})
	must(t, e)
	topicID := json.RawMessage("\"" + topics[0].ID.String() + "\"")
	q, e := bank.Save(ctx, a, ps["teacher"], uuid.Nil, questionbank.Input{SubjectID: &sub.ID, TopicID: topicID, Content: g03ptr("What is one plus one?"), Type: g03ptr("SINGLE_CHOICE"), Difficulty: g03ptr("EASY"), Options: g03ptr([]questionbank.Option{{ID: "a", Label: "A", Text: "2"}, {ID: "b", Label: "B", Text: "3"}}), CorrectOptionIDs: g03ptr([]string{"a"}), Explanation: g03ptr("One plus one equals two.")})
	must(t, e)
	q2, e := bank.Save(ctx, a, ps["teacher"], uuid.Nil, questionbank.Input{SubjectID: &sub.ID, TopicID: topicID, Content: g03ptr("What is derivative of x?"), Type: g03ptr("SINGLE_CHOICE"), Difficulty: g03ptr("EASY"), Options: g03ptr([]questionbank.Option{{ID: "a", Label: "A", Text: "one"}, {ID: "b", Label: "B", Text: "zero"}}), CorrectOptionIDs: g03ptr([]string{"a"}), Explanation: g03ptr("The derivative of x is one.")})
	must(t, e)
	now := time.Now().UTC()
	exam, e := examService.Save(ctx, a, ps["teacher"], uuid.Nil, exams.Input{Title: "G11 evidence", SubjectID: sub.ID, ClassID: cl.ID, TermID: term.ID, Questions: []exams.ItemInput{{QuestionID: q.ID, Points: 5, Order: 0}, {QuestionID: q2.ID, Points: 5, Order: 1}}, Settings: exams.Settings{StartsAt: now.Add(-time.Minute), EndsAt: now.Add(time.Hour), DurationMinutes: 30, AttemptsAllowed: 2, ExamVersionCount: 1, ShowScoreImmediately: true, AnswerReleasePolicy: "AFTER_SUBMIT"}})
	must(t, e)
	examID := uuid.MustParse(fmt.Sprint(exam["id"]))
	_, e = examService.Publish(ctx, a, ps["teacher"], examID)
	must(t, e)
	started, e := examService.Start(ctx, a, ps["student"], examID, "")
	must(t, e)
	attempt := uuid.MustParse(fmt.Sprint(started["id"]))
	_, e = examService.Submit(ctx, a, ps["student"], attempt, []exams.Answer{})
	must(t, e)
	path := "/exam-attempts/" + attempt.String() + "/study-analysis"
	t.Run("student_analysis_follows_answers_not_immediate_score", func(t *testing.T) {
		for _, tc := range []struct {
			policy    string
			showScore bool
			available bool
		}{
			{"AFTER_SUBMIT", true, true},
			{"AFTER_SUBMIT", false, true},
			{"AFTER_EXAM_END", true, false},
			{"AFTER_RESULT_PUBLISHED", true, false},
			{"NEVER", true, false},
		} {
			t.Run(fmt.Sprintf("%s_score_%t", tc.policy, tc.showScore), func(t *testing.T) {
				v, e := examService.Save(ctx, a, ps["teacher"], uuid.Nil, exams.Input{Title: "Answer release regression", SubjectID: sub.ID, ClassID: cl.ID, TermID: term.ID, Questions: []exams.ItemInput{{QuestionID: q.ID, Points: 10}}, Settings: exams.Settings{StartsAt: now.Add(-time.Minute), EndsAt: now.Add(time.Hour), DurationMinutes: 30, AttemptsAllowed: 1, ExamVersionCount: 1, ShowScoreImmediately: tc.showScore, AnswerReleasePolicy: tc.policy}})
				must(t, e)
				id := uuid.MustParse(fmt.Sprint(v["id"]))
				_, e = examService.Publish(ctx, a, ps["teacher"], id)
				must(t, e)
				started, e := examService.Start(ctx, a, ps["student"], id, "")
				must(t, e)
				attemptID := uuid.MustParse(fmt.Sprint(started["id"]))
				_, e = examService.Submit(ctx, a, ps["student"], attemptID, []exams.Answer{})
				must(t, e)
				var view struct {
					AnswersReleased      bool
					AnswerReleaseMessage string
					Score                *float64
					Exam                 struct {
						Questions []struct{ Question map[string]any }
					}
				}
				base := "/exam-attempts/" + attemptID.String()
				call(t, "GET", base, "student", nil, 200, &view)
				if view.AnswersReleased != tc.available || (view.Score != nil) != tc.showScore {
					t.Fatalf("score and answer release are independent: %+v", view)
				}
				_, hasAnswers := view.Exam.Questions[0].Question["correctOptionIds"]
				if hasAnswers != tc.available {
					t.Fatal("release metadata disagrees with actual answers")
				}
				status := 409
				if tc.available {
					status = 201
				}
				response := call(t, "POST", base+"/study-analysis", "student", nil, status, nil)
				if !tc.available && (view.AnswerReleaseMessage == "" || !strings.Contains(response.Body.String(), view.AnswerReleaseMessage)) {
					t.Fatalf("analysis must explain the same release gate: %s", response.Body)
				}
			})
		}
	})
	type examOnlyView struct {
		ScopeType string
		Report    struct {
			AIStatus      string
			AnalysisScope string
			Summary       string
			WeakAreas     []struct {
				SourceType       string
				QuestionIDs      []uuid.UUID
				SourceReferences []any
				Diagnosis        string
				KeyPoints        []string
			}
			LearningPath struct {
				Steps []struct{ Activities []string }
			}
		}
		PracticeSet *struct {
			ID            uuid.UUID
			AttemptID     uuid.UUID
			AttemptNumber int
			PracticeType  string
			Questions     []struct {
				ID         uuid.UUID
				SourceType string
				Content    string
			}
		}
	}
	var examOnlySetID uuid.UUID
	t.Run("analysis_missing_then_create_and_read", func(t *testing.T) {
		call(t, "GET", path, "student", nil, 404, nil)
		var v examOnlyView
		call(t, "POST", path, "student", nil, 201, &v)
		if v.ScopeType != "EXAM_ATTEMPT" {
			t.Fatal(v)
		}
		call(t, "GET", path, "student", nil, 200, nil)
		// No course PDF exists yet: the analysis must still teach, from the exam alone.
		if v.Report.AnalysisScope != "EXAM_GROUNDED" || v.Report.AIStatus != "READY" || len(v.Report.WeakAreas) == 0 {
			t.Fatalf("exam-only analysis incomplete: %+v", v.Report)
		}
		for _, area := range v.Report.WeakAreas {
			if area.SourceType != "EXAM_REVIEW" || len(area.SourceReferences) != 0 || len(area.QuestionIDs) == 0 || area.Diagnosis == "" || len(area.KeyPoints) == 0 {
				t.Fatalf("weak area must be explained without citing a document: %+v", area)
			}
		}
		if len(v.Report.LearningPath.Steps) == 0 || strings.Contains(strings.ToLower(strings.Join(v.Report.LearningPath.Steps[0].Activities, " ")), "tài liệu") {
			t.Fatalf("learning path must exist and not send the student to a missing document: %+v", v.Report.LearningPath)
		}
		if v.PracticeSet == nil || len(v.PracticeSet.Questions) == 0 {
			t.Fatal("exam-only analysis must come with practice")
		}
		for _, q := range v.PracticeSet.Questions {
			if q.SourceType != "EXAM_REVIEW" {
				t.Fatalf("AI practice must be labelled as exam-only, got %s", q.SourceType)
			}
		}
		examOnlySetID = v.PracticeSet.ID
	})
	t.Run("exam_only_analysis_falls_back_to_the_students_own_mistakes_when_AI_fails", func(t *testing.T) {
		provider.mode = "invalid"
		defer func() { provider.mode = "" }()
		v, e := examService.Save(ctx, a, ps["teacher"], uuid.Nil, exams.Input{Title: "Exam-only fallback", SubjectID: sub.ID, ClassID: cl.ID, TermID: term.ID, Questions: []exams.ItemInput{{QuestionID: q.ID, Points: 5, Order: 0}, {QuestionID: q2.ID, Points: 5, Order: 1}}, Settings: exams.Settings{StartsAt: now.Add(-time.Minute), EndsAt: now.Add(time.Hour), DurationMinutes: 30, AttemptsAllowed: 1, ExamVersionCount: 1, ShowScoreImmediately: true, AnswerReleasePolicy: "AFTER_SUBMIT"}})
		must(t, e)
		id := uuid.MustParse(fmt.Sprint(v["id"]))
		_, e = examService.Publish(ctx, a, ps["teacher"], id)
		must(t, e)
		started, e := examService.Start(ctx, a, ps["student"], id, "")
		must(t, e)
		attemptID := uuid.MustParse(fmt.Sprint(started["id"]))
		// q is answered right, q2 wrong: only q2 may come back as practice.
		_, e = examService.Submit(ctx, a, ps["student"], attemptID, []exams.Answer{{QuestionID: q.ID, SelectedOptionIDs: []string{"a"}}, {QuestionID: q2.ID, SelectedOptionIDs: []string{"b"}}})
		must(t, e)
		var out examOnlyView
		call(t, "POST", "/exam-attempts/"+attemptID.String()+"/study-analysis", "student", nil, 201, &out)
		if out.Report.AnalysisScope != "EXAM_GROUNDED" || out.Report.AIStatus != "FALLBACK" || len(out.Report.WeakAreas) != 1 {
			t.Fatalf("fallback report wrong: %+v", out.Report)
		}
		if out.PracticeSet == nil || len(out.PracticeSet.Questions) != 1 || out.PracticeSet.Questions[0].SourceType != "EXAM_MISTAKE" || out.PracticeSet.Questions[0].Content != "What is derivative of x?" || out.PracticeSet.PracticeType != "WRONG_QUESTIONS" {
			t.Fatalf("the student's own mistake must be the practice: %+v", out.PracticeSet)
		}
	})
	t.Run("a_perfect_exam_only_analysis_has_nothing_to_fix_and_needs_no_AI", func(t *testing.T) {
		calls := 0
		provider.hook = func() { calls++ }
		defer func() { provider.hook = nil }()
		v, e := examService.Save(ctx, a, ps["teacher"], uuid.Nil, exams.Input{Title: "Exam-only perfect", SubjectID: sub.ID, ClassID: cl.ID, TermID: term.ID, Questions: []exams.ItemInput{{QuestionID: q.ID, Points: 10, Order: 0}}, Settings: exams.Settings{StartsAt: now.Add(-time.Minute), EndsAt: now.Add(time.Hour), DurationMinutes: 30, AttemptsAllowed: 1, ExamVersionCount: 1, ShowScoreImmediately: true, AnswerReleasePolicy: "AFTER_SUBMIT"}})
		must(t, e)
		id := uuid.MustParse(fmt.Sprint(v["id"]))
		_, e = examService.Publish(ctx, a, ps["teacher"], id)
		must(t, e)
		started, e := examService.Start(ctx, a, ps["student"], id, "")
		must(t, e)
		attemptID := uuid.MustParse(fmt.Sprint(started["id"]))
		_, e = examService.Submit(ctx, a, ps["student"], attemptID, []exams.Answer{{QuestionID: q.ID, SelectedOptionIDs: []string{"a"}}})
		must(t, e)
		var out examOnlyView
		call(t, "POST", "/exam-attempts/"+attemptID.String()+"/study-analysis", "student", nil, 201, &out)
		if out.Report.AnalysisScope != "EXAM_GROUNDED" || out.Report.AIStatus != "READY" || len(out.Report.WeakAreas) != 0 || out.PracticeSet != nil {
			t.Fatalf("a perfect exam has no weak areas or practice: %+v", out)
		}
		if calls != 0 {
			t.Fatalf("no wrong answers means no AI call, got %d", calls)
		}
	})
	t.Run("student_cannot_read_others_and_cross_tenant", func(t *testing.T) {
		call(t, "GET", path, "student2", nil, 404, nil)
		w := request("GET", path, "student", nil, b)
		if w.Code == 200 {
			t.Fatal("tenant escape")
		}
	})
	t.Run("teacher_evidence", func(t *testing.T) {
		call(t, "GET", "/exams/"+examID.String()+"/students/"+users["student"].ID.String()+"/evidence", "teacher", nil, 200, nil)
	})
	teacherPath := "/exams/" + examID.String() + "/students/" + users["student"].ID.String() + "/attempts/" + attempt.String() + "/study-analysis"
	var material content.Material
	t.Run("attach_ready_published_course_pdf", func(t *testing.T) {
		pdf := g10PDF()
		upload, e := contentService.Upload(ctx, a, ps["teacher"], "library", uuid.Nil, content.UploadInput{FileName: "g11-calculus.pdf", ContentType: "application/pdf", FileSize: int64(len(pdf))})
		must(t, e)
		req, e := http.NewRequest("PUT", upload.UploadURL, bytes.NewReader(pdf))
		must(t, e)
		req.Header.Set("Content-Type", "application/pdf")
		resp, e := http.DefaultClient.Do(req)
		must(t, e)
		_ = resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatal(resp.StatusCode)
		}
		material, e = contentService.Confirm(ctx, a, ps["teacher"], upload.Material.ID)
		must(t, e)
		var top content.Topic
		var lesson content.Lesson
		var resource content.Resource
		call(t, "POST", "/teacher/assigned-classes/"+cl.ID.String()+"/topics", "teacher", map[string]any{"subjectId": sub.ID, "name": "Calculus PDF"}, 201, &top)
		call(t, "POST", "/teacher/class-topics/"+top.ID.String()+"/lessons", "teacher", map[string]any{"title": "Derivative lesson"}, 201, &lesson)
		call(t, "POST", "/teacher/lessons/"+lesson.ID.String()+"/resources", "teacher", map[string]any{"title": "Source PDF", "type": "PDF", "materialId": material.ID}, 201, &resource)
		for _, entry := range []struct {
			path string
			id   uuid.UUID
		}{{"class-topics", top.ID}, {"lessons", lesson.ID}, {"lesson-resources", resource.ID}} {
			call(t, "PATCH", "/teacher/"+entry.path+"/"+entry.id.String()+"/lifecycle", "teacher", map[string]string{"status": "PUBLISHED"}, 200, nil)
		}
	})
	if t.Failed() {
		t.Fatal("course fixture failed")
	}
	var analysis struct {
		ID          uuid.UUID
		Version     int64
		PracticeSet struct {
			ID        uuid.UUID
			AttemptID uuid.UUID
			Questions []struct{ ID uuid.UUID }
		}
	}
	t.Run("grounded_analysis_generates_personal_practice", func(t *testing.T) {
		call(t, "POST", path+"/retry", "student", nil, 201, &analysis)
		if analysis.PracticeSet.ID == uuid.Nil || len(analysis.PracticeSet.Questions) == 0 {
			t.Fatal(analysis)
		}
		// Course material arrived after the exam-only analysis: the same practice set now
		// carries grounded questions, in a fresh attempt, instead of staying exam-only.
		var upgraded examOnlyView
		call(t, "GET", path, "student", nil, 200, &upgraded)
		if upgraded.Report.AnalysisScope != "MATERIAL_GROUNDED" || upgraded.PracticeSet == nil || upgraded.PracticeSet.ID != examOnlySetID {
			t.Fatalf("retry must upgrade the same practice set: %+v", upgraded)
		}
		for _, q := range upgraded.PracticeSet.Questions {
			if q.SourceType != "COURSE_MATERIAL" {
				t.Fatalf("practice still exam-only after material arrived: %s", q.SourceType)
			}
		}
	})
	if t.Failed() {
		t.Fatal("analysis fixture failed")
	}
	type qaResult struct {
		Message struct {
			ID           uuid.UUID
			Status       string
			Answer       string
			DocumentName string
			Citations    []struct {
				Marker       int
				Page         int
				Excerpt      string
				DocumentName string
			}
		}
		Limits struct{ Limit, Used, Remaining int }
	}
	qaPath := "/study-qa/documents/course/" + material.ID.String()
	ask := func(tb testing.TB, actor string, question string, requestID string, status int, into any) *httptest.ResponseRecorder {
		tb.Helper()
		return call(t, "POST", qaPath+"/ask", actor, map[string]any{"question": question, "clientRequestId": requestID}, status, into)
	}
	t.Run("document_qa_answers_with_verified_citations_idempotently", func(t *testing.T) {
		calls := 0
		provider.hook = func() { calls++ }
		defer func() { provider.hook = nil }()
		var first qaResult
		ask(t, "student", "Đạo hàm của x là gì?", "qa-request-0001", 201, &first)
		m := first.Message
		if m.Status != "ANSWERED" || !strings.Contains(m.Answer, "[1]") || len(m.Citations) != 1 {
			t.Fatalf("answer not grounded: %+v", m)
		}
		if c := m.Citations[0]; c.Marker != 1 || c.Page < 1 || c.Excerpt != "The derivative of x is one." || c.DocumentName != "g11-calculus.pdf" {
			t.Fatalf("citation must point at the real passage: %+v", c)
		}
		if first.Limits.Limit != 3 || first.Limits.Used != 1 || first.Limits.Remaining != 2 {
			t.Fatalf("limits: %+v", first.Limits)
		}
		callsAfterFirst := calls
		var again qaResult
		ask(t, "student", "Đạo hàm của x là gì?", "qa-request-0001", 201, &again)
		if again.Message.ID != m.ID || again.Limits.Used != 1 || calls != callsAfterFirst {
			t.Fatalf("a retry must return the stored answer without spending a question or calling AI: %+v calls %d->%d", again, callsAfterFirst, calls)
		}
		ask(t, "student", "Một câu hỏi khác hẳn", "qa-request-0001", 409, nil)
		var history struct {
			Messages []struct{ ID uuid.UUID }
			Limits   struct{ Used int }
		}
		call(t, "GET", qaPath+"/messages", "student", nil, 200, &history)
		if len(history.Messages) != 1 || history.Messages[0].ID != m.ID || history.Limits.Used != 1 {
			t.Fatalf("history: %+v", history)
		}
	})
	t.Run("document_qa_admits_when_the_document_has_no_answer_and_never_keeps_unproven_answers", func(t *testing.T) {
		var refusal qaResult
		ask(t, "student", "NOANSWER thủ đô nước Pháp là gì?", "qa-request-0002", 201, &refusal)
		if refusal.Message.Status != "NOT_FOUND" || refusal.Message.Answer != docqa.NotFoundAnswer || len(refusal.Message.Citations) != 0 {
			t.Fatalf("an honest refusal must be stored as such: %+v", refusal.Message)
		}
		if refusal.Limits.Used != 2 {
			t.Fatalf("a refusal still used the model: %+v", refusal.Limits)
		}
		// A forged citation is rejected, and the failed attempt is given back.
		ask(t, "student", "FORGED đạo hàm của x là gì?", "qa-request-0003", 503, nil)
		var limits struct{ Used, Remaining int }
		call(t, "GET", "/study-qa/limits", "student", nil, 200, &limits)
		if limits.Used != 2 || limits.Remaining != 1 {
			t.Fatalf("a rejected answer must not cost the student a question: %+v", limits)
		}
		var history struct{ Messages []struct{ Status string } }
		call(t, "GET", qaPath+"/messages", "student", nil, 200, &history)
		if len(history.Messages) != 2 {
			t.Fatalf("the failed question must leave no trace: %+v", history)
		}
	})
	t.Run("document_qa_enforces_the_per_student_limit", func(t *testing.T) {
		ask(t, "student", "Đạo hàm của x theo x là gì?", "qa-request-0004", 201, nil)
		w := ask(t, "student", "Còn một câu nữa thì sao?", "qa-request-0005", 429, nil)
		if !strings.Contains(w.Body.String(), "STUDY_QA_LIMIT") || !strings.Contains(w.Body.String(), "3 lượt") || w.Header().Get("Retry-After") == "" {
			t.Fatalf("limit response must say why and when: %s", w.Body)
		}
		// Replaying an answered question is free even when the allowance is gone.
		ask(t, "student", "Đạo hàm của x là gì?", "qa-request-0001", 201, nil)
		var limits struct{ Limit, Used, Remaining int }
		call(t, "GET", "/study-qa/limits", "student", nil, 200, &limits)
		if limits.Used != 3 || limits.Remaining != 0 {
			t.Fatalf("limits: %+v", limits)
		}
		// The allowance belongs to each student, not to the school.
		call(t, "GET", "/study-qa/limits", "student2", nil, 200, &limits)
		if limits.Used != 0 || limits.Remaining != 3 {
			t.Fatalf("another student's allowance must be untouched: %+v", limits)
		}
	})
	t.Run("document_qa_refuses_documents_the_student_cannot_read_and_bad_input", func(t *testing.T) {
		// student2 is not in the class that was given this PDF.
		call(t, "POST", qaPath+"/ask", "student2", map[string]any{"question": "Đạo hàm của x là gì?", "clientRequestId": "qa-request-9001"}, 404, nil)
		call(t, "GET", qaPath+"/messages", "student2", nil, 404, nil)
		call(t, "POST", "/study-qa/documents/course/"+uuid.NewString()+"/ask", "student", map[string]any{"question": "Đạo hàm của x là gì?", "clientRequestId": "qa-request-9002"}, 404, nil)
		call(t, "POST", "/study-qa/documents/own/"+material.ID.String()+"/ask", "student", map[string]any{"question": "Đạo hàm của x là gì?", "clientRequestId": "qa-request-9003"}, 404, nil)
		call(t, "POST", "/study-qa/documents/secret/"+material.ID.String()+"/ask", "student", map[string]any{"question": "Đạo hàm của x là gì?", "clientRequestId": "qa-request-9004"}, 404, nil)
		call(t, "POST", qaPath+"/ask", "student2", map[string]any{"question": "ab", "clientRequestId": "qa-request-9005"}, 400, nil)
		call(t, "POST", qaPath+"/ask", "student2", map[string]any{"question": "Câu hỏi hợp lệ", "clientRequestId": "x"}, 400, nil)
		call(t, "POST", qaPath+"/ask", "teacher", map[string]any{"question": "Đạo hàm của x là gì?", "clientRequestId": "qa-request-9006"}, 403, nil)
	})
	t.Run("ai_review_compare_and_swap_and_history", func(t *testing.T) {
		in := learning.ReviewInput{TargetKey: "SUMMARY", Decision: "EDITED", EffectiveText: g03ptr("Giáo viên đã đối chiếu, cần thêm một bài kiểm tra mới."), Reason: "Đối chiếu nguồn", ExpectedVersion: 0, ExpectedAnalysisVersion: analysis.Version}
		call(t, "PATCH", teacherPath+"/review", "teacher", in, 200, nil)
		call(t, "PATCH", teacherPath+"/review", "teacher", in, 409, nil)
		in.ExpectedVersion = 1
		in.ExpectedAnalysisVersion--
		call(t, "PATCH", teacherPath+"/review", "teacher", in, 409, nil)
	})
	t.Run("feedback_binds_analysis_version_and_valid_target", func(t *testing.T) {
		in := learning.FeedbackInput{TargetKey: "SUMMARY", Reason: "UNCLEAR", Comment: "Cần giải thích thêm", ExpectedAnalysisVersion: analysis.Version}
		call(t, "POST", path+"/feedback", "student", in, 201, nil)
		in.ExpectedAnalysisVersion--
		call(t, "POST", path+"/feedback", "student", in, 409, nil)
		in.ExpectedAnalysisVersion = analysis.Version
		in.TargetKey = "QUESTION:" + uuid.NewString()
		call(t, "POST", path+"/feedback", "student", in, 400, nil)
	})
	var evidence struct {
		Items     []learning.Evidence
		Baselines []learning.Baseline
	}
	call(t, "GET", "/exams/"+examID.String()+"/students/"+users["student"].ID.String()+"/evidence", "teacher", nil, 200, &evidence)
	var baseline learning.Evidence
	for _, v := range evidence.Items {
		if v.Source == "ASSIGNED_EXAM" {
			baseline = v
			break
		}
	}
	t.Run("baseline_CAS_and_rollback", func(t *testing.T) {
		in := learning.BaselineInput{EvidenceID: baseline.ID, Reason: "Chọn mốc tự làm", ExpectedVersion: 0}
		call(t, "POST", "/exams/"+examID.String()+"/students/"+users["student"].ID.String()+"/baseline", "teacher", in, 201, nil)
		call(t, "POST", "/exams/"+examID.String()+"/students/"+users["student"].ID.String()+"/baseline", "teacher", in, 409, nil)
	})
	setPath := "/study-practice-sets/" + analysis.PracticeSet.ID.String()
	active := analysis.PracticeSet.AttemptID
	t.Run("practice_hints_start_submit_history_retry", func(t *testing.T) {
		call(t, "POST", setPath+"/questions/"+analysis.PracticeSet.Questions[0].ID.String()+"/hint", "student", map[string]any{"attemptId": active}, 400, nil)
		call(t, "POST", setPath+"/start", "student", map[string]any{"attemptId": active, "mode": "EASY"}, 201, nil)
		call(t, "POST", setPath+"/questions/"+analysis.PracticeSet.Questions[0].ID.String()+"/hint", "student", map[string]any{"attemptId": active}, 201, nil)
		answers := []map[string]any{}
		for _, q := range analysis.PracticeSet.Questions {
			answers = append(answers, map[string]any{"questionId": q.ID, "selectedOptionIds": []string{"a"}})
		}
		learningService.BeforeCommit = func(tx *gorm.DB, action string) error {
			if action == "PRACTICE_SUBMITTED" {
				return errors.New("fixture rollback")
			}
			return nil
		}
		call(t, "POST", setPath+"/submit", "student", map[string]any{"attemptId": active, "answers": answers}, 500, nil)
		learningService.BeforeCommit = nil
		var result map[string]any
		call(t, "POST", setPath+"/submit", "student", map[string]any{"attemptId": active, "answers": answers}, 201, &result)
		if result["assistance"] != "SYSTEM_HINTS_USED" || result["score"] != float64(100) {
			t.Fatal(result)
		}
		call(t, "POST", setPath+"/submit", "student", map[string]any{"attemptId": active, "answers": []any{}}, 201, nil)
		call(t, "GET", "/study-practice-attempts/"+active.String(), "student", nil, 200, nil)
		call(t, "GET", setPath+"/attempts/"+active.String(), "student", nil, 200, nil)
		call(t, "POST", setPath+"/retry", "student", map[string]any{"attemptId": active, "practiceType": "SOURCE_REGION"}, 201, &result)
		active = uuid.MustParse(result["attemptId"].(string))
		call(t, "POST", setPath+"/start", "student", map[string]any{"attemptId": active, "mode": "HARD"}, 201, nil)
		call(t, "POST", setPath+"/questions/"+analysis.PracticeSet.Questions[0].ID.String()+"/hint", "student", map[string]any{"attemptId": active}, 400, nil)
	})
	t.Run("practice_audience_and_unknown_DTO_fields", func(t *testing.T) {
		call(t, "GET", setPath, "student2", nil, 403, nil)
		call(t, "POST", setPath+"/submit", "student", map[string]any{"attemptId": active, "answers": []any{map[string]any{"questionId": q.ID, "selectedOptionIds": []string{"a"}, "score": 100}}}, 400, nil)
	})
	t.Run("material_tracking_is_bounded_and_idempotent", func(t *testing.T) {
		var v struct{ ID uuid.UUID }
		call(t, "POST", "/exam-attempts/"+attempt.String()+"/study-activity/materials/"+material.ID.String()+"/open", "student", nil, 201, &v)
		for _, action := range []string{"ping", "close", "close"} {
			call(t, "POST", "/exam-attempts/"+attempt.String()+"/study-activity/views/"+v.ID.String()+"/"+action, "student", map[string]bool{"visible": false}, 201, nil)
		}
		call(t, "GET", "/exam-attempts/"+attempt.String()+"/study-activity", "student", nil, 200, nil)
		call(t, "POST", "/exams/"+examID.String()+"/students/"+users["student"].ID.String()+"/attempts/"+attempt.String()+"/study-activity/review", "teacher", nil, 201, nil)
	})
	var created struct {
		CohortID uuid.UUID
		Plans    []struct {
			ID      uuid.UUID
			Version int64
			Tasks   []learning.Task
		}
	}
	t.Run("plan_draft_publish_CAS_threshold_and_individual_source", func(t *testing.T) {
		call(t, "GET", "/learning-plans/teacher/exams/"+examID.String()+"/objectives", "teacher", nil, 200, nil)
		in := learning.PlanDraft{StudentIDs: []uuid.UUID{users["student"].ID}, ObjectiveID: baseline.ObjectiveID, Title: "Ôn tập đạo hàm", Summary: "Củng cố mục tiêu", SuccessCriteria: "Tự làm đạt ít nhất 80% trên đề mới", TargetAccuracyPercent: g03ptr(80), Tasks: []learning.TaskDraft{{Kind: "PRACTICE", Title: "Luyện câu mới", PracticeSetID: &analysis.PracticeSet.ID}}}
		call(t, "POST", "/learning-plans/teacher/exams/"+examID.String(), "teacher", in, 201, &created)
		if len(created.Plans) != 1 {
			t.Fatal(created)
		}
		id := created.Plans[0].ID.String()
		call(t, "GET", "/learning-plans/"+id, "student", nil, 404, nil)
		call(t, "POST", "/learning-plans/teacher/"+id+"/publish", "teacher", map[string]int{"expectedVersion": 1}, 201, nil)
		call(t, "POST", "/learning-plans/teacher/"+id+"/publish", "teacher", map[string]int{"expectedVersion": 1}, 409, nil)
		call(t, "PATCH", "/learning-plans/teacher/"+id, "teacher", learning.PlanEdit{ExpectedVersion: 2, Reason: "Không đổi tiêu chí sau giao", TargetAccuracyPercent: g03ptr(20)}, 400, nil)
		call(t, "GET", "/learning-plans/me", "student", nil, 200, nil)
	})
	t.Run("support_thread_read_reply_status_reopen", func(t *testing.T) {
		plan := created.Plans[0]
		task := plan.Tasks[0]
		var r struct{ ID uuid.UUID }
		base := "/learning-plans/" + plan.ID.String()
		call(t, "POST", base+"/tasks/"+task.ID.String()+"/difficulty", "student", map[string]string{"note": "Chưa hiểu điều kiện áp dụng"}, 201, &r)
		thread := "/learning-plans/teacher/support-requests/" + r.ID.String()
		call(t, "GET", "/learning-plans/teacher/support-requests/unread-count", "teacher", nil, 200, nil)
		call(t, "GET", thread, "other", nil, 404, nil)
		call(t, "GET", thread, "teacher", nil, 200, nil)
		call(t, "POST", thread+"/replies", "teacher", map[string]string{"content": "Đối chiếu ví dụ đầu tiên."}, 201, nil)
		call(t, "GET", base+"/support-requests", "student", nil, 200, nil)
		call(t, "POST", base+"/support-requests/"+r.ID.String()+"/read", "student", nil, 201, nil)
		call(t, "PATCH", thread+"/status", "teacher", map[string]string{"status": "RESOLVED"}, 200, nil)
		call(t, "POST", base+"/tasks/"+task.ID.String()+"/difficulty", "student", map[string]string{"note": "Em vẫn cần trợ giúp"}, 201, nil)
	})
	t.Run("practice_completion_uses_server_evidence_and_updates_plan", func(t *testing.T) {
		plan := created.Plans[0]
		call(t, "POST", "/learning-plans/"+plan.ID.String()+"/tasks/"+plan.Tasks[0].ID.String()+"/complete", "student", nil, 400, nil)
		answers := []map[string]any{}
		for _, q := range analysis.PracticeSet.Questions {
			answers = append(answers, map[string]any{"questionId": q.ID, "selectedOptionIds": []string{"a"}})
		}
		call(t, "POST", setPath+"/submit", "student", map[string]any{"attemptId": active, "answers": answers}, 201, nil)
		var planView learning.Plan
		call(t, "GET", "/learning-plans/teacher/"+plan.ID.String(), "teacher", nil, 200, &planView)
		if planView.Status != "WAITING_REASSESSMENT" {
			t.Fatal(planView)
		}
		call(t, "GET", "/learning-plans/teacher/"+plan.ID.String()+"/improvement", "teacher", nil, 200, nil)
		call(t, "GET", "/learning-plans/"+plan.ID.String()+"/improvement", "student", nil, 200, nil)
	})
	t.Run("subject_report_cache_version_alert_dedup", func(t *testing.T) {
		var report struct {
			Version  string
			Students []struct {
				ID    uuid.UUID
				Level string
			}
		}
		reportPath := "/exams/" + examID.String() + "/subject-support"
		call(t, "GET", reportPath, "teacher", nil, 200, &report)
		if len(report.Students) != 1 || report.Students[0].Level != "HIGH" {
			t.Fatal(report)
		}
		call(t, "GET", reportPath, "teacher", nil, 200, nil)
		alert := learning.SupportAlert{StudentID: users["student"].ID, Audience: "STUDENT", Version: report.Version, Message: "Ôn lại quy tắc đạo hàm"}
		call(t, "POST", reportPath+"/alerts", "teacher", alert, 201, nil)
		var v struct{ AlreadySent bool }
		call(t, "POST", reportPath+"/alerts", "teacher", alert, 201, &v)
		if !v.AlreadySent {
			t.Fatal("duplicate alert")
		}
		alert.Version = strings.Repeat("0", 64)
		call(t, "POST", reportPath+"/alerts", "teacher", alert, 409, nil)
		call(t, "GET", "/exams/support/overview", "teacher", nil, 200, nil)
		call(t, "GET", "/learning-plans/teacher/report?classId="+cl.ID.String()+"&subjectId="+sub.ID.String(), "teacher", nil, 200, nil)
	})
	t.Run("scheduled_outbox_dedup", func(t *testing.T) {
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			at := time.Date(2026, 10, 16, 11, 0, 0, 0, time.UTC)
			if e := learning.ScheduleTx(tx, a, at); e != nil {
				return e
			}
			return learning.ScheduleTx(tx, a, at)
		}))
	})
	t.Run("submitted_practice_DB_immutable", func(t *testing.T) {
		e := store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Model(&learning.PracticeAttempt{}).Where("id=?", analysis.PracticeSet.AttemptID).Update("score", 0).Error
		})
		if e == nil {
			t.Fatal("DB allowed submitted mutation")
		}
	})
	t.Run("teacher_analysis_activity_and_practice_views", func(t *testing.T) {
		call(t, "GET", teacherPath, "teacher", nil, 200, nil)
		call(t, "POST", teacherPath, "teacher", nil, 201, nil)
		call(t, "POST", teacherPath+"/topic-suggestions", "teacher", nil, 201, nil)
		call(t, "POST", teacherPath+"/feedback", "teacher", learning.FeedbackInput{TargetKey: "SUMMARY", Reason: "UNCLEAR", ExpectedAnalysisVersion: analysis.Version}, 201, nil)
		base := "/exams/" + examID.String() + "/students/" + users["student"].ID.String() + "/attempts/" + attempt.String()
		call(t, "GET", base+"/study-activity", "teacher", nil, 200, nil)
		call(t, "GET", base+"/study-practice-attempts/"+analysis.PracticeSet.AttemptID.String(), "teacher", nil, 200, nil)
		call(t, "GET", setPath, "student", nil, 200, nil)
	})
	t.Run("review_publication_retains_last_comment", func(t *testing.T) {
		url := "/exams/" + examID.String() + "/students/" + users["student"].ID.String() + "/review"
		call(t, "PATCH", url, "teacher", map[string]string{"comment": "Nhận xét đã công bố", "status": "PUBLISHED"}, 200, nil)
		call(t, "PATCH", url, "teacher", map[string]string{"comment": "Bản nháp riêng mới", "status": "DRAFT"}, 200, nil)
		w := call(t, "GET", "/exam-attempts/"+attempt.String(), "student", nil, 200, nil)
		if strings.Contains(w.Body.String(), "Bản nháp riêng mới") || !strings.Contains(w.Body.String(), "Nhận xét đã công bố") {
			t.Fatal("draft comment isolation", w.Body)
		}
	})
	t.Run("insight_targeted_dedup_and_current_audience", func(t *testing.T) {
		in := learning.InsightAction{Kind: "ASSIGNMENT", StudentIDs: []uuid.UUID{users["student"].ID}, Title: "Luyện đạo hàm", Message: "Đối chiếu ví dụ", GroupLabel: "Nhóm cần hỗ trợ"}
		url := "/exams/" + examID.String() + "/class-report/actions"
		call(t, "POST", url, "teacher", in, 201, nil)
		var v struct{ AlreadySent bool }
		call(t, "POST", url, "teacher", in, 201, &v)
		if !v.AlreadySent {
			t.Fatal("duplicate insight action")
		}
		in.StudentIDs = append(in.StudentIDs, users["student2"].ID)
		call(t, "POST", url, "teacher", in, 404, nil)
	})
	t.Run("cohort_scope_suggestion_and_task_edit", func(t *testing.T) {
		plan := created.Plans[0]
		call(t, "POST", "/learning-plans/teacher/exams/"+examID.String()+"/suggestions", "teacher", map[string]any{"studentId": users["student"].ID, "objectiveId": baseline.ObjectiveID}, 201, nil)
		call(t, "GET", "/learning-plans/teacher/exams/"+examID.String(), "teacher", nil, 200, nil)
		call(t, "GET", "/learning-plans/teacher/scopes/"+cl.ID.String()+"/"+sub.ID.String(), "teacher", nil, 200, nil)
		call(t, "GET", "/learning-plans/teacher/cohorts/"+created.CohortID.String()+"/progress", "teacher", nil, 200, nil)
		call(t, "POST", "/learning-plans/teacher/cohorts/"+created.CohortID.String()+"/publish", "teacher", nil, 201, nil)
		call(t, "GET", "/learning-plans/teacher/"+plan.ID.String()+"/practice-preview", "teacher", nil, 200, nil)
		call(t, "GET", "/learning-plans/teacher/support-requests", "teacher", nil, 200, nil)
		call(t, "PATCH", "/learning-plans/teacher/tasks/"+plan.Tasks[0].ID.String(), "teacher", learning.TaskEdit{ExpectedVersion: 2, Reason: "Làm rõ yêu cầu", Description: g03ptr("Tự giải thích từng lựa chọn")}, 200, nil)
		call(t, "GET", "/learning-plans/"+plan.ID.String(), "student", nil, 200, nil)
	})
	makeFreshExam := func(t *testing.T, title string) uuid.UUID {
		t.Helper()
		items := []exams.ItemInput{}
		for i := 0; i < 2; i++ {
			fresh, e := bank.Save(ctx, a, ps["teacher"], uuid.Nil, questionbank.Input{SubjectID: &sub.ID, TopicID: topicID, Content: g03ptr(fmt.Sprintf("%s new question %d", title, i)), Type: g03ptr("SINGLE_CHOICE"), Difficulty: g03ptr("EASY"), Options: g03ptr([]questionbank.Option{{ID: "a", Label: "A", Text: "one"}, {ID: "b", Label: "B", Text: "zero"}}), CorrectOptionIDs: g03ptr([]string{"a"})})
			must(t, e)
			items = append(items, exams.ItemInput{QuestionID: fresh.ID, Points: 5, Order: i})
		}
		v, e := examService.Save(ctx, a, ps["teacher"], uuid.Nil, exams.Input{Title: title, SubjectID: sub.ID, ClassID: cl.ID, TermID: term.ID, Questions: items, Settings: exams.Settings{StartsAt: time.Now().Add(-time.Minute), EndsAt: time.Now().Add(time.Hour), DurationMinutes: 30, AttemptsAllowed: 1, ExamVersionCount: 1, ShowScoreImmediately: true, AnswerReleasePolicy: "AFTER_SUBMIT"}})
		must(t, e)
		id := uuid.MustParse(fmt.Sprint(v["id"]))
		_, e = examService.Publish(ctx, a, ps["teacher"], id)
		must(t, e)
		return id
	}
	submitFresh := func(t *testing.T, id uuid.UUID) {
		t.Helper()
		v, e := examService.Start(ctx, a, ps["student"], id, "")
		must(t, e)
		idAttempt := uuid.MustParse(fmt.Sprint(v["id"]))
		var qs []exams.Question
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			_, src, e := examService.LearningQuestionsTx(tx, ps["teacher"], id)
			qs = src
			return e
		}))
		answers := []exams.Answer{}
		for _, q := range qs {
			answers = append(answers, exams.Answer{QuestionID: q.QuestionID, SelectedOptionIDs: []string{"a"}})
		}
		_, e = examService.Submit(ctx, a, ps["student"], idAttempt, answers)
		must(t, e)
	}
	t.Run("reassessment_teacher_equivalence_CAS_and_retention", func(t *testing.T) {
		planID := created.Plans[0].ID
		url := "/learning-plans/teacher/" + planID.String()
		var plan learning.Plan
		call(t, "GET", url, "teacher", nil, 200, &plan)
		after := makeFreshExam(t, "After intervention")
		in := learning.AssignReassessment{ExamID: after, MinimumQuestions: 2, EquivalenceRationale: "Hai câu mới cùng mục tiêu và mức dễ", ExpectedPlanVersion: plan.Version}
		var r learning.Reassessment
		call(t, "POST", url+"/reassessments/AFTER", "teacher", in, 201, &r)
		call(t, "POST", url+"/reassessments/AFTER", "teacher", in, 409, nil)
		submitFresh(t, after)
		var profile struct {
			Reassessments []struct {
				ID         uuid.UUID
				Candidates []learning.Evidence
			}
		}
		call(t, "GET", url+"/improvement", "teacher", nil, 200, &profile)
		if len(profile.Reassessments) != 1 || len(profile.Reassessments[0].Candidates) == 0 {
			t.Fatal(profile)
		}
		review := learning.ReviewReassessment{EvidenceID: profile.Reassessments[0].Candidates[0].ID, EquivalenceConfirmed: false, Decision: "CONFIRMED", Reason: "Đối chiếu độ khó", ExpectedVersion: r.Version}
		call(t, "POST", url+"/reassessments/AFTER/review", "teacher", review, 400, nil)
		review.EquivalenceConfirmed = true
		call(t, "POST", url+"/reassessments/AFTER/review", "teacher", review, 201, nil)
		call(t, "POST", url+"/reassessments/AFTER/review", "teacher", review, 409, nil)
		call(t, "GET", url, "teacher", nil, 200, &plan)
		if plan.Status != "ACHIEVED" {
			t.Fatal(plan)
		}
		retention := makeFreshExam(t, "Retention new question set")
		in.ExamID = retention
		in.ExpectedPlanVersion = plan.Version
		call(t, "POST", url+"/reassessments/RETENTION", "teacher", in, 201, nil)
		call(t, "POST", url+"/reassessments/AFTER/review", "teacher", review, 409, nil)
	})
	t.Run("material_plan_prepare_read_gate_upgrade_completion", func(t *testing.T) {
		var prepared struct {
			AnalysisID    uuid.UUID
			PracticeSetID uuid.UUID
		}
		call(t, "POST", "/study-material-plans/teacher/exams/"+examID.String()+"/prepare", "teacher", map[string]any{"studentId": users["student"].ID, "materialId": material.ID}, 201, &prepared)
		var objectives []learning.Objective
		call(t, "GET", "/learning-plans/teacher/exams/"+examID.String()+"/objectives", "teacher", nil, 200, &objectives)
		var objective uuid.UUID
		for _, v := range objectives {
			if v.Granularity == "MATERIAL" {
				objective = v.ID
			}
		}
		var batch struct {
			Plans []struct {
				ID    uuid.UUID
				Tasks []learning.Task
			}
		}
		in := learning.PlanDraft{StudentIDs: []uuid.UUID{users["student"].ID}, ObjectiveID: objective, MaterialPreparationIDs: map[string]uuid.UUID{users["student"].ID.String(): prepared.AnalysisID}, Title: "Ôn từ PDF", Summary: "Ôn phần chưa đúng", SuccessCriteria: "Hoàn thành đọc và bài luyện", TargetAccuracyPercent: g03ptr(80), Tasks: []learning.TaskDraft{{Kind: "MATERIAL", Title: "Đọc PDF", MaterialID: &material.ID}, {Kind: "PRACTICE", Title: "Luyện từ PDF"}}}
		call(t, "POST", "/learning-plans/teacher/exams/"+examID.String(), "teacher", in, 201, &batch)
		plan := batch.Plans[0]
		base := "/learning-plans/teacher/" + plan.ID.String()
		call(t, "POST", base+"/upgrade-material", "teacher", nil, 201, nil)
		var pv learning.Plan
		call(t, "GET", base, "teacher", nil, 200, &pv)
		call(t, "POST", base+"/publish", "teacher", map[string]any{"expectedVersion": pv.Version}, 201, nil)
		var practice struct{ AttemptID uuid.UUID }
		practiceURL := "/study-practice-sets/" + prepared.PracticeSetID.String()
		call(t, "GET", practiceURL, "student", nil, 200, &practice)
		call(t, "POST", practiceURL+"/start", "student", map[string]any{"attemptId": practice.AttemptID, "mode": "HARD"}, 400, nil)
		studentURL := "/learning-plans/" + plan.ID.String() + "/tasks/" + plan.Tasks[0].ID.String()
		call(t, "POST", studentURL+"/start", "student", nil, 201, nil)
		call(t, "POST", studentURL+"/complete", "student", nil, 201, nil)
		call(t, "POST", practiceURL+"/start", "student", map[string]any{"attemptId": practice.AttemptID, "mode": "HARD"}, 201, nil)
		call(t, "GET", base, "teacher", nil, 200, &pv)
		call(t, "PATCH", base, "teacher", learning.PlanEdit{ExpectedVersion: pv.Version, Reason: "Sửa tên", Title: g03ptr("Ôn tập PDF có hướng dẫn")}, 200, &pv)
		call(t, "POST", base+"/cancel", "teacher", map[string]any{"expectedVersion": pv.Version, "reason": "Đổi lộ trình"}, 201, nil)
		call(t, "POST", studentURL+"/start", "student", nil, 409, nil)
	})
	t.Run("analysis_partial_unique_index_and_immutable_history", func(t *testing.T) {
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			for _, scope := range []string{"DOCUMENT", "STUDENT"} {
				row := learning.Analysis{ID: uuid.New(), ScopeType: scope, ExamID: examID, StudentID: users["student"].ID, ClassID: cl.ID, SubjectID: sub.ID, DocumentID: &material.ID, InputHash: "fixture", Report: json.RawMessage(`{}`), Version: 1, GeneratedAt: now, UpdatedAt: now}
				if e := tx.Create(&row).Error; e != nil {
					return e
				}
			}
			return nil
		}))
		duplicate := store.Within(ctx, a, func(tx *gorm.DB) error {
			row := learning.Analysis{ID: uuid.New(), ScopeType: "EXAM_ATTEMPT", AttemptID: &attempt, ExamID: examID, StudentID: users["student"].ID, ClassID: cl.ID, SubjectID: sub.ID, InputHash: "duplicate", Report: json.RawMessage(`{}`), Version: 1, GeneratedAt: now, UpdatedAt: now}
			return tx.Create(&row).Error
		})
		if duplicate == nil {
			t.Fatal("duplicate non-null attempt accepted")
		}

		e := store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Table("assessment_evidence").Where("id=?", baseline.ID).Update("correct_count", 2).Error
		})
		if e == nil {
			t.Fatal("evidence update allowed")
		}
	})
	t.Run("reminder_dedupe_and_cache_refresh_replay", func(t *testing.T) {
		at := time.Now().UTC().AddDate(0, 0, 8)
		learningService.Now = func() time.Time { return at }
		defer func() { learningService.Now = nil }()
		learningService.BeforeCommit = func(tx *gorm.DB, action string) error {
			if action == "reminder.send" {
				return errors.New("notification rollback fixture")
			}
			return nil
		}
		if _, e := learningService.Remind(ctx, a, at); e == nil {
			t.Fatal("notification fault acknowledged")
		}
		learningService.BeforeCommit = nil
		var wg sync.WaitGroup
		errs := make(chan error, 2)
		sent := make(chan int, 2)
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				r, e := learningService.Remind(ctx, a, at)
				if e == nil {
					sent <- r["sent"]
				}
				errs <- e
			}()
		}
		wg.Wait()
		close(errs)
		close(sent)
		total := 0
		for e := range errs {
			must(t, e)
		}
		for n := range sent {
			total += n
		}
		if total != 1 {
			t.Fatalf("sent %d reminders", total)
		}
		must(t, learningService.RefreshReports(ctx, a))
	})

	t.Run("baseline_and_review_parallel_CAS", func(t *testing.T) {
		var b learning.Baseline
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Where("student_id=? AND objective_id=?", users["student"].ID, baseline.ObjectiveID).Take(&b).Error
		}))
		var wg sync.WaitGroup
		results := make(chan error, 2)
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, e := learningService.SelectBaseline(ctx, a, ps["teacher"], examID, users["student"].ID, learning.BaselineInput{EvidenceID: baseline.ID, Reason: "Cập nhật mốc có đối chiếu", ExpectedVersion: b.Version})
				results <- e
			}()
		}
		wg.Wait()
		close(results)
		success, conflicts := 0, 0
		for e := range results {
			if e == nil {
				success++
			} else {
				var apiError *academic.Error
				if !errors.As(e, &apiError) || apiError.Status != 409 {
					t.Fatal(e)
				}
				conflicts++
			}
		}
		if success != 1 || conflicts != 1 {
			t.Fatal(success, conflicts)
		}
		reviewResults := make(chan error, 2)
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, e := learningService.Review(ctx, a, ps["teacher"], examID, users["student"].ID, attempt, learning.ReviewInput{TargetKey: "SUMMARY", Decision: "CONFIRMED", Reason: "Hai giáo viên mở cùng phiên bản", ExpectedVersion: 1, ExpectedAnalysisVersion: analysis.Version})
				reviewResults <- e
			}()
		}
		wg.Wait()
		close(reviewResults)
		success, conflicts = 0, 0
		for e := range reviewResults {
			if e == nil {
				success++
			} else {
				var policy *academic.Error
				if !errors.As(e, &policy) || policy.Status != 409 {
					t.Fatal(e)
				}
				conflicts++
			}
		}
		if success != 1 || conflicts != 1 {
			t.Fatal("review CAS", success, conflicts)
		}

	})
	t.Run("retry_parallel_keeps_single_active_attempt", func(t *testing.T) {
		var before int64
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Model(&learning.PracticeAttempt{}).Where("practice_set_id=?", analysis.PracticeSet.ID).Count(&before).Error
		}))
		var wg sync.WaitGroup
		results := make(chan error, 2)
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, e := learningService.MutatePractice(ctx, a, ps["student"], analysis.PracticeSet.ID, uuid.Nil, "retry", learning.PracticeInput{AttemptID: active, PracticeType: "SOURCE_REGION"})
				results <- e
			}()
		}
		wg.Wait()
		close(results)
		for e := range results {
			must(t, e)
		}
		var after int64
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Model(&learning.PracticeAttempt{}).Where("practice_set_id=?", analysis.PracticeSet.ID).Count(&after).Error
		}))
		if after != before+1 {
			t.Fatal("duplicate active attempt", before, after)
		}
	})

	t.Run("AI_source_revision_changes_during_provider_release_quota", func(t *testing.T) {
		provider.hook = func() {
			must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
				return tx.Model(&exams.Attempt{}).Where("id=?", attempt).Update("revision", gorm.Expr("revision+1")).Error
			}))
		}
		defer func() { provider.hook = nil }()
		call(t, "POST", path+"/retry", "student", nil, 409, nil)
		var reserved int64
		must(t, owner.Raw("SELECT coalesce(sum(reserved),0) FROM platform.quota_usage WHERE tenant_id=? AND resource='ai_tokens'", a.ID).Scan(&reserved).Error)
		if reserved != 0 {
			t.Fatal("AI quota reservation leaked", reserved)
		}
	})
	t.Run("AI_failure_fallback_keeps_submitted_snapshot_and_rejects_stale_review", func(t *testing.T) {
		provider.mode = "invalid"
		defer func() { provider.mode = "" }()
		var view struct {
			Version     int64
			Report      struct{ AIStatus string }
			PracticeSet struct{ ID uuid.UUID }
		}
		call(t, "POST", path+"/retry", "student", nil, 201, &view)
		if view.Report.AIStatus != "FALLBACK" || view.PracticeSet.ID != analysis.PracticeSet.ID {
			t.Fatal(view)
		}
		call(t, "PATCH", teacherPath+"/review", "teacher", learning.ReviewInput{TargetKey: "SUMMARY", Decision: "CONFIRMED", Reason: "Cũ", ExpectedVersion: 1, ExpectedAnalysisVersion: analysis.Version}, 409, nil)
	})
	t.Run("current_enrollment_revocation_blocks_plan_and_support_writes", func(t *testing.T) {
		_, e := ac.ClassMember(ctx, a, ps["admin"], cl.ID, users["student"].ID, false, true)
		must(t, e)
		call(t, "GET", "/learning-plans/"+created.Plans[0].ID.String(), "student", nil, 404, nil)
		call(t, "POST", "/learning-plans/"+created.Plans[0].ID.String()+"/tasks/"+created.Plans[0].Tasks[0].ID.String()+"/difficulty", "student", map[string]string{"note": "Không còn quyền"}, 404, nil)
		_, e = ac.ClassMember(ctx, a, ps["admin"], cl.ID, users["student"].ID, false, false)
		must(t, e)
	})

}

type g11Provider struct {
	hook func()
	mode string
}

func (p *g11Provider) Model() string          { return "g11-fixture" }
func (p *g11Provider) EmbeddingModel() string { return "g11-embedding-fixture" }
func (p *g11Provider) Embed(ctx context.Context, texts []string, query bool) ([][]float32, error) {
	return (&g10Provider{}).Embed(ctx, texts, query)
}
func (p *g11Provider) Generate(ctx context.Context, prompt string, schema any) (json.RawMessage, ai.Usage, error) {
	if p.hook != nil {
		p.hook()
	}
	if p.mode == "invalid" {
		return json.RawMessage(`{"summary":"invalid"}`), ai.Usage{Input: 20, Output: 20}, nil
	}
	if strings.Contains(prompt, "Viết activity") {
		return json.RawMessage(`{"activity":"Có hoạt động luyện tập được ghi nhận.","trend":"Chưa đủ dữ liệu kết luận xu hướng.","nextStep":"Đối chiếu với giáo viên và thử câu mới."}`), ai.Usage{Input: 20, Output: 20}, nil
	}
	if strings.Contains(prompt, "Trả lời câu hỏi của học sinh") {
		return g11QAOutput(prompt, schema)
	}
	if strings.Contains(prompt, "chỉ từ chính bài thi đã nộp") {
		return g11ExamOnlyOutput(prompt, schema)
	}
	marker := "\nNguồn:\n"
	parts := strings.Split(prompt, marker)
	if len(parts) != 2 {
		return nil, ai.Usage{}, fmt.Errorf("fixture source marker missing")
	}
	var chunks []ailearning.RAGChunk
	mustErr := json.Unmarshal([]byte(parts[1]), &chunks)
	if mustErr != nil || len(chunks) == 0 {
		return nil, ai.Usage{}, fmt.Errorf("fixture chunks missing")
	}
	start := strings.Index(parts[0], "{")
	var input map[string]json.RawMessage
	if e := json.Unmarshal([]byte(parts[0][start:]), &input); e != nil {
		return nil, ai.Usage{}, e
	}
	if _, ok := input["questions"]; ok && strings.Contains(prompt, "Đề xuất chủ đề ngắn") {
		var qs []struct {
			QuestionID uuid.UUID `json:"questionId"`
		}
		_ = json.Unmarshal(input["questions"], &qs)
		suggestions := []any{}
		for _, q := range qs {
			suggestions = append(suggestions, map[string]any{"questionId": q.QuestionID, "topicName": "Calculus grounded topic", "sourceReferences": []any{map[string]any{"materialId": chunks[0].MaterialID, "chunkIndex": chunks[0].Index, "excerpt": "The derivative of x is one."}}})
		}
		b, e := json.Marshal(map[string]any{"suggestions": suggestions})
		return b, ai.Usage{Input: 30, Output: 40}, e
	}
	// Reproduce the live Gemini rejection of the nested bounded study schema.
	// Report/practice publication must use a compatible generation schema,
	// while the service still validates the strict domain schema afterwards.
	encodedSchema, err := json.Marshal(schema)
	if err != nil {
		return nil, ai.Usage{}, err
	}
	if strings.Contains(string(encodedSchema), `"maxItems"`) || strings.Contains(string(encodedSchema), `"minItems"`) {
		return nil, ai.Usage{}, &ai.Error{Code: "AI_HTTP_400"}
	}
	var areas []struct {
		ID uuid.UUID `json:"id"`
	}
	if b, ok := input["topics"]; ok {
		_ = json.Unmarshal(b, &areas)
	} else {
		_ = json.Unmarshal(input["areas"], &areas)
	}
	rows := []any{}
	for _, a := range areas {
		rows = append(rows, map[string]any{"id": a.ID, "diagnosis": "Cần đối chiếu quy tắc với ví dụ trong tài liệu.", "reviewSummary": "The derivative of x is one. Áp dụng quy tắc và kiểm tra lại đáp án.", "keyPoints": []string{"Đối chiếu quy tắc đạo hàm"}, "sourceReferences": []any{map[string]any{"materialId": chunks[0].MaterialID, "chunkIndex": chunks[0].Index, "excerpt": "The derivative of x is one."}}, "questions": []any{map[string]any{"content": "Câu mới theo nguồn " + a.ID.String(), "options": []any{map[string]string{"id": "a", "label": "A", "text": "one"}, map[string]string{"id": "b", "label": "B", "text": "zero"}, map[string]string{"id": "c", "label": "C", "text": "two"}, map[string]string{"id": "d", "label": "D", "text": "three"}}, "correctOptionIds": []string{"a"}, "explanation": "The derivative of x is one, theo nguồn PDF."}}})
	}
	b, e := json.Marshal(map[string]any{"summary": "Có nội dung cần ôn tập theo nguồn, chưa thể kết luận mức thành thạo.", "areas": rows})
	return b, ai.Usage{Input: 30, Output: 40}, e
}

// g11ExamOnlyOutput answers the exam-only prompt the way a well-behaved model would:
// no citations, questions that refer to the student's own wrong questions.
func g11ExamOnlyOutput(prompt string, schema any) (json.RawMessage, ai.Usage, error) {
	encodedSchema, err := json.Marshal(schema)
	if err != nil {
		return nil, ai.Usage{}, err
	}
	if strings.Contains(string(encodedSchema), `"maxItems"`) || strings.Contains(string(encodedSchema), `"minItems"`) || strings.Contains(string(encodedSchema), "sourceReferences") {
		return nil, ai.Usage{}, &ai.Error{Code: "AI_HTTP_400"}
	}
	_, data, ok := strings.Cut(prompt, "Dữ liệu: ")
	if !ok {
		return nil, ai.Usage{}, fmt.Errorf("fixture exam data missing")
	}
	var input struct {
		Areas []struct {
			ID             uuid.UUID `json:"id"`
			WrongQuestions []struct {
				QuestionID uuid.UUID `json:"questionId"`
			} `json:"wrongQuestions"`
		} `json:"areas"`
	}
	if err := json.Unmarshal([]byte(data), &input); err != nil {
		return nil, ai.Usage{}, err
	}
	rows := []any{}
	for _, a := range input.Areas {
		rows = append(rows, map[string]any{
			"id": a.ID, "diagnosis": "Có thể bạn đã nhầm quy tắc đạo hàm với phép cộng.", "reviewSummary": "Đạo hàm của x theo x bằng 1; hãy tự giải thích từng bước.",
			"keyPoints": []string{"Quy tắc đạo hàm của x"}, "questionIds": []uuid.UUID{a.WrongQuestions[0].QuestionID},
			"questions": []any{map[string]any{"content": "Đạo hàm của 2x theo x là bao nhiêu? " + a.ID.String(), "options": []any{map[string]string{"id": "a", "label": "A", "text": "2"}, map[string]string{"id": "b", "label": "B", "text": "0"}, map[string]string{"id": "c", "label": "C", "text": "x"}, map[string]string{"id": "d", "label": "D", "text": "1"}}, "correctOptionIds": []string{"a"}, "explanation": "Hệ số được giữ nguyên nên đạo hàm của 2x bằng 2."}},
		})
	}
	b, err := json.Marshal(map[string]any{"summary": "Bạn cần ôn lại quy tắc đạo hàm cơ bản từ chính các câu đã sai.", "areas": rows})
	return b, ai.Usage{Input: 30, Output: 40}, err
}

// g11QAOutput plays a model answering from retrieved passages. Questions containing NOANSWER
// get an honest refusal; FORGED gets a citation that is not in the source.
func g11QAOutput(prompt string, schema any) (json.RawMessage, ai.Usage, error) {
	encodedSchema, err := json.Marshal(schema)
	if err != nil {
		return nil, ai.Usage{}, err
	}
	if strings.Contains(string(encodedSchema), `"maxItems"`) || strings.Contains(string(encodedSchema), `"minItems"`) {
		return nil, ai.Usage{}, &ai.Error{Code: "AI_HTTP_400"}
	}
	head, sources, ok := strings.Cut(prompt, "\nNguồn:\n")
	if !ok {
		return nil, ai.Usage{}, fmt.Errorf("fixture source marker missing")
	}
	var chunks []ailearning.RAGChunk
	if err := json.Unmarshal([]byte(sources), &chunks); err != nil || len(chunks) == 0 {
		return nil, ai.Usage{}, fmt.Errorf("fixture chunks missing")
	}
	// Only the new question (the last thing in the prompt) decides the reply, not the earlier turns.
	_, asked, _ := strings.Cut(head, "Câu hỏi của học sinh (JSON): ")
	var out map[string]any
	switch {
	case strings.Contains(asked, "NOANSWER"):
		out = map[string]any{"answerable": false, "answer": "Tôi đoán là 42.", "citations": []any{}}
	case strings.Contains(asked, "FORGED"):
		out = map[string]any{"answerable": true, "answer": "Đạo hàm của x bằng hai [1].", "citations": []any{map[string]any{"chunkIndex": chunks[0].Index, "excerpt": "The derivative of x is two, says nobody."}}}
	default:
		out = map[string]any{"answerable": true, "answer": "Đạo hàm của x bằng một [1].", "citations": []any{map[string]any{"chunkIndex": chunks[0].Index, "excerpt": "The derivative of x is one."}}}
	}
	b, err := json.Marshal(out)
	return b, ai.Usage{Input: 30, Output: 40}, err
}
