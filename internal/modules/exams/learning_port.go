package exams

import (
	"context"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/gradebook"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// LearningSource is the immutable assessment input supplied by Exams. No bank
// lookup is permitted when constructing evidence from an existing attempt.
type LearningSource struct {
	Exam        Exam
	Attempt     Attempt
	Questions   []Question
	Fingerprint string
}

func (s *Service) LearningExamTx(tx *gorm.DB, p identity.Principal, id, student uuid.UUID, write bool) (Exam, error) {
	v, e := load(tx, id)
	if e != nil {
		return v, e
	}
	if v.DeletedAt != nil || !v.Published && p.User.Role != "TEACHER" {
		return v, gorm.ErrRecordNotFound
	}
	if p.User.Role == "TEACHER" {
		if v.TeacherID != p.User.ID {
			return v, identity.ErrForbidden
		}
		if write {
			if e = academic.CourseSourceTx(tx, p, v.CourseOfferingID, "PLAN"); e != nil {
				return v, e
			}
			if e = academic.RequireCurrentTeacherTx(tx, p.User.ID, v.ClassID, v.SubjectID); e != nil {
				return v, e
			}
			if _, e = academic.AssignmentContextTx(tx, v.ClassID, v.SubjectID, v.TermID, "WRITE", s.now()); e != nil {
				return v, e
			}
		} else {
			if _, e = s.teacher(tx, p, v, "READ"); e != nil {
				return v, e
			}
		}
	} else if p.User.Role == "STUDENT" && p.User.ID == student {
		if write {
			if _, e = s.learning(tx, p, v); e != nil {
				return v, e
			}
		} else {
			if _, e = rec(tx, v.ID, student); e != nil {
				return v, e
			}
		}
	} else {
		return v, identity.ErrForbidden
	}
	if student != uuid.Nil {
		var n int64
		if e = tx.Model(&Recipient{}).Where("exam_id=? AND student_id=?", v.ID, student).Count(&n).Error; e != nil {
			return v, e
		}
		if n == 0 {
			return v, gorm.ErrRecordNotFound
		}
	}
	return v, nil
}
func (s *Service) LearningAttemptTx(ctx context.Context, tx *gorm.DB, t tenancy.Tenant, p identity.Principal, examID, student, id uuid.UUID, write bool) (LearningSource, error) {
	out := LearningSource{}
	a, e := attempt(tx, id)
	if e != nil {
		return out, e
	}
	if examID != uuid.Nil && a.ExamID != examID || student != uuid.Nil && a.StudentID != student {
		return out, gorm.ErrRecordNotFound
	}
	v, e := s.LearningExamTx(tx, p, a.ExamID, a.StudentID, write)
	if e != nil {
		return out, e
	}
	if a.Status != "SUBMITTED" || a.SubmittedAt == nil {
		return out, invalid("Chỉ phân tích bài đã nộp")
	}
	if p.User.Role == "STUDENT" {
		// Use the same release decision as the actual result screen; analysis and
		// evidence must never become a side door to answers or an unpublished regrade.
		view, e := s.attemptView(ctx, tx, t, p, v, a, false)
		if e != nil {
			return out, e
		}
		if released, _ := view["answersReleased"].(bool); !released {
			message, _ := view["answerReleaseMessage"].(string)
			return out, conflict(message)
		}
		examView, _ := view["exam"].(map[string]any)
		qs, ok := examView["questions"].([]map[string]any)
		if !ok {
			return out, conflict("Chưa công bố đáp án cho phân tích")
		}
		for _, item := range qs {
			q, _ := item["question"].(map[string]any)
			if _, ok = q["correctOptionIds"]; !ok {
				return out, conflict("Chưa công bố đáp án cho phân tích")
			}
		}
	}
	qs, e := decodeQuestions(a.QuestionSnapshot)
	if e != nil || len(qs) == 0 {
		return out, invalid("Snapshot bài làm không hợp lệ")
	}
	return LearningSource{Exam: v, Attempt: a, Questions: qs}, nil
}
func (s *Service) LearningAttemptsTx(tx *gorm.DB, p identity.Principal, examID, student uuid.UUID) ([]Attempt, error) {
	if _, e := s.LearningExamTx(tx, p, examID, student, false); e != nil {
		return nil, e
	}
	rows := []Attempt{}
	e := tx.Where("exam_id=? AND student_id=? AND status='SUBMITTED'", examID, student).Order("submitted_at,id").Limit(1000).Find(&rows).Error
	return rows, e
}
func (s *Service) LearningQuestionsTx(tx *gorm.DB, p identity.Principal, id uuid.UUID) (Exam, []Question, error) {
	v, e := s.LearningExamTx(tx, p, id, uuid.Nil, true)
	if e != nil {
		return v, nil, e
	}
	qs, e := decodeQuestions(v.Questions)
	return v, qs, e
}
func (s *Service) LearningExamsTx(tx *gorm.DB, p identity.Principal, class, subject uuid.UUID) ([]Exam, error) {
	rows := []Exam{}
	e := academic.CourseRows(tx, "course_offering_id").Where("teacher_id=? AND class_id=? AND subject_id=? AND published AND deleted_at IS NULL", p.User.ID, class, subject).Order("published_at,id").Limit(1000).Find(&rows).Error
	return rows, e
}

func (s *Service) LearningAttemptCountTx(tx *gorm.DB, exam, student uuid.UUID) (int64, error) {
	var n int64
	e := tx.Model(&Attempt{}).Where("exam_id=? AND student_id=?", exam, student).Count(&n).Error
	return n, e
}

// LearningReportTx retains assessment-owned selection, grading and audience policy.
func (s *Service) LearningReportTx(tx *gorm.DB, p identity.Principal, id uuid.UUID) (map[string]any, error) {
	return s.reportTx(tx, p, id)
}

func (s *Service) LearningReviewTx(tx *gorm.DB, p identity.Principal, exam, student uuid.UUID, comment string, publish bool) (Exam, error) {
	v, e := s.LearningExamTx(tx, p, exam, student, false)
	if e != nil {
		return v, e
	}
	if v.ArchivedAt != nil {
		return v, conflict("Bài kiểm tra đã lưu trữ")
	}
	if _, e = s.teacher(tx, p, v, "GRADE"); e != nil {
		return v, e
	}
	root := v.ID
	if v.MakeupOfExamID != nil {
		root = *v.MakeupOfExamID
	}
	return v, gradebook.ReviewFeedbackTx(tx, root, student, p.User.ID, comment, publish)
}

// LearningSourceReleaseTx applies the actual student result release policy to
// teacher-prepared material plans before their source answers can reach a learner.
func (s *Service) LearningSourceReleaseTx(ctx context.Context, tx *gorm.DB, t tenancy.Tenant, src LearningSource) error {
	p := identity.Principal{User: identity.User{ID: src.Attempt.StudentID, Role: "STUDENT"}}
	view, e := s.attemptView(ctx, tx, t, p, src.Exam, src.Attempt, false)
	if e != nil {
		return e
	}
	examView, _ := view["exam"].(map[string]any)
	qs, ok := examView["questions"].([]map[string]any)
	if !ok {
		return conflict("Chưa công bố đáp án nguồn cho lộ trình")
	}
	for _, v := range qs {
		q, _ := v["question"].(map[string]any)
		if _, ok := q["correctOptionIds"]; !ok {
			return conflict("Chưa công bố đáp án nguồn cho lộ trình")
		}
	}
	return nil
}
