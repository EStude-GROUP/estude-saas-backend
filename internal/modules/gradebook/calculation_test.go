package gradebook

import (
	"github.com/google/uuid"
	"testing"
	"time"
)

func TestOfficialPolicyCalculations(t *testing.T) {
	for _, v := range []struct{ columns, count int }{{0, 2}, {1, 1}, {5, 5}, {20, 20}} {
		if n := RegularCount(Policy{RegularColumns: v.columns}); n != v.count {
			t.Fatal(v, n)
		}
	}
	if n := NormalizePolicy(Policy{IgnoredAnnualPeriods: 105}); n.IgnoredAnnualPeriods != 0 || n.RegularColumns != 2 {
		t.Fatal("annual periods must not affect the policy", n)
	}
	p := Policy{AssessmentMode: "NUMERIC"}
	zero := Marks{Regular: []any{0.0, 0.0}, Midterm: 0.0, Final: 0.0}
	if o := Semester(p, &zero); !o.Complete || o.Average == nil || *o.Average != 0 {
		t.Fatal(o)
	}
	zero.Final = nil
	if Semester(p, &zero).Complete {
		t.Fatal("null treated as zero")
	}
	invalid := Marks{Regular: []any{7.125, 0.0}, Midterm: 0.0, Final: 0.0}
	if ValidateMarks(p, invalid) == nil {
		t.Fatal("unrounded official input")
	}
	c := Policy{AssessmentMode: "COMMENT"}
	marks := Marks{Regular: []any{"PASS", "PASS"}, Midterm: "PASS", Final: "FAIL"}
	if o := Semester(c, &marks); !o.Complete || *o.Assessment != "FAIL" {
		t.Fatal(o)
	}
	marks.Final = map[string]any{"forged": true}
	if ValidateMarks(c, marks) == nil {
		t.Fatal("invalid assessment")
	}
	x, y := 6.0, 9.0
	a := Annual("NUMERIC", Outcome{Average: &x, Complete: true}, Outcome{Average: &y, Complete: true})
	if a.Average == nil || *a.Average != 8 {
		t.Fatal(a)
	}
	pass := "PASS"
	if !Annual("COMMENT", Outcome{}, Outcome{Assessment: &pass, Complete: true}).Complete {
		t.Fatal("HK2 comment rule")
	}
	if Annual("NUMERIC", Outcome{}, Outcome{Average: &y, Complete: true}).Complete {
		t.Fatal("missing HK1")
	}
}
func TestOfficialProjectionUsesPublishedSnapshotAndSingleRounding(t *testing.T) {
	b := Book{Record: Record{ID: uuid.New()}, Policy: Policy{AssessmentMode: "NUMERIC"}}
	item := Item{Record: Record{ID: uuid.New()}, GradebookID: &b.ID, MaxScore: 10}
	student := uuid.New()
	ev := "GRADED"
	now := time.Now()
	score, draft := 7.2499, 9.0
	g := Grade{GradeItemID: item.ID, StudentID: student, RawScore: &draft, PublishedRawScore: &score, PublishedEvaluationStatus: &ev, PublishedAt: &now, MaxScoreSnapshot: 10, PublicationStatus: "DRAFT"}
	mapping := []Mapping{{GradebookID: b.ID, GradeItemID: item.ID, SlotKey: "TX1"}}
	if v := project(b, []Item{item}, mapping, []Grade{g}, student).Regular[0]; v != 7.2 {
		t.Fatal("double rounding or draft leak", v)
	}
	score = 7.125
	if v := project(b, []Item{item}, mapping, []Grade{g}, student).Regular[0]; v != 7.1 {
		t.Fatal(v)
	}
	g.MaxScoreSnapshot = 20
	if v := project(b, []Item{item}, mapping, []Grade{g}, student).Regular[0]; v != nil {
		t.Fatal("mismatched max snapshot", v)
	}
}
func TestLearningLevelMinimumSixAndSingleSubjectAdjustment(t *testing.T) {
	rows := []Outcome{}
	for range 6 {
		v := 8.0
		rows = append(rows, Outcome{Complete: true, Average: &v})
	}
	if LearningLevel(rows).Level != "TOT" {
		t.Fatal(rows)
	}
	weak := 2.0
	rows = append(rows, Outcome{Complete: true, Average: &weak})
	if v := LearningLevel(rows); v.Level != "DAT" || !v.Adjusted {
		t.Fatal(v)
	}
	if v := LearningLevel(rows[:5]); v.Level != "CHUA_DAT" || v.Adjusted {
		t.Fatal("invented sixth subject", v)
	}
	rows[0].Complete = false
	if LearningLevel(rows).Level != "INCOMPLETE" {
		t.Fatal("missing grade")
	}
}

func TestConfiguredAcademicWeightsAndColumns(t *testing.T) {
	p := Policy{AssessmentMode: "NUMERIC", RegularColumns: 3, RegularWeight: 2, MidtermWeight: 3, FinalWeight: 4}
	m := Marks{Regular: []any{8.0, 0.0, 10.0}, Midterm: 6.0, Final: 9.0}
	if o := Semester(p, &m); !o.Complete || o.Average == nil || *o.Average != 6.9 {
		t.Fatal(o)
	}
	p.RegularColumns = 20
	if len(Slots(p)) != 22 || Slots(p)[19] != "TX20" {
		t.Fatal(Slots(p))
	}
	if ValidateMarks(p, m) == nil {
		t.Fatal("accepted wrong number of columns")
	}
	p.RegularColumns = 1
	p.RegularWeight = 0.5
	p.MidtermWeight = 1.5
	p.FinalWeight = 2.5
	m = Marks{Regular: []any{1.0}, Midterm: 2.0, Final: 3.0}
	if o := Semester(p, &m); o.Average == nil || *o.Average != 2.4 {
		t.Fatal(o)
	}
}
