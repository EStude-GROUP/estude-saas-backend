package jobs

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestTaskTimeoutAllowsStudyPreprocessingAndPublication(t *testing.T) {
	for consumer, want := range map[string]time.Duration{
		"study-coach.v1":                    3 * time.Minute,
		"assessment.class-analysis.v1":      2 * time.Minute,
		"assessment.question-generation.v1": 4 * time.Minute,
		"other.v1":                          30 * time.Second,
	} {
		if got := TaskTimeout(Event{Consumer: consumer}); got != want {
			t.Fatalf("%s: got %s, want %s", consumer, got, want)
		}
	}
}

func TestSignalsNotifyWithoutRedisIsANoop(t *testing.T) {
	var missing *Signals
	missing.Notify(context.Background(), uuid.New())
	(&Signals{}).Notify(context.Background(), uuid.New())
}
