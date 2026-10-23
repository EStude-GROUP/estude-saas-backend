package exams

import (
	"context"
	"github.com/EStude-IUH/estude-backend/internal/modules/gradebook"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/modules/notifications"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"strings"
)

type GradeInput struct {
	Score    *float64 `json:"score"`
	Feedback string   `json:"feedback"`
	Reason   string   `json:"reason"`
	Revision *int64   `json:"revision"`
}

func (s *Service) Grade(ctx context.Context, t tenancy.Tenant, p identity.Principal, id, question uuid.UUID, in GradeInput, final bool) (map[string]any, error) {
	var out map[string]any
	if strings.TrimSpace(in.Reason) == "" || len([]rune(in.Reason)) > 1000 || len([]rune(in.Feedback)) > 4000 {
		return out, invalid("Cần ghi lý do chấm hợp lệ")
	}
	e := s.within(ctx, t, p, true, "exams.submissions", func(tx *gorm.DB, p identity.Principal) error {
		a, e := attempt(tx, id)
		if e != nil {
			return e
		}
		v, e := load(tx, a.ExamID)
		if e != nil {
			return e
		}
		if _, e = s.teacher(tx, p, v, "GRADE"); e != nil {
			return e
		}
		if v.ArchivedAt != nil || a.Status != "SUBMITTED" {
			return conflict("Chỉ chấm bài đã nộp, chưa lưu trữ")
		}
		if in.Revision != nil && *in.Revision != a.Revision {
			return conflict("Điểm vừa đổi; tải lại")
		}
		qs, e := decodeQuestions(a.QuestionSnapshot)
		if e != nil {
			return e
		}
		before := a
		action := "ESSAY_GRADED"
		if final {
			if a.GradingStatus == "FINALIZED" {
				out, e = s.attemptView(ctx, tx, t, p, v, a, true)
				return e
			}
			_, _, pending, e := scoreQuestions(qs, a.Answers, a.ManualGrades)
			if e != nil {
				return e
			}
			if pending {
				return invalid("Cần chấm đủ câu tự luận")
			}
			a.GradingStatus = "FINALIZED"
			now := s.now()
			a.FinalizedAt = &now
			a.FinalizedBy = &p.User.ID
			action = "EXAM_ATTEMPT_FINALIZED"
		} else {
			found := false
			for _, q := range qs {
				if q.QuestionID != question {
					continue
				}
				found = true
				if q.Type != "ESSAY" || q.FaultPolicy != "" || in.Score == nil || !gradebook.ValidScore(*in.Score, q.Points) {
					return invalid("Câu tự luận/điểm không hợp lệ")
				}
			}
			if !found {
				return invalid("Câu không thuộc snapshot")
			}
			manual := []ManualGrade{}
			for _, g := range a.ManualGrades {
				if g.QuestionID == question {
					if g.Score == *in.Score && g.Feedback == strings.TrimSpace(in.Feedback) {
						out, e = s.attemptView(ctx, tx, t, p, v, a, true)
						return e
					}
					action = "ESSAY_REGRADED"
				} else {
					manual = append(manual, g)
				}
			}
			manual = append(manual, ManualGrade{QuestionID: question, Score: gradebook.Quantize(*in.Score), Feedback: strings.TrimSpace(in.Feedback), GradedBy: p.User.ID, GradedAt: s.now()})
			a.ManualGrades = manual
			a.GradingStatus = "PARTIAL"
			a.FinalizedAt = nil
			a.FinalizedBy = nil
		}
		score, correct, _, e := scoreQuestions(qs, a.Answers, a.ManualGrades)
		if e != nil {
			return e
		}
		a.Score = &score
		a.CorrectCount = &correct
		a.Revision++
		a.UpdatedAt = s.now()
		if e = tx.Save(&a).Error; e != nil {
			return e
		}
		if e = s.syncDraft(tx, v, a.StudentID, p.User.ID, action); e != nil {
			return e
		}
		if e = s.audit(tx, v, &a, p.User.ID, action, in.Reason, map[string]any{"score": before.Score, "manualGrades": before.ManualGrades, "revision": before.Revision}, map[string]any{"score": a.Score, "manualGrades": a.ManualGrades, "revision": a.Revision}); e != nil {
			return e
		}
		out, e = s.attemptView(ctx, tx, t, p, v, a, true)
		return e
	})
	return out, e
}
func (s *Service) PublishResults(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) (map[string]any, error) {
	out := map[string]any{}
	e := s.within(ctx, t, p, true, "exams.publish", func(tx *gorm.DB, p identity.Principal) error {
		v, e := load(tx, id)
		if e != nil {
			return e
		}
		if _, e = s.teacher(tx, p, v, "GRADE"); e != nil {
			return e
		}
		if !v.Published || v.ArchivedAt != nil || status(v, s.now()) == "SCHEDULED" {
			return conflict("Đề chưa mở hoặc đã lưu trữ")
		}
		item, e := s.ensureItem(tx, p.User.ID, v)
		if e != nil {
			return e
		}
		ids, e := s.family(tx, v)
		if e != nil {
			return e
		}
		var rows []Attempt
		if e = tx.Where("exam_id IN ? AND status='SUBMITTED' AND grading_status='FINALIZED'", ids).Find(&rows).Error; e != nil {
			return e
		}
		byStudent := map[uuid.UUID][]Attempt{}
		for _, a := range rows {
			byStudent[a.StudentID] = append(byStudent[a.StudentID], a)
		}
		count := 0
		for student, attempts := range byStudent {
			best := bestAttempt(attempts)
			if best == nil {
				continue
			}
			score, e := gradebook.Normalize(*best.Score, best.MaxScore, item.MaxScore)
			if e != nil {
				return e
			}
			var grade gradebook.Grade
			e = tx.Where("grade_item_id=? AND student_id=?", item.ID, student).Take(&grade).Error
			if e != nil && e != gorm.ErrRecordNotFound {
				return e
			}
			if grade.PublicationStatus == "PUBLISHED" && grade.PublishedRawScore != nil && *grade.PublishedRawScore == score && grade.PublishedSourceAttemptID != nil && *grade.PublishedSourceAttemptID == best.ID {
				var pub Publication
				if e = tx.Where("attempt_id=?", best.ID).Order("sequence DESC").Take(&pub).Error; e == nil && pub.AttemptRevision == best.Revision {
					continue
				} else if e != nil && e != gorm.ErrRecordNotFound {
					return e
				}
			}
			if _, e = gradebook.SetSourceTx(tx, gradebook.Change{Item: item, StudentID: student, Evaluation: "GRADED", Score: &score, AttemptID: &best.ID, ActorID: p.User.ID, GradedAt: best.FinalizedAt, Publish: true, At: s.now(), Reason: "EXAM_RESULTS_PUBLISHED"}); e != nil {
				return e
			}
			pub := Publication{ID: uuid.New(), ExamID: best.ExamID, AttemptID: best.ID, StudentID: student, AttemptRevision: best.Revision, Score: *best.Score, MaxScore: best.MaxScore, CorrectCount: best.CorrectCount, Questions: append([]byte(nil), best.QuestionSnapshot...), ManualGrades: best.ManualGrades, PublishedBy: p.User.ID, PublishedAt: s.now()}
			if e = tx.Create(&pub).Error; e != nil {
				return e
			}
			if e = notifications.ExamTx(tx, uuid.NewSHA1(pub.ID, []byte("result")), student, best.ExamID, "Đã công bố kết quả: "+v.Title, "Kết quả bài thi đã sẵn sàng."); e != nil {
				return e
			}
			count++
		}
		if count > 0 || v.ResultStatus != "PUBLISHED" {
			now := s.now()
			v.ResultStatus = "PUBLISHED"
			v.ResultPublishedAt = &now
			v.ResultPublishedBy = &p.User.ID
			v.Revision++
			v.UpdatedAt = now
			if e = tx.Save(&v).Error; e != nil {
				return e
			}
			if e = s.audit(tx, v, nil, p.User.ID, "EXAM_RESULTS_PUBLISHED", "", nil, map[string]any{"publishedStudents": count}); e != nil {
				return e
			}
		}
		out = map[string]any{"publishedStudents": count, "resultStatus": "PUBLISHED"}
		return nil
	})
	return out, e
}
func (s *Service) Submissions(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) ([]map[string]any, error) {
	out := []map[string]any{}
	e := s.within(ctx, t, p, true, "exams.submissions", func(tx *gorm.DB, p identity.Principal) error {
		v, e := load(tx, id)
		if e != nil {
			return e
		}
		if _, e = s.teacher(tx, p, v, "READ"); e != nil {
			return e
		}
		var rows []Attempt
		if e = tx.Where("exam_id=?", id).Order("updated_at DESC,id DESC").Find(&rows).Error; e != nil {
			return e
		}
		for _, a := range rows {
			if a.Status == "IN_PROGRESS" && !s.now().Before(a.ExpiresAt) && s.expiredContinuation(tx, v, a) == nil {
				if e = s.finalizeTx(tx, v, &a, nil, uuid.Nil); e != nil {
					return e
				}
			}
			view, e := s.attemptView(ctx, tx, t, p, v, a, true)
			if e != nil {
				return e
			}
			out = append(out, view)
		}
		return nil
	})
	return out, e
}
