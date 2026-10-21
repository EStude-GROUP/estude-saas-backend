package storage

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestContentStorageRejectsAnonymousExposure(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusUnauthorized, http.StatusOK, http.StatusPartialContent, http.StatusFound} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			var checks atomic.Int64
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "HEAD" && r.Header.Get("Authorization") != "" {
					w.Header().Set("Content-Length", "16")
					w.Header().Set("ETag", `"test-etag"`)
					w.Header().Set("Last-Modified", time.Now().UTC().Format(http.TimeFormat))
					w.WriteHeader(200)
					return
				}
				checks.Add(1)
				if status == http.StatusFound {
					w.Header().Set("Location", "https://example.invalid/never-follow")
				}
				w.WriteHeader(status)
			}))
			defer server.Close()
			s, e := NewS3(server.URL, server.URL, "private", "us-east-1", "key", "secret")
			if e != nil {
				t.Fatal(e)
			}
			e = s.AssertPrivate(context.Background(), "tenants/test/sealed/id/token")
			if checks.Load() != 1 {
				t.Fatal("anonymous exposure check did not run")
			}
			if (status == http.StatusForbidden || status == http.StatusUnauthorized) && e != nil {
				t.Fatal(e)
			}
			if status >= 200 && status < 300 && !errors.Is(e, ErrPublicAccess) {
				t.Fatal("anonymous reads must report the storage configuration error", e)
			}
			if status == http.StatusFound && !errors.Is(e, ErrAccess) {
				t.Fatal("redirected bytes were allowed", e)
			}
		})
	}
}
