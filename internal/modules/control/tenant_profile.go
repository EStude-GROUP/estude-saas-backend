package control

import (
	"context"
	"strings"

	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type TenantProfile struct {
	Name       string `json:"name"`
	Slug       string `json:"slug"`
	BaseDomain string `json:"baseDomain"`
	Revision   int64  `json:"revision"`
}
type TenantProfileInput struct {
	Name             string `json:"name"`
	Slug             string `json:"slug"`
	BaseDomain       string `json:"baseDomain"`
	ExpectedRevision int64  `json:"expectedRevision"`
}

func (s *Service) TenantProfile(ctx context.Context, id uuid.UUID) (TenantProfile, error) {
	var profile TenantProfile
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// One statement gives the profile and its domain mapping a consistent snapshot.
		var row struct {
			Name     string
			Slug     string
			Revision int64
			Hostname string
		}
		if err := tx.Table("platform.tenants t").Select("t.name,t.slug,t.profile_revision AS revision,coalesce(d.hostname,'') AS hostname").Joins("LEFT JOIN platform.tenant_domains d ON d.tenant_id=t.id AND d.portal='admin'").Where("t.id=?", id).Take(&row).Error; err != nil {
			return err
		}
		profile = TenantProfile{Name: row.Name, Slug: row.Slug, Revision: row.Revision}
		for _, prefix := range []string{"admin-" + row.Slug + ".", "admin." + row.Slug + "."} {
			if strings.HasPrefix(row.Hostname, prefix) {
				profile.BaseDomain = strings.TrimPrefix(row.Hostname, prefix)
				break
			}
		}
		return nil
	})
	return profile, err
}
func (s *Service) SetTenantProfile(ctx context.Context, p Principal, id uuid.UUID, in TenantProfileInput) error {
	in.Name = strings.TrimSpace(in.Name)
	base, err := tenancy.BaseDomain(in.BaseDomain)
	if err != nil || id == uuid.Nil || len([]rune(in.Name)) < 2 || len(in.Name) > 150 || in.ExpectedRevision < 0 || !managedBaseAllowed(base) {
		return saas.ErrInvalid
	}
	if _, err := tenancy.PortalDomains(in.Slug, base); err != nil {
		return saas.ErrInvalid
	}
	return s.DB.WithContext(ctx).Exec(`SELECT platform.console_set_tenant_profile(?,?,?,?,?,?)`, id, in.Name, in.Slug, base, in.ExpectedRevision, p.Session.ID).Error
}
