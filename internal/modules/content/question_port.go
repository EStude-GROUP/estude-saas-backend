package content

import (
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// QuestionCatalogTx owns taxonomy lookup/creation for a bank bulk move. Caller
// holds academic and content gates and has checked the command's permission.
func QuestionCatalogTx(tx *gorm.DB, p identity.Principal, subject uuid.UUID, topic *uuid.UUID, newName string) (*CatalogTopic, error) {
	if newName != "" {
		if topic != nil || !validText(newName, 2, 120) {
			return nil, invalid("Chỉ chọn chủ đề có sẵn hoặc tạo mới từ 2 đến 120 ký tự")
		}
		var existing CatalogTopic
		e := tx.Where("subject_id=? AND name=? AND is_active", subject, newName).Take(&existing).Error
		if e == nil {
			return &existing, nil
		}
		if e != gorm.ErrRecordNotFound {
			return nil, e
		}
		v := CatalogTopic{Record: record(), SubjectID: subject, Name: newName, IsActive: true}
		if e = tx.Create(&v).Error; e != nil {
			return nil, e
		}
		if e = audit(tx, p, v.ID, "catalog.create"); e != nil {
			return nil, e
		}
		return &v, nil
	}
	if topic == nil {
		return nil, nil
	}
	var v CatalogTopic
	e := tx.Where("id=? AND subject_id=? AND is_active", *topic, subject).Take(&v).Error
	return &v, e
}
