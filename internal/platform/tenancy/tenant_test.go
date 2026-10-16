package tenancy

import (
	"github.com/google/uuid"
	"testing"
)

func TestTenantIdentifiersCannotBecomeSQL(t *testing.T) {
	for _, slug := range []string{"public", "platform", "admin", "x';DROP SCHEMA public;--", "foo.bar", "Foo", "a", "foo-", "-foo", "tenant_name"} {
		if ValidSlug(slug) {
			t.Errorf("accepted invalid/reserved slug %q", slug)
		}
	}
	if !ValidSlug("school-one") {
		t.Fatal("rejected valid slug")
	}
	id := uuid.MustParse("8799e3c4-cc43-42a4-9e14-bebba0cce255")
	if Schema(id) != "tenant_8799e3c4cc4342a49e14bebba0cce255" || Role(id) != Schema(id) {
		t.Fatal("schema must derive only from UUID")
	}
}
func TestHostNormalizationAndSpoofing(t *testing.T) {
	host, err := Hostname("ADMIN.School.Localhost:8091")
	if err != nil || host != "admin.school.localhost" {
		t.Fatalf("unexpected normalization: %s %v", host, err)
	}
	for _, host := range []string{"", "admin.a.localhost,admin.b.localhost", "admin.a.localhost/path", "a..localhost", "a.localhost@evil.com", "a\n.localhost"} {
		if _, err := Hostname(host); err == nil {
			t.Errorf("accepted hostile host %q", host)
		}
	}
}
