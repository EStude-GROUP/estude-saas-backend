package aiqueue

import (
	"context"
	"errors"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Queue is the per-school scheduler. All state lives in the tenant schema, so
// every API replica and worker shares one line and a restart loses nothing.
type Queue struct {
	Store  *tenancy.Store
	Config Config
}

func New(store *tenancy.Store, config Config) *Queue { return &Queue{Store: store, Config: config} }

type Request struct {
	Owner uuid.UUID
	// Kind groups work for seniority and statistics, e.g. "EXAM_STUDY".
	Kind string
	Lane Lane
	// Hold is the longest the caller may keep the slot; it must cover the
	// whole operation. A crashed holder frees the slot when it elapses.
	Hold time.Duration
}

// Lease is a held slot. Release is safe to call more than once.
type Lease struct {
	queue  *Queue
	tenant tenancy.Tenant
	id     uuid.UUID
	once   sync.Once
}

// Release returns the slot. It uses its own short deadline so a cancelled
// request still frees the slot for the next person.
func (l *Lease) Release() {
	if l == nil || l.queue == nil {
		return
	}
	l.once.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = l.queue.Store.Within(ctx, l.tenant, func(tx *gorm.DB) error {
			return tx.Exec(`UPDATE ai_queue_tickets SET status='DONE', finished_at=clock_timestamp() WHERE id=? AND status='ACTIVE'`, l.id).Error
		})
	})
}

type state struct {
	ID         uuid.UUID
	Granted    bool
	Ahead      int
	Estimate   time.Duration
	OwnerLimit bool
}

func (r Request) valid() bool {
	return r.Owner != uuid.Nil && len(r.Kind) >= 1 && len(r.Kind) <= 60 && r.Lane.Valid() && r.Hold > 0 && r.Hold <= maxHold
}

// Acquire waits for a slot. It returns a *BusyError if none became free in
// time; the caller should surface it as "try again", not as a failure.
func (q *Queue) Acquire(ctx context.Context, t tenancy.Tenant, r Request) (*Lease, error) {
	if Held(ctx) {
		return &Lease{}, nil
	}
	if !r.valid() {
		return nil, errors.New("aiqueue: invalid request")
	}
	wait := q.Config.MaxWait
	if r.Lane == Background {
		wait = q.Config.BackgroundWait
	}
	deadline := time.Now().Add(wait)
	var id uuid.UUID
	for {
		st, err := q.step(ctx, t, r, id)
		if err != nil {
			q.abandon(t, id)
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, err
		}
		id = st.ID
		if st.Granted {
			return &Lease{queue: q, tenant: t, id: id}, nil
		}
		if st.OwnerLimit {
			return nil, &BusyError{OwnerLimit: true, Estimate: st.Estimate}
		}
		poll := q.Config.Poll + time.Duration(rand.Int64N(int64(q.Config.Poll/4)+1))
		if time.Now().Add(poll).After(deadline) {
			q.abandon(t, id)
			return nil, &BusyError{Position: st.Ahead + 1, Estimate: st.Estimate}
		}
		timer := time.NewTimer(poll)
		select {
		case <-ctx.Done():
			timer.Stop()
			q.abandon(t, id)
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}

// abandon gives up a waiting ticket but keeps its seniority for a retry.
func (q *Queue) abandon(t tenancy.Tenant, id uuid.UUID) {
	if id == uuid.Nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = q.Store.Within(ctx, t, func(tx *gorm.DB) error {
		return tx.Exec(`UPDATE ai_queue_tickets SET status='ABANDONED', finished_at=now() WHERE id=? AND status='WAITING'`, id).Error
	})
}

// step runs one scheduling round under the school's queue lock: it clears dead
// tickets, creates or refreshes the caller's ticket, and starts it when due.
func (q *Queue) step(ctx context.Context, t tenancy.Tenant, r Request, id uuid.UUID) (st state, err error) {
	cfg := q.Config
	err = q.Store.Within(ctx, t, func(tx *gorm.DB) error {
		st = state{}
		if e := tx.Exec(`SELECT pg_advisory_xact_lock(hashtextextended(current_setting('role')||':ai-queue',0))`).Error; e != nil {
			return e
		}
		if e := tx.Exec(`UPDATE ai_queue_tickets SET status='EXPIRED', finished_at=now() WHERE status='ACTIVE' AND lease_until<=now()`).Error; e != nil {
			return e
		}
		if e := tx.Exec(`UPDATE ai_queue_tickets SET status='ABANDONED', finished_at=now() WHERE status='WAITING' AND touched_at<now()-make_interval(secs=>?)`, cfg.staleAfter().Seconds()).Error; e != nil {
			return e
		}
		if id != uuid.Nil {
			touched := tx.Exec(`UPDATE ai_queue_tickets SET touched_at=now() WHERE id=? AND status='WAITING'`, id)
			if touched.Error != nil {
				return touched.Error
			}
			if touched.RowsAffected == 0 {
				id = uuid.Nil // reaped while we were away: queue again, keeping seniority
			}
		}
		if id == uuid.Nil {
			if e := tx.Exec(`DELETE FROM ai_queue_tickets WHERE finished_at IS NOT NULL AND finished_at<now()-interval '1 hour'`).Error; e != nil {
				return e
			}
			var held int64
			if e := tx.Raw(`SELECT count(*) FROM ai_queue_tickets WHERE owner_id=? AND status IN('WAITING','ACTIVE')`, r.Owner).Scan(&held).Error; e != nil {
				return e
			}
			if int(held) >= cfg.OwnerLimit {
				st.OwnerLimit = true
				return nil
			}
			id = uuid.New()
			if e := tx.Exec(`
INSERT INTO ai_queue_tickets(id,owner_id,kind,lane,status,seniority_at,sort_key)
SELECT ?,?,?,?,'WAITING',s.at,s.at+CASE WHEN ?='BACKGROUND' THEN make_interval(secs=>?) ELSE interval '0' END
FROM (SELECT coalesce((SELECT seniority_at FROM ai_queue_tickets
  WHERE owner_id=? AND kind=? AND status='ABANDONED' AND finished_at>now()-make_interval(secs=>?)
  ORDER BY finished_at DESC LIMIT 1),now()) AS at) s`,
				id, r.Owner, r.Kind, string(r.Lane), string(r.Lane), backgroundPenalty.Seconds(),
				r.Owner, r.Kind, seniorityTTL.Seconds()).Error; e != nil {
				return e
			}
		}
		st.ID = id
		var active, ahead int64
		if e := tx.Raw(`SELECT count(*) FROM ai_queue_tickets WHERE status='ACTIVE' AND lease_until>now()`).Scan(&active).Error; e != nil {
			return e
		}
		if e := tx.Raw(`SELECT count(*) FROM ai_queue_tickets w, (SELECT sort_key,id FROM ai_queue_tickets WHERE id=?) me
WHERE w.status='WAITING' AND (w.sort_key,w.id)<(me.sort_key,me.id)`, id).Scan(&ahead).Error; e != nil {
			return e
		}
		st.Ahead = int(ahead)
		if canStart(int(active), int(ahead), cfg.Concurrency) {
			st.Granted = true
			return tx.Exec(`UPDATE ai_queue_tickets SET status='ACTIVE', activated_at=clock_timestamp(), lease_until=clock_timestamp()+make_interval(secs=>?) WHERE id=?`, r.Hold.Seconds(), id).Error
		}
		var seconds float64
		if e := tx.Raw(`SELECT coalesce(avg(extract(epoch FROM finished_at-activated_at)),0) FROM
(SELECT finished_at,activated_at FROM ai_queue_tickets WHERE status='DONE' AND activated_at IS NOT NULL ORDER BY finished_at DESC LIMIT 20) recent`).Scan(&seconds).Error; e != nil {
			return e
		}
		st.Estimate = estimate(st.Ahead, cfg.Concurrency, time.Duration(seconds*float64(time.Second)))
		return nil
	})
	return st, err
}
