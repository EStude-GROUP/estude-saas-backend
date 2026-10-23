package ailearning

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
	"github.com/EStude-IUH/estude-backend/internal/platform/aiqueue"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"io"
	"strconv"
	"time"
)

const maxAnalysisBacklog = 200
const ClassAnalysis = "assessment.class-analysis.v1"
const ClassAnalysisConsumer = "assessment.class-analysis.v1"

type classAnalysis struct {
	ExamID         uuid.UUID `gorm:"primaryKey"`
	TeacherID      uuid.UUID
	SessionID      uuid.UUID
	OperationID    uuid.UUID
	Status         string
	InputHash      string
	Input          json.RawMessage `gorm:"type:jsonb"`
	Result         json.RawMessage `gorm:"type:jsonb"`
	ResultSnapshot json.RawMessage `gorm:"type:jsonb"`
	ResultHash     *string
	LeaseToken     *uuid.UUID
	LeaseUntil     *time.Time
	Attempts       int
	RequestedAt    time.Time
	StartedAt      *time.Time
	CompletedAt    *time.Time
	Error          *string
}

func (classAnalysis) TableName() string { return "exam_class_analyses" }
func (a classAnalysis) principal() identity.Principal {
	return identity.Principal{User: identity.User{ID: a.TeacherID, Role: "TEACHER"}, Session: identity.Session{ID: a.SessionID}}
}
func analysisState(row *classAnalysis, snapshot map[string]any, hash string) map[string]any {
	n, _ := snapshot["submittedStudentCount"].(int)
	out := map[string]any{"status": "NOT_STARTED", "analysis": nil, "snapshot": nil, "hasNewData": false, "canAnalyze": n > 0, "currentSubmittedStudentCount": n, "requestedAt": nil, "startedAt": nil, "completedAt": nil, "error": nil}
	if row != nil {
		out["status"] = row.Status
		if len(row.Result) > 0 {
			out["analysis"] = row.Result
			out["snapshot"] = row.ResultSnapshot
		}
		out["hasNewData"] = row.ResultHash != nil && *row.ResultHash != hash
		out["requestedAt"] = row.RequestedAt
		out["startedAt"] = row.StartedAt
		out["completedAt"] = row.CompletedAt
		out["error"] = row.Error
	}
	return out
}
func (s *Service) Analysis(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, request, refresh bool) (map[string]any, error) {
	var out map[string]any
	e := s.within(ctx, t, p, "exams.submissions", "TEACHER", func(tx *gorm.DB, p identity.Principal) error {
		snapshot, hash, e := s.Exams.AISnapshotTx(tx, p, id)
		if e != nil {
			return e
		}
		var row classAnalysis
		e = tx.Where("exam_id=?", id).Take(&row).Error
		if e != nil && e != gorm.ErrRecordNotFound {
			return e
		}
		exists := e == nil
		if request {
			if exists && (row.Status == "QUEUED" || row.Status == "PROCESSING" || row.Status == "READY" && (!refresh || row.InputHash == hash)) {
				out = analysisState(&row, snapshot, hash)
				return nil
			}
			if snapshot["submittedStudentCount"].(int) < 1 {
				return invalid("Cần ít nhất một bài đã nộp để phân tích")
			}
			if s.Provider == nil {
				return ai.ErrDisabled
			}
			var pending int64
			if e = tx.Model(&classAnalysis{}).Where("status IN('QUEUED','PROCESSING')").Count(&pending).Error; e != nil {
				return e
			}
			// Reports wait their turn in the AI queue; this only stops an unbounded backlog.
			if pending >= maxAnalysisBacklog {
				return &academic.Error{Status: 429, Message: "Hàng đợi phân tích của trường đang đầy, vui lòng thử lại sau"}
			}
			encoded, _ := json.Marshal(snapshot)
			row.ExamID = id
			row.TeacherID = p.User.ID
			row.SessionID = p.Session.ID
			row.OperationID = uuid.New()
			row.Status = "QUEUED"
			row.InputHash = hash
			row.Input = encoded
			row.LeaseToken = nil
			row.LeaseUntil = nil
			row.Attempts = 0
			row.RequestedAt = time.Now().UTC()
			row.StartedAt = nil
			row.Error = nil
			if e = tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&row).Error; e != nil {
				return e
			}
			if e = jobs.EmitFor(tx, ClassAnalysis, ClassAnalysisConsumer, id, 1, row.OperationID, map[string]any{"examId": id, "operationId": row.OperationID}); e != nil {
				return e
			}
			exists = true
		}
		if exists {
			out = analysisState(&row, snapshot, hash)
		} else {
			out = analysisState(nil, snapshot, hash)
		}
		return nil
	})
	return out, e
}

type analysisItem struct {
	Title    string `json:"title"`
	Evidence string `json:"evidence"`
}
type analysisRecommendation struct {
	Priority string `json:"priority"`
	Title    string `json:"title"`
	Action   string `json:"action"`
}
type analysisNarrative struct {
	Headline        string                   `json:"headline"`
	Summary         string                   `json:"summary"`
	Strengths       []analysisItem           `json:"strengths"`
	Concerns        []analysisItem           `json:"concerns"`
	Recommendations []analysisRecommendation `json:"recommendations"`
	LessonPlan      struct {
		Focus           string   `json:"focus"`
		Objective       string   `json:"objective"`
		Activities      []string `json:"activities"`
		DurationMinutes int      `json:"durationMinutes"`
	} `json:"lessonPlan"`
}

func analysisSchema() any {
	item := objectSchema(map[string]any{"title": stringSchema(), "evidence": stringSchema()})
	return objectSchema(map[string]any{"headline": stringSchema(), "summary": stringSchema(), "strengths": map[string]any{"type": "array", "items": item, "maxItems": 8}, "concerns": map[string]any{"type": "array", "items": item, "maxItems": 8}, "recommendations": map[string]any{"type": "array", "maxItems": 8, "items": objectSchema(map[string]any{"priority": stringSchema(), "title": stringSchema(), "action": stringSchema()})}, "lessonPlan": objectSchema(map[string]any{"focus": stringSchema(), "objective": stringSchema(), "activities": map[string]any{"type": "array", "items": stringSchema(), "maxItems": 8}, "durationMinutes": map[string]any{"type": "integer"}})})
}
func validateAnalysis(raw json.RawMessage) (analysisNarrative, error) {
	if ai.ValidateShape(raw, analysisSchema()) != nil {
		return analysisNarrative{}, ai.ErrOutput
	}
	var v analysisNarrative
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&v) != nil || dec.Decode(&struct{}{}) != io.EOF {
		return v, ai.ErrOutput
	}
	valid := func(s string, max int) bool { return len([]rune(s)) >= 2 && len([]rune(s)) <= max }
	if !valid(v.Headline, 300) || !valid(v.Summary, 4000) || len(v.Strengths) > 8 || len(v.Concerns) > 8 || len(v.Recommendations) > 8 || len(v.LessonPlan.Activities) > 8 || !valid(v.LessonPlan.Focus, 500) || !valid(v.LessonPlan.Objective, 1000) || v.LessonPlan.DurationMinutes < 1 || v.LessonPlan.DurationMinutes > 180 {
		return v, ai.ErrOutput
	}
	for _, rows := range [][]analysisItem{v.Strengths, v.Concerns} {
		for _, r := range rows {
			if !valid(r.Title, 300) || !valid(r.Evidence, 2000) {
				return v, ai.ErrOutput
			}
		}
	}
	for _, r := range v.Recommendations {
		if !map[string]bool{"HIGH": true, "MEDIUM": true, "LOW": true}[r.Priority] || !valid(r.Title, 300) || !valid(r.Action, 2000) {
			return v, ai.ErrOutput
		}
	}
	for _, a := range v.LessonPlan.Activities {
		if !valid(a, 1000) {
			return v, ai.ErrOutput
		}
	}
	return v, nil
}
func presentAnalysis(v analysisNarrative, model string) map[string]any {
	raw, _ := json.Marshal(v)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	out["generatedAt"] = time.Now().UTC()
	out["source"] = "AI"
	out["model"] = model
	out["analysisScope"] = "ASSESSMENT_ONLY"
	out["materialContext"] = map[string]any{"available": false, "readyMaterialCount": 0}
	out["knowledgeGaps"] = []any{}
	return out
}
func (s *Service) HandleClassAnalysis(ctx context.Context, t tenancy.Tenant, event jobs.Event) (result error) {
	var ref struct {
		ExamID      uuid.UUID `json:"examId"`
		OperationID uuid.UUID `json:"operationId"`
	}
	if event.EventType != ClassAnalysis || json.Unmarshal(event.Payload, &ref) != nil || ref.ExamID != event.AggregateID || ref.OperationID != event.OperationID {
		return asynq.SkipRetry
	}
	var row classAnalysis
	e := s.Store.Within(ctx, t, func(tx *gorm.DB) error { return tx.Where("exam_id=?", ref.ExamID).Take(&row).Error })
	if e != nil {
		return e
	}
	if row.OperationID != ref.OperationID || row.Status == "READY" || row.Status == "FAILED" {
		return nil
	}
	if e = s.RecoverAnalyses(ctx, t); e != nil {
		return e
	}
	// Wait for a turn before claiming: when the school is busy the report stays QUEUED and the
	// event is retried later, without spending one of its three attempts.
	slot, e := s.Slot(ctx, t, row.TeacherID, "CLASS_ANALYSIS", aiqueue.Background, 3*time.Minute)
	if e != nil {
		return e
	}
	defer slot.Release()
	ctx = aiqueue.WithHeld(ctx)
	token := uuid.New()
	var prompt string
	e = s.within(ctx, t, row.principal(), "exams.submissions", "TEACHER", func(tx *gorm.DB, p identity.Principal) error {
		if e := tx.Where("exam_id=? AND operation_id=?", ref.ExamID, ref.OperationID).Take(&row).Error; e != nil {
			return e
		}
		if row.Status != "QUEUED" {
			return conflict("Báo cáo đang xử lý")
		}
		_, hash, e := s.Exams.AISnapshotTx(tx, p, row.ExamID)
		if e != nil {
			return e
		}
		if hash != row.InputHash {
			return conflict("Dữ liệu bài thi đã thay đổi; hãy yêu cầu phân tích mới")
		}
		now := time.Now().UTC()
		row.Attempts++
		lease := now.Add(3 * time.Minute)
		row.Status = "PROCESSING"
		row.LeaseToken = &token
		row.LeaseUntil = &lease
		row.StartedAt = &now
		if e = tx.Model(&row).Updates(map[string]any{"status": "PROCESSING", "lease_token": token, "lease_until": lease, "attempts": row.Attempts, "started_at": now, "error": nil}).Error; e != nil {
			return e
		}
		prompt = "Phân tích kết quả lớp bằng tiếng Việt từ thống kê dưới đây. Chỉ nhận xét dữ kiện đã chấm xong. Dữ liệu ít hoặc bài chưa chấm phải nói rõ giới hạn, không suy diễn năng lực từng học sinh hay quan hệ nhân quả. Không bịa trích dẫn tài liệu; phạm vi chỉ ASSESSMENT_ONLY. Đề xuất hoạt động dạy học khả thi, không có quyết định tự động về học sinh. Dữ kiện JSON: " + string(row.Input)
		return nil
	})
	if e != nil {
		if row.Status == "PROCESSING" && row.LeaseToken != nil && *row.LeaseToken != token {
			return e
		}
		return s.failAnalysis(ctx, t, ref.ExamID, ref.OperationID, uuid.Nil, e, false)
	}
	guard := func(tx *gorm.DB, p identity.Principal) error {
		var live classAnalysis
		if e := tx.Where("exam_id=? AND operation_id=? AND status='PROCESSING' AND lease_token=? AND lease_until>now()", row.ExamID, row.OperationID, token).Take(&live).Error; e != nil {
			return conflict("Phân tích đã mất lease")
		}
		_, hash, e := s.Exams.AISnapshotTx(tx, p, row.ExamID)
		if e != nil {
			return e
		}
		if hash != row.InputHash {
			return conflict("Dữ liệu bài thi đã thay đổi; chưa công bố phân tích")
		}
		return nil
	}
	var narrative analysisNarrative
	_, e = s.JSON(ctx, t, row.principal(), "exams.submissions", "TEACHER", "CLASS_ANALYSIS", "class:"+row.OperationID.String()+":"+strconv.Itoa(row.Attempts), prompt, analysisSchema(), guard, func(raw json.RawMessage) error { var e error; narrative, e = validateAnalysis(raw); return e }, func(tx *gorm.DB, raw json.RawMessage) error {
		value, _ := json.Marshal(presentAnalysis(narrative, s.Provider.Model()))
		return tx.Model(&classAnalysis{}).Where("exam_id=? AND operation_id=? AND lease_token=?", row.ExamID, row.OperationID, token).Updates(map[string]any{"status": "READY", "result": json.RawMessage(value), "result_hash": row.InputHash, "result_snapshot": row.Input, "lease_token": nil, "lease_until": nil, "completed_at": time.Now().UTC(), "error": nil}).Error
	})
	if e != nil {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		retry := ai.Retryable(e) && row.Attempts < 3
		if failure := s.failAnalysis(cleanup, t, row.ExamID, row.OperationID, token, e, retry); failure != nil {
			return failure
		}
		if retry {
			return e
		}
	}
	return nil
}
func (s *Service) failAnalysis(ctx context.Context, t tenancy.Tenant, id, operation, token uuid.UUID, cause error, retry bool) error {
	return s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		if e := gate(tx); e != nil {
			return e
		}
		q := tx.Model(&classAnalysis{}).Where("exam_id=? AND operation_id=? AND status IN('QUEUED','PROCESSING')", id, operation)
		if token != uuid.Nil {
			q = q.Where("lease_token=?", token)
		}
		status := "FAILED"
		if retry {
			status = "QUEUED"
		}
		code := "ANALYSIS_INPUT_OR_PROVIDER_UNAVAILABLE"
		var ae *ai.Error
		if errors.As(cause, &ae) {
			code = ae.Code
		}
		return q.Updates(map[string]any{"status": status, "lease_token": nil, "lease_until": nil, "error": code}).Error
	})
}
func (s *Service) RecoverAnalyses(ctx context.Context, t tenancy.Tenant) error {
	return s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		if e := gate(tx); e != nil {
			return e
		}
		return tx.Model(&classAnalysis{}).Where("status='PROCESSING' AND lease_until<=now()").Updates(map[string]any{"status": gorm.Expr("CASE WHEN attempts>=3 THEN 'FAILED' ELSE 'QUEUED' END"), "lease_token": nil, "lease_until": nil, "error": "ANALYSIS_LEASE_EXPIRED"}).Error
	})
}
