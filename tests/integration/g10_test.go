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
	"github.com/EStude-IUH/estude-backend/internal/modules/exams"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/modules/questionbank"
	"github.com/EStude-IUH/estude-backend/internal/modules/studycoach"
	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
	"github.com/EStude-IUH/estude-backend/internal/platform/aiqueue"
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

type g10Keyed struct {
	ailearning.GenerateInput
	Key string `json:"-"`
}
type g10Provider struct {
	mu    sync.Mutex
	calls int
	mode  string
	hook  func()
	// What the document Q&A sent to the model and searched for, newest last.
	qaPrompts, qaQueries []string
}

func (p *g10Provider) Model() string          { return "fixture-g10" }
func (p *g10Provider) EmbeddingModel() string { return "fixture-embedding-g10" }
func (p *g10Provider) Embed(ctx context.Context, texts []string, query bool) ([][]float32, error) {
	if query {
		p.mu.Lock()
		p.qaQueries = append(p.qaQueries, texts...)
		p.mu.Unlock()
	}
	out := make([][]float32, len(texts))
	for i := range out {
		out[i] = make([]float32, ai.Dimensions)
		out[i][0] = 1
	}
	return out, nil
}
func (p *g10Provider) GenerateWithOptions(ctx context.Context, prompt string, schema any, options ai.GenerationOptions) (json.RawMessage, ai.Usage, error) {
	encoded, _ := json.Marshal(schema)
	validOptions := options.MaxOutputTokens == 32768 && options.Timeout == 2*time.Minute
	if strings.HasPrefix(prompt, "Tạo đúng ") {
		validOptions = options.MaxOutputTokens == ai.MaxOutputTokens && options.Timeout == time.Minute
	}
	if strings.Contains(string(encoded), "maxItems") || strings.Contains(string(encoded), "minItems") || !validOptions {
		return nil, ai.Usage{}, &ai.Error{Code: "AI_HTTP_400"}
	}
	return p.Generate(ctx, prompt, schema)
}
func (p *g10Provider) Generate(ctx context.Context, prompt string, schema any) (json.RawMessage, ai.Usage, error) {
	p.mu.Lock()
	p.calls++
	count, mode, hook := p.calls, p.mode, p.hook
	p.mu.Unlock()
	if hook != nil {
		hook()
	}
	if strings.Contains(prompt, "Trả lời câu hỏi của học sinh") {
		p.mu.Lock()
		p.qaPrompts = append(p.qaPrompts, prompt)
		p.mu.Unlock()
		return g11QAOutput(prompt, schema)
	}
	if mode == "class" {
		return json.RawMessage(`{"headline":"Nhận xét kết quả ôn tập","summary":"Đây chỉ là kết quả của một bài thi; chưa đủ dữ liệu để kết luận chắc chắn về năng lực.","strengths":[],"concerns":[],"recommendations":[{"priority":"MEDIUM","title":"Ôn kiến thức cơ bản","action":"Đối chiếu cách giải với giáo viên."}],"lessonPlan":{"focus":"Đạo hàm","objective":"Nhận biết quy tắc đạo hàm","activities":["Đối chiếu ví dụ trong tài liệu"],"durationMinutes":15}}`), ai.Usage{Input: 50, Output: 100}, nil
	}
	if mode == "bundle" {
		return g10Bundle(), ai.Usage{Input: 50, Output: 100}, nil
	}
	if mode == "insight" {
		return json.RawMessage(`{"summary":"Kết quả ôn tập cho thấy kiến thức đang phát triển; cần thêm thực hành và đối chiếu với giáo viên."}`), ai.Usage{Input: 20, Output: 20}, nil
	}
	if mode == "timeout" {
		return nil, ai.Usage{}, &ai.Error{Code: "AI_NETWORK_ERROR", Retryable: true}
	}
	if mode == "invalid" {
		return json.RawMessage(`{"questions":[{"content":"bad"}]}`), ai.Usage{Input: 20, Output: 10}, nil
	}
	n := 1
	if strings.HasPrefix(prompt, "Tạo đúng ") {
		_, _ = fmt.Sscanf(prompt, "Tạo đúng %d câu hỏi", &n)
	}
	questions := []any{}
	excerpt := "The derivative of x is one."
	if mode == "invalid-source" {
		excerpt = "This quotation was not present in the source PDF."
	}
	for i := 0; i < n; i++ {
		text := fmt.Sprintf("What is the derivative of x? variation %d item %d", count, i)
		if mode == "duplicate" {
			text = "Identical question about derivatives"
		}
		questions = append(questions, map[string]any{"content": text, "type": "SINGLE_CHOICE", "difficulty": "EASY", "options": []any{map[string]any{"id": "a", "label": "A", "text": "one"}, map[string]any{"id": "b", "label": "B", "text": "zero"}}, "correctOptionIds": []string{"a"}, "explanation": "The source states this rule.", "source": map[string]any{"chunkIndex": 0, "excerpt": excerpt}})
	}
	out := map[string]any{"questions": questions}
	raw, _ := json.Marshal(out)
	return raw, ai.Usage{Input: 20, Output: 10}, nil
}
func g10PDF() []byte {
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	objects := []string{"<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [3 0 R] /Count 1 >>", "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>", "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>"}
	stream := "BT /F1 12 Tf 50 700 Td (The derivative of x is one. This is source evidence for a mathematics lesson.) Tj ET\n"
	objects = append(objects, fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(stream), stream))
	offsets := []int{0}
	for i, o := range objects {
		offsets = append(offsets, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(offsets))
	for _, o := range offsets[1:] {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer << /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets), xref)
	return b.Bytes()
}
func TestG10Learning(t *testing.T) {
	dsn := os.Getenv("ESTUDE_TEST_OWNER_URL")
	if dsn == "" {
		t.Skip("run scripts/test-g10.sh")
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
	a := provision(t, owner, "g10-a-"+uuid.NewString()[:8], "G10 A")
	b := provision(t, owner, "g10-b-"+uuid.NewString()[:8], "G10 B")
	u.User = url.UserPassword("estude_api", "local_api_password")
	db, e := database.Open(u.String())
	must(t, e)
	defer database.Close(db)
	store := tenancy.NewStore(db)
	cache, _, e := jobs.Redis(os.Getenv("ESTUDE_TEST_REDIS_URL"))
	must(t, e)
	defer cache.Close()
	cfg := config.Config{Environment: "development", JWTSecret: strings.Repeat("g10-jwt-", 5), JWTIssuer: "g10", JWTAudience: "school", AccessTTL: time.Hour, SessionTTL: time.Hour}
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
		l, e := auth.Login(ctx, a, role, name, password, "g10", "127.0.0.1")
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
	year, e := ac.SaveYear(ctx, a, ps["admin"], uuid.Nil, academic.YearInput{Name: g03ptr("G10 Year"), StartsAt: g03ptr(format(start)), EndsAt: g03ptr(format(end)), Status: g03ptr("ACTIVE"), Terms: []academic.Dates{{StartsAt: format(start), EndsAt: format(mid)}, {StartsAt: format(mid.AddDate(0, 0, 1)), EndsAt: format(end)}}}, false)
	must(t, e)
	sub, e := ac.SaveSubject(ctx, a, ps["admin"], uuid.Nil, academic.SubjectInput{Code: g03ptr("G10-MATH"), Name: g03ptr("Mathematics"), VietnameseName: g03ptr("Toán học")}, false)
	must(t, e)
	cl, e := ac.SaveClass(ctx, a, ps["admin"], uuid.Nil, academic.ClassInput{AcademicYearID: &year.ID, Code: g03ptr("G10-10A1"), Name: g03ptr("Lớp G10")}, false)
	must(t, e)
	_, e = ac.SaveAssignment(ctx, a, ps["admin"], uuid.Nil, academic.AssignmentInput{ClassID: &cl.ID, SubjectID: &sub.ID, TeacherID: g03ptr(users["teacher"].ID)}, false)
	must(t, e)
	backend, e := storage.NewS3(os.Getenv("ESTUDE_TEST_S3_URL"), os.Getenv("ESTUDE_TEST_S3_URL"), "g01-fixture", "us-east-1", "S3RVER", "S3RVER")
	must(t, e)
	files := &storage.Service{Store: store, Backend: backend}
	bank := &questionbank.Service{Store: store, Storage: files}
	provider := &g10Provider{}
	svc := &ailearning.Service{Store: store, Storage: files, Bank: bank, Provider: provider}
	contentService := &content.Service{Store: store, Storage: files}
	studyService := &studycoach.Service{Store: store, Storage: files, Provider: provider, AI: svc, InsightsEnabled: true}
	router := (&httpapi.Server{Config: cfg, DB: db, Redis: cache, Tenants: store, Identity: auth, Storage: files, Academic: ac, QuestionBank: bank, AILearning: svc, StudyCoach: studyService}).Router()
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
		if key, ok := body.(g10Keyed); ok {
			req.Header.Set("Idempotency-Key", key.Key)
		}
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
	pdf := g10PDF()
	upload, e := contentService.Upload(ctx, a, ps["teacher"], "library", uuid.Nil, content.UploadInput{FileName: "synthetic-calculus.pdf", ContentType: "application/pdf", FileSize: int64(len(pdf))})
	must(t, e)
	put, e := http.NewRequest("PUT", upload.UploadURL, bytes.NewReader(pdf))
	must(t, e)
	put.Header.Set("Content-Type", "application/pdf")
	resp, e := http.DefaultClient.Do(put)
	must(t, e)
	_ = resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatal(resp.StatusCode)
	}
	material, e := contentService.Confirm(ctx, a, ps["teacher"], upload.Material.ID)
	must(t, e)
	input := ailearning.GenerateInput{MaterialID: material.ID, SubjectID: &sub.ID, QuestionType: "SINGLE_CHOICE", Difficulty: "EASY", Quantity: 1, IncludeExplanation: true}
	gen := func(tb *testing.T, key string) []ailearning.Question {
		tb.Helper()
		var qs []ailearning.Question
		w := request("POST", "/ai-questions/generate", "teacher", g10Keyed{input, key}, a)
		if w.Code != 201 {
			_, err := svc.Generate(ctx, a, ps["teacher"], input, uuid.NewString(), uuid.Nil)
			tb.Fatalf("generate: %s direct error: %+v", w.Body, err)
		}
		var env struct{ Data []ailearning.Question }
		must(tb, json.Unmarshal(w.Body.Bytes(), &env))
		qs = env.Data
		if len(qs) != 1 {
			tb.Fatal(qs)
		}
		return qs
	}
	quota := func(tb *testing.T) (int64, int64) {
		var q struct{ Used, Reserved int64 }
		must(tb, owner.Raw("SELECT used,reserved FROM platform.quota_usage WHERE tenant_id=? AND resource='ai_tokens'", a.ID).Scan(&q).Error)
		return q.Used, q.Reserved
	}
	count := func(tb *testing.T, table string) int64 {
		var n int64
		must(tb, store.Within(ctx, a, func(tx *gorm.DB) error { return tx.Table(table).Count(&n).Error }))
		return n
	}
	setMode := func(mode string, hook func()) {
		provider.mu.Lock()
		provider.mode = mode
		provider.hook = hook
		provider.mu.Unlock()
	}
	var q ailearning.Question
	t.Run("settings_permissions_validation_and_teacher_fallback", func(t *testing.T) {
		call(t, "GET", "/ai-question-settings/system", "admin", nil, 200, nil)
		call(t, "GET", "/ai-question-settings/system", "teacher", nil, 403, nil)
		call(t, "PUT", "/ai-question-settings/system", "admin", map[string]any{"levels": []any{}, "maxQuestionsPerGeneration": 201}, 400, nil)
		levels := []map[string]string{{"code": "EASY", "label": "Dễ", "description": "Nhận biết"}, {"code": "MEDIUM", "label": "Vừa", "description": "Áp dụng"}, {"code": "HARD", "label": "Khó", "description": "Phân tích"}}
		call(t, "PUT", "/ai-question-settings/system", "admin", map[string]any{"levels": levels, "maxQuestionsPerGeneration": 20}, 200, nil)
		call(t, "PUT", "/ai-question-settings/me", "teacher", map[string]any{"defaultQuantity": 21}, 400, nil)
		call(t, "PUT", "/ai-question-settings/me", "teacher", map[string]any{"levels": []any{}, "defaultQuantity": 3}, 200, nil)
		call(t, "GET", "/ai-question-settings/me", "teacher", nil, 200, nil)
		call(t, "GET", "/ai-question-settings/me", "student", nil, 403, nil)
	})
	t.Run("tenant_owner_and_source_permission_before_external_work", func(t *testing.T) {
		call(t, "POST", "/ai-questions/generate", "student", input, 403, nil)
		call(t, "POST", "/ai-questions/generate", "other", input, 404, nil)
		bad := input
		bad.MaterialID = uuid.New()
		call(t, "POST", "/ai-questions/generate", "teacher", bad, 404, nil)
		bad = input
		bad.SubjectID = nil
		call(t, "POST", "/ai-questions/generate", "teacher", bad, 400, nil)
		w := request("POST", "/ai-questions/generate", "teacher", input, b)
		if w.Code != 401 {
			t.Fatal(w.Code, w.Body)
		}
		provider.mu.Lock()
		defer provider.mu.Unlock()
		if provider.calls != 0 {
			t.Fatal("unauthorized provider calls")
		}
	})
	t.Run("real_pdf_vector_retrieval_pending_output_and_idempotent_request", func(t *testing.T) {
		q = gen(t, "first-operation")[0]
		if q.Source.Page != 1 || q.Source.Excerpt != "The derivative of x is one." || q.SubjectName != "Toán học" || q.Status != "PENDING" {
			t.Fatal(q)
		}
		if count(t, "questions") != 0 || count(t, "ai_document_chunks") != 1 {
			t.Fatal("pending content escaped or index missing")
		}
		replay := gen(t, "first-operation")
		if replay[0].ID != q.ID || count(t, "generated_questions") != 1 {
			t.Fatal("request replay duplicated output")
		}
		changed := input
		changed.LearningObjective = "different"
		call(t, "POST", "/ai-questions/generate", "teacher", g10Keyed{changed, "first-operation"}, 409, nil)
		used, reserved := quota(t)
		if used < 30 || reserved != 0 {
			t.Fatal(used, reserved)
		}
	})
	t.Run("draft_CAS_edit_and_reject_rules", func(t *testing.T) {
		call(t, "GET", "/ai-questions/draft", "teacher", nil, 200, nil)
		save := map[string]any{"form": input, "questionIds": []uuid.UUID{q.ID}, "edits": []any{}, "expectedVersion": 0}
		call(t, "POST", "/ai-questions/draft", "teacher", save, 201, nil)
		call(t, "POST", "/ai-questions/draft", "teacher", save, 409, nil)
		var draft map[string]json.RawMessage
		call(t, "GET", "/ai-questions/draft", "teacher", nil, 200, &draft)
		if string(draft["version"]) != "1" {
			t.Fatal(draft)
		}
		call(t, "PATCH", "/ai-questions/"+q.ID.String(), "other", map[string]any{"content": "Cannot edit another teacher"}, 404, nil)
		call(t, "PATCH", "/ai-questions/"+q.ID.String(), "teacher", map[string]any{"correctOptionIds": []string{"bad"}}, 400, nil)
		call(t, "PATCH", "/ai-questions/"+q.ID.String(), "teacher", map[string]any{"content": "Teacher reviewed: derivative of x?", "expectedRevision": 1}, 200, &q)
		if q.Source.Verification != "TEACHER_EDITED" {
			t.Fatal(q)
		}
		call(t, "PATCH", "/ai-questions/"+q.ID.String(), "teacher", map[string]any{"content": "stale version edit", "expectedRevision": 1}, 409, nil)
	})
	t.Run("approve_via_bank_atomic_and_parallel_idempotency", func(t *testing.T) {
		before := count(t, "questions")
		svc.BeforePublish = func(*gorm.DB) error { return errors.New("injected rollback") }
		call(t, "POST", "/ai-questions/"+q.ID.String()+"/approve", "teacher", map[string]any{}, 500, nil)
		if count(t, "questions") != before {
			t.Fatal("partial bank insert")
		}
		svc.BeforePublish = nil
		var wg sync.WaitGroup
		codes := make(chan int, 2)
		for range 2 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				codes <- request("POST", "/ai-questions/"+q.ID.String()+"/approve", "teacher", map[string]any{}, a).Code
			}()
		}
		wg.Wait()
		close(codes)
		for code := range codes {
			if code != 201 {
				t.Fatal(code)
			}
		}
		if count(t, "questions") != before+1 {
			t.Fatal("approval duplicated bank row")
		}
		call(t, "PATCH", "/ai-questions/"+q.ID.String(), "teacher", map[string]any{"content": "Cannot change approved"}, 409, nil)
		call(t, "POST", "/ai-questions/"+q.ID.String()+"/reject", "teacher", nil, 409, nil)
	})
	t.Run("bulk_approval_rolls_back_all_and_duplicate_ids_rejected", func(t *testing.T) {
		q1 := gen(t, "bulk-1")[0]
		q2 := gen(t, "bulk-2")[0]
		call(t, "POST", "/ai-questions/"+q2.ID.String()+"/reject", "teacher", nil, 201, nil)
		before := count(t, "questions")
		call(t, "POST", "/ai-questions/approve-bulk", "teacher", map[string]any{"questionIds": []uuid.UUID{q1.ID, q2.ID}}, 409, nil)
		if count(t, "questions") != before {
			t.Fatal("bulk committed partial")
		}
		call(t, "POST", "/ai-questions/approve-bulk", "teacher", map[string]any{"questionIds": []uuid.UUID{q1.ID, q1.ID}}, 400, nil)
		call(t, "POST", "/ai-questions/approve-bulk", "teacher", map[string]any{"questionIds": []uuid.UUID{q1.ID}}, 201, nil)
	})
	t.Run("regenerate_changes_pending_revision_without_new_row", func(t *testing.T) {
		old := gen(t, "regenerate-source")[0]
		before := count(t, "generated_questions")
		var fresh ailearning.Question
		call(t, "POST", "/ai-questions/"+old.ID.String()+"/regenerate", "teacher", nil, 201, &fresh)
		if fresh.ID != old.ID || fresh.Revision != old.Revision+1 || fresh.Content == old.Content || count(t, "generated_questions") != before {
			t.Fatal(fresh)
		}
	})
	t.Run("invalid_output_timeout_and_commit_failure_release_reservation", func(t *testing.T) {
		for _, mode := range []string{"invalid", "timeout", "rollback"} {
			used, _ := quota(t)
			before := count(t, "generated_questions")
			setMode(mode, nil)
			status := 503
			if mode == "rollback" {
				status = 500
				svc.BeforePublish = func(*gorm.DB) error { return errors.New("injected generation failure") }
			}
			call(t, "POST", "/ai-questions/generate", "teacher", g10Keyed{input, "failure-" + mode}, status, nil)
			svc.BeforePublish = nil
			setMode("", nil)
			after, reserved := quota(t)
			if used != after || reserved != 0 || count(t, "generated_questions") != before {
				t.Fatal("failed operation leaked quota or output", mode, used, after, reserved)
			}
		}
	})
	t.Run("source_retry_settles_all_usage_and_replay_does_not_charge_again", func(t *testing.T) {
		defer setMode("", nil)
		before := count(t, "generated_questions")
		var calls atomic.Int32
		var hook func()
		hook = func() {
			if calls.Add(1) == 1 {
				setMode("", hook)
			}
		}
		setMode("invalid-source", hook)
		var questions []ailearning.Question
		call(t, "POST", "/ai-questions/generate", "teacher", g10Keyed{input, "source-retry-success"}, 201, &questions)
		if calls.Load() != 2 || len(questions) != 1 || count(t, "generated_questions") != before+1 {
			t.Fatal("retry did not publish exactly one valid question", calls.Load(), questions)
		}
		var operation ailearning.Operation
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Where("client_key=?", "source-retry-success").Take(&operation).Error
		}))
		if operation.Status != "COMPLETED" || operation.InputTokens != 40 || operation.OutputTokens != 20 {
			t.Fatal("discarded response usage not included", operation.InputTokens, operation.OutputTokens)
		}
		used, reserved := quota(t)
		call(t, "POST", "/ai-questions/generate", "teacher", g10Keyed{input, "source-retry-success"}, 201, nil)
		after, remaining := quota(t)
		if reserved != 0 || remaining != 0 || after != used || calls.Load() != 2 || count(t, "generated_questions") != before+1 {
			t.Fatal("retry replay leaked quota or repeated generation")
		}
		setMode("invalid-source", func() { calls.Add(1) })
		call(t, "POST", "/ai-questions/generate", "teacher", g10Keyed{input, "source-retry-exhausted"}, 503, nil)
		after, remaining = quota(t)
		if calls.Load() != 4 || after != used || remaining != 0 || count(t, "generated_questions") != before+1 {
			t.Fatal("exhausted source retries leaked quota or invalid questions")
		}
	})
	t.Run("large_generation_batches_replay_and_atomic_failure", func(t *testing.T) {
		// Match the production school's plan so a conservative multi-batch
		// reservation can fit; this test exercises batching rather than quotas.
		must(t, owner.Exec("UPDATE platform.tenant_subscriptions SET plan_id=(SELECT id FROM platform.plans WHERE code='premium') WHERE tenant_id=?", a.ID).Error)
		large := input
		before := count(t, "generated_questions")
		var calls atomic.Int32
		for _, quantity := range []int{6, 11, 20} {
			large.Quantity = quantity
			calls.Store(0)
			setMode("", func() { calls.Add(1) })
			key := fmt.Sprintf("large-generation-%d", quantity)
			var questions []ailearning.Question
			call(t, "POST", "/ai-questions/generate", "teacher", g10Keyed{large, key}, 201, &questions)
			before += int64(quantity)
			expectedCalls := int32((quantity + 4) / 5)
			if len(questions) != quantity || calls.Load() != expectedCalls || count(t, "generated_questions") != before {
				t.Fatal("large generation incomplete", quantity, len(questions), calls.Load())
			}
			call(t, "POST", "/ai-questions/generate", "teacher", g10Keyed{large, key}, 201, nil)
			if calls.Load() != expectedCalls || count(t, "generated_questions") != before {
				t.Fatal("large replay called provider or duplicated output")
			}
		}
		used, reserved := quota(t)
		if reserved != 0 {
			t.Fatal("successful generation retained reservation")
		}
		calls.Store(0)
		setMode("", func() {
			if calls.Add(1) == 1 {
				setMode("invalid", nil)
			}
		})
		call(t, "POST", "/ai-questions/generate", "teacher", g10Keyed{large, "large-failure"}, 503, nil)
		after, reserved := quota(t)
		if after != used || reserved != 0 || count(t, "generated_questions") != before {
			t.Fatal("later batch failure leaked quota or partial questions")
		}
		setMode("", nil)
	})

	t.Run("durable_200_question_job_checkpoints_retries_and_resume", func(t *testing.T) {
		call(t, "PUT", "/ai-question-settings/system", "admin", map[string]any{"maxQuestionsPerGeneration": 200}, 200, nil)
		defer call(t, "PUT", "/ai-question-settings/system", "admin", map[string]any{"maxQuestionsPerGeneration": 20}, 200, nil)
		defer setMode("", nil)
		before := count(t, "generated_questions")
		bulk := input
		bulk.Quantity = 200
		var job ailearning.QuestionJob
		var calls atomic.Int32
		setMode("", func() { calls.Add(1) })
		call(t, "POST", "/ai-questions/jobs", "teacher", g10Keyed{bulk, "durable-200"}, 202, &job)
		var replay ailearning.QuestionJob
		call(t, "POST", "/ai-questions/jobs", "teacher", g10Keyed{bulk, "durable-200"}, 202, &replay)
		if job.ID != replay.ID || calls.Load() != 0 || job.Status != "QUEUED" {
			t.Fatal("enqueue was not immediate and idempotent")
		}
		changed := bulk
		changed.Quantity = 199
		call(t, "POST", "/ai-questions/jobs", "teacher", g10Keyed{changed, "durable-200"}, 409, nil)
		call(t, "GET", "/ai-questions/jobs/"+job.ID.String(), "other", nil, 404, nil)
		call(t, "GET", "/ai-questions/jobs", "student", nil, 403, nil)
		get := func() ailearning.QuestionJob {
			v, e := svc.GetQuestionJob(ctx, a, ps["teacher"], job.ID, false)
			must(t, e)
			return v
		}
		event := func() jobs.Event {
			live := get()
			var ev jobs.Event
			must(t, store.Within(ctx, a, func(tx *gorm.DB) error { return tx.Where("operation_id=?", live.DispatchID).Take(&ev).Error }))
			return ev
		}
		// Use the production worker role and a fresh Service for every batch: no
		// in-memory state or request context may be needed to continue the job.
		workerURL := *u
		workerURL.User = url.UserPassword("estude_worker", "local_worker_password")
		workerDB, e := database.Open(workerURL.String())
		must(t, e)
		defer database.Close(workerDB)
		workerStore := tenancy.NewStore(workerDB)
		run := func(ev jobs.Event) {
			worker := &ailearning.Service{Store: workerStore, Storage: files, Provider: provider}
			payload, err := json.Marshal(jobs.Reference{TenantID: a.ID, EventID: ev.ID, Version: 1, OperationID: ev.OperationID})
			must(t, err)
			consumer := &jobs.Consumer{Store: workerStore, ExternalHandlers: map[string]jobs.ExternalHandler{ailearning.QuestionGeneration: worker.HandleQuestionGeneration}}
			must(t, consumer.ProcessTask(ctx, asynq.NewTask(jobs.TaskType, payload)))
		}
		first := event()
		run(first)
		run(first)
		live := get()
		if live.Completed != 5 || len(live.Questions) != 5 || calls.Load() != 1 {
			t.Fatal("checkpoint or duplicate event failed", live.Completed, calls.Load())
		}
		setMode("timeout", func() { calls.Add(1) })
		for i := 0; i < 3; i++ {
			run(event())
		}
		live = get()
		if live.Status != "FAILED" || live.Completed != 5 || len(live.Questions) != 5 || calls.Load() != 4 {
			t.Fatal("retry exhaustion lost completed batches", live.Status, live.Completed, calls.Load())
		}
		call(t, "POST", "/ai-questions/jobs/"+job.ID.String()+"/retry", "teacher", nil, 200, &live)
		if live.Completed != 5 || live.Status != "QUEUED" {
			t.Fatal("resume reset progress")
		}
		setMode("", func() { calls.Add(1) })
		for i := 0; i < 39; i++ {
			run(event())
		}
		live = get()
		if live.Status != "READY" || live.Completed != 200 || len(live.Questions) != 200 || calls.Load() != 43 || count(t, "generated_questions") != before+200 {
			t.Fatal("200-question job incomplete", live.Status, live.Completed, len(live.Questions), calls.Load())
		}
		_, reserved := quota(t)
		if reserved != 0 {
			t.Fatal("job leaked reservations")
		}
		call(t, "POST", "/ai-questions/jobs", "teacher", g10Keyed{bulk, "durable-200"}, 202, &replay)
		if replay.Status != "READY" || len(replay.Questions) != 200 || calls.Load() != 43 {
			t.Fatal("completed enqueue replay lost saved results")
		}

		// The full result can be drafted and approved, beyond the old 100-row limit.
		ids := make([]string, 0, 200)
		for _, q := range live.Questions {
			ids = append(ids, q.ID.String())
		}
		var draft struct {
			Version int64 `json:"version"`
		}
		call(t, "GET", "/ai-questions/draft", "teacher", nil, 200, &draft)
		call(t, "POST", "/ai-questions/draft", "teacher", map[string]any{"form": bulk, "questionIds": ids, "edits": []any{}, "expectedVersion": draft.Version}, 201, nil)
		call(t, "POST", "/ai-questions/approve-bulk", "teacher", map[string]any{"questionIds": ids}, 201, nil)
		call(t, "GET", "/ai-questions/jobs/"+job.ID.String(), "teacher", nil, 200, &live)
		for _, q := range live.Questions {
			if q.Status != "APPROVED" {
				t.Fatal("job returned stale review state")
			}
		}
	})

	t.Run("question_job_waiting_for_slot_does_not_spend_an_attempt", func(t *testing.T) {
		job, e := svc.CreateQuestionJob(ctx, a, ps["teacher"], input, uuid.NewString())
		must(t, e)
		var ev jobs.Event
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error { return tx.Where("operation_id=?", job.DispatchID).Take(&ev).Error }))
		queue := aiqueue.New(store, aiqueue.Config{Concurrency: 1, MaxWait: 100 * time.Millisecond, BackgroundWait: 100 * time.Millisecond, OwnerLimit: 3, Poll: 10 * time.Millisecond})
		lease, e := queue.Acquire(ctx, a, aiqueue.Request{Owner: uuid.New(), Kind: "TEST_HOLDER", Lane: aiqueue.Interactive, Hold: time.Minute})
		must(t, e)
		worker := &ailearning.Service{Store: store, Storage: files, Provider: provider, Queue: queue}
		err := worker.HandleQuestionGeneration(ctx, a, ev)
		lease.Release()
		var busy *aiqueue.BusyError
		if !errors.As(err, &busy) {
			t.Fatal("expected queue wait", err)
		}
		live, e := svc.GetQuestionJob(ctx, a, ps["teacher"], job.ID, false)
		must(t, e)
		if live.Status != "QUEUED" || live.Attempts != 0 || live.DispatchID != job.DispatchID {
			t.Fatal("slot contention consumed a batch attempt")
		}
		must(t, worker.HandleQuestionGeneration(ctx, a, ev))
		live, e = svc.GetQuestionJob(ctx, a, ps["teacher"], job.ID, false)
		must(t, e)
		if live.Status != "READY" {
			t.Fatal("job did not continue after slot was released")
		}
	})
	t.Run("question_job_recovery_fences_late_publication_and_commit_failure", func(t *testing.T) {
		defer setMode("", nil)
		makeJob := func() ailearning.QuestionJob {
			v, e := svc.CreateQuestionJob(ctx, a, ps["teacher"], input, uuid.NewString())
			must(t, e)
			return v
		}
		getEvent := func(j ailearning.QuestionJob) jobs.Event {
			var ev jobs.Event
			must(t, store.Within(ctx, a, func(tx *gorm.DB) error { return tx.Where("operation_id=?", j.DispatchID).Take(&ev).Error }))
			return ev
		}
		job := makeJob()
		oldEvent := getEvent(job)
		before := count(t, "generated_questions")
		setMode("", func() {
			must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
				return tx.Model(&ailearning.QuestionJob{}).Where("id=?", job.ID).Update("lease_until", time.Now().Add(-time.Second)).Error
			}))
			must(t, svc.RecoverQuestionJobs(ctx, a))
		})
		must(t, svc.HandleQuestionGeneration(ctx, a, oldEvent))
		setMode("", nil)
		live, e := svc.GetQuestionJob(ctx, a, ps["teacher"], job.ID, false)
		must(t, e)
		if live.Status != "QUEUED" || live.Completed != 0 || count(t, "generated_questions") != before {
			t.Fatal("expired worker published")
		}
		must(t, svc.HandleQuestionGeneration(ctx, a, oldEvent))
		must(t, svc.HandleQuestionGeneration(ctx, a, getEvent(live)))
		live, e = svc.GetQuestionJob(ctx, a, ps["teacher"], job.ID, false)
		must(t, e)
		if live.Status != "READY" || live.Completed != 1 || count(t, "generated_questions") != before+1 {
			t.Fatal("recovery did not resume")
		}
		job = makeJob()
		before = count(t, "generated_questions")
		svc.BeforePublish = func(*gorm.DB) error { return errors.New("injected publication failure") }
		must(t, svc.HandleQuestionGeneration(ctx, a, getEvent(job)))
		svc.BeforePublish = nil
		live, e = svc.GetQuestionJob(ctx, a, ps["teacher"], job.ID, false)
		must(t, e)
		if live.Status != "FAILED" || live.Completed != 0 || count(t, "generated_questions") != before {
			t.Fatal("publication failure committed partial results")
		}
		// A lost/archived transport event is replaced after a stale queued interval.
		job = makeJob()
		oldDispatch := job.DispatchID
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Model(&ailearning.QuestionJob{}).Where("id=?", job.ID).Update("updated_at", time.Now().Add(-11*time.Minute)).Error
		}))
		must(t, svc.RecoverQuestionJobs(ctx, a))
		live, e = svc.GetQuestionJob(ctx, a, ps["teacher"], job.ID, false)
		must(t, e)
		if live.DispatchID == oldDispatch {
			t.Fatal("stale queued job was stranded")
		}
		must(t, svc.HandleQuestionGeneration(ctx, a, getEvent(live)))
	})
	t.Run("AI_cross_tenant_distinct_fact_cannot_ground_A_output", func(t *testing.T) {
		var user identity.User
		must(t, store.Within(ctx, b, func(tx *gorm.DB) error {
			var e error
			user, e = identity.CreateUser(tx, "B teacher", "b.teacher", password, "TEACHER")
			if e != nil {
				return e
			}
			return tx.Model(&user).Update("must_change_password", false).Error
		}))
		login, e := auth.Login(ctx, b, "teacher", "b.teacher", password, "g10-b", "127.0.0.1")
		must(t, e)
		actor, e := auth.Authenticate(ctx, b, login.AccessToken)
		must(t, e)
		session, e := contentService.Upload(ctx, b, actor, "library", uuid.Nil, content.UploadInput{FileName: "tenant-b-private.pdf", ContentType: "application/pdf", FileSize: int64(len(pdf))})
		must(t, e)
		req, e := http.NewRequest("PUT", session.UploadURL, bytes.NewReader(pdf))
		must(t, e)
		req.Header.Set("Content-Type", "application/pdf")
		response, e := http.DefaultClient.Do(req)
		must(t, e)
		_ = response.Body.Close()
		_, e = contentService.Confirm(ctx, b, actor, session.Material.ID)
		must(t, e)
		must(t, store.Within(ctx, b, func(tx *gorm.DB) error {
			return tx.Exec("INSERT INTO ai_document_chunks(id,material_id,owner_id,source_hash,model,dimensions,index_version,chunk_index,page,content,content_hash,embedding) VALUES(?,?,?,?,?,768,?,0,1,?,?,?::extensions.vector)", uuid.New(), session.Material.ID, user.ID, ai.Digest(pdf), provider.EmbeddingModel(), ai.IndexVersion, "TENANT_B_SECRET_FACT: this fact must not appear in A output", ai.Digest([]byte("B secret")), "[1,"+strings.Repeat("0,", 766)+"0]").Error
		}))
		generated := gen(t, "private-fact-check")[0]
		if strings.Contains(generated.Source.Excerpt, "TENANT_B_SECRET_FACT") {
			t.Fatal("foreign source citation leaked")
		}
		bad := input
		bad.MaterialID = session.Material.ID
		call(t, "POST", "/ai-questions/generate", "teacher", bad, 404, nil)
	})
	t.Run("late_worker_fenced_and_expired_operations_recovered", func(t *testing.T) {
		before := count(t, "generated_questions")
		used, _ := quota(t)
		setMode("", func() {
			must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
				return tx.Model(&ailearning.Operation{}).Where("status='RUNNING'").Updates(map[string]any{"lease_token": uuid.New(), "lease_until": time.Now().UTC().Add(-time.Second)}).Error
			}))
		})
		call(t, "POST", "/ai-questions/generate", "teacher", g10Keyed{input, "lost-lease"}, 409, nil)
		setMode("", nil)
		must(t, svc.Recover(ctx, a))
		after, reserved := quota(t)
		if used != after || reserved != 0 || count(t, "generated_questions") != before {
			t.Fatal("fenced worker published or leaked quota")
		}
		must(t, svc.Recover(ctx, a))
	})
	t.Run("tenant_vector_table_isolation_and_runtime_ddl_denied", func(t *testing.T) {
		must(t, store.Within(ctx, b, func(tx *gorm.DB) error {
			var n int64
			if e := tx.Table("ai_document_chunks").Count(&n).Error; e != nil {
				return e
			}
			if n != 1 {
				return errors.New("missing B vector fixture")
			}
			return nil
		}))
		if e := store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Exec("SELECT count(*) FROM \"" + b.SchemaName + "\".ai_document_chunks").Error
		}); e == nil {
			t.Fatal("foreign schema query permitted")
		}
		if e := store.Within(ctx, a, func(tx *gorm.DB) error { return tx.Exec("DELETE FROM ai_audits").Error }); e == nil {
			t.Fatal("mutable AI audit")
		}
	})

	var studyMaterial studycoach.Material
	uploadStudy := func(tb *testing.T) studycoach.Material {
		tb.Helper()
		var session struct {
			Material  studycoach.Material
			UploadURL string
		}
		call(tb, "POST", "/study-coach/materials/upload-url", "student", studycoach.UploadInput{FileName: "synthetic-study.pdf", ContentType: "application/pdf", FileSize: int64(len(pdf)), SubjectID: sub.ID}, 201, &session)
		req, e := http.NewRequest("PUT", session.UploadURL, bytes.NewReader(pdf))
		must(tb, e)
		req.Header.Set("Content-Type", "application/pdf")
		response, e := http.DefaultClient.Do(req)
		must(tb, e)
		_ = response.Body.Close()
		if response.StatusCode != 200 {
			tb.Fatal(response.StatusCode)
		}
		var m studycoach.Material
		call(tb, "POST", "/study-coach/materials/"+session.Material.ID.String()+"/confirm", "student", nil, 201, &m)
		return m
	}
	process := func(tb *testing.T, m studycoach.Material) studycoach.Job {
		tb.Helper()
		var j studycoach.Job
		call(tb, "POST", "/study-coach/materials/"+m.ID.String()+"/process", "student", nil, 201, &j)
		return j
	}
	worker := func(tb *testing.T, j studycoach.Job) error {
		tb.Helper()
		var event jobs.Event
		must(tb, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Where("event_type=? AND aggregate_id=?", studycoach.Processing, j.ID).Take(&event).Error
		}))
		raw, _ := json.Marshal(jobs.Reference{TenantID: a.ID, EventID: event.ID, Version: 1, OperationID: event.OperationID})
		consumer := &jobs.Consumer{Store: store, ExternalHandlers: map[string]jobs.ExternalHandler{studycoach.Processing: studyService.Handle}}
		return consumer.ProcessTask(ctx, asynq.NewTask(jobs.TaskType, raw))
	}
	var studyJob studycoach.Job
	var cardID, conceptID, quizID, attemptID uuid.UUID
	t.Run("interrupted_upload_can_be_confirmed_again_or_removed", func(t *testing.T) {
		m := uploadStudy(t)
		// Storage seal succeeded but the following material update was interrupted.
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Model(&studycoach.Material{}).Where("id=?", m.ID).Update("upload_status", "PENDING").Error
		}))
		call(t, "POST", "/study-coach/materials/"+m.ID.String()+"/process", "student", nil, 409, nil)
		call(t, "POST", "/study-coach/materials/"+m.ID.String()+"/confirm", "student", nil, 201, &m)
		if m.UploadStatus != "READY" {
			t.Fatal("confirmation did not recover upload", m)
		}
		call(t, "POST", "/study-coach/materials/"+m.ID.String()+"/confirm", "student", nil, 201, nil)
		call(t, "DELETE", "/study-coach/materials/"+m.ID.String(), "student", nil, 200, nil)
		var pending struct{ Material studycoach.Material }
		call(t, "POST", "/study-coach/materials/upload-url", "student", studycoach.UploadInput{FileName: "interrupted.pdf", ContentType: "application/pdf", FileSize: int64(len(pdf)), SubjectID: sub.ID}, 201, &pending)
		call(t, "POST", "/study-coach/materials/"+pending.Material.ID.String()+"/process", "student", nil, 409, nil)
		call(t, "DELETE", "/study-coach/materials/"+pending.Material.ID.String(), "student", nil, 200, nil)
		call(t, "GET", "/study-coach/materials/"+pending.Material.ID.String(), "student", nil, 404, nil)
	})
	t.Run("study_upload_private_purpose_capabilities_and_process_outbox", func(t *testing.T) {
		setMode("bundle", nil)
		call(t, "GET", "/study-coach/capabilities", "student", nil, 200, nil)
		call(t, "GET", "/study-coach/capabilities", "teacher", nil, 403, nil)
		call(t, "POST", "/study-coach/materials/upload-url", "student", studycoach.UploadInput{FileName: "bad.png", ContentType: "image/png", FileSize: 100, SubjectID: sub.ID}, 400, nil)
		studyMaterial = uploadStudy(t)
		studyJob = process(t, studyMaterial)
		same := process(t, studyMaterial)
		if same.ID != studyJob.ID {
			t.Fatal("duplicate queued job")
		}
		call(t, "GET", "/study-coach/jobs/"+studyJob.ID.String(), "student", nil, 200, nil)
		call(t, "GET", "/study-coach/materials/"+studyMaterial.ID.String()+"/knowledge-map", "student", nil, 409, nil)
		var object uuid.UUID
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Raw("SELECT object_id FROM study_materials WHERE id=?", studyMaterial.ID).Row().Scan(&object)
		}))
		if _, e := files.Download(ctx, a, users["student"].ID, object); e == nil {
			t.Fatal("generic storage bypass")
		}
		must(t, worker(t, studyJob))
		call(t, "GET", "/study-coach/materials/"+studyMaterial.ID.String(), "student", nil, 200, &studyMaterial)
		if !studyMaterial.ReadyForStudy || studyMaterial.Lifecycle != "READY" || count(t, "study_bundles") != 1 {
			t.Fatal(studyMaterial)
		}
		must(t, worker(t, studyJob))
		if count(t, "study_bundles") != 1 {
			t.Fatal("redelivery duplicated bundle")
		}
		var km struct {
			Topics []struct{ Concepts []struct{ ID uuid.UUID } }
		}
		call(t, "GET", "/study-coach/materials/"+studyMaterial.ID.String()+"/knowledge-map", "student", nil, 200, &km)
		conceptID = km.Topics[0].Concepts[0].ID
		call(t, "GET", "/study-coach/materials", "student", nil, 200, nil)
		call(t, "GET", "/study-coach/materials?page=0", "student", nil, 400, nil)
	})
	t.Run("document_qa_over_the_students_own_study_pdf", func(t *testing.T) {
		own := "/study-qa/documents/own/" + studyMaterial.ID.String()
		var out struct {
			Message struct {
				Status    string
				Answer    string
				Citations []struct {
					Page         int
					Excerpt      string
					DocumentName string
				}
			}
			Limits struct{ Limit, Used int }
		}
		call(t, "POST", own+"/ask", "student", map[string]any{"question": "Đạo hàm của x là gì?", "clientRequestId": "own-request-0001"}, 201, &out)
		if out.Message.Status != "ANSWERED" || len(out.Message.Citations) != 1 || out.Message.Citations[0].Excerpt != "The derivative of x is one." || out.Message.Citations[0].Page != 1 || out.Message.Citations[0].DocumentName != "synthetic-study.pdf" {
			t.Fatalf("own document answer not grounded: %+v", out)
		}
		if out.Limits.Used != 1 || out.Limits.Limit != 20 {
			t.Fatalf("default allowance should be 20 questions: %+v", out.Limits)
		}
		// Retrieval chunks are keyed to the study document, not to a course material.
		var chunks int64
		must(t, owner.Raw("SELECT count(*) FROM "+tenancy.Schema(a.ID)+".ai_document_chunks WHERE material_id=?", studyMaterial.ID).Scan(&chunks).Error)
		if chunks == 0 {
			t.Fatal("the own document was never indexed for retrieval")
		}
		// Only the owner can ask about it, in either direction.
		call(t, "POST", own+"/ask", "student2", map[string]any{"question": "Đạo hàm của x là gì?", "clientRequestId": "own-request-0002"}, 404, nil)
		call(t, "GET", own+"/messages", "student2", nil, 404, nil)
		call(t, "POST", "/study-qa/documents/course/"+studyMaterial.ID.String()+"/ask", "student", map[string]any{"question": "Đạo hàm của x là gì?", "clientRequestId": "own-request-0003"}, 404, nil)
		// A deleted document can no longer be asked about.
		gone := uploadStudy(t)
		call(t, "DELETE", "/study-coach/materials/"+gone.ID.String(), "student", nil, 200, nil)
		call(t, "POST", "/study-qa/documents/own/"+gone.ID.String()+"/ask", "student", map[string]any{"question": "Đạo hàm của x là gì?", "clientRequestId": "own-request-0004"}, 404, nil)
	})
	t.Run("document_qa_follow_up_questions_understand_the_conversation", func(t *testing.T) {
		own := "/study-qa/documents/own/" + studyMaterial.ID.String()
		type reply struct {
			Message struct {
				ID             uuid.UUID
				ConversationID uuid.UUID
				Status         string
				Citations      []struct{ Excerpt string }
			}
		}
		last := func() (prompt, query string) {
			provider.mu.Lock()
			defer provider.mu.Unlock()
			return provider.qaPrompts[len(provider.qaPrompts)-1], provider.qaQueries[len(provider.qaQueries)-1]
		}
		next := 0
		ask := func(question string, fresh bool) reply {
			next++
			var out reply
			call(t, "POST", own+"/ask", "student", map[string]any{"question": question, "clientRequestId": fmt.Sprintf("follow-up-%04d", next), "newConversation": fresh}, 201, &out)
			return out
		}
		var history struct {
			Messages []struct {
				ID             uuid.UUID
				Question       string
				ConversationID uuid.UUID
			}
		}
		call(t, "GET", own+"/messages", "student", nil, 200, &history)
		first := history.Messages[0] // "Đạo hàm của x là gì?" from the previous subtest

		// A short follow-up is understood from the question before it, and searched with it.
		followUp := ask("Còn ví dụ thì sao?", false)
		prompt, query := last()
		if followUp.Message.ConversationID != first.ConversationID || !strings.Contains(prompt, "Hội thoại trước") || !strings.Contains(prompt, first.Question) || !strings.Contains(prompt, "Đạo hàm của x bằng một [1].") {
			t.Fatalf("the follow-up lost its context:\n%s", prompt)
		}
		if query != first.Question+"\nCòn ví dụ thì sao?" {
			t.Fatalf("a short follow-up must be searched with the previous question, got %q", query)
		}
		// The earlier answer is context only: the new answer still carries a verified citation.
		if followUp.Message.Status != "ANSWERED" || len(followUp.Message.Citations) != 1 || followUp.Message.Citations[0].Excerpt != "The derivative of x is one." {
			t.Fatalf("a follow-up must still be proven from the document: %+v", followUp)
		}

		// A complete question is searched on its own, though the conversation continues.
		standalone := "Hãy giải thích chi tiết quy tắc đạo hàm của hàm hợp theo tài liệu này"
		ask(standalone, false)
		if _, query = last(); query != standalone {
			t.Fatalf("a self-contained question must not be diluted by the previous one, got %q", query)
		}

		// "New topic" forgets everything.
		fresh := ask("Còn ví dụ thì sao?", true)
		prompt, query = last()
		if fresh.Message.ConversationID == first.ConversationID || strings.Contains(prompt, "Hội thoại trước") || query != "Còn ví dụ thì sao?" {
			t.Fatalf("a new topic must start clean (conversation %s, query %q):\n%s", fresh.Message.ConversationID, query, prompt)
		}

		// Only the last three turns are given to the model.
		for i := 1; i <= 4; i++ {
			ask(fmt.Sprintf("Câu hỏi nối tiếp số %d", i), false)
		}
		ask("Câu hỏi cuối cùng", false)
		prompt, _ = last()
		if strings.Contains(prompt, "Câu hỏi nối tiếp số 1") || strings.Contains(prompt, "Còn ví dụ thì sao?") {
			t.Fatalf("turns older than the last three must not be sent:\n%s", prompt)
		}
		for _, want := range []string{"Câu hỏi nối tiếp số 2", "Câu hỏi nối tiếp số 3", "Câu hỏi nối tiếp số 4"} {
			if !strings.Contains(prompt, want) {
				t.Fatalf("recent turn %q missing:\n%s", want, prompt)
			}
		}

		// After two hours of silence the next question starts a new conversation.
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Exec("UPDATE document_qa_messages SET created_at=created_at-interval '3 hours', answered_at=answered_at-interval '3 hours' WHERE owner_id=?", users["student"].ID).Error
		}))
		stale := ask("Còn ví dụ thì sao?", false)
		prompt, _ = last()
		if strings.Contains(prompt, "Hội thoại trước") || stale.Message.ConversationID == fresh.Message.ConversationID {
			t.Fatalf("an old conversation must not be resumed:\n%s", prompt)
		}

		// History groups the questions by conversation.
		call(t, "GET", own+"/messages", "student", nil, 200, &history)
		conversations := map[uuid.UUID]int{}
		for _, m := range history.Messages {
			conversations[m.ConversationID]++
		}
		if len(conversations) != 3 {
			t.Fatalf("expected three conversations (original, new topic, after the pause), got %d", len(conversations))
		}
	})
	t.Run("study_owner_role_and_cross_tenant_isolation", func(t *testing.T) {
		for _, path := range []string{"/study-coach/materials/" + studyMaterial.ID.String(), "/study-coach/materials/" + studyMaterial.ID.String() + "/knowledge-map", "/study-coach/jobs/" + studyJob.ID.String()} {
			call(t, "GET", path, "student2", nil, 404, nil)
			call(t, "GET", path, "teacher", nil, 403, nil)
		}
		call(t, "POST", "/study-coach/materials/"+studyMaterial.ID.String()+"/process", "student2", nil, 404, nil)
		call(t, "DELETE", "/study-coach/materials/"+studyMaterial.ID.String(), "student2", nil, 404, nil)
		w := request("GET", "/study-coach/materials/"+studyMaterial.ID.String(), "student", nil, b)
		if w.Code != 401 {
			t.Fatal(w.Code)
		}
	})
	t.Run("flashcard_review_schedule_idempotency_and_no_mastery_inflation", func(t *testing.T) {
		var list struct {
			Items []studycoach.CardView
			Total int
		}
		call(t, "GET", "/study-coach/flashcards?documentId="+studyMaterial.ID.String(), "student", nil, 200, &list)
		if list.Total != 2 {
			t.Fatal(list)
		}
		cardID = list.Items[0].ID
		call(t, "GET", "/study-coach/flashcards/"+cardID.String(), "student", nil, 200, nil)
		call(t, "GET", "/study-coach/flashcards/"+cardID.String(), "student2", nil, 404, nil)
		call(t, "GET", "/study-coach/flashcards/due?documentId="+studyMaterial.ID.String(), "student", nil, 200, nil)
		key := uuid.NewString()
		in := map[string]any{"rating": 3, "clientEventId": key}
		var result map[string]json.RawMessage
		call(t, "POST", "/study-coach/flashcards/"+cardID.String()+"/review", "student", in, 201, &result)
		call(t, "POST", "/study-coach/flashcards/"+cardID.String()+"/review", "student", in, 201, &result)
		if string(result["idempotentReplay"]) != "true" {
			t.Fatal(result)
		}
		in["rating"] = 1
		call(t, "POST", "/study-coach/flashcards/"+cardID.String()+"/review", "student", in, 409, nil)
		call(t, "POST", "/study-coach/flashcards/"+cardID.String()+"/review", "student", map[string]any{"rating": 0, "clientEventId": uuid.NewString()}, 400, nil)
		complete := studycoach.CompleteInput{DocumentID: studyMaterial.ID, ReviewedCardCount: 1, Mode: "DUE", ClientEventID: uuid.NewString()}
		call(t, "POST", "/study-coach/flashcards/sessions/complete", "student", complete, 201, nil)
		call(t, "POST", "/study-coach/flashcards/sessions/complete", "student", complete, 201, nil)
		complete.ClientEventID = uuid.NewString()
		call(t, "POST", "/study-coach/flashcards/sessions/complete", "student", complete, 409, nil)
		var mastery studycoach.Mastery
		call(t, "GET", "/study-coach/mastery/concepts/"+conceptID.String(), "student", nil, 200, &mastery)
		if mastery.EvidenceCount != 0 || mastery.State != "NEW" {
			t.Fatal("self rating inflated mastery", mastery)
		}
		call(t, "GET", "/study-coach/mastery", "student", nil, 200, nil)
		var insight map[string]json.RawMessage
		call(t, "POST", "/study-coach/insights/generate", "student", map[string]any{"scope": "DOCUMENT", "documentId": studyMaterial.ID, "language": "vi"}, 201, &insight)
		if string(insight["source"]) != `"INSUFFICIENT_DATA"` {
			t.Fatal(insight)
		}
	})
	t.Run("quiz_snapshot_redaction_fill_blank_answer_submit_and_mastery", func(t *testing.T) {
		var list struct{ Items []struct{ ID uuid.UUID } }
		call(t, "GET", "/study-coach/quizzes?documentId="+studyMaterial.ID.String(), "student", nil, 200, &list)
		quizID = list.Items[0].ID
		exported := call(t, "GET", "/study-coach/quizzes/"+quizID.String()+"/export", "student", nil, 200, nil)
		if strings.Contains(exported.Body.String(), "correctOptionIndexes") || strings.Contains(exported.Body.String(), "correctAnswers") {
			t.Fatal("answer key leaked")
		}
		for round := 0; round < 2; round++ {
			var state struct {
				AttemptID uuid.UUID
				Questions []struct {
					QuestionID uuid.UUID
					Type       string
					Options    []any
				}
			}
			key := uuid.NewString()
			call(t, "POST", "/study-coach/quizzes/"+quizID.String()+"/start", "student", map[string]any{"clientEventId": key}, 201, &state)
			attemptID = state.AttemptID
			var replay struct{ AttemptID uuid.UUID }
			call(t, "POST", "/study-coach/quizzes/"+quizID.String()+"/start", "student", map[string]any{"clientEventId": key}, 201, &replay)
			if replay.AttemptID != attemptID {
				t.Fatal("start duplicated")
			}
			call(t, "GET", "/study-coach/quizzes/attempts/"+attemptID.String(), "student", nil, 200, nil)
			call(t, "GET", "/study-coach/quizzes/attempts/"+attemptID.String(), "student2", nil, 404, nil)
			call(t, "GET", "/study-coach/quizzes/attempts/"+attemptID.String()+"/result", "student", nil, 409, nil)
			for _, q := range state.Questions {
				answer := map[string]any{"questionId": q.QuestionID, "clientEventId": uuid.NewString()}
				if q.Type == "FILL_BLANK" {
					if len(q.Options) != 0 {
						t.Fatal("fill blank keys leaked")
					}
					answer["textAnswer"] = " ONE "
				} else {
					answer["selectedOptionIndexes"] = []int{0}
				}
				path := "/study-coach/quizzes/attempts/" + attemptID.String() + "/answers"
				call(t, "POST", path, "student", answer, 201, nil)
				call(t, "POST", path, "student", answer, 201, nil)
			}
			var result struct {
				CorrectCount int
				Percentage   float64
			}
			submit := map[string]any{"clientEventId": uuid.NewString()}
			path := "/study-coach/quizzes/attempts/" + attemptID.String() + "/submit"
			call(t, "POST", path, "student", submit, 201, &result)
			call(t, "POST", path, "student", submit, 201, nil)
			if result.CorrectCount != 2 || result.Percentage != 100 {
				t.Fatal(result)
			}
			call(t, "POST", path, "student", map[string]any{"clientEventId": uuid.NewString()}, 201, nil)
			call(t, "GET", "/study-coach/quizzes/attempts/"+attemptID.String()+"/result", "student", nil, 200, nil)
		}
		var mastery studycoach.Mastery
		call(t, "GET", "/study-coach/mastery/concepts/"+conceptID.String(), "student", nil, 200, &mastery)
		if mastery.EvidenceCount != 4 || mastery.CorrectEvidence != 4 || mastery.State != "PROFICIENT" {
			t.Fatal(mastery)
		}
		call(t, "GET", "/study-coach/quizzes/history", "student", nil, 200, nil)
	})
	t.Run("insights_default_disabled_fails_closed", func(t *testing.T) {
		studyService.InsightsEnabled = false
		call(t, "GET", "/study-coach/insights?scope=STUDENT", "student", nil, 503, nil)
		studyService.InsightsEnabled = true
	})
	t.Run("insight_ai_provenance_cache_and_stale_input", func(t *testing.T) {
		setMode("insight", nil)
		in := map[string]any{"scope": "DOCUMENT", "documentId": studyMaterial.ID, "language": "vi"}
		var insight struct {
			ID      uuid.UUID
			Source  string
			IsFresh bool
		}
		call(t, "POST", "/study-coach/insights/generate", "student", in, 201, &insight)
		if insight.Source != "AI" || !insight.IsFresh {
			t.Fatal(insight)
		}
		before := count(t, "study_insights")
		call(t, "POST", "/study-coach/insights/generate", "student", in, 201, nil)
		if count(t, "study_insights") != before {
			t.Fatal("duplicate cached insight")
		}
		call(t, "GET", "/study-coach/insights?scope=DOCUMENT&documentId="+studyMaterial.ID.String(), "student", nil, 200, nil)
		call(t, "GET", "/study-coach/insights/"+insight.ID.String(), "student2", nil, 404, nil)
		call(t, "POST", "/study-coach/flashcards/"+cardID.String()+"/review", "student", map[string]any{"rating": 4, "clientEventId": uuid.NewString()}, 201, nil)
		call(t, "GET", "/study-coach/insights/"+insight.ID.String(), "student", nil, 200, &insight)
		if insight.IsFresh {
			t.Fatal("stale insight marked fresh")
		}
		used, reserved := quota(t)
		setMode("timeout", nil)
		var fallback struct {
			Source, Status, ErrorCode string
			ProviderFailureRetryable  bool
		}
		call(t, "POST", "/study-coach/insights/generate", "student", in, 201, &fallback)
		if fallback.Source != "FALLBACK" || fallback.Status != "FAILED" || fallback.ErrorCode != "AI_NETWORK_ERROR" || !fallback.ProviderFailureRetryable {
			t.Fatal(fallback)
		}
		after, stillReserved := quota(t)
		if used != after || reserved != stillReserved {
			t.Fatal("fallback consumed quota", used, after, reserved, stillReserved)
		}
		setMode("bundle", nil)
	})
	t.Run("bundle_failure_atomic_retry_and_quota_release", func(t *testing.T) {
		m := uploadStudy(t)
		j := process(t, m)
		before := count(t, "study_bundles")
		used, _ := quota(t)
		setMode("invalid", nil)
		must(t, worker(t, j))
		after, reserved := quota(t)
		if count(t, "study_bundles") != before || used != after || reserved != 0 {
			t.Fatal("invalid bundle leaked data/quota")
		}
		var failed studycoach.Job
		call(t, "GET", "/study-coach/jobs/"+j.ID.String(), "student", nil, 200, &failed)
		if failed.Status != "FAILED" {
			t.Fatal(failed)
		}
		setMode("bundle", nil)
		retry := process(t, m)
		if retry.GenerationVersion != j.GenerationVersion+1 {
			t.Fatal("retry reused obsolete generation")
		}
		must(t, worker(t, retry))
		if count(t, "study_bundles") != before+1 {
			t.Fatal("valid retry missing")
		}
	})
	t.Run("cancel_running_job_fences_late_response_and_reprocesses", func(t *testing.T) {
		m := uploadStudy(t)
		j := process(t, m)
		before := count(t, "study_bundles")
		used, _ := quota(t)
		setMode("bundle", func() { call(t, "POST", "/study-coach/materials/"+m.ID.String()+"/cancel", "student", nil, 201, nil) })
		must(t, worker(t, j))
		setMode("bundle", nil)
		after, reserved := quota(t)
		if used != after || reserved != 0 || count(t, "study_bundles") != before {
			t.Fatal("cancelled worker committed")
		}
		var cancelled studycoach.Job
		call(t, "GET", "/study-coach/jobs/"+j.ID.String(), "student", nil, 200, &cancelled)
		if cancelled.Status != "CANCELLED" {
			t.Fatal(cancelled)
		}
		retry := process(t, m)
		must(t, worker(t, retry))
		call(t, "DELETE", "/study-coach/materials/"+m.ID.String(), "student", nil, 200, nil)
		call(t, "GET", "/study-coach/materials/"+m.ID.String(), "student", nil, 404, nil)
	})
	t.Run("retryable_provider_failure_and_recovery_do_not_duplicate_bundle", func(t *testing.T) {
		m := uploadStudy(t)
		j := process(t, m)
		before := count(t, "study_bundles")
		setMode("timeout", nil)
		if e := worker(t, j); e == nil {
			t.Fatal("retryable failure acknowledged")
		}
		_, reserved := quota(t)
		if reserved != 0 {
			t.Fatal("retry kept reservation")
		}
		setMode("bundle", nil)
		must(t, worker(t, j))
		must(t, worker(t, j))
		if count(t, "study_bundles") != before+1 {
			t.Fatal("retry duplicated bundle")
		}
	})

	t.Run("study_old_worker_loses_lease_new_worker_wins_once", func(t *testing.T) {
		m := uploadStudy(t)
		j := process(t, m)
		before := count(t, "study_bundles")
		used, _ := quota(t)
		setMode("bundle", func() {
			setMode("bundle", nil)
			must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
				return tx.Model(&studycoach.Job{}).Where("id=?", j.ID).Updates(map[string]any{"lease_token": uuid.New(), "lease_until": time.Now().Add(-time.Second)}).Error
			}))
			must(t, studyService.Recover(ctx, a))
			must(t, worker(t, j))
		})
		must(t, worker(t, j))
		setMode("bundle", nil)
		after, reserved := quota(t)
		if count(t, "study_bundles") != before+1 || after-used != 150 || reserved != 0 {
			t.Fatal("stale lease overwrote winning bundle or double charged", used, after, reserved)
		}
	})
	t.Run("study_source_version_changes_and_bundle_commit_rollback", func(t *testing.T) {
		for _, mode := range []string{"version", "rollback"} {
			m := uploadStudy(t)
			j := process(t, m)
			before := count(t, "study_bundles")
			used, _ := quota(t)
			if mode == "version" {
				setMode("bundle", func() {
					must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
						return tx.Model(&studycoach.Material{}).Where("id=?", m.ID).Update("version", gorm.Expr("version+1")).Error
					}))
				})
			} else {
				setMode("bundle", nil)
				studyService.BeforePublish = func(*gorm.DB) error { return errors.New("atomic bundle fault") }
			}
			must(t, worker(t, j))
			setMode("bundle", nil)
			studyService.BeforePublish = nil
			after, reserved := quota(t)
			if before != count(t, "study_bundles") || used != after || reserved != 0 {
				t.Fatal("obsolete/rolled back bundle persisted")
			}
		}
	})
	t.Run("study_session_revocation_stops_background_generation", func(t *testing.T) {
		m := uploadStudy(t)
		j := process(t, m)
		before := count(t, "study_bundles")
		setMode("bundle", func() { sid := ps["student"].Session.ID; must(t, auth.Revoke(ctx, a, ps["student"], &sid)) })
		must(t, worker(t, j))
		setMode("bundle", nil)
		if before != count(t, "study_bundles") {
			t.Fatal("revoked actor published")
		}
		_, reserved := quota(t)
		if reserved != 0 {
			t.Fatal("revocation leaked reservation")
		}
		// Restore a fresh authenticated actor for subsequent exam fixtures.
		login, e := auth.Login(ctx, a, "student", "student", password, "g10-restored", "127.0.0.1")
		must(t, e)
		tokens["student"] = login.AccessToken
		ps["student"], e = auth.Authenticate(ctx, a, login.AccessToken)
		must(t, e)
	})
	t.Run("class_analysis_aggregate_privacy_job_cache_and_input_version", func(t *testing.T) {
		setMode("class", nil)
		_, e = ac.ClassMember(ctx, a, ps["admin"], cl.ID, users["student"].ID, false, false)
		must(t, e)
		var term academic.Term
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Where("academic_year_id=? AND display_order=1", year.ID).Take(&term).Error
		}))
		_, e = ac.SaveTerm(ctx, a, ps["admin"], term.ID, academic.TermInput{Status: g03ptr("ACTIVE")}, false)
		must(t, e)
		rows, e := bank.List(ctx, a, ps["teacher"], questionbank.Filters{})
		must(t, e)
		now := time.Now().UTC()
		examService := svc.Exams
		exam, e := examService.Save(ctx, a, ps["teacher"], uuid.Nil, exams.Input{Title: "G10 class analysis", SubjectID: sub.ID, ClassID: cl.ID, TermID: term.ID, Questions: []exams.ItemInput{{QuestionID: rows[0].ID, Points: 10, Order: 0}}, Settings: exams.Settings{StartsAt: now.Add(-time.Minute), EndsAt: now.Add(time.Hour), DurationMinutes: 30, AttemptsAllowed: 2, ExamVersionCount: 1, AnswerReleasePolicy: "NEVER"}})
		must(t, e)
		examID, e := uuid.Parse(fmt.Sprint(exam["id"]))
		must(t, e)
		_, e = examService.Publish(ctx, a, ps["teacher"], examID)
		must(t, e)
		path := "/exams/" + examID.String() + "/class-report/ai-analysis"
		call(t, "GET", path, "teacher", nil, 200, nil)
		call(t, "POST", path, "teacher", map[string]any{"refresh": false}, 400, nil)
		call(t, "GET", path, "other", nil, 404, nil)
		call(t, "GET", path, "student", nil, 403, nil)
		start, e := examService.Start(ctx, a, ps["student"], examID, "")
		must(t, e)
		aid, e := uuid.Parse(fmt.Sprint(start["id"]))
		must(t, e)
		_, e = examService.Submit(ctx, a, ps["student"], aid, []exams.Answer{{QuestionID: rows[0].ID, SelectedOptionIDs: []string{"a"}}})
		must(t, e)
		call(t, "POST", path, "teacher", map[string]any{"refresh": false}, 201, nil)
		call(t, "POST", path, "teacher", map[string]any{"refresh": false}, 201, nil)
		var event jobs.Event
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Where("event_type=? AND aggregate_id=?", ailearning.ClassAnalysis, examID).Take(&event).Error
		}))
		if strings.Contains(string(event.Payload), users["student"].FullName) {
			t.Fatal("learner PII in queue payload")
		}
		must(t, svc.HandleClassAnalysis(ctx, a, event))
		must(t, svc.HandleClassAnalysis(ctx, a, event))
		var state struct {
			Status     string
			HasNewData bool
			Analysis   struct{ Source, AnalysisScope string }
		}
		call(t, "GET", path, "teacher", nil, 200, &state)
		if state.Status != "READY" || state.HasNewData || state.Analysis.Source != "AI" || state.Analysis.AnalysisScope != "ASSESSMENT_ONLY" {
			t.Fatal(state)
		}
		call(t, "POST", "/exams/list/ai-analysis", "teacher", ailearning.AnalysisListInput{ClassID: cl.ID, ExamIDs: []uuid.UUID{examID}}, 201, nil)
		used, _ := quota(t)
		call(t, "POST", "/exams/list/ai-analysis", "teacher", ailearning.AnalysisListInput{ClassID: cl.ID, ExamIDs: []uuid.UUID{examID}}, 201, nil)
		after, _ := quota(t)
		if used != after {
			t.Fatal("cached list charged twice")
		}
		call(t, "POST", "/exams/list/ai-analysis", "teacher", ailearning.AnalysisListInput{ClassID: cl.ID, ExamIDs: []uuid.UUID{examID, examID}}, 400, nil)
		// A second submitted attempt changes current evidence and must mark old output stale.
		second, e := examService.Start(ctx, a, ps["student"], examID, "")
		must(t, e)
		_, e = examService.Submit(ctx, a, ps["student"], uuid.MustParse(fmt.Sprint(second["id"])), []exams.Answer{})
		must(t, e)
		call(t, "GET", path, "teacher", nil, 200, &state)
		// Highest-finalized selection can keep aggregate score identical; attempt count
		// is part of provenance even if the selected score did not change.
		if !state.HasNewData {
			t.Fatal("new attempt not reflected in source version")
		}
	})
	t.Run("expired_job_sessions_do_not_block_maintenance", func(t *testing.T) {
		unreferenced, e := auth.Login(ctx, a, "teacher", "other", password, "cleanup-unreferenced", "127.0.0.1")
		must(t, e)
		actor, e := auth.Authenticate(ctx, a, unreferenced.AccessToken)
		must(t, e)
		var referenced []uuid.UUID
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Raw("SELECT session_id FROM exam_class_analyses UNION SELECT session_id FROM study_generation_jobs UNION SELECT session_id FROM ai_question_jobs").Scan(&referenced).Error
		}))
		if len(referenced) == 0 {
			t.Fatal("missing job provenance fixture")
		}
		ids := append(append([]uuid.UUID{}, referenced...), actor.Session.ID)
		beforeQuestions := count(t, "generated_questions")
		beforeAnalyses := count(t, "exam_class_analyses")
		beforeStudy := count(t, "study_generation_jobs")
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Model(&identity.Session{}).Where("id IN ?", ids).Update("expires_at", time.Now().Add(-time.Hour)).Error
		}))
		must(t, store.Within(ctx, a, identity.Cleanup))
		must(t, store.Within(ctx, a, identity.Cleanup))
		var retained, unused int64
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			if e := tx.Model(&identity.Session{}).Where("id IN ?", referenced).Count(&retained).Error; e != nil {
				return e
			}
			return tx.Model(&identity.Session{}).Where("id=?", actor.Session.ID).Count(&unused).Error
		}))
		if retained != int64(len(referenced)) || unused != 0 || count(t, "generated_questions") != beforeQuestions || count(t, "exam_class_analyses") != beforeAnalyses || count(t, "study_generation_jobs") != beforeStudy {
			t.Fatal("cleanup deleted provenance or failed to remove unreferenced sessions")
		}
		if _, err := auth.Authenticate(ctx, a, tokens["teacher"]); !errors.Is(err, identity.ErrSession) {
			t.Fatal("retained expired session became usable", err)
		}
	})

	setMode("", nil)
}

func g10Bundle() json.RawMessage {
	ref := []any{map[string]any{"pageNumber": 1, "chunkIndex": 0, "section": nil, "excerpt": "The derivative of x is one."}}
	q := func(kind, stem string, opts []string, answers []int) map[string]any {
		return map[string]any{"type": kind, "stem": stem, "options": opts, "correctOptionIndexes": answers, "explanation": "The source explicitly states the derivative.", "difficulty": "EASY", "conceptStableKeys": []string{"derivative"}, "misconceptionTag": nil, "sourceReferences": ref}
	}
	out := map[string]any{"knowledgeMap": map[string]string{"title": "Calculus map", "summary": "The fundamental derivative of x is one."}, "topics": []any{map[string]any{"stableKey": "calculus", "parentTopicStableKey": nil, "title": "Calculus", "description": "Derivative basics", "order": 0, "sourceReferences": ref}}, "concepts": []any{map[string]any{"stableKey": "derivative", "topicStableKey": "calculus", "title": "Derivative", "explanation": "The derivative of x is one.", "importance": "CORE", "sourceReferences": ref}}, "relations": []any{}, "flashcards": []any{map[string]any{"conceptStableKey": "derivative", "front": "What is derivative of x?", "back": "One", "difficulty": "EASY", "sourceReferences": ref}, map[string]any{"conceptStableKey": "derivative", "front": "Recall the basic derivative rule", "back": "The derivative of x is one.", "difficulty": "MEDIUM", "sourceReferences": ref}}, "questions": []any{q("SINGLE_CHOICE", "What is the derivative of x?", []string{"one", "zero"}, []int{0}), q("FILL_BLANK", "The derivative of x is ___.", []string{"one", "1"}, []int{0, 1})}}
	raw, _ := json.Marshal(out)
	return raw
}
