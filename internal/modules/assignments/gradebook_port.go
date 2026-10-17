package assignments

import (
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/EStude-IUH/estude-backend/internal/modules/gradebook"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"time"
)

func GradeObservationTx(tx *gorm.DB, i gradebook.Item, student uuid.UUID, now time.Time) (gradebook.Observation, error) {
	out := gradebook.Observation{}
	a, e := load(tx, i.SourceID)
	if e != nil {
		return out, e
	}
	r, e := recipient(tx, a.ID, student)
	if e != nil && e != gorm.ErrRecordNotFound {
		return out, e
	}
	var submissions []Submission
	if e = tx.Where("assignment_id=? AND student_id=?", a.ID, student).Order("submitted_at,id").Find(&submissions).Error; e != nil {
		return out, e
	}
	en, e := academic.ContentEnrollmentTx(tx, student, i.ClassID)
	if e != nil && e != gorm.ErrRecordNotFound {
		return out, e
	}
	out.Applied = len(submissions) > 0 || r.ID != uuid.Nil && en.ID == r.EnrollmentID
	out.Excused = r.ExcusedAt != nil
	if out.Excused {
		out.CompletedAt = r.ExcusedAt
	}
	for _, sub := range submissions {
		matches := a.CompletionRule == "SUBMITTED" || a.CompletionRule == "GRADED" && sub.GradedAt != nil || a.CompletionRule == "PASSED" && a.PassingScore != nil && sub.ReturnedScore != nil && *sub.ReturnedScore >= *a.PassingScore
		if matches {
			out.Completed = true
			at := sub.SubmittedAt
			out.CompletedAt = &at
			break
		}
	}
	effective, e := effective(a, r)
	if e != nil {
		return out, e
	}
	out.Missing = !out.Completed && Window(effective, now) == "CLOSED"
	return out, nil
}
func ReviewPurposeTx(tx *gorm.DB, i gradebook.Item, purpose string) error {
	a, e := load(tx, i.SourceID)
	if e != nil {
		return e
	}
	var class, subject uuid.UUID
	if e = tx.Table("lessons l").Joins("JOIN class_topics t ON t.id=l.topic_id").Where("l.id=?", a.LessonID).Select("t.class_id").Row().Scan(&class); e != nil {
		return e
	}
	if e = tx.Table("lessons l").Joins("JOIN class_topics t ON t.id=l.topic_id").Where("l.id=?", a.LessonID).Select("t.subject_id").Row().Scan(&subject); e != nil {
		return e
	}
	if a.TermID != i.TermID || class != i.ClassID || subject != i.SubjectID || a.AssessmentPurpose != "LEGACY_REVIEW" {
		return conflict("Nguồn bài tập không khớp context")
	}
	return tx.Model(&a).Updates(map[string]any{"assessment_purpose": purpose, "revision": gorm.Expr("revision+1")}).Error
}

func ProgressActivitiesTx(tx *gorm.DB, lesson, student uuid.UUID, at time.Time) ([]content.ActivityEvidence, error) {
	out := []content.ActivityEvidence{}
	var rows []Assignment
	if e := tx.Where("lesson_id=? AND status='PUBLISHED' AND deleted_at IS NULL AND (available_from IS NULL OR available_from<=?)", lesson, at).Order("created_at,id").Find(&rows).Error; e != nil {
		return out, e
	}
	for _, a := range rows {
		r, e := recipient(tx, a.ID, student)
		if e == gorm.ErrRecordNotFound {
			continue
		}
		if e != nil {
			return out, e
		}
		var current int64
		if e = tx.Table("class_student_enrollments").Where("id=? AND is_active AND left_at IS NULL", r.EnrollmentID).Count(&current).Error; e != nil {
			return out, e
		}
		if current == 0 {
			continue
		}
		var subs []Submission
		if e = tx.Where("assignment_id=? AND student_id=?", a.ID, student).Order("submitted_at,id").Find(&subs).Error; e != nil {
			return out, e
		}
		v := content.ActivityEvidence{ID: a.ID, Type: "ASSIGNMENT", Title: a.Title, Required: a.RequiredForCompletion, Rule: a.CompletionRule, Status: "NOT_STARTED"}
		if len(subs) > 0 {
			v.Status = "IN_PROGRESS"
			v.Late = subs[len(subs)-1].IsLate
		}
		for _, sub := range subs {
			if a.CompletionRule == "SUBMITTED" || a.CompletionRule == "GRADED" && sub.GradedAt != nil || a.CompletionRule == "PASSED" && a.PassingScore != nil && sub.ReturnedScore != nil && *sub.ReturnedScore >= *a.PassingScore {
				v.Status = "COMPLETED"
				t := sub.SubmittedAt
				v.CompletedAt = &t
				break
			}
		}
		if r.ExcusedAt != nil {
			v.Status = "EXCUSED"
			v.CompletedAt = r.ExcusedAt
		}
		out = append(out, v)
	}
	return out, nil
}
