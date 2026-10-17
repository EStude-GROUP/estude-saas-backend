package questionbank

import (
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func ReportCountTx(tx *gorm.DB, teacher uuid.UUID) (int64, error) {
	var n int64
	e := tx.Model(&Question{}).Where("teacher_id=? AND deleted_at IS NULL", teacher).Count(&n).Error
	return n, e
}
