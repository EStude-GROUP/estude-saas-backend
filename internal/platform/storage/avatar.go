package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// UploadAvatar uses the same verification, immutable sealing and quota path as
// signed uploads. The identity facade subsequently attaches it to its owner.
func (s *Service) UploadAvatar(ctx context.Context, t tenancy.Tenant, user uuid.UUID, data []byte, mime string) (Object, error) {
	sum := sha256.Sum256(data)
	ext := map[string]string{"image/jpeg": "jpg", "image/png": "png", "image/webp": "webp"}[mime]
	if ext == "" || len(data) > 2<<20 {
		return Object{}, ErrAccess
	}
	u, err := s.Begin(ctx, t, user, UploadInput{OriginalName: "avatar." + ext, MimeType: mime, Size: int64(len(data)), Sha256: hex.EncodeToString(sum[:]), IdempotencyKey: "avatar:" + uuid.NewString()})
	if err != nil {
		return Object{}, err
	}
	if err := s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		return tx.Model(&Object{}).Where("id=? AND owner_id=? AND status='PENDING'", u.Object.ID, user).Update("purpose", "AVATAR").Error
	}); err != nil {
		return Object{}, err
	}
	if err := s.Backend.Write(ctx, staging(t.ID, u.Object.ID), bytes.NewReader(data), int64(len(data)), mime); err != nil {
		return Object{}, err
	}
	return s.Confirm(ctx, t, user, u.Object.ID)
}
func RetireAvatar(tx *gorm.DB, id uuid.UUID) error {
	return tx.Model(&Object{}).Where("id=? AND purpose='AVATAR' AND status='READY' AND NOT EXISTS(SELECT 1 FROM users WHERE avatar_object_id=?)", id, id).Updates(map[string]any{"status": "CLEANING", "retired_at": time.Now().UTC(), "expires_at": time.Now().UTC(), "lease_until": nil, "lease_token": nil}).Error
}
func (s *Service) ReadAvatar(ctx context.Context, t tenancy.Tenant, user, id uuid.UUID) ([]byte, string, error) {
	var obj Object
	if err := s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		return tx.Where("id=? AND owner_id=? AND purpose='AVATAR' AND status='READY'", id, user).Take(&obj).Error
	}); err != nil {
		return nil, "", ErrAccess
	}
	if obj.SealedToken == nil || obj.Size > 2<<20 {
		return nil, "", ErrAccess
	}
	r, err := s.Backend.Read(ctx, sealed(t.ID, id, *obj.SealedToken))
	if err != nil {
		return nil, "", err
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, obj.Size+1))
	if err != nil {
		return nil, "", err
	}
	if int64(len(data)) != obj.Size {
		return nil, "", ErrAccess
	}
	return data, obj.MimeType, nil
}
