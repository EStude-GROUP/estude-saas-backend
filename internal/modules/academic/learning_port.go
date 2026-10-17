package academic

import (
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"time"
)

// Learning support only uses current assignments and active student memberships.
func LearningScopesTx(tx *gorm.DB, teacher uuid.UUID, at time.Time) ([]Assignment, error) {
	rows := []Assignment{}
	e := tx.Where("teacher_id=? AND is_active AND effective_from<=? AND (effective_to IS NULL OR effective_to>?)", teacher, at, at).Order("class_id,subject_id,id").Limit(500).Find(&rows).Error
	return rows, e
}
func LearningRosterTx(tx *gorm.DB, p identity.Principal, class, subject uuid.UUID, at time.Time) ([]Enrollment, []identity.User, error) {
	if e := RequireCurrentTeacherTx(tx, p.User.ID, class, subject); e != nil {
		return nil, nil, e
	}
	return AttendanceRosterTx(tx, class, at)
}
