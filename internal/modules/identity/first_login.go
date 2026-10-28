package identity

import (
	"context"
	"strings"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/platform/security"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"gorm.io/gorm"
)

// CompleteFirstLogin uses the authenticated session established with the issued
// password. Email and mail delivery are not prerequisites for using an account.
func (s *Service) CompleteFirstLogin(ctx context.Context, t tenancy.Tenant, portal string, p Principal, password, confirmation string) error {
	if PortalRole(portal) != p.User.Role || !createRole(p.User.Role) {
		return ErrForbidden
	}
	if password != confirmation || !security.ValidPassword(password) {
		return ErrInvalid
	}
	hash, err := security.HashPassword(password)
	if err != nil {
		return err
	}
	return s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		if err := identityLock(tx); err != nil {
			return err
		}
		actor, err := liveActorSetup(tx, p, "", true)
		if err != nil {
			return err
		}
		if !actor.User.RequiresFirstLoginSetup || strings.ToLower(actor.User.Role) != portal {
			return ErrForbidden
		}
		if security.VerifyPassword(actor.User.PasswordHash, password) {
			return ErrInvalid
		}
		now := time.Now().UTC()
		if err := tx.Model(&User{}).Where("id=?", actor.User.ID).Updates(map[string]any{
			"password_hash": hash, "must_change_password": false, "password_reset_required": false, "first_login_completed_at": now, "updated_at": now,
		}).Error; err != nil {
			return err
		}
		if err := revokeAll(tx, actor.User.ID); err != nil {
			return err
		}
		return audit(tx, actor.User.ID, actor.User.ID, "FIRST_LOGIN_COMPLETED")
	})
}
