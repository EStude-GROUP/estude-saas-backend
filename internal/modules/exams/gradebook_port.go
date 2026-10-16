package exams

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
	v, e := load(tx, i.SourceID)
	if e != nil {
		return out, e
	}
	ids := []uuid.UUID{v.ID}
	var children []uuid.UUID
	if e = tx.Model(&Exam{}).Where("makeup_of_exam_id=? AND published", v.ID).Pluck("id", &children).Error; e != nil {
		return out, e
	}
	ids = append(ids, children...)
	var attempts []Attempt
	if e = tx.Where("exam_id IN ? AND student_id=?", ids, student).Order("started_at,id").Find(&attempts).Error; e != nil {
		return out, e
	}
	r, e := rec(tx, v.ID, student)
	if e != nil && e != gorm.ErrRecordNotFound {
		return out, e
	}
	en, e := academic.ContentEnrollmentTx(tx, student, i.ClassID)
	if e != nil && e != gorm.ErrRecordNotFound {
		return out, e
	}
	out.Applied = len(attempts) > 0 || r.ID != uuid.Nil && r.EnrollmentID == en.ID
	for _, a := range attempts {
		if a.Status != "SUBMITTED" || a.GradingStatus != "FINALIZED" || a.Score == nil {
			continue
		}
		if v.CompletionRule == "FINALIZED" || v.Settings.PassingScore != nil && a.MaxScore > 0 && *a.Score/a.MaxScore*v.TotalPoints >= *v.Settings.PassingScore {
			out.Completed = true
			out.CompletedAt = a.FinalizedAt
			if out.CompletedAt == nil {
				out.CompletedAt = a.SubmittedAt
			}
			break
		}
	}
	effective, e := effective(v, r)
	if e != nil {
		return out, e
	}
	out.Missing = !out.Completed && !now.Before(effective.Settings.EndsAt)
	return out, nil
}
func ReviewPurposeTx(tx *gorm.DB, i gradebook.Item, purpose string) error {
	v, e := load(tx, i.SourceID)
	if e != nil {
		return e
	}
	if v.ClassID != i.ClassID || v.SubjectID != i.SubjectID || v.TermID != i.TermID || v.AssessmentPurpose != "LEGACY_REVIEW" {
		return conflict("Nguồn đề không khớp context")
	}
	return tx.Model(&v).Updates(map[string]any{"assessment_purpose": purpose, "revision": gorm.Expr("revision+1")}).Error
}

func ProgressActivitiesTx(tx *gorm.DB, lesson, student uuid.UUID, at time.Time) ([]content.ActivityEvidence, error) {
	out := []content.ActivityEvidence{}
	var rows []Exam
	if e := tx.Where("lesson_id=? AND published AND archived_at IS NULL AND deleted_at IS NULL", lesson).Order("created_at,id").Find(&rows).Error; e != nil {
		return out, e
	}
	for _, v := range rows {
		if v.MakeupOfExamID != nil || v.Settings.StartsAt.After(at) {
			continue
		}
		ids := []uuid.UUID{v.ID}
		for _, child := range rows {
			if child.MakeupOfExamID != nil && *child.MakeupOfExamID == v.ID && child.ClassID == v.ClassID && child.SubjectID == v.SubjectID && child.TermID == v.TermID && !child.Settings.StartsAt.After(at) {
				ids = append(ids, child.ID)
			}
		}
		var recipients int64
		if e := tx.Model(&Recipient{}).Where("exam_id IN ? AND student_id=? AND EXISTS(SELECT 1 FROM class_student_enrollments e WHERE e.id=exam_recipients.enrollment_id AND e.is_active AND e.left_at IS NULL)", ids, student).Count(&recipients).Error; e != nil {
			return out, e
		}
		if recipients == 0 {
			continue
		}
		var attempts []Attempt
		if e := tx.Where("exam_id IN ? AND student_id=?", ids, student).Order("started_at,id").Find(&attempts).Error; e != nil {
			return out, e
		}
		a := content.ActivityEvidence{ID: v.ID, Type: "EXAM", Title: v.Title, Required: v.RequiredForCompletion, Rule: v.CompletionRule, Status: "NOT_STARTED"}
		if len(attempts) > 0 {
			a.Status = "IN_PROGRESS"
		}
		for _, r := range attempts {
			if r.Status == "SUBMITTED" && r.GradingStatus == "FINALIZED" && (v.CompletionRule == "FINALIZED" || v.Settings.PassingScore != nil && r.Score != nil && r.MaxScore > 0 && *r.Score/r.MaxScore*v.TotalPoints >= *v.Settings.PassingScore) {
				a.Status = "COMPLETED"
				a.CompletedAt = r.FinalizedAt
				if a.CompletedAt == nil {
					a.CompletedAt = r.SubmittedAt
				}
				break
			}
		}
		out = append(out, a)
	}
	return out, nil
}
