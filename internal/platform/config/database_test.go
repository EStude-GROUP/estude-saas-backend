package config

import (
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

func cleanDatabaseEnvironment(t *testing.T) {
	t.Helper()
	t.Setenv("DATABASE_ROLE_MODE", "separate")
	for _, prefix := range []string{"", "WORKER_", "DISPATCHER_", "CONTROL_", "MIGRATION_"} {
		for _, field := range []string{"URL", "HOST", "PORT", "NAME", "SSLMODE", "USER", "PASSWORD"} {
			t.Setenv(prefix+"DATABASE_"+field, "")
		}
	}
	t.Setenv("DATABASE_HOST", "localhost")
	t.Setenv("DATABASE_PORT", "55431")
	t.Setenv("DATABASE_NAME", "school db?#%/học")
	t.Setenv("DATABASE_SSLMODE", "disable")
}

func TestDatabaseDSNSingleLocalAccount(t *testing.T) {
	cleanDatabaseEnvironment(t)
	t.Setenv("APP_ENV", "development")
	t.Setenv("DATABASE_ROLE_MODE", "single")
	t.Setenv("DATABASE_USER", "local-owner")
	t.Setenv("DATABASE_PASSWORD", "local p@ss:/?#%&='\\ học")
	t.Setenv("CONTROL_DATABASE_USER", "estude_control")
	t.Setenv("CONTROL_DATABASE_PASSWORD", "control-only")
	for _, prefix := range []string{"", "WORKER_", "DISPATCHER_", "MIGRATION_"} {
		if prefix != "" {
			t.Setenv(prefix+"DATABASE_URL", "postgres://obsolete-user:obsolete-password@elsewhere/old")
		}
		dsn, err := DatabaseDSN(prefix)
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := pgx.ParseConfig(dsn)
		if err != nil || parsed.User != "local-owner" || parsed.Password != os.Getenv("DATABASE_PASSWORD") || parsed.Host != "localhost" {
			t.Fatal("single mode did not use the common account and connection")
		}
	}
	dsn, err := DatabaseDSN("CONTROL_")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := pgx.ParseConfig(dsn)
	if err != nil || parsed.User != "estude_control" || parsed.Password != "control-only" {
		t.Fatal("single mode changed the independent control login")
	}
}

func TestDatabaseDSNRejectsSingleAccountOutsideDevelopment(t *testing.T) {
	for _, environment := range []string{"production", "staging"} {
		t.Run(environment, func(t *testing.T) {
			cleanDatabaseEnvironment(t)
			t.Setenv("APP_ENV", environment)
			t.Setenv("DATABASE_ROLE_MODE", "single")
			for _, prefix := range []string{"", "WORKER_", "DISPATCHER_", "CONTROL_", "MIGRATION_"} {
				t.Setenv(prefix+"DATABASE_URL", "postgres://private:secret@elsewhere/database")
				if _, err := DatabaseDSN(prefix); err == nil || strings.Contains(err.Error(), "secret") {
					t.Fatal("single mode bypassed environment validation or exposed credentials")
				}
			}
		})
	}
	t.Setenv("DATABASE_ROLE_MODE", "invalid-private-value")
	if _, err := DatabaseDSN(""); err == nil || strings.Contains(err.Error(), "invalid-private-value") {
		t.Fatal("invalid database mode was accepted or echoed")
	}
}

func TestDatabaseDSNPreservesCredentialsAndRoleIsolation(t *testing.T) {
	cleanDatabaseEnvironment(t)
	password := "p@ss:/?#%&='\\ học"
	for _, prefix := range []string{"", "WORKER_", "DISPATCHER_", "CONTROL_", "MIGRATION_"} {
		t.Setenv(prefix+"DATABASE_USER", prefix+"user@local")
		t.Setenv(prefix+"DATABASE_PASSWORD", password+prefix)
	}
	for _, prefix := range []string{"", "WORKER_", "DISPATCHER_", "CONTROL_", "MIGRATION_"} {
		t.Run(prefix+"database", func(t *testing.T) {
			dsn, err := DatabaseDSN(prefix)
			if err != nil {
				t.Fatal(err)
			}
			parsed, err := pgx.ParseConfig(dsn)
			if err != nil {
				t.Fatal("generated DSN could not be parsed")
			}
			if parsed.Host != "localhost" || parsed.Port != 55431 || parsed.Database != os.Getenv("DATABASE_NAME") || parsed.User != prefix+"user@local" || parsed.Password != password+prefix {
				t.Fatal("connection fields did not round trip through pgx")
			}
		})
	}
	for _, prefix := range []string{"WORKER_", "DISPATCHER_", "CONTROL_", "MIGRATION_"} {
		t.Setenv(prefix+"DATABASE_USER", "")
		if _, err := DatabaseDSN(prefix); err == nil {
			t.Fatal("missing role user fell back to API credentials")
		}
	}
}

func TestDatabaseDSNOverridesAndLegacyURLs(t *testing.T) {
	cleanDatabaseEnvironment(t)
	t.Setenv("CONTROL_DATABASE_HOST", "2001:db8::1")
	t.Setenv("CONTROL_DATABASE_PORT", "5433")
	t.Setenv("CONTROL_DATABASE_NAME", "control")
	t.Setenv("CONTROL_DATABASE_USER", "operator")
	t.Setenv("CONTROL_DATABASE_PASSWORD", "secret")
	t.Setenv("CONTROL_DATABASE_SSLMODE", "verify-full")
	dsn, err := DatabaseDSN("CONTROL_")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := pgx.ParseConfig(dsn)
	if err != nil || parsed.Host != "2001:db8::1" || parsed.Port != 5433 || parsed.Database != "control" || parsed.TLSConfig == nil || parsed.TLSConfig.InsecureSkipVerify {
		t.Fatal("role overrides or TLS verification were lost")
	}
	for _, prefix := range []string{"", "WORKER_", "DISPATCHER_", "CONTROL_", "MIGRATION_"} {
		legacy := "postgres://legacy/" + prefix + "database?sslmode=disable"
		t.Setenv(prefix+"DATABASE_URL", legacy)
		if got, err := DatabaseDSN(prefix); err != nil || got != legacy {
			t.Fatal("legacy role URL lost precedence")
		}
	}
	t.Setenv("WORKER_DATABASE_URL", "")
	if got, err := DatabaseDSN("WORKER_"); err != nil || got != os.Getenv("DATABASE_URL") {
		t.Fatal("legacy worker DATABASE_URL no longer works")
	}
	t.Setenv("CONTROL_DATABASE_URL", "")
	t.Setenv("CONTROL_DATABASE_USER", "")
	if _, err := DatabaseDSN("CONTROL_"); err == nil {
		t.Fatal("control fell back to the API URL")
	}
}

func TestDatabaseDSNSharedRuntimePasswordKeepsRoleUsers(t *testing.T) {
	for _, prefix := range []string{"WORKER_", "DISPATCHER_", "CONTROL_", "MIGRATION_"} {
		t.Run(prefix, func(t *testing.T) {
			cleanDatabaseEnvironment(t)
			t.Setenv("DATABASE_USER", "api")
			t.Setenv("DATABASE_PASSWORD", "shared p@ss:/?#%&='\\ học")
			t.Setenv(prefix+"DATABASE_USER", "restricted-role")
			dsn, err := DatabaseDSN(prefix)
			if err != nil {
				t.Fatal(err)
			}
			parsed, err := pgx.ParseConfig(dsn)
			if err != nil || parsed.User != "restricted-role" {
				t.Fatal("shared password changed the role user")
			}
			want := ""
			if prefix == "WORKER_" || prefix == "DISPATCHER_" {
				want = os.Getenv("DATABASE_PASSWORD")
			}
			if parsed.Password != want {
				t.Fatal("runtime password sharing crossed its configured boundary")
			}
			t.Setenv(prefix+"DATABASE_PASSWORD", "explicit-role-password")
			dsn, err = DatabaseDSN(prefix)
			if err != nil {
				t.Fatal(err)
			}
			parsed, err = pgx.ParseConfig(dsn)
			if err != nil || parsed.Password != "explicit-role-password" {
				t.Fatal("role-specific password lost precedence")
			}
		})
	}
}

func TestDatabaseDSNRejectsInvalidSettingsWithoutLeakingValues(t *testing.T) {
	for _, tc := range []struct{ field, value string }{
		{"PORT", "0"}, {"PORT", "65536"}, {"PORT", "not-a-port-secret"},
		{"SSLMODE", "invalid-mode-secret"}, {"HOST", ""}, {"NAME", ""}, {"USER", ""},
	} {
		t.Run(tc.field+tc.value, func(t *testing.T) {
			cleanDatabaseEnvironment(t)
			t.Setenv("DATABASE_USER", "api")
			t.Setenv("DATABASE_PASSWORD", "private-password")
			t.Setenv("DATABASE_"+tc.field, tc.value)
			_, err := DatabaseDSN("")
			if err == nil {
				t.Fatal("invalid connection setting was accepted")
			}
			if strings.Contains(err.Error(), "private-password") || strings.Contains(err.Error(), "-secret") {
				t.Fatal("validation error exposed environment values")
			}
		})
	}
}

func TestSplitDatabaseRuntimeConfiguration(t *testing.T) {
	cleanDatabaseEnvironment(t)
	t.Setenv("APP_ENV", "production")
	t.Setenv("JWT_ACCESS_SECRET", strings.Repeat("j", 32))
	t.Setenv("PLATFORM_JWT_SECRET", strings.Repeat("p", 32))
	t.Setenv("AUTH_OTP_SECRET", strings.Repeat("o", 32))
	t.Setenv("METRICS_TOKEN", strings.Repeat("m", 32))
	t.Setenv("COOKIE_SECURE", "true")
	t.Setenv("ALLOW_TENANT_HEADER", "false")
	t.Setenv("CORS_ORIGINS", "")
	t.Setenv("TRUSTED_PROXY_CIDRS", "")
	for _, prefix := range []string{"", "WORKER_", "DISPATCHER_", "CONTROL_"} {
		t.Setenv(prefix+"DATABASE_USER", prefix+"user")
	}
	for _, load := range []func() (Config, error){Load, LoadWorker, LoadDispatcher, LoadControl} {
		if _, err := load(); err == nil {
			t.Fatal("production accepted a split connection with TLS disabled")
		}
	}
	t.Setenv("DATABASE_SSLMODE", "verify-full")
	for _, tc := range []struct {
		load func() (Config, error)
		user string
	}{{Load, "user"}, {LoadWorker, "WORKER_user"}, {LoadDispatcher, "DISPATCHER_user"}, {LoadControl, "CONTROL_user"}} {
		cfg, err := tc.load()
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := pgx.ParseConfig(cfg.DatabaseURL)
		if err != nil || parsed.User != tc.user {
			t.Fatal("runtime selected the wrong database role")
		}
	}
}
