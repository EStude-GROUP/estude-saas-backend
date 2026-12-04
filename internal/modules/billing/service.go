package billing

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"math/big"
	"os"
	"strings"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/platform/payos"
	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/EStude-IUH/estude-backend/internal/platform/security"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
)

// Gateway is the payOS surface used here; *payos.Client implements it.
type Gateway interface {
	CreatePaymentLink(ctx context.Context, in payos.CreateLinkRequest) (payos.PaymentLink, error)
	GetPaymentInfo(ctx context.Context, orderCode int64) (payos.PaymentInfo, error)
	CancelPaymentLink(ctx context.Context, orderCode int64, reason string) error
	VerifyWebhook(body []byte) (payos.WebhookEvent, error)
}

type Service struct {
	DB      *gorm.DB
	Gateway Gateway // nil when PAYOS_* is not configured
	// PublicURL is the origin of the public sales site (platform host); return and
	// cancel URLs of new-school orders are built from it, never from client input.
	PublicURL string
	// PortalScheme is "https" in production.
	PortalScheme string
	Now          func() time.Time
	// LookupSecret signs short-lived, order-scoped resume links on the control API.
	LookupSecret string
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Order mirrors platform.billing_orders. Secrets are never serialised.
type Order struct {
	ID                uuid.UUID  `json:"-"`
	OrderCode         int64      `json:"orderCode"`
	Kind              string     `json:"kind"`
	TenantID          *uuid.UUID `json:"tenantId,omitempty"`
	Slug              *string    `json:"slug,omitempty"`
	SchoolName        *string    `json:"schoolName,omitempty"`
	AdminAccount      *string    `json:"adminAccount,omitempty"`
	AdminPasswordHash *string    `json:"-"`
	ContactName       string     `json:"contactName,omitempty"`
	ContactEmail      string     `json:"contactEmail,omitempty"`
	ContactPhone      string     `json:"contactPhone,omitempty"`
	PlanID            uuid.UUID  `json:"planId"`
	Cycle             string     `json:"cycle"`
	ListAmount        int64      `json:"listAmount"`
	CreditAmount      int64      `json:"creditAmount"`
	Amount            int64      `json:"amount"`
	ValueAmount       int64      `json:"-"`
	Status            string     `json:"status"`
	FulfilmentStatus  string     `json:"fulfilmentStatus"`
	FulfilmentError   *string    `json:"fulfilmentError,omitempty"`
	AccessTokenHash   string     `json:"-"`
	PayosLinkID       *string    `json:"-" gorm:"column:payos_payment_link_id"`
	CheckoutURL       *string    `json:"checkoutUrl,omitempty"`
	PayosReference    *string    `json:"payosReference,omitempty"`
	PaidAmount        *int64     `json:"paidAmount,omitempty"`
	PaidAt            *time.Time `json:"paidAt,omitempty"`
	PeriodStart       *time.Time `json:"periodStart,omitempty"`
	PeriodEnd         *time.Time `json:"periodEnd,omitempty"`
	ExpiresAt         time.Time  `json:"expiresAt"`
	CreatedAt         time.Time  `json:"createdAt"`
	UpdatedAt         time.Time  `json:"updatedAt"`
}

func (Order) TableName() string { return "platform.billing_orders" }

// Column sets per runtime role (see the GRANTs in migration 012).
const (
	controlOrderColumns = "id,order_code,kind,tenant_id,slug,school_name,admin_account,contact_name,contact_email,contact_phone,plan_id,cycle,list_amount,credit_amount,amount,value_amount,status,fulfilment_status,fulfilment_error,access_token_hash,payos_payment_link_id,checkout_url,payos_reference,paid_amount,paid_at,period_start,period_end,expires_at,created_at,updated_at"
	tenantOrderColumns  = "id,order_code,kind,tenant_id,plan_id,cycle,list_amount,credit_amount,amount,status,fulfilment_status,checkout_url,paid_at,period_start,period_end,expires_at,created_at"
)

func hashToken(token string) string { return security.TokenHash(token) }

func tokenMatches(order Order, token string) bool {
	if len(token) < 20 || len(token) > 64 {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(hashToken(token)), []byte(order.AccessTokenHash)) == 1
}

func newOrderCode() (int64, error) {
	jitter, err := rand.Int(rand.Reader, big.NewInt(1000))
	if err != nil {
		return 0, err
	}
	// Milliseconds * 1000 stays below payOS's 2^53-1 limit until the 2250s.
	return time.Now().UnixMilli()*1000 + jitter.Int64(), nil
}

// ---------------------------------------------------------------------------
// Catalogue and quotes
// ---------------------------------------------------------------------------

type Offer struct {
	ID          uuid.UUID        `json:"id"`
	Code        string           `json:"code"`
	Name        string           `json:"name"`
	Description string           `json:"description"`
	Tier        int              `json:"tier"`
	Limits      map[string]int64 `json:"limits"`
	Features    map[string]bool  `json:"features"`
	Prices      map[string]int64 `json:"prices"`
}

// Catalog lists plans on sale with their configured prices.
func (s *Service) Catalog(ctx context.Context) ([]Offer, error) {
	var rows []struct {
		ID          uuid.UUID
		Code, Name  string
		Description string
		Tier        int
	}
	db := s.DB.WithContext(ctx)
	if err := db.Raw(`SELECT p.id,p.code,p.name,p.description,p.tier FROM platform.plans p WHERE p.active AND p.public_sale AND EXISTS(SELECT 1 FROM platform.plan_prices x WHERE x.plan_id=p.id AND x.active) ORDER BY p.sort_order,p.tier,p.code`).Scan(&rows).Error; err != nil {
		return nil, err
	}
	offers := make([]Offer, 0, len(rows))
	byID := map[uuid.UUID]*Offer{}
	for _, r := range rows {
		offers = append(offers, Offer{ID: r.ID, Code: r.Code, Name: r.Name, Description: r.Description, Tier: r.Tier, Limits: map[string]int64{}, Features: map[string]bool{}, Prices: map[string]int64{}})
	}
	for i := range offers {
		byID[offers[i].ID] = &offers[i]
	}
	var prices []struct {
		PlanID    uuid.UUID
		Cycle     string
		AmountVnd int64
	}
	var limits []struct {
		PlanID    uuid.UUID
		Resource  string
		MaxAmount int64
	}
	var features []struct {
		PlanID  uuid.UUID
		Feature string
		Enabled bool
	}
	if err := db.Raw(`SELECT plan_id,cycle,amount_vnd FROM platform.plan_prices WHERE active`).Scan(&prices).Error; err != nil {
		return nil, err
	}
	if err := db.Raw(`SELECT plan_id,resource,max_amount FROM platform.plan_limits`).Scan(&limits).Error; err != nil {
		return nil, err
	}
	if err := db.Raw(`SELECT plan_id,feature,enabled FROM platform.plan_features`).Scan(&features).Error; err != nil {
		return nil, err
	}
	for _, p := range prices {
		if o := byID[p.PlanID]; o != nil {
			o.Prices[p.Cycle] = p.AmountVnd
		}
	}
	for _, l := range limits {
		if o := byID[l.PlanID]; o != nil {
			o.Limits[l.Resource] = l.MaxAmount
		}
	}
	for _, f := range features {
		if o := byID[f.PlanID]; o != nil {
			o.Features[f.Feature] = f.Enabled
		}
	}
	return offers, nil
}

type Quote struct {
	Kind       string `json:"kind"`
	ListAmount int64  `json:"listAmount"`
	Credit     int64  `json:"creditAmount"`
	Amount     int64  `json:"amount"`
}

// QuoteFor asks the database for the price. tenant is uuid.Nil for a new school.
func (s *Service) QuoteFor(ctx context.Context, tenant uuid.UUID, planID uuid.UUID, cycle string) (Quote, error) {
	var q Quote
	if !validCycle(cycle) {
		return q, saas.ErrInvalid
	}
	var tid any
	if tenant != uuid.Nil {
		tid = tenant
	}
	err := s.DB.WithContext(ctx).Raw(`SELECT kind,list_amount,credit,amount FROM platform.billing_quote(?,?,?)`, tid, planID, cycle).Row().Scan(&q.Kind, &q.ListAmount, &q.Credit, &q.Amount)
	return q, mapDBError(err)
}

func mapDBError(err error) error {
	if err == nil {
		return nil
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch {
		case pg.Code == "22023" && strings.Contains(pg.Message, "downgrade"):
			return ErrDowngrade
		case pg.Code == "22023":
			return saas.ErrInvalid
		case pg.Code == "23505" && strings.Contains(pg.Message, "slug"):
			return ErrSlugTaken
		case pg.Code == "23505" && strings.Contains(pg.Message, "idempotency"):
			return ErrIdempotency
		case pg.Code == "23505" && strings.Contains(pg.ConstraintName, "billing_orders_open_slug"):
			return ErrSlugTaken
		case pg.Code == "23505" && strings.Contains(pg.ConstraintName, "billing_orders_open_tenant"), pg.Code == "55006":
			return ErrPendingExists
		case pg.Code == "P0002":
			return ErrNotFound
		}
	}
	return err
}

func (s *Service) planByCode(ctx context.Context, code string) (uuid.UUID, string, error) {
	var row struct {
		ID   uuid.UUID
		Name string
	}
	r := s.DB.WithContext(ctx).Raw(`SELECT id,name FROM platform.plans WHERE code=? AND active AND public_sale`, strings.TrimSpace(code)).Scan(&row)
	if r.Error != nil {
		return uuid.Nil, "", r.Error
	}
	if r.RowsAffected != 1 {
		return uuid.Nil, "", saas.ErrInvalid
	}
	return row.ID, row.Name, nil
}

// ---------------------------------------------------------------------------
// Orders
// ---------------------------------------------------------------------------

type CreateInput struct {
	// TenantID is set by the server from an authenticated school session; it is
	// uuid.Nil for a new-school purchase.
	TenantID uuid.UUID
	PlanCode string
	Cycle    string
	Contact  Contact
	School   NewSchool // new-school purchases only
	// IdempotencyKey is optional; a retry with the same key and parameters returns
	// the same order instead of creating another payment link.
	IdempotencyKey string
	// ReturnBase is the trusted origin for return/cancel URLs of a school purchase
	// (the resolved school host). New-school orders use Service.PublicURL.
	ReturnBase string
}

type Created struct {
	Order       Order     `json:"-"`
	OrderCode   int64     `json:"orderCode"`
	AccessToken string    `json:"accessToken,omitempty"`
	CheckoutURL string    `json:"checkoutUrl"`
	Amount      int64     `json:"amount"`
	Kind        string    `json:"kind"`
	ExpiresAt   time.Time `json:"expiresAt"`
}

func (s *Service) CreateOrder(ctx context.Context, in CreateInput) (Created, error) {
	var out Created
	if s.Gateway == nil {
		return out, ErrNotConfigured
	}
	if !validCycle(in.Cycle) {
		return out, saas.ErrInvalid
	}
	if err := in.Contact.validate(); err != nil {
		return out, err
	}
	if in.IdempotencyKey != "" && !idemPattern.MatchString(in.IdempotencyKey) {
		return out, saas.ErrInvalid
	}
	newSchool := in.TenantID == uuid.Nil
	deferredSchool := newSchool && in.School == (NewSchool{})
	var passwordHash string
	if newSchool && !deferredSchool {
		if err := in.School.validate(); err != nil {
			return out, err
		}
	}
	planID, planName, err := s.planByCode(ctx, in.PlanCode)
	if err != nil {
		return out, err
	}
	if newSchool && !deferredSchool {
		// Hash only after cheap validation; callers rate-limit this expensive step.
		if passwordHash, err = security.HashPassword(in.School.AdminPassword); err != nil {
			return out, err
		}
	} else if !newSchool {
		if err := s.cancelOpenOrders(ctx, in.TenantID); err != nil {
			return out, err
		}
	}
	token, err := security.RandomToken()
	if err != nil {
		return out, err
	}
	scope := "public"
	if !newSchool {
		scope = in.TenantID.String()
	}
	idem := security.TokenHash(scope + "|" + in.IdempotencyKey)
	if in.IdempotencyKey == "" {
		idem = security.TokenHash(scope + "|" + token)
	}
	var tenant, slug, school, account, hash any
	if !newSchool {
		tenant = in.TenantID
	} else {
		slug, school, account, hash = in.School.Slug, in.School.Name, in.School.AdminAccount, passwordHash
	}
	var order Order
	for attempt := 0; attempt < 5; attempt++ {
		code, err := newOrderCode()
		if err != nil {
			return out, err
		}
		if deferredSchool {
			err = s.DB.WithContext(ctx).Raw(`SELECT * FROM platform.billing_create_checkout(?,?,?,?,?,?,?,?,?)`, uuid.New(), code, in.Contact.Name, in.Contact.Email, in.Contact.Phone, planID, in.Cycle, idem, hashToken(token)).Scan(&order).Error
		} else {
			err = s.DB.WithContext(ctx).Raw(`SELECT * FROM platform.billing_create_order(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
				uuid.New(), code, tenant, slug, school, account, hash, in.Contact.Name, in.Contact.Email, in.Contact.Phone, planID, in.Cycle, idem, hashToken(token)).Scan(&order).Error
		}
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" && pg.ConstraintName == "billing_orders_order_code_key" {
			continue
		}
		if err != nil {
			return out, mapDBError(err)
		}
		break
	}
	if order.ID == uuid.Nil {
		return out, errors.New("billing: could not allocate an order code")
	}
	out = Created{Order: order, OrderCode: order.OrderCode, Amount: order.Amount, Kind: order.Kind, ExpiresAt: order.ExpiresAt}
	if order.CheckoutURL != nil && *order.CheckoutURL != "" {
		// Idempotent replay: the original token is not recoverable and not needed.
		out.CheckoutURL = *order.CheckoutURL
		return out, nil
	}
	if order.Status != StatusPending {
		return out, ErrIdempotency
	}
	out.AccessToken = token
	returnURL, cancelURL := s.returnURLs(in, order.OrderCode, token)
	link, err := s.Gateway.CreatePaymentLink(ctx, payos.CreateLinkRequest{
		OrderCode: order.OrderCode, Amount: order.Amount, Description: "ESTUDE",
		Items:     []payos.Item{{Name: truncate(fmt.Sprintf("Gói %s - %s", planName, cycleLabel(in.Cycle)), 80), Quantity: 1, Price: order.Amount}},
		ReturnURL: returnURL, CancelURL: cancelURL, ExpiredAt: order.ExpiresAt.Unix(),
		BuyerName: in.Contact.Name, BuyerEmail: in.Contact.Email, BuyerPhone: in.Contact.Phone,
	})
	if err != nil {
		_ = s.DB.WithContext(ctx).Exec(`SELECT platform.billing_close(?,?)`, order.OrderCode, StatusCancelled).Error
		return Created{}, fmt.Errorf("%w: %v", ErrGateway, err)
	}
	if err := s.DB.WithContext(ctx).Exec(`SELECT platform.billing_attach_checkout(?,?,?)`, order.OrderCode, link.PaymentLinkID, link.CheckoutURL).Error; err != nil {
		return Created{}, err
	}
	out.CheckoutURL = link.CheckoutURL
	return out, nil
}

func (s *Service) returnURLs(in CreateInput, code int64, token string) (string, string) {
	if in.TenantID != uuid.Nil {
		base := strings.TrimRight(in.ReturnBase, "/") + "/admin/settings/billing"
		return fmt.Sprintf("%s?orderCode=%d", base, code), fmt.Sprintf("%s?orderCode=%d&cancelled=1", base, code)
	}
	base := strings.TrimRight(s.PublicURL, "/") + "/payment/result"
	return fmt.Sprintf("%s?orderCode=%d&token=%s", base, code, token), fmt.Sprintf("%s?orderCode=%d&token=%s&cancelled=1", base, code, token)
}

func cycleLabel(cycle string) string {
	if cycle == "YEAR" {
		return "1 năm"
	}
	return "1 tháng"
}

func truncate(value string, max int) string {
	r := []rune(value)
	if len(r) <= max {
		return value
	}
	return string(r[:max])
}

// cancelOpenOrders retires a school's unpaid checkouts so a new one can start.
func (s *Service) cancelOpenOrders(ctx context.Context, tenant uuid.UUID) error {
	var codes []int64
	if err := s.DB.WithContext(ctx).Raw(`SELECT order_code FROM platform.billing_orders WHERE tenant_id=? AND status='PENDING'`, tenant).Scan(&codes).Error; err != nil {
		return err
	}
	for _, code := range codes {
		if s.Gateway != nil {
			if err := s.Gateway.CancelPaymentLink(ctx, code, "Thay bằng đơn mới"); err != nil {
				// payOS refused: the link may already be paid. Settle from its real state.
				if rerr := s.reconcile(ctx, code); rerr != nil {
					return ErrPendingExists
				}
			}
		}
		if err := s.close(ctx, code, StatusCancelled); err != nil { // no-op for a paid order
			return err
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Reconciliation and webhook
// ---------------------------------------------------------------------------

func (s *Service) settle(ctx context.Context, code, amount int64, ref, link string, paidAt time.Time, source string) (string, error) {
	var outcome string
	err := s.DB.WithContext(ctx).Raw(`SELECT platform.billing_settle(?,?,?,?,?,?)`, code, amount, ref, link, paidAt, source).Row().Scan(&outcome)
	return outcome, err
}

func (s *Service) close(ctx context.Context, code int64, status string) error {
	return s.DB.WithContext(ctx).Exec(`SELECT platform.billing_close(?,?)`, code, status).Error
}

// reconcile asks payOS for the real state of an unpaid order and applies it.
func (s *Service) reconcile(ctx context.Context, code int64) error {
	if s.Gateway == nil {
		return ErrNotConfigured
	}
	info, err := s.Gateway.GetPaymentInfo(ctx, code)
	if err != nil {
		var api *payos.APIError
		if errors.As(err, &api) && api.HTTPStatus == 404 {
			return nil // payOS never saw it (link creation failed): nothing to apply
		}
		return fmt.Errorf("%w: %v", ErrGateway, err)
	}
	switch MapGatewayStatus(info.Status, info.Amount, info.AmountPaid) {
	case ActionSettle:
		ref := "payos-" + info.ID
		if len(info.Transactions) > 0 && info.Transactions[0].Reference != "" {
			ref = info.Transactions[0].Reference
		}
		_, err = s.settle(ctx, code, info.AmountPaid, truncate(ref, 128), info.ID, s.now(), "RECONCILE")
	case ActionCancel:
		err = s.close(ctx, code, StatusCancelled)
	case ActionExpire:
		err = s.close(ctx, code, StatusExpired)
	}
	return err
}

type WebhookOutcome string

const (
	OutcomeIgnored WebhookOutcome = "IGNORED"
)

// HandleWebhook authenticates a payOS webhook and settles the matching order.
// payos.ErrBadSignature means the caller must reject the request; any other error
// is retryable. Mismatched amounts are recorded but never activate a plan.
func (s *Service) HandleWebhook(ctx context.Context, body []byte) (WebhookOutcome, error) {
	if s.Gateway == nil {
		return "", ErrNotConfigured
	}
	event, err := s.Gateway.VerifyWebhook(body)
	if err != nil {
		return "", err
	}
	d := event.Data
	if !event.Success || d.Code != "00" || (d.Currency != "" && d.Currency != "VND") || d.OrderCode <= 0 {
		return OutcomeIgnored, nil
	}
	ref := d.Reference
	if ref == "" {
		ref = "payos-" + d.PaymentLinkID
	}
	if ref == "payos-" {
		return OutcomeIgnored, nil
	}
	paidAt := s.now()
	if zone, zerr := time.LoadLocation("Asia/Ho_Chi_Minh"); zerr == nil {
		if parsed, perr := time.ParseInLocation("2006-01-02 15:04:05", d.TransactionDateTime, zone); perr == nil {
			paidAt = parsed
		}
	}
	outcome, err := s.settle(ctx, d.OrderCode, d.Amount, truncate(ref, 128), d.PaymentLinkID, paidAt, "WEBHOOK")
	return WebhookOutcome(outcome), err
}

// ---------------------------------------------------------------------------
// Status views
// ---------------------------------------------------------------------------

// StatusView is what a buyer sees. It never includes contact details.
type StatusView struct {
	DomainStatus     string     `json:"domainStatus,omitempty"`
	SetupRequired    bool       `json:"setupRequired"`
	OrderCode        int64      `json:"orderCode"`
	Kind             string     `json:"kind"`
	Status           string     `json:"status"`
	FulfilmentStatus string     `json:"fulfilmentStatus"`
	Amount           int64      `json:"amount"`
	Cycle            string     `json:"cycle"`
	PlanName         string     `json:"planName"`
	PeriodEnd        *time.Time `json:"periodEnd,omitempty"`
	ExpiresAt        time.Time  `json:"expiresAt"`
	CheckoutURL      string     `json:"checkoutUrl,omitempty"`
	SchoolName       string     `json:"schoolName,omitempty"`
	PortalURL        string     `json:"portalUrl,omitempty"`
}

func (s *Service) view(ctx context.Context, o Order, full bool) (StatusView, error) {
	v := StatusView{OrderCode: o.OrderCode, Kind: o.Kind, Status: o.Status, FulfilmentStatus: o.FulfilmentStatus, Amount: o.Amount, Cycle: o.Cycle, PeriodEnd: o.PeriodEnd, ExpiresAt: o.ExpiresAt}
	v.SetupRequired = o.Kind == "NEW" && o.Status == StatusPaid && o.FulfilmentStatus == "NONE" && o.Slug == nil
	if err := s.DB.WithContext(ctx).Raw(`SELECT name FROM platform.plans WHERE id=?`, o.PlanID).Scan(&v.PlanName).Error; err != nil {
		return v, err
	}
	if o.Status == StatusPending && o.CheckoutURL != nil {
		v.CheckoutURL = *o.CheckoutURL
	}
	if full && o.SchoolName != nil {
		v.SchoolName = *o.SchoolName
	}
	if full && o.TenantID != nil && o.Kind == "NEW" && o.FulfilmentStatus == "DONE" {
		var domain struct {
			Hostname string
			Status   *string
		}
		if err := s.DB.WithContext(ctx).Raw(`SELECT d.hostname,j.status FROM platform.tenant_domains d LEFT JOIN platform.domain_provision_jobs j ON j.hostname=d.hostname AND j.tenant_id=d.tenant_id WHERE d.tenant_id=? AND d.portal='admin'`, *o.TenantID).Scan(&domain).Error; err != nil {
			return v, err
		}
		host := domain.Hostname
		local := strings.HasSuffix(host, ".localhost")
		if domain.Status != nil && os.Getenv("DOMAIN_AUTO_ENABLED") == "true" && !local {
			v.DomainStatus = *domain.Status
		}
		if host != "" && (v.DomainStatus == "" || v.DomainStatus == "READY") {
			scheme := s.PortalScheme
			if scheme == "" {
				scheme = "https"
			}
			if local {
				scheme = "http"
				port := os.Getenv("TENANT_PORTAL_PORT")
				if port == "" {
					port = "8091"
				}
				host += ":" + port
			}
			v.PortalURL = scheme + "://" + host + "/login"
		}
	}
	return v, nil
}

// PublicStatus returns the status of a new-school order to its holder of the
// access token, first reconciling unpaid orders with payOS. A wrong token is
// indistinguishable from an unknown order.
func (s *Service) PublicStatus(ctx context.Context, code int64, token string) (StatusView, error) {
	var order Order
	r := s.DB.WithContext(ctx).Select(controlOrderColumns).Where("order_code=?", code).Limit(1).Find(&order)
	if r.Error != nil {
		return StatusView{}, r.Error
	}
	if r.RowsAffected != 1 || !s.orderTokenMatches(order, token) {
		return StatusView{}, ErrNotFound
	}
	if order.Status != StatusPaid && s.Gateway != nil {
		if err := s.reconcile(ctx, code); err != nil && !errors.Is(err, ErrGateway) {
			return StatusView{}, err
		}
		if err := s.DB.WithContext(ctx).Select(controlOrderColumns).Where("order_code=?", code).Take(&order).Error; err != nil {
			return StatusView{}, err
		}
	}
	return s.view(ctx, order, true)
}

// CancelPublic lets the token holder abandon an unpaid order.
func (s *Service) CancelPublic(ctx context.Context, code int64, token string) (StatusView, error) {
	var order Order
	r := s.DB.WithContext(ctx).Select(controlOrderColumns).Where("order_code=?", code).Limit(1).Find(&order)
	if r.Error != nil {
		return StatusView{}, r.Error
	}
	if r.RowsAffected != 1 || !s.orderTokenMatches(order, token) {
		return StatusView{}, ErrNotFound
	}
	return s.cancelAndView(ctx, order)
}

func (s *Service) cancelAndView(ctx context.Context, order Order) (StatusView, error) {
	if order.Status == StatusPending {
		if s.Gateway != nil {
			if err := s.Gateway.CancelPaymentLink(ctx, order.OrderCode, "Người mua huỷ"); err != nil {
				// A link that cannot be cancelled may have been paid: settle from payOS.
				if rerr := s.reconcile(ctx, order.OrderCode); rerr != nil {
					return StatusView{}, rerr
				}
			}
		}
		if err := s.close(ctx, order.OrderCode, StatusCancelled); err != nil {
			return StatusView{}, err
		}
		if err := s.DB.WithContext(ctx).Select(controlOrderColumns).Where("order_code=?", order.OrderCode).Take(&order).Error; err != nil {
			return StatusView{}, err
		}
	}
	return s.view(ctx, order, true)
}

// ---------------------------------------------------------------------------
// School-facing (authenticated) operations
// ---------------------------------------------------------------------------

type OrderView struct {
	OrderCode        int64      `json:"orderCode"`
	Kind             string     `json:"kind"`
	PlanCode         string     `json:"planCode"`
	PlanName         string     `json:"planName"`
	Cycle            string     `json:"cycle"`
	ListAmount       int64      `json:"listAmount"`
	CreditAmount     int64      `json:"creditAmount"`
	Amount           int64      `json:"amount"`
	Status           string     `json:"status"`
	FulfilmentStatus string     `json:"fulfilmentStatus"`
	CheckoutURL      string     `json:"checkoutUrl,omitempty"`
	PaidAt           *time.Time `json:"paidAt,omitempty"`
	PeriodStart      *time.Time `json:"periodStart,omitempty"`
	PeriodEnd        *time.Time `json:"periodEnd,omitempty"`
	ExpiresAt        time.Time  `json:"expiresAt"`
	CreatedAt        time.Time  `json:"createdAt"`
}

type InvoiceView struct {
	InvoiceNo   string    `json:"invoiceNo"`
	OrderCode   int64     `json:"orderCode"`
	PlanName    string    `json:"planName"`
	Cycle       string    `json:"cycle"`
	Kind        string    `json:"kind"`
	Amount      int64     `json:"amount"`
	Credit      int64     `json:"creditAmount"`
	PeriodStart time.Time `json:"periodStart"`
	PeriodEnd   time.Time `json:"periodEnd"`
	IssuedAt    time.Time `json:"issuedAt"`
}

type SubscriptionView struct {
	PlanCode    string           `json:"planCode"`
	PlanName    string           `json:"planName"`
	Tier        int              `json:"tier"`
	Status      string           `json:"status"`
	PeriodStart time.Time        `json:"periodStart"`
	PeriodEnd   time.Time        `json:"periodEnd"`
	Active      bool             `json:"active"`
	DaysLeft    int              `json:"daysLeft"`
	Limits      map[string]int64 `json:"limits"`
}

type OfferQuote struct {
	Offer
	Quotes map[string]*Quote `json:"quotes"`
	// Unavailable explains, per cycle, why the plan cannot be bought now.
	Unavailable map[string]string `json:"unavailable,omitempty"`
}

type Overview struct {
	Subscription SubscriptionView `json:"subscription"`
	Offers       []OfferQuote     `json:"offers"`
	Orders       []OrderView      `json:"orders"`
	Invoices     []InvoiceView    `json:"invoices"`
	Enabled      bool             `json:"paymentsEnabled"`
}

func (s *Service) orderViews(orders []Order, names map[uuid.UUID][2]string) []OrderView {
	views := make([]OrderView, 0, len(orders))
	for _, o := range orders {
		v := OrderView{OrderCode: o.OrderCode, Kind: o.Kind, PlanCode: names[o.PlanID][0], PlanName: names[o.PlanID][1], Cycle: o.Cycle, ListAmount: o.ListAmount, CreditAmount: o.CreditAmount, Amount: o.Amount, Status: o.Status, FulfilmentStatus: o.FulfilmentStatus, PaidAt: o.PaidAt, PeriodStart: o.PeriodStart, PeriodEnd: o.PeriodEnd, ExpiresAt: o.ExpiresAt, CreatedAt: o.CreatedAt}
		if o.Status == StatusPending && o.CheckoutURL != nil {
			v.CheckoutURL = *o.CheckoutURL
		}
		views = append(views, v)
	}
	return views
}

func (s *Service) planNames(ctx context.Context) (map[uuid.UUID][2]string, error) {
	var rows []struct {
		ID         uuid.UUID
		Code, Name string
	}
	if err := s.DB.WithContext(ctx).Raw(`SELECT id,code,name FROM platform.plans`).Scan(&rows).Error; err != nil {
		return nil, err
	}
	names := map[uuid.UUID][2]string{}
	for _, r := range rows {
		names[r.ID] = [2]string{r.Code, r.Name}
	}
	return names, nil
}

// Overview is the school administrator's billing page.
func (s *Service) Overview(ctx context.Context, tenant uuid.UUID) (Overview, error) {
	var out Overview
	out.Enabled = s.Gateway != nil
	var sub struct {
		PlanID      uuid.UUID
		Status      string
		PeriodStart time.Time
		PeriodEnd   time.Time
	}
	r := s.DB.WithContext(ctx).Raw(`SELECT plan_id,status,period_start,period_end FROM platform.tenant_subscriptions WHERE tenant_id=?`, tenant).Scan(&sub)
	if r.Error != nil {
		return out, r.Error
	}
	if r.RowsAffected != 1 {
		return out, ErrNotFound
	}
	names, err := s.planNames(ctx)
	if err != nil {
		return out, err
	}
	var current struct {
		Tier int
	}
	if err := s.DB.WithContext(ctx).Raw(`SELECT tier FROM platform.plans WHERE id=?`, sub.PlanID).Scan(&current).Error; err != nil {
		return out, err
	}
	limits := map[string]int64{}
	var limitRows []struct {
		Resource  string
		MaxAmount int64
	}
	if err := s.DB.WithContext(ctx).Raw(`SELECT resource,platform.quota_limit(?,plan_id,resource) AS max_amount FROM platform.plan_limits WHERE plan_id=?`, tenant, sub.PlanID).Scan(&limitRows).Error; err != nil {
		return out, err
	}
	for _, l := range limitRows {
		limits[l.Resource] = l.MaxAmount
	}
	now := s.now()
	out.Subscription = SubscriptionView{PlanCode: names[sub.PlanID][0], PlanName: names[sub.PlanID][1], Tier: current.Tier, Status: sub.Status, PeriodStart: sub.PeriodStart, PeriodEnd: sub.PeriodEnd, Active: sub.Status == "ACTIVE" && sub.PeriodEnd.After(now), Limits: limits}
	if sub.PeriodEnd.After(now) {
		out.Subscription.DaysLeft = int(sub.PeriodEnd.Sub(now).Hours()/24 + 0.999)
	}
	offers, err := s.Catalog(ctx)
	if err != nil {
		return out, err
	}
	out.Offers = make([]OfferQuote, 0, len(offers))
	for _, offer := range offers {
		oq := OfferQuote{Offer: offer, Quotes: map[string]*Quote{}, Unavailable: map[string]string{}}
		for cycle := range offer.Prices {
			q, qerr := s.QuoteFor(ctx, tenant, offer.ID, cycle)
			switch {
			case qerr == nil:
				quote := q
				oq.Quotes[cycle] = &quote
			case errors.Is(qerr, ErrDowngrade):
				oq.Unavailable[cycle] = "DOWNGRADE"
			default:
				return out, qerr
			}
		}
		out.Offers = append(out.Offers, oq)
	}
	var orders []Order
	if err := s.DB.WithContext(ctx).Select(tenantOrderColumns).Where("tenant_id=?", tenant).Order("created_at DESC").Limit(50).Find(&orders).Error; err != nil {
		return out, err
	}
	out.Orders = s.orderViews(orders, names)
	var invoices []struct {
		InvoiceNo    string
		OrderCode    int64
		PlanID       uuid.UUID
		Cycle, Kind  string
		Amount       int64
		CreditAmount int64
		PeriodStart  time.Time
		PeriodEnd    time.Time
		IssuedAt     time.Time
	}
	if err := s.DB.WithContext(ctx).Raw(`SELECT i.invoice_no,o.order_code,i.plan_id,i.cycle,i.kind,i.amount,i.credit_amount,i.period_start,i.period_end,i.issued_at FROM platform.billing_invoices i JOIN platform.billing_orders o ON o.id=i.order_id WHERE i.tenant_id=? ORDER BY i.issued_at DESC LIMIT 50`, tenant).Scan(&invoices).Error; err != nil {
		return out, err
	}
	out.Invoices = make([]InvoiceView, 0, len(invoices))
	for _, i := range invoices {
		out.Invoices = append(out.Invoices, InvoiceView{InvoiceNo: i.InvoiceNo, OrderCode: i.OrderCode, PlanName: names[i.PlanID][1], Cycle: i.Cycle, Kind: i.Kind, Amount: i.Amount, Credit: i.CreditAmount, PeriodStart: i.PeriodStart, PeriodEnd: i.PeriodEnd, IssuedAt: i.IssuedAt})
	}
	return out, nil
}

func (s *Service) tenantOrder(ctx context.Context, tenant uuid.UUID, code int64) (Order, error) {
	var order Order
	r := s.DB.WithContext(ctx).Select(tenantOrderColumns).Where("order_code=? AND tenant_id=?", code, tenant).Limit(1).Find(&order)
	if r.Error != nil {
		return order, r.Error
	}
	if r.RowsAffected != 1 {
		return order, ErrNotFound
	}
	return order, nil
}

// TenantOrderStatus reconciles and returns one of the school's own orders.
func (s *Service) TenantOrderStatus(ctx context.Context, tenant uuid.UUID, code int64) (OrderView, error) {
	order, err := s.tenantOrder(ctx, tenant, code)
	if err != nil {
		return OrderView{}, err
	}
	if order.Status != StatusPaid && s.Gateway != nil {
		if err := s.reconcile(ctx, code); err != nil && !errors.Is(err, ErrGateway) {
			return OrderView{}, err
		}
		if order, err = s.tenantOrder(ctx, tenant, code); err != nil {
			return OrderView{}, err
		}
	}
	names, err := s.planNames(ctx)
	if err != nil {
		return OrderView{}, err
	}
	return s.orderViews([]Order{order}, names)[0], nil
}

func (s *Service) TenantCancel(ctx context.Context, tenant uuid.UUID, code int64) (OrderView, error) {
	order, err := s.tenantOrder(ctx, tenant, code)
	if err != nil {
		return OrderView{}, err
	}
	if order.Status == StatusPending {
		if s.Gateway != nil {
			if err := s.Gateway.CancelPaymentLink(ctx, code, "Quản trị trường huỷ"); err != nil {
				if rerr := s.reconcile(ctx, code); rerr != nil {
					return OrderView{}, rerr
				}
			}
		}
		if err := s.close(ctx, code, StatusCancelled); err != nil {
			return OrderView{}, err
		}
	}
	return s.TenantOrderStatus(ctx, tenant, code)
}

// ---------------------------------------------------------------------------
// Operator views
// ---------------------------------------------------------------------------

type PaymentRecord struct {
	Source    string    `json:"source"`
	Reference string    `json:"reference"`
	Amount    int64     `json:"amount"`
	Outcome   string    `json:"outcome"`
	CreatedAt time.Time `json:"createdAt"`
}

type OperatorOrder struct {
	Order
	PlanCode string          `json:"planCode"`
	Payments []PaymentRecord `json:"payments,omitempty"`
}

// ListOrders returns one page of orders, newest first, and the total number of
// orders matching the filter so the console can number its pages.
func (s *Service) ListOrders(ctx context.Context, status string, limit, offset int) ([]OperatorOrder, int64, error) {
	if status != "" && status != StatusPending && status != StatusPaid && status != StatusCancelled && status != StatusExpired && status != "FAILED" {
		return nil, 0, saas.ErrInvalid
	}
	if limit < 1 || limit > 100 || offset < 0 {
		return nil, 0, saas.ErrInvalid
	}
	filter := func(q *gorm.DB) *gorm.DB {
		switch status {
		case "":
			return q
		case "FAILED":
			return q.Where("fulfilment_status='FAILED'")
		default:
			return q.Where("status=?", status)
		}
	}
	var total int64
	if err := filter(s.DB.WithContext(ctx).Model(&Order{})).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var orders []Order
	if err := filter(s.DB.WithContext(ctx).Select(controlOrderColumns)).Order("created_at DESC,id").Limit(limit).Offset(offset).Find(&orders).Error; err != nil {
		return nil, 0, err
	}
	names, err := s.planNames(ctx)
	if err != nil {
		return nil, 0, err
	}
	out := make([]OperatorOrder, 0, len(orders))
	for _, o := range orders {
		out = append(out, OperatorOrder{Order: o, PlanCode: names[o.PlanID][0]})
	}
	return out, total, nil
}

func (s *Service) OperatorOrder(ctx context.Context, code int64, reconcile bool) (OperatorOrder, error) {
	if reconcile {
		if err := s.reconcile(ctx, code); err != nil {
			return OperatorOrder{}, err
		}
	}
	var order Order
	r := s.DB.WithContext(ctx).Select(controlOrderColumns).Where("order_code=?", code).Limit(1).Find(&order)
	if r.Error != nil {
		return OperatorOrder{}, r.Error
	}
	if r.RowsAffected != 1 {
		return OperatorOrder{}, ErrNotFound
	}
	names, err := s.planNames(ctx)
	if err != nil {
		return OperatorOrder{}, err
	}
	result := OperatorOrder{Order: order, PlanCode: names[order.PlanID][0]}
	if err := s.DB.WithContext(ctx).Raw(`SELECT source,reference,amount,outcome,created_at FROM platform.billing_payments WHERE order_code=? ORDER BY created_at`, code).Scan(&result.Payments).Error; err != nil {
		return OperatorOrder{}, err
	}
	return result, nil
}
