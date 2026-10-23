package security

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestPortalProxySignature(t *testing.T) {
	secret := strings.Repeat("proxy-key-", 4)
	now := time.Now()
	request := func() *http.Request {
		r := httptest.NewRequest("POST", "https://saas-api.example.test/api/platform/v1/login?next=a%2Fb", nil)
		r.Header.Set("X-Estude-Portal-Host", "saas-admin.example.test")
		r.Header.Set("X-Estude-Client-IP", "203.0.113.4")
		r.Header.Set("X-Estude-Proxy-Time", strconv.FormatInt(now.Unix(), 10))
		h := hmac.New(sha256.New, []byte(secret))
		h.Write([]byte(PortalProxyMessage(r)))
		r.Header.Set("X-Estude-Proxy-Signature", hex.EncodeToString(h.Sum(nil)))
		return r
	}
	if !VerifyPortalProxy(request(), secret, now) {
		t.Fatal("valid signature rejected")
	}
	for name, mutate := range map[string]func(*http.Request){
		"host":      func(r *http.Request) { r.Header.Set("X-Estude-Portal-Host", "admin-other.example.test") },
		"method":    func(r *http.Request) { r.Method = "DELETE" },
		"path":      func(r *http.Request) { r.URL.Path = "/api/platform/v1/tenants" },
		"query":     func(r *http.Request) { r.URL.RawQuery = "next=evil" },
		"ip":        func(r *http.Request) { r.Header.Set("X-Estude-Client-IP", "203.0.113.9") },
		"signature": func(r *http.Request) { r.Header.Set("X-Estude-Proxy-Signature", "bad") },
	} {
		t.Run(name, func(t *testing.T) {
			r := request()
			mutate(r)
			if VerifyPortalProxy(r, secret, now) {
				t.Fatal("accepted tampering")
			}
		})
	}
	if VerifyPortalProxy(request(), secret, now.Add(121*time.Second)) {
		t.Fatal("accepted expired signature")
	}
	if VerifyPortalProxy(request(), secret, now.Add(-121*time.Second)) {
		t.Fatal("accepted future signature")
	}
	if VerifyPortalProxy(request(), "", now) {
		t.Fatal("accepted unsigned configuration")
	}
}
