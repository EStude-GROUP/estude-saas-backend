package control

import (
	"context"
	"github.com/google/uuid"
	"os"

	"github.com/EStude-IUH/estude-backend/internal/platform/domainprovision"
	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"gorm.io/gorm"
)

type DomainSettings struct {
	BaseDomain           string `json:"baseDomain"`
	Revision             int64  `json:"revision"`
	AutomationEnabled    bool   `json:"automationEnabled"`
	AutomationBaseDomain string `json:"automationBaseDomain,omitempty"`
}

type DomainSettingsInput struct {
	BaseDomain       string `json:"baseDomain"`
	ExpectedRevision int64  `json:"expectedRevision"`
}

func (s *Service) domainSettings(tx *gorm.DB) (DomainSettings, error) {
	var row struct {
		BaseDomain *string
		Revision   int64
	}
	q := tx.Table("platform.domain_settings").Where("id='current'")
	if err := q.Take(&row).Error; err != nil {
		return DomainSettings{}, err
	}
	base := s.DefaultBaseDomain
	if base == "" {
		base = "localhost"
	}
	if row.BaseDomain != nil {
		base = *row.BaseDomain
	}
	base, err := tenancy.BaseDomain(base)
	if err != nil {
		return DomainSettings{}, err
	}
	base, err = domainprovision.NewSchoolBase(base)
	if err != nil {
		return DomainSettings{}, err
	}
	settings := DomainSettings{BaseDomain: base, Revision: row.Revision, AutomationEnabled: os.Getenv("DOMAIN_AUTO_ENABLED") == "true"}
	if settings.AutomationEnabled {
		// A legacy default may still contain an extra label such as saas.
		// Expose the actual managed zone so explicit conversions use a valid base.
		settings.AutomationBaseDomain, err = tenancy.BaseDomain(os.Getenv("DOMAIN_ZONE_NAME"))
	}
	return settings, err
}

func (s *Service) DomainSettings(ctx context.Context) (DomainSettings, error) {
	return s.domainSettings(s.DB.WithContext(ctx))
}

func (s *Service) SetDomainSettings(ctx context.Context, p Principal, in DomainSettingsInput) error {
	base, err := tenancy.BaseDomain(in.BaseDomain)
	if err != nil || in.ExpectedRevision < 0 || !managedBaseAllowed(base) {
		return saas.ErrInvalid
	}
	return s.DB.WithContext(ctx).Exec(`SELECT platform.console_set_domain_settings(?,?,?)`, base, in.ExpectedRevision, p.Session.ID).Error
}

func managedBaseAllowed(base string) bool {
	if os.Getenv("DOMAIN_AUTO_ENABLED") != "true" || base == "localhost" {
		return true
	}
	zone, err := tenancy.BaseDomain(os.Getenv("DOMAIN_ZONE_NAME"))
	return err == nil && base == zone
}

func (s *Service) RetryDomains(ctx context.Context, p Principal, id uuid.UUID) error {
	return s.DB.WithContext(ctx).Exec(`SELECT platform.console_retry_domains(?,?)`, id, p.Session.ID).Error
}
