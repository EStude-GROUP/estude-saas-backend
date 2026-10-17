package storage

import (
	"context"
	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"strings"
	"time"
)

func ValidateStudy(in UploadInput) error {
	if in.MimeType != "application/pdf" || in.Size > 10<<20 || !strings.HasSuffix(strings.ToLower(in.OriginalName), ".pdf") {
		return saas.ErrInvalid
	}
	return ValidateContent(in)
}
func (s *Service) BeginStudyTx(ctx context.Context, tx *gorm.DB, t tenancy.Tenant, owner uuid.UUID, in UploadInput) (Upload, error) {
	return s.beginPrivateTx(ctx, tx, t, owner, in, "STUDY")
}
func (s *Service) ConfirmStudy(ctx context.Context, t tenancy.Tenant, id uuid.UUID, guard func(*gorm.DB) error) (Object, error) {
	return s.confirm(ctx, t, uuid.Nil, id, "STUDY", guard)
}
func StudySourceTx(tx *gorm.DB, id, owner uuid.UUID) (AISource, error) {
	var obj Object
	e := tx.Where("id=? AND owner_id=? AND purpose='STUDY' AND status='READY' AND sealed_token IS NOT NULL", id, owner).Take(&obj).Error
	if e != nil {
		return AISource{}, e
	}
	return AISource{ObjectID: obj.ID, Hash: obj.Sha256, Size: obj.Size}, nil
}
func RetireStudyTx(tx *gorm.DB, id uuid.UUID) error {
	return tx.Model(&Object{}).Where("id=? AND purpose='STUDY' AND status NOT IN('EXPIRED','CLEANING')", id).Updates(map[string]any{"status": "CLEANING", "retired_at": gorm.Expr("CASE WHEN status='READY' THEN now() ELSE NULL END"), "expires_at": time.Now().UTC(), "lease_until": nil, "lease_token": nil}).Error
}
