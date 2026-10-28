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

// Process leases one row atomically. Provider work uses a separate hostname-
// locked transaction, never the school/payment transaction that queued it.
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
	return true, runDomainJob(ctx, db, c, job, false)
}

// cleanupEligible is shared by claim and the final check under the hostname
// lock. A removed hostname must be unused globally, with all four current
// portals ready (localhost needs no provider readiness).
const cleanupEligible = `NOT EXISTS(SELECT 1 FROM platform.tenant_domains active WHERE active.hostname=j.hostname)
 AND (SELECT count(*)=4 AND count(DISTINCT d.portal)=4
 AND bool_and(d.hostname LIKE '%.localhost' OR coalesce(p.status='READY',false))
 FROM platform.tenant_domains d LEFT JOIN platform.domain_provision_jobs p ON p.hostname=d.hostname AND p.tenant_id=d.tenant_id
 WHERE d.tenant_id=j.tenant_id)`

// ProcessCleanup also picks up REMOVED rows written before cleanup was deployed.
func ProcessCleanup(ctx context.Context, db *gorm.DB, c *Client) (bool, error) {
	if !c.Config.Enabled {
		return false, nil
	}
	var job Job
	r := db.WithContext(ctx).Raw(`WITH candidate AS (
 SELECT j.hostname FROM platform.domain_provision_jobs j
 WHERE j.status IN ('REMOVED','CLEANUP_ERROR','CLEANING') AND j.next_attempt_at<=now()
 AND (j.lease_until IS NULL OR j.lease_until<now()) AND ` + cleanupEligible + `
 ORDER BY j.next_attempt_at,j.hostname FOR UPDATE OF j SKIP LOCKED LIMIT 1
 ) UPDATE platform.domain_provision_jobs j SET status='CLEANING',attempts=attempts+1,revision=revision+1,lease_until=now()+interval '3 minutes',updated_at=now()
 FROM candidate c WHERE j.hostname=c.hostname RETURNING j.*`).Scan(&job)
	if r.Error != nil || r.RowsAffected == 0 {
		return false, r.Error
	}
	return true, runDomainJob(ctx, db, c, job, true)
}

func runDomainJob(ctx context.Context, db *gorm.DB, c *Client, job Job, cleanup bool) error {
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var locked bool
		if err := tx.Raw(`SELECT pg_try_advisory_xact_lock(hashtextextended(?,0))`, "estude:domain:"+job.Hostname).Scan(&locked).Error; err != nil {
			return err
		}
		if !locked {
			status := "PENDING"
			if cleanup {
				status = "REMOVED"
			}
			return tx.Exec(`UPDATE platform.domain_provision_jobs SET status=?,lease_until=NULL,next_attempt_at=now()+interval '5 seconds' WHERE hostname=? AND revision=? AND status=?`, status, job.Hostname, job.Revision, job.Status).Error
		}
		eligible := `EXISTS(SELECT 1 FROM platform.tenant_domains d WHERE d.hostname=j.hostname AND d.tenant_id=j.tenant_id)`
		if cleanup {
			eligible = cleanupEligible
		}
		var allowed bool
		if err := tx.Raw(`SELECT EXISTS(SELECT 1 FROM platform.domain_provision_jobs j WHERE j.hostname=? AND j.revision=? AND j.status=? AND `+eligible+`)`, job.Hostname, job.Revision, job.Status).Scan(&allowed).Error; err != nil {
			return err
		}
		if !allowed {
			// Revisions/mappings may have changed between the claim and lock.
			// Release only our own claim so valid removed work can be retried.
			status := "PENDING"
			if cleanup {
				status = "REMOVED"
			}
			return tx.Exec(`UPDATE platform.domain_provision_jobs SET status=?,lease_until=NULL WHERE hostname=? AND revision=? AND status=?`, status, job.Hostname, job.Revision, job.Status).Error
		}
		var err error
		if cleanup {
			if !strings.HasSuffix(job.Hostname, ".localhost") {
				err = c.Remove(ctx, job.Hostname, job.TenantID)
			}
		} else {
			err = c.Reconcile(ctx, job.Hostname, job.TenantID)
		}
		return finishDomainJob(tx, job, err, cleanup)
	})
}

func finishDomainJob(db *gorm.DB, job Job, err error, cleanup bool) error {
	status, code, delay := "READY", "", time.Duration(0)
	if cleanup {
		status = "CLEANED"
	}
	if err != nil {
		status = "ERROR"
		if cleanup {
			status = "CLEANUP_ERROR"
		}
		code = "PROVIDER_UNAVAILABLE"
		var provider *ProviderError
		if errors.As(err, &provider) {
			code = provider.Code
		}
		if !cleanup && strings.Contains(code, "PENDING") {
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
	return db.Exec(`UPDATE platform.domain_provision_jobs SET status=?,last_error=?,next_attempt_at=?,lease_until=NULL,updated_at=now() WHERE hostname=? AND revision=? AND status=?`, status, stored, time.Now().Add(delay), job.Hostname, job.Revision, job.Status).Error
}
