package config

import (
	"strings"
	"testing"
)

func TestProductionConfigurationRejectsUnsafeModes(t *testing.T) {
	t.Setenv("DATABASE_ROLE_MODE", "separate")
	t.Setenv("DATABASE_URL", "postgres://example/test?sslmode=verify-full")
	t.Setenv("JWT_ACCESS_SECRET", strings.Repeat("s", 32))
	t.Setenv("APP_ENV", "production")
	t.Setenv("METRICS_TOKEN", strings.Repeat("m", 32))
	t.Setenv("AUTH_OTP_SECRET", strings.Repeat("o", 32))
	t.Setenv("COOKIE_SECURE", "false")
	t.Setenv("ALLOW_TENANT_HEADER", "false")
	if _, err := Load(); err == nil {
		t.Fatal("production accepted insecure cookies")
	}
	t.Setenv("COOKIE_SECURE", "true")
	t.Setenv("ALLOW_TENANT_HEADER", "true")
	if _, err := Load(); err == nil {
		t.Fatal("production accepted client tenant override")
	}
	t.Setenv("ALLOW_TENANT_HEADER", "false")
	t.Setenv("CORS_ORIGINS", "https://*.example.com")
	if _, err := Load(); err == nil {
		t.Fatal("accepted wildcard credential origin")
	}
	t.Setenv("CORS_ORIGINS", "")
	t.Setenv("JWT_ACCESS_SECRET", "replace-with-a-unique-random-secret-at-least-32-bytes")
	if _, err := Load(); err == nil {
		t.Fatal("accepted known template JWT secret")
	}
	t.Setenv("JWT_ACCESS_SECRET", strings.Repeat("s", 32))
	if _, err := Load(); err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"", strings.Repeat("s", 32), "replace-with-a-unique-otp-secret-at-least-32-bytes"} {
		t.Setenv("AUTH_OTP_SECRET", secret)
		if _, err := Load(); err == nil {
			t.Fatal("production accepted missing or shared OTP key")
		}
	}
}

func TestProxyCORSAndIndependentControlConfiguration(t *testing.T) {
	t.Setenv("DATABASE_ROLE_MODE", "separate")
	t.Setenv("APP_ENV", "development")
	t.Setenv("DATABASE_URL", "postgres://example/test")
	t.Setenv("JWT_ACCESS_SECRET", strings.Repeat("s", 32))
	for _, value := range []string{"0.0.0.0/0", "::/0", "not-a-cidr"} {
		t.Setenv("TRUSTED_PROXY_CIDRS", value)
		if _, err := Load(); err == nil {
			t.Fatalf("trusted unsafe proxy %s", value)
		}
	}
	t.Setenv("TRUSTED_PROXY_CIDRS", "10.1.0.0/16")
	t.Setenv("CORS_ORIGINS", "https://example.test/path")
	if _, err := Load(); err == nil {
		t.Fatal("accepted origin path")
	}
	t.Setenv("CORS_ORIGINS", "")
	t.Setenv("CONTROL_DATABASE_URL", "postgres://control/test")
	t.Setenv("PLATFORM_JWT_SECRET", strings.Repeat("p", 32))
	t.Setenv("JWT_ACCESS_SECRET", "")
	cfg, err := LoadControl()
	if err != nil || cfg.JWTSecret != "" {
		t.Fatal("control required school secret", err)
	}
	t.Setenv("JWT_ACCESS_SECRET", strings.Repeat("p", 32))
	if _, err := LoadControl(); err == nil {
		t.Fatal("shared platform/school key accepted")
	}
}
