package exams

import (
	"errors"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"time"
)

// ReportAttemptsTx contains metadata only; scores always come from Gradebook's
// published snapshot, never from an in-progress grading result.
func ReportAttemptsTx(tx *gorm.DB, student uuid.UUID, h academic.StudentHistory) ([]map[string]any, error) {
	out := []map[string]any{}
	rows := []Attempt{}
	if e := tx.Where("student_id=?", student).Order("started_at DESC,id").Find(&rows).Error; e != nil {
		return out, e
	}
	for _, a := range rows {
		v, e := load(tx, a.ExamID)
		if e == gorm.ErrRecordNotFound {
			continue
		}
		if e != nil {
			return out, e
		}
		if !h.Allows(v.ClassID, v.SubjectID) {
			continue
		}
		found := false
		for _, c := range h.Classes {
			found = found || c.ID == v.ClassID
		}
		if !found {
			continue
		}
		out = append(out, map[string]any{"id": a.ID, "examId": v.ID, "title": v.Title, "subjectId": v.SubjectID, "subjectName": v.SubjectName, "classId": v.ClassID, "className": v.ClassName, "status": a.Status, "score": nil, "totalPoints": a.MaxScore, "percentage": nil, "correctCount": nil, "startedAt": a.StartedAt, "submittedAt": a.SubmittedAt, "durationSeconds": a.DurationSeconds, "termId": v.TermID, "termName": nil, "academicYearName": nil})
	}
	return out, nil
}
func (s *Service) ParentUpcomingTx(tx *gorm.DB, child uuid.UUID) ([]map[string]any, error) {
	out := []map[string]any{}
	rows := []Exam{}
	if e := tx.Omit("questions").Where("published AND archived_at IS NULL AND deleted_at IS NULL AND id IN(SELECT exam_id FROM exam_recipients WHERE student_id=?)", child).Find(&rows).Error; e != nil {
		return out, e
	}
	// This is a server-owned metadata capability, not a session or user token.
	p := identity.Principal{User: identity.User{ID: child, Role: "STUDENT"}}
	for _, v := range rows {
		r, e := rec(tx, v.ID, child)
		if e != nil {
			return out, e
		}
		e = calendarMembership(tx, p, v, r)
		if errors.Is(e, gorm.ErrRecordNotFound) || errors.Is(e, identity.ErrForbidden) {
			continue
		}
		var ae *academic.Error
		if errors.As(e, &ae) {
			continue
		}
		if e != nil {
			return out, e
		}
		policy, e := effective(v, r)
		if e != nil {
			return out, e
		}
		if !policy.Settings.EndsAt.After(s.now()) {
			continue
		}
		out = append(out, map[string]any{"id": v.ID, "title": v.Title, "subjectName": v.SubjectName, "classId": v.ClassID, "className": v.ClassName, "startsAt": policy.Settings.StartsAt, "endsAt": policy.Settings.EndsAt, "studentId": child})
	}
	return out, nil
}

type DashboardData struct {
	Exams     []Exam
	Submitted int64
}

func DashboardTx(tx *gorm.DB, p identity.Principal, scopes []academic.Assignment, at time.Time) (DashboardData, error) {
	v := DashboardData{Exams: []Exam{}}
	rows := []Exam{}
	if e := tx.Omit("questions").Where("teacher_id=? AND deleted_at IS NULL AND archived_at IS NULL", p.User.ID).Order("updated_at DESC,id").Find(&rows).Error; e != nil {
		return v, e
	}
	ids := []uuid.UUID{}
	for _, r := range rows {
		for _, a := range scopes {
			if a.ClassID == r.ClassID && a.SubjectID == r.SubjectID {
				v.Exams = append(v.Exams, r)
				ids = append(ids, r.ID)
				break
			}
		}
	}
	if len(ids) > 0 {
		if e := tx.Model(&Attempt{}).Where("exam_id IN ? AND status='SUBMITTED'", ids).Count(&v.Submitted).Error; e != nil {
			return v, e
		}
	}
	return v, nil
}

func ParentNotificationTx(tx *gorm.DB, exam uuid.UUID, students []uuid.UUID) (bool, error) {
	if len(students) == 0 {
		return false, nil
	}
	var n int64
	e := tx.Model(&Recipient{}).Where("exam_id=? AND student_id IN ?", exam, students).Count(&n).Error
	return n > 0, e
}
