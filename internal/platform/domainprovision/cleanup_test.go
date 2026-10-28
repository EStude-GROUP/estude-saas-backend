package domainprovision

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestRemoveLegacyDomainsIsScopedAndIdempotent(t *testing.T) {
	for _, tagged := range []bool{true, false} {
		t.Run(map[bool]string{true: "managed", false: "legacy_matching_target"}[tagged], func(t *testing.T) {
			host, tenant := "admin.school.saas.example.test", uuid.New()
			record := dnsRecord{ID: "old", Type: "CNAME", Name: host, Content: "project.vercel-dns.com."}
			if tagged {
				record.Comment = "estude-saas tenant:" + tenant.String()
			}
			dnsExists, vercelExists := true, true
			dnsDeletes, vercelDeletes := 0, 0
			c := New(Config{ZoneID: "zone", ZoneName: "example.test", ProjectID: "prj_school", TeamID: "team", CloudflareToken: "cf-secret", VercelToken: "vercel-secret", Proxied: true})
			c.HTTP.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
				if r.URL.Host == "api.vercel.com" {
					if r.Header.Get("Authorization") != "Bearer vercel-secret" || r.URL.Query().Get("teamId") != "team" {
						t.Fatal("incorrect Vercel credentials or team scope")
					}
					if strings.HasSuffix(r.URL.Path, "/config") {
						return response(200, `{"recommendedCNAME":[{"value":"project.vercel-dns.com","rank":1}]}`), nil
					}
					if r.URL.Path != "/v9/projects/prj_school/domains/"+host {
						t.Fatal("accessed a different project or account domain", r.URL)
					}
					if !vercelExists {
						return response(404, `{}`), nil
					}
					if r.Method == "DELETE" {
						vercelExists = false
						vercelDeletes++
						return response(204, ""), nil
					}
					if r.Method != "GET" {
						t.Fatal("cleanup tried to create a Vercel domain")
					}
					return response(200, `{"name":"`+host+`","projectId":"prj_school"}`), nil
				}
				if r.URL.Host != "api.cloudflare.com" || r.Header.Get("Authorization") != "Bearer cf-secret" {
					t.Fatal("unexpected provider request", r.URL)
				}
				if r.Method == "DELETE" {
					if r.URL.Path != "/client/v4/zones/zone/dns_records/old" {
						t.Fatal("deleted a different DNS record", r.URL)
					}
					dnsExists = false
					dnsDeletes++
					return response(200, `{"success":true}`), nil
				}
				if r.Method != "GET" || r.URL.Query().Get("name") != host {
					t.Fatal("cleanup accessed another DNS name or wrote a record", r.URL)
				}
				records := []dnsRecord{}
				if dnsExists {
					records = append(records, record)
				}
				body, _ := json.Marshal(map[string]any{"success": true, "result": records})
				return response(200, string(body)), nil
			})
			for i := 0; i < 2; i++ {
				if err := c.Remove(context.Background(), host, tenant); err != nil {
					t.Fatal(err)
				}
			}
			if dnsDeletes != 1 || vercelDeletes != 1 {
				t.Fatal("cleanup is not idempotent", dnsDeletes, vercelDeletes)
			}
		})
	}
}

func TestRemoveRefusesUnmanagedOrMismatchedResources(t *testing.T) {
	host, tenant := "admin.school.saas.example.test", uuid.New()
	for _, test := range []struct {
		name, dns, vercel, code string
	}{
		{"foreign_target", `{"id":"old","type":"CNAME","name":"` + host + `","content":"elsewhere.example.test"}`, "", "CLEANUP_DNS_NOT_MANAGED"},
		{"foreign_tenant", `{"id":"old","type":"CNAME","name":"` + host + `","content":"project.vercel-dns.com","comment":"estude-saas tenant:someone-else"}`, "", "CLEANUP_DNS_NOT_MANAGED"},
		{"mixed_ownership", `{"id":"owned","type":"CNAME","name":"` + host + `","comment":"estude-saas tenant:` + tenant.String() + `"},{"id":"foreign","type":"CNAME","name":"` + host + `","comment":"another owner"}`, "", "CLEANUP_DNS_NOT_MANAGED"},
		{"unrelated_type", `{"id":"old","type":"A","name":"` + host + `","content":"192.0.2.1"}`, "", "CLEANUP_DNS_NOT_MANAGED"},
		{"different_name", `{"id":"old","type":"CNAME","name":"another.example.test","content":"project.vercel-dns.com"}`, "", "CLEANUP_DNS_NOT_MANAGED"},
		{"missing_record_id", `{"type":"CNAME","name":"` + host + `","content":"project.vercel-dns.com"}`, "", "CLEANUP_DNS_NOT_MANAGED"},
		{"wrong_project", "", `{"name":"` + host + `","projectId":"prj_other"}`, "VERCEL_DOMAIN_CONFLICT"},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := New(Config{ZoneID: "zone", ZoneName: "example.test", ProjectID: "prj_school", CNAMETarget: "project.vercel-dns.com"})
			c.HTTP.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
				if r.Method != "GET" {
					t.Fatal("deleted an unmanaged resource")
				}
				if r.URL.Host == "api.vercel.com" {
					if test.vercel != "" {
						return response(200, test.vercel), nil
					}
					return response(200, `{"name":"`+host+`","projectId":"prj_school"}`), nil
				}
				return response(200, `{"success":true,"result":[`+test.dns+`]}`), nil
			})
			if err := c.Remove(context.Background(), host, tenant); err == nil || err.Error() != test.code {
				t.Fatal("wrong cleanup result", err)
			}
		})
	}
}

func TestRemoveResumesAfterPartialDeletion(t *testing.T) {
	host, tenant := "admin.school.example.test", uuid.New()
	dnsExists, failVercel := true, true
	c := New(Config{ZoneID: "zone", ZoneName: "example.test", ProjectID: "project"})
	c.HTTP.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "api.vercel.com" {
			if r.Method == "DELETE" {
				if failVercel {
					failVercel = false
					return response(503, `{"token":"never-store-this"}`), nil
				}
				return response(404, `{}`), nil
			}
			return response(200, `{"name":"`+host+`"}`), nil
		}
		if r.Method == "DELETE" {
			dnsExists = false
			return response(404, `{}`), nil
		}
		if !dnsExists {
			return response(200, `{"success":true,"result":[]}`), nil
		}
		return response(200, `{"success":true,"result":[{"id":"old","name":"`+host+`","type":"CNAME","comment":"estude-saas tenant:`+tenant.String()+`"}]}`), nil
	})
	if err := c.Remove(context.Background(), host, tenant); err == nil || err.Error() != "VERCEL_HTTP_503" {
		t.Fatal("missing bounded provider failure", err)
	}
	if err := c.Remove(context.Background(), host, tenant); err != nil {
		t.Fatal("could not resume partial cleanup", err)
	}
}

func TestRemoveDoesNotContactProvidersOutsideZone(t *testing.T) {
	c := New(Config{ZoneName: "example.test", Proxied: true})
	c.HTTP.Transport = roundTrip(func(*http.Request) (*http.Response, error) {
		t.Fatal("contacted providers outside the configured zone")
		return nil, nil
	})
	for _, host := range []string{"example.test", "evil.test", "school.example.test.evil.test", "*.example.test"} {
		if err := c.Remove(context.Background(), host, uuid.New()); err == nil {
			t.Fatal("accepted", host)
		}
	}
}
