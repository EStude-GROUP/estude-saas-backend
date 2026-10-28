package billing

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
)

const lookupPageSize = 20
const resumeLifetime = 24 * time.Hour

// LookupContact accepts a complete email or phone, never a prefix or a pattern.
func LookupContact(value string) (string, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	if strings.Contains(value, "@") {
		address, err := mail.ParseAddress(value)
		if err != nil || address.Address != value || len(value) > 254 || strings.ContainsAny(value, " <>\r\n") {
			return "", saas.ErrInvalid
		}
		return "email:" + value, nil
	}
	if !phonePattern.MatchString(value) {
		return "", saas.ErrInvalid
	}
	var digits strings.Builder
	for _, r := range value {
		if r >= '0' && r <= '9' {
			digits.WriteRune(r)
		}
	}
	phone := digits.String()
	if len(phone) < 8 || len(phone) > 15 {
		return "", saas.ErrInvalid
	}
	if strings.HasPrefix(phone, "0084") && (len(phone) == 13 || len(phone) == 14) {
		phone = "0" + phone[4:]
	} else if strings.HasPrefix(phone, "84") && (len(phone) == 11 || len(phone) == 12) {
		phone = "0" + phone[2:]
	}
	return "phone:" + phone, nil
}

type LookupOrder struct {
	OrderCode        int64     `json:"orderCode"`
	Status           string    `json:"status"`
	FulfilmentStatus string    `json:"fulfilmentStatus"`
	PlanName         string    `json:"planName"`
	Cycle            string    `json:"cycle"`
	Amount           int64     `json:"amount"`
	CreatedAt        time.Time `json:"createdAt"`
}

type LookupResult struct {
	Orders  []LookupOrder `json:"orders"`
	HasMore bool          `json:"hasMore"`
}

func contactCondition(key string) string {
	if strings.HasPrefix(key, "email:") {
		return "platform.billing_lookup_contact(o.contact_email)=?"
	}
	return "o.contact_phone<>'' AND platform.billing_lookup_contact(o.contact_phone)=?"
}

func (s *Service) LookupOrders(ctx context.Context, contact string, page int) (LookupResult, error) {
	key, err := LookupContact(contact)
	if err != nil || page < 0 || page > 1000 {
		return LookupResult{}, saas.ErrInvalid
	}
	out := LookupResult{Orders: []LookupOrder{}}
	err = s.DB.WithContext(ctx).Table("platform.billing_orders o").
		Select("o.order_code,o.status,o.fulfilment_status,p.name AS plan_name,o.cycle,o.amount,o.created_at").
		Joins("JOIN platform.plans p ON p.id=o.plan_id").Where("o.kind='NEW'").Where(contactCondition(key), key).
		Order("o.created_at DESC,o.id DESC").Offset(page * lookupPageSize).Limit(lookupPageSize + 1).Scan(&out.Orders).Error
	if err != nil {
		return LookupResult{}, err
	}
	out.HasMore = len(out.Orders) > lookupPageSize
	if out.HasMore {
		out.Orders = out.Orders[:lookupPageSize]
	}
	return out, nil
}

type ResumedOrder struct {
	OrderCode   int64     `json:"orderCode"`
	AccessToken string    `json:"accessToken"`
	ExpiresAt   time.Time `json:"expiresAt"`
}

// ResumeOrder issues a separate capability; returning to a lost checkout must
// not invalidate the original payOS return link or another browser tab.
func (s *Service) ResumeOrder(ctx context.Context, code int64, contact string) (ResumedOrder, error) {
	key, err := LookupContact(contact)
	if err != nil {
		return ResumedOrder{}, err
	}
	if len(s.LookupSecret) < 32 {
		return ResumedOrder{}, ErrLookupUnavailable
	}
	var order Order
	r := s.DB.WithContext(ctx).Raw("SELECT o.id,o.order_code,o.kind,o.access_token_hash FROM platform.billing_orders o WHERE o.order_code=? AND o.kind='NEW' AND "+contactCondition(key)+" LIMIT 1", code, key).Scan(&order)
	if r.Error != nil {
		return ResumedOrder{}, r.Error
	}
	if r.RowsAffected != 1 {
		return ResumedOrder{}, ErrNotFound
	}
	expires := s.now().Add(resumeLifetime).Truncate(time.Second)
	stamp := strconv.FormatInt(expires.Unix(), 10)
	return ResumedOrder{OrderCode: code, AccessToken: "r." + stamp + "." + s.resumeSignature(order, stamp), ExpiresAt: expires}, nil
}

func (s *Service) resumeSignature(order Order, stamp string) string {
	mac := hmac.New(sha256.New, []byte(s.LookupSecret))
	_, _ = fmt.Fprintf(mac, "billing:public-order-recovery:v1:%s:%d:%s:%s", order.ID, order.OrderCode, order.AccessTokenHash, stamp)
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (s *Service) orderTokenMatches(order Order, token string) bool {
	if tokenMatches(order, token) {
		return true
	}
	if order.Kind != "NEW" || len(s.LookupSecret) < 32 || len(token) > 64 {
		return false
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] != "r" {
		return false
	}
	expires, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || !s.now().Before(time.Unix(expires, 0)) {
		return false
	}
	return hmac.Equal([]byte(parts[2]), []byte(s.resumeSignature(order, parts[1])))
}
