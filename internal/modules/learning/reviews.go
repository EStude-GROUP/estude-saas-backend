package learning

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"strings"
	"time"
)

type Review struct {
	ID              uuid.UUID `json:"id"`
	AnalysisID      uuid.UUID `json:"analysisId"`
	TargetKey       string    `json:"targetKey"`
	TeacherID       uuid.UUID `json:"teacherId"`
	OriginalText    string    `json:"originalText"`
	EffectiveText   *string   `json:"effectiveText"`
	Decision        string    `json:"decision"`
	Reason          string    `json:"reason"`
	Version         int64     `json:"version"`
	AnalysisVersion int64     `json:"analysisVersion"`
	ReviewedAt      time.Time `json:"reviewedAt"`
}

func (Review) TableName() string { return "study_ai_reviews" }

type ReviewHistory struct {
	Review
	ReviewID uuid.UUID `json:"reviewId"`
}

func (ReviewHistory) TableName() string { return "study_ai_review_history" }

type Feedback struct {
	ID              uuid.UUID `json:"id"`
	AnalysisID      uuid.UUID `json:"analysisId"`
	TargetKey       string    `json:"targetKey"`
	ReporterID      uuid.UUID `json:"reporterId"`
	Reason          string    `json:"reason"`
	Comment         string    `json:"comment"`
	AnalysisVersion int64     `json:"analysisVersion"`
	CreatedAt       time.Time `json:"createdAt"`
}

func (Feedback) TableName() string { return "study_ai_feedback" }

type ReviewInput struct {
	TargetKey               string  `json:"targetKey"`
	Decision                string  `json:"decision"`
	EffectiveText           *string `json:"effectiveText"`
	Reason                  string  `json:"reason"`
	ExpectedVersion         int64   `json:"expectedVersion"`
	ExpectedAnalysisVersion int64   `json:"expectedAnalysisVersion"`
}
type FeedbackInput struct {
	TargetKey               string `json:"targetKey"`
	Reason                  string `json:"reason"`
	Comment                 string `json:"comment"`
	ExpectedAnalysisVersion int64  `json:"expectedAnalysisVersion"`
}

func targetTx(tx *gorm.DB, a Analysis, key string) (string, error) {
	var r AnalysisReport
	if e := json.Unmarshal(a.Report, &r); e != nil {
		return "", e
	}
	if key == "SUMMARY" {
		return r.Summary, nil
	}
	for _, area := range r.WeakAreas {
		if key == "AREA:"+area.ID.String()+":DIAGNOSIS" {
			return area.Diagnosis, nil
		}
		if key == "AREA:"+area.ID.String()+":REVIEW" {
			return area.ReviewSummary, nil
		}
	}
	if strings.HasPrefix(key, "QUESTION:") {
		id, e := uuid.Parse(strings.TrimPrefix(key, "QUESTION:"))
		if e != nil {
			return "", invalid("Target không hợp lệ")
		}
		var set PracticeSet
		if e = tx.Where("analysis_id=?", a.ID).Take(&set).Error; e != nil {
			return "", e
		}
		for _, q := range set.Questions {
			if q.QuestionID == id {
				return q.Content, nil
			}
		}
	}
	if strings.HasPrefix(key, "TOPIC:") {
		for _, q := range r.TopicSuggestions {
			if "TOPIC:"+fmt.Sprint(q["questionId"]) == key {
				name, ok := q["topicName"].(string)
				if !ok {
					return "", invalid("Chủ đề không hợp lệ")
				}
				return name, nil
			}
		}
	}
	return "", invalid("Nhận định không thuộc báo cáo")
}
func applyReviews(report map[string]any, reviews []Review, version int64) {
	states := map[string]any{}
	for _, r := range reviews {
		if r.AnalysisVersion != version {
			continue
		}
		effective := any("Nhận định này đã được giáo viên bác bỏ.")
		if r.EffectiveText != nil {
			effective = *r.EffectiveText
		}
		applied := false
		if r.TargetKey == "SUMMARY" && report["summary"] == r.OriginalText {
			report["summary"] = effective
			applied = true
		}
		if areas, ok := report["weakAreas"].([]any); ok {
			for _, item := range areas {
				area, _ := item.(map[string]any)
				id, _ := area["id"].(string)
				for suffix, field := range map[string]string{"DIAGNOSIS": "diagnosis", "REVIEW": "reviewSummary"} {
					if r.TargetKey == "AREA:"+id+":"+suffix && area[field] == r.OriginalText {
						area[field] = effective
						applied = true
					}
				}
			}
		}

		if strings.HasPrefix(r.TargetKey, "TOPIC:") && r.EffectiveText != nil {
			var topic struct {
				TopicID   uuid.UUID `json:"topicId"`
				TopicName string    `json:"topicName"`
			}
			if json.Unmarshal([]byte(*r.EffectiveText), &topic) == nil && topic.TopicID != uuid.Nil {
				if suggestions, ok := report["topicSuggestions"].([]any); ok {
					for _, item := range suggestions {
						v, _ := item.(map[string]any)
						if "TOPIC:"+stringValue(v["questionId"]) == r.TargetKey {
							v["topicName"], v["confirmedTopicId"] = topic.TopicName, topic.TopicID
						}
					}
				}
				exam, _ := report["exam"].(map[string]any)
				class, e1 := uuid.Parse(stringValue(exam["classId"]))
				subject, e2 := uuid.Parse(stringValue(exam["subjectId"]))
				question, e3 := uuid.Parse(strings.TrimPrefix(r.TargetKey, "TOPIC:"))
				if e1 == nil && e2 == nil && e3 == nil {
					old := stable("learning-objective", class, subject, "question:"+question.String(), 1).String()
					for _, field := range []string{"topicPerformance", "weakAreas", "learningProfile"} {
						items, _ := report[field].([]any)
						for _, item := range items {
							v, _ := item.(map[string]any)
							if v["objectiveId"] == old {
								v["topicName"] = topic.TopicName
							}
						}
					}
				}
			}
		}
		if applied || strings.HasPrefix(r.TargetKey, "QUESTION:") || strings.HasPrefix(r.TargetKey, "TOPIC:") {
			states[r.TargetKey] = map[string]any{"decision": r.Decision, "version": r.Version, "reason": r.Reason, "analysisVersion": r.AnalysisVersion}
		}
	}
	report["reviewStates"] = states
}
func (s *Service) Review(ctx context.Context, t tenancy.Tenant, p identity.Principal, exam, student, attempt uuid.UUID, in ReviewInput) (Review, error) {
	var out Review
	if !one(in.Decision, "CONFIRMED", "EDITED", "REJECTED") || !text(in.Reason, 1, 2000) || !text(in.TargetKey, 1, 160) || in.ExpectedVersion < 0 || in.ExpectedAnalysisVersion < 1 {
		return out, invalid("Duyệt nhận định cần phiên bản báo cáo, quyết định và lý do")
	}
	if in.Decision == "EDITED" && (in.EffectiveText == nil || !text(*in.EffectiveText, 1, 4000)) {
		return out, invalid("Thiếu nội dung đã sửa")
	}
	e := s.within(ctx, t, p, "exams.submissions", func(tx *gorm.DB, p identity.Principal) error {
		source, e := s.Exams.LearningAttemptTx(ctx, tx, t, p, exam, student, attempt, true)
		if e != nil {
			return e
		}
		var a Analysis
		if e = tx.Where("attempt_id=? AND student_id=? AND exam_id=?", attempt, student, exam).Take(&a).Error; e != nil {
			return e
		}
		if a.Version != in.ExpectedAnalysisVersion || a.InputHash != sourceVersion(source) {
			return conflict("Báo cáo hoặc bài gốc đã thay đổi; hãy tải lại")
		}
		original, e := targetTx(tx, a, in.TargetKey)
		if e != nil {
			return e
		}
		id := stable("review", a.ID, in.TargetKey)
		e = tx.Where("id=?", id).Take(&out).Error
		if e != nil && e != gorm.ErrRecordNotFound {
			return e
		}
		if out.Version != in.ExpectedVersion {
			return conflict("Nhận định đã được xử lý ở nơi khác")
		}
		effective := in.EffectiveText
		if in.Decision == "CONFIRMED" {
			effective = &original
		} else if in.Decision == "REJECTED" {
			effective = nil
		}
		if strings.HasPrefix(in.TargetKey, "TOPIC:") && effective != nil {
			if !text(*effective, 2, 120) {
				return invalid("Tên chủ đề cần từ 2 đến 120 ký tự")
			}
			materials, e := content.LearningMaterialsTx(tx, p, source.Exam.ClassID, source.Exam.SubjectID, source.Exam.TeacherID)
			if e != nil {
				return e
			}
			var report AnalysisReport
			if e = json.Unmarshal(a.Report, &report); e != nil {
				return e
			}
			available := false
			for _, suggestion := range report.TopicSuggestions {
				if "TOPIC:"+stringValue(suggestion["questionId"]) != in.TargetKey {
					continue
				}
				refs, _ := suggestion["sourceReferences"].([]any)
				for _, v := range refs {
					ref, _ := v.(map[string]any)
					for _, m := range materials {
						if ref["materialId"] == m.ID.String() {
							available = true
						}
					}
				}
			}
			if !available {
				return conflict("Nguồn chủ đề không còn sẵn sàng")
			}
			topic, e := content.QuestionCatalogTx(tx, p, source.Exam.SubjectID, nil, *effective)
			if e != nil {
				return e
			}
			encoded := string(raw(map[string]any{"topicId": topic.ID, "topicName": topic.Name}))
			effective = &encoded
		}
		out = Review{id, a.ID, in.TargetKey, p.User.ID, original, effective, in.Decision, strings.TrimSpace(in.Reason), out.Version + 1, a.Version, s.now()}
		if e = tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&out).Error; e != nil {
			return e
		}
		history := ReviewHistory{out, out.ID}
		history.ID = uuid.New()
		if e = tx.Create(&history).Error; e != nil {
			return e
		}
		return s.before(tx, "AI_REVIEWED")
	})
	return out, e
}
func (s *Service) Feedback(ctx context.Context, t tenancy.Tenant, p identity.Principal, exam, student, attempt uuid.UUID, in FeedbackInput) (Feedback, error) {
	var out Feedback
	if !one(in.Reason, "WRONG_KNOWLEDGE", "OUT_OF_SCOPE", "INSUFFICIENT_EVIDENCE", "UNCLEAR") || !text(in.TargetKey, 1, 160) || !text(in.Comment, 0, 2000) || in.ExpectedAnalysisVersion < 1 {
		return out, invalid("Phản hồi AI không hợp lệ")
	}
	perm := "study.read"
	if p.User.Role == "TEACHER" {
		perm = "exams.submissions"
	}
	e := s.within(ctx, t, p, perm, func(tx *gorm.DB, p identity.Principal) error {
		if _, e := s.Exams.LearningAttemptTx(ctx, tx, t, p, exam, student, attempt, false); e != nil {
			return e
		}
		var a Analysis
		if e := tx.Where("attempt_id=?", attempt).Take(&a).Error; e != nil {
			return e
		}
		if a.Version != in.ExpectedAnalysisVersion {
			return conflict("Nhận định đã thay đổi")
		}
		if _, e := targetTx(tx, a, in.TargetKey); e != nil {
			return e
		}
		out = Feedback{uuid.New(), a.ID, in.TargetKey, p.User.ID, in.Reason, strings.TrimSpace(in.Comment), a.Version, s.now()}
		return tx.Create(&out).Error
	})
	return out, e
}
