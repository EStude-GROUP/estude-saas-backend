package aiqueue

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// BusyError means no slot was obtained in time. The caller keeps its place for
// a few minutes, so retrying after RetryAfter resumes from the same position.
type BusyError struct {
	// Position is 1 for the next caller to be served.
	Position int
	// Estimate is a rough wait based on recent operation durations.
	Estimate time.Duration
	// OwnerLimit is set when the user already has too many requests in line.
	OwnerLimit bool
}

func (e *BusyError) Error() string {
	if e.OwnerLimit {
		return "ai queue: owner limit reached"
	}
	return fmt.Sprintf("ai queue: busy, position %d", e.Position)
}

// RetryAfter suggests when to ask again: about half the estimate, within 5-60s.
func (e *BusyError) RetryAfter() time.Duration {
	return min(max(e.Estimate/2, 5*time.Second), time.Minute)
}

// IsBusy reports whether err is, or wraps, a BusyError.
func IsBusy(err error) bool {
	var b *BusyError
	return errors.As(err, &b)
}

type heldKey struct{}

// WithHeld marks ctx as already holding a slot, so nested AI calls made by the
// same job do not queue behind themselves.
func WithHeld(ctx context.Context) context.Context { return context.WithValue(ctx, heldKey{}, true) }

// Held reports whether ctx belongs to a caller that already holds a slot.
func Held(ctx context.Context) bool { v, _ := ctx.Value(heldKey{}).(bool); return v }

// canStart: a ticket may start only when the tickets ahead of it will take the
// slots that are free first, which keeps service strictly first-come.
func canStart(active, ahead, concurrency int) bool { return active+ahead < concurrency }

// estimate is the wait for a ticket with `ahead` tickets in front of it: it
// needs one "wave" of the average duration per concurrency-sized group ahead.
func estimate(ahead, concurrency int, average time.Duration) time.Duration {
	if concurrency < 1 {
		concurrency = 1
	}
	if average <= 0 {
		average = 20 * time.Second
	}
	return time.Duration(ahead/concurrency+1) * average
}
