package academic

import (
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"time"
)

// Learning support only uses current assignments and active student memberships.
func LearningRosterTx(tx *gorm.DB, p identity.Principal, class, subject uuid.UUID, at time.Time) ([]Enrollment, []identity.User, error) {
	if e := RequireCurrentTeacherTx(tx, p.User.ID, class, subject); e != nil {
		return nil, nil, e
	}
	return AttendanceRosterTx(tx, class, at)
}
