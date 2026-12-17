package exams

import (
	"context"
	"math"

	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"gorm.io/gorm"
)

// Review uses visible attempt results, including immediately released auto scores.
// The official gradebook/reporting average remains governed by publication.
func (s *Service) StudentExamReviews(ctx context.Context, t tenancy.Tenant, p identity.Principal) ([]map[string]any, error) {
	out := []map[string]any{}
	err := s.within(ctx, t, p, false, "learning.read", func(tx *gorm.DB, p identity.Principal) error {
		if p.User.Role != "STUDENT" {
			return identity.ErrForbidden
		}
		var attempts []Attempt
		if err := tx.Where("student_id=? AND status='SUBMITTED' AND submitted_at IS NOT NULL", p.User.ID).Order("submitted_at DESC,id DESC").Find(&attempts).Error; err != nil {
			return err
		}
		for _, a := range attempts {
			v, err := s.LearningExamTx(tx, p, a.ExamID, p.User.ID, false)
			if err == gorm.ErrRecordNotFound || err == identity.ErrForbidden {
				continue
			}
			if err != nil {
				return err
			}
			view, err := s.attemptProjection(ctx, tx, t, p, v, a, false, false)
			if err != nil {
				return err
			}
			score, ok := view["score"].(*float64)
			if !ok || score == nil || a.MaxScore <= 0 {
				continue
			}
			percentage := math.Round(*score/a.MaxScore*10000) / 100
			released, _ := view["answersReleased"].(bool)
			historical, _ := view["historyOnly"].(bool)
			message, _ := view["answerReleaseMessage"].(string)
			if historical {
				message = "Lớp hoặc học kỳ đã kết thúc; bạn có thể xem lại kết quả bài kiểm tra."
			}
			termName, yearName := "", ""
			var term academic.Term
			if err := tx.Where("id=?", v.TermID).Take(&term).Error; err != nil {
				return err
			}
			var year academic.Year
			if err := tx.Where("id=?", term.AcademicYearID).Take(&year).Error; err != nil {
				return err
			}
			termName, yearName = term.Name, year.Name
			out = append(out, map[string]any{"id": a.ID, "examId": v.ID, "title": v.Title, "subjectId": v.SubjectID, "subjectName": v.SubjectName, "classId": v.ClassID, "className": v.ClassName, "status": a.Status, "score": score, "totalPoints": a.MaxScore, "percentage": percentage, "correctCount": view["correctCount"], "startedAt": a.StartedAt, "submittedAt": a.SubmittedAt, "durationSeconds": a.DurationSeconds, "termId": v.TermID, "termName": termName, "academicYearName": yearName, "canReview": released && !historical, "reviewMessage": message})
		}
		return nil
	})
	return out, err
}
