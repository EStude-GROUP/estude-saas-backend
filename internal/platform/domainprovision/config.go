// Package domainprovision reconciles registered school hostnames with Cloudflare
// DNS and Vercel. Only the provisioner receives provider credentials.
package domainprovision

import (
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
)

type Config struct {
	Enabled                           bool
	ZoneID, ZoneName, CloudflareToken string
	VercelToken, ProjectID, TeamID    string
	CNAMETarget                       string
	Proxied                           bool
}

// NewSchoolBase keeps local development local, but uses the managed zone for
// new remote schools. BASE_DOMAIN and saved defaults may predate automation and
// still contain an extra label such as saas; existing mappings are not changed.
func NewSchoolBase(base string) (string, error) {
	base, err := tenancy.BaseDomain(base)
	if err != nil || os.Getenv("DOMAIN_AUTO_ENABLED") != "true" || base == "localhost" {
		return base, err
	}
	zone, err := tenancy.BaseDomain(os.Getenv("DOMAIN_ZONE_NAME"))
	if err != nil || zone == "localhost" {
		return "", errors.New("domain automation requires a valid DOMAIN_ZONE_NAME")
	}
	return zone, nil
}

func FromEnv() (Config, error) {
	c := Config{Enabled: os.Getenv("DOMAIN_AUTO_ENABLED") == "true", ZoneID: os.Getenv("CLOUDFLARE_ZONE_ID"), ZoneName: os.Getenv("DOMAIN_ZONE_NAME"), CloudflareToken: os.Getenv("CLOUDFLARE_API_TOKEN"), VercelToken: os.Getenv("VERCEL_ACCESS_TOKEN"), ProjectID: os.Getenv("VERCEL_PROJECT_ID"), TeamID: os.Getenv("VERCEL_TEAM_ID"), CNAMETarget: os.Getenv("VERCEL_CNAME_TARGET"), Proxied: os.Getenv("CLOUDFLARE_DNS_PROXIED") != "false"}
	if !c.Enabled {
		return c, nil
	}
	zone, err := tenancy.BaseDomain(c.ZoneName)
	if err != nil || zone == "localhost" || c.ZoneID == "" || c.CloudflareToken == "" || c.VercelToken == "" || c.ProjectID == "" {
		return c, errors.New("domain automation requires DOMAIN_ZONE_NAME, CLOUDFLARE_ZONE_ID, CLOUDFLARE_API_TOKEN, VERCEL_PROJECT_ID and VERCEL_ACCESS_TOKEN")
	}
	c.ZoneName = zone
	if c.CNAMETarget != "" {
		if _, err := tenancy.BaseDomain(c.CNAMETarget); err != nil {
			return c, errors.New("invalid VERCEL_CNAME_TARGET")
		}
	}
	return c, nil
}

type Client struct {
	Config Config
	HTTP   *http.Client
}

func New(c Config) *Client {
	return &Client{Config: c, HTTP: &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (c *Client) validHost(host string) bool {
	if !c.hostInZone(host) {
		return false
	}
	// Orange-cloud defaults rely on Universal SSL, which covers one label.
	return !c.Config.Proxied || !strings.Contains(strings.TrimSuffix(host, "."+c.Config.ZoneName), ".")
}

func (c *Client) hostInZone(host string) bool {
	if host == "" || !strings.HasSuffix(host, "."+c.Config.ZoneName) {
		return false
	}
	if _, err := tenancy.Hostname(host); err != nil {
		return false
	}
	return true
}
