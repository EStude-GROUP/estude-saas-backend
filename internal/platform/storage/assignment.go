package storage

import (
	"bytes"
	"context"
	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"net/http"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var assignmentMimes = map[string]string{"pdf": "application/pdf", "doc": "application/msword", "docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document", "ppt": "application/vnd.ms-powerpoint", "pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation", "xls": "application/vnd.ms-excel", "xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", "jpg": "image/jpeg", "jpeg": "image/jpeg", "png": "image/png", "webp": "image/webp", "txt": "text/plain", "csv": "text/csv", "zip": "application/zip"}

func ValidateAssignment(in UploadInput) error {
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(in.OriginalName)), ".")
	mime := in.MimeType
	if mime == "application/x-zip-compressed" {
		mime = "application/zip"
	}
	if in.Size < 1 || in.Size > 10<<20 || len([]rune(in.OriginalName)) < 1 || len([]rune(in.OriginalName)) > 255 || strings.ContainsAny(in.OriginalName, "/\\") || strings.IndexFunc(in.OriginalName, unicode.IsControl) >= 0 || assignmentMimes[ext] == "" || assignmentMimes[ext] != mime {
		return saas.ErrInvalid
	}
	if in.Sha256 != "" && (len(in.Sha256) != 64 || strings.Trim(in.Sha256, "0123456789abcdef") != "") {
		return saas.ErrInvalid
	}
	return nil
}
func verifyAssignment(obj Object, data []byte) bool {
	if ValidateAssignment(UploadInput{OriginalName: obj.OriginalName, MimeType: obj.MimeType, Size: int64(len(data))}) != nil {
		return false
	}
	ext := strings.ToLower(filepath.Ext(obj.OriginalName))
	if ext == ".txt" || ext == ".csv" {
		return utf8.Valid(data) && !bytes.ContainsRune(data, 0) && strings.HasPrefix(http.DetectContentType(data), "text/plain")
	}
	if ext == ".zip" {
		return bytes.HasPrefix(data, []byte{'P', 'K', 3, 4}) || bytes.HasPrefix(data, []byte{'P', 'K', 5, 6})
	}
	return verifyContent(obj, data)
}
func (s *Service) BeginAssignmentTx(ctx context.Context, tx *gorm.DB, t tenancy.Tenant, user uuid.UUID, in UploadInput) (Upload, error) {
	return s.beginPrivateTx(ctx, tx, t, user, in, "ASSIGNMENT")
}
func (s *Service) ConfirmAssignment(ctx context.Context, t tenancy.Tenant, id uuid.UUID, guard func(*gorm.DB) error) (Object, error) {
	return s.confirm(ctx, t, uuid.Nil, id, "ASSIGNMENT", guard)
}
func (s *Service) AccessAssignmentTx(ctx context.Context, tx *gorm.DB, t tenancy.Tenant, id uuid.UUID) (string, error) {
	return s.accessPrivateTx(ctx, tx, t, id, "ASSIGNMENT", false)
}

// The assignment owner holds its content gate, excluding a concurrent attach.
func RequireAssignmentReadyTx(tx *gorm.DB, id uuid.UUID) error {
	var n int64
	if e := tx.Model(&Object{}).Where("id=? AND purpose='ASSIGNMENT' AND status='READY' AND sealed_token IS NOT NULL", id).Count(&n).Error; e != nil {
		return e
	}
	if n != 1 {
		return ErrAccess
	}
	return nil
}
func RetireAssignmentTx(tx *gorm.DB, id uuid.UUID) error {
	return tx.Model(&Object{}).Where("id=? AND purpose='ASSIGNMENT' AND status='READY'", id).Updates(map[string]any{"status": "CLEANING", "retired_at": time.Now().UTC(), "expires_at": time.Now().UTC(), "lease_until": nil, "lease_token": nil}).Error
}
