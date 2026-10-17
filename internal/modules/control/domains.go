package control

import (
	"context"

	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"gorm.io/gorm"
)

type DomainSettings struct {
	BaseDomain string `json:"baseDomain"`
	Revision   int64  `json:"revision"`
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
	return DomainSettings{BaseDomain: base, Revision: row.Revision}, err
}

func (s *Service) DomainSettings(ctx context.Context) (DomainSettings, error) {
	return s.domainSettings(s.DB.WithContext(ctx))
}

func (s *Service) SetDomainSettings(ctx context.Context, p Principal, in DomainSettingsInput) error {
	base, err := tenancy.BaseDomain(in.BaseDomain)
	if err != nil || in.ExpectedRevision < 0 {
		return saas.ErrInvalid
	}
	return s.DB.WithContext(ctx).Exec(`SELECT platform.console_set_domain_settings(?,?,?)`, base, in.ExpectedRevision, p.Session.ID).Error
}
