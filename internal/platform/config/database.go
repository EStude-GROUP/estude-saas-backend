package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
)

// SingleDatabaseRole is an explicit local-development choice. Production keeps
// independent restricted runtime roles even when legacy connection URLs are set.
func SingleDatabaseRole() (bool, error) {
	switch env("DATABASE_ROLE_MODE", "separate") {
	case "separate":
		return false, nil
	case "single":
		if env("APP_ENV", "development") != "development" {
			return false, errors.New("DATABASE_ROLE_MODE=single is only supported in development")
		}
		return true, nil
	default:
		return false, errors.New("DATABASE_ROLE_MODE must be separate or single")
	}
}

// DatabaseDSN builds a connection URL from separate environment variables.
// Host, port, name and TLS mode are shared unless overridden for a role.
// Separate mode keeps role users independent; local single mode uses the primary
// connection for application processes and migrations, excluding control.
func DatabaseDSN(prefix string) (string, error) {
	single, err := SingleDatabaseRole()
	if err != nil {
		return "", err
	}
	if single && prefix != "CONTROL_" {
		prefix = ""
	}
	// Keep existing deployments and isolated test fixtures compatible.
	if value := os.Getenv(prefix + "DATABASE_URL"); value != "" {
		return value, nil
	}
	// Older worker deployments pass their restricted login as DATABASE_URL.
	if (prefix == "WORKER_" || prefix == "DISPATCHER_") && os.Getenv(prefix+"DATABASE_USER") == "" {
		if value := os.Getenv("DATABASE_URL"); value != "" {
			return value, nil
		}
	}
	setting := func(key, fallback string) string {
		return env(prefix+"DATABASE_"+key, env("DATABASE_"+key, fallback))
	}
	host, name := setting("HOST", ""), setting("NAME", "")
	user := os.Getenv(prefix + "DATABASE_USER")
	if host == "" || name == "" || user == "" {
		return "", fmt.Errorf("DATABASE_HOST, DATABASE_NAME and %sDATABASE_USER are required (or use %sDATABASE_URL)", prefix, prefix)
	}
	port := setting("PORT", "5432")
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 {
		return "", fmt.Errorf("%sDATABASE_PORT must be between 1 and 65535", prefix)
	}
	sslmode := setting("SSLMODE", "disable")
	switch sslmode {
	case "disable", "allow", "prefer", "require", "verify-ca", "verify-full":
	default:
		return "", fmt.Errorf("%sDATABASE_SSLMODE is invalid", prefix)
	}
	password := os.Getenv(prefix + "DATABASE_PASSWORD")
	if password == "" && (prefix == "WORKER_" || prefix == "DISPATCHER_") {
		password = os.Getenv("DATABASE_PASSWORD")
	}
	u := url.URL{
		Scheme: "postgres",
		Host:   net.JoinHostPort(host, port),
		Path:   "/" + name,
		User:   url.UserPassword(user, password),
	}
	query := url.Values{"sslmode": {sslmode}}
	u.RawQuery = query.Encode()
	return u.String(), nil
}
