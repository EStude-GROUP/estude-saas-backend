// Package aiqueue schedules AI work for one school at a time. It replaces a hard
// "two operations, otherwise HTTP 429" cap with a durable first-come queue:
// callers wait for a slot for a bounded time, keep their place when they have
// to retry, and background jobs yield to people who are waiting at the screen.
package aiqueue

import (
	"strconv"
	"time"
)

// Lane tells the scheduler whether a person is waiting on the result.
type Lane string

const (
	Interactive Lane = "INTERACTIVE"
	Background  Lane = "BACKGROUND"
)

// Valid reports whether the lane is one the scheduler knows.
func (l Lane) Valid() bool { return l == Interactive || l == Background }

// backgroundPenalty lets interactive requests that arrive within this window
// overtake a background job. It is finite, so background work cannot starve.
const backgroundPenalty = time.Minute

// seniorityTTL is how long an abandoned ticket keeps its place in line.
const seniorityTTL = 3 * time.Minute

// maxHold bounds a lease so a crashed holder cannot block a slot for long.
const maxHold = 15 * time.Minute

type Config struct {
	// Concurrency is the number of AI operations a school may run at once.
	Concurrency int
	// MaxWait is how long an interactive caller waits for a slot.
	MaxWait time.Duration
	// BackgroundWait is how long a queued job waits before it is retried later.
	BackgroundWait time.Duration
	// OwnerLimit caps tickets (waiting or running) per user, so one person cannot flood the line.
	OwnerLimit int
	// Poll is how often a waiter re-checks its place.
	Poll time.Duration
}

func DefaultConfig() Config {
	return Config{Concurrency: 2, MaxWait: 30 * time.Second, BackgroundWait: 30 * time.Second, OwnerLimit: 3, Poll: 700 * time.Millisecond}
}

// staleAfter is how long a waiter may stay silent before its ticket is dropped.
func (c Config) staleAfter() time.Duration { return max(10*time.Second, 6*c.Poll) }

// ConfigFromEnv reads AI_TENANT_CONCURRENCY, AI_QUEUE_MAX_WAIT,
// AI_QUEUE_BACKGROUND_WAIT and AI_QUEUE_OWNER_LIMIT. Invalid or out-of-range
// values fall back to the defaults instead of failing the service.
func ConfigFromEnv(getenv func(string) string) Config {
	c := DefaultConfig()
	if n, err := strconv.Atoi(getenv("AI_TENANT_CONCURRENCY")); err == nil && n >= 1 && n <= 32 {
		c.Concurrency = n
	}
	if n, err := strconv.Atoi(getenv("AI_QUEUE_OWNER_LIMIT")); err == nil && n >= 1 && n <= 50 {
		c.OwnerLimit = n
	}
	if d, err := time.ParseDuration(getenv("AI_QUEUE_MAX_WAIT")); err == nil && d >= time.Second && d <= 90*time.Second {
		c.MaxWait = d
	}
	if d, err := time.ParseDuration(getenv("AI_QUEUE_BACKGROUND_WAIT")); err == nil && d >= time.Second && d <= 90*time.Second {
		c.BackgroundWait = d
	}
	return c
}
