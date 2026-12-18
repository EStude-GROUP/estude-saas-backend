package ailearning

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
	"github.com/EStude-IUH/estude-backend/internal/platform/aiqueue"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"gorm.io/gorm"
)

const QuestionGeneration = "assessment.question-generation.v1"
const maxQuestionJobQuantity = 200

type QuestionJob struct {
	ExamSetID   *uuid.UUID    `json:"-"`
	ID          uuid.UUID     `json:"id"`
	TeacherID   uuid.UUID     `json:"-"`
	SessionID   uuid.UUID     `json:"-"`
	ClientKey   string        `json:"-"`
	Input       GenerateInput `json:"input" gorm:"serializer:json;type:jsonb"`
	SourceHash  string        `json:"-"`
	Instruction string        `json:"-"`
	Status      string        `json:"status"`
	Quantity    int           `json:"quantity"`
	Completed   int           `json:"completed"`
	QuestionIDs []uuid.UUID   `json:"-" gorm:"serializer:json;type:jsonb"`
	DispatchID  uuid.UUID     `json:"-"`
	Attempts    int           `json:"attempts"`
	LeaseToken  *uuid.UUID    `json:"-"`
	LeaseUntil  *time.Time    `json:"-"`
	ErrorCode   *string       `json:"errorCode"`
	CreatedAt   time.Time     `json:"createdAt"`
	UpdatedAt   time.Time     `json:"updatedAt"`
	Questions   []Question    `json:"questions" gorm:"-"`
}

func (QuestionJob) TableName() string { return "ai_question_jobs" }
func (j QuestionJob) principal() identity.Principal {
	return identity.Principal{User: identity.User{ID: j.TeacherID, Role: "TEACHER"}, Session: identity.Session{ID: j.SessionID}}
}
func validateQuestionJob(in GenerateInput) error {
	if in.Quantity < 1 || in.Quantity > maxQuestionJobQuantity {
		return invalid("Số lượng câu hỏi phải từ 1 đến 200")
	}
	in.Quantity = min(in.Quantity, questionBatchSize)
	return validateGenerate(in)
}
func emitQuestionJob(tx *gorm.DB, j QuestionJob, delay time.Duration) error {
	if err := jobs.EmitFor(tx, QuestionGeneration, QuestionGeneration, j.ID, 1, j.DispatchID, map[string]any{"jobId": j.ID}); err != nil {
		return err
	}
	if delay > 0 {
		return tx.Model(&jobs.Event{}).Where("operation_id=?", j.DispatchID).Update("available_at", time.Now().UTC().Add(delay)).Error
	}
	return nil
}
func (s *Service) CreateQuestionJob(ctx context.Context, t tenancy.Tenant, p identity.Principal, in GenerateInput, key string) (QuestionJob, error) {
	var out QuestionJob
	if err := validateQuestionJob(in); err != nil {
		return out, err
	}
	if key == "" || len(key) > 120 || strings.IndexFunc(key, func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
		return out, invalid("Idempotency-Key không hợp lệ")
	}
	err := s.within(ctx, t, p, "ai_questions.create", "TEACHER", func(tx *gorm.DB, p identity.Principal) error {
		err := tx.Where("teacher_id=? AND client_key=?", p.User.ID, key).Take(&out).Error
		if err == nil {
			a, _ := json.Marshal(out.Input)
			b, _ := json.Marshal(in)
			if string(a) != string(b) {
				return conflict("Khóa yêu cầu đã được dùng cho nội dung khác")
			}
			return loadQuestionJobResults(tx, &out)
		}
		if err != gorm.ErrRecordNotFound {
			return err
		}
		if s.Provider == nil {
			return ai.ErrDisabled
		}
		src, err := sourceTx(tx, p, in)
		if err != nil {
			return err
		}
		var count int64
		if err = tx.Model(&QuestionJob{}).Where("status IN('QUEUED','PROCESSING')").Count(&count).Error; err != nil {
			return err
		}
		if count >= 200 {
			return &academic.Error{Status: 429, Message: "Hàng đợi tạo câu hỏi của trường đang đầy"}
		}
		if err = tx.Model(&QuestionJob{}).Where("teacher_id=? AND exam_set_id IS NULL AND status IN('QUEUED','PROCESSING')", p.User.ID).Count(&count).Error; err != nil {
			return err
		}
		if count >= 3 {
			return conflict("Bạn đã có 3 bộ câu hỏi đang chờ hoặc đang tạo")
		}
		out = QuestionJob{ID: uuid.New(), TeacherID: p.User.ID, SessionID: p.Session.ID, ClientKey: key, Input: in, SourceHash: src.Object.Hash, Instruction: src.Instruction, Status: "QUEUED", Quantity: in.Quantity, QuestionIDs: []uuid.UUID{}, DispatchID: uuid.New(), CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
		if err = tx.Create(&out).Error; err != nil {
			return err
		}
		return emitQuestionJob(tx, out, 0)
	})
	if out.Questions == nil {
		out.Questions = []Question{}
	}
	return out, err
}
func loadQuestionJobResults(tx *gorm.DB, j *QuestionJob) error {
	j.Questions = []Question{}
	if len(j.QuestionIDs) == 0 {
		return nil
	}
	var rows []Generated
	if err := tx.Where("teacher_id=? AND id IN ?", j.TeacherID, j.QuestionIDs).Find(&rows).Error; err != nil {
		return err
	}
	byID := map[uuid.UUID]Question{}
	for _, r := range rows {
		byID[r.ID] = r.view()
	}
	for _, id := range j.QuestionIDs {
		if q, ok := byID[id]; ok {
			j.Questions = append(j.Questions, q)
		}
	}
	return nil
}

// List is metadata only; fetching one job loads its saved questions for review.
func (s *Service) QuestionJobs(ctx context.Context, t tenancy.Tenant, p identity.Principal) ([]QuestionJob, error) {
	out := []QuestionJob{}
	err := s.within(ctx, t, p, "ai_questions.create", "TEACHER", func(tx *gorm.DB, p identity.Principal) error {
		return tx.Where("teacher_id=? AND exam_set_id IS NULL", p.User.ID).Order("created_at DESC,id").Limit(50).Find(&out).Error
	})
	return out, err
}
func (s *Service) GetQuestionJob(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, retry bool) (QuestionJob, error) {
	var out QuestionJob
	err := s.within(ctx, t, p, "ai_questions.create", "TEACHER", func(tx *gorm.DB, p identity.Principal) error {
		if err := tx.Where("id=? AND teacher_id=?", id, p.User.ID).Take(&out).Error; err != nil {
			return err
		}
		if retry && out.Status == "FAILED" {
			if out.ExamSetID != nil {
				return conflict("Hãy thử lại từ tiến trình bộ đề AI")
			}
			src, err := sourceTx(tx, p, out.Input)
			if err != nil {
				return err
			}
			if src.Object.Hash != out.SourceHash || src.Instruction != out.Instruction {
				return conflict("Tài liệu hoặc cấu hình đã thay đổi; hãy tạo bộ mới")
			}
			var count int64
			if err = tx.Model(&QuestionJob{}).Where("status IN('QUEUED','PROCESSING')").Count(&count).Error; err != nil {
				return err
			}
			if count >= 200 {
				return conflict("Hàng đợi của trường đang đầy")
			}
			if err = tx.Model(&QuestionJob{}).Where("teacher_id=? AND exam_set_id IS NULL AND status IN('QUEUED','PROCESSING')", p.User.ID).Count(&count).Error; err != nil {
				return err
			}
			if count >= 3 {
				return conflict("Bạn đã có 3 bộ câu hỏi đang chờ hoặc đang tạo")
			}
			out.Status = "QUEUED"
			out.Attempts = 0
			out.ErrorCode = nil
			out.SessionID = p.Session.ID
			out.DispatchID = uuid.New()
			out.UpdatedAt = time.Now().UTC()
			if err = tx.Save(&out).Error; err != nil {
				return err
			}
			if err = emitQuestionJob(tx, out, 0); err != nil {
				return err
			}
		}
		return loadQuestionJobResults(tx, &out)
	})
	return out, err
}

func (s *Service) HandleQuestionGeneration(ctx context.Context, t tenancy.Tenant, event jobs.Event) error {
	var ref struct {
		JobID uuid.UUID `json:"jobId"`
	}
	if event.EventType != QuestionGeneration || json.Unmarshal(event.Payload, &ref) != nil || ref.JobID != event.AggregateID {
		return asynq.SkipRetry
	}
	var row QuestionJob
	if err := s.Store.Within(ctx, t, func(tx *gorm.DB) error { return tx.Where("id=?", ref.JobID).Take(&row).Error }); err != nil {
		return err
	}
	if row.DispatchID != event.OperationID || row.Status != "QUEUED" {
		return nil
	}
	// Waiting does not use a batch attempt. Maintenance redispatches a queued job
	// if the transport eventually exhausts its retries.
	slot, err := s.Slot(ctx, t, row.TeacherID, "QUESTION_JOB", aiqueue.Background, 3*time.Minute)
	if err != nil {
		return err
	}
	defer slot.Release()
	ctx = aiqueue.WithHeld(ctx)
	token := uuid.New()
	claimed := false
	err = s.within(ctx, t, row.principal(), "ai_questions.create", "TEACHER", func(tx *gorm.DB, p identity.Principal) error {
		if err := tx.Where("id=?", row.ID).Take(&row).Error; err != nil {
			return err
		}
		if row.DispatchID != event.OperationID || row.Status != "QUEUED" {
			return nil
		}
		src, err := sourceTx(tx, p, row.Input)
		if err != nil {
			return err
		}
		if src.Object.Hash != row.SourceHash || src.Instruction != row.Instruction {
			return conflict("Tài liệu hoặc cấu hình đã thay đổi")
		}
		row.Attempts++
		row.Status = "PROCESSING"
		row.LeaseToken = &token
		until := time.Now().UTC().Add(3 * time.Minute)
		row.LeaseUntil = &until
		row.UpdatedAt = time.Now().UTC()
		if err = tx.Save(&row).Error; err != nil {
			return err
		}
		claimed = true
		return nil
	})
	if err != nil {
		return s.finishQuestionJobFailure(ctx, t, row, event.OperationID, uuid.Nil, err)
	}
	if !claimed {
		return nil
	}
	batch := row.Input
	batch.Quantity = min(questionBatchSize, row.Quantity-row.Completed)
	_, err = s.generate(ctx, t, row.principal(), batch, "question-job:"+row.DispatchID.String(), uuid.Nil, func(tx *gorm.DB, questions []Question) error {
		var live QuestionJob
		if err := tx.Where("id=? AND dispatch_id=? AND status='PROCESSING' AND lease_token=? AND lease_until>now()", row.ID, event.OperationID, token).Take(&live).Error; err != nil {
			return conflict("Tác vụ đã hết quyền xử lý")
		}
		src, err := sourceTx(tx, row.principal(), live.Input)
		if err != nil {
			return err
		}
		if src.Object.Hash != live.SourceHash || src.Instruction != live.Instruction {
			return conflict("Tài liệu hoặc cấu hình đã thay đổi")
		}
		for _, q := range questions {
			live.QuestionIDs = append(live.QuestionIDs, q.ID)
		}
		live.Completed += len(questions)
		live.Attempts = 0
		live.ErrorCode = nil
		live.LeaseToken = nil
		live.LeaseUntil = nil
		live.UpdatedAt = time.Now().UTC()
		live.Status = "READY"
		if live.Completed < live.Quantity {
			live.Status = "QUEUED"
			live.DispatchID = uuid.New()
		}
		if err = tx.Save(&live).Error; err != nil {
			return err
		}
		if live.Status == "QUEUED" {
			return emitQuestionJob(tx, live, 0)
		}
		return nil
	})
	if err != nil {
		return s.finishQuestionJobFailure(ctx, t, row, event.OperationID, token, err)
	}
	return nil
}
func retryQuestionBatch(err error, attempts int) bool {
	return attempts < 3 && (ai.Retryable(err) || errors.Is(err, ai.ErrOutput) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled))
}
func (s *Service) finishQuestionJobFailure(ctx context.Context, t tenancy.Tenant, row QuestionJob, dispatch, token uuid.UUID, cause error) error {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return s.Store.Within(cleanup, t, func(tx *gorm.DB) error {
		if err := gate(tx); err != nil {
			return err
		}
		var live QuestionJob
		if err := tx.Where("id=?", row.ID).Take(&live).Error; err != nil {
			return err
		}
		if live.DispatchID != dispatch || (token != uuid.Nil && (live.LeaseToken == nil || *live.LeaseToken != token)) {
			return nil
		}
		if live.Status != "QUEUED" && live.Status != "PROCESSING" {
			return nil
		}
		code := "QUESTION_GENERATION_FAILED"
		var ae *ai.Error
		if errors.As(cause, &ae) {
			code = ae.Code
		}
		live.ErrorCode = &code
		live.Status = "FAILED"
		live.LeaseToken = nil
		live.LeaseUntil = nil
		live.UpdatedAt = time.Now().UTC()
		if retryQuestionBatch(cause, live.Attempts) {
			live.Status = "QUEUED"
			live.DispatchID = uuid.New()
		}
		if err := tx.Save(&live).Error; err != nil {
			return err
		}
		if live.Status == "QUEUED" {
			return emitQuestionJob(tx, live, time.Duration(1<<min(live.Attempts+1, 6))*time.Second)
		}
		return nil
	})
}
func (s *Service) RecoverQuestionJobs(ctx context.Context, t tenancy.Tenant) error {
	return s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		if err := gate(tx); err != nil {
			return err
		}
		var rows []QuestionJob
		if err := tx.Where("(status='PROCESSING' AND lease_until<=now()) OR (status='QUEUED' AND updated_at<now()-interval '10 minutes')").Order("updated_at").Limit(50).Find(&rows).Error; err != nil {
			return err
		}
		for _, row := range rows {
			row.Status = "QUEUED"
			row.LeaseToken = nil
			row.LeaseUntil = nil
			row.UpdatedAt = time.Now().UTC()
			row.DispatchID = uuid.New()
			if row.Attempts >= 3 {
				row.Status = "FAILED"
				code := "AI_LEASE_EXPIRED"
				row.ErrorCode = &code
			}
			if err := tx.Save(&row).Error; err != nil {
				return err
			}
			if row.Status == "QUEUED" {
				if err := emitQuestionJob(tx, row, 0); err != nil {
					return err
				}
			}
		}
		return nil
	})
}
