package academic

import (
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"time"
)

// Continuation is based on a server-issued attempt, not today's enrollment or
// teaching assignment. Caller holds the academic gate and validates that proof.
func ExamContinuationTx(tx *gorm.DB, term uuid.UUID, mode string) (Term, error) {
	var t Term
	if e := tx.Where("id=? AND deleted_at IS NULL", term).Take(&t).Error; e != nil {
		return t, e
	}
	y, e := requireYear(tx, t.AcademicYearID)
	if e != nil {
		return t, e
	}
	allowed := t.Status == "ACTIVE" || mode == "GRADE" && t.Status == "COMPLETED"
	if !allowed || y.Status != "ACTIVE" {
		return t, conflict("Học kỳ hoặc năm học đã khóa/kết thúc")
	}
	return t, nil
}
func ExamWindowTx(tx *gorm.DB, class, subject, term uuid.UUID, start, end time.Time, mode string, now time.Time) (AssignmentContext, error) {
	c, e := AssignmentContextTx(tx, class, subject, term, mode, now)
	if e != nil {
		return c, e
	}
	if start.Before(c.Term.StartsAt) || !start.Before(c.Term.EndsAt) || !end.After(start) || end.After(c.Term.EndsAt) {
		return c, invalid("Lịch thi phải nằm trong học kỳ đã chọn")
	}
	return c, nil
}

// The caller holds the academic gate and supplies its already authorized audience.
func ExamParentRecipientsTx(tx *gorm.DB, students []uuid.UUID) ([]uuid.UUID, error) {
	ids := []uuid.UUID{}
	if len(students) == 0 {
		return ids, nil
	}
	if e := tx.Table("parent_student_links").Where("student_id IN ? AND status='ACTIVE'", students).Distinct("parent_id").Pluck("parent_id", &ids).Error; e != nil {
		return nil, e
	}
	if len(ids) == 0 {
		return ids, nil
	}
	users, e := identity.DirectoryTx(tx, identity.DirectoryQuery{IDs: ids, Role: "PARENT", Active: true})
	if e != nil {
		return nil, e
	}
	out := []uuid.UUID{}
	for _, u := range users {
		out = append(out, u.ID)
	}
	return out, nil
}
