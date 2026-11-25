package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/EStude-IUH/estude-backend/internal/modules/billing"
	"github.com/EStude-IUH/estude-backend/internal/modules/contracts"
	"github.com/EStude-IUH/estude-backend/internal/modules/control"
	"github.com/EStude-IUH/estude-backend/internal/platform/config"
	"github.com/EStude-IUH/estude-backend/internal/platform/database"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/payos/payostest"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/EStude-IUH/estude-backend/internal/transport/httpapi"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestPlanSalesAdmin(t *testing.T) {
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
	cu := *u
	cu.User = url.UserPassword("estude_control", "local_control_password")
	ctl, err := database.Open(cu.String())
	must(t, err)
	defer database.Close(ctl)
	cache, _, err := jobs.Redis(os.Getenv("ESTUDE_TEST_REDIS_URL"))
	must(t, err)
	defer cache.Close()
	fake := payostest.New()
	defer fake.Close()
	account := "catalog." + uuid.NewString()[:8]
	must(t, owner.Transaction(func(tx *gorm.DB) error { return control.CreateOperator(tx, account, buyerPassword) }))
	svc := &control.Service{DB: ctl, Secret: strings.Repeat("catalog-secret-", 3), Issuer: "catalog"}
	login, err := svc.Login(ctx, account, buyerPassword)
	must(t, err)
	billingSvc := &billing.Service{DB: ctl, Gateway: fake.Client(), PublicURL: "http://platform.localhost"}
	router := (&httpapi.Server{Config: config.Config{Environment: "development", PlatformHost: "platform.localhost"}, DB: ctl, Redis: cache, Control: svc, Billing: billingSvc}).Router()
	requests := 0
	call := func(method, path string, body any, authenticated bool) *httptest.ResponseRecorder {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			must(t, json.NewEncoder(&buf).Encode(body))
		}
		req := httptest.NewRequest(method, "http://platform.localhost/api/platform/v1"+path, &buf)
		req.Header.Set("Content-Type", "application/json")
		if authenticated {
			req.Header.Set("Authorization", "Bearer "+login.AccessToken)
		}
		req.Header.Set("Origin", "http://platform.localhost")
		requests++
		req.RemoteAddr = fmt.Sprintf("10.88.0.%d:4000", requests)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	decode := func(rec *httptest.ResponseRecorder, want int, dst any) {
		t.Helper()
		if rec.Code != want {
			t.Fatalf("got %d want %d: %s", rec.Code, want, rec.Body.String())
		}
		if dst != nil {
			var env struct{ Data json.RawMessage }
			must(t, json.Unmarshal(rec.Body.Bytes(), &env))
			must(t, json.Unmarshal(env.Data, dst))
		}
	}
	suffix := uuid.NewString()[:8]
	input := control.PlanInput{Code: "sale_" + suffix, Name: "Gói mới", Description: "Mua từ trang quảng cáo", Tier: 4, SortOrder: 4, PublicSale: true, Prices: map[string]int64{"MONTH": 345000, "YEAR": 3450000}, Limits: map[string]int64{"storage_bytes": 5368709120, "ai_tokens": 1000000, "email_messages": 5000}, Features: map[string]bool{"ai": true}}
	decode(call("POST", "/plans", input, false), 401, nil)
	invalid := input
	invalid.Prices = map[string]int64{"MONTH": 1999}
	decode(call("POST", "/plans", invalid, true), 400, nil)
	invalid.Prices = map[string]int64{"WEEK": 10000}
	decode(call("POST", "/plans", invalid, true), 400, nil)
	invalid.Prices = nil
	decode(call("POST", "/plans", invalid, true), 400, nil)
	var plan control.Plan
	decode(call("POST", "/plans", input, true), 201, &plan)
	if plan.Revision != 1 || !plan.PublicSale || plan.Prices["YEAR"] != input.Prices["YEAR"] {
		t.Fatalf("created %+v", plan)
	}
	t.Cleanup(func() { _ = owner.Exec(`UPDATE platform.plans SET public_sale=false WHERE id=?`, plan.ID).Error })
	catalogue := func() []billing.Offer {
		t.Helper()
		var out struct{ Plans []billing.Offer }
		decode(call("GET", "/public/billing/plans", nil, false), 200, &out)
		return out.Plans
	}
	find := func() *billing.Offer {
		for _, offer := range catalogue() {
			if offer.Code == input.Code {
				return &offer
			}
		}
		return nil
	}
	if offer := find(); offer == nil || offer.Prices["MONTH"] != 345000 || offer.Description != input.Description || offer.Tier != 4 {
		t.Fatalf("public offer %+v", offer)
	}
	var listed []control.Plan
	decode(call("GET", "/plans", nil, true), 200, &listed)
	found := false
	for _, p := range listed {
		if p.ID == plan.ID {
			found = p.Revision == 1 && p.Prices["YEAR"] == 3450000 && p.PublicSale
		}
	}
	if !found {
		t.Fatal("admin list omitted sales settings")
	}
	checkout := func(slug string, want int) billing.Created {
		var out billing.Created
		rec := call("POST", "/public/billing/orders", map[string]any{"planCode": input.Code, "cycle": "MONTH", "schoolName": "Trường kiểm thử", "slug": slug, "adminAccount": "owner01", "adminPassword": buyerPassword, "contactName": "Người mua", "contactEmail": slug + "@example.com", "termsAccepted": true, "termsVersion": contracts.Version}, false)
		if want == 201 {
			decode(rec, want, &out)
		} else {
			decode(rec, want, nil)
		}
		return out
	}
	first := checkout("sale-a-"+suffix, 201)
	if first.Amount != 345000 {
		t.Fatal("checkout ignored new catalogue price")
	}
	edit := control.PlanSaleInput{Name: "Gói đã sửa", Description: "Giá mới", Active: true, PublicSale: true, Tier: 5, SortOrder: 0, Prices: map[string]int64{"MONTH": 456000}, ExpectedRevision: 1}
	path := "/plans/" + plan.ID.String() + "/sale"
	decode(call("PUT", path, edit, false), 401, nil)
	decode(call("PUT", path, edit, true), 200, &plan)
	if plan.Revision != 2 {
		t.Fatal("revision not advanced")
	}
	decode(call("PUT", path, edit, true), 409, nil)
	if offer := find(); offer == nil || offer.Name != edit.Name || offer.Prices["MONTH"] != 456000 || len(offer.Prices) != 1 {
		t.Fatalf("edited public offer %+v", offer)
	}
	if catalogue()[0].Code != input.Code {
		t.Fatal("catalogue ignored display order")
	}
	var quoted int64
	must(t, owner.Raw(`SELECT amount FROM platform.billing_orders WHERE order_code=?`, first.OrderCode).Row().Scan(&quoted))
	if quoted != 345000 {
		t.Fatal("price edit changed existing order")
	}
	second := checkout("sale-b-"+suffix, 201)
	if second.Amount != 456000 {
		t.Fatal("new order did not use new price")
	}
	// The old checkout still settles using its original amount after a price edit.
	link, _ := fake.Link(first.OrderCode)
	decode(call("POST", "/public/billing/payos/webhook", json.RawMessage(payostest.WebhookBody(first.OrderCode, 345000, "CATALOG-OLD", link.PaymentLinkID)), false), 200, nil)
	var status string
	must(t, owner.Raw(`SELECT status FROM platform.billing_orders WHERE order_code=?`, first.OrderCode).Row().Scan(&status))
	if status != "PAID" {
		t.Fatal("original checkout no longer payable")
	}
	edit.ExpectedRevision, edit.PublicSale = plan.Revision, false
	decode(call("PUT", path, edit, true), 200, &plan)
	if find() != nil {
		t.Fatal("hidden plan still advertised")
	}
	checkout("sale-c-"+suffix, 400)
	edit.ExpectedRevision, edit.PublicSale, edit.Active = plan.Revision, true, false
	decode(call("PUT", path, edit, true), 200, &plan)
	if find() != nil {
		t.Fatal("inactive plan still advertised")
	}
	edit.ExpectedRevision, edit.Active = plan.Revision, true
	decode(call("PUT", path, edit, true), 200, &plan)
	if find() == nil {
		t.Fatal("reactivated plan missing")
	}
	var starter control.Plan
	must(t, owner.Where("code='starter'").Take(&starter).Error)
	edit.ExpectedRevision = starter.Revision
	decode(call("PUT", "/plans/"+starter.ID.String()+"/sale", edit, true), 400, nil)
	// School callers still cannot manipulate catalogue prices.
	apiURL := *u
	apiURL.User = url.UserPassword("estude_api", "local_api_password")
	api, err := database.Open(apiURL.String())
	must(t, err)
	defer database.Close(api)
	if err := api.Exec(`INSERT INTO platform.plan_prices(plan_id,cycle,amount_vnd) VALUES(?,'YEAR',2000)`, plan.ID).Error; err == nil {
		t.Fatal("school API can write prices")
	}
}
