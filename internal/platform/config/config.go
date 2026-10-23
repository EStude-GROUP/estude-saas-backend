package config

import (
	"errors"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Environment, Address, DatabaseURL, RedisURL, BaseDomain string
	JWTSecret, JWTIssuer, JWTAudience                       string
	OTPSecret                                               string
	CORSOrigins                                             []string
	TrustedProxies                                          []string
	PlatformHost, PlatformJWTSecret                         string
	PortalProxySecret                                       string
	CookieSecure, AllowTenantHeader                         bool
	AccessTTL, SessionTTL                                   time.Duration
}

func Load() (Config, error)           { return load(false, "") }
func LoadControl() (Config, error)    { return load(true, "CONTROL_") }
func LoadWorker() (Config, error)     { return load(false, "WORKER_") }
func LoadDispatcher() (Config, error) { return load(false, "DISPATCHER_") }
func load(control bool, databasePrefix string) (Config, error) {
	c := Config{
		Environment: env("APP_ENV", "development"), Address: env("HTTP_ADDR", ":8090"),
		RedisURL:   env("REDIS_URL", "redis://localhost:6391/0"),
		BaseDomain: strings.ToLower(env("BASE_DOMAIN", "localhost")),
		JWTSecret:  os.Getenv("JWT_ACCESS_SECRET"), JWTIssuer: env("JWT_ISSUER", "estude-saas"),
		OTPSecret:         os.Getenv("AUTH_OTP_SECRET"),
		JWTAudience:       env("JWT_AUDIENCE", "estude-web"),
		CookieSecure:      env("COOKIE_SECURE", "false") == "true",
		AllowTenantHeader: env("ALLOW_TENANT_HEADER", "false") == "true",
		AccessTTL:         15 * time.Minute, SessionTTL: 7 * 24 * time.Hour,
	}
	var err error
	c.DatabaseURL, err = DatabaseDSN(databasePrefix)
	if err != nil {
		return c, err
	}
	if c.Environment == "production" && len(os.Getenv("METRICS_TOKEN")) < 24 {
		return c, errors.New("production METRICS_TOKEN requires at least 24 bytes")
	}
	c.PortalProxySecret = os.Getenv("PORTAL_PROXY_SECRET")
	if c.PortalProxySecret != "" && len(c.PortalProxySecret) < 32 {
		return c, errors.New("PORTAL_PROXY_SECRET requires at least 32 bytes")
	}
	c.PlatformHost = env("PLATFORM_HOST", "platform.localhost")
	c.PlatformJWTSecret = os.Getenv("PLATFORM_JWT_SECRET")
	if control {
		c.JWTSecret = ""
	}
	for _, cidr := range strings.Split(os.Getenv("TRUSTED_PROXY_CIDRS"), ",") {
		if cidr = strings.TrimSpace(cidr); cidr != "" {
			_, network, err := net.ParseCIDR(cidr)
			if err != nil {
				return c, errors.New("TRUSTED_PROXY_CIDRS requires explicit CIDRs")
			}
			ones, _ := network.Mask.Size()
			if ones == 0 {
				return c, errors.New("trusting all proxy addresses is forbidden")
			}
			c.TrustedProxies = append(c.TrustedProxies, cidr)
		}
	}
	for _, origin := range strings.Split(os.Getenv("CORS_ORIGINS"), ",") {
		if v := strings.TrimSpace(origin); v != "" {
			u, err := url.Parse(v)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || strings.Contains(v, "*") {
				return c, errors.New("CORS_ORIGINS must contain exact HTTP(S) origins")
			}
			c.CORSOrigins = append(c.CORSOrigins, v)
		}
	}
	if !control && (len(c.JWTSecret) < 32 || strings.HasPrefix(c.JWTSecret, "replace-with")) {
		return c, errors.New("JWT_ACCESS_SECRET must contain at least 32 bytes")
	}
	if control && (len(c.PlatformJWTSecret) < 32 || strings.HasPrefix(c.PlatformJWTSecret, "replace-with") || c.PlatformJWTSecret == os.Getenv("JWT_ACCESS_SECRET")) {
		return c, errors.New("independent PLATFORM_JWT_SECRET requires at least 32 bytes")
	}
	if c.Environment == "production" {
		if !control && (len(c.OTPSecret) < 32 || strings.HasPrefix(c.OTPSecret, "replace-with") || c.OTPSecret == c.JWTSecret) {
			return c, errors.New("production AUTH_OTP_SECRET requires an independent random secret of at least 32 bytes")
		}
		u, err := url.Parse(c.DatabaseURL)
		if err != nil || u.Query().Get("sslmode") != "verify-full" {
			return c, errors.New("production DATABASE_URL requires sslmode=verify-full")
		}
		for _, origin := range c.CORSOrigins {
			if !strings.HasPrefix(origin, "https://") {
				return c, errors.New("production CORS origins require HTTPS")
			}
		}
	}
	if c.Environment == "production" && (!c.CookieSecure || c.AllowTenantHeader) {
		return c, errors.New("production requires secure cookies and disables tenant headers")
	}
	return c, nil
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func PoolSize() int {
	value, err := strconv.Atoi(env("DATABASE_MAX_CONNECTIONS", "20"))
	if err != nil || value < 1 || value > 100 {
		return 20
	}
	return value
}
