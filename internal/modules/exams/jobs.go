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

const (
	sweepBatchSize  = 50
	sweepMaxBatches = 20
)

type dueKey struct {
	ExpiresAt time.Time
	ID        uuid.UUID
}

// sweepDue pages through due attempts with a keyset cursor so attempts that
// keep failing to close cannot occupy the head of the queue and starve newer
// ones. fetch returns up to limit keys ordered after the cursor.
func sweepDue(fetch func(after *dueKey, limit int) ([]dueKey, error), expire func(uuid.UUID) (bool, error)) (int, error) {
	n := 0
	var result error
	var cursor *dueKey
	for batch := 0; batch < sweepMaxBatches; batch++ {
		due, e := fetch(cursor, sweepBatchSize)
		if e != nil {
			return n, errors.Join(result, e)
		}
		for _, k := range due {
			changed, e := expire(k.ID)
			if changed {
				n++
			}
			result = errors.Join(result, e)
		}
		if len(due) < sweepBatchSize {
			break
		}
		cursor = &due[len(due)-1]
	}
	return n, result
}
func (s *Service) Sweep(ctx context.Context, t tenancy.Tenant) (int, error) {
	now := s.now()
	return sweepDue(func(after *dueKey, limit int) ([]dueKey, error) {
		var due []dueKey
		e := s.Store.Within(ctx, t, func(tx *gorm.DB) error {
			q := tx.Model(&Attempt{}).Select("expires_at", "id").Where("status='IN_PROGRESS' AND auto_submit_eligible AND expires_at<=?", now)
			if after != nil {
				q = q.Where("(expires_at,id)>(?,?)", after.ExpiresAt, after.ID)
			}
			return q.Order("expires_at,id").Limit(limit).Find(&due).Error
		})
		return due, e
	}, func(id uuid.UUID) (bool, error) { return s.Expire(ctx, t, id) })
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
