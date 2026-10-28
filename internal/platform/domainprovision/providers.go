package domainprovision

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"
)

// Error codes are deliberately bounded: provider responses may contain tokens,
// challenge contents or user data and must never be stored in logs/UI.
type ProviderError struct{ Code string }

func (e *ProviderError) Error() string { return e.Code }
func problem(code string) error        { return &ProviderError{Code: code} }

func (c *Client) call(ctx context.Context, provider, method, path string, body, out any) (int, error) {
	base, token := "https://api.cloudflare.com/client/v4", c.Config.CloudflareToken
	if provider == "VERCEL" {
		base, token = "https://api.vercel.com", c.Config.VercelToken
		u, err := url.Parse(path)
		if err != nil {
			return 0, problem("VERCEL_REQUEST")
		}
		if c.Config.TeamID != "" {
			q := u.Query()
			q.Set("teamId", c.Config.TeamID)
			u.RawQuery = q.Encode()
		}
		path = u.String()
	}
	var payload []byte
	if body != nil {
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			return 0, err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, bytes.NewReader(payload))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return 0, problem(provider + "_UNAVAILABLE")
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return res.StatusCode, problem(fmt.Sprintf("%s_HTTP_%d", provider, res.StatusCode))
	}
	if out != nil {
		if err := json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(out); err != nil {
			return res.StatusCode, problem(provider + "_RESPONSE")
		}
	}
	return res.StatusCode, nil
}

type vercelDomain struct {
	Name         string                                 `json:"name"`
	ProjectID    string                                 `json:"projectId"`
	Verified     bool                                   `json:"verified"`
	Verification []struct{ Type, Domain, Value string } `json:"verification"`
}

func (c *Client) domain(ctx context.Context, host string) (vercelDomain, error) {
	var d vercelDomain
	path := "/v9/projects/" + url.PathEscape(c.Config.ProjectID) + "/domains/" + url.PathEscape(host)
	status, err := c.call(ctx, "VERCEL", "GET", path, nil, &d)
	if status == 404 {
		_, err = c.call(ctx, "VERCEL", "POST", "/v10/projects/"+url.PathEscape(c.Config.ProjectID)+"/domains", map[string]string{"name": host}, &d)
		if err != nil { // A parallel worker/crash may already have added it.
			_, err = c.call(ctx, "VERCEL", "GET", path, nil, &d)
		}
	}
	if err != nil {
		return d, err
	}
	if d.Name != host || (d.ProjectID != "" && strings.HasPrefix(c.Config.ProjectID, "prj_") && d.ProjectID != c.Config.ProjectID) {
		return d, problem("VERCEL_DOMAIN_CONFLICT")
	}
	return d, nil
}

func (c *Client) target(ctx context.Context, host string) (string, error) {
	if c.Config.CNAMETarget != "" {
		return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(c.Config.CNAMETarget)), "."), nil
	}
	var config struct {
		RecommendedCNAME []struct {
			Value string
			Rank  int
		} `json:"recommendedCNAME"`
	}
	_, err := c.call(ctx, "VERCEL", "GET", "/v6/domains/"+url.PathEscape(host)+"/config?projectIdOrName="+url.QueryEscape(c.Config.ProjectID), nil, &config)
	if err != nil {
		return "", err
	}
	if len(config.RecommendedCNAME) == 0 {
		return "", problem("VERCEL_CNAME_REQUIRED")
	}
	best := config.RecommendedCNAME[0]
	for _, item := range config.RecommendedCNAME {
		if item.Rank < best.Rank {
			best = item
		}
	}
	target := strings.TrimSuffix(strings.ToLower(best.Value), ".")
	// The provider supplies a DNS destination, never a URL/IP or frontend origin.
	if target == "" || strings.ContainsAny(target, "/:@ ") {
		return "", problem("VERCEL_CNAME_REQUIRED")
	}
	return target, nil
}

type dnsRecord struct {
	ID      string `json:"id,omitempty"`
	Type    string `json:"type"`
	Name    string `json:"name"`
	Content string `json:"content"`
	Proxied bool   `json:"proxied"`
	TTL     int    `json:"ttl"`
	Comment string `json:"comment"`
}

func (c *Client) dns(ctx context.Context, want dnsRecord) error {
	path := "/zones/" + url.PathEscape(c.Config.ZoneID) + "/dns_records"
	var list struct {
		Success bool
		Result  []dnsRecord
	}
	_, err := c.call(ctx, "CLOUDFLARE", "GET", path+"?name="+url.QueryEscape(want.Name)+"&per_page=100", nil, &list)
	if err != nil {
		return err
	}
	if !list.Success {
		return problem("CLOUDFLARE_RESPONSE")
	}
	var owned *dnsRecord
	for i := range list.Result {
		r := &list.Result[i]
		if r.Type == want.Type && strings.Trim(r.Content, "\"") == want.Content && (want.Type == "TXT" || r.Proxied == want.Proxied) {
			return nil
		}
		if want.Type == "CNAME" {
			if r.Type == "CNAME" && r.Comment == want.Comment {
				owned = r
			} else {
				return problem("DNS_CONFLICT")
			}
		}
	}
	method := "POST"
	if owned != nil {
		method = "PUT"
		path += "/" + url.PathEscape(owned.ID)
	}
	var response struct{ Success bool }
	_, err = c.call(ctx, "CLOUDFLARE", method, path, want, &response)
	if err != nil {
		return err
	}
	if !response.Success {
		return problem("CLOUDFLARE_RESPONSE")
	}
	return nil
}

func (c *Client) Reconcile(ctx context.Context, host string, tenant uuid.UUID) error {
	if !c.validHost(host) {
		return problem("HOSTNAME_OUTSIDE_ZONE_OR_SSL")
	}
	d, err := c.domain(ctx, host)
	if err != nil {
		return err
	}
	target, err := c.target(ctx, host)
	if err != nil {
		return err
	}
	comment := "estude-saas tenant:" + tenant.String()
	if err = c.dns(ctx, dnsRecord{Type: "CNAME", Name: host, Content: target, Proxied: c.Config.Proxied, TTL: 1, Comment: comment}); err != nil {
		return err
	}
	if !d.Verified {
		for _, v := range d.Verification {
			name := strings.TrimSuffix(strings.ToLower(v.Domain), ".")
			if v.Type != "TXT" || (name != c.Config.ZoneName && !strings.HasSuffix(name, "."+c.Config.ZoneName)) || v.Value == "" {
				return problem("VERCEL_VERIFICATION_REQUIRED")
			}
			if err = c.dns(ctx, dnsRecord{Type: "TXT", Name: name, Content: v.Value, TTL: 1, Comment: comment}); err != nil {
				return err
			}
		}
		_, err = c.call(ctx, "VERCEL", "POST", "/v9/projects/"+url.PathEscape(c.Config.ProjectID)+"/domains/"+url.PathEscape(host)+"/verify", nil, &d)
		if err != nil {
			return err
		}
		if !d.Verified {
			return problem("VERCEL_VERIFICATION_PENDING")
		}
	}
	// Probe a frontend-owned endpoint over real TLS, with no redirects. A mere
	// successful DNS/API write does not mean either CDN's certificate is ready.
	req, _ := http.NewRequestWithContext(ctx, "GET", "https://"+host+"/.well-known/estude-domain", nil)
	res, err := c.HTTP.Do(req)
	if err != nil {
		return problem("HTTPS_PENDING")
	}
	defer res.Body.Close()
	var marker struct{ Service string }
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&marker) != nil || marker.Service != "estude-tenant-frontend" {
		return problem("HTTPS_OR_DEPLOYMENT_PENDING")
	}
	return nil
}
