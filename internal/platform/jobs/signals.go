package jobs

import (
	"context"
	"log/slog"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

const (
	outboxDirtyKey = "estude:outbox:dirty"
	outboxDueKey   = "estude:outbox:due"
)

// Signals tells the dispatcher which tenants have outbox work, so an idle
// dispatcher does not open a transaction in every tenant schema every second.
//
// Redis holds hints only. PostgreSQL stays the source of truth and the
// dispatcher still sweeps every tenant periodically, so a lost hint (Redis
// restart, failed SADD, a write path that forgot MarkOutbox) delays an event
// until the next sweep; it never drops one.
//
//   - estude:outbox:dirty (SET): tenants that committed a new or rescheduled
//     event. Writers add to it after commit; the dispatcher drains it.
//   - estude:outbox:due (ZSET, score = Unix ms): the earliest available_at of
//     each tenant's pending events. Only the dispatcher writes it, so future
//     events (exam expiry, reminders, retry backoff) still fire on time.
type Signals struct{ Redis *redis.Client }

// Notify marks a tenant as having committed outbox work. It is meant for
// tenancy.Store.OutboxCommitted and never fails the caller.
func (s *Signals) Notify(ctx context.Context, tenant uuid.UUID) {
	if s == nil || s.Redis == nil || tenant == uuid.Nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 300*time.Millisecond)
	defer cancel()
	if err := s.Redis.SAdd(ctx, outboxDirtyKey, tenant.String()).Err(); err != nil {
		slog.Warn("outbox signal failed; event waits for the next full sweep")
	}
}

// take atomically drains the dirty set and returns it together with tenants
// whose earliest pending event is due at or before now.
func (s *Signals) take(ctx context.Context, now time.Time) ([]uuid.UUID, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	var dirty *redis.StringSliceCmd
	var due *redis.StringSliceCmd
	if _, err := s.Redis.TxPipelined(ctx, func(p redis.Pipeliner) error {
		dirty = p.SMembers(ctx, outboxDirtyKey)
		p.Del(ctx, outboxDirtyKey)
		due = p.ZRangeByScore(ctx, outboxDueKey, &redis.ZRangeBy{Min: "-inf", Max: strconv.FormatInt(now.UnixMilli(), 10)})
		return nil
	}); err != nil {
		return nil, err
	}
	seen := map[uuid.UUID]bool{}
	ids := []uuid.UUID{}
	for _, raw := range append(dirty.Val(), due.Val()...) {
		id, err := uuid.Parse(raw)
		if err != nil || id == uuid.Nil || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	return ids, nil
}

// schedule records when the tenant next has due work; nil clears it.
func (s *Signals) schedule(ctx context.Context, tenant uuid.UUID, next *time.Time) {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	var err error
	if next == nil {
		err = s.Redis.ZRem(ctx, outboxDueKey, tenant.String()).Err()
	} else {
		err = s.Redis.ZAdd(ctx, outboxDueKey, redis.Z{Score: float64(next.UnixMilli()), Member: tenant.String()}).Err()
	}
	if err != nil {
		slog.Warn("outbox schedule update failed; the next full sweep restores it")
	}
}
