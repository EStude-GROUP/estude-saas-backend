package domainprovision

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"
)

// Remove only accepts historical, unused mappings checked under the worker's
// hostname lock. Deep legacy names can be deleted even though new ones cannot
// be provisioned with Universal SSL. Never remove a zone or an account domain.
func (c *Client) Remove(ctx context.Context, host string, tenant uuid.UUID) error {
	if tenant == uuid.Nil || !c.hostInZone(host) {
		return problem("CLEANUP_HOSTNAME_OUTSIDE_ZONE")
	}
	path := "/v9/projects/" + url.PathEscape(c.Config.ProjectID) + "/domains/" + url.PathEscape(host)
	var domain vercelDomain
	status, err := c.call(ctx, "VERCEL", "GET", path, nil, &domain)
	if err != nil && status != http.StatusNotFound {
		return err
	}
	vercelExists := status != http.StatusNotFound
	if vercelExists && (domain.Name != host || (domain.ProjectID != "" && strings.HasPrefix(c.Config.ProjectID, "prj_") && domain.ProjectID != c.Config.ProjectID)) {
		return problem("VERCEL_DOMAIN_CONFLICT")
	}
	dnsPath := "/zones/" + url.PathEscape(c.Config.ZoneID) + "/dns_records"
	var list struct {
		Success    bool
		Result     []dnsRecord
		ResultInfo struct {
			TotalCount int `json:"total_count"`
		} `json:"result_info"`
	}
	_, err = c.call(ctx, "CLOUDFLARE", "GET", dnsPath+"?name="+url.QueryEscape(host)+"&per_page=100", nil, &list)
	if err != nil {
		return err
	}
	if !list.Success {
		return problem("CLOUDFLARE_RESPONSE")
	}
	if list.ResultInfo.TotalCount > len(list.Result) {
		return problem("CLEANUP_DNS_NOT_MANAGED")
	}
	comment := "estude-saas tenant:" + tenant.String()
	var target string
	for _, record := range list.Result {
		if record.ID == "" || record.Name != host || record.Type != "CNAME" {
			return problem("CLEANUP_DNS_NOT_MANAGED")
		}
		if record.Comment == comment {
			continue
		}
		// Legacy records were sometimes entered manually, before management
		// comments existed. Only adopt an untagged CNAME to this project's exact
		// recommended target; a different owner's tag or target blocks all deletes.
		if record.Comment != "" {
			return problem("CLEANUP_DNS_NOT_MANAGED")
		}
		if target == "" {
			target, err = c.target(ctx, host)
			if err != nil {
				return err
			}
		}
		if strings.TrimSuffix(strings.ToLower(record.Content), ".") != target {
			return problem("CLEANUP_DNS_NOT_MANAGED")
		}
	}
	// Validate the entire list before deleting anything. Shared _vercel TXT
	// challenges are intentionally outside this exact-host CNAME cleanup.
	for _, record := range list.Result {
		var deleted struct{ Success bool }
		status, err := c.call(ctx, "CLOUDFLARE", "DELETE", dnsPath+"/"+url.PathEscape(record.ID), nil, &deleted)
		if status == http.StatusNotFound {
			continue
		}
		if err != nil {
			return err
		}
		if !deleted.Success {
			return problem("CLOUDFLARE_RESPONSE")
		}
	}
	if vercelExists {
		status, err = c.call(ctx, "VERCEL", "DELETE", path, nil, nil)
		if err != nil && status != http.StatusNotFound {
			return err
		}
	}
	return nil
}
