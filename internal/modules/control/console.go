package control

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/domainprovision"
	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/EStude-IUH/estude-backend/internal/platform/security"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const requestColumns = "id,slug,name,base_domain,admin_account,operator_id,status,tenant_id,error_code,created_at,updated_at"

type ProvisionRequest struct {
	ID           uuid.UUID  `json:"id"`
	Slug         string     `json:"slug"`
	Name         string     `json:"name"`
	BaseDomain   *string    `json:"baseDomain"`
	AdminAccount string     `json:"adminAccount"`
	PasswordHash *string    `json:"-"`
	OperatorID   uuid.UUID  `json:"operatorId"`
	Status       string     `json:"status"`
	TenantID     *uuid.UUID `json:"tenantId"`
	ErrorCode    *string    `json:"errorCode"`
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    time.Time  `json:"updatedAt"`
}

func (ProvisionRequest) TableName() string { return "platform.provision_requests" }

type ProvisionInput struct {
	Slug          string `json:"slug"`
	Name          string `json:"name"`
	BaseDomain    string `json:"baseDomain"`
	AdminAccount  string `json:"adminAccount"`
	AdminPassword string `json:"adminPassword"`
}

func (s *Service) RequestTenant(ctx context.Context, p Principal, in ProvisionInput) (ProvisionRequest, error) {
	var result ProvisionRequest
	in.Name = strings.TrimSpace(in.Name)
	in.AdminAccount = strings.ToLower(strings.TrimSpace(in.AdminAccount))
	if !tenancy.ValidSlug(in.Slug) || len([]rune(in.Name)) < 2 || len(in.Name) > 150 || !regexp.MustCompile(`^[a-z0-9._-]{3,50}$`).MatchString(in.AdminAccount) || !security.ValidPassword(in.AdminPassword) {
		return result, saas.ErrInvalid
	}
	hash, err := security.HashPassword(in.AdminPassword)
	if err != nil {
		return result, err
	}
	result = ProvisionRequest{ID: uuid.New(), Slug: in.Slug, Name: in.Name, AdminAccount: in.AdminAccount, PasswordHash: &hash, OperatorID: p.Operator.ID, Status: "PENDING", CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
	err = s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		settings, err := s.domainSettings(tx)
		if err != nil {
			return err
		}
		base := settings.BaseDomain
		if in.BaseDomain != "" {
			base, err = tenancy.BaseDomain(in.BaseDomain)
			if err != nil {
				return saas.ErrInvalid
			}
		}
		if _, err := tenancy.PortalDomains(in.Slug, base); err != nil || !managedBaseAllowed(base) {
			return saas.ErrInvalid
		}
		result.BaseDomain = &base
		if err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtextextended(?,0))`, "estude:tenant:"+in.Slug).Error; err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&tenancy.Tenant{}).Where("slug=?", in.Slug).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return saas.ErrConflict
		}
		if err := tx.Create(&result).Error; err != nil {
			return err
		}
		return tx.Exec(`INSERT INTO platform.operator_audits(id,operator_id,action,operation_id) VALUES(?,?,'TENANT_PROVISION_REQUEST',?)`, uuid.New(), p.Operator.ID, result.ID).Error
	})
	result.PasswordHash = nil
	return result, err
}

func (s *Service) ProvisionRequests(ctx context.Context) ([]ProvisionRequest, error) {
	rows := []ProvisionRequest{}
	err := s.DB.WithContext(ctx).Select(requestColumns).Order("created_at DESC,id").Limit(100).Find(&rows).Error
	return rows, err
}

// ProcessProvision is called only by the owner-credential provisioner. A row lock
// is held through schema creation: crashes roll back both DDL and request state;
// competing provisioners skip the locked row. Hashes are erased at termination.
func ProcessProvision(ctx context.Context, db *gorm.DB, baseDomain string) (bool, error) {
	processed := false
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var request ProvisionRequest
		err := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Where("status='PENDING'").Order("created_at,id").Take(&request).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		processed = true
		base := baseDomain // Compatibility for requests queued before migration 007.
		if request.BaseDomain != nil {
			base = *request.BaseDomain
		}
		base, err = domainprovision.NewSchoolBase(base)
		if err != nil {
			return err
		}
		tenant, provisionErr := tenancy.Provision(ctx, tx, tenancy.ProvisionInput{Slug: request.Slug, Name: request.Name, BaseDomain: base, Operator: request.OperatorID.String()}, func(scoped *gorm.DB, _ tenancy.Tenant) error {
			if request.PasswordHash == nil {
				return saas.ErrInvalid
			}
			return identity.BootstrapHashed(scoped, "Quản trị trường", request.AdminAccount, *request.PasswordHash)
		})
		update := map[string]any{"password_hash": nil, "updated_at": time.Now().UTC()}
		action := "TENANT_PROVISION_SUCCEEDED"
		var tenantID any
		if provisionErr != nil {
			update["status"] = "FAILED"
			update["error_code"] = "PROVISION_FAILED"
			action = "TENANT_PROVISION_FAILED"
		} else {
			update["status"] = "SUCCEEDED"
			update["tenant_id"] = tenant.ID
			tenantID = tenant.ID
		}
		if err := tx.Model(&ProvisionRequest{}).Where("id=?", request.ID).Updates(update).Error; err != nil {
			return err
		}
		return tx.Exec(`INSERT INTO platform.operator_audits(id,operator_id,tenant_id,action,operation_id) VALUES(?,?,?,?,?)`, uuid.New(), request.OperatorID, tenantID, action, request.ID).Error
	})
	return processed, err
}

type StatusInput struct {
	Status         string `json:"status"`
	ExpectedStatus string `json:"expectedStatus"`
}

func (s *Service) SetTenantStatus(ctx context.Context, p Principal, id uuid.UUID, in StatusInput) error {
	if id == uuid.Nil || !validStatus(in.Status) || !validStatus(in.ExpectedStatus) {
		return saas.ErrInvalid
	}
	return s.DB.WithContext(ctx).Exec(`SELECT platform.console_set_tenant_status(?,?,?,?)`, id, in.ExpectedStatus, in.Status, p.Session.ID).Error
}
func validStatus(s string) bool { return s == "ACTIVE" || s == "SUSPENDED" }

func (s *Service) Plans(ctx context.Context) ([]Plan, error) {
	plans := []Plan{}
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Order("code").Find(&plans).Error; err != nil {
			return err
		}
		type limit struct {
			PlanID    uuid.UUID
			Resource  string
			MaxAmount int64
		}
		type feature struct {
			PlanID  uuid.UUID
			Feature string
			Enabled bool
		}
		var limits []limit
		var features []feature
		var prices []struct {
			PlanID    uuid.UUID
			Cycle     string
			AmountVnd int64
		}
		if err := tx.Table("platform.plan_prices").Where("active").Find(&prices).Error; err != nil {
			return err
		}
		if err := tx.Table("platform.plan_limits").Find(&limits).Error; err != nil {
			return err
		}
		if err := tx.Table("platform.plan_features").Find(&features).Error; err != nil {
			return err
		}
		var usage []struct {
			PlanID uuid.UUID
			Total  int64
		}
		if err := tx.Table("platform.tenant_subscriptions").Select("plan_id, count(*) AS total").Group("plan_id").Find(&usage).Error; err != nil {
			return err
		}
		for i := range plans {
			for _, u := range usage {
				if u.PlanID == plans[i].ID {
					plans[i].TenantCount = u.Total
				}
			}
			plans[i].Limits = map[string]int64{}
			plans[i].Features = map[string]bool{}
			plans[i].Prices = map[string]int64{}
			for _, price := range prices {
				if price.PlanID == plans[i].ID {
					plans[i].Prices[price.Cycle] = price.AmountVnd
				}
			}
			for _, l := range limits {
				if l.PlanID == plans[i].ID {
					plans[i].Limits[l.Resource] = l.MaxAmount
				}
			}
			for _, f := range features {
				if f.PlanID == plans[i].ID {
					plans[i].Features[f.Feature] = f.Enabled
				}
			}
		}
		return nil
	})
	return plans, err
}
