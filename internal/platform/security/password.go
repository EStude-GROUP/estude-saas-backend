package security

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
	"unicode"

	"golang.org/x/crypto/argon2"
)

const DummyHash = "$argon2id$v=19$m=65536,t=3,p=1$MDEyMzQ1Njc4OWFiY2RlZg$A7YdlOgBKtFmMvq/Y6wH/O16zY9/u8gLT8LF0LZ3/gM"

func ValidPassword(value string) bool {
	if len(value) < 8 || len(value) > 128 {
		return false
	}
	var lower, upper, number, special bool
	for _, r := range value {
		if unicode.IsSpace(r) {
			return false
		}
		lower = lower || r >= 'a' && r <= 'z'
		upper = upper || r >= 'A' && r <= 'Z'
		number = number || r >= '0' && r <= '9'
		special = special || !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9')
	}
	return lower && upper && number && special
}

func HashPassword(value string) (string, error) {
	if !ValidPassword(value) {
		return "", fmt.Errorf("password must have 8–128 bytes, uppercase, lowercase, digit and special character")
	}
	return hashPassword(value)
}

// Default passwords are temporary credentials, replaced during first-login setup.
func ValidDefaultPassword(value string) bool {
	return strings.TrimSpace(value) != "" && len(value) <= 128
}

func HashDefaultPassword(value string) (string, error) {
	if !ValidDefaultPassword(value) {
		return "", fmt.Errorf("default password must be nonblank and at most 128 bytes")
	}
	return hashPassword(value)
}

func hashPassword(value string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(value), salt, 3, 65536, 1, 32)
	return fmt.Sprintf("$argon2id$v=19$m=65536,t=3,p=1$%s$%s", base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key)), nil
}

func VerifyPassword(encoded, value string) bool {
	if len(value) > 128 {
		return false
	}
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" || parts[2] != "v=19" {
		return false
	}
	var memory, iterations uint32
	var parallelism uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &iterations, &parallelism); err != nil || memory < 8192 || memory > 262144 || iterations < 1 || iterations > 10 || parallelism < 1 || parallelism > 8 {
		return false
	}
	salt, e1 := base64.RawStdEncoding.DecodeString(parts[4])
	expected, e2 := base64.RawStdEncoding.DecodeString(parts[5])
	if e1 != nil || e2 != nil || len(salt) < 8 || len(salt) > 64 || len(expected) != 32 {
		return false
	}
	actual := argon2.IDKey([]byte(value), salt, iterations, memory, parallelism, uint32(len(expected)))
	return subtle.ConstantTimeCompare(expected, actual) == 1
}

func RandomToken() (string, error) {
	value := make([]byte, 32)
	if _, err := rand.Read(value); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(value), nil
}
func TokenHash(value string) string {
	digest := sha256.Sum256([]byte(value))
	return hex.EncodeToString(digest[:])
}
