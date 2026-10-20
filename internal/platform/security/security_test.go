package security

import (
	"strings"
	"testing"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/platform/config"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

func TestPasswordHashAndVerify(t *testing.T) {
	password := "StrongPassword123!"
	hash, err := HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	if hash == password || !VerifyPassword(hash, password) || VerifyPassword(hash, "wrong") {
		t.Fatal("password verification failed")
	}
	if VerifyPassword("$argon2id$v=19$m=999999999,t=3,p=1$AAAA$AAAA", password) {
		t.Fatal("accepted unsafe hash parameters")
	}
	for _, value := range []string{"short", "nouppercase1!", "NOLOWERCASE1!", "NoDigitHere!", "NoSpecial123", "Space Pass123!"} {
		if ValidPassword(value) {
			t.Errorf("accepted weak password %q", value)
		}
	}
}

func TestDefaultPasswordPolicyIsSeparate(t *testing.T) {
	for _, value := range []string{"111111", "a", strings.Repeat("1", 128)} {
		hash, err := HashDefaultPassword(value)
		if err != nil || !VerifyPassword(hash, value) || VerifyPassword(hash, value+"x") {
			t.Fatalf("default password did not round-trip: %v", err)
		}
		if _, err := HashPassword(value); err == nil {
			t.Fatal("default password policy weakened user-chosen passwords")
		}
	}
	for _, value := range []string{"", " \t\n", strings.Repeat("1", 129)} {
		if _, err := HashDefaultPassword(value); err == nil {
			t.Fatal("accepted blank or oversized default password")
		}
	}
}

func TestJWTRejectsCrossTenantAndUntrustedClaims(t *testing.T) {
	cfg := config.Config{JWTSecret: strings.Repeat("s", 32), JWTIssuer: "test", JWTAudience: "web", AccessTTL: time.Minute}
	tokens := Tokens{Config: cfg}
	tenant, user, session := uuid.New(), uuid.New(), uuid.New()
	value, err := tokens.Issue(tenant, user, session, "ADMIN")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tokens.Parse(value, tenant); err != nil {
		t.Fatal(err)
	}
	if _, err := tokens.Parse(value, uuid.New()); err == nil {
		t.Fatal("accepted cross-tenant token")
	}
	claims, err := tokens.Parse(value, tenant)
	if err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(*Claims){
		func(c *Claims) { c.Issuer = "wrong" }, func(c *Claims) { c.Audience = jwt.ClaimStrings{"wrong"} },
		func(c *Claims) { c.ExpiresAt = jwt.NewNumericDate(time.Now().Add(-time.Minute)) },
		func(c *Claims) { c.ExpiresAt = nil }, func(c *Claims) { c.TokenType = "refresh" }, func(c *Claims) { c.Subject = "not-an-id" },
	} {
		modified := *claims
		mutate(&modified)
		for _, method := range []jwt.SigningMethod{jwt.SigningMethodHS256, jwt.SigningMethodHS384} {
			bad, _ := jwt.NewWithClaims(method, modified).SignedString([]byte(cfg.JWTSecret))
			if _, err := tokens.Parse(bad, tenant); err == nil {
				t.Fatal("accepted invalid claims or algorithm")
			}
		}
	}
}
