package aiqueue

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
)

func env(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func TestConfigFromEnvDefaults(t *testing.T) {
	if got := ConfigFromEnv(env(nil)); got != DefaultConfig() {
		t.Fatalf("empty environment must give defaults, got %+v", got)
	}
}

func TestConfigFromEnvOverrides(t *testing.T) {
	got := ConfigFromEnv(env(map[string]string{
		"AI_TENANT_CONCURRENCY": "6", "AI_QUEUE_OWNER_LIMIT": "5",
		"AI_QUEUE_MAX_WAIT": "45s", "AI_QUEUE_BACKGROUND_WAIT": "20s",
	}))
	if got.Concurrency != 6 || got.OwnerLimit != 5 || got.MaxWait != 45*time.Second || got.BackgroundWait != 20*time.Second {
		t.Fatalf("overrides ignored: %+v", got)
	}
}

func TestConfigFromEnvRejectsUnsafeValues(t *testing.T) {
	for name, values := range map[string]map[string]string{
		"zero concurrency":     {"AI_TENANT_CONCURRENCY": "0"},
		"huge concurrency":     {"AI_TENANT_CONCURRENCY": "500"},
		"text concurrency":     {"AI_TENANT_CONCURRENCY": "many"},
		"negative owner limit": {"AI_QUEUE_OWNER_LIMIT": "-1"},
		"sub-second wait":      {"AI_QUEUE_MAX_WAIT": "10ms"},
		"wait over the HTTP":   {"AI_QUEUE_MAX_WAIT": "10m"},
		"invalid duration":     {"AI_QUEUE_BACKGROUND_WAIT": "soon"},
	} {
		if got := ConfigFromEnv(env(values)); got != DefaultConfig() {
			t.Errorf("%s: want defaults, got %+v", name, got)
		}
	}
}

func TestCanStartKeepsFirstComeFirstServed(t *testing.T) {
	for _, tc := range []struct {
		active, ahead, concurrency int
		want                       bool
	}{
		{0, 0, 2, true},  // empty school
		{1, 0, 2, true},  // one slot free, nobody ahead
		{2, 0, 2, false}, // school full
		{1, 1, 2, false}, // the one slot free belongs to the person ahead
		{0, 1, 2, true},  // two slots, one taken by the person ahead
		{0, 2, 2, false}, // both free slots belong to people ahead
		{0, 0, 1, true},
		{1, 0, 1, false},
	} {
		if got := canStart(tc.active, tc.ahead, tc.concurrency); got != tc.want {
			t.Errorf("canStart(active=%d, ahead=%d, n=%d) = %v, want %v", tc.active, tc.ahead, tc.concurrency, got, tc.want)
		}
	}
}

func TestEstimateGrowsWithTheLineAndShrinksWithConcurrency(t *testing.T) {
	avg := 10 * time.Second
	if got := estimate(0, 2, avg); got != avg {
		t.Errorf("next in line should wait one operation, got %v", got)
	}
	if got := estimate(4, 2, avg); got != 3*avg {
		t.Errorf("4 ahead with 2 slots is 3 waves, got %v", got)
	}
	if estimate(10, 4, avg) >= estimate(10, 1, avg) {
		t.Error("more concurrency must shorten the estimate")
	}
	if got := estimate(0, 0, 0); got <= 0 {
		t.Errorf("zero inputs must still give a usable estimate, got %v", got)
	}
}

func TestRetryAfterIsBoundedAndHalfTheEstimate(t *testing.T) {
	for _, tc := range []struct{ estimate, want time.Duration }{
		{time.Second, 5 * time.Second},
		{40 * time.Second, 20 * time.Second},
		{time.Hour, time.Minute},
	} {
		if got := (&BusyError{Estimate: tc.estimate}).RetryAfter(); got != tc.want {
			t.Errorf("RetryAfter(%v) = %v, want %v", tc.estimate, got, tc.want)
		}
	}
}

func TestIsBusyFindsWrappedErrors(t *testing.T) {
	busy := &BusyError{Position: 3}
	if !IsBusy(busy) || !IsBusy(fmt.Errorf("wrapped: %w", busy)) {
		t.Error("a BusyError must be recognised even when wrapped")
	}
	if IsBusy(errors.New("other")) || IsBusy(nil) {
		t.Error("only BusyError counts as busy")
	}
}

func TestHeldContextSkipsTheQueue(t *testing.T) {
	// A nil Store proves no database round trip happens for a caller that already holds a slot.
	q := &Queue{Config: DefaultConfig()}
	lease, err := q.Acquire(WithHeld(context.Background()), tenancy.Tenant{}, Request{})
	if err != nil || lease == nil {
		t.Fatalf("held context must pass straight through, got %v", err)
	}
	lease.Release() // must be a harmless no-op
	if Held(context.Background()) {
		t.Error("a plain context does not hold a slot")
	}
}

func TestInvalidRequestsAreRejectedBeforeTouchingTheDatabase(t *testing.T) {
	q := &Queue{Config: DefaultConfig()}
	good := Request{Owner: uuid.New(), Kind: "K", Lane: Interactive, Hold: time.Minute}
	for name, r := range map[string]Request{
		"no owner":     {Kind: "K", Lane: Interactive, Hold: time.Minute},
		"no kind":      {Owner: good.Owner, Lane: Interactive, Hold: time.Minute},
		"unknown lane": {Owner: good.Owner, Kind: "K", Lane: "VIP", Hold: time.Minute},
		"no hold":      {Owner: good.Owner, Kind: "K", Lane: Interactive},
		"endless hold": {Owner: good.Owner, Kind: "K", Lane: Interactive, Hold: 24 * time.Hour},
	} {
		if _, err := q.Acquire(context.Background(), tenancy.Tenant{}, r); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	if !good.valid() {
		t.Error("a well-formed request must be valid")
	}
}
