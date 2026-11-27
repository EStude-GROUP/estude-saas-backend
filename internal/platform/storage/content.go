package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

var contentMimes = map[string]string{"pdf": "application/pdf", "doc": "application/msword", "docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document", "ppt": "application/vnd.ms-powerpoint", "pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation", "xls": "application/vnd.ms-excel", "xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", "jpg": "image/jpeg", "jpeg": "image/jpeg", "png": "image/png", "webp": "image/webp", "mp4": "video/mp4", "webm": "video/webm", "mp3": "audio/mpeg", "m4a": "audio/mp4", "wav": "audio/wav"}

func ValidateContent(in UploadInput) error {
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(in.OriginalName)), ".")
	if in.Size < 1 || in.Size > 50<<20 || len(in.OriginalName) > 180 || strings.ContainsAny(in.OriginalName, "/\\") || strings.IndexFunc(in.OriginalName, unicode.IsControl) >= 0 || contentMimes[ext] == "" || contentMimes[ext] != in.MimeType {
		return saas.ErrInvalid
	}
	if in.Sha256 != "" && (len(in.Sha256) != 64 || strings.Trim(in.Sha256, "0123456789abcdef") != "") {
		return saas.ErrInvalid
	}
	return nil
}
func verifyContent(obj Object, data []byte) bool {
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(obj.OriginalName)), ".")
	prefix := func(v []byte) bool { return bytes.HasPrefix(data, v) }
	at := func(start int, s string) bool {
		return len(data) >= start+len(s) && string(data[start:start+len(s)]) == s
	}
	switch ext {
	case "pdf":
		return at(0, "%PDF-")
	case "doc", "ppt", "xls":
		return prefix([]byte{0xd0, 0xcf, 0x11, 0xe0, 0xa1, 0xb1, 0x1a, 0xe1})
	case "docx", "pptx", "xlsx":
		marker := map[string]string{"docx": "word/", "pptx": "ppt/", "xlsx": "xl/"}[ext]
		return prefix([]byte{'P', 'K', 3, 4}) && bytes.Contains(data, []byte("[Content_Types].xml")) && bytes.Contains(data, []byte(marker))
	case "jpg", "jpeg":
		return prefix([]byte{255, 216, 255})
	case "png":
		return prefix([]byte{137, 80, 78, 71, 13, 10, 26, 10})
	case "webp":
		return at(0, "RIFF") && at(8, "WEBP")
	case "mp4", "m4a":
		return at(4, "ftyp")
	case "webm":
		return prefix([]byte{0x1a, 0x45, 0xdf, 0xa3})
	case "mp3":
		return at(0, "ID3") || len(data) > 1 && data[0] == 255 && data[1]&0xe0 == 0xe0
	case "wav":
		return at(0, "RIFF") && at(8, "WAVE")
	}
	return false
}

// BeginContentTx binds quota, private object and module placement atomically.
func (s *Service) BeginContentTx(ctx context.Context, tx *gorm.DB, t tenancy.Tenant, user uuid.UUID, in UploadInput) (Upload, error) {
	return s.beginPrivateTx(ctx, tx, t, user, in, "CONTENT")
}
func (s *Service) beginPrivateTx(ctx context.Context, tx *gorm.DB, t tenancy.Tenant, user uuid.UUID, in UploadInput, purpose string) (Upload, error) {
	var out Upload
	validate := ValidateContent
	if purpose == "STUDY" {
		validate = ValidateStudy
	}
	if purpose == "CHAT" {
		validate = ValidateChat
	}
	if purpose == "ASSIGNMENT" {
		validate = ValidateAssignment
	}
	if purpose == "QUESTION" {
		validate = validateQuestion
	}
	if purpose == "EXAM_ANSWER" {
		validate = ValidateExamAnswer
	}
	if e := validate(in); e != nil {
		return out, e
	}
	id := uuid.New()
	reservation, e := saas.Reserve(tx, "storage_bytes", in.Size, strings.ToLower(purpose)+":"+id.String())
	if e != nil {
		return out, e
	}
	digest := in.Sha256
	if digest == "" {
		digest = strings.Repeat("0", 64)
	}
	obj := Object{ID: id, OwnerID: user, OriginalName: in.OriginalName, MimeType: in.MimeType, Size: in.Size, Sha256: digest, IdempotencyKey: strings.ToLower(purpose) + ":" + id.String(), ReservationID: reservation, Status: "PENDING", Purpose: purpose, ExpiresAt: time.Now().Add(15 * time.Minute), CreatedAt: time.Now()}
	if e = tx.Create(&obj).Error; e != nil {
		return out, e
	}
	u, e := s.Backend.PresignPut(ctx, staging(t.ID, id), 10*time.Minute)
	return Upload{Object: obj, URL: u}, e
}

// Callback must reauthorize current content access at claim AND settlement.
func (s *Service) ConfirmContent(ctx context.Context, t tenancy.Tenant, id uuid.UUID, guard func(*gorm.DB) error) (Object, error) {
	return s.confirm(ctx, t, uuid.Nil, id, "CONTENT", guard)
}
func (s *Service) AccessContentTx(ctx context.Context, tx *gorm.DB, t tenancy.Tenant, id uuid.UUID, preview bool) (string, error) {
	return s.accessPrivateTx(ctx, tx, t, id, "CONTENT", preview)
}
func (s *Service) accessPrivateTx(ctx context.Context, tx *gorm.DB, t tenancy.Tenant, id uuid.UUID, purpose string, preview bool) (string, error) {
	var obj Object
	if e := tx.Where("id=? AND purpose=? AND status='READY'", id, purpose).Take(&obj).Error; e != nil {
		return "", e
	}
	if obj.SealedToken == nil {
		return "", ErrAccess
	}
	key := sealed(t.ID, id, *obj.SealedToken)
	if b, ok := s.Backend.(interface {
		PresignContent(context.Context, string, string, string, bool, time.Duration) (string, error)
	}); ok {
		return b.PresignContent(ctx, key, obj.OriginalName, obj.MimeType, preview, time.Minute)
	}
	return s.Backend.PresignGet(ctx, key, time.Minute)
}
func contentDigest(data []byte) string { h := sha256.Sum256(data); return hex.EncodeToString(h[:]) }
