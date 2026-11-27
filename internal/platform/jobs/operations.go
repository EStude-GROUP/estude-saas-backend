package jobs

import (
	"context"
	"errors"
	"fmt"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"strings"
	"time"
)

// Reconcile never automatically replays archived work. Missing Redis state is
// recovered only while there is no inbox acknowledgement for the expected consumer.
func (d *Dispatcher) Reconcile(ctx context.Context) (int, error) {
	if d.Inspector == nil {
		return 0, errors.New("queue inspector required")
	}
	var tenants []tenancy.Tenant
	if err := d.DB.WithContext(ctx).Where("status='ACTIVE'").Find(&tenants).Error; err != nil {
		return 0, err
	}
	count := 0
	var failures error
	for _, t := range tenants {
		if t.SchemaName != tenancy.Schema(t.ID) {
			failures = errors.Join(failures, tenancy.ErrUnavailable)
			continue
		}
		schema := `"` + t.SchemaName + `"`
		err := d.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if err := tx.Exec(`SELECT set_config('lock_timeout','2000',true)`).Error; err != nil {
				return err
			}
			if err := tx.Exec(`SELECT pg_advisory_xact_lock_shared(hashtextextended(?,0))`, "estude:tenant-id:"+t.ID.String()).Error; err != nil {
				return err
			}
			if err := tenancy.CheckSchema(tx, "tenant", t.SchemaName); err != nil {
				return err
			}
			var events []Event
			if err := tx.Raw(`SELECT o.* FROM ` + schema + `.outbox_events o WHERE published_at<now()-interval '60 seconds' AND dead_letter_at IS NULL AND NOT EXISTS(SELECT 1 FROM ` + schema + `.consumed_events i WHERE i.event_id=o.id AND i.consumer=o.consumer) ORDER BY published_at LIMIT 50 FOR UPDATE OF o SKIP LOCKED`).Scan(&events).Error; err != nil {
				return err
			}
			for _, e := range events {
				info, err := d.Inspector.GetTaskInfo(Queue(e), TaskID(t.ID, e.ID))
				missing := errors.Is(err, asynq.ErrTaskNotFound) || errors.Is(err, asynq.ErrQueueNotFound)
				if err != nil && !missing {
					return err
				}
				if !missing && info.State == asynq.TaskStateArchived {
					if err := tx.Exec(`UPDATE `+schema+`.outbox_events SET dead_letter_at=now(),last_error_code='QUEUE_ARCHIVED' WHERE id=?`, e.ID).Error; err != nil {
						return err
					}
					continue
				}
				if !missing && info.State == asynq.TaskStateCompleted {
					if err := d.Inspector.DeleteTask(Queue(e), TaskID(t.ID, e.ID)); err != nil {
						return err
					}
					missing = true
				}
				if missing {
					if err := tx.Exec(`UPDATE `+schema+`.outbox_events SET published_at=NULL,available_at=now(),last_error_code='RECONCILED' WHERE id=?`, e.ID).Error; err != nil {
						return err
					}
					count++
				}
			}
			return nil
		})
		if err != nil {
			failures = errors.Join(failures, err)
		}
	}
	return count, failures
}
func Replay(ctx context.Context, store *tenancy.Store, t tenancy.Tenant, inspector Inspector, id uuid.UUID, operator, reason string) error {
	if id == uuid.Nil || strings.TrimSpace(operator) == "" || len(strings.TrimSpace(reason)) < 10 || len(reason) > 500 {
		return errors.New("operator and replay reason (10-500 characters) required")
	}
	return store.Within(ctx, t, func(tx *gorm.DB) error {
		var event Event
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", id).Take(&event).Error; err != nil {
			return err
		}
		var n int64
		if err := tx.Table("consumed_events").Where("consumer=? AND event_id=?", event.Consumer, id).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return errors.New("already acknowledged: inbox replay cannot repeat effects")
		}
		info, err := inspector.GetTaskInfo(Queue(event), TaskID(t.ID, id))
		if err != nil && !errors.Is(err, asynq.ErrTaskNotFound) && !errors.Is(err, asynq.ErrQueueNotFound) {
			return err
		}
		if err == nil {
			if info.State == asynq.TaskStateActive || info.State == asynq.TaskStatePending {
				return errors.New("task is already active or pending")
			}
			if err := inspector.DeleteTask(Queue(event), TaskID(t.ID, id)); err != nil {
				return err
			}
		}
		if err := tx.Exec(`UPDATE outbox_events SET published_at=NULL,dead_letter_at=NULL,available_at=now(),last_error_code=NULL WHERE id=?`, id).Error; err != nil {
			return err
		}
		return tx.Exec(`INSERT INTO job_operation_audits(id,event_id,action,operator,reason) VALUES(?,?,'REPLAY',?,?)`, uuid.New(), id, operator, reason).Error
	})
}

// Multiple scheduler processes race on this key; the event and tick commit together.
func Tick(tx *gorm.DB, name string, bucket time.Time) error {
	eventType, payload, consumer := "platform.maintenance.v1", `{"kind":"maintenance"}`, "maintenance.v1"
	switch name {
	case "maintenance":
	case "question-trash":
		eventType, payload, consumer = "platform.question-trash.v1", `{"kind":"question-trash"}`, "question-trash.v1"
	default:
		return errors.New("unknown scheduled operation")
	}
	key := name + ":" + bucket.UTC().Format(time.RFC3339)
	if err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtextextended(current_user||?,0))`, key).Error; err != nil {
		return err
	}
	var n int64
	if err := tx.Table("scheduler_ticks").Where("name=? AND bucket=?", name, bucket).Count(&n).Error; err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	e := Event{ID: uuid.New(), EventType: eventType, AggregateID: uuid.New(), Payload: []byte(payload), PayloadVersion: 1, OperationID: uuid.New(), Consumer: consumer, OccurredAt: time.Now()}
	if err := tx.Create(&e).Error; err != nil {
		return err
	}
	return tx.Exec(`INSERT INTO scheduler_ticks(name,bucket,event_id) VALUES(?,?,?)`, name, bucket, e.ID).Error
}
func Retain(tx *gorm.DB) error {
	statements := []string{
		`DELETE FROM scheduler_ticks WHERE (name,bucket) IN (SELECT name,bucket FROM scheduler_ticks WHERE bucket<now()-interval '30 days' LIMIT 500)`,
		`WITH eligible AS (SELECT o.id FROM outbox_events o WHERE o.occurred_at<now()-interval '30 days' AND o.published_at IS NOT NULL AND o.dead_letter_at IS NULL AND EXISTS(SELECT 1 FROM consumed_events i WHERE i.event_id=o.id AND i.consumer=o.consumer) AND NOT EXISTS(SELECT 1 FROM scheduler_ticks s WHERE s.event_id=o.id) AND NOT EXISTS(SELECT 1 FROM job_operation_audits a WHERE a.event_id=o.id) LIMIT 500), gone AS (DELETE FROM consumed_events WHERE event_id IN(SELECT id FROM eligible) RETURNING event_id) DELETE FROM outbox_events WHERE id IN(SELECT id FROM eligible) AND id IN(SELECT event_id FROM gone)`,
		`DELETE FROM retired_refresh_tokens WHERE token_hash IN(SELECT token_hash FROM retired_refresh_tokens WHERE expires_at<now()-interval '1 day' LIMIT 500)`,
	}
	for _, sql := range statements {
		if err := tx.Exec(sql).Error; err != nil {
			return fmt.Errorf("retention: %w", err)
		}
	}
	return nil
}
