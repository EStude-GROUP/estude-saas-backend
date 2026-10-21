package onlinesessions

import (
	"strings"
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

func TestPasscodeValidationAndAuditPrivacy(t *testing.T) {
	for _, value := range []string{"", "00123Ab#", strings.Repeat("a", 128)} {
		if !validPasscode(value) {
			t.Fatal("valid passcode rejected")
		}
	}
	for _, value := range []string{strings.Repeat("a", 129), "bad\npass", "bad\x00pass"} {
		if validPasscode(value) {
			t.Fatal("invalid passcode accepted")
		}
	}
	secret := "007Class#A"
	details, e := jsonDetails(Session{MeetingPasscode: secret, MeetingURL: "https://zoom.us/j/123?pwd=private-token"}, nil)
	if e != nil || strings.Contains(string(details), secret) || strings.Contains(string(details), "private-token") {
		t.Fatal("room credentials leaked into audit")
	}
}
