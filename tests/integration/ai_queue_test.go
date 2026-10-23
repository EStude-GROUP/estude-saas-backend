package integration

import (
	"context"
	"errors"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/platform/aiqueue"
	"github.com/EStude-IUH/estude-backend/internal/platform/database"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestAIQueue(t *testing.T) {
	dsn := os.Getenv("ESTUDE_TEST_OWNER_URL")
	if dsn == "" {
		t.Skip("run scripts/test-integration.sh for isolated PostgreSQL + Redis acceptance")
	}
	u, err := url.Parse(dsn)
	if err != nil || u.Path != "/estude_saas_test" || os.Getenv("ESTUDE_INTEGRATION_ISOLATED") != "1" {
		t.Fatal("refusing mutation tests outside explicitly isolated estude_saas_test")
	}
	ctx := context.Background()
	owner, err := database.Open(dsn)
	must(t, err)
	defer database.Close(owner)
	must(t, tenancy.MigrateControl(ctx, owner))
	school := provision(t, owner, "aiq-a-"+uuid.NewString()[:8], "AI queue A")
	other := provision(t, owner, "aiq-b-"+uuid.NewString()[:8], "AI queue B")
	u.User = url.UserPassword("estude_api", "local_api_password")
	db, err := database.Open(u.String())
	must(t, err)
	defer database.Close(db)
	store := tenancy.NewStore(db)

	cfg := func(concurrency int) aiqueue.Config {
		return aiqueue.Config{Concurrency: concurrency, MaxWait: 10 * time.Second, BackgroundWait: 10 * time.Second, OwnerLimit: 3, Poll: 40 * time.Millisecond}
	}
	request := func(lane aiqueue.Lane) aiqueue.Request {
		return aiqueue.Request{Owner: uuid.New(), Kind: "TEST", Lane: lane, Hold: time.Minute}
	}
	statusOf := func(t *testing.T, tenant tenancy.Tenant, who uuid.UUID) string {
		t.Helper()
		var status string
		must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
			return tx.Raw(`SELECT status FROM ai_queue_tickets WHERE owner_id=? ORDER BY created_at DESC LIMIT 1`, who).Scan(&status).Error
		}))
		return status
	}
	// waitFor blocks until the owner has a WAITING ticket, so tests control arrival order.
	waitFor := func(t *testing.T, tenant tenancy.Tenant, who uuid.UUID) {
		t.Helper()
		for i := 0; i < 200; i++ {
			if statusOf(t, tenant, who) == "WAITING" {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("ticket never started waiting")
	}

	t.Run("never_exceeds_concurrency_and_serves_first_come_first_served", func(t *testing.T) {
		q := aiqueue.New(store, cfg(2))
		first, err := q.Acquire(ctx, school, request(aiqueue.Interactive))
		must(t, err)
		second, err := q.Acquire(ctx, school, request(aiqueue.Interactive))
		must(t, err)
		var mu sync.Mutex
		var order []uuid.UUID
		running, peak := 2, 2
		var wg sync.WaitGroup
		arrivals := make([]uuid.UUID, 5)
		for i := range arrivals {
			r := request(aiqueue.Interactive)
			arrivals[i] = r.Owner
			wg.Add(1)
			go func() {
				defer wg.Done()
				lease, err := q.Acquire(ctx, school, r)
				if err != nil {
					t.Error("waiter failed:", err)
					return
				}
				mu.Lock()
				order = append(order, r.Owner)
				running++
				peak = max(peak, running)
				mu.Unlock()
				time.Sleep(120 * time.Millisecond)
				mu.Lock()
				running--
				mu.Unlock()
				lease.Release()
			}()
			waitFor(t, school, r.Owner) // arrive strictly in order
		}
		time.Sleep(150 * time.Millisecond)
		mu.Lock()
		running -= 2
		mu.Unlock()
		first.Release()
		second.Release()
		wg.Wait()
		// The grant order is read from the database. Two free slots are handed out in one round,
		// so people within the same round of 2 may be recorded in either order; nobody may be
		// overtaken by someone who arrived a whole round later.
		var granted []uuid.UUID
		must(t, store.Within(ctx, school, func(tx *gorm.DB) error {
			return tx.Raw(`SELECT owner_id FROM ai_queue_tickets WHERE owner_id IN ? ORDER BY activated_at,id`, arrivals).Scan(&granted).Error
		}))
		if len(granted) != len(arrivals) {
			t.Fatalf("%d of %d waiters were served", len(granted), len(arrivals))
		}
		position := map[uuid.UUID]int{}
		for i, who := range granted {
			position[who] = i
		}
		for arrived, who := range arrivals {
			if displacement := position[who] - arrived; displacement >= 2 || displacement <= -2 {
				t.Fatalf("arrival %d was served in position %d: %v", arrived, position[who], granted)
			}
		}
		if len(order) != len(arrivals) {
			t.Fatalf("only %d waiters ran", len(order))
		}
		if peak > 2 {
			t.Fatalf("%d operations ran at once, limit is 2", peak)
		}
	})

	t.Run("timeout_reports_position_and_a_retry_keeps_its_place", func(t *testing.T) {
		q := aiqueue.New(store, cfg(1))
		holder, err := q.Acquire(ctx, school, request(aiqueue.Interactive))
		must(t, err)
		impatient := aiqueue.New(store, aiqueue.Config{Concurrency: 1, MaxWait: 250 * time.Millisecond, BackgroundWait: time.Second, OwnerLimit: 3, Poll: 40 * time.Millisecond})
		early := request(aiqueue.Interactive)
		_, err = impatient.Acquire(ctx, school, early)
		var busy *aiqueue.BusyError
		if !errors.As(err, &busy) || busy.Position != 1 || busy.OwnerLimit || busy.Estimate <= 0 || busy.RetryAfter() < 5*time.Second {
			t.Fatalf("want a busy error at position 1, got %#v (%v)", busy, err)
		}
		if got := statusOf(t, school, early.Owner); got != "ABANDONED" {
			t.Fatalf("timed-out ticket is %s, want ABANDONED", got)
		}
		// A later arrival queues first; the earlier one comes back and must not lose its turn.
		late := request(aiqueue.Interactive)
		served := make(chan uuid.UUID, 2)
		var wg sync.WaitGroup
		run := func(r aiqueue.Request) {
			defer wg.Done()
			lease, err := q.Acquire(ctx, school, r)
			if err != nil {
				t.Error(err)
				return
			}
			served <- r.Owner
			time.Sleep(60 * time.Millisecond)
			lease.Release()
		}
		wg.Add(1)
		go run(late)
		waitFor(t, school, late.Owner)
		wg.Add(1)
		go run(early)
		waitFor(t, school, early.Owner)
		holder.Release()
		wg.Wait()
		close(served)
		if first := <-served; first != early.Owner {
			t.Fatal("the user who had already waited was served after someone who arrived later")
		}
	})

	t.Run("a_background_job_that_waited_long_is_not_starved", func(t *testing.T) {
		q := aiqueue.New(store, cfg(1))
		holder, err := q.Acquire(ctx, school, request(aiqueue.Interactive))
		must(t, err)
		order := make(chan string, 3)
		var wg sync.WaitGroup
		run := func(name string, r aiqueue.Request) {
			defer wg.Done()
			lease, err := q.Acquire(ctx, school, r)
			if err != nil {
				t.Error(err)
				return
			}
			order <- name
			time.Sleep(50 * time.Millisecond)
			lease.Release()
		}
		background := request(aiqueue.Background)
		wg.Add(1)
		go run("background", background)
		waitFor(t, school, background.Owner)
		person := request(aiqueue.Interactive)
		wg.Add(1)
		go run("person", person)
		waitFor(t, school, person.Owner)
		// The background job has been waiting for ten minutes: it must now go first.
		must(t, store.Within(ctx, school, func(tx *gorm.DB) error {
			return tx.Exec(`UPDATE ai_queue_tickets SET seniority_at=seniority_at-interval '10 minutes', sort_key=sort_key-interval '10 minutes' WHERE owner_id=?`, background.Owner).Error
		}))
		holder.Release()
		wg.Wait()
		close(order)
		if first := <-order; first != "background" {
			t.Fatal("a background job that waited far longer was starved by newer interactive work")
		}
	})

	t.Run("fresh_interactive_request_goes_before_a_just_queued_background_job", func(t *testing.T) {
		q := aiqueue.New(store, cfg(1))
		holder, err := q.Acquire(ctx, school, request(aiqueue.Interactive))
		must(t, err)
		order := make(chan string, 2)
		var wg sync.WaitGroup
		run := func(name string, r aiqueue.Request) {
			defer wg.Done()
			lease, err := q.Acquire(ctx, school, r)
			if err != nil {
				t.Error(err)
				return
			}
			order <- name
			time.Sleep(50 * time.Millisecond)
			lease.Release()
		}
		background := request(aiqueue.Background)
		wg.Add(1)
		go run("background", background)
		waitFor(t, school, background.Owner)
		person := request(aiqueue.Interactive)
		wg.Add(1)
		go run("person", person)
		waitFor(t, school, person.Owner)
		holder.Release()
		wg.Wait()
		close(order)
		if first := <-order; first != "person" {
			t.Fatal("a person waiting at the screen should not queue behind a brand-new background job")
		}
	})

	t.Run("a_crashed_holder_frees_its_slot_when_the_lease_expires", func(t *testing.T) {
		q := aiqueue.New(store, cfg(1))
		crashed := request(aiqueue.Interactive)
		crashed.Hold = time.Second
		_, err := q.Acquire(ctx, school, crashed) // never released
		must(t, err)
		started := time.Now()
		lease, err := q.Acquire(ctx, school, request(aiqueue.Interactive))
		must(t, err)
		lease.Release()
		if waited := time.Since(started); waited < 500*time.Millisecond {
			t.Fatalf("slot was handed over after %v, before the holder's lease ended", waited)
		}
		if got := statusOf(t, school, crashed.Owner); got != "EXPIRED" {
			t.Fatalf("crashed holder's ticket is %s, want EXPIRED", got)
		}
	})

	t.Run("a_vanished_waiter_does_not_block_the_line", func(t *testing.T) {
		q := aiqueue.New(store, cfg(1))
		holder, err := q.Acquire(ctx, school, request(aiqueue.Interactive))
		must(t, err)
		ghost := uuid.New()
		must(t, store.Within(ctx, school, func(tx *gorm.DB) error {
			return tx.Exec(`INSERT INTO ai_queue_tickets(id,owner_id,kind,lane,status,seniority_at,sort_key,touched_at)
VALUES(?,?, 'TEST','INTERACTIVE','WAITING', now()-interval '1 hour', now()-interval '1 hour', now()-interval '5 minutes')`, uuid.New(), ghost).Error
		}))
		waiter := request(aiqueue.Interactive)
		got := make(chan error, 1)
		go func() {
			lease, err := q.Acquire(ctx, school, waiter)
			if err == nil {
				lease.Release()
			}
			got <- err
		}()
		waitFor(t, school, waiter.Owner)
		holder.Release()
		select {
		case err := <-got:
			must(t, err)
		case <-time.After(8 * time.Second):
			t.Fatal("an abandoned ticket kept blocking the line")
		}
		if status := statusOf(t, school, ghost); status != "ABANDONED" {
			t.Fatalf("ghost ticket is %s, want ABANDONED", status)
		}
	})

	t.Run("one_user_cannot_flood_the_line", func(t *testing.T) {
		q := aiqueue.New(store, aiqueue.Config{Concurrency: 8, MaxWait: time.Second, BackgroundWait: time.Second, OwnerLimit: 2, Poll: 40 * time.Millisecond})
		r := request(aiqueue.Interactive)
		var leases []*aiqueue.Lease
		for i := 0; i < 2; i++ {
			lease, err := q.Acquire(ctx, school, r)
			must(t, err)
			leases = append(leases, lease)
		}
		_, err := q.Acquire(ctx, school, r)
		var busy *aiqueue.BusyError
		if !errors.As(err, &busy) || !busy.OwnerLimit {
			t.Fatalf("want an owner-limit busy error, got %v", err)
		}
		leases[0].Release()
		lease, err := q.Acquire(ctx, school, r)
		must(t, err)
		lease.Release()
		leases[1].Release()
	})

	t.Run("a_full_school_does_not_slow_another_school", func(t *testing.T) {
		q := aiqueue.New(store, cfg(1))
		holder, err := q.Acquire(ctx, school, request(aiqueue.Interactive))
		must(t, err)
		defer holder.Release()
		started := time.Now()
		lease, err := q.Acquire(ctx, other, request(aiqueue.Interactive))
		must(t, err)
		lease.Release()
		if time.Since(started) > 2*time.Second {
			t.Fatal("another school waited behind a full school")
		}
	})

	t.Run("a_job_that_already_holds_a_slot_does_not_queue_behind_itself", func(t *testing.T) {
		q := aiqueue.New(store, cfg(1))
		holder, err := q.Acquire(ctx, school, request(aiqueue.Interactive))
		must(t, err)
		defer holder.Release()
		lease, err := q.Acquire(aiqueue.WithHeld(ctx), school, request(aiqueue.Interactive))
		must(t, err)
		lease.Release()
	})

	t.Run("a_cancelled_request_leaves_the_line", func(t *testing.T) {
		q := aiqueue.New(store, cfg(1))
		holder, err := q.Acquire(ctx, school, request(aiqueue.Interactive))
		must(t, err)
		defer holder.Release()
		r := request(aiqueue.Interactive)
		cancelled, cancel := context.WithCancel(ctx)
		done := make(chan error, 1)
		go func() { _, err := q.Acquire(cancelled, school, r); done <- err }()
		waitFor(t, school, r.Owner)
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatalf("want context.Canceled, got %v", err)
		}
		if got := statusOf(t, school, r.Owner); got != "ABANDONED" {
			t.Fatalf("cancelled ticket is %s, want ABANDONED", got)
		}
	})
}
