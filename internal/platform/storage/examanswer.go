package storage

import (
	"bytes"
	"context"
	"image"
	_ "image/jpeg" // registered for image.DecodeConfig
	_ "image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// MaxExamAnswerBytes bounds one photographed page. Clients resize before uploading, so
// a phone photo normally arrives well under 2 MB.
const MaxExamAnswerBytes = 10 << 20

// maxExamAnswerPixels rejects decompression bombs and absurd scans (about 50 MP).
const maxExamAnswerPixels = 50_000_000

var examAnswerMimes = map[string]string{"jpg": "image/jpeg", "jpeg": "image/jpeg", "png": "image/png", "webp": "image/webp"}

// isPrivatePurpose lists the purposes whose bytes are sealed behind a domain facade
// instead of the owner-only generic download.
func isPrivatePurpose(purpose string) bool {
	switch purpose {
	case "CONTENT", "ASSIGNMENT", "QUESTION", "CHAT", "STUDY", "EXAM_ANSWER":
		return true
	}
	return false
}

// ValidateExamAnswer accepts one photographed page: JPEG, PNG or WebP up to 10 MB.
func ValidateExamAnswer(in UploadInput) error {
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(in.OriginalName)), ".")
	if in.Size < 1 || in.Size > MaxExamAnswerBytes || len([]rune(in.OriginalName)) < 1 || len([]rune(in.OriginalName)) > 255 ||
		strings.ContainsAny(in.OriginalName, "/\\") || strings.IndexFunc(in.OriginalName, unicode.IsControl) >= 0 ||
		examAnswerMimes[ext] == "" || examAnswerMimes[ext] != in.MimeType {
		return saas.ErrInvalid
	}
	if in.Sha256 != "" && (len(in.Sha256) != 64 || strings.Trim(in.Sha256, "0123456789abcdef") != "") {
		return saas.ErrInvalid
	}
	return nil
}

// verifyExamAnswer checks the bytes really are the declared image and of sane size.
func verifyExamAnswer(obj Object, data []byte) bool {
	if ValidateExamAnswer(UploadInput{OriginalName: obj.OriginalName, MimeType: obj.MimeType, Size: int64(len(data))}) != nil || !verifyContent(obj, data) {
		return false
	}
	if obj.MimeType == "image/webp" {
		return true // the stdlib has no WebP decoder; the RIFF/WEBP signature was verified above
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	return err == nil && cfg.Width > 0 && cfg.Height > 0 && int64(cfg.Width)*int64(cfg.Height) <= maxExamAnswerPixels
}

func (s *Service) BeginExamAnswerTx(ctx context.Context, tx *gorm.DB, t tenancy.Tenant, user uuid.UUID, in UploadInput) (Upload, error) {
	return s.beginPrivateTx(ctx, tx, t, user, in, "EXAM_ANSWER")
}
func (s *Service) ConfirmExamAnswer(ctx context.Context, t tenancy.Tenant, id uuid.UUID, guard func(*gorm.DB) error) (Object, error) {
	return s.confirm(ctx, t, uuid.Nil, id, "EXAM_ANSWER", guard)
}

// AccessExamAnswerTx returns a short-lived inline URL. Callers authorise the viewer first.
func (s *Service) AccessExamAnswerTx(ctx context.Context, tx *gorm.DB, t tenancy.Tenant, id uuid.UUID) (string, error) {
	return s.accessPrivateTx(ctx, tx, t, id, "EXAM_ANSWER", true)
}

// RetireExamAnswerTx releases a photo the student removed (or retention expired); the
// cleanup worker deletes the bytes and returns the storage quota.
func RetireExamAnswerTx(tx *gorm.DB, id uuid.UUID) error {
	now := time.Now().UTC()
	return tx.Model(&Object{}).Where("id=? AND purpose='EXAM_ANSWER' AND status='READY'", id).Updates(map[string]any{"status": "CLEANING", "retired_at": now, "expires_at": now, "lease_until": nil, "lease_token": nil}).Error
}

// ExamAnswerRetentionDays is how long photographed answers are kept after upload. Zero
// keeps them for as long as the school exists. Configure with EXAM_ANSWER_PHOTO_RETENTION_DAYS.
func ExamAnswerRetentionDays() int {
	if value := strings.TrimSpace(os.Getenv("EXAM_ANSWER_PHOTO_RETENTION_DAYS")); value != "" {
		if days, err := strconv.Atoi(value); err == nil && days >= 0 && days <= 3650 {
			return days
		}
	}
	return 365
}

// PurgeExpiredExamAnswers retires photos older than the retention window and returns how
// many were retired. It runs inside the tenant maintenance pass.
func PurgeExpiredExamAnswers(tx *gorm.DB, days int, limit int) (int, error) {
	if days <= 0 {
		return 0, nil
	}
	// A tenant schema that has not been migrated yet simply has nothing to purge.
	var present bool
	if err := tx.Raw(`SELECT to_regclass('exam_answer_files') IS NOT NULL`).Scan(&present).Error; err != nil || !present {
		return 0, err
	}
	var rows []struct{ ID, ObjectID uuid.UUID }
	if err := tx.Raw(`SELECT id,object_id FROM exam_answer_files WHERE retired_at IS NULL AND created_at<now()-make_interval(days=>?) ORDER BY created_at LIMIT ?`, days, limit).Scan(&rows).Error; err != nil {
		return 0, err
	}
	for _, row := range rows {
		if err := tx.Exec(`UPDATE exam_answer_files SET retired_at=now() WHERE id=? AND retired_at IS NULL`, row.ID).Error; err != nil {
			return 0, err
		}
		if err := RetireExamAnswerTx(tx, row.ObjectID); err != nil {
			return 0, err
		}
	}
	return len(rows), nil
}
