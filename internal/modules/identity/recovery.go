package identity

import (
	"context"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/platform/security"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type ResetAccountPasswordInput struct {
	NewPassword        string `json:"newPassword"`
	ConfirmNewPassword string `json:"confirmNewPassword"`
}

// Only a live school administrator can issue a replacement credential. Existing
// sessions and OTPs are revoked in the same transaction; no email is required.
func (s *Service) ResetAccountPassword(ctx context.Context, t tenancy.Tenant, p Principal, id uuid.UUID, in ResetAccountPasswordInput) error {
	if id == uuid.Nil || in.NewPassword != in.ConfirmNewPassword || !security.ValidPassword(in.NewPassword) {
		return ErrInvalid
	}
	hash, err := security.HashPassword(in.NewPassword)
	if err != nil {
		return err
	}
	return s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		if err := identityLock(tx); err != nil {
			return err
		}
		actor, err := liveActor(tx, p, "accounts.reset_password")
		if err != nil {
			return err
		}
		if actor.User.Role != "ADMIN" {
			return ErrForbidden
		}
		var user User
		if err := tx.Where("id=? AND deleted_at IS NULL", id).Take(&user).Error; err != nil {
			return err
		}
		if !createRole(user.Role) {
			return ErrForbidden
		}
		if err := protectTarget(tx, actor, user); err != nil {
			return err
		}
		if security.VerifyPassword(user.PasswordHash, in.NewPassword) {
			return ErrInvalid
		}
		now := time.Now().UTC()
		changes := stamp(actor)
		changes["password_hash"] = hash
		changes["password_reset_required"] = true
		if err := tx.Model(&user).Updates(changes).Error; err != nil {
			return err
		}
		if err := revokeAll(tx, id); err != nil {
			return err
		}
		if err := tx.Model(&Challenge{}).Where("user_id=? AND consumed_at IS NULL", id).Updates(map[string]any{"consumed_at": now, "code_hash": nil, "password_hash_snapshot": nil}).Error; err != nil {
			return err
		}
		return audit(tx, actor.User.ID, id, "ACCOUNT_PASSWORD_RESET")
	})
}
