package billing

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestLookupContact(t *testing.T) {
	for input, want := range map[string]string{
		" Buyer@Example.com ": "email:buyer@example.com",
		"0901 234 567":        "phone:0901234567",
		"+84 901234567":       "phone:0901234567",
		"0084901234567":       "phone:0901234567",
	} {
		got, err := LookupContact(input)
		if err != nil || got != want {
			t.Fatalf("%q: %q %v", input, got, err)
		}
	}
	for _, input := range []string{"", "123", "*", "0901%", "Buyer <buyer@example.com>", "a@example.com\nBcc: b@example.com"} {
		if _, err := LookupContact(input); err == nil {
			t.Fatalf("accepted %q", input)
		}
	}
}

func TestResumeTokenIsScopedExpiringAndPreservesOriginal(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	s := &Service{LookupSecret: strings.Repeat("lookup-secret", 3), Now: func() time.Time { return now }}
	original := strings.Repeat("original", 4)
	order := Order{ID: uuid.New(), OrderCode: 123, Kind: "NEW", AccessTokenHash: hashToken(original)}
	expires := now.Add(time.Hour).Unix()
	token := "r." + fmt.Sprint(expires) + "." + s.resumeSignature(order, fmt.Sprint(expires))
	if !s.orderTokenMatches(order, token) || !s.orderTokenMatches(order, original) {
		t.Fatal("valid token rejected")
	}
	other := order
	other.ID = uuid.New()
	if s.orderTokenMatches(other, token) || s.orderTokenMatches(order, token+"x") {
		t.Fatal("cross-order or tampered token accepted")
	}
	other = order
	other.Kind = "RENEW"
	if s.orderTokenMatches(other, token) {
		t.Fatal("recovery used on school renewal")
	}
	s.Now = func() time.Time { return time.Unix(expires, 0) }
	if s.orderTokenMatches(order, token) {
		t.Fatal("expired token accepted")
	}
	if !s.orderTokenMatches(order, original) {
		t.Fatal("original return link invalidated")
	}
}
