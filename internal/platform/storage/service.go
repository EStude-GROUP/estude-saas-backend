package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrAccess = errors.New("private object unavailable")
var ErrPublicAccess = errors.New("private object allows anonymous reads")

type Object struct {
	ID               uuid.UUID  `json:"id"`
	OwnerID          uuid.UUID  `json:"-"`
	OriginalName     string     `json:"originalName"`
	MimeType         string     `json:"mimeType"`
	Size             int64      `json:"size"`
	Sha256           string     `json:"sha256"`
	IdempotencyKey   string     `json:"-"`
	ReservationID    uuid.UUID  `json:"-"`
	Status           string     `json:"status"`
	LeaseToken       *uuid.UUID `json:"-"`
	SealedToken      *uuid.UUID `json:"-"`
	LeaseUntil       *time.Time `json:"-"`
	ExpiresAt        time.Time  `json:"expiresAt"`
	CreatedAt        time.Time  `json:"createdAt"`
	StagingCleanedAt *time.Time `json:"-"`
	ConfirmedAt      *time.Time `json:"confirmedAt"`
	Purpose          string     `json:"-"`
	RetiredAt        *time.Time `json:"-"`
}

func (Object) TableName() string { return "private_objects" }

type Service struct {
	Store   *tenancy.Store
	Backend Backend
	slots   chan struct{}
	once    sync.Once
}
type UploadInput struct {
	OriginalName   string `json:"originalName"`
	MimeType       string `json:"mimeType"`
	Size           int64  `json:"size"`
	Sha256         string `json:"sha256"`
	IdempotencyKey string `json:"idempotencyKey"`
}
type Upload struct {
	Object Object `json:"object"`
	URL    string `json:"uploadUrl,omitempty"`
}

var digestPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

func staging(tenant, id uuid.UUID) string {
	return "tenants/" + tenant.String() + "/staging/" + id.String()
}
func sealed(tenant, id, version uuid.UUID) string {
	return "tenants/" + tenant.String() + "/sealed/" + id.String() + "/" + version.String()
}
func (s *Service) Begin(ctx context.Context, t tenancy.Tenant, user uuid.UUID, in UploadInput) (Upload, error) {
	var result Upload
	mimeType, _, err := mime.ParseMediaType(in.MimeType)
	allowed := map[string]bool{"application/pdf": true, "text/plain": true, "image/jpeg": true, "image/png": true, "image/webp": true}
	if err != nil || !allowed[mimeType] || in.Size < 1 || in.Size > 20<<20 || !digestPattern.MatchString(in.Sha256) || len(in.IdempotencyKey) < 1 || len(in.IdempotencyKey) > 100 || len(in.OriginalName) < 1 || len(in.OriginalName) > 180 || strings.IndexFunc(in.OriginalName, unicode.IsControl) >= 0 || strings.ContainsAny(in.OriginalName, "/\\") || filepath.Base(in.OriginalName) != in.OriginalName {
		return result, saas.ErrInvalid
	}
	err = s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		// Stable operation lock prevents duplicate quota reservations and pending objects.
		if err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtextextended(?,0))`, "upload:"+user.String()+":"+in.IdempotencyKey).Error; err != nil {
			return err
		}
		var previous Object
		err := tx.Where("owner_id=? AND idempotency_key=?", user, in.IdempotencyKey).Take(&previous).Error
		if err == nil {
			if previous.OriginalName != in.OriginalName || previous.Size != in.Size || previous.Sha256 != in.Sha256 || previous.MimeType != mimeType {
				return saas.ErrConflict
			}
			if previous.Status == "EXPIRED" || previous.Status == "CLEANING" {
				return saas.ErrConflict
			}
			result.Object = previous
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		reservation, err := saas.Reserve(tx, "storage_bytes", in.Size, "storage:"+user.String()+":"+in.IdempotencyKey)
		if err != nil {
			return err
		}
		result.Object = Object{ID: uuid.New(), OwnerID: user, OriginalName: in.OriginalName, MimeType: mimeType, Size: in.Size, Sha256: in.Sha256, IdempotencyKey: in.IdempotencyKey, ReservationID: reservation, Status: "PENDING", Purpose: "GENERIC", ExpiresAt: time.Now().Add(15 * time.Minute)}
		return tx.Create(&result.Object).Error
	})
	if err != nil {
		return result, err
	}
	if result.Object.Status == "PENDING" && result.Object.ExpiresAt.After(time.Now()) {
		result.URL, err = s.Backend.PresignPut(ctx, staging(t.ID, result.Object.ID), time.Until(result.Object.ExpiresAt))
	}
	return result, err
}
func (s *Service) Confirm(ctx context.Context, t tenancy.Tenant, user, id uuid.UUID) (Object, error) {
	return s.confirm(ctx, t, user, id, "", nil)
}
func (s *Service) confirm(ctx context.Context, t tenancy.Tenant, user, id uuid.UUID, purpose string, guard func(*gorm.DB) error) (Object, error) {
	s.once.Do(func() { s.slots = make(chan struct{}, 4) })
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	case <-ctx.Done():
		return Object{}, ctx.Err()
	}

	var obj Object
	token := uuid.New()
	err := s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		if guard != nil {
			if e := guard(tx); e != nil {
				return e
			}
		}
		q := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", id)
		if guard == nil {
			q = q.Where("owner_id=? AND purpose NOT IN ('CONTENT','ASSIGNMENT','QUESTION','CHAT','STUDY','EXAM_ANSWER')", user)
		} else {
			q = q.Where("purpose=?", purpose)
		}
		if err := q.Take(&obj).Error; err != nil {
			return ErrAccess
		}
		if obj.Status == "READY" {
			return nil
		}
		if obj.ExpiresAt.Before(time.Now()) || obj.Status == "EXPIRED" || obj.Status == "CLEANING" {
			return saas.ErrConflict
		}
		if obj.LeaseUntil != nil && obj.LeaseUntil.After(time.Now()) {
			return saas.ErrConflict
		}
		return tx.Model(&obj).Updates(map[string]any{"status": "CONFIRMING", "lease_token": token, "lease_until": time.Now().Add(2 * time.Minute)}).Error
	})
	if err != nil || obj.Status == "READY" {
		return obj, err
	}
	content, err := s.Backend.Read(ctx, staging(t.ID, id))
	var data []byte
	if err == nil {
		data, err = io.ReadAll(io.LimitReader(content, obj.Size+1))
		_ = content.Close()
	}
	if err == nil {
		sum := sha256.Sum256(data)
		actual, _, _ := mime.ParseMediaType(http.DetectContentType(data))
		valid := int64(len(data)) == obj.Size && hex.EncodeToString(sum[:]) == obj.Sha256 && actual == obj.MimeType
		if isPrivatePurpose(obj.Purpose) {
			valid = int64(len(data)) == obj.Size && func() bool {
				if obj.Purpose == "STUDY" {
					return obj.MimeType == "application/pdf" && obj.Size <= 10<<20 && verifyContent(obj, data)
				}
				if obj.Purpose == "CHAT" {
					return verifyChat(obj, data)
				}
				if obj.Purpose == "QUESTION" {
					return ValidateQuestionImage(data) == nil
				}
				if obj.Purpose == "ASSIGNMENT" {
					return verifyAssignment(obj, data)
				}
				if obj.Purpose == "EXAM_ANSWER" {
					return verifyExamAnswer(obj, data)
				}
				return verifyContent(obj, data)
			}() && (obj.Sha256 == strings.Repeat("0", 64) || obj.Sha256 == contentDigest(data))
			if valid {
				obj.Sha256 = contentDigest(data)
			}
		}
		if !valid {
			err = saas.ErrInvalid
		}
	}
	if err == nil {
		err = s.Backend.Write(ctx, sealed(t.ID, id, token), bytes.NewReader(data), obj.Size, obj.MimeType)
		if err == nil && isPrivatePurpose(obj.Purpose) {
			if b, ok := s.Backend.(interface {
				AssertPrivate(context.Context, string) error
			}); ok {
				err = b.AssertPrivate(ctx, sealed(t.ID, id, token))
			}
		}
	}
	if err != nil {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = s.Store.Within(cleanupCtx, t, func(tx *gorm.DB) error {
			return tx.Model(&Object{}).Where("id=? AND lease_token=?", id, token).Updates(map[string]any{"status": "PENDING", "lease_token": nil, "lease_until": nil}).Error
		})
		_ = s.Backend.Delete(cleanupCtx, sealed(t.ID, id, token))
		return obj, err
	}
	err = s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		if guard != nil {
			if e := guard(tx); e != nil {
				return e
			}
		}
		var current Object
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND lease_token=? AND status='CONFIRMING' AND lease_until>now()", id, token).Take(&current).Error; err != nil {
			return saas.ErrConflict
		}
		if err := saas.Settle(tx, current.ReservationID, true); err != nil {
			return err
		}
		if err := tx.Model(&current).Updates(map[string]any{"status": "READY", "sealed_token": token, "lease_token": nil, "lease_until": nil, "confirmed_at": time.Now(), "sha256": obj.Sha256}).Error; err != nil {
			return err
		}
		current.Status = "READY"
		current.SealedToken = &token
		obj = current
		return nil
	})
	if err != nil {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = s.Backend.Delete(cleanupCtx, sealed(t.ID, id, token))
		return obj, err
	}
	_ = s.Backend.Delete(ctx, staging(t.ID, id))
	return obj, nil
}

// Ownership is the G01 default. Future content/assignment facades authorize sharing
// before calling a separate domain access path; IDs and object keys never grant access.
func (s *Service) Download(ctx context.Context, t tenancy.Tenant, user, id uuid.UUID) (string, error) {
	var obj Object
	err := s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		if err := tx.Where("id=? AND owner_id=? AND purpose NOT IN ('CONTENT','ASSIGNMENT','QUESTION','CHAT','STUDY','EXAM_ANSWER') AND status='READY'", id, user).Take(&obj).Error; err != nil {
			return ErrAccess
		}
		return nil
	})
	if err != nil || obj.SealedToken == nil {
		if err == nil {
			err = ErrAccess
		}
		return "", err
	}
	return s.Backend.PresignGet(ctx, sealed(t.ID, id, *obj.SealedToken), time.Minute)
}
func (s *Service) Cleanup(ctx context.Context, t tenancy.Tenant) (int, error) {
	// Uploaded avatars that were never attached (e.g. a process crash) have a
	// bounded lifetime. Normal private files retain their original lifecycle.
	if err := s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		var avatars []Object
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Where("purpose='AVATAR' AND status='READY' AND created_at<now()-interval '15 minutes' AND NOT EXISTS(SELECT 1 FROM users WHERE avatar_object_id=private_objects.id)").Order("created_at,id").Limit(25).Find(&avatars).Error; err != nil {
			return err
		}
		for _, obj := range avatars {
			var n int64
			if err := tx.Table("users").Where("avatar_object_id=?", obj.ID).Count(&n).Error; err != nil {
				return err
			}
			if n == 0 {
				if err := RetireAvatar(tx, obj.ID); err != nil {
					return err
				}
			}
		}
		return nil
	}); err != nil {
		return 0, err
	}
	// Photographed exam answers past the retention window are retired like any other
	// released object; their bytes and quota are reclaimed by the passes below.
	if err := s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		_, e := PurgeExpiredExamAnswers(tx, ExamAnswerRetentionDays(), 25)
		return e
	}); err != nil {
		return 0, err
	}
	var ready []Object
	if err := s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		return tx.Where("status='READY' AND expires_at<now()-interval '5 minutes' AND staging_cleaned_at IS NULL").Limit(25).Find(&ready).Error
	}); err != nil {
		return 0, err
	}
	for _, obj := range ready {
		if err := s.Backend.Delete(ctx, staging(t.ID, obj.ID)); err != nil {
			return 0, err
		}
		keys, err := s.Backend.List(ctx, "tenants/"+t.ID.String()+"/sealed/"+obj.ID.String()+"/")
		if err != nil {
			return 0, err
		}
		for _, key := range keys {
			if obj.SealedToken == nil || key != sealed(t.ID, obj.ID, *obj.SealedToken) {
				if err := s.Backend.Delete(ctx, key); err != nil {
					return 0, err
				}
			}
		}
		if err := s.Store.Within(ctx, t, func(tx *gorm.DB) error {
			return tx.Model(&Object{}).Where("id=? AND status='READY'", obj.ID).Update("staging_cleaned_at", time.Now()).Error
		}); err != nil {
			return 0, err
		}
	}
	var items []Object
	err := s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		return tx.Where("expires_at<now() AND status NOT IN ('READY','EXPIRED') AND (lease_until IS NULL OR lease_until<now())").Order("created_at").Limit(25).Find(&items).Error
	})
	if err != nil {
		return 0, err
	}
	count := 0
	for _, obj := range items {
		token := uuid.New()
		claimed := false
		err = s.Store.Within(ctx, t, func(tx *gorm.DB) error {
			r := tx.Model(&Object{}).Where("id=? AND status NOT IN ('READY','EXPIRED') AND (lease_until IS NULL OR lease_until<now())", obj.ID).Updates(map[string]any{"status": "CLEANING", "lease_token": token, "lease_until": time.Now().Add(2 * time.Minute)})
			claimed = r.RowsAffected == 1
			return r.Error
		})
		if err != nil {
			return count, err
		}
		if !claimed {
			continue
		}
		if err := s.Backend.Delete(ctx, staging(t.ID, obj.ID)); err != nil {
			return count, err
		}
		keys, listErr := s.Backend.List(ctx, "tenants/"+t.ID.String()+"/sealed/"+obj.ID.String()+"/")
		if listErr != nil {
			return count, listErr
		}
		for _, key := range keys {
			if err := s.Backend.Delete(ctx, key); err != nil {
				return count, err
			}
		}
		if obj.LeaseToken != nil {
			if err := s.Backend.Delete(ctx, sealed(t.ID, obj.ID, *obj.LeaseToken)); err != nil {
				return count, err
			}
		}
		err = s.Store.Within(ctx, t, func(tx *gorm.DB) error {
			var current Object
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND lease_token=? AND status='CLEANING'", obj.ID, token).Take(&current).Error; err != nil {
				return err
			}
			var settleErr error
			if current.RetiredAt != nil {
				settleErr = tx.Exec(`SELECT platform.reclaim_storage_quota(?)`, current.ReservationID).Error
			} else {
				settleErr = saas.Settle(tx, current.ReservationID, false)
			}
			if err := settleErr; err != nil {
				return err
			}
			return tx.Model(&current).Updates(map[string]any{"status": "EXPIRED", "lease_token": nil, "lease_until": nil}).Error
		})
		if err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}
