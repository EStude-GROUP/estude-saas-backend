package payos_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/EStude-IUH/estude-backend/internal/platform/payos"
	"github.com/EStude-IUH/estude-backend/internal/platform/payos/payostest"
)

func TestSignPaymentRequestMatchesDocumentedFormula(t *testing.T) {
	// Independent computation of HMAC_SHA256(key, "amount=..&cancelUrl=..&description=..&orderCode=..&returnUrl=..").
	got := payos.SignPaymentRequest("key", 3000, "https://x/cancel", "VQRIO123", 123, "https://x/return")
	// printf 'amount=3000&cancelUrl=https://x/cancel&description=VQRIO123&orderCode=123&returnUrl=https://x/return' | openssl dgst -sha256 -hmac key
	const want = "8ad8518f3bdf43d2ee1cf834698c82743f34faa39411bca2c624e4598ab369bb"
	if got != want {
		t.Fatalf("signature %s, want %s", got, want)
	}
}

func TestCanonicalDataStringAndVector(t *testing.T) {
	raw := json.RawMessage(`{"orderCode":123,"amount":3000,"description":"VQRIO123","accountNumber":"12345678","reference":"TF230204212323","transactionDateTime":"2023-02-04 18:25:00","currency":"VND","paymentLinkId":"124c33293c43417ab7879e14c8d9eb18","code":"00","desc":"Thành công","counterAccountBankId":"","counterAccountBankName":"","counterAccountName":"","counterAccountNumber":"","virtualAccountName":"","virtualAccountNumber":null}`)
	sig, err := payos.SignData("checksum", raw)
	if err != nil {
		t.Fatal(err)
	}
	// Same keys in another order and with null/"null" spelled differently sign identically.
	reordered := json.RawMessage(`{"virtualAccountNumber":"null","virtualAccountName":"","counterAccountNumber":"","counterAccountName":"","counterAccountBankName":"","counterAccountBankId":"","desc":"Thành công","code":"00","paymentLinkId":"124c33293c43417ab7879e14c8d9eb18","currency":"VND","transactionDateTime":"2023-02-04 18:25:00","reference":"TF230204212323","accountNumber":"12345678","description":"VQRIO123","amount":3000.0,"orderCode":123}`)
	if err := payos.VerifyData("checksum", reordered, sig); err != nil {
		t.Fatalf("canonical form must ignore key order and null spelling: %v", err)
	}
	if err := payos.VerifyData("other-key", raw, sig); err == nil {
		t.Fatal("a different checksum key must not verify")
	}
	if err := payos.VerifyData("checksum", raw, strings.ToUpper(sig)); err != nil {
		t.Fatal("hex comparison is case-insensitive")
	}
	if err := payos.VerifyData("checksum", raw, sig[:63]+"0"); err == nil && sig[63] != '0' {
		t.Fatal("altered signature must fail")
	}
	tampered := strings.Replace(string(raw), `"amount":3000`, `"amount":1`, 1)
	if err := payos.VerifyData("checksum", json.RawMessage(tampered), sig); err == nil {
		t.Fatal("altered data must fail")
	}
}

func TestKnownHMACVector(t *testing.T) {
	// Canonical string "a=1" signed with key "k".
	got, err := payos.SignData("k", json.RawMessage(`{"a":1}`))
	if err != nil {
		t.Fatal(err)
	}
	// printf 'a=1' | openssl dgst -sha256 -hmac k
	if got != "310f57de49873563b85599a4aaa688883c5c6ebc7d3925020d99379d1a4d0af8" {
		t.Fatalf("unexpected digest %s", got)
	}
}

func TestClientAgainstFakeServer(t *testing.T) {
	fake := payostest.New()
	defer fake.Close()
	client := fake.Client()
	ctx := context.Background()
	link, err := client.CreatePaymentLink(ctx, payos.CreateLinkRequest{OrderCode: 42, Amount: 299000, Description: "ESTUDE", ReturnURL: "https://x/r", CancelURL: "https://x/c"})
	if err != nil || link.CheckoutURL == "" || link.PaymentLinkID == "" {
		t.Fatalf("create: %+v %v", link, err)
	}
	info, err := client.GetPaymentInfo(ctx, 42)
	if err != nil || info.Status != "PENDING" || info.Amount != 299000 {
		t.Fatalf("info: %+v %v", info, err)
	}
	fake.SetStatus(42, "PAID")
	info, _ = client.GetPaymentInfo(ctx, 42)
	if info.Status != "PAID" || info.AmountPaid != 299000 || len(info.Transactions) != 1 {
		t.Fatalf("paid info: %+v", info)
	}
	if _, err := client.CreatePaymentLink(ctx, payos.CreateLinkRequest{OrderCode: 43, Amount: 1, Description: "x", ReturnURL: "https://x/r", CancelURL: "https://x/c"}); err == nil {
		t.Fatal("payOS minimum amount must surface as an error")
	}
	if err := client.CancelPaymentLink(ctx, 42, ""); err == nil {
		t.Fatal("a paid link cannot be cancelled")
	}
	fake.CorruptSignature = true
	if _, err := client.GetPaymentInfo(ctx, 42); err != payos.ErrBadSignature {
		t.Fatalf("a bad response signature must fail closed, got %v", err)
	}
}

func TestWrongCredentialsAreRefused(t *testing.T) {
	fake := payostest.New()
	defer fake.Close()
	cfg := fake.Config()
	cfg.APIKey = "wrong"
	client, err := payos.New(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.GetPaymentInfo(context.Background(), 1); err == nil {
		t.Fatal("wrong key must be refused")
	}
}

func TestVerifyWebhook(t *testing.T) {
	client := payostest.New().Client()
	event, err := client.VerifyWebhook(payostest.WebhookBody(77, 799000, "FT77", "link77"))
	if err != nil || !event.Success || event.Data.OrderCode != 77 || event.Data.Amount != 799000 || event.Data.Reference != "FT77" {
		t.Fatalf("valid webhook: %+v %v", event, err)
	}
	if _, err := client.VerifyWebhook(payostest.TamperedWebhookBody(77, 2000, 799000, "FT77", "link77")); err != payos.ErrBadSignature {
		t.Fatalf("tampered webhook must fail: %v", err)
	}
	for _, body := range []string{``, `{}`, `{"data":{"orderCode":1}}`, `{"data":{"orderCode":1},"signature":"zz"}`, `not json`} {
		if _, err := client.VerifyWebhook([]byte(body)); err != payos.ErrBadSignature {
			t.Fatalf("%q must be rejected", body)
		}
	}
}

func TestNewRejectsInsecureDestinationsAndHidesSecrets(t *testing.T) {
	good := payos.Config{ClientID: "a", APIKey: "b", ChecksumKey: "c"}
	if _, err := payos.New(good, nil); err != nil {
		t.Fatal(err)
	}
	for _, base := range []string{"http://api.example.com", "ftp://x", "https://user:pw@api.example.com", "https://api.example.com?x=1"} {
		cfg := good
		cfg.BaseURL = base
		if _, err := payos.New(cfg, nil); err == nil {
			t.Fatalf("%s must be rejected", base)
		}
	}
	cfg := good
	cfg.BaseURL = "http://127.0.0.1:9"
	if _, err := payos.New(cfg, nil); err != nil {
		t.Fatalf("loopback http is allowed for tests: %v", err)
	}
	if strings := (payos.Config{ClientID: "secret-id", APIKey: "secret-key", ChecksumKey: "secret-sum"}).String(); strings != "payos.Config{redacted}" {
		t.Fatal("Config must not print credentials")
	}
	if _, err := payos.New(payos.Config{}, nil); err == nil {
		t.Fatal("missing credentials must fail")
	}
}
