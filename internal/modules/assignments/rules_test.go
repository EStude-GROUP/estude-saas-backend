package assignments

import (
	"encoding/json"
	"testing"
	"time"
)

func TestDeadlineBoundaries(t *testing.T) {
	due := time.Date(2026, 10, 15, 12, 0, 0, 0, time.UTC)
	open := due.Add(-time.Hour)
	cutoff := due.Add(time.Hour)
	a := Assignment{AvailableFrom: &open, DueAt: &due, CutoffAt: &cutoff, AllowLateSubmission: true}
	for _, tc := range []struct {
		at   time.Time
		want string
	}{{open.Add(-time.Microsecond), "NOT_OPEN"}, {open, "ON_TIME"}, {due, "ON_TIME"}, {due.Add(time.Microsecond), "LATE"}, {cutoff, "CLOSED"}} {
		if got := Window(a, tc.at); got != tc.want {
			t.Fatalf("%v: %s want %s", tc.at, got, tc.want)
		}
	}
	a.AllowLateSubmission = false
	if Window(a, due.Add(time.Microsecond)) != "CLOSED" {
		t.Fatal("late disabled")
	}
	a.DueAt = nil
	if Window(a, cutoff) != "CLOSED" {
		t.Fatal("cutoff without due")
	}
	a.AvailableFrom = &cutoff
	a.CutoffAt = &open
	if ValidateDeadlines(a) == nil {
		t.Fatal("inverted bounds")
	}
}
func TestSettingsAttemptsAndExplicitNull(t *testing.T) {
	one := 1
	a := Assignment{Title: "Assignment", MaxScore: 10, SubmissionType: "TEXT", AssessmentPurpose: "REGULAR", CompletionRule: "SUBMITTED", MaxAttempts: &one}
	if e := settings(&a, Input{MaxAttempts: json.RawMessage("null"), PassingScore: json.RawMessage("null")}); e != nil || a.MaxAttempts != nil {
		t.Fatal("unlimited attempts rejected", e)
	}
	r := Recipient{LastAttemptNumber: 1}
	if attemptsAllowed(a, r) {
		t.Fatal("resubmit default bypass")
	}
	a.AllowResubmit = true
	if !attemptsAllowed(a, r) {
		t.Fatal("unlimited resubmit rejected")
	}
	a.CompletionRule = "PASSED"
	if settings(&a, Input{}) == nil {
		t.Fatal("passing threshold missing")
	}
}
