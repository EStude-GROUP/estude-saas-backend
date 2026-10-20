package content

import (
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Source modules call these within their transaction, after current identity and
// academic authorization. No historical client timestamp grants new content.
func AuthorizeTeacherLessonTx(tx *gorm.DB, p identity.Principal, id uuid.UUID) (Lesson, Topic, error) {
	if e := GateTx(tx, false); e != nil {
		return Lesson{}, Topic{}, e
	}
	return lesson(tx, p, id, false)
}
func AuthorizeStudentLessonTx(tx *gorm.DB, p identity.Principal, id uuid.UUID) (Lesson, Topic, error) {
	if e := GateTx(tx, false); e != nil {
		return Lesson{}, Topic{}, e
	}
	return lesson(tx, p, id, true)
}

func AuthorizeTeacherLessonHistoryTx(tx *gorm.DB, p identity.Principal, id uuid.UUID) (Lesson, Topic, error) {
	if e := GateTx(tx, false); e != nil {
		return Lesson{}, Topic{}, e
	}
	var l Lesson
	var t Topic
	if e := tx.First(&l, "id=?", id).Error; e != nil {
		return l, t, e
	}
	if e := tx.First(&t, "id=?", l.TopicID).Error; e != nil {
		return l, t, e
	}
	if e := academic.CourseSourceTx(tx, p, t.CourseOfferingID, "HISTORY"); e != nil {
		return l, t, e
	}
	return l, t, academic.AssignmentHistoryTeacherTx(tx, p, t.ClassID, t.SubjectID)
}
func BumpRequirementsTx(tx *gorm.DB, id uuid.UUID) error {
	return tx.Model(&Lesson{}).Where("id=?", id).Updates(map[string]any{"requirement_revision": gorm.Expr("requirement_revision+1"), "revision": gorm.Expr("revision+1")}).Error
}
