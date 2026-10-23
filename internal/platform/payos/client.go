package payos

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const DefaultBaseURL = "https://api-merchant.payos.vn"

// Config holds credentials. Its String method never prints them.
type Config struct {
	ClientID, APIKey, ChecksumKey, BaseURL string
}

func (Config) String() string { return "payos.Config{redacted}" }

// ConfigFromEnv reads PAYOS_CLIENT_ID, PAYOS_API_KEY, PAYOS_CHECKSUM_KEY and the
// optional PAYOS_BASE_URL (tests point it at a local fake). ok is false unless all
// three credentials are set.
func ConfigFromEnv() (Config, bool) {
	c := Config{ClientID: os.Getenv("PAYOS_CLIENT_ID"), APIKey: os.Getenv("PAYOS_API_KEY"), ChecksumKey: os.Getenv("PAYOS_CHECKSUM_KEY"), BaseURL: os.Getenv("PAYOS_BASE_URL")}
	return c, c.ClientID != "" && c.APIKey != "" && c.ChecksumKey != ""
}

type Client struct {
	cfg  Config
	base *url.URL
	http *http.Client
}

// New validates the destination: HTTPS only, except for loopback test servers.
func New(cfg Config, hc *http.Client) (*Client, error) {
	if cfg.ClientID == "" || cfg.APIKey == "" || cfg.ChecksumKey == "" {
		return nil, errors.New("payos: credentials required")
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = DefaultBaseURL
	}
	base, err := url.Parse(cfg.BaseURL)
	if err != nil || base.Host == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" {
		return nil, errors.New("payos: invalid base URL")
	}
	host := base.Hostname()
	ip := net.ParseIP(host)
	loopback := host == "localhost" || (ip != nil && ip.IsLoopback())
	if base.Scheme != "https" && !(base.Scheme == "http" && loopback) {
		return nil, errors.New("payos: base URL must use HTTPS")
	}
	if hc == nil {
		hc = &http.Client{Timeout: 15 * time.Second}
	}
	// A payment API must never redirect with credentials attached.
	hc2 := *hc
	hc2.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Client{cfg: cfg, base: base, http: &hc2}, nil
}

// APIError is a payOS refusal; it carries no request data.
type APIError struct {
	HTTPStatus int
	Code, Desc string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("payos: http %d code %s", e.HTTPStatus, e.Code)
}

type Item struct {
	Name     string `json:"name"`
	Quantity int    `json:"quantity"`
	Price    int64  `json:"price"`
}

type CreateLinkRequest struct {
	OrderCode   int64
	Amount      int64
	Description string
	Items       []Item
	ReturnURL   string
	CancelURL   string
	ExpiredAt   int64 // unix seconds, optional
	BuyerName   string
	BuyerEmail  string
	BuyerPhone  string
}

type PaymentLink struct {
	OrderCode     int64  `json:"orderCode"`
	Amount        int64  `json:"amount"`
	Description   string `json:"description"`
	Currency      string `json:"currency"`
	PaymentLinkID string `json:"paymentLinkId"`
	Status        string `json:"status"`
	CheckoutURL   string `json:"checkoutUrl"`
	QRCode        string `json:"qrCode"`
}

type Transaction struct {
	Reference           string `json:"reference"`
	Amount              int64  `json:"amount"`
	TransactionDateTime string `json:"transactionDateTime"`
}

type PaymentInfo struct {
	ID                 string        `json:"id"`
	OrderCode          int64         `json:"orderCode"`
	Amount             int64         `json:"amount"`
	AmountPaid         int64         `json:"amountPaid"`
	AmountRemaining    int64         `json:"amountRemaining"`
	Status             string        `json:"status"`
	Transactions       []Transaction `json:"transactions"`
	CancellationReason string        `json:"cancellationReason"`
}

type envelope struct {
	Code      string          `json:"code"`
	Desc      string          `json:"desc"`
	Data      json.RawMessage `json:"data"`
	Signature string          `json:"signature"`
}

func (c *Client) do(ctx context.Context, method, path string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(encoded)
	}
	target := *c.base
	target.Path = strings.TrimRight(c.base.Path, "/") + path
	req, err := http.NewRequestWithContext(ctx, method, target.String(), reader)
	if err != nil {
		return err
	}
	req.Header.Set("x-client-id", c.cfg.ClientID)
	req.Header.Set("x-api-key", c.cfg.APIKey)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return errors.New("payos: request failed")
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return errors.New("payos: response unreadable")
	}
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return &APIError{HTTPStatus: res.StatusCode, Code: "INVALID_RESPONSE"}
	}
	if res.StatusCode/100 != 2 || env.Code != "00" {
		return &APIError{HTTPStatus: res.StatusCode, Code: env.Code, Desc: env.Desc}
	}
	// payOS signs response data with the same algorithm as webhooks. A signature that
	// is present must verify; fail closed on a mismatch.
	if env.Signature != "" && len(env.Data) > 0 && string(env.Data) != "null" {
		if err := VerifyData(c.cfg.ChecksumKey, env.Data, env.Signature); err != nil {
			return ErrBadSignature
		}
	}
	if out == nil {
		return nil
	}
	if len(env.Data) == 0 || string(env.Data) == "null" {
		return &APIError{HTTPStatus: res.StatusCode, Code: "EMPTY_DATA"}
	}
	return json.Unmarshal(env.Data, out)
}

// CreatePaymentLink asks payOS for a checkout URL. The amount is whatever the
// caller computed server-side; callers must never pass a client-supplied value.
func (c *Client) CreatePaymentLink(ctx context.Context, in CreateLinkRequest) (PaymentLink, error) {
	var out PaymentLink
	if in.OrderCode <= 0 || in.Amount < 1 || in.Description == "" || in.ReturnURL == "" || in.CancelURL == "" {
		return out, errors.New("payos: invalid payment request")
	}
	body := map[string]any{
		"orderCode": in.OrderCode, "amount": in.Amount, "description": in.Description,
		"returnUrl": in.ReturnURL, "cancelUrl": in.CancelURL,
		"signature": SignPaymentRequest(c.cfg.ChecksumKey, in.Amount, in.CancelURL, in.Description, in.OrderCode, in.ReturnURL),
	}
	if len(in.Items) > 0 {
		body["items"] = in.Items
	}
	if in.ExpiredAt > 0 {
		body["expiredAt"] = in.ExpiredAt
	}
	for key, value := range map[string]string{"buyerName": in.BuyerName, "buyerEmail": in.BuyerEmail, "buyerPhone": in.BuyerPhone} {
		if value != "" {
			body[key] = value
		}
	}
	if err := c.do(ctx, http.MethodPost, "/v2/payment-requests", body, &out); err != nil {
		return PaymentLink{}, err
	}
	if out.OrderCode != in.OrderCode || out.CheckoutURL == "" {
		return PaymentLink{}, errors.New("payos: response does not match request")
	}
	return out, nil
}

func (c *Client) GetPaymentInfo(ctx context.Context, orderCode int64) (PaymentInfo, error) {
	var out PaymentInfo
	if err := c.do(ctx, http.MethodGet, "/v2/payment-requests/"+strconv.FormatInt(orderCode, 10), nil, &out); err != nil {
		return PaymentInfo{}, err
	}
	if out.OrderCode != orderCode {
		return PaymentInfo{}, errors.New("payos: response does not match request")
	}
	return out, nil
}

func (c *Client) CancelPaymentLink(ctx context.Context, orderCode int64, reason string) error {
	body := map[string]any{}
	if reason != "" {
		body["cancellationReason"] = reason
	}
	return c.do(ctx, http.MethodPost, "/v2/payment-requests/"+strconv.FormatInt(orderCode, 10)+"/cancel", body, nil)
}

// WebhookData is the signed "data" object of a payment webhook.
type WebhookData struct {
	OrderCode           int64  `json:"orderCode"`
	Amount              int64  `json:"amount"`
	Description         string `json:"description"`
	AccountNumber       string `json:"accountNumber"`
	Reference           string `json:"reference"`
	TransactionDateTime string `json:"transactionDateTime"`
	Currency            string `json:"currency"`
	PaymentLinkID       string `json:"paymentLinkId"`
	Code                string `json:"code"`
	Desc                string `json:"desc"`
}

type WebhookEvent struct {
	Success bool
	Code    string
	Data    WebhookData
}

// VerifyWebhook authenticates a webhook body and only then decodes it.
func (c *Client) VerifyWebhook(body []byte) (WebhookEvent, error) {
	var env struct {
		Code      string          `json:"code"`
		Success   bool            `json:"success"`
		Data      json.RawMessage `json:"data"`
		Signature string          `json:"signature"`
	}
	if err := json.Unmarshal(body, &env); err != nil || len(env.Data) == 0 || env.Signature == "" {
		return WebhookEvent{}, ErrBadSignature
	}
	if err := VerifyData(c.cfg.ChecksumKey, env.Data, env.Signature); err != nil {
		return WebhookEvent{}, ErrBadSignature
	}
	var data WebhookData
	if err := json.Unmarshal(env.Data, &data); err != nil {
		return WebhookEvent{}, ErrBadSignature
	}
	return WebhookEvent{Success: env.Success, Code: env.Code, Data: data}, nil
}
