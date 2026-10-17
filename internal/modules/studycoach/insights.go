package studycoach

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"io"
	"time"
)

type insightRow struct {
	ID         uuid.UUID
	OwnerID    uuid.UUID
	Scope      string
	MaterialID *uuid.UUID
	InputHash  string
	Payload    json.RawMessage `gorm:"type:jsonb"`
	CreatedAt  time.Time
}

func (insightRow) TableName() string { return "study_insights" }

type InsightInput struct {
	Scope      string     `json:"scope"`
	DocumentID *uuid.UUID `json:"documentId,omitempty"`
	Language   string     `json:"language"`
}

func (s *Service) insightSnapshotTx(tx *gorm.DB, owner uuid.UUID, in InsightInput) (map[string]any, string, error) {
	if in.Language != "" && in.Language != "vi" && in.Language != "en" {
		return nil, "", invalid("Ngôn ngữ không hợp lệ")
	}
	if in.Scope != "DOCUMENT" && in.Scope != "STUDENT" || in.Scope == "DOCUMENT" && (in.DocumentID == nil || *in.DocumentID == uuid.Nil) || in.Scope == "STUDENT" && in.DocumentID != nil {
		return nil, "", invalid("Phạm vi insight không hợp lệ")
	}
	document := uuid.Nil
	if in.DocumentID != nil {
		document = *in.DocumentID
		if _, e := materialTx(tx, owner, document); e != nil {
			return nil, "", e
		}
	}
	masteries, activity, e := masteriesTx(tx, owner, MasteryFilters{DocumentID: document})
	if e != nil {
		return nil, "", e
	}
	rows := []Attempt{}
	q := tx.Where("owner_id=?", owner)
	if document != uuid.Nil {
		q = q.Where("material_id=?", document)
	}
	if e = q.Order("id").Limit(1000).Find(&rows).Error; e != nil {
		return nil, "", e
	}
	total, completed, answered, correct, incorrect, questions := len(rows), 0, 0, 0, 0, 0
	score := 0.0
	for _, a := range rows {
		if a.Status != "SUBMITTED" {
			continue
		}
		var r struct {
			AnsweredCount, CorrectCount, IncorrectCount, TotalQuestions int
			Score                                                       float64
		}
		if json.Unmarshal(a.Result, &r) != nil {
			continue
		}
		completed++
		answered += r.AnsweredCount
		correct += r.CorrectCount
		incorrect += r.IncorrectCount
		questions += r.TotalQuestions
		score += r.Score
	}
	var accuracy any
	if answered > 0 {
		accuracy = float64(correct) / float64(answered)
	}
	ratings := []struct {
		Rating int
		Total  int64
	}{}
	rq := tx.Table("study_learning_events").Select("(result->'schedule'->>'lastRating')::int AS rating,count(*) AS total").Where("owner_id=? AND kind='FLASHCARD_REVIEWED'", owner)
	if document != uuid.Nil {
		rq = rq.Where("material_id=?", document)
	}
	if e = rq.Group("rating").Scan(&ratings).Error; e != nil {
		return nil, "", e
	}
	flash := map[string]any{"reviewCount": activity["flashcardReviewCount"], "againCount": int64(0), "hardCount": int64(0), "goodCount": int64(0), "easyCount": int64(0)}
	for _, r := range ratings {
		k := map[int]string{1: "againCount", 2: "hardCount", 3: "goodCount", 4: "easyCount"}[r.Rating]
		if k != "" {
			flash[k] = r.Total
		}
	}
	out := map[string]any{"mastery": masteries, "activity": activity, "quiz": map[string]any{"attemptCount": total, "completedAttempts": completed, "questionCount": questions, "score": score, "answeredCount": answered, "correctCount": correct, "incorrectCount": incorrect, "accuracy": accuracy, "meanResponseTimeMs": nil}, "flashcards": flash, "window": map[string]any{"omittedConceptCount": 0, "invalidQuizSignals": 0, "algorithmVersion": "BETA_MASTERY_V1", "minimumEvidenceRequired": 3, "attemptWindowLimit": 1000}, "scope": in.Scope, "documentId": in.DocumentID, "language": in.Language}
	model := ""
	if s.Provider != nil {
		model = s.Provider.Model()
	}
	out["window"].(map[string]any)["providerModel"] = model
	encoded, _ := json.Marshal(out)
	return out, ai.Digest(encoded), nil
}
func insightView(row insightRow, currentHash string) (map[string]any, error) {
	var out map[string]any
	e := json.Unmarshal(row.Payload, &out)
	if e == nil {
		out["isFresh"] = row.InputHash == currentHash
	}
	return out, e
}
func (s *Service) Insights(ctx context.Context, t tenancy.Tenant, p identity.Principal, in InsightInput, id uuid.UUID, generate bool) (any, error) {
	if in.Language == "" {
		in.Language = "vi"
	}
	var out any
	var snapshot map[string]any
	var hash string
	var stored *insightRow
	permission := "study.read"
	if generate {
		permission = "study.create"
	}
	var e error
	e = s.within(ctx, t, p, permission, func(tx *gorm.DB, p identity.Principal) error {
		if !s.InsightsEnabled {
			return &academic.Error{Status: 503, Message: "Phân tích Study Coach chưa được bật"}
		}
		if id != uuid.Nil {
			var row insightRow
			if e := tx.Where("id=? AND owner_id=?", id, p.User.ID).Take(&row).Error; e != nil {
				return e
			}
			in.Scope = row.Scope
			in.DocumentID = row.MaterialID
			var locale struct{ Language string }
			if e := json.Unmarshal(row.Payload, &locale); e != nil {
				return e
			}
			in.Language = locale.Language
			snapshot, hash, e = s.insightSnapshotTx(tx, p.User.ID, in)
			if e != nil {
				return e
			}
			out, e = insightView(row, hash)
			return e
		}
		var e error
		snapshot, hash, e = s.insightSnapshotTx(tx, p.User.ID, in)
		if e != nil {
			return e
		}
		rows := []insightRow{}
		q := tx.Where("owner_id=? AND scope=? AND payload->>'language'=?", p.User.ID, in.Scope, in.Language)
		if in.DocumentID != nil {
			q = q.Where("material_id=?", in.DocumentID)
		} else {
			q = q.Where("material_id IS NULL")
		}
		if e = q.Order("created_at DESC,id").Limit(20).Find(&rows).Error; e != nil {
			return e
		}
		items := []any{}
		for _, r := range rows {
			v, e := insightView(r, hash)
			if e != nil {
				return e
			}
			items = append(items, v)
			if r.InputHash == hash {
				row := r
				stored = &row
			}
		}
		if generate && stored != nil {
			out, e = insightView(*stored, hash)
			return e
		}
		out = map[string]any{"items": items, "total": len(items)}
		return nil
	})
	if e != nil || !generate || id != uuid.Nil || stored != nil {
		return out, e
	}
	masteries := snapshot["mastery"].([]Mastery)
	strengths, weak, actions := []any{}, []any{}, []any{}
	sufficient := false
	for _, m := range masteries {
		v := map[string]any{"conceptId": m.ConceptID, "conceptName": m.ConceptName, "topicId": m.TopicID, "documentId": m.DocumentID, "masteryScore": m.MasteryScore, "evidenceCount": m.EvidenceCount, "correctEvidence": m.CorrectEvidence, "incorrectEvidence": m.IncorrectEvidence, "state": m.State, "targetDifficulty": m.TargetDifficulty, "updatedAt": m.UpdatedAt, "reason": "Dựa trên đáp án bài ôn tập đã nộp; không phải điểm đánh giá chính thức"}
		if m.EvidenceCount >= 3 {
			sufficient = true
			if m.State == "STRONG" || m.State == "PROFICIENT" {
				strengths = append(strengths, v)
			} else {
				weak = append(weak, v)
			}
		}
		if m.State == "NEW" || m.State == "NEEDS_SUPPORT" {
			a := map[string]any{}
			for k, value := range v {
				a[k] = value
			}
			a["actionType"] = "PRACTICE"
			a["priority"] = 1
			actions = append(actions, a)
		}
	}
	if len(actions) > 10 {
		actions = actions[:10]
	}
	source := "INSUFFICIENT_DATA"
	summary := "Chưa đủ bằng chứng để kết luận. Hãy làm thêm bài ôn tập; tự đánh giá flashcard không làm tăng mastery."
	if sufficient {
		source = "FALLBACK"
		summary = "Gợi ý dựa trên lịch sử ôn tập. Kết quả có độ bất định và không thay thế đánh giá của giáo viên."
	}
	result := snapshot
	result["id"] = uuid.New()
	result["status"] = "COMPLETED"
	result["source"] = source
	result["summary"] = summary
	result["strengths"] = strengths
	result["weakAreas"] = weak
	result["progress"] = []any{}
	result["nextActions"] = actions
	result["isFresh"] = true
	result["generatedAt"] = time.Now().UTC()
	result["errorCode"] = nil
	result["providerFailureRetryable"] = false
	result["canRegenerateSameInput"] = false
	guard := func(tx *gorm.DB, p identity.Principal) error {
		if !s.InsightsEnabled {
			return &academic.Error{Status: 503, Message: "Phân tích Study Coach chưa được bật"}
		}
		if e := gate(tx); e != nil {
			return e
		}
		_, current, e := s.insightSnapshotTx(tx, p.User.ID, in)
		if e != nil {
			return e
		}
		if current != hash {
			return conflict("Hoạt động học tập đã thay đổi; hãy tạo gợi ý mới")
		}
		return nil
	}
	save := func(tx *gorm.DB) error {
		payload, _ := json.Marshal(result)
		return tx.Create(&insightRow{ID: result["id"].(uuid.UUID), OwnerID: p.User.ID, Scope: in.Scope, MaterialID: in.DocumentID, InputHash: hash, Payload: payload, CreatedAt: time.Now().UTC()}).Error
	}
	if sufficient && s.AI != nil && s.Provider != nil {
		encoded, _ := json.Marshal(snapshot)
		language := "tiếng Việt"
		if in.Language == "en" {
			language = "tiếng Anh"
		}
		prompt := fmt.Sprintf("Viết tóm tắt học tập ngắn bằng %s,", language) + " chỉ dựa trên dữ kiện sau. Không chẩn đoán năng lực, không khẳng định chắc chắn, không coi flashcard tự đánh giá là bằng chứng trả lời đúng, không tạo số liệu hay xu hướng không có dữ liệu. " + string(encoded)
		var narrative struct {
			Summary string `json:"summary"`
		}
		validate := func(raw json.RawMessage) error {
			if ai.ValidateShape(raw, obj(map[string]any{"summary": str()})) != nil {
				return ai.ErrOutput
			}
			dec := json.NewDecoder(bytes.NewReader(raw))
			dec.DisallowUnknownFields()
			if dec.Decode(&narrative) != nil || dec.Decode(&struct{}{}) != io.EOF || !text(narrative.Summary, 8, 4000) {
				return ai.ErrOutput
			}
			return nil
		}
		_, e = s.AI.JSON(ctx, t, p, "study.create", "STUDENT", "STUDY_INSIGHT", "insight:"+hash, prompt, obj(map[string]any{"summary": str()}), guard, validate, func(tx *gorm.DB, raw json.RawMessage) error {
			result["summary"] = narrative.Summary
			result["source"] = "AI"
			return save(tx)
		})

		if e != nil {
			var providerError *ai.Error
			if !errors.As(e, &providerError) {
				return nil, e
			}
			result["source"] = "FALLBACK"
			result["status"] = "FAILED"
			result["errorCode"] = providerError.Code
			result["providerFailureRetryable"] = providerError.Retryable
			e = s.within(ctx, t, p, "study.create", func(tx *gorm.DB, p identity.Principal) error {
				if e := guard(tx, p); e != nil {
					return e
				}
				return save(tx)
			})
			if e != nil {
				return nil, e
			}
		}
		return result, nil
	}
	e = s.within(ctx, t, p, "study.create", func(tx *gorm.DB, p identity.Principal) error {
		if e := guard(tx, p); e != nil {
			return e
		}
		return save(tx)
	})
	return result, e
}
