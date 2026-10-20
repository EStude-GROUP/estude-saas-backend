package academic

import (
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Caller holds the academic gate. A bank survives ended classes, but new/manual
// edits require a current assignment to the active subject, as the legacy bank.
func QuestionSubjectTx(tx *gorm.DB, p identity.Principal, id uuid.UUID, assigned bool) (Subject, error) {
	sub, e := ContentSubjectTx(tx, id)
	if e != nil {
		return sub, e
	}
	if assigned {
		var n int64
		e = tx.Model(&Assignment{}).Where("teacher_id=? AND subject_id=? AND effective_from<=? AND (effective_to IS NULL OR effective_to>?)", p.User.ID, id, nowUTC(), nowUTC()).Count(&n).Error
		if e == nil && n == 0 {
			e = tx.Model(&CourseTeacher{}).Joins("JOIN course_offerings c ON c.id=course_teacher_assignments.course_offering_id").Where("teacher_id=? AND c.subject_id=? AND effective_to IS NULL AND c.status<>'ARCHIVED'", p.User.ID, id).Count(&n).Error
			if e == nil && n == 0 {
				e = identity.ErrForbidden
			}
		}
	}
	return sub, e
}
