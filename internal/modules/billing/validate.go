package billing

import (
	"errors"
	"net/mail"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/EStude-IUH/estude-backend/internal/platform/security"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
)

var (
	ErrNotFound          = errors.New("billing: order not found")
	ErrSlugTaken         = errors.New("billing: school address unavailable")
	ErrPendingExists     = errors.New("billing: an open order already exists")
	ErrIdempotency       = errors.New("billing: idempotency key reused with different parameters")
	ErrDowngrade         = errors.New("billing: downgrade is not available online")
	ErrGateway           = errors.New("billing: payment provider unavailable")
	ErrNotConfigured     = errors.New("billing: payments are not configured")
	ErrPaymentRequired   = errors.New("billing: payment must be confirmed before school setup")
	ErrLookupUnavailable = errors.New("billing: order lookup is not configured")
)

var (
	accountPattern = regexp.MustCompile(`^[a-z0-9._-]{3,50}$`)
	phonePattern   = regexp.MustCompile(`^[0-9+ ().-]{8,20}$`)
	idemPattern    = regexp.MustCompile(`^[A-Za-z0-9._:-]{16,100}$`)
)

func cleanText(value string, min, max int) (string, bool) {
	value = strings.TrimSpace(value)
	n := utf8.RuneCountInString(value)
	if n < min || n > max {
		return "", false
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return "", false
		}
	}
	return value, true
}

// Contact is the buyer information stored with every order.
type Contact struct{ Name, Email, Phone string }

func (c *Contact) validate() error {
	var ok bool
	if c.Name, ok = cleanText(c.Name, 2, 120); !ok {
		return saas.ErrInvalid
	}
	c.Email = strings.ToLower(strings.TrimSpace(c.Email))
	address, err := mail.ParseAddress(c.Email)
	if err != nil || address.Address != c.Email || len(c.Email) > 254 || strings.ContainsAny(c.Email, " <>") {
		return saas.ErrInvalid
	}
	c.Phone = strings.TrimSpace(c.Phone)
	if c.Phone != "" && !phonePattern.MatchString(c.Phone) {
		return saas.ErrInvalid
	}
	return nil
}

// NewSchool is the information needed to create a school after payment.
type NewSchool struct{ Name, Slug, AdminAccount, AdminPassword string }

func (n *NewSchool) validate() error {
	var ok bool
	if n.Name, ok = cleanText(n.Name, 2, 150); !ok {
		return saas.ErrInvalid
	}
	n.Slug = strings.ToLower(strings.TrimSpace(n.Slug))
	if !tenancy.ValidSlug(n.Slug) {
		return saas.ErrInvalid
	}
	n.AdminAccount = strings.ToLower(strings.TrimSpace(n.AdminAccount))
	if !accountPattern.MatchString(n.AdminAccount) || !security.ValidPassword(n.AdminPassword) {
		return saas.ErrInvalid
	}
	return nil
}

func validCycle(cycle string) bool { return cycle == "MONTH" || cycle == "YEAR" }
