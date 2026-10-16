package storage

import (
	"bytes"
	"context"
	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"image/png"
	"time"
)

func ValidateQuestionImage(data []byte) error {
	if len(data) == 0 || len(data) > 5<<20 {
		return saas.ErrInvalid
	}
	c, e := png.DecodeConfig(bytes.NewReader(data))
	if e != nil || c.Width < 1 || c.Height < 1 || int64(c.Width)*int64(c.Height) > 16000000 {
		return saas.ErrInvalid
	}
	if _, e = png.Decode(bytes.NewReader(data)); e != nil {
		return saas.ErrInvalid
	}
	return nil
}
func validateQuestion(in UploadInput) error {
	if in.Size < 1 || in.Size > 5<<20 || in.MimeType != "image/png" {
		return saas.ErrInvalid
	}
	return ValidateContent(in)
}

// No generic confirm/download can access QUESTION objects. The bank guard runs
// before reservation and at both sides of external IO; bytes are sealed once.
func (s *Service) UploadQuestionImage(ctx context.Context, t tenancy.Tenant, user uuid.UUID, data []byte, guard func(*gorm.DB) error) (Object, error) {
	if e := ValidateQuestionImage(data); e != nil {
		return Object{}, e
	}
	var up Upload
	e := s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		if e := guard(tx); e != nil {
			return e
		}
		var e error
		up, e = s.beginPrivateTx(ctx, tx, t, user, UploadInput{OriginalName: "question.png", MimeType: "image/png", Size: int64(len(data)), Sha256: contentDigest(data)}, "QUESTION")
		return e
	})
	if e != nil {
		return Object{}, e
	}
	if e = s.Backend.Write(ctx, staging(t.ID, up.Object.ID), bytes.NewReader(data), int64(len(data)), "image/png"); e != nil {
		return Object{}, e
	}
	return s.confirm(ctx, t, user, up.Object.ID, "QUESTION", guard)
}
func (s *Service) AccessQuestionTx(ctx context.Context, tx *gorm.DB, t tenancy.Tenant, id uuid.UUID) (string, error) {
	return s.accessPrivateTx(ctx, tx, t, id, "QUESTION", true)
}
func RetireQuestionTx(tx *gorm.DB, id uuid.UUID) error {
	return tx.Model(&Object{}).Where("id=? AND purpose='QUESTION' AND status='READY'", id).Updates(map[string]any{"status": "CLEANING", "retired_at": time.Now().UTC(), "expires_at": time.Now().UTC(), "lease_until": nil, "lease_token": nil}).Error
}
