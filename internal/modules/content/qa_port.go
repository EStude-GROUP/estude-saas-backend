package content

import (
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// CourseDocumentTx returns a course PDF the calling student can currently read:
// published in a class and subject they are enrolled in. It reuses
// LearningMaterialsTx, so visibility, enrolment and READY/PDF checks are the
// same as everywhere else; anything else is "not found".
func CourseDocumentTx(tx *gorm.DB, p identity.Principal, id uuid.UUID) (Material, error) {
	var scopes []struct{ ClassID, SubjectID, TeacherID uuid.UUID }
	if e := tx.Raw(`SELECT DISTINCT t.class_id,t.subject_id,t.teacher_id FROM lesson_resources r
JOIN lessons l ON l.id=r.lesson_id JOIN class_topics t ON t.id=l.topic_id
WHERE r.material_id=? AND r.deleted_at IS NULL AND l.deleted_at IS NULL AND t.deleted_at IS NULL`, id).Scan(&scopes).Error; e != nil {
		return Material{}, e
	}
	for _, scope := range scopes {
		materials, e := LearningMaterialsTx(tx, p, scope.ClassID, scope.SubjectID, scope.TeacherID)
		if e != nil {
			continue // not enrolled in this scope: another scope may still qualify
		}
		for _, m := range materials {
			if m.ID == id {
				return m, nil
			}
		}
	}
	return Material{}, gorm.ErrRecordNotFound
}
