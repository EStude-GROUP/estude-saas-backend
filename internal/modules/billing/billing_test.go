package billing

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestOrderStateMachine(t *testing.T) {
	allowed := map[[2]string]bool{
		{StatusPending, StatusPaid}: true, {StatusPending, StatusCancelled}: true, {StatusPending, StatusExpired}: true,
		{StatusCancelled, StatusPaid}: true, {StatusExpired, StatusPaid}: true,
	}
	states := []string{StatusPending, StatusPaid, StatusCancelled, StatusExpired, "BOGUS"}
	for _, from := range states {
		for _, to := range states {
			if got := CanTransition(from, to); got != allowed[[2]string{from, to}] {
				t.Errorf("%s -> %s = %v", from, to, got)
			}
		}
	}
	if CanTransition(StatusPaid, StatusCancelled) || CanTransition(StatusPaid, StatusPending) {
		t.Fatal("PAID is terminal")
	}
}

func TestMapGatewayStatus(t *testing.T) {
	cases := []struct {
		status       string
		amount, paid int64
		want         Action
	}{
		{"PAID", 299000, 299000, ActionSettle},
		{"paid", 299000, 299000, ActionSettle},
		{"PAID", 299000, 100, ActionNone},
		{"UNDERPAID", 299000, 100, ActionNone},
		{"PAID", 0, 0, ActionNone},
		{"CANCELLED", 299000, 0, ActionCancel},
		{"EXPIRED", 299000, 0, ActionExpire},
		{"PENDING", 299000, 0, ActionNone},
		{"PROCESSING", 299000, 0, ActionNone},
		{"", 299000, 0, ActionNone},
	}
	for _, c := range cases {
		if got := MapGatewayStatus(c.status, c.amount, c.paid); got != c.want {
			t.Errorf("%s %d/%d = %v want %v", c.status, c.paid, c.amount, got, c.want)
		}
	}
}

func TestContactValidation(t *testing.T) {
	good := Contact{Name: "Nguyễn Văn A", Email: "A@Example.com", Phone: "0901 234 567"}
	if err := good.validate(); err != nil || good.Email != "a@example.com" {
		t.Fatalf("valid contact rejected: %v %+v", err, good)
	}
	for _, c := range []Contact{
		{Name: "A", Email: "a@example.com"},
		{Name: "Tên", Email: "not-an-email"},
		{Name: "Tên", Email: "Bob <bob@example.com>"},
		{Name: "Tên", Email: "a@example.com", Phone: "abc"},
		{Name: "Tên\x00", Email: "a@example.com"},
	} {
		c := c
		if c.validate() == nil {
			t.Errorf("%+v must be rejected", c)
		}
	}
}

func TestNewSchoolValidation(t *testing.T) {
	good := NewSchool{Name: "Trường Demo", Slug: " Demo-School ", AdminAccount: "Admin.Demo", AdminPassword: "Str0ng-Pass-123!"}
	if err := good.validate(); err != nil || good.Slug != "demo-school" || good.AdminAccount != "admin.demo" {
		t.Fatalf("valid school rejected: %v %+v", err, good)
	}
	for name, bad := range map[string]NewSchool{
		"reserved slug": {Name: "T", Slug: "admin", AdminAccount: "owner01", AdminPassword: "Str0ng-Pass-123!"},
		"slug chars":    {Name: "Tr", Slug: "a_b", AdminAccount: "owner01", AdminPassword: "Str0ng-Pass-123!"},
		"short name":    {Name: "x", Slug: "demo-school", AdminAccount: "owner01", AdminPassword: "Str0ng-Pass-123!"},
		"account":       {Name: "Tr", Slug: "demo-school", AdminAccount: "a b", AdminPassword: "Str0ng-Pass-123!"},
		"weak password": {Name: "Tr", Slug: "demo-school", AdminAccount: "owner01", AdminPassword: "123"},
	} {
		bad := bad
		if bad.validate() == nil {
			t.Errorf("%s must be rejected", name)
		}
	}
}

func TestTokenMatchesIsExact(t *testing.T) {
	token := strings.Repeat("a", 43)
	o := Order{AccessTokenHash: hashToken(token)}
	if !tokenMatches(o, token) {
		t.Fatal("matching token rejected")
	}
	for _, bad := range []string{"", "short", token[:42] + "b", strings.Repeat("a", 200)} {
		if tokenMatches(o, bad) {
			t.Fatalf("%q accepted", bad)
		}
	}
}

func TestOrderCodeIsWithinPayOSRange(t *testing.T) {
	for i := 0; i < 50; i++ {
		code, err := newOrderCode()
		if err != nil || code <= 0 || code > 9007199254740991 {
			t.Fatalf("bad code %d %v", code, err)
		}
	}
}

func TestOrderNeverSerialisesSecrets(t *testing.T) {
	hash := "$argon2id$secret-hash"
	raw, err := json.Marshal(Order{AdminPasswordHash: &hash, AccessTokenHash: "token-hash-value", PayosLinkID: &hash})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "secret-hash") || strings.Contains(string(raw), "token-hash-value") {
		t.Fatalf("secret leaked: %s", raw)
	}
}
