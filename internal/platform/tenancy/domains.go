package tenancy

import (
	"net"
	"strings"
)

// BaseDomain accepts a DNS name, without a scheme, port, path or wildcard.
// localhost is supported for the existing local development portals.
func BaseDomain(value string) (string, error) {
	value = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(value)), ".")
	host, err := Hostname(value)
	if err != nil || strings.Contains(value, ":") || net.ParseIP(host) != nil || (host != "localhost" && !strings.Contains(host, ".")) {
		return "", ErrUnavailable
	}
	return host, nil
}

func PortalDomains(slug, base string) (map[string]string, error) {
	if !ValidSlug(slug) {
		return nil, ErrUnavailable
	}
	base, err := BaseDomain(base)
	if err != nil {
		return nil, err
	}
	domains := make(map[string]string, 4)
	for _, portal := range []string{"admin", "teacher", "student", "parent"} {
		host, err := Hostname(portal + "-" + slug + "." + base)
		if err != nil {
			return nil, err
		}
		domains[portal] = host
	}
	return domains, nil
}
