package tenancy

import (
	"strings"
	"testing"
)

func TestPortalDomains(t *testing.T) {
	for _, base := range []string{"localhost", "estude.vn", "schools.example.co.uk"} {
		domains, err := PortalDomains("nguyen-trai", base)
		if err != nil || len(domains) != 4 || domains["admin"] != "admin-nguyen-trai."+base {
			t.Fatalf("invalid domains for %q: %v %v", base, domains, err)
		}
	}
	base, err := BaseDomain(" EStude.VN. ")
	if err != nil || base != "estude.vn" {
		t.Fatal("domain normalization", base, err)
	}
	for _, invalid := range []string{"", "example", "https://estude.vn", "estude.vn:443", "estude.vn/path", "*.estude.vn", "127.0.0.1", "[::1]", "a..vn", "evil@estude.vn", "a_b.vn", strings.Repeat("x", 64) + ".vn"} {
		if _, err := BaseDomain(invalid); err == nil {
			t.Errorf("accepted invalid base domain %q", invalid)
		}
	}
	base = strings.Repeat("a", 63) + "." + strings.Repeat("b", 63) + "." + strings.Repeat("c", 63) + "." + strings.Repeat("d", 40)
	if _, err := BaseDomain(base); err != nil {
		t.Fatal(err)
	}
	if _, err := PortalDomains(strings.Repeat("s", 50), base); err == nil {
		t.Fatal("generated hostnames exceed DNS maximum")
	}
}
