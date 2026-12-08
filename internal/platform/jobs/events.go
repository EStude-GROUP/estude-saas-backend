package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/platform/telemetry"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"gorm.io/gorm"
)

const TaskType = "estude:event:v1"

type Event struct {
	ID             uuid.UUID
	EventType      string
	AggregateID    uuid.UUID
	Payload        json.RawMessage `gorm:"type:jsonb"`
	OccurredAt     time.Time
	Consumer       string    `gorm:"default:notifications.v1"`
	PayloadVersion int       `gorm:"default:1"`
	OperationID    uuid.UUID `gorm:"default:gen_random_uuid()"`
}

func (Event) TableName() string { return "outbox_events" }

type Reference struct {
	TenantID    uuid.UUID `json:"tenantId"`
	EventID     uuid.UUID `json:"eventId"`
	Version     int       `json:"version,omitempty"`
	OperationID uuid.UUID `json:"operationId,omitempty"`
}

func Emit(tx *gorm.DB, eventType string, aggregateID uuid.UUID, payload any) error {
	return EmitFor(tx, eventType, "notifications.v1", aggregateID, 1, uuid.New(), payload)
}
func EmitFor(tx *gorm.DB, eventType, consumer string, aggregateID uuid.UUID, version int, operation uuid.UUID, payload any) error {
	if eventType == "" || consumer == "" || aggregateID == uuid.Nil || version < 1 || operation == uuid.Nil {
		return errors.New("invalid event metadata")
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if len(data) > 64<<10 {
		return errors.New("event payload exceeds 64 KiB")
	}
	if err := tx.Create(&Event{ID: uuid.New(), EventType: eventType, AggregateID: aggregateID, Payload: data, OccurredAt: time.Now().UTC(), Consumer: consumer, PayloadVersion: version, OperationID: operation}).Error; err != nil {
		return err
	}
	tenancy.MarkOutbox(tx)
	return nil
}

type Enqueuer interface {
	EnqueueContext(context.Context, *asynq.Task, ...asynq.Option) (*asynq.TaskInfo, error)
}
type Inspector interface {
	GetTaskInfo(string, string) (*asynq.TaskInfo, error)
	DeleteTask(string, string) error
	RunTask(string, string) error
}
type Dispatcher struct {
	DB        *gorm.DB
	Client    Enqueuer
	Inspector Inspector
	// Signals is optional. With it, Signaled only visits tenants that have new
	// or due work; without it, Signaled scans every tenant like Once.
	Signals *Signals
}

func Queue(e Event) string {
	if e.Consumer == "exams.expiration.v1" {
		return "critical"
	}
	return "events"
}
func TaskTimeout(e Event) time.Duration {
	if e.Consumer == "assessment.question-generation.v1" {
		return 4 * time.Minute
	}
	if e.Consumer == "study-coach.v1" {
		// Allow PDF extraction and publication around the two-minute AI call.
		return 3 * time.Minute
	}
	if e.Consumer == "assessment.class-analysis.v1" {
		return 120 * time.Second
	}
	return 30 * time.Second
}
func TaskID(tenant, event uuid.UUID) string { return tenant.String() + ":" + event.String() }

// Once is a full sweep: it visits every active tenant and refreshes the queue
// gauges. The dispatcher runs it periodically even when Signals is set, so it
// also rebuilds the due schedule after Redis loses it.
func (d *Dispatcher) Once(ctx context.Context) (int, error) {
	var tenants []tenancy.Tenant
	if err := d.DB.WithContext(ctx).Where("status='ACTIVE'").Order("id").Find(&tenants).Error; err != nil {
		return 0, err
	}
	return d.dispatch(ctx, tenants, true)
}

// Signaled visits only tenants that committed outbox work or have an event
// coming due. It falls back to a full sweep without Signals or when Redis
// cannot be read, which is how the dispatcher behaved before Signals existed.
func (d *Dispatcher) Signaled(ctx context.Context) (int, error) {
	if d.Signals == nil || d.Signals.Redis == nil {
		return d.Once(ctx)
	}
	ids, err := d.Signals.take(ctx, time.Now())
	if err != nil {
		slog.Warn("outbox signals unavailable; falling back to a full sweep")
		return d.Once(ctx)
	}
	if len(ids) == 0 {
		return 0, nil
	}
	var tenants []tenancy.Tenant
	if err := d.DB.WithContext(ctx).Where("id IN ? AND status='ACTIVE'", ids).Order("id").Find(&tenants).Error; err != nil {
		// The drained hints are lost here; the next full sweep picks them up.
		return 0, err
	}
	active := map[uuid.UUID]bool{}
	for _, t := range tenants {
		active[t.ID] = true
	}
	for _, id := range ids {
		if !active[id] {
			// Suspended or removed tenants must not be revisited every tick.
			d.Signals.schedule(ctx, id, nil)
		}
	}
	return d.dispatch(ctx, tenants, false)
}

func (d *Dispatcher) dispatch(ctx context.Context, tenants []tenancy.Tenant, gauges bool) (int, error) {
	count := 0
	pending, dead := int64(0), int64(0)
	var failures error
	for _, tenant := range tenants {
		if tenant.SchemaName != tenancy.Schema(tenant.ID) {
			failures = errors.Join(failures, tenancy.ErrUnavailable)
			continue
		}
		table := `"` + tenant.SchemaName + `".outbox_events`
		if gauges {
			var stats struct{ Pending, Dead int64 }
			if err := d.DB.WithContext(ctx).Raw(`SELECT count(*) FILTER(WHERE published_at IS NULL AND dead_letter_at IS NULL) AS pending,count(*) FILTER(WHERE dead_letter_at IS NOT NULL) AS dead FROM ` + table).Scan(&stats).Error; err == nil {
				pending += stats.Pending
				dead += stats.Dead
			}
		}
		tenantFailed := false
		for i := 0; i < 50; i++ {
			found, published := false, false
			err := d.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
				if err := tx.Exec(`SELECT set_config('lock_timeout','2000',true)`).Error; err != nil {
					return err
				}
				if err := tx.Exec(`SELECT pg_advisory_xact_lock_shared(hashtextextended(?,0))`, "estude:tenant-id:"+tenant.ID.String()).Error; err != nil {
					return err
				}
				var active int64
				if err := tx.Model(&tenancy.Tenant{}).Where("id=? AND status='ACTIVE'", tenant.ID).Count(&active).Error; err != nil {
					return err
				}
				if active == 0 {
					return nil
				}
				if err := tenancy.CheckSchema(tx, "tenant", tenant.SchemaName); err != nil {
					return err
				}
				var events []Event
				if err := tx.Raw(`SELECT * FROM ` + table + ` WHERE published_at IS NULL AND dead_letter_at IS NULL AND available_at<=now() ORDER BY occurred_at,id LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&events).Error; err != nil {
					return err
				}
				if len(events) == 0 {
					return nil
				}
				found = true
				e := events[0]
				data, _ := json.Marshal(Reference{TenantID: tenant.ID, EventID: e.ID, Version: 1, OperationID: e.OperationID})
				enqueueCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
				defer cancel()
				_, err := d.Client.EnqueueContext(enqueueCtx, asynq.NewTask(TaskType, data), asynq.TaskID(TaskID(tenant.ID, e.ID)), asynq.Queue(Queue(e)), asynq.MaxRetry(12), asynq.Timeout(TaskTimeout(e)), asynq.Retention(24*time.Hour))
				if err != nil && !errors.Is(err, asynq.ErrTaskIDConflict) && !errors.Is(err, asynq.ErrDuplicateTask) {
					return tx.Exec(`UPDATE `+table+` SET attempts=attempts+1,available_at=now()+interval '5 seconds'*least(60,attempts+1),last_error_code='QUEUE_UNAVAILABLE' WHERE id=?`, e.ID).Error
				}
				published = true
				return tx.Exec(`UPDATE `+table+` SET published_at=now(),attempts=attempts+1,last_error_code=NULL WHERE id=?`, e.ID).Error
			})
			if err != nil {
				failures = errors.Join(failures, err)
				tenantFailed = true
				break
			}
			if published {
				telemetry.Events.WithLabelValues("enqueue", "success").Inc()
				count++
			}
			if !found {
				break
			}
		}
		if d.Signals != nil && d.Signals.Redis != nil {
			d.Signals.schedule(ctx, tenant.ID, d.nextDue(ctx, table, tenantFailed))
		}
	}
	if gauges {
		telemetry.Pending.Set(float64(pending))
		telemetry.Dead.Set(float64(dead))
	}
	return count, failures
}

// nextDue returns when the tenant next has pending work. More than one batch
// of due events yields a time in the past, so the next tick continues them.
func (d *Dispatcher) nextDue(ctx context.Context, table string, failed bool) *time.Time {
	retry := time.Now().Add(5 * time.Second)
	if failed {
		return &retry
	}
	var row struct{ Next *time.Time }
	if err := d.DB.WithContext(ctx).Raw(`SELECT min(available_at) AS next FROM ` + table + ` WHERE published_at IS NULL AND dead_letter_at IS NULL`).Scan(&row).Error; err != nil {
		return &retry
	}
	return row.Next
}

type Handler func(context.Context, *gorm.DB, Event) error
type ExternalHandler func(context.Context, tenancy.Tenant, Event) error
type Consumer struct {
	Store            *tenancy.Store
	Name             string
	Handlers         map[string]Handler
	ExternalHandlers map[string]ExternalHandler
}

func (c *Consumer) ProcessTask(ctx context.Context, task *asynq.Task) (result error) {
	defer func() {
		outcome := "success"
		if result != nil {
			outcome = "failure"
		}
		telemetry.Events.WithLabelValues("consume", outcome).Inc()
	}()
	var ref Reference
	if task.Type() != TaskType || len(task.Payload()) > 1024 || json.Unmarshal(task.Payload(), &ref) != nil || ref.TenantID == uuid.Nil || ref.EventID == uuid.Nil || ref.Version < 0 || ref.Version > 1 {
		return fmt.Errorf("invalid reference: %w", asynq.SkipRetry)
	}
	tenant, err := c.Store.ByID(ctx, ref.TenantID)
	if err != nil {
		return err
	}
	var external ExternalHandler
	var externalEvent Event
	err = c.Store.Within(ctx, tenant, func(tx *gorm.DB) error {
		var event Event
		if err := tx.Where("id=?", ref.EventID).Take(&event).Error; err != nil {
			return err
		}
		if event.PayloadVersion != 1 || (ref.Version == 1 && ref.OperationID != event.OperationID) {
			return fmt.Errorf("unsupported metadata: %w", asynq.SkipRetry)
		}
		name := c.Name
		if name == "" {
			name = event.Consumer
		}
		if name != event.Consumer {
			return fmt.Errorf("consumer mismatch: %w", asynq.SkipRetry)
		}
		var n int64
		if err := tx.Table("consumed_events").Where("consumer=? AND event_id=?", name, event.ID).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return nil
		}
		if handler := c.ExternalHandlers[event.EventType]; handler != nil {
			external = handler
			externalEvent = event
			return nil
		}
		handler := c.Handlers[event.EventType]
		if handler == nil {
			return fmt.Errorf("unsupported event: %w", asynq.SkipRetry)
		}
		insert := tx.Exec(`INSERT INTO consumed_events(consumer,event_id) VALUES(?,?) ON CONFLICT DO NOTHING`, name, event.ID)
		if insert.Error != nil {
			return insert.Error
		}
		if insert.RowsAffected == 0 {
			return nil
		}
		return handler(ctx, tx, event)
	})
	if err == nil && external != nil {
		err = external(ctx, tenant, externalEvent)
		if err == nil {
			err = c.Store.Within(ctx, tenant, func(tx *gorm.DB) error {
				return tx.Exec(`INSERT INTO consumed_events(consumer,event_id) VALUES(?,?) ON CONFLICT DO NOTHING`, externalEvent.Consumer, externalEvent.ID).Error
			})
		}
	}
	if err != nil {
		terminal := errors.Is(err, asynq.SkipRetry)
		retry, ok := asynq.GetRetryCount(ctx)
		max, retryOK := asynq.GetMaxRetry(ctx)
		terminal = terminal || (ok && retryOK && retry >= max)
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		_ = c.Store.Within(cleanup, tenant, func(tx *gorm.DB) error {
			code := "HANDLER_FAILED"
			if terminal {
				code = "DEAD_LETTER"
				return tx.Exec(`UPDATE outbox_events SET dead_letter_at=now(),last_error_code=? WHERE id=? AND NOT EXISTS(SELECT 1 FROM consumed_events i WHERE i.event_id=outbox_events.id AND i.consumer=outbox_events.consumer)`, code, ref.EventID).Error
			}
			return tx.Exec(`UPDATE outbox_events SET last_error_code=? WHERE id=? AND NOT EXISTS(SELECT 1 FROM consumed_events i WHERE i.event_id=outbox_events.id AND i.consumer=outbox_events.consumer)`, code, ref.EventID).Error
		})
	}
	return err
}
