package jobs

import (
	"testing"
	"time"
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
