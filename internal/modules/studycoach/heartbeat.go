package studycoach

import (
	"context"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"time"
)

// The lease exceeds the hard three-minute operation deadline. Heartbeats also
// observe cancellation/session revocation while IO is in flight; an expired
// lease is never resurrected. stop waits for the goroutine before returning.
func (s *Service) heartbeat(parent context.Context, t tenancy.Tenant, job Job, token uuid.UUID) (context.Context, func()) {
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				tick, finish := context.WithTimeout(ctx, 3*time.Second)
				e := s.within(tick, t, job.principal(), "study.create", func(tx *gorm.DB, p identity.Principal) error {
					r := tx.Model(&Job{}).Where("id=? AND owner_id=? AND status='PROCESSING' AND lease_token=? AND lease_until>now()", job.ID, p.User.ID, token).Update("lease_until", time.Now().UTC().Add(studyLeaseDuration))
					if r.Error != nil {
						return r.Error
					}
					if r.RowsAffected != 1 {
						return conflict("Tác vụ đã mất lease")
					}
					return nil
				})
				finish()
				if e != nil {
					cancel()
					return
				}
			}
		}
	}()
	return ctx, func() { cancel(); <-done }
}
