package domainprovision

import "testing"

func TestNewSchoolBase(t *testing.T) {
	for _, tc := range []struct {
		name, base, enabled, zone, want string
		invalid                         bool
	}{
		{name: "legacy environment default", base: "saas.example.test", enabled: "true", zone: "example.test", want: "example.test"},
		{name: "normalized managed zone", base: "saas.example.test", enabled: "true", zone: " Example.Test. ", want: "example.test"},
		{name: "local development", base: "localhost", enabled: "true", zone: "example.test", want: "localhost"},
		{name: "manual DNS", base: "saas.example.test", enabled: "false", want: "saas.example.test"},
		{name: "missing managed zone", base: "saas.example.test", enabled: "true", invalid: true},
		{name: "local managed zone", base: "saas.example.test", enabled: "true", zone: "localhost", invalid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("DOMAIN_AUTO_ENABLED", tc.enabled)
			t.Setenv("DOMAIN_ZONE_NAME", tc.zone)
			got, err := NewSchoolBase(tc.base)
			if (err != nil) != tc.invalid || got != tc.want {
				t.Fatalf("base=%q error=%v; want %q invalid=%v", got, err, tc.want, tc.invalid)
			}
		})
	}
}
