package control

import (
	"strings"
	"testing"
)

func TestNormalizeContact(t *testing.T) {
	s := func(v string) *string { return &v }
	got, err := normalizeContact(SettingsInput{Address: s("  12  Lê Lợi,\n Quy Nhơn "), Phone: s(" 0256 3822 123 "), LoginNotice: s("Nghỉ lễ\t2/9")})
	if err != nil {
		t.Fatal(err)
	}
	if got["address"] != "12 Lê Lợi, Quy Nhơn" || got["phone"] != "0256 3822 123" || got["login_notice"] != "Nghỉ lễ 2/9" {
		t.Fatalf("unexpected %#v", got)
	}
	if got, _ := normalizeContact(SettingsInput{}); len(got) != 0 {
		t.Fatalf("nil fields must keep stored values: %#v", got)
	}
	if got, _ := normalizeContact(SettingsInput{LoginNotice: s("")}); got["login_notice"] != "" || len(got) != 1 {
		t.Fatalf("empty string clears: %#v", got)
	}
	for _, bad := range []SettingsInput{
		{Phone: s("call me")},
		{Phone: s(strings.Repeat("1", 31))},
		{Address: s(strings.Repeat("đ", 256))},
		{LoginNotice: s(strings.Repeat("a", 501))},
	} {
		if _, err := normalizeContact(bad); err == nil {
			t.Fatalf("expected invalid: %#v", bad)
		}
	}
	if _, err := normalizeContact(SettingsInput{LoginNotice: s(strings.Repeat("ê", 500))}); err != nil {
		t.Fatal("500 Vietnamese characters must fit", err)
	}
}
