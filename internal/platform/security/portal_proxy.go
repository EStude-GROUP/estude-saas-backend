package security

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// PortalProxyMessage is shared with the server-side Next.js proxies. Host is
// signed separately from the transport Host so CDNs route to the API origin.
func PortalProxyMessage(r *http.Request) string {
	return strings.Join([]string{"v1", r.Header.Get("X-Estude-Proxy-Time"), r.Method, r.URL.RequestURI(), r.Header.Get("X-Estude-Portal-Host"), r.Header.Get("X-Estude-Client-IP")}, "\n")
}

func VerifyPortalProxy(r *http.Request, secret string, now time.Time) bool {
	if len(secret) < 32 {
		return false
	}
	stamp, err := strconv.ParseInt(r.Header.Get("X-Estude-Proxy-Time"), 10, 64)
	if err != nil || stamp < now.Unix()-120 || stamp > now.Unix()+120 {
		return false
	}
	if ip := r.Header.Get("X-Estude-Client-IP"); ip != "" && net.ParseIP(ip) == nil {
		return false
	}
	signature, err := hex.DecodeString(r.Header.Get("X-Estude-Proxy-Signature"))
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(PortalProxyMessage(r)))
	return hmac.Equal(signature, mac.Sum(nil))
}
