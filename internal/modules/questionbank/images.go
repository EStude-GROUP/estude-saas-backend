package questionbank

import (
	"context"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/storage"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"time"
)

func retireImage(tx *gorm.DB, id uuid.UUID) error {
	var n int64
	if e := tx.Model(&Question{}).Where("image_object_id=? AND purged_at IS NULL", id).Count(&n).Error; e != nil {
		return e
	}
	if n > 0 {
		return nil
	}
	if e := tx.Model(&Snapshot{}).Where("image_object_id=?", id).Count(&n).Error; e != nil {
		return e
	}
	if n > 0 {
		return nil
	}
	return storage.RetireQuestionTx(tx, id)
}
func (s *Service) AuthorizeImageUpload(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) error {
	return s.within(ctx, t, p, false, "questions.update", func(tx *gorm.DB, p identity.Principal) error { _, e := get(tx, p.User.ID, id); return e })
}
func (s *Service) Image(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) (map[string]string, error) {
	out := map[string]string{}
	e := s.within(ctx, t, p, false, "questions.read", func(tx *gorm.DB, p identity.Principal) error {
		q, e := get(tx, p.User.ID, id)
		if e != nil {
			return e
		}
		if q.ImageObjectID == nil {
			return gorm.ErrRecordNotFound
		}
		if s.Storage == nil {
			return identity.ErrStorageUnavailable
		}
		u, e := s.Storage.AccessQuestionTx(ctx, tx, t, *q.ImageObjectID)
		out["url"] = u
		return e
	})
	return out, e
}
func (s *Service) UploadImage(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, data []byte, layout string) (Question, error) {
	var out Question
	if layout == "" {
		layout = "QUESTION"
	}
	if layout != "QUESTION" && layout != "FIGURE" {
		return out, invalid("Kiểu ảnh câu hỏi không hợp lệ")
	}
	if s.Storage == nil {
		return out, identity.ErrStorageUnavailable
	}
	guard := func(tx *gorm.DB) error {
		actor, e := authorize(tx, p, true, "questions.update")
		if e != nil {
			return e
		}
		_, e = get(tx, actor.User.ID, id)
		return e
	}
	obj, e := s.Storage.UploadQuestionImage(ctx, t, p.User.ID, data, guard)
	if e != nil {
		return out, e
	}
	e = s.within(ctx, t, p, true, "questions.update", func(tx *gorm.DB, p identity.Principal) error {
		q, e := get(tx, p.User.ID, id)
		if e != nil {
			return e
		}
		old := q.ImageObjectID
		var n int64
		if e = tx.Model(&storage.Object{}).Where("id=? AND owner_id=? AND purpose='QUESTION' AND status='READY'", obj.ID, p.User.ID).Count(&n).Error; e != nil {
			return e
		}
		if n != 1 {
			return storage.ErrAccess
		}
		q.ImageObjectID = &obj.ID
		q.ImageLayout = layout
		q.Revision++
		q.UpdatedAt = time.Now().UTC()
		if e = tx.Save(&q).Error; e != nil {
			return e
		}
		if old != nil {
			if e = retireImage(tx, *old); e != nil {
				return e
			}
		}
		out = view(q)
		return s.audit(tx, p, id, "question.image-attached")
	})
	return out, e
}
func (s *Service) RemoveImage(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) error {
	return s.within(ctx, t, p, true, "questions.update", func(tx *gorm.DB, p identity.Principal) error {
		q, e := get(tx, p.User.ID, id)
		if e != nil {
			return e
		}
		old := q.ImageObjectID
		if e = tx.Model(&q).Updates(map[string]any{"image_object_id": nil, "image_layout": "QUESTION", "revision": q.Revision + 1, "updated_at": time.Now().UTC()}).Error; e != nil {
			return e
		}
		if old != nil {
			if e = retireImage(tx, *old); e != nil {
				return e
			}
		}
		return s.audit(tx, p, id, "question.image-removed")
	})
}

// Failed attach after IO can leave a sealed object. Retire only unreferenced old
// objects under the same gate; storage cleanup releases quota and deletes bytes.
func (s *Service) CleanupUnusedImages(ctx context.Context, t tenancy.Tenant) (int, error) {
	n := 0
	e := s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		if e := GateTx(tx, true); e != nil {
			return e
		}
		var objects []storage.Object
		if e := tx.Where("purpose='QUESTION' AND status='READY' AND confirmed_at<now()-interval '24 hours' AND NOT EXISTS(SELECT 1 FROM questions q WHERE q.image_object_id=private_objects.id AND q.purged_at IS NULL) AND NOT EXISTS(SELECT 1 FROM question_snapshots s WHERE s.image_object_id=private_objects.id)").Limit(25).Find(&objects).Error; e != nil {
			return e
		}
		for _, o := range objects {
			if e := retireImage(tx, o.ID); e != nil {
				return e
			}
			n++
		}
		return nil
	})
	return n, e
}
