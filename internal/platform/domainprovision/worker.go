package domainprovision

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Job struct {
	Hostname  string    `json:"hostname"`
	TenantID  uuid.UUID `json:"-"`
	Portal    string    `json:"portal"`
	Status    string    `json:"status"`
	Revision  int64     `json:"-"`
	Attempts  int       `json:"attempts"`
	LastError *string   `json:"lastError,omitempty"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Process leases one row atomically, then releases the DB connection before
// network calls. Revisions fence stale workers after a profile edit/retry.
func Process(ctx context.Context, db *gorm.DB, c *Client) (bool, error) {
	if !c.Config.Enabled {
		return false, nil
	}
	var job Job
	r := db.WithContext(ctx).Raw(`WITH candidate AS (
 SELECT j.hostname FROM platform.domain_provision_jobs j JOIN platform.tenant_domains d ON d.hostname=j.hostname AND d.tenant_id=j.tenant_id
 WHERE j.hostname NOT LIKE '%.localhost' AND j.status IN ('PENDING','WAITING','ERROR','PROCESSING') AND j.next_attempt_at<=now() AND (j.lease_until IS NULL OR j.lease_until<now())
 ORDER BY j.next_attempt_at,j.hostname FOR UPDATE OF j SKIP LOCKED LIMIT 1
 ) UPDATE platform.domain_provision_jobs j SET status='PROCESSING',attempts=attempts+1,revision=revision+1,lease_until=now()+interval '3 minutes',updated_at=now()
 FROM candidate c WHERE j.hostname=c.hostname RETURNING j.*`).Scan(&job)
	if r.Error != nil {
		return false, r.Error
	}
	if r.RowsAffected == 0 {
		return false, nil
	}
	err := c.Reconcile(ctx, job.Hostname, job.TenantID)
	status, code, delay := "READY", "", time.Duration(0)
	if err != nil {
		status = "ERROR"
		code = "PROVIDER_UNAVAILABLE"
		var provider *ProviderError
		if errors.As(err, &provider) {
			code = provider.Code
		}
		if strings.Contains(code, "PENDING") {
			status = "WAITING"
		}
		attempt := min(job.Attempts, 6)
		delay = time.Duration(1<<attempt) * 15 * time.Second
		if delay > 15*time.Minute {
			delay = 15 * time.Minute
		}
	}
	var stored any
	if code != "" {
		stored = code
	}
	u := db.WithContext(ctx).Exec(`UPDATE platform.domain_provision_jobs SET status=?,last_error=?,next_attempt_at=?,lease_until=NULL,updated_at=now() WHERE hostname=? AND revision=? AND status='PROCESSING'`, status, stored, time.Now().Add(delay), job.Hostname, job.Revision)
	return true, u.Error
}
