package exams

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

// fakeQueue serves keys in (ExpiresAt, ID) order the way the SQL does.
func fakeQueue(total int) ([]dueKey, func(*dueKey, int) ([]dueKey, error)) {
	base := time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC)
	keys := make([]dueKey, total)
	for i := range keys {
		keys[i] = dueKey{ExpiresAt: base.Add(time.Duration(i) * time.Second), ID: uuid.New()}
	}
	fetch := func(after *dueKey, limit int) ([]dueKey, error) {
		out := []dueKey{}
		for _, k := range keys {
			if after != nil && !k.ExpiresAt.After(after.ExpiresAt) {
				continue
			}
			if len(out) == limit {
				break
			}
			out = append(out, k)
		}
		return out, nil
	}
	return keys, fetch
}

// Attempts that can never be closed sit at the head of the queue. They must not
// stop the newer attempts behind them from being expired.
func TestSweepDueSkipsPersistentlyFailingHead(t *testing.T) {
	keys, fetch := fakeQueue(sweepBatchSize*2 + 7)
	stuck := map[uuid.UUID]bool{}
	for _, k := range keys[:sweepBatchSize+10] {
		stuck[k.ID] = true
	}
	boom := errors.New("cannot close")
	closed := 0
	n, err := sweepDue(fetch, func(id uuid.UUID) (bool, error) {
		if stuck[id] {
			return false, boom
		}
		closed++
		return true, nil
	})
	want := len(keys) - len(stuck)
	if n != want || closed != want {
		t.Fatalf("expired %d (closed %d), want %d healthy attempts", n, closed, want)
	}
	if !errors.Is(err, boom) {
		t.Fatalf("failures must still be reported, got %v", err)
	}
}

func TestSweepDueVisitsEachAttemptOnce(t *testing.T) {
	keys, fetch := fakeQueue(sweepBatchSize * 3)
	seen := map[uuid.UUID]int{}
	n, err := sweepDue(fetch, func(id uuid.UUID) (bool, error) {
		seen[id]++
		return true, nil
	})
	if err != nil || n != len(keys) {
		t.Fatalf("n=%d err=%v, want %d", n, err, len(keys))
	}
	for id, c := range seen {
		if c != 1 {
			t.Fatalf("attempt %s visited %d times", id, c)
		}
	}
}

func TestSweepDueIsBoundedPerRun(t *testing.T) {
	_, fetch := fakeQueue(sweepBatchSize*sweepMaxBatches + 100)
	visited := 0
	_, _ = sweepDue(fetch, func(uuid.UUID) (bool, error) { visited++; return true, nil })
	if visited != sweepBatchSize*sweepMaxBatches {
		t.Fatalf("visited %d, want cap %d", visited, sweepBatchSize*sweepMaxBatches)
	}
}

func TestSweepDueStopsOnFetchError(t *testing.T) {
	boom := errors.New("db down")
	n, err := sweepDue(func(*dueKey, int) ([]dueKey, error) { return nil, boom }, func(uuid.UUID) (bool, error) { return true, nil })
	if n != 0 || !errors.Is(err, boom) {
		t.Fatalf("n=%d err=%v", n, err)
	}
}
