package billing

import (
	"errors"
	"net"
	"net/url"
	"os"
	"strings"

	"github.com/EStude-IUH/estude-backend/internal/platform/payos"
	"gorm.io/gorm"
)

// NewFromEnv builds the service from PAYOS_CLIENT_ID, PAYOS_API_KEY,
// PAYOS_CHECKSUM_KEY (all required to enable payments) and BILLING_PUBLIC_URL, the
// origin of the sales site that payOS returns buyers to. Without credentials the
// service still serves the catalogue and read-only pages, and refuses to sell.
// needPublicURL is true for the control API, which builds return URLs for new
// schools; the school API takes them from the resolved school host.
func NewFromEnv(db *gorm.DB, production, needPublicURL bool) (*Service, error) {
	s := &Service{DB: db, PortalScheme: "http"}
	if production {
		s.PortalScheme = "https"
	}
	if raw := strings.TrimRight(os.Getenv("BILLING_PUBLIC_URL"), "/"); raw != "" {
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
			return nil, errors.New("BILLING_PUBLIC_URL must be an origin such as https://platform.example.com")
		}
		ip := net.ParseIP(u.Hostname())
		loopback := u.Hostname() == "localhost" || (ip != nil && ip.IsLoopback()) || strings.HasSuffix(u.Hostname(), ".localhost")
		if u.Scheme != "https" && !(u.Scheme == "http" && loopback && !production) {
			return nil, errors.New("BILLING_PUBLIC_URL must use HTTPS")
		}
		s.PublicURL = raw
	}
	cfg, ok := payos.ConfigFromEnv()
	if !ok {
		return s, nil
	}
	if s.PublicURL == "" && needPublicURL {
		return nil, errors.New("BILLING_PUBLIC_URL is required when payOS credentials are set")
	}
	client, err := payos.New(cfg, nil)
	if err != nil {
		return nil, err
	}
	s.Gateway = client
	return s, nil
}
