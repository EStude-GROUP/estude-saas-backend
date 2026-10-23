package domainprovision

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func response(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}
}

func TestReconcileCreatesOrangeDNSAndVercelOnce(t *testing.T) {
	host := "admin-school.example.test"
	tenant := uuid.New()
	exists, verified := false, false
	domains, dnsWrites, probes := 0, 0, 0
	records := map[string][]dnsRecord{}
	c := New(Config{Enabled: true, ZoneID: "zone", ZoneName: "example.test", CloudflareToken: "cloud-secret", VercelToken: "vercel-secret", ProjectID: "prj_school", TeamID: "team", Proxied: true})
	c.HTTP.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		path := r.URL.Path
		if r.URL.Host == host {
			probes++
			if r.Header.Get("Authorization") != "" {
				t.Fatal("leaked provider token to website")
			}
			return response(200, `{"service":"estude-tenant-frontend"}`), nil
		}
		if r.URL.Host == "api.vercel.com" {
			if r.Header.Get("Authorization") != "Bearer vercel-secret" || r.URL.Query().Get("teamId") != "team" {
				t.Fatal("provider authentication or scope missing")
			}
			if strings.HasSuffix(path, "/config") {
				return response(200, `{"recommendedCNAME":[{"rank":2,"value":"wrong.vercel-dns.com"},{"rank":1,"value":"project.vercel-dns.com"}]}`), nil
			}
			if strings.HasSuffix(path, "/verify") {
				if len(records["_vercel.example.test"]) != 1 {
					t.Fatal("ownership not verified through DNS")
				}
				verified = true
			}
			if r.Method == "POST" && strings.HasSuffix(path, "/domains") {
				domains++
				exists = true
			}
			if !exists {
				return response(404, `{}`), nil
			}
			return response(200, fmt.Sprintf(`{"name":%q,"projectId":"prj_school","verified":%t,"verification":[{"type":"TXT","domain":"_vercel.example.test","value":"ownership"}]}`, host, verified)), nil
		}
		if r.URL.Host != "api.cloudflare.com" || r.Header.Get("Authorization") != "Bearer cloud-secret" {
			t.Fatal("unexpected provider request")
		}
		if r.Method == "GET" {
			b, _ := json.Marshal(map[string]any{"success": true, "result": records[r.URL.Query().Get("name")]})
			return response(200, string(b)), nil
		}
		var record dnsRecord
		if err := json.NewDecoder(r.Body).Decode(&record); err != nil {
			t.Fatal(err)
		}
		if record.Type == "CNAME" && (!record.Proxied || record.Content != "project.vercel-dns.com" || record.TTL != 1) {
			t.Fatal("wrong DNS configuration", record)
		}
		dnsWrites++
		records[record.Name] = append(records[record.Name], record)
		return response(200, `{"success":true}`), nil
	})
	for i := 0; i < 2; i++ {
		if err := c.Reconcile(context.Background(), host, tenant); err != nil {
			t.Fatal(err)
		}
	}
	if domains != 1 || dnsWrites != 2 || probes != 2 {
		t.Fatalf("non-idempotent provisioning: domains=%d dns=%d probes=%d", domains, dnsWrites, probes)
	}
}

func TestReconcileRejectsOutOfZoneAndDeepOrangeHost(t *testing.T) {
	c := New(Config{ZoneName: "example.test", Proxied: true})
	c.HTTP.Transport = roundTrip(func(*http.Request) (*http.Response, error) {
		t.Fatal("contacted provider for invalid hostname")
		return nil, nil
	})
	for _, host := range []string{"evil.test", "admin.school.example.test", "example.test", "admin-school.example.test.evil.test"} {
		if err := c.Reconcile(context.Background(), host, uuid.New()); err == nil {
			t.Fatal("accepted", host)
		}
	}
}

func TestDNSDoesNotOverwriteUnmanagedRecords(t *testing.T) {
	c := New(Config{ZoneID: "zone"})
	c.HTTP.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" {
			t.Fatal("overwrote unmanaged DNS")
		}
		return response(200, `{"success":true,"result":[{"id":"existing","type":"A","name":"admin-school.example.test","content":"192.0.2.1"}]}`), nil
	})
	err := c.dns(context.Background(), dnsRecord{Type: "CNAME", Name: "admin-school.example.test", Content: "project.vercel-dns.com", Comment: "managed"})
	if err == nil || err.Error() != "DNS_CONFLICT" {
		t.Fatal(err)
	}
}

func TestProviderErrorsDoNotExposeResponseSecrets(t *testing.T) {
	c := New(Config{})
	c.HTTP.Transport = roundTrip(func(*http.Request) (*http.Response, error) {
		return response(403, `{"token":"sensitive-provider-body"}`), nil
	})
	_, err := c.call(context.Background(), "CLOUDFLARE", "GET", "/zones/zone", nil, nil)
	if err == nil || err.Error() != "CLOUDFLARE_HTTP_403" {
		t.Fatal(err)
	}
}
