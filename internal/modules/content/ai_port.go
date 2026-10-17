package content

import (
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// AI material access is stricter than resource sharing: only the uploader can
// index a READY private PDF. Caller holds academic/content gates and rechecks
// this port again when publishing output after external work.
func AIStudySourceTx(tx *gorm.DB, p identity.Principal, id uuid.UUID) (Material, error) {
	var m Material
	if p.User.Role != "TEACHER" {
		return m, identity.ErrForbidden
	}
	e := tx.Where("id=? AND teacher_id=? AND deleted_at IS NULL AND status='READY' AND mime_type='application/pdf' AND size<=?", id, p.User.ID, 10<<20).Take(&m).Error
	return m, e
}
