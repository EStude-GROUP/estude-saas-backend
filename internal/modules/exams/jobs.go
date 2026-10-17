package exams

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"gorm.io/gorm"
	"time"
)

const Expiration = "exams.attempt-expiration.v1"
const ExpirationSweep = "exams.expiration-sweep.v1"
const ExpirationConsumer = "exams.expiration.v1"

func ScheduleExpirationTx(tx *gorm.DB, a Attempt) error {
	operation := uuid.NewSHA1(a.ID, []byte("deadline:1"))
	if e := jobs.EmitFor(tx, Expiration, ExpirationConsumer, a.ID, 1, operation, map[string]any{"attemptId": a.ID, "deadlineVersion": 1}); e != nil {
		return e
	}
	return tx.Model(&jobs.Event{}).Where("operation_id=?", operation).Update("available_at", a.ExpiresAt).Error
}
func ScheduleSweepTx(tx *gorm.DB, t tenancy.Tenant, now time.Time) error {
	bucket := now.UTC().Truncate(30 * time.Second)
	if e := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(current_setting('role')||':exam-sweep',0))").Error; e != nil {
		return e
	}
	var n int64
	if e := tx.Table("scheduler_ticks").Where("name='exam-expiration' AND bucket=?", bucket).Count(&n).Error; e != nil {
		return e
	}
	if n > 0 {
		return nil
	}
	operation := uuid.NewSHA1(t.ID, []byte("exam-sweep:"+bucket.Format(time.RFC3339)))
	if e := jobs.EmitFor(tx, ExpirationSweep, ExpirationConsumer, t.ID, 1, operation, map[string]any{"kind": "exam-expiration"}); e != nil {
		return e
	}
	var event jobs.Event
	if e := tx.Where("operation_id=?", operation).Take(&event).Error; e != nil {
		return e
	}
	return tx.Exec("INSERT INTO scheduler_ticks(name,bucket,event_id) VALUES('exam-expiration',?,?)", bucket, event.ID).Error
}
func (s *Service) Expire(ctx context.Context, t tenancy.Tenant, id uuid.UUID) (bool, error) {
	changed := false
	e := s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		if e := academic.GateTx(tx, false); e != nil {
			return e
		}
		if e := content.GateTx(tx, true); e != nil {
			return e
		}
		a, e := attempt(tx, id)
		if e != nil {
			return e
		}
		if a.Status != "IN_PROGRESS" || s.now().Before(a.ExpiresAt) {
			return nil
		}
		v, e := load(tx, a.ExamID)
		if e != nil {
			return e
		}
		if e = s.finalizeTx(tx, v, &a, nil, uuid.Nil); e != nil {
			return e
		}
		changed = true
		return nil
	})
	return changed, e
}
func (s *Service) Sweep(ctx context.Context, t tenancy.Tenant) (int, error) {
	var ids []uuid.UUID
	if e := s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		return tx.Model(&Attempt{}).Where("status='IN_PROGRESS' AND auto_submit_eligible AND expires_at<=?", s.now()).Order("expires_at,id").Limit(50).Pluck("id", &ids).Error
	}); e != nil {
		return 0, e
	}
	n := 0
	var result error
	for _, id := range ids {
		changed, e := s.Expire(ctx, t, id)
		if changed {
			n++
		}
		result = errors.Join(result, e)
	}
	return n, result
}
func (s *Service) HandleExpiration(ctx context.Context, t tenancy.Tenant, event jobs.Event) error {
	switch event.EventType {
	case Expiration:
		var in struct {
			AttemptID       uuid.UUID `json:"attemptId"`
			DeadlineVersion int       `json:"deadlineVersion"`
		}
		if json.Unmarshal(event.Payload, &in) != nil || in.AttemptID != event.AggregateID || in.DeadlineVersion != 1 {
			return asynq.SkipRetry
		}
		_, e := s.Expire(ctx, t, in.AttemptID)
		return e
	case ExpirationSweep:
		var in struct {
			Kind string `json:"kind"`
		}
		if json.Unmarshal(event.Payload, &in) != nil || in.Kind != "exam-expiration" || event.AggregateID != t.ID {
			return asynq.SkipRetry
		}
		_, e := s.Sweep(ctx, t)
		return e
	}
	return asynq.SkipRetry
}
