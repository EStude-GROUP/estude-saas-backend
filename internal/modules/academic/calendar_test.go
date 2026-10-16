package academic

import (
	"testing"
	"time"
)

func TestVietnamCalendarBoundaries(t *testing.T) {
	a, e := Date("2026-10-15", false)
	if e != nil || a.Format(time.RFC3339) != "2026-10-14T17:00:00Z" {
		t.Fatalf("start %s %v", a, e)
	}
	b, e := Date("2026-10-15", true)
	if e != nil || b.Format(time.RFC3339) != "2026-10-15T17:00:00Z" {
		t.Fatalf("end %s %v", b, e)
	}
	instant, e := Date("2026-10-15T03:12:34+07:00", true)
	if e != nil || instant.Format(time.RFC3339) != "2026-10-14T20:12:34Z" {
		t.Fatalf("instant must not add a day: %s %v", instant, e)
	}
	for _, s := range []string{"2026-02-29", "2026-13-01", "2026-10-15T00:00:00", "", "2026-02-30"} {
		if _, e = Date(s, false); e == nil {
			t.Fatalf("accepted %q", s)
		}
	}
	if _, e = Date("2028-02-29", true); e != nil {
		t.Fatal(e)
	}
}
func TestTHPTGradeConfiguration(t *testing.T) {
	for _, g := range []GradeComponent{{Code: "TX", Name: "Thường xuyên", RequiredColumns: 2, Weight: 1}, {Code: "GK", Name: "Giữa kỳ", RequiredColumns: 1, Weight: 2}, {Code: "CK", Name: "Cuối kỳ", RequiredColumns: 1, Weight: 3}} {
		if e := validateGrade(g); e != nil {
			t.Fatal(e)
		}
		g.TeacherCanConfigureCalculation = true
		if validateGrade(g) == nil {
			t.Fatal("teacher calculation override accepted")
		}
	}
	for _, g := range []GradeComponent{{Code: "TX", Name: "TX", RequiredColumns: 1, Weight: 1}, {Code: "GK", Name: "GK", RequiredColumns: 1, Weight: 40}, {Code: "OTHER", Name: "Other", RequiredColumns: 1, Weight: 1}} {
		if validateGrade(g) == nil {
			t.Fatal("invalid THPT component accepted")
		}
	}
}
