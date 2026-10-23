// Package payostest is an in-process fake of the payOS API for tests. It holds
// only throw-away test credentials; real keys are never used or read here.
package payostest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/platform/payos"
)

const (
	TestClientID = "test-client-id"
	TestAPIKey   = "test-api-key"
	TestChecksum = "test-checksum-key-not-a-real-secret"
)

type Link struct {
	OrderCode     int64
	Amount        int64
	AmountPaid    int64
	Status        string
	PaymentLinkID string
	ReturnURL     string
	CancelURL     string
	Description   string
	ExpiredAt     int64
	Reference     string
}

type Fake struct {
	Server *httptest.Server
	mu     sync.Mutex
	links  map[int64]*Link
	// FailCreate makes link creation return a payOS error.
	FailCreate bool
	// CorruptSignature makes responses carry an invalid signature.
	CorruptSignature bool
	Calls            []string
}

func New() *Fake {
	f := &Fake{links: map[int64]*Link{}}
	f.Server = httptest.NewServer(http.HandlerFunc(f.handle))
	return f
}

func (f *Fake) Close() { f.Server.Close() }

func (f *Fake) Config() payos.Config {
	return payos.Config{ClientID: TestClientID, APIKey: TestAPIKey, ChecksumKey: TestChecksum, BaseURL: f.Server.URL}
}

func (f *Fake) Client() *payos.Client {
	c, err := payos.New(f.Config(), nil)
	if err != nil {
		panic(err)
	}
	return c
}

func (f *Fake) Link(orderCode int64) (Link, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	l, ok := f.links[orderCode]
	if !ok {
		return Link{}, false
	}
	return *l, true
}

func (f *Fake) SetStatus(orderCode int64, status string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if l := f.links[orderCode]; l != nil {
		l.Status = status
		if status == "PAID" {
			l.AmountPaid = l.Amount
			l.Reference = "FT" + strconv.FormatInt(orderCode, 10)
		}
	}
}

func (f *Fake) respond(w http.ResponseWriter, status int, code, desc string, data any) {
	body := map[string]any{"code": code, "desc": desc}
	if data != nil {
		raw, _ := json.Marshal(data)
		body["data"] = json.RawMessage(raw)
		signature, _ := payos.SignData(TestChecksum, raw)
		if f.CorruptSignature {
			signature = strings.Repeat("0", 64)
		}
		body["signature"] = signature
	} else {
		body["data"] = nil
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func (f *Fake) handle(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, r.Method+" "+r.URL.Path)
	if r.Header.Get("x-client-id") != TestClientID || r.Header.Get("x-api-key") != TestAPIKey {
		f.respond(w, 401, "401", "Unauthorized", nil)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/v2/payment-requests")
	switch {
	case r.Method == http.MethodPost && path == "":
		var body struct {
			OrderCode   int64  `json:"orderCode"`
			Amount      int64  `json:"amount"`
			Description string `json:"description"`
			ReturnURL   string `json:"returnUrl"`
			CancelURL   string `json:"cancelUrl"`
			ExpiredAt   int64  `json:"expiredAt"`
			Signature   string `json:"signature"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || f.FailCreate {
			f.respond(w, 400, "20", "Thông tin không hợp lệ", nil)
			return
		}
		if body.Signature != payos.SignPaymentRequest(TestChecksum, body.Amount, body.CancelURL, body.Description, body.OrderCode, body.ReturnURL) {
			f.respond(w, 400, "201", "Chữ ký không hợp lệ", nil)
			return
		}
		if _, exists := f.links[body.OrderCode]; exists {
			f.respond(w, 400, "231", "Đơn thanh toán đã tồn tại", nil)
			return
		}
		if body.Amount < 2000 {
			f.respond(w, 400, "20", "Số tiền tối thiểu 2000", nil)
			return
		}
		l := &Link{OrderCode: body.OrderCode, Amount: body.Amount, Status: "PENDING", PaymentLinkID: fmt.Sprintf("link%d", body.OrderCode), ReturnURL: body.ReturnURL, CancelURL: body.CancelURL, Description: body.Description, ExpiredAt: body.ExpiredAt}
		f.links[l.OrderCode] = l
		f.respond(w, 200, "00", "success", map[string]any{"bin": "970415", "accountNumber": "0000", "accountName": "TEST", "amount": l.Amount, "description": l.Description, "orderCode": l.OrderCode, "currency": "VND", "paymentLinkId": l.PaymentLinkID, "status": "PENDING", "checkoutUrl": f.Server.URL + "/checkout/" + l.PaymentLinkID, "qrCode": "qr"})
	case r.Method == http.MethodGet:
		code, _ := strconv.ParseInt(strings.TrimPrefix(path, "/"), 10, 64)
		l := f.links[code]
		if l == nil {
			f.respond(w, 404, "101", "Không tìm thấy", nil)
			return
		}
		txs := []map[string]any{}
		if l.AmountPaid > 0 {
			txs = append(txs, map[string]any{"reference": l.Reference, "amount": l.AmountPaid, "transactionDateTime": time.Now().Format("2006-01-02 15:04:05")})
		}
		f.respond(w, 200, "00", "success", map[string]any{"id": l.PaymentLinkID, "orderCode": l.OrderCode, "amount": l.Amount, "amountPaid": l.AmountPaid, "amountRemaining": l.Amount - l.AmountPaid, "status": l.Status, "transactions": txs})
	case r.Method == http.MethodPost && strings.HasSuffix(path, "/cancel"):
		code, _ := strconv.ParseInt(strings.Trim(strings.TrimSuffix(path, "/cancel"), "/"), 10, 64)
		l := f.links[code]
		if l == nil || l.Status == "PAID" {
			f.respond(w, 400, "101", "Không thể huỷ", nil)
			return
		}
		l.Status = "CANCELLED"
		f.respond(w, 200, "00", "success", map[string]any{"id": l.PaymentLinkID, "orderCode": l.OrderCode, "amount": l.Amount, "status": "CANCELLED"})
	default:
		f.respond(w, 404, "404", "Not found", nil)
	}
}

// WebhookBody builds a correctly signed payment webhook, as payOS would send.
func WebhookBody(orderCode, amount int64, reference, paymentLinkID string) []byte {
	return signed(map[string]any{"orderCode": orderCode, "amount": amount, "description": "ESTUDE", "accountNumber": "12345678", "reference": reference, "transactionDateTime": "2026-01-01 10:00:00", "currency": "VND", "paymentLinkId": paymentLinkID, "code": "00", "desc": "Thành công", "counterAccountBankId": "", "counterAccountBankName": "", "counterAccountName": "", "counterAccountNumber": "", "virtualAccountName": "", "virtualAccountNumber": ""}, true)
}

func signed(data map[string]any, success bool) []byte {
	raw, _ := json.Marshal(data)
	signature, _ := payos.SignData(TestChecksum, raw)
	body, _ := json.Marshal(map[string]any{"code": "00", "desc": "success", "success": success, "data": json.RawMessage(raw), "signature": signature})
	return body
}

// TamperedWebhookBody changes the amount after signing.
func TamperedWebhookBody(orderCode, signedAmount, claimedAmount int64, reference, paymentLinkID string) []byte {
	var body map[string]json.RawMessage
	_ = json.Unmarshal(WebhookBody(orderCode, signedAmount, reference, paymentLinkID), &body)
	var data map[string]any
	_ = json.Unmarshal(body["data"], &data)
	data["amount"] = claimedAmount
	raw, _ := json.Marshal(data)
	body["data"] = raw
	out, _ := json.Marshal(body)
	return out
}
