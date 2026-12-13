package studycoach

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
	"github.com/EStude-IUH/estude-backend/internal/platform/database"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/storage"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type practiceTestProvider struct{ output json.RawMessage }

func (p *practiceTestProvider) Model() string          { return "fixture" }
func (p *practiceTestProvider) EmbeddingModel() string { return "fixture" }
func (p *practiceTestProvider) Embed(context.Context, []string, bool) ([][]float32, error) {
	return nil, nil
}
func (p *practiceTestProvider) Generate(context.Context, string, any) (json.RawMessage, ai.Usage, error) {
	return p.output, ai.Usage{Input: 10, Output: 10}, nil
}

type practiceTestStorage struct {
	storage.Backend
	data []byte
}

func (b practiceTestStorage) Read(context.Context, string) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader(string(b.data))), nil
}

func TestStudyCoachPersistence(t *testing.T) {
	dsn := os.Getenv("ESTUDE_TEST_OWNER_URL")
	if dsn == "" {
		t.Skip("run scripts/test-study-coach.sh for isolated PostgreSQL acceptance")
	}
	u, err := url.Parse(dsn)
	if err != nil || u.Path != "/estude_saas_test" || os.Getenv("ESTUDE_INTEGRATION_ISOLATED") != "1" {
		t.Fatal("requires isolated test database")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	owner, err := database.Open(dsn)
	must(err)
	defer database.Close(owner)
	must(tenancy.MigrateControl(ctx, owner))
	tenant, err := tenancy.Provision(ctx, owner, tenancy.ProvisionInput{Slug: "study-" + uuid.NewString()[:8], Name: "Study fixture", BaseDomain: "localhost", Operator: "test"}, func(tx *gorm.DB, _ tenancy.Tenant) error {
		return identity.Bootstrap(tx, "Study fixture", "admin", "FixturePass123!")
	})
	must(err)
	u.User = url.UserPassword("estude_api", "local_api_password")
	runtime, err := database.Open(u.String())
	must(err)
	defer database.Close(runtime)
	runtime.Config.Logger = logger.New(log.New(os.Stdout, "", log.LstdFlags), logger.Config{LogLevel: logger.Error, IgnoreRecordNotFoundError: true})
	store := tenancy.NewStore(runtime)
	var p identity.Principal
	var material Material
	var row BundleRow
	pdf := practicePDF()
	base := validBundle()
	must(store.Within(ctx, tenant, func(tx *gorm.DB) error {
		student, e := identity.CreateUser(tx, "student", "Student", "FixturePass123!", "STUDENT")
		if e != nil {
			return e
		}
		if e = tx.Model(&student).Update("must_change_password", false).Error; e != nil {
			return e
		}
		session := identity.Session{ID: uuid.New(), UserID: student.ID, Portal: "student", TokenHash: uuid.NewString(), ExpiresAt: time.Now().Add(time.Hour)}
		if e = tx.Create(&session).Error; e != nil {
			return e
		}
		p = identity.Principal{User: student, Session: session}
		subject := uuid.New()
		if e = tx.Exec("INSERT INTO subjects(id,code,name,vietnamese_name) VALUES(?,?,?,?)", subject, "MATH", "Math", "Toán học").Error; e != nil {
			return e
		}
		sealed := uuid.New()
		object := storage.Object{ID: uuid.New(), OwnerID: student.ID, OriginalName: "fixture.pdf", MimeType: "application/pdf", Size: int64(len(pdf)), Sha256: ai.Digest(pdf), IdempotencyKey: uuid.NewString(), ReservationID: uuid.New(), Status: "READY", SealedToken: &sealed, ExpiresAt: time.Now().Add(time.Hour), Purpose: "STUDY"}
		if e = tx.Create(&object).Error; e != nil {
			return e
		}
		material = Material{ID: uuid.New(), OwnerID: student.ID, SubjectID: subject, ObjectID: object.ID, Title: "Fixture", MimeType: "application/pdf", Size: object.Size, UploadStatus: "READY", ProcessingStatus: "COMPLETED", Version: 1}
		if e = tx.Create(&material).Error; e != nil {
			return e
		}
		job := Job{ID: uuid.New(), OwnerID: student.ID, SessionID: session.ID, MaterialID: material.ID, ContentVersion: 1, GenerationVersion: 1, SourceHash: object.Sha256, Status: "COMPLETED", Model: "fixture"}
		if e = tx.Create(&job).Error; e != nil {
			return e
		}
		payload, _ := json.Marshal(base)
		row = BundleRow{ID: job.ID, MaterialID: material.ID, OwnerID: student.ID, GenerationVersion: 1, SourceHash: object.Sha256, Model: "fixture", Payload: payload}
		if e = tx.Create(&row).Error; e != nil {
			return e
		}
		return tx.Model(&material).Update("generation_id", row.ID).Error
	}))
	provider := &practiceTestProvider{}
	svc := &Service{Store: store, Provider: provider, Storage: &storage.Service{Store: store, Backend: practiceTestStorage{data: pdf}}}

	t.Run("answers_can_change_clear_and_only_final_answers_are_graded", func(t *testing.T) {
		started, err := svc.Start(ctx, tenant, p, row.ID, "start")
		must(err)
		id := started["attemptId"].(uuid.UUID)
		qid := quizQuestions(row, base)[0].ID
		_, err = svc.Answer(ctx, tenant, p, id, AnswerInput{QuestionID: qid, SelectedOptionIndexes: []int{1}, ClientEventID: "wrong"})
		must(err)
		_, err = svc.Answer(ctx, tenant, p, id, AnswerInput{QuestionID: qid, SelectedOptionIndexes: []int{0}, ClientEventID: "change"})
		must(err)
		cleared, err := svc.Answer(ctx, tenant, p, id, AnswerInput{QuestionID: qid, SelectedOptionIndexes: []int{}, ClientEventID: "clear"})
		must(err)
		if cleared["progress"].(map[string]any)["answeredCount"] != 0 {
			t.Fatal("answer not cleared")
		}
		_, err = svc.Answer(ctx, tenant, p, id, AnswerInput{QuestionID: qid, SelectedOptionIndexes: []int{1}, ClientEventID: "final"})
		must(err)
		result, err := svc.Submit(ctx, tenant, p, id, "submit")
		must(err)
		if result["incorrectCount"] != 1 || result["correctCount"] != 0 {
			t.Fatal(result)
		}
		question := result["questions"].([]any)[0].(map[string]any)
		if question["explanation"] != base.Questions[0].Explanation || len(question["correctAnswers"].([]string)) != 1 {
			t.Fatal("missing explanation or answer key")
		}
		if _, err = svc.Answer(ctx, tenant, p, id, AnswerInput{QuestionID: qid, SelectedOptionIndexes: []int{0}, ClientEventID: "too-late"}); err == nil {
			t.Fatal("submitted answer edited")
		}
	})
	t.Run("generation_appends_without_resetting_reviews_or_replacing_bundle", func(t *testing.T) {
		cardID := stableID(row.ID, "card", "0")
		_, err := svc.Review(ctx, tenant, p, cardID, 4, "easy")
		must(err)
		added := base.Flashcards[0]
		added.Front = "What value does the source give for this derivative?"
		provider.output, _ = json.Marshal(map[string]any{"flashcards": []Card{added}})
		job, err := svc.GeneratePractice(ctx, tenant, p, material.ID, "FLASHCARDS")
		must(err)
		duplicate, err := svc.GeneratePractice(ctx, tenant, p, material.ID, "QUESTIONS")
		must(err)
		if duplicate.ID != job.ID {
			t.Fatal("parallel generation was not coalesced")
		}
		payload, _ := json.Marshal(map[string]any{"jobId": job.ID})
		must(svc.Handle(ctx, tenant, jobs.Event{EventType: Processing, AggregateID: job.ID, Payload: payload}))
		finished, err := svc.Job(ctx, tenant, p, job.ID)
		must(err)
		if finished.Status != "COMPLETED" {
			t.Fatalf("generation failed: %+v", finished)
		}
		must(store.Within(ctx, tenant, func(tx *gorm.DB) error {
			m, original, updated, err := bundleTx(tx, p.User.ID, material.ID)
			if err != nil {
				return err
			}
			if original.ID != row.ID || *m.GenerationID != row.ID || len(updated.Flashcards) != 2 {
				t.Fatal("bank identity/content lost")
			}
			var originalPayload Bundle
			if err = json.Unmarshal(original.Payload, &originalPayload); err != nil {
				return err
			}
			if len(originalPayload.Flashcards) != 1 {
				t.Fatal("immutable original bundle was modified")
			}
			var schedule Schedule
			if err = tx.Where("owner_id=? AND flashcard_id=?", p.User.ID, cardID).Take(&schedule).Error; err != nil {
				return err
			}
			if schedule.LastRating == nil || *schedule.LastRating != 4 {
				t.Fatal("review history lost")
			}
			return nil
		}))
		// A duplicate-only batch fails visibly, retaining the ready material and original bank.
		retry, err := svc.GeneratePractice(ctx, tenant, p, material.ID, "FLASHCARDS")
		must(err)
		payload, _ = json.Marshal(map[string]any{"jobId": retry.ID})
		must(svc.Handle(ctx, tenant, jobs.Event{EventType: Processing, AggregateID: retry.ID, Payload: payload}))
		failed, err := svc.Job(ctx, tenant, p, retry.ID)
		must(err)
		if failed.Status != "FAILED" || failed.ErrorCode == nil || *failed.ErrorCode != "STUDY_NO_NEW_CONTENT" {
			t.Fatalf("unexpected duplicate outcome: %+v", failed)
		}
		_, err = svc.KnowledgeMap(ctx, tenant, p, material.ID)
		must(err)
		started, err := svc.Start(ctx, tenant, p, row.ID, "before-question-growth")
		must(err)
		attemptID := started["attemptId"].(uuid.UUID)
		question := base.Questions[0]
		question.Stem = "Which value is stated in the source for this rule?"
		provider.output, _ = json.Marshal(map[string]any{"questions": []Question{question}})
		questionJob, err := svc.GeneratePractice(ctx, tenant, p, material.ID, "QUESTIONS")
		must(err)
		payload, _ = json.Marshal(map[string]any{"jobId": questionJob.ID})
		must(svc.Handle(ctx, tenant, jobs.Event{EventType: Processing, AggregateID: questionJob.ID, Payload: payload}))
		questionJob, err = svc.Job(ctx, tenant, p, questionJob.ID)
		must(err)
		if questionJob.Status != "COMPLETED" {
			t.Fatalf("question generation failed: %+v", questionJob)
		}
		oldAttempt, err := svc.Attempt(ctx, tenant, p, attemptID, false)
		must(err)
		if oldAttempt.(map[string]any)["totalQuestions"] != 1 {
			t.Fatal("active attempt changed when bank grew")
		}
		must(store.Within(ctx, tenant, func(tx *gorm.DB) error {
			_, _, grown, err := bundleTx(tx, p.User.ID, material.ID)
			if err == nil && len(grown.Questions) != 2 {
				t.Fatal("new questions missing")
			}
			return err
		}))
	})
}

func practicePDF() []byte {
	stream := "BT /F1 12 Tf 50 700 Td (The derivative of x is one.) Tj ET\n"
	objects := []string{"<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [4 0 R] /Count 1 >>", "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>", "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 3 0 R >> >> /Contents 5 0 R >>", fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(stream), stream)}
	var pdf strings.Builder
	pdf.WriteString("%PDF-1.4\n")
	offsets := []int{0}
	for i, object := range objects {
		offsets = append(offsets, pdf.Len())
		fmt.Fprintf(&pdf, "%d 0 obj\n%s\nendobj\n", i+1, object)
	}
	xref := pdf.Len()
	fmt.Fprintf(&pdf, "xref\n0 %d\n0000000000 65535 f \n", len(offsets))
	for _, offset := range offsets[1:] {
		fmt.Fprintf(&pdf, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&pdf, "trailer << /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets), xref)
	return []byte(pdf.String())
}
