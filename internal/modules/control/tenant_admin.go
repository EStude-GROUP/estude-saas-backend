package control

import (
	"context"

	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/EStude-IUH/estude-backend/internal/platform/security"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type TenantAdminAccount struct {
	ID          uuid.UUID `json:"id"`
	AccountName string    `json:"accountName"`
	FullName    string    `json:"fullName"`
	Status      string    `json:"status"`
}

func (s *Service) TenantAdminAccounts(ctx context.Context, p Principal, tenant uuid.UUID) ([]TenantAdminAccount, error) {
	accounts := []TenantAdminAccount{}
	if tenant == uuid.Nil {
		return nil, saas.ErrInvalid
	}
	err := s.DB.WithContext(ctx).Raw(`SELECT * FROM platform.console_tenant_admin_accounts(?,?)`, tenant, p.Session.ID).Scan(&accounts).Error
	return accounts, err
}

type ResetTenantAdminPasswordInput struct {
	NewPassword        string `json:"newPassword"`
	ConfirmNewPassword string `json:"confirmNewPassword"`
}

func (s *Service) ResetTenantAdminPassword(ctx context.Context, p Principal, tenant, user uuid.UUID, in ResetTenantAdminPasswordInput) error {
	if tenant == uuid.Nil || user == uuid.Nil || in.NewPassword != in.ConfirmNewPassword || !security.ValidPassword(in.NewPassword) {
		return saas.ErrInvalid
	}
	hash, err := security.HashPassword(in.NewPassword)
	if err != nil {
		return err
	}
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`SELECT set_config('lock_timeout','2000',true),set_config('statement_timeout','10000',true)`).Error; err != nil {
			return err
		}
		return tx.Exec(`SELECT platform.console_reset_tenant_admin_password(?,?,?,?)`, tenant, user, hash, p.Session.ID).Error
	})
}
