package identity

import (
	"bytes"
	"context"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"net/http"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/platform/storage"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	_ "golang.org/x/image/webp"
	"gorm.io/gorm"
)

func (s *Service) SetAvatar(ctx context.Context, t tenancy.Tenant, p Principal, data []byte, remove bool) (User, error) {
	var out User
	if s.Storage == nil {
		return out, ErrStorageUnavailable
	}
	var obj storage.Object
	if !remove {
		if len(data) == 0 || len(data) > 2<<20 {
			return out, ErrInvalid
		}
		mime := http.DetectContentType(data)
		if !contains([]string{"image/png", "image/jpeg", "image/webp"}, mime) {
			return out, ErrInvalid
		}
		config, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || config.Width < 1 || config.Height < 1 || config.Width > 8192 || config.Height > 8192 || int64(config.Width)*int64(config.Height) > 16000000 {
			return out, ErrInvalid
		}
		// Authorize before spending quota or writing object bytes; recheck after
		// the external upload before attaching it to the profile.
		if err := s.Store.Within(ctx, t, func(tx *gorm.DB) error { _, err := liveActor(tx, p, ""); return err }); err != nil {
			return out, err
		}
		obj, err = s.Storage.UploadAvatar(ctx, t, p.User.ID, data, mime)
		if err != nil {
			return out, err
		}
	}
	err := s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		if err := identityLock(tx); err != nil {
			return err
		}
		actor, err := liveActor(tx, p, "")
		if err != nil {
			return err
		}
		out = actor.User
		old := out.AvatarObjectID
		if !remove {
			var current storage.Object
			if err := tx.Raw(`SELECT * FROM private_objects WHERE id=? AND owner_id=? AND purpose='AVATAR' AND status='READY' FOR UPDATE`, obj.ID, actor.User.ID).Scan(&current).Error; err != nil {
				return err
			}
			if current.ID == uuid.Nil {
				return storage.ErrAccess
			}
		}
		changes := stamp(actor)
		if remove {
			changes["avatar_object_id"] = nil
			changes["avatar_url"] = nil
		} else {
			changes["avatar_object_id"] = obj.ID
			changes["avatar_url"] = "/api/v1/auth/avatars/" + actor.User.ID.String() + "?v=" + obj.ID.String()
		}
		if err := tx.Model(&User{}).Where("id=?", actor.User.ID).Updates(changes).Error; err != nil {
			return err
		}
		if old != nil {
			if err := storage.RetireAvatar(tx, *old); err != nil {
				return err
			}
		}
		if err := audit(tx, actor.User.ID, actor.User.ID, "AVATAR_UPDATED"); err != nil {
			return err
		}
		return tx.Where("id=?", actor.User.ID).Take(&out).Error
	})
	if err != nil && obj.ID != uuid.Nil {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		_ = s.Store.Within(cleanup, t, func(tx *gorm.DB) error { return storage.RetireAvatar(tx, obj.ID) })
	}
	return out, err
}
func (s *Service) Avatar(ctx context.Context, t tenancy.Tenant, id uuid.UUID) ([]byte, string, error) {
	if s.Storage == nil {
		return nil, "", storage.ErrAccess
	}
	u, err := s.GetUser(ctx, t, id)
	if err != nil || u.AvatarObjectID == nil {
		return nil, "", storage.ErrAccess
	}
	return s.Storage.ReadAvatar(ctx, t, id, *u.AvatarObjectID)
}
