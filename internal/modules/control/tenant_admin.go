package control

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"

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

type AdminDirectoryAccount struct {
	TenantAdminAccount
	TenantID   uuid.UUID `json:"tenantId"`
	SchoolName string    `json:"schoolName"`
	Slug       string    `json:"slug"`
}
type AdminDirectoryPage struct {
	Items []AdminDirectoryAccount `json:"items"`
	Total int64                   `json:"total"`
}
type AdminDirectoryFilter struct {
	TenantID       *uuid.UUID
	Search, Status string
	Limit, Offset  int
}

func (s *Service) AdminDirectory(ctx context.Context, p Principal, f AdminDirectoryFilter) (AdminDirectoryPage, error) {
	out := AdminDirectoryPage{Items: []AdminDirectoryAccount{}}
	if len([]rune(f.Search)) > 150 || f.Limit < 1 || f.Limit > 100 || f.Offset < 0 || f.Offset > 1000000 || (f.Status != "" && f.Status != "ACTIVE" && f.Status != "LOCKED" && f.Status != "INACTIVE" && f.Status != "PENDING") {
		return out, saas.ErrInvalid
	}
	var row struct{ Payload json.RawMessage }
	err := s.DB.WithContext(ctx).Raw(`SELECT platform.console_admin_directory(?,?,?,?,?,?) AS payload`, p.Session.ID, f.TenantID, strings.TrimSpace(f.Search), f.Status, f.Limit, f.Offset).Scan(&row).Error
	if err != nil {
		return out, err
	}
	err = json.Unmarshal(row.Payload, &out)
	return out, err
}

type CreateTenantAdminInput struct {
	FullName           string `json:"fullName"`
	AccountName        string `json:"accountName"`
	NewPassword        string `json:"newPassword"`
	ConfirmNewPassword string `json:"confirmNewPassword"`
}

var adminAccountPattern = regexp.MustCompile(`^[a-z0-9._-]{3,50}$`)

func (s *Service) CreateTenantAdmin(ctx context.Context, p Principal, tenant uuid.UUID, in CreateTenantAdminInput) (TenantAdminAccount, error) {
	out := TenantAdminAccount{ID: uuid.New(), FullName: strings.TrimSpace(in.FullName), AccountName: strings.ToLower(strings.TrimSpace(in.AccountName)), Status: "ACTIVE"}
	if tenant == uuid.Nil || len([]rune(out.FullName)) < 2 || len([]rune(out.FullName)) > 150 || !adminAccountPattern.MatchString(out.AccountName) || in.NewPassword != in.ConfirmNewPassword || !security.ValidPassword(in.NewPassword) {
		return TenantAdminAccount{}, saas.ErrInvalid
	}
	hash, err := security.HashPassword(in.NewPassword)
	if err != nil {
		return TenantAdminAccount{}, err
	}
	err = s.adminWrite(ctx, func(tx *gorm.DB) error {
		return tx.Exec(`SELECT platform.console_create_admin(?,?,?,?,?,?)`, tenant, out.ID, out.FullName, out.AccountName, hash, p.Session.ID).Error
	})
	if err != nil {
		return TenantAdminAccount{}, err
	}
	return out, nil
}

type TenantAdminStatusInput struct {
	Status         string `json:"status"`
	ExpectedStatus string `json:"expectedStatus"`
}

func (s *Service) SetTenantAdminStatus(ctx context.Context, p Principal, tenant, user uuid.UUID, in TenantAdminStatusInput) error {
	if tenant == uuid.Nil || user == uuid.Nil || (in.Status != "ACTIVE" && in.Status != "LOCKED") || (in.ExpectedStatus != "ACTIVE" && in.ExpectedStatus != "LOCKED" && in.ExpectedStatus != "INACTIVE" && in.ExpectedStatus != "PENDING") {
		return saas.ErrInvalid
	}
	return s.adminWrite(ctx, func(tx *gorm.DB) error {
		return tx.Exec(`SELECT platform.console_set_admin_status(?,?,?,?,?)`, tenant, user, in.ExpectedStatus, in.Status, p.Session.ID).Error
	})
}
func (s *Service) adminWrite(ctx context.Context, write func(*gorm.DB) error) error {
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`SELECT set_config('lock_timeout','2000',true),set_config('statement_timeout','10000',true)`).Error; err != nil {
			return err
		}
		return write(tx)
	})
}
