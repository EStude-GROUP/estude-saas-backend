package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/billing"
	"github.com/EStude-IUH/estude-backend/internal/modules/contracts"
	"github.com/EStude-IUH/estude-backend/internal/modules/control"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/config"
	"github.com/EStude-IUH/estude-backend/internal/platform/database"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/mailer"
	"github.com/EStude-IUH/estude-backend/internal/platform/payos/payostest"
	"github.com/EStude-IUH/estude-backend/internal/platform/security"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/EStude-IUH/estude-backend/internal/transport/httpapi"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const buyerPassword = "Mua-Goi-Pass-123!"

func TestBillingPayOS(t *testing.T) {
	dsn := os.Getenv("ESTUDE_TEST_OWNER_URL")
	if dsn == "" {
		t.Skip("run scripts/test-g01.sh")
	}
	u, err := url.Parse(dsn)
	must(t, err)
	if u.Path != "/estude_saas_test" || os.Getenv("ESTUDE_INTEGRATION_ISOLATED") != "1" {
		t.Fatal("refusing non-isolated database")
	}
	ctx := context.Background()
	owner, err := database.Open(dsn)
	must(t, err)
	defer database.Close(owner)
	must(t, tenancy.MigrateControl(ctx, owner))
	connect := func(role, pass string) *gorm.DB {
		c := *u
		c.User = url.UserPassword(role, pass)
		db, err := database.Open(c.String())
		must(t, err)
		t.Cleanup(func() { database.Close(db) })
		return db
	}
	ctl := connect("estude_control", "local_control_password")
	apiDB := connect("estude_api", "local_api_password")
	cache, _, err := jobs.Redis(os.Getenv("ESTUDE_TEST_REDIS_URL"))
	must(t, err)
	defer cache.Close()

	fake := payostest.New()
	defer fake.Close()
	ctlSvc := &billing.Service{DB: ctl, Gateway: fake.Client(), PublicURL: "http://platform.localhost", PortalScheme: "http"}
	apiSvc := &billing.Service{DB: apiDB, Gateway: fake.Client(), PortalScheme: "http"}
	cfg := config.Config{Environment: "development", PlatformHost: "platform.localhost", JWTSecret: strings.Repeat("billing-school-", 3), JWTIssuer: "billing", JWTAudience: "school", AccessTTL: time.Minute, SessionTTL: time.Hour}
	opSvc := &control.Service{DB: ctl, Secret: strings.Repeat("billing-console-", 3), Issuer: "billing-test"}
	platform := (&httpapi.Server{Config: cfg, DB: ctl, Redis: cache, Control: opSvc, Billing: ctlSvc}).Router()
	store := tenancy.NewStore(apiDB)
	ids := &identity.Service{Store: store, Config: cfg, Tokens: security.Tokens{Config: cfg}}
	school := (&httpapi.Server{Config: cfg, DB: apiDB, Redis: cache, Tenants: store, Identity: ids, Billing: apiSvc}).Router()

	call := func(router http.Handler, method, host, path string, body any, mutate func(*http.Request)) *httptest.ResponseRecorder {
		t.Helper()
		var content bytes.Buffer
		switch b := body.(type) {
		case nil:
		case []byte:
			content.Write(b)
		default:
			must(t, json.NewEncoder(&content).Encode(b))
		}
		req := httptest.NewRequest(method, "http://"+host+path, &content)
		req.Header.Set("Content-Type", "application/json")
		if mutate != nil {
			mutate(req)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	clients := 0
	// Every call comes from a fresh client address so the per-IP limiter does not
	// interfere; the limiter has its own test below.
	freshClient := func(r *http.Request) {
		clients++
		r.RemoteAddr = fmt.Sprintf("10.%d.%d.9:4000", clients/250, clients%250)
	}
	pub := func(method, path string, body any) *httptest.ResponseRecorder {
		return call(platform, method, "platform.localhost", "/api/platform/v1/public/billing"+path, body, freshClient)
	}
	decode := func(rec *httptest.ResponseRecorder, want int, out any) {
		t.Helper()
		if rec.Code != want {
			t.Fatalf("status %d want %d: %s", rec.Code, want, rec.Body.String())
		}
		if out != nil {
			var env struct{ Data json.RawMessage }
			must(t, json.Unmarshal(rec.Body.Bytes(), &env))
			must(t, json.Unmarshal(env.Data, out))
		}
	}
	webhook := func(body []byte) *httptest.ResponseRecorder {
		return call(platform, "POST", "platform.localhost", "/api/platform/v1/public/billing/payos/webhook", body, freshClient)
	}
	payByWebhook := func(code int64) *httptest.ResponseRecorder {
		link, ok := fake.Link(code)
		if !ok {
			t.Fatalf("payOS has no link for %d", code)
		}
		return webhook(payostest.WebhookBody(code, link.Amount, "FT"+strconv.FormatInt(code, 10), link.PaymentLinkID))
	}
	type orderRow struct {
		Status, FulfilmentStatus string
		FulfilmentError          *string
		Amount, CreditAmount     int64
		Kind                     string
		TenantID                 *uuid.UUID
		AdminPasswordHash        *string
		PeriodStart, PeriodEnd   *time.Time
	}
	row := func(code int64) orderRow {
		t.Helper()
		var r orderRow
		must(t, owner.Raw(`SELECT status,fulfilment_status,fulfilment_error,amount,credit_amount,kind,tenant_id,admin_password_hash,period_start,period_end FROM platform.billing_orders WHERE order_code=?`, code).Scan(&r).Error)
		return r
	}
	planID := func(code string) uuid.UUID {
		var id uuid.UUID
		must(t, owner.Raw(`SELECT id FROM platform.plans WHERE code=?`, code).Row().Scan(&id))
		return id
	}
	price := func(plan, cycle string) int64 {
		var v int64
		must(t, owner.Raw(`SELECT amount_vnd FROM platform.plan_prices WHERE plan_id=? AND cycle=?`, planID(plan), cycle).Scan(&v).Error)
		return v
	}
	newOrder := func(slug, plan, cycle, email string) (billing.Created, *httptest.ResponseRecorder) {
		rec := pub("POST", "/orders", map[string]any{"planCode": plan, "cycle": cycle, "schoolName": "Trường " + slug, "slug": slug, "adminAccount": "owner." + slug[:4], "adminPassword": buyerPassword, "contactName": "Nguyễn Văn Mua", "contactEmail": email, "contactPhone": "0901234567", "termsAccepted": true, "termsVersion": contracts.Version})
		var created billing.Created
		if rec.Code == 201 {
			decode(rec, 201, &created)
		}
		return created, rec
	}
	suffix := uuid.NewString()[:8]
	var mainSlug = "mua-" + suffix
	var mainOrder billing.Created
	var tenant tenancy.Tenant

	t.Run("catalog_prices_and_privilege_boundaries", func(t *testing.T) {
		var out struct {
			Plans           []billing.Offer
			PaymentsEnabled bool
		}
		decode(pub("GET", "/plans", nil), 200, &out)
		codes := []string{}
		for _, p := range out.Plans {
			codes = append(codes, p.Code)
			if p.Prices["MONTH"] <= 0 || p.Prices["YEAR"] <= 0 || p.Limits["ai_tokens"] <= 0 {
				t.Fatalf("incomplete offer %+v", p)
			}
		}
		if strings.Join(codes, ",") != "basic,standard,premium" || !out.PaymentsEnabled {
			t.Fatalf("catalogue %v enabled=%v (trial plan must not be on sale)", codes, out.PaymentsEnabled)
		}
		var hash *string
		if err := ctl.Raw(`SELECT admin_password_hash FROM platform.billing_orders LIMIT 1`).Scan(&hash).Error; err == nil {
			t.Fatal("control role can read stored password hashes")
		}
		if err := apiDB.Raw(`SELECT contact_email FROM platform.billing_orders LIMIT 1`).Scan(&hash).Error; err == nil {
			t.Fatal("school API role can read buyer contact data")
		}
		if err := apiDB.Exec(`SELECT platform.billing_apply(gen_random_uuid())`).Error; err == nil {
			t.Fatal("runtime role can call internal billing functions")
		}
		if err := ctl.Exec(`SELECT platform.billing_finish_new(gen_random_uuid(),gen_random_uuid())`).Error; err == nil {
			t.Fatal("control role can call the provisioner-only function")
		}
		if err := ctl.Exec(`UPDATE platform.plan_prices SET amount_vnd=2000`).Error; err != nil {
			t.Fatal("control role should manage prices:", err)
		}
		must(t, owner.Exec(`UPDATE platform.plan_prices SET amount_vnd=CASE plan_id WHEN '20000000-0000-4000-8000-000000000002' THEN CASE cycle WHEN 'MONTH' THEN 299000 ELSE 2990000 END WHEN '20000000-0000-4000-8000-000000000003' THEN CASE cycle WHEN 'MONTH' THEN 799000 ELSE 7990000 END ELSE CASE cycle WHEN 'MONTH' THEN 1999000 ELSE 19990000 END END`).Error)
	})

	t.Run("new_school_checkout_server_side_price_and_validation", func(t *testing.T) {
		// The client cannot send an amount, tenant or price.
		bad := pub("POST", "/orders", map[string]any{"planCode": "basic", "cycle": "MONTH", "amount": 2000})
		if bad.Code != 400 {
			t.Fatal("client-supplied amount must be rejected:", bad.Code)
		}
		for name, body := range map[string]map[string]any{
			"reserved slug": {"planCode": "basic", "cycle": "MONTH", "schoolName": "Trường", "slug": "admin", "adminAccount": "owner01", "adminPassword": buyerPassword, "contactName": "Mua", "contactEmail": "a@example.com"},
			"trial plan":    {"planCode": "starter", "cycle": "MONTH", "schoolName": "Trường", "slug": "ok-" + suffix, "adminAccount": "owner01", "adminPassword": buyerPassword, "contactName": "Mua", "contactEmail": "a@example.com"},
			"bad cycle":     {"planCode": "basic", "cycle": "WEEK", "schoolName": "Trường", "slug": "ok-" + suffix, "adminAccount": "owner01", "adminPassword": buyerPassword, "contactName": "Mua", "contactEmail": "a@example.com"},
			"weak password": {"planCode": "basic", "cycle": "MONTH", "schoolName": "Trường", "slug": "ok-" + suffix, "adminAccount": "owner01", "adminPassword": "123", "contactName": "Mua", "contactEmail": "a@example.com"},
			"bad email":     {"planCode": "basic", "cycle": "MONTH", "schoolName": "Trường", "slug": "ok-" + suffix, "adminAccount": "owner01", "adminPassword": buyerPassword, "contactName": "Mua", "contactEmail": "nope"},
		} {
			body["termsAccepted"], body["termsVersion"] = true, contracts.Version
			if rec := pub("POST", "/orders", body); rec.Code != 400 {
				t.Fatalf("%s: got %d %s", name, rec.Code, rec.Body.String())
			}
		}
		for name, terms := range map[string]map[string]any{
			"missing":       {},
			"declined":      {"termsAccepted": false, "termsVersion": contracts.Version},
			"stale version": {"termsAccepted": true, "termsVersion": "1999-01-01"},
		} {
			body := map[string]any{"planCode": "basic", "cycle": "MONTH", "schoolName": "Trường", "slug": "terms-" + suffix, "adminAccount": "owner01", "adminPassword": buyerPassword, "contactName": "Mua", "contactEmail": "terms@example.com"}
			for key, value := range terms {
				body[key] = value
			}
			rec := pub("POST", "/orders", body)
			if rec.Code != 400 || !strings.Contains(rec.Body.String(), "TERMS_NOT_ACCEPTED") {
				t.Fatalf("terms %s: got %d %s", name, rec.Code, rec.Body.String())
			}
		}
		var rec *httptest.ResponseRecorder
		mainOrder, rec = newOrder(mainSlug, "basic", "MONTH", "mua@example.com")
		if rec.Code != 201 || mainOrder.OrderCode == 0 || mainOrder.AccessToken == "" || !strings.HasPrefix(mainOrder.CheckoutURL, fake.Server.URL) {
			t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
		}
		if mainOrder.Amount != price("basic", "MONTH") || mainOrder.Kind != "NEW" {
			t.Fatalf("amount must be the catalogue price, got %d", mainOrder.Amount)
		}
		link, _ := fake.Link(mainOrder.OrderCode)
		if link.Amount != mainOrder.Amount || link.Description != "ESTUDE" || !strings.Contains(link.ReturnURL, fmt.Sprintf("orderCode=%d", mainOrder.OrderCode)) || !strings.HasPrefix(link.ReturnURL, "http://platform.localhost/payment/result") || link.ExpiredAt == 0 {
			t.Fatalf("payOS link %+v", link)
		}
		r := row(mainOrder.OrderCode)
		if r.Status != "PENDING" || r.AdminPasswordHash == nil || strings.Contains(*r.AdminPasswordHash, buyerPassword) || !strings.HasPrefix(*r.AdminPasswordHash, "$argon2id$") {
			t.Fatalf("order row %+v", r)
		}
		if strings.Contains(rec.Body.String(), buyerPassword) || strings.Contains(rec.Body.String(), "argon2id") {
			t.Fatal("password material in the response")
		}
		// Slug is reserved, case/format variants do not bypass it.
		if _, dup := newOrder(mainSlug, "basic", "MONTH", "other@example.com"); dup.Code != 409 {
			t.Fatal("reserved slug accepted twice:", dup.Code)
		}
		var avail struct {
			Available bool
			Reason    string
		}
		decode(pub("GET", "/slug-check?slug="+mainSlug, nil), 200, &avail)
		if avail.Available || avail.Reason != "TAKEN" {
			t.Fatalf("slug-check %+v", avail)
		}
		decode(pub("GET", "/slug-check?slug=free-"+suffix, nil), 200, &avail)
		if !avail.Available {
			t.Fatal("free slug reported taken")
		}
	})

	t.Run("status_requires_token_and_unpaid_stays_pending", func(t *testing.T) {
		path := fmt.Sprintf("/orders/%d", mainOrder.OrderCode)
		if rec := pub("GET", path+"?token="+strings.Repeat("x", 43), nil); rec.Code != 404 {
			t.Fatal("wrong token must look like an unknown order:", rec.Code)
		}
		if rec := pub("GET", path, nil); rec.Code != 404 {
			t.Fatal("missing token accepted")
		}
		if rec := pub("GET", "/orders/123456?token="+mainOrder.AccessToken, nil); rec.Code != 404 {
			t.Fatal("unknown order should be 404")
		}
		var view billing.StatusView
		decode(pub("GET", path+"?token="+mainOrder.AccessToken, nil), 200, &view)
		if view.Status != "PENDING" || view.CheckoutURL == "" || view.PortalURL != "" {
			t.Fatalf("view %+v", view)
		}
		if strings.Contains(fmt.Sprint(view), "mua@example.com") {
			t.Fatal("contact data leaked to status view")
		}
	})

	t.Run("webhook_forged_wrong_amount_and_unknown", func(t *testing.T) {
		code := mainOrder.OrderCode
		link, _ := fake.Link(code)
		if rec := webhook(payostest.TamperedWebhookBody(code, 2000, link.Amount, "FTX", link.PaymentLinkID)); rec.Code != 400 {
			t.Fatalf("forged webhook accepted: %d", rec.Code)
		}
		if rec := webhook([]byte(`{"data":{"orderCode":1},"signature":"00"}`)); rec.Code != 400 {
			t.Fatal("garbage signature accepted")
		}
		if rec := webhook([]byte(`not json`)); rec.Code != 400 {
			t.Fatal("garbage body accepted")
		}
		if r := row(code); r.Status != "PENDING" {
			t.Fatal("forged webhook changed the order")
		}
		// Genuine signature but an amount that does not match the order.
		if rec := webhook(payostest.WebhookBody(code, link.Amount-1000, "FTLOW", link.PaymentLinkID)); rec.Code != 200 {
			t.Fatal("authenticated mismatch should be acknowledged:", rec.Code)
		}
		if r := row(code); r.Status != "PENDING" || r.FulfilmentStatus != "NONE" {
			t.Fatal("underpayment activated the plan")
		}
		var outcome string
		must(t, owner.Raw(`SELECT outcome FROM platform.billing_payments WHERE order_code=? AND reference='FTLOW'`, code).Scan(&outcome).Error)
		if outcome != "AMOUNT_MISMATCH" {
			t.Fatalf("mismatch not recorded: %q", outcome)
		}
		// A different payment link id for the same order code is refused.
		if rec := webhook(payostest.WebhookBody(code, link.Amount, "FTLINK", "otherlink")); rec.Code != 200 || row(code).Status != "PENDING" {
			t.Fatal("link mismatch accepted")
		}
		// Unknown order codes (payOS "confirm webhook" probe) are acknowledged and ignored.
		if rec := webhook(payostest.WebhookBody(123, 3000, "TF230204212323", "124c33293c43417ab7879e14c8d9eb18")); rec.Code != 200 {
			t.Fatal("unknown order must be acknowledged, got", rec.Code)
		}
	})

	t.Run("valid_webhook_is_idempotent_and_provisions_school", func(t *testing.T) {
		code := mainOrder.OrderCode
		for i := 0; i < 3; i++ {
			if rec := payByWebhook(code); rec.Code != 200 {
				t.Fatalf("webhook %d: %d %s", i, rec.Code, rec.Body.String())
			}
		}
		r := row(code)
		if r.Status != "PAID" || r.FulfilmentStatus != "PENDING" || r.PeriodEnd == nil || r.AdminPasswordHash == nil {
			t.Fatalf("after payment %+v", r)
		}
		var applied int
		must(t, owner.Raw(`SELECT count(*) FROM platform.billing_payments WHERE order_code=? AND outcome='APPLIED'`, code).Scan(&applied).Error)
		if applied != 1 {
			t.Fatalf("payment applied %d times", applied)
		}
		var existing int
		must(t, owner.Raw(`SELECT count(*) FROM platform.tenants WHERE slug=?`, mainSlug).Scan(&existing).Error)
		if existing != 0 {
			t.Fatal("school must be created by the provisioner, not the webhook")
		}
		// The slug stays reserved while the paid order awaits provisioning.
		if _, dup := newOrder(mainSlug, "basic", "MONTH", "late@example.com"); dup.Code != 409 {
			t.Fatal("paid-but-unprovisioned slug was released")
		}
		worked, err := billing.ProcessPaidOrders(ctx, owner, "localhost")
		must(t, err)
		if !worked {
			t.Fatal("provisioner found nothing to do")
		}
		r = row(code)
		if r.FulfilmentStatus != "DONE" || r.TenantID == nil || r.AdminPasswordHash != nil {
			t.Fatalf("after fulfilment %+v (credential hash must be erased)", r)
		}
		must(t, owner.Raw(`SELECT * FROM platform.tenants WHERE slug=?`, mainSlug).Scan(&tenant).Error)
		if tenant.ID != *r.TenantID || tenant.Status != "ACTIVE" {
			t.Fatalf("tenant %+v", tenant)
		}
		var sub struct {
			PlanID    uuid.UUID
			Status    string
			PeriodEnd time.Time
		}
		must(t, owner.Raw(`SELECT plan_id,status,period_end FROM platform.tenant_subscriptions WHERE tenant_id=?`, tenant.ID).Scan(&sub).Error)
		if sub.PlanID != planID("basic") || sub.Status != "ACTIVE" || sub.PeriodEnd.Sub(*r.PeriodEnd).Abs() > time.Second {
			t.Fatalf("subscription %+v order period end %v", sub, r.PeriodEnd)
		}
		var monthsAhead float64
		must(t, owner.Raw(`SELECT extract(epoch FROM (period_end-now()))/86400 FROM platform.tenant_subscriptions WHERE tenant_id=?`, tenant.ID).Scan(&monthsAhead).Error)
		if monthsAhead < 27.9 || monthsAhead > 31.1 {
			t.Fatalf("one month of service expected, got %.1f days", monthsAhead)
		}
		var invoices int
		must(t, owner.Raw(`SELECT count(*) FROM platform.billing_invoices WHERE order_id=(SELECT id FROM platform.billing_orders WHERE order_code=?) AND invoice_no LIKE 'EST-%'`, code).Scan(&invoices).Error)
		var domains int
		must(t, owner.Raw(`SELECT count(*) FROM platform.tenant_domains WHERE tenant_id=?`, tenant.ID).Scan(&domains).Error)
		if invoices != 1 || domains != 4 {
			t.Fatalf("invoices=%d domains=%d", invoices, domains)
		}
		// The buyer-chosen credential works; no password was ever sent anywhere.
		if _, err := ids.Login(ctx, tenant, "admin", "owner."+mainSlug[:4], buyerPassword, "test", "127.0.0.1"); err != nil {
			t.Fatal("buyer cannot sign in to the new school:", err)
		}
		// Provisioning twice is impossible; the slug is now a real school.
		if again, err := billing.ProcessPaidOrders(ctx, owner, "localhost"); err != nil || again {
			t.Fatalf("second pass worked=%v err=%v", again, err)
		}
		var view billing.StatusView
		decode(pub("GET", fmt.Sprintf("/orders/%d?token=%s", code, mainOrder.AccessToken), nil), 200, &view)
		if view.Status != "PAID" || view.FulfilmentStatus != "DONE" || view.PortalURL != "http://admin-"+mainSlug+".localhost:8091/login" || view.PlanName != "Cơ bản" {
			t.Fatalf("view %+v", view)
		}
		// A paid order cannot be cancelled afterwards.
		if rec := pub("POST", fmt.Sprintf("/orders/%d/cancel", code), map[string]string{"token": mainOrder.AccessToken}); rec.Code != 200 || row(code).Status != "PAID" {
			t.Fatal("cancel altered a paid order")
		}
	})

	t.Run("return_url_reconciles_with_payos_without_webhook", func(t *testing.T) {
		slug := "rec-" + suffix
		created, rec := newOrder(slug, "standard", "YEAR", "rec@example.com")
		if rec.Code != 201 || created.Amount != price("standard", "YEAR") {
			t.Fatal(rec.Code, rec.Body.String())
		}
		path := fmt.Sprintf("/orders/%d?token=%s", created.OrderCode, created.AccessToken)
		var view billing.StatusView
		decode(pub("GET", path, nil), 200, &view)
		if view.Status != "PENDING" {
			t.Fatal("unpaid order changed state", view)
		}
		fake.SetStatus(created.OrderCode, "PAID")
		decode(pub("GET", path, nil), 200, &view)
		if view.Status != "PAID" || view.FulfilmentStatus != "PENDING" {
			t.Fatalf("return page did not reconcile: %+v", view)
		}
		// The late webhook for the same payment is a harmless duplicate.
		link, _ := fake.Link(created.OrderCode)
		if rec := webhook(payostest.WebhookBody(created.OrderCode, link.Amount, "FTDUP", link.PaymentLinkID)); rec.Code != 200 {
			t.Fatal(rec.Code)
		}
		var applied int
		must(t, owner.Raw(`SELECT count(*) FROM platform.billing_payments WHERE order_code=? AND outcome='APPLIED'`, created.OrderCode).Scan(&applied).Error)
		if applied != 1 {
			t.Fatalf("applied %d times", applied)
		}
		worked, err := billing.ProcessPaidOrders(ctx, owner, "localhost")
		must(t, err)
		var sub struct {
			Code      string
			PeriodEnd time.Time
		}
		must(t, owner.Raw(`SELECT p.code,s.period_end FROM platform.tenant_subscriptions s JOIN platform.plans p ON p.id=s.plan_id JOIN platform.tenants t ON t.id=s.tenant_id WHERE t.slug=?`, slug).Scan(&sub).Error)
		if !worked || sub.Code != "standard" || sub.PeriodEnd.Before(time.Now().Add(364*24*time.Hour)) {
			t.Fatalf("yearly purchase not applied: worked=%v %+v", worked, sub)
		}
	})

	t.Run("cancel_expire_and_slug_release", func(t *testing.T) {
		slug := "can-" + suffix
		created, rec := newOrder(slug, "basic", "MONTH", "can@example.com")
		if rec.Code != 201 {
			t.Fatal(rec.Body.String())
		}
		var view billing.StatusView
		decode(pub("POST", fmt.Sprintf("/orders/%d/cancel", created.OrderCode), map[string]string{"token": created.AccessToken}), 200, &view)
		if view.Status != "CANCELLED" {
			t.Fatalf("view %+v", view)
		}
		if l, _ := fake.Link(created.OrderCode); l.Status != "CANCELLED" {
			t.Fatal("payOS link not cancelled")
		}
		if r := row(created.OrderCode); r.AdminPasswordHash != nil {
			t.Fatal("password hash kept after cancellation")
		}
		again, rec := newOrder(slug, "basic", "MONTH", "can@example.com")
		if rec.Code != 201 {
			t.Fatal("slug not released after cancellation:", rec.Body.String())
		}
		must(t, owner.Exec(`UPDATE platform.billing_orders SET expires_at=now()-interval '10 minutes' WHERE order_code=?`, again.OrderCode).Error)
		orders, _, err := billing.Sweep(ctx, owner)
		must(t, err)
		if orders < 1 || row(again.OrderCode).Status != "EXPIRED" || row(again.OrderCode).AdminPasswordHash != nil {
			t.Fatal("expiry sweep failed")
		}
		// payOS reporting EXPIRED/CANCELLED is mirrored on return.
		third, _ := newOrder(slug, "basic", "MONTH", "can@example.com")
		fake.SetStatus(third.OrderCode, "EXPIRED")
		decode(pub("GET", fmt.Sprintf("/orders/%d?token=%s", third.OrderCode, third.AccessToken), nil), 200, &view)
		if view.Status != "EXPIRED" {
			t.Fatalf("view %+v", view)
		}
	})

	t.Run("idempotent_create_and_gateway_failure", func(t *testing.T) {
		in := billing.CreateInput{PlanCode: "basic", Cycle: "MONTH", Contact: billing.Contact{Name: "Mua Hang", Email: "idem@example.com"},
			School: billing.NewSchool{Name: "Trường Idem", Slug: "idem-" + suffix, AdminAccount: "owner.idem", AdminPassword: buyerPassword}, IdempotencyKey: "idem-key-" + suffix + "-0001"}
		first, err := ctlSvc.CreateOrder(ctx, in)
		must(t, err)
		second, err := ctlSvc.CreateOrder(ctx, in)
		must(t, err)
		if first.OrderCode != second.OrderCode || second.CheckoutURL != first.CheckoutURL || second.AccessToken != "" {
			t.Fatalf("replay created a second order or leaked the token: %+v %+v", first, second)
		}
		var links int
		for _, call := range fake.Calls {
			if strings.HasPrefix(call, "POST /v2/payment-requests") && !strings.HasSuffix(call, "/cancel") {
				links++
			}
		}
		in.PlanCode = "premium"
		if _, err := ctlSvc.CreateOrder(ctx, in); err != billing.ErrIdempotency {
			t.Fatalf("key reuse with other parameters: %v", err)
		}
		fake.FailCreate = true
		in.IdempotencyKey, in.School.Slug = "", "gw-"+suffix
		in.PlanCode = "basic"
		if _, err := ctlSvc.CreateOrder(ctx, in); err == nil {
			t.Fatal("gateway failure not reported")
		}
		fake.FailCreate = false
		var open int
		must(t, owner.Raw(`SELECT count(*) FROM platform.billing_orders WHERE slug=? AND status='PENDING'`, "gw-"+suffix).Scan(&open).Error)
		if open != 0 {
			t.Fatal("failed checkout left a reservation behind")
		}
		_ = links
	})

	paySvc := func(svc *billing.Service, code int64) {
		t.Helper()
		link, _ := fake.Link(code)
		_, err := svc.HandleWebhook(ctx, payostest.WebhookBody(code, link.Amount, "FT"+strconv.FormatInt(code, 10), link.PaymentLinkID))
		must(t, err)
	}
	periodEnd := func() time.Time {
		var end time.Time
		must(t, owner.Raw(`SELECT period_end FROM platform.tenant_subscriptions WHERE tenant_id=?`, tenant.ID).Scan(&end).Error)
		return end
	}
	addCycle := func(at time.Time, cycle string) time.Time {
		var out time.Time
		must(t, owner.Raw(`SELECT platform.billing_add_cycle(?,?)`, at, cycle).Scan(&out).Error)
		return out
	}
	renew := func(plan, cycle string) billing.Created {
		created, err := apiSvc.CreateOrder(ctx, billing.CreateInput{TenantID: tenant.ID, PlanCode: plan, Cycle: cycle, Contact: billing.Contact{Name: "Quản trị", Email: "admin@example.com"}, ReturnBase: "http://admin-" + mainSlug + ".localhost"})
		must(t, err)
		return created
	}

	t.Run("renew_monthly_then_yearly_accumulates_remaining_time", func(t *testing.T) {
		before := periodEnd()
		o := renew("basic", "MONTH")
		if o.Kind != "RENEW" || o.Amount != price("basic", "MONTH") {
			t.Fatalf("%+v", o)
		}
		link, _ := fake.Link(o.OrderCode)
		if !strings.HasPrefix(link.ReturnURL, "http://admin-"+mainSlug+".localhost/admin/settings/billing?orderCode=") {
			t.Fatal("return URL", link.ReturnURL)
		}
		paySvc(apiSvc, o.OrderCode)
		if got, want := periodEnd(), addCycle(before, "MONTH"); got.Sub(want).Abs() > time.Second {
			t.Fatalf("monthly renewal: %v want %v", got, want)
		}
		before = periodEnd()
		y := renew("basic", "YEAR")
		if y.Amount != price("basic", "YEAR") {
			t.Fatal(y.Amount)
		}
		paySvc(apiSvc, y.OrderCode)
		if got, want := periodEnd(), addCycle(before, "YEAR"); got.Sub(want).Abs() > time.Second {
			t.Fatalf("yearly renewal: %v want %v", got, want)
		}
		var invoices int
		must(t, owner.Raw(`SELECT count(*) FROM platform.billing_invoices WHERE tenant_id=?`, tenant.ID).Scan(&invoices).Error)
		if invoices != 3 {
			t.Fatalf("invoices=%d", invoices)
		}
		// Duplicate delivery changes nothing.
		before = periodEnd()
		paySvc(apiSvc, y.OrderCode)
		if periodEnd() != before {
			t.Fatal("duplicate webhook extended the subscription twice")
		}
	})

	t.Run("one_open_checkout_per_school_and_replacement", func(t *testing.T) {
		a := renew("basic", "MONTH")
		b := renew("basic", "YEAR") // replaces a
		if row(a.OrderCode).Status != "CANCELLED" || row(b.OrderCode).Status != "PENDING" {
			t.Fatalf("a=%s b=%s", row(a.OrderCode).Status, row(b.OrderCode).Status)
		}
		if l, _ := fake.Link(a.OrderCode); l.Status != "CANCELLED" {
			t.Fatal("old payOS link still payable")
		}
		view, err := apiSvc.TenantCancel(ctx, tenant.ID, b.OrderCode)
		must(t, err)
		if view.Status != "CANCELLED" {
			t.Fatal(view.Status)
		}
		// Another school cannot see or cancel this order.
		other := provision(t, owner, "other-"+suffix, "Other")
		if _, err := apiSvc.TenantOrderStatus(ctx, other.ID, b.OrderCode); err != billing.ErrNotFound {
			t.Fatalf("cross-tenant order access: %v", err)
		}
		if _, err := apiSvc.TenantCancel(ctx, other.ID, b.OrderCode); err != billing.ErrNotFound {
			t.Fatalf("cross-tenant cancel: %v", err)
		}
	})

	t.Run("upgrade_credits_unused_value_and_blocks_downgrade", func(t *testing.T) {
		// Pretend the last paid order covers a 30-day period, 20 days of which remain.
		must(t, owner.Exec(`UPDATE platform.billing_orders SET superseded_by=NULL WHERE tenant_id=?`, tenant.ID).Error)
		must(t, owner.Exec(`UPDATE platform.billing_orders SET superseded_by=(SELECT id FROM platform.billing_orders WHERE tenant_id=? AND status='PAID' ORDER BY created_at DESC LIMIT 1) WHERE tenant_id=? AND status='PAID' AND created_at<(SELECT max(created_at) FROM platform.billing_orders WHERE tenant_id=? AND status='PAID')`, tenant.ID, tenant.ID, tenant.ID).Error)
		var lastID uuid.UUID
		must(t, owner.Raw(`SELECT id FROM platform.billing_orders WHERE tenant_id=? AND status='PAID' AND superseded_by IS NULL`, tenant.ID).Row().Scan(&lastID))
		must(t, owner.Exec(`UPDATE platform.billing_orders SET amount=299000,value_amount=299000,credit_amount=0,list_amount=299000,period_start=now()-interval '10 days',period_end=now()+interval '20 days' WHERE id=?`, lastID).Error)
		must(t, owner.Exec(`UPDATE platform.tenant_subscriptions SET period_end=now()+interval '20 days',period_start=current_date-10 WHERE tenant_id=?`, tenant.ID).Error)
		var paid int64
		must(t, owner.Raw(`SELECT value_amount FROM platform.billing_orders WHERE id=?`, lastID).Scan(&paid).Error)
		wantCredit := paid * 20 / 30
		q, err := apiSvc.QuoteFor(ctx, tenant.ID, planID("standard"), "MONTH")
		must(t, err)
		if q.Kind != "UPGRADE" || q.ListAmount != price("standard", "MONTH") || q.Credit < wantCredit-100 || q.Credit > wantCredit+100 || q.Amount != q.ListAmount-q.Credit {
			t.Fatalf("quote %+v, expected credit about %d", q, wantCredit)
		}
		if _, err := apiSvc.QuoteFor(ctx, tenant.ID, planID("starter"), "MONTH"); err == nil {
			t.Fatal("trial plan quoted")
		}
		up := renew("standard", "MONTH")
		if up.Kind != "UPGRADE" || up.Amount != q.Amount && (up.Amount-q.Amount > 100 || q.Amount-up.Amount > 100) {
			t.Fatalf("order %+v quote %+v", up, q)
		}
		r := row(up.OrderCode)
		if r.CreditAmount != q.Credit && (r.CreditAmount-q.Credit > 100 || q.Credit-r.CreditAmount > 100) {
			t.Fatalf("credit stored %d quote %d", r.CreditAmount, q.Credit)
		}
		paySvc(apiSvc, up.OrderCode)
		var sub struct {
			Code      string
			Status    string
			PeriodEnd time.Time
		}
		must(t, owner.Raw(`SELECT p.code,s.status,s.period_end FROM platform.tenant_subscriptions s JOIN platform.plans p ON p.id=s.plan_id WHERE s.tenant_id=?`, tenant.ID).Scan(&sub).Error)
		if sub.Code != "standard" || sub.Status != "ACTIVE" || sub.PeriodEnd.Sub(addCycle(time.Now(), "MONTH")).Abs() > time.Minute {
			t.Fatalf("after upgrade %+v", sub)
		}
		var superseded bool
		must(t, owner.Raw(`SELECT superseded_by IS NOT NULL FROM platform.billing_orders WHERE id=?`, lastID).Scan(&superseded).Error)
		if !superseded {
			t.Fatal("credited order can be credited again")
		}
		// A second upgrade credits only what the first upgrade is still worth.
		prem, err := apiSvc.QuoteFor(ctx, tenant.ID, planID("premium"), "MONTH")
		must(t, err)
		if prem.Credit < r.Amount+r.CreditAmount-2000 || prem.Credit > r.Amount+r.CreditAmount {
			t.Fatalf("second quote %+v after upgrade value %d", prem, r.Amount+r.CreditAmount)
		}
		// While the paid plan is active, lower tiers are not sold online.
		if _, err := apiSvc.CreateOrder(ctx, billing.CreateInput{TenantID: tenant.ID, PlanCode: "basic", Cycle: "MONTH", Contact: billing.Contact{Name: "Quản trị", Email: "admin@example.com"}, ReturnBase: "http://x.localhost"}); err != billing.ErrDowngrade {
			t.Fatalf("downgrade: %v", err)
		}
		// The new plan's limits apply immediately.
		var maxTokens int64
		must(t, owner.Raw(`SELECT l.max_amount FROM platform.tenant_subscriptions s JOIN platform.plan_limits l ON l.plan_id=s.plan_id AND l.resource='ai_tokens' WHERE s.tenant_id=?`, tenant.ID).Scan(&maxTokens).Error)
		if maxTokens != 5000000 {
			t.Fatal("standard limits not in effect", maxTokens)
		}
	})

	t.Run("lapsed_subscription_blocks_quota_then_renewal_restarts_from_payment", func(t *testing.T) {
		must(t, owner.Exec(`UPDATE platform.tenant_subscriptions SET period_start=current_date-40,period_end=now()-interval '2 days' WHERE tenant_id=?`, tenant.ID).Error)
		reserve := func() error {
			return store.Within(ctx, tenant, func(tx *gorm.DB) error {
				_, err := saasReserve(tx, "ai_tokens", 10, "lapse-"+uuid.NewString())
				return err
			})
		}
		if err := reserve(); err == nil {
			t.Fatal("expired subscription still grants quota")
		}
		_, subs, err := billing.Sweep(ctx, owner)
		must(t, err)
		var status string
		must(t, owner.Raw(`SELECT status FROM platform.tenant_subscriptions WHERE tenant_id=?`, tenant.ID).Scan(&status).Error)
		if subs < 1 || status != "EXPIRED" {
			t.Fatalf("sweep: subs=%d status=%s", subs, status)
		}
		// Expired + same plan (standard) renewal: new period starts at payment, not at the old expiry.
		o := renew("standard", "MONTH")
		if o.Kind != "RENEW" || o.Amount != price("standard", "MONTH") {
			t.Fatalf("%+v", o)
		}
		paySvc(apiSvc, o.OrderCode)
		must(t, owner.Raw(`SELECT status FROM platform.tenant_subscriptions WHERE tenant_id=?`, tenant.ID).Scan(&status).Error)
		if status != "ACTIVE" || periodEnd().Sub(addCycle(time.Now(), "MONTH")).Abs() > time.Minute {
			t.Fatalf("status=%s end=%v", status, periodEnd())
		}
		if err := reserve(); err != nil {
			t.Fatal("renewed subscription refuses quota:", err)
		}
	})

	t.Run("yearly_subscription_gets_a_quota_allowance_every_month", func(t *testing.T) {
		must(t, owner.Exec(`UPDATE platform.tenant_subscriptions SET period_start=current_date-70,period_end=now()+interval '300 days',status='ACTIVE' WHERE tenant_id=?`, tenant.ID).Error)
		var maxTokens int64
		must(t, owner.Raw(`SELECT l.max_amount FROM platform.tenant_subscriptions s JOIN platform.plan_limits l ON l.plan_id=s.plan_id AND l.resource='ai_tokens' WHERE s.tenant_id=?`, tenant.ID).Scan(&maxTokens).Error)
		take := func(key string, amount int64) error {
			return store.Within(ctx, tenant, func(tx *gorm.DB) error { _, err := saasReserve(tx, "ai_tokens", amount, key); return err })
		}
		must(t, take("year-a-"+suffix, maxTokens))
		if take("year-b-"+suffix, 1) == nil {
			t.Fatal("allowance exceeded within the same month")
		}
		// Same calendar month bucket as before; pretend the month rolled over.
		must(t, owner.Exec(`UPDATE platform.tenant_subscriptions SET period_start=current_date-100 WHERE tenant_id=?`, tenant.ID).Error)
		must(t, take("year-c-"+suffix, maxTokens))
	})

	t.Run("school_admin_http_routes_are_tenant_bound_and_admin_only", func(t *testing.T) {
		host := "admin-" + mainSlug + ".localhost"
		login := call(school, "POST", host, "/api/v1/auth/admin/login", map[string]string{"accountName": "owner." + mainSlug[:4], "password": buyerPassword}, func(r *http.Request) { r.Header.Set("Origin", "http://"+host) })
		var session struct{ AccessToken string }
		decode(login, 200, &session)
		auth := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+session.AccessToken) }
		if rec := call(school, "GET", host, "/api/v1/billing/overview", nil, nil); rec.Code != 401 {
			t.Fatal("unauthenticated overview:", rec.Code)
		}
		var overview billing.Overview
		decode(call(school, "GET", host, "/api/v1/billing/overview", nil, auth), 200, &overview)
		if overview.Subscription.PlanCode == "" || len(overview.Offers) != 3 || len(overview.Invoices) == 0 || !overview.Enabled {
			t.Fatalf("overview %+v", overview)
		}
		for _, o := range overview.Orders {
			if strings.Contains(fmt.Sprint(o), "@") {
				t.Fatal("contact data in the school view")
			}
		}
		// Price is never taken from the request.
		if rec := call(school, "POST", host, "/api/v1/billing/orders", map[string]any{"planCode": "premium", "cycle": "MONTH", "amount": 2000, "contactName": "Admin Truong", "contactEmail": "a@example.com"}, auth); rec.Code != 400 {
			t.Fatal("amount accepted from the client:", rec.Code)
		}
		var created billing.Created
		decode(call(school, "POST", host, "/api/v1/billing/orders", map[string]any{"planCode": "premium", "cycle": "YEAR", "contactName": "Admin Truong", "contactEmail": "a@example.com"}, auth), 201, &created)
		if created.Kind != "UPGRADE" || created.Amount <= 0 || created.Amount > price("premium", "YEAR") {
			t.Fatalf("created %+v", created)
		}
		link, _ := fake.Link(created.OrderCode)
		if !strings.HasPrefix(link.ReturnURL, "http://"+host+"/admin/settings/billing?orderCode=") || strings.Contains(link.ReturnURL, "token") {
			t.Fatal("return url", link.ReturnURL)
		}
		fake.SetStatus(created.OrderCode, "PAID")
		var polled billing.OrderView
		decode(call(school, "GET", host, fmt.Sprintf("/api/v1/billing/orders/%d", created.OrderCode), nil, auth), 200, &polled)
		if polled.Status != "PAID" || polled.FulfilmentStatus != "DONE" || polled.PlanCode != "premium" {
			t.Fatalf("return reconciliation: %+v", polled)
		}
		// Another school's administrator gets 404 for this order.
		otherHost := "admin-other-" + suffix + ".localhost"
		otherLogin := call(school, "POST", otherHost, "/api/v1/auth/admin/login", map[string]string{"accountName": "admin", "password": password}, func(r *http.Request) { r.Header.Set("Origin", "http://"+otherHost) })
		var otherSession struct{ AccessToken string }
		decode(otherLogin, 200, &otherSession)
		if rec := call(school, "GET", otherHost, fmt.Sprintf("/api/v1/billing/orders/%d", created.OrderCode), nil, func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+otherSession.AccessToken) }); rec.Code != 404 {
			t.Fatal("cross-school order visible:", rec.Code)
		}
	})

	t.Run("operator_console_lists_orders", func(t *testing.T) {
		account := "billing." + uuid.NewString()[:8]
		must(t, control.CreateOperator(owner, account, password))
		login, err := opSvc.Login(ctx, account, password)
		must(t, err)
		auth := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+login.AccessToken) }
		if rec := call(platform, "GET", "platform.localhost", "/api/platform/v1/billing/orders", nil, nil); rec.Code != 401 {
			t.Fatal("orders listed without operator session")
		}
		var orders []billing.OperatorOrder
		decode(call(platform, "GET", "platform.localhost", "/api/platform/v1/billing/orders?status=PAID&limit=50", nil, auth), 200, &orders)
		if len(orders) < 3 {
			t.Fatalf("orders %d", len(orders))
		}
		raw := call(platform, "GET", "platform.localhost", "/api/platform/v1/billing/orders", nil, auth).Body.String()
		if strings.Contains(raw, "argon2id") || strings.Contains(raw, "access_token") {
			t.Fatal("credential material in operator listing")
		}
		type revenueView struct {
			Summary struct {
				Total          int64 `json:"total"`
				Orders         int64 `json:"orders"`
				PreviousTotal  int64 `json:"previousTotal"`
				PreviousOrders int64 `json:"previousOrders"`
			} `json:"summary"`
			Series []struct {
				Key            string `json:"key"`
				Amount         int64  `json:"amount"`
				Orders         int64  `json:"orders"`
				PreviousAmount int64  `json:"previousAmount"`
			} `json:"series"`
			ByPlan []struct {
				Label  string `json:"label"`
				Amount int64  `json:"amount"`
			} `json:"byPlan"`
			TopSchools []struct {
				Label  string `json:"label"`
				Amount int64  `json:"amount"`
			} `json:"topSchools"`
		}
		revenueAt := func(query string) revenueView {
			var view revenueView
			decode(call(platform, "GET", "platform.localhost", "/api/platform/v1/billing/revenue?"+query, nil, auth), 200, &view)
			return view
		}
		wide := "granularity=month&from=" + time.Now().AddDate(-3, 0, 0).Format("2006-01-02")
		all := revenueAt(wide)
		var seriesSum, seriesOrders int64
		for _, point := range all.Series {
			seriesSum += point.Amount
			seriesOrders += point.Orders
		}
		var planSum int64
		for _, row := range all.ByPlan {
			planSum += row.Amount
		}
		if all.Summary.Orders < 3 || all.Summary.Total <= 0 || seriesSum != all.Summary.Total || seriesOrders != all.Summary.Orders || planSum != all.Summary.Total || len(all.TopSchools) == 0 || len(all.Series) < 36 {
			t.Fatalf("revenue report inconsistent: %+v", all)
		}
		renewals := revenueAt(wide + "&kind=RENEW")
		upgrades := revenueAt(wide + "&kind=UPGRADE")
		fresh := revenueAt(wide + "&kind=NEW")
		if renewals.Summary.Total+upgrades.Summary.Total+fresh.Summary.Total != all.Summary.Total {
			t.Fatalf("kind filters do not add up: %d+%d+%d != %d", renewals.Summary.Total, upgrades.Summary.Total, fresh.Summary.Total, all.Summary.Total)
		}
		if premium := revenueAt(wide + "&plan=premium"); premium.Summary.Total >= all.Summary.Total && len(all.ByPlan) > 1 {
			t.Fatalf("plan filter did not narrow revenue: %d vs %d", premium.Summary.Total, all.Summary.Total)
		}
		daily := revenueAt("granularity=day&from=" + time.Now().AddDate(0, 0, -29).Format("2006-01-02"))
		if len(daily.Series) != 30 {
			t.Fatalf("daily series length %d", len(daily.Series))
		}
		var one billing.OperatorOrder
		decode(call(platform, "GET", "platform.localhost", fmt.Sprintf("/api/platform/v1/billing/orders/%d", mainOrder.OrderCode), nil, auth), 200, &one)
		if len(one.Payments) < 2 {
			t.Fatalf("payment log %+v", one.Payments)
		}
	})

	t.Run("public_endpoints_are_rate_limited_per_client", func(t *testing.T) {
		limited := 0
		for i := 0; i < 14; i++ {
			rec := call(platform, "POST", "platform.localhost", "/api/platform/v1/public/billing/orders", map[string]string{}, func(r *http.Request) { r.RemoteAddr = "198.51.100.77:4000" })
			if rec.Code == 429 {
				limited++
			}
		}
		if limited == 0 {
			t.Fatal("order creation is not rate limited")
		}
		if rec := call(platform, "GET", "platform.localhost", "/api/platform/v1/public/billing/plans", nil, func(r *http.Request) { r.RemoteAddr = "198.51.100.78:4000" }); rec.Code != 200 {
			t.Fatal("another client was throttled")
		}
		// Public endpoints exist only on the platform host.
		if rec := call(platform, "GET", "admin-demo.localhost", "/api/platform/v1/public/billing/plans", nil, nil); rec.Code != 404 {
			t.Fatal("public billing served on a school host")
		}
	})

	t.Run("payment_first_requires_paid_token_then_creates_exactly_one_school", func(t *testing.T) {
		input := map[string]any{"planCode": "basic", "cycle": "MONTH", "contactName": "Người mua", "contactEmail": "pay-first-" + suffix + "@example.com", "idempotencyKey": "checkout-first-" + suffix, "termsAccepted": true, "termsVersion": contracts.Version}
		var created billing.Created
		decode(pub("POST", "/orders", input), 201, &created)
		code := created.OrderCode
		if created.AccessToken == "" || created.Amount != price("basic", "MONTH") {
			t.Fatal("invalid checkout")
		}
		var stored struct {
			Slug, SchoolName, AdminAccount, AdminPasswordHash *string
			Status, FulfilmentStatus                          string
		}
		load := func() {
			must(t, owner.Raw(`SELECT slug,school_name,admin_account,admin_password_hash,status,fulfilment_status FROM platform.billing_orders WHERE order_code=?`, code).Scan(&stored).Error)
		}
		load()
		if stored.Slug != nil || stored.SchoolName != nil || stored.AdminAccount != nil || stored.AdminPasswordHash != nil {
			t.Fatal("checkout stored school credentials before payment")
		}
		var replay billing.Created
		decode(pub("POST", "/orders", input), 201, &replay)
		if replay.OrderCode != code {
			t.Fatal("checkout retry created another order")
		}
		path := fmt.Sprintf("/orders/%d/setup", code)
		slug := "after-pay-" + suffix
		body := map[string]any{"token": created.AccessToken, "schoolName": "Trường sau thanh toán", "slug": slug, "adminAccount": "owner01", "adminPassword": buyerPassword}
		decode(pub("POST", path, body), 409, nil)
		body["token"] = "wrong-token-000000000000000000000000000000"
		decode(pub("POST", path, body), 404, nil)
		body["token"] = created.AccessToken
		if err := ctl.Exec(`SELECT platform.billing_complete_setup(?,?,?,?,?,?)`, code, security.TokenHash(created.AccessToken), slug, "Trường", "owner01", "invalid-hash").Error; err == nil {
			t.Fatal("DB accepted setup before payment")
		}
		link, _ := fake.Link(code)
		decode(webhook(payostest.TamperedWebhookBody(code, 2000, link.Amount, "BEFORE", link.PaymentLinkID)), 400, nil)
		var view billing.StatusView
		statusPath := fmt.Sprintf("/orders/%d?token=%s", code, created.AccessToken)
		decode(pub("GET", statusPath, nil), 200, &view)
		if view.SetupRequired || view.Status != "PENDING" {
			t.Fatal("unpaid order offered school setup")
		}
		// Returning from checkout can confirm payment even if no webhook arrived.
		fake.SetStatus(code, "PAID")
		decode(pub("GET", statusPath, nil), 200, &view)
		if !view.SetupRequired || view.Status != "PAID" || view.FulfilmentStatus != "NONE" || view.PeriodEnd != nil {
			t.Fatalf("paid checkout %+v", view)
		}
		// Setup remains available beyond checkout expiry, without using up the subscription.
		must(t, owner.Exec(`UPDATE platform.billing_orders SET expires_at=now()-interval '2 days',paid_at=now()-interval '1 day' WHERE order_code=?`, code).Error)
		_, _, err := billing.Sweep(ctx, owner)
		must(t, err)
		worked, err := billing.ProcessPaidOrders(ctx, owner, "localhost")
		must(t, err)
		if worked {
			t.Fatal("provisioner claimed order without school setup")
		}
		decode(pub("GET", statusPath, nil), 200, &view)
		if !view.SetupRequired {
			t.Fatal("paid setup expired")
		}
		body["slug"] = mainSlug
		decode(pub("POST", path, body), 409, nil)
		load()
		if stored.Slug != nil || stored.Status != "PAID" {
			t.Fatal("slug conflict consumed the paid order")
		}
		body["slug"] = slug
		body["adminPassword"] = "weak"
		decode(pub("POST", path, body), 400, nil)
		body["adminPassword"] = buyerPassword
		schoolInput := billing.NewSchool{Name: "Trường sau thanh toán", Slug: slug, AdminAccount: "owner01", AdminPassword: buyerPassword}
		var wg sync.WaitGroup
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, err := ctlSvc.CompleteSchool(ctx, code, created.AccessToken, schoolInput)
				if err != nil {
					t.Error(err)
				}
			}()
		}
		wg.Wait()
		load()
		if stored.Slug == nil || *stored.Slug != slug || stored.FulfilmentStatus != "PENDING" || stored.AdminPasswordHash == nil || !security.VerifyPassword(*stored.AdminPasswordHash, buyerPassword) {
			t.Fatal("setup was not queued securely")
		}
		originalHash := *stored.AdminPasswordHash
		// A replay cannot overwrite the originally accepted admin credentials.
		body["adminPassword"] = "Another-Valid-Pass-123!"
		decode(pub("POST", path, body), 200, &view)
		load()
		if *stored.AdminPasswordHash != originalHash {
			t.Fatal("setup replay overwrote credentials")
		}
		body["schoolName"] = "Trường khác"
		decode(pub("POST", path, body), 409, nil)
		body["schoolName"] = "Trường sau thanh toán"
		var check struct{ Available bool }
		decode(pub("GET", "/slug-check?slug="+slug, nil), 200, &check)
		if check.Available {
			t.Fatal("paid setup lost its slug reservation after checkout expiry")
		}
		activatedAt := time.Now()
		worked, err = billing.ProcessPaidOrders(ctx, owner, "localhost")
		must(t, err)
		if !worked {
			t.Fatal("configured paid school not provisioned")
		}
		decode(pub("GET", statusPath, nil), 200, &view)
		if view.SetupRequired || view.FulfilmentStatus != "DONE" || view.PortalURL == "" || view.PeriodEnd == nil || view.PeriodEnd.Before(activatedAt.AddDate(0, 1, 0).Add(-time.Minute)) {
			t.Fatalf("activated %+v", view)
		}
		load()
		if stored.AdminPasswordHash != nil {
			t.Fatal("credential hash not erased after provisioning")
		}
		decode(pub("POST", path, body), 200, &view)
		worked, err = billing.ProcessPaidOrders(ctx, owner, "localhost")
		must(t, err)
		if worked {
			t.Fatal("repeated setup created another school")
		}
		var invoices int
		must(t, owner.Raw(`SELECT count(*) FROM platform.billing_invoices WHERE order_id=(SELECT id FROM platform.billing_orders WHERE order_code=?)`, code).Scan(&invoices).Error)
		if invoices != 1 {
			t.Fatal("expected one invoice")
		}
		host := "admin-" + slug + ".localhost"
		decode(call(school, "POST", host, "/api/v1/auth/admin/login", map[string]string{"accountName": "owner01", "password": buyerPassword}, func(r *http.Request) { r.Header.Set("Origin", "http://"+host) }), 200, nil)
		// A late verified webhook also unlocks setup for an expired empty checkout.
		input["idempotencyKey"] = "checkout-late-" + suffix
		var late billing.Created
		decode(pub("POST", "/orders", input), 201, &late)
		must(t, ctl.Exec(`SELECT platform.billing_close(?,'EXPIRED')`, late.OrderCode).Error)
		decode(payByWebhook(late.OrderCode), 200, nil)
		decode(pub("GET", fmt.Sprintf("/orders/%d?token=%s", late.OrderCode, late.AccessToken), nil), 200, &view)
		if !view.SetupRequired || view.Status != "PAID" {
			t.Fatal("late payment lost school setup")
		}
		body["token"] = late.AccessToken
		decode(pub("POST", fmt.Sprintf("/orders/%d/setup", late.OrderCode), body), 409, nil)
	})

	t.Run("paid_school_setup_uses_managed_zone_despite_legacy_defaults", func(t *testing.T) {
		t.Setenv("DOMAIN_AUTO_ENABLED", "true")
		t.Setenv("DOMAIN_ZONE_NAME", "example.test")
		var original struct{ BaseDomain *string }
		must(t, owner.Table("platform.domain_settings").Where("id='current'").Take(&original).Error)
		t.Cleanup(func() {
			must(t, owner.Exec(`UPDATE platform.domain_settings SET base_domain=? WHERE id='current'`, original.BaseDomain).Error)
		})
		for i, storedBase := range []any{nil, "saas.example.test"} {
			must(t, owner.Exec(`UPDATE platform.domain_settings SET base_domain=? WHERE id='current'`, storedBase).Error)
			var created billing.Created
			decode(pub("POST", "/orders", map[string]any{
				"planCode": "basic", "cycle": "MONTH", "contactName": "Managed Buyer",
				"contactEmail": "managed@example.com", "idempotencyKey": fmt.Sprintf("managed-%s-%d", suffix, i),
				"termsAccepted": true, "termsVersion": contracts.Version,
			}), 201, &created)
			decode(payByWebhook(created.OrderCode), 200, nil)
			slug := fmt.Sprintf("managed-%s-%d", suffix, i)
			decode(pub("POST", fmt.Sprintf("/orders/%d/setup", created.OrderCode), map[string]any{
				"token": created.AccessToken, "schoolName": "Managed school", "slug": slug,
				"adminAccount": "admin", "adminPassword": buyerPassword,
			}), 200, nil)
			worked, err := billing.ProcessPaidOrders(ctx, owner, "saas.example.test")
			must(t, err)
			r := row(created.OrderCode)
			if !worked || r.FulfilmentStatus != "DONE" || r.TenantID == nil {
				t.Fatalf("paid school not created: %+v", r)
			}
			for _, portal := range []string{"admin", "teacher", "student", "parent"} {
				var hostname string
				must(t, owner.Table("platform.tenant_domains").Select("hostname").Where("tenant_id=? AND portal=?", *r.TenantID, portal).Row().Scan(&hostname))
				if hostname != portal+"-"+slug+".example.test" {
					t.Fatalf("paid school kept legacy base %v: %s", storedBase, hostname)
				}
			}
			var queued int64
			must(t, owner.Table("platform.domain_provision_jobs").Where("tenant_id=? AND status='PENDING'", *r.TenantID).Count(&queued).Error)
			if queued != 4 {
				t.Fatalf("expected four managed hostname jobs, got %d", queued)
			}
			var view billing.StatusView
			decode(pub("GET", fmt.Sprintf("/orders/%d?token=%s", created.OrderCode, created.AccessToken), nil), 200, &view)
			if view.FulfilmentStatus != "DONE" || view.PortalURL != "" || view.DomainStatus != "PENDING" {
				t.Fatalf("buyer must wait for the new hostname HTTPS: %+v", view)
			}
		}
	})

	t.Run("lookup_email_or_phone_resumes_paid_school_setup_without_original_tab", func(t *testing.T) {
		ctlSvc.LookupSecret = strings.Repeat("lookup-test-secret", 3)
		defer func() { ctlSvc.LookupSecret = "" }()
		email := "lookup-" + suffix + "@example.com"
		phone := fmt.Sprintf("09%08d", time.Now().UnixNano()%100000000)
		create := func() billing.Created {
			created, err := ctlSvc.CreateOrder(ctx, billing.CreateInput{PlanCode: "basic", Cycle: "MONTH", Contact: billing.Contact{Name: "Lookup buyer", Email: email, Phone: phone}})
			must(t, err)
			return created
		}
		created := create()
		other := create()
		for _, contact := range []string{strings.ToUpper(email), phone, "+84 " + phone[1:]} {
			var result billing.LookupResult
			response := pub("POST", "/orders/lookup", map[string]any{"contact": contact})
			decode(response, 200, &result)
			if len(result.Orders) != 2 || result.HasMore {
				t.Fatalf("lookup %q: %+v", contact, result)
			}
			for _, sensitive := range []string{"accessToken", "contactEmail", "contactPhone", "adminAccount", "password"} {
				if strings.Contains(response.Body.String(), sensitive) {
					t.Fatalf("lookup leaked %s", sensitive)
				}
			}
		}
		var empty billing.LookupResult
		decode(pub("POST", "/orders/lookup", map[string]any{"contact": "absent@example.com"}), 200, &empty)
		if len(empty.Orders) != 0 {
			t.Fatal("unrelated orders exposed")
		}
		decode(pub("POST", "/orders/lookup", map[string]any{"contact": ""}), 400, nil)
		path := fmt.Sprintf("/orders/%d/resume", created.OrderCode)
		decode(pub("POST", path, map[string]string{"contact": "absent@example.com"}), 404, nil)
		var resumed billing.ResumedOrder
		decode(pub("POST", path, map[string]string{"contact": phone}), 200, &resumed)
		if resumed.AccessToken == "" || resumed.AccessToken == created.AccessToken {
			t.Fatal("resume must issue a separate token")
		}
		statusPath := fmt.Sprintf("/orders/%d?token=%s", created.OrderCode, resumed.AccessToken)
		decode(pub("GET", fmt.Sprintf("/orders/%d?token=%s", other.OrderCode, resumed.AccessToken), nil), 404, nil)
		body := map[string]any{"token": resumed.AccessToken, "schoolName": "Recovered school", "slug": "lookup-" + suffix, "adminAccount": "admin", "adminPassword": buyerPassword}
		setupPath := fmt.Sprintf("/orders/%d/setup", created.OrderCode)
		decode(pub("POST", setupPath, body), 409, nil)
		fake.SetStatus(created.OrderCode, "PAID")
		var view billing.StatusView
		decode(pub("GET", statusPath, nil), 200, &view)
		if !view.SetupRequired {
			t.Fatal("paid order did not unlock setup after lookup")
		}
		decode(pub("POST", setupPath, body), 200, nil)
		worked, err := billing.ProcessPaidOrders(ctx, owner, "localhost")
		must(t, err)
		if !worked {
			t.Fatal("recovered order did not create school")
		}
		decode(pub("GET", statusPath, nil), 200, &view)
		if view.FulfilmentStatus != "DONE" || view.PortalURL == "" {
			t.Fatalf("recovered school: %+v", view)
		}
		decode(pub("GET", fmt.Sprintf("/orders/%d?token=%s", created.OrderCode, created.AccessToken), nil), 200, nil)
		body["slug"] = "cannot-recreate-" + suffix
		decode(pub("POST", setupPath, body), 409, nil)
		// Pagination remains complete and deterministic for customers with many orders.
		for i := 0; i < 20; i++ {
			create()
		}
		first, err := ctlSvc.LookupOrders(ctx, email, 0)
		must(t, err)
		second, err := ctlSvc.LookupOrders(ctx, email, 1)
		must(t, err)
		if len(first.Orders) != 20 || !first.HasMore || len(second.Orders) != 2 || second.HasMore {
			t.Fatal("lookup pagination is incomplete")
		}
		seen := map[int64]bool{}
		for _, item := range append(first.Orders, second.Orders...) {
			if seen[item.OrderCode] {
				t.Fatal("duplicate order across pages")
			}
			seen[item.OrderCode] = true
		}
	})

	t.Run("fulfilment_failure_is_flagged_for_operators_not_lost", func(t *testing.T) {
		slug := "late-" + suffix
		created, rec := newOrder(slug, "basic", "MONTH", "late2@example.com")
		if rec.Code != 201 {
			t.Fatal(rec.Body.String())
		}
		// The address is taken by another route before the buyer finishes paying.
		must(t, owner.Exec(`UPDATE platform.billing_orders SET status='EXPIRED' WHERE order_code=?`, created.OrderCode).Error)
		provision(t, owner, slug, "Taken")
		paySvc(ctlSvc, created.OrderCode) // late payment on an expired order is honoured
		r := row(created.OrderCode)
		if r.Status != "PAID" {
			t.Fatalf("money received but order is %s", r.Status)
		}
		if r.AdminPasswordHash != nil {
			// The expiry sweep had not erased it (status set by hand): provisioner must see the clash.
			_, err := billing.ProcessPaidOrders(ctx, owner, "localhost")
			must(t, err)
			r = row(created.OrderCode)
		}
		if r.FulfilmentStatus != "FAILED" || r.FulfilmentError == nil {
			t.Fatalf("expected FAILED with a reason, got %+v", r)
		}
		var failedList []billing.OperatorOrder
		failedList, failedTotal, err := ctlSvc.ListOrders(ctx, "FAILED", 20, 0)
		must(t, err)
		if failedTotal < int64(len(failedList)) || failedTotal < 1 {
			t.Fatalf("total %d does not cover listed failed orders %d", failedTotal, len(failedList))
		}
		found := false
		for _, o := range failedList {
			found = found || o.OrderCode == created.OrderCode
		}
		if !found {
			t.Fatal("failed fulfilment is not listed for operators")
		}
	})

	t.Run("online_contracts_follow_payment_are_emailed_and_managed_by_operators", func(t *testing.T) {
		provider := contracts.Party{Name: "Công ty EStude Test", Address: "1 Nguyễn Huệ, TP.HCM", TaxCode: "0312345678", Representative: "Nguyễn Văn A", Title: "Giám đốc", Phone: "0900000000", Email: "support@example.com"}
		for {
			worked, err := contracts.IssuePending(ctx, owner, provider)
			must(t, err)
			if !worked {
				break
			}
		}
		must(t, contracts.LinkTenants(ctx, owner))
		// Orders paid before the feature was deployed are never back-filled (and so never e-mailed).
		var legacy uuid.UUID
		must(t, owner.Raw(`SELECT o.id FROM platform.billing_orders o JOIN platform.contracts c ON c.order_id=o.id WHERE o.status='PAID' AND o.order_code<>? ORDER BY o.paid_at LIMIT 1`, mainOrder.OrderCode).Row().Scan(&legacy))
		must(t, owner.Exec(`DELETE FROM platform.contracts WHERE order_id=?`, legacy).Error)
		must(t, owner.Exec(`UPDATE platform.billing_payments SET created_at=(SELECT issue_from FROM platform.contract_settings)-interval '1 day' WHERE order_id=?`, legacy).Error)
		if _, err := contracts.IssuePending(ctx, owner, provider); err != nil {
			t.Fatal(err)
		}
		var backfilled int
		must(t, owner.Raw(`SELECT count(*) FROM platform.contracts WHERE order_id=?`, legacy).Scan(&backfilled).Error)
		if backfilled != 0 {
			t.Fatal("an order paid before the contract feature was deployed received a contract")
		}
		type contractRow struct {
			ID                                                           uuid.UUID
			Number, CustomerEmail, EmailStatus, AcceptedIP, TermsVersion string
			Amount                                                       int64
			TenantID                                                     *uuid.UUID
		}
		var c contractRow
		must(t, owner.Raw(`SELECT c.id,c.number,c.customer_email,c.email_status,c.accepted_ip,c.terms_version,c.amount,c.tenant_id FROM platform.contracts c JOIN platform.billing_orders o ON o.id=c.order_id WHERE o.order_code=?`, mainOrder.OrderCode).Scan(&c).Error)
		if !regexp.MustCompile(`^HD-\d{4}-\d{6}$`).MatchString(c.Number) || c.CustomerEmail != "mua@example.com" || c.EmailStatus != "PENDING" || c.TermsVersion != contracts.Version || c.AcceptedIP == "" || c.Amount != price("basic", "MONTH") {
			t.Fatalf("issued contract %+v", c)
		}
		if c.TenantID == nil || *c.TenantID != tenant.ID {
			t.Fatalf("contract was not attached to the school created after payment: %+v", c.TenantID)
		}
		// One contract per paid order, one recorded acceptance per order, even on repeat runs.
		if _, err := contracts.IssuePending(ctx, owner, provider); err != nil {
			t.Fatal(err)
		}
		var perOrder, acceptances int
		must(t, owner.Raw(`SELECT count(*) FROM platform.contracts WHERE order_id=(SELECT id FROM platform.billing_orders WHERE order_code=?)`, mainOrder.OrderCode).Scan(&perOrder).Error)
		must(t, owner.Raw(`SELECT count(*) FROM platform.billing_order_terms WHERE order_id=(SELECT id FROM platform.billing_orders WHERE order_code=?)`, mainOrder.OrderCode).Scan(&acceptances).Error)
		if perOrder != 1 || acceptances != 1 {
			t.Fatalf("contracts=%d acceptances=%d", perOrder, acceptances)
		}
		var unpaid int
		must(t, owner.Raw(`SELECT count(*) FROM platform.contracts c JOIN platform.billing_orders o ON o.id=c.order_id WHERE o.status<>'PAID'`).Scan(&unpaid).Error)
		if unpaid != 0 {
			t.Fatal("a contract was issued for an unpaid order")
		}

		// No SMTP: contracts stay pending instead of being lost.
		if worked, err := contracts.SendPending(ctx, owner, nil, ""); err != nil || worked {
			t.Fatalf("send without a sender worked=%v err=%v", worked, err)
		}
		sender := &captureSender{}
		for {
			worked, err := contracts.SendPending(ctx, owner, sender, "https://sales.example")
			must(t, err)
			if !worked {
				break
			}
		}
		var mail *mailer.Message
		for i := range sender.messages {
			if sender.messages[i].To == "mua@example.com" {
				mail = &sender.messages[i]
			}
		}
		if mail == nil || !strings.Contains(mail.Subject, c.Number) || len(mail.Attachments) != 1 || mail.Attachments[0].ContentType != "application/pdf" || !bytes.HasPrefix(mail.Attachments[0].Data, []byte("%PDF-")) {
			t.Fatalf("contract e-mail %+v", mail)
		}
		for _, want := range []string{"/legal/terms", "/legal/privacy", "/legal/payment-refund", c.Number} {
			if !strings.Contains(mail.Body+mail.Subject, want) {
				t.Fatalf("e-mail is missing %q", want)
			}
		}
		must(t, owner.Raw(`SELECT email_status FROM platform.contracts WHERE id=?`, c.ID).Scan(&c.EmailStatus).Error)
		if c.EmailStatus != "SENT" {
			t.Fatalf("email_status=%s", c.EmailStatus)
		}

		// Operator console.
		account := "contracts." + uuid.NewString()[:8]
		must(t, control.CreateOperator(owner, account, password))
		login, err := opSvc.Login(ctx, account, password)
		must(t, err)
		auth := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+login.AccessToken) }
		base := "/api/platform/v1/billing/contracts"
		if rec := call(platform, "GET", "platform.localhost", base, nil, nil); rec.Code != 401 {
			t.Fatal("contracts listed without an operator session")
		}
		var list []contracts.View
		rec := call(platform, "GET", "platform.localhost", base+"?q="+c.Number, nil, auth)
		decode(rec, 200, &list)
		if len(list) != 1 || list[0].Number != c.Number || list[0].Status != "ACTIVE" || list[0].EmailStatus != "SENT" || rec.Header().Get("X-Total-Count") != "1" {
			t.Fatalf("list %+v total=%s", list, rec.Header().Get("X-Total-Count"))
		}
		if rec := call(platform, "GET", "platform.localhost", base+"?status=BOGUS", nil, auth); rec.Code != 400 {
			t.Fatal("unknown status filter accepted:", rec.Code)
		}
		if rec := call(platform, "GET", "platform.localhost", base+"?q="+url.QueryEscape("100%_x"), nil, auth); rec.Code != 200 {
			t.Fatal("wildcard search failed:", rec.Code)
		}
		var detail contracts.Detail
		decode(call(platform, "GET", "platform.localhost", base+"/"+c.ID.String(), nil, auth), 200, &detail)
		if len(detail.Content.Sections) < 14 || detail.Content.Customer.Email != "mua@example.com" || detail.Content.Provider.Name != provider.Name {
			t.Fatalf("contract detail %+v", detail.Content.Customer)
		}
		pdf := call(platform, "GET", "platform.localhost", base+"/"+c.ID.String()+"/pdf", nil, auth)
		if pdf.Code != 200 || pdf.Header().Get("Content-Type") != "application/pdf" || !bytes.HasPrefix(pdf.Body.Bytes(), []byte("%PDF-")) || !strings.Contains(pdf.Header().Get("Content-Disposition"), c.Number) {
			t.Fatalf("pdf %d %s", pdf.Code, pdf.Header())
		}
		if rec := call(platform, "GET", "platform.localhost", base+"/"+uuid.NewString(), nil, auth); rec.Code != 404 {
			t.Fatal("unknown contract:", rec.Code)
		}

		// Delivery failures back off, then fail permanently; resending queues it again.
		decode(call(platform, "POST", "platform.localhost", base+"/"+c.ID.String()+"/resend", nil, auth), 200, nil)
		retrying := &captureSender{err: &mailer.SendError{Retryable: true}}
		if worked, err := contracts.SendPending(ctx, owner, retrying, ""); err != nil || !worked {
			t.Fatalf("retry pass worked=%v err=%v", worked, err)
		}
		var state struct {
			EmailStatus   string
			EmailAttempts int
			Later         bool
		}
		must(t, owner.Raw(`SELECT email_status,email_attempts,email_next_attempt_at>now() AS later FROM platform.contracts WHERE id=?`, c.ID).Scan(&state).Error)
		if state.EmailStatus != "PENDING" || state.EmailAttempts != 1 || !state.Later {
			t.Fatalf("after a retryable failure %+v", state)
		}
		must(t, owner.Exec(`UPDATE platform.contracts SET email_next_attempt_at=now() WHERE id=?`, c.ID).Error)
		rejecting := &captureSender{err: &mailer.SendError{}}
		if worked, err := contracts.SendPending(ctx, owner, rejecting, ""); err != nil || !worked {
			t.Fatalf("permanent pass worked=%v err=%v", worked, err)
		}
		must(t, owner.Raw(`SELECT email_status FROM platform.contracts WHERE id=?`, c.ID).Scan(&state.EmailStatus).Error)
		if state.EmailStatus != "FAILED" {
			t.Fatalf("permanent failure left %s", state.EmailStatus)
		}
		var summary contracts.Summary
		decode(call(platform, "GET", "platform.localhost", base+"/summary", nil, auth), 200, &summary)
		if summary.Total < 1 || summary.EmailFailed < 1 {
			t.Fatalf("summary %+v", summary)
		}
		decode(call(platform, "POST", "platform.localhost", base+"/"+c.ID.String()+"/resend", nil, auth), 200, nil)
		if worked, err := contracts.SendPending(ctx, owner, sender, ""); err != nil || !worked {
			t.Fatalf("resend pass worked=%v err=%v", worked, err)
		}

		// Termination needs a reason and happens once.
		if rec := call(platform, "POST", "platform.localhost", base+"/"+c.ID.String()+"/terminate", map[string]string{"reason": "ngắn"}, auth); rec.Code != 400 {
			t.Fatal("termination without a real reason:", rec.Code)
		}
		decode(call(platform, "POST", "platform.localhost", base+"/"+c.ID.String()+"/terminate", map[string]string{"reason": "Khách hàng yêu cầu hủy hợp đồng"}, auth), 200, nil)
		if rec := call(platform, "POST", "platform.localhost", base+"/"+c.ID.String()+"/terminate", map[string]string{"reason": "Khách hàng yêu cầu hủy hợp đồng"}, auth); rec.Code != 409 {
			t.Fatal("contract terminated twice:", rec.Code)
		}
		decode(call(platform, "GET", "platform.localhost", base+"?status=TERMINATED", nil, auth), 200, &list)
		if len(list) < 1 || list[0].Status != "TERMINATED" || list[0].TerminatedReason == nil {
			t.Fatalf("terminated list %+v", list)
		}

		// The buyer can re-download their own contract with the order token only.
		path := fmt.Sprintf("/api/platform/v1/public/billing/orders/%d/contract", mainOrder.OrderCode)
		mine := call(platform, "GET", "platform.localhost", path+"?token="+mainOrder.AccessToken, nil, freshClient)
		if mine.Code != 200 || !bytes.HasPrefix(mine.Body.Bytes(), []byte("%PDF-")) {
			t.Fatalf("buyer download %d", mine.Code)
		}
		if rec := call(platform, "GET", "platform.localhost", path+"?token=wrong-token-value", nil, freshClient); rec.Code == 200 {
			t.Fatal("contract downloaded with a wrong token")
		}

		// Public legal documents.
		var docs struct {
			Version   string
			Documents []struct{ Slug string }
		}
		decode(call(platform, "GET", "platform.localhost", "/api/platform/v1/public/legal", nil, freshClient), 200, &docs)
		if docs.Version != contracts.Version || len(docs.Documents) != 3 {
			t.Fatalf("legal index %+v", docs)
		}
		var terms contracts.Document
		decode(call(platform, "GET", "platform.localhost", "/api/platform/v1/public/legal/terms", nil, freshClient), 200, &terms)
		if terms.Slug != "terms" || len(terms.Sections) < 5 {
			t.Fatalf("terms %+v", terms.Slug)
		}
		if rec := call(platform, "GET", "platform.localhost", "/api/platform/v1/public/legal/unknown", nil, freshClient); rec.Code != 404 {
			t.Fatal("unknown legal document:", rec.Code)
		}
	})
}

type captureSender struct {
	messages []mailer.Message
	err      error
}

func (s *captureSender) Send(_ context.Context, m mailer.Message) error {
	if s.err != nil {
		return s.err
	}
	s.messages = append(s.messages, m)
	return nil
}

func saasReserve(tx *gorm.DB, resource string, amount int64, key string) (uuid.UUID, error) {
	var id uuid.UUID
	err := tx.Raw(`SELECT platform.reserve_quota(?,?,?,?)`, resource, amount, key, uuid.New()).Row().Scan(&id)
	return id, err
}
