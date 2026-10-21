package onlinesessions

import (
	"testing"
	"time"
)

func TestMeetingURLs(t *testing.T) {
	for _, v := range []struct {
		p, u  string
		valid bool
	}{
		{"MEET", "https://meet.google.com/abc-defg-hij", true}, {"ZOOM", "https://school.zoom.us/j/123456?pwd=test", true},
		{"ZOOM", "https://zoom.us/j/123456", true}, {"MEET", "https://meet.google.com.evil.test/abc", false},
		{"ZOOM", "https://evilzoom.us/j/123", false}, {"ZOOM", "https://zoom.us.evil.test/j/123", false},
		{"MEET", "https://user:pass@meet.google.com/abc", false}, {"MEET", "http://meet.google.com/abc", false},
		{"MEET", "https://meet.google.com:8443/abc", false}, {"MEET", "javascript:alert(1)", false}, {"ZOOM", "https://zoom.us/", false},
	} {
		if ValidateURL(v.p, v.u) != v.valid {
			t.Errorf("unexpected validation %s", v.u)
		}
	}
}
func TestJoinBoundaries(t *testing.T) {
	start := time.Date(2026, 10, 21, 17, 0, 0, 0, time.UTC)
	row := Session{Status: "SCHEDULED", StartsAt: start, EndsAt: start.Add(time.Hour)}
	for _, v := range []struct {
		at   time.Time
		want bool
	}{{start.Add(-15*time.Minute - time.Nanosecond), false}, {start.Add(-15 * time.Minute), true}, {start, true}, {row.EndsAt.Add(-time.Nanosecond), true}, {row.EndsAt, false}} {
		if Joinable(row, v.at) != v.want {
			t.Fatal(v)
		}
	}
	row.Status = "CANCELLED"
	if Joinable(row, start) {
		t.Fatal("cancelled meeting joinable")
	}
	row.Status = "DRAFT"
	if Joinable(row, start) {
		t.Fatal("draft joinable")
	}
	row.Status = "SCHEDULED"
	if State(row, row.EndsAt) != "ENDED" || State(row, start) != "LIVE" || State(row, start.Add(-time.Second)) != "UPCOMING" {
		t.Fatal("bad computed state")
	}
}
