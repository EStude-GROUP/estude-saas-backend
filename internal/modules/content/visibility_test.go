package content

import (
	"encoding/json"
	"testing"
	"time"
)

func TestVisibilityAndWindowBoundaries(t *testing.T) {
	now := time.Date(2026, 10, 15, 12, 0, 0, 0, time.UTC)
	before := now.Add(-time.Second)
	after := now.Add(time.Second)
	for _, tc := range []struct {
		name    string
		s       State
		visible bool
	}{{"draft", State{Status: "DRAFT"}, false}, {"published", State{Status: "PUBLISHED"}, true}, {"inclusive start", State{Status: "PUBLISHED", AvailableFrom: &now}, true}, {"exclusive end", State{Status: "PUBLISHED", AvailableUntil: &now}, false}, {"future", State{Status: "PUBLISHED", AvailableFrom: &after}, false}, {"expired", State{Status: "PUBLISHED", AvailableUntil: &before}, false}, {"deleted", State{Status: "PUBLISHED", DeletedAt: &before}, false}, {"archived", State{Status: "ARCHIVED"}, false}} {
		t.Run(tc.name, func(t *testing.T) {
			if Visible(tc.s, now) != tc.visible {
				t.Fatal(tc.name)
			}
		})
	}
	s := State{AvailableFrom: &before, AvailableUntil: &after}
	if e := window(&s, Input{AvailableFrom: json.RawMessage("null")}); e != nil || s.AvailableFrom != nil || s.AvailableUntil == nil {
		t.Fatal("null must clear only supplied boundary")
	}
	if e := window(&s, Input{AvailableUntil: json.RawMessage(`"bad"`)}); e == nil {
		t.Fatal("accepted invalid time")
	}
}
func TestEverPublishedMarker(t *testing.T) {
	s := State{Status: "DRAFT"}
	if e := lifecycle(&s, Input{Status: "PUBLISHED"}); e != nil {
		t.Fatal(e)
	}
	first := *s.PublishedAt
	if e := lifecycle(&s, Input{Status: "DRAFT"}); e != nil {
		t.Fatal(e)
	}
	if deletable(s) == nil || !s.PublishedAt.Equal(first) {
		t.Fatal("publication history lost")
	}
	if e := lifecycle(&s, Input{Status: "PUBLISHED"}); e != nil || !s.PublishedAt.Equal(first) {
		t.Fatal("republish changed history")
	}
}
