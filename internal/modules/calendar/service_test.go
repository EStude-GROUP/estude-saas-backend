package calendar

import (
	"testing"
	"time"
)

func TestVietnamDateRange(t *testing.T) {
	for _, pair := range [][2]string{{"2026-02-30", "2026-03-01"}, {"2026-03-02", "2026-03-01"}, {"2026-01-01", "2026-03-04"}, {"26-01-01", "2026-01-01"}} {
		if _, _, e := Range(pair[0], pair[1]); e == nil {
			t.Fatal(pair)
		}
	}
	a, b, e := Range("2026-10-16", "2026-10-16")
	if e != nil || a.Format(time.RFC3339) != "2026-10-15T17:00:00Z" || b.Format(time.RFC3339) != "2026-10-16T17:00:00Z" {
		t.Fatal(a, b, e)
	}
	if _, _, e = Range("2026-01-01", "2026-03-03"); e != nil {
		t.Fatal(e)
	}
}
