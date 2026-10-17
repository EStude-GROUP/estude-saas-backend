package assignments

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

func selected(tx *gorm.DB, assignment, student uuid.UUID) (*Submission, error) {
	rows := []Submission{}
	if e := tx.Where("assignment_id=? AND student_id=? AND returned_at IS NOT NULL AND returned_score IS NOT NULL", assignment, student).Order("attempt_number DESC").Find(&rows).Error; e != nil {
		return nil, e
	}
	var best *Submission
	for i := range rows {
		r := &rows[i]
		if best == nil || *r.ReturnedScore/r.MaxScore > *best.ReturnedScore/best.MaxScore {
			best = r
		}
	}
	return best, nil
}
func (s *Service) Grade(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, in GradeInput, publish bool) (Attempt, error) {
	var out Attempt
	if in.Revision == nil || *in.Revision < 0 || len([]rune(in.Feedback)) > 10000 || len([]rune(in.Reason)) > 1000 {
		return out, invalid("Dữ liệu chấm bài không hợp lệ")
	}
	e := s.within(ctx, t, p, true, "teaching.update academic.update", func(tx *gorm.DB, a identity.Principal) error {
		var sub Submission
		if e := tx.First(&sub, "id=?", id).Error; e != nil {
			return e
		}
		row, e := load(tx, sub.AssignmentID)
		if e != nil {
			return e
		}
		_, _, c, e := s.teacher(tx, a, row, true, "GRADE")
		if e != nil {
			return e
		}
		if sub.Revision != *in.Revision {
			return conflict("Điểm vừa thay đổi; hãy tải lại")
		}
		rec, e := recipient(tx, row.ID, sub.StudentID)
		if e != nil {
			return e
		}
		if rec.ExcusedAt != nil {
			return conflict("Học sinh được miễn; bỏ miễn trước khi chấm")
		}
		before := sub
		now := s.now()
		action := "GRADE_SAVED"
		event := Changed
		if publish {
			if sub.Status != "GRADED_DRAFT" || sub.Score == nil {
				return conflict("Lưu điểm nháp trước khi trả kết quả")
			}
			sub.ReturnedScore = sub.Score
			sub.ReturnedFeedback = &sub.Feedback
			sub.ReturnedAt = &now
			sub.ReturnedBy = &a.User.ID
			sub.Status = "RETURNED"
			action = "GRADE_RETURNED"
			event = Returned
		} else {
			if in.Score == nil || !gradebook.ValidScore(*in.Score, sub.MaxScore) {
				return invalid("Điểm phải nằm trong thang điểm bài nộp")
			}
			score := gradebook.Quantize(*in.Score)
			sub.Score = &score
			sub.Feedback = in.Feedback
			sub.GradedBy = &a.User.ID
			sub.GradedAt = &now
			sub.Status = "GRADED_DRAFT"
		}
		sub.Revision++
		sub.UpdatedAt = now
		if e = tx.Save(&sub).Error; e != nil {
			return e
		}
		rec.Revision++
		if e = tx.Save(&rec).Error; e != nil {
			return e
		}
		item, e := s.item(tx, a, row, c)
		if e != nil {
			return e
		}
		change := gradebook.Change{Item: item, StudentID: sub.StudentID, Evaluation: "GRADED", Score: sub.Score, AttemptID: &sub.ID, ActorID: a.User.ID, Feedback: sub.Feedback, GradedAt: sub.GradedAt, Publish: publish, At: now, Reason: strings.TrimSpace(in.Reason)}
		if publish {
			best, e := selected(tx, row.ID, sub.StudentID)
			if e != nil {
				return e
			}
			if best == nil {
				return conflict("Không có kết quả đã trả hợp lệ")
			}
			score, e := gradebook.Normalize(*best.ReturnedScore, best.MaxScore, item.MaxScore)
			if e != nil {
				return e
			}
			change.Score = &score
			change.AttemptID = &best.ID
			change.GradedAt = best.GradedAt
			if best.ReturnedFeedback != nil {
				change.Feedback = *best.ReturnedFeedback
			}
		}
		if _, e = gradebook.SetSourceTx(tx, change); e != nil {
			return e
		}
		if e = s.audit(tx, a, row, &sub.ID, &sub.StudentID, action, in.Reason, before, sub); e != nil {
			return e
		}
		if publish {
			if e = notifications.AssignmentTx(tx, uuid.NewSHA1(sub.ID, []byte("return:"+uuid.NewString())), sub.StudentID, row.ID, "Đã trả kết quả: "+row.Title, "Kết quả và phản hồi đã sẵn sàng.", true); e != nil {
				return e
			}
		}
		out, e = attempt(tx, sub, false)
		if e != nil {
			return e
		}
		return s.finish(tx, row, event, &sub.ID, &sub.StudentID)
	})
	return out, e
}
