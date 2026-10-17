package learning

import (
	"github.com/EStude-IUH/estude-backend/internal/modules/exams"
	"github.com/google/uuid"
	"testing"
	"time"
)

func TestEvidenceComparison(t *testing.T) {
	now := time.Now()
	student, class, subject, objective := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	makeEvidence := func(score float64) Evidence {
		return Evidence{ID: uuid.New(), StudentID: student, ClassID: class, SubjectID: subject, ObjectiveID: objective, ExamID: uuid.New(), SourceAttemptID: uuid.New(), Source: "ASSIGNED_EXAM", SnapshotOrigin: "ORIGINAL", Assistance: "NO_SYSTEM_HINTS", GradingStatus: "COMPLETE", GradingVersion: gradingVersion, ScorableCount: 2, Accuracy: &score, ObservedAt: now.Add(time.Minute), QuestionSnapshot: []Question{{Question: exams.Question{QuestionID: uuid.New(), Difficulty: "EASY"}}, {Question: exams.Question{QuestionID: uuid.New(), Difficulty: "MEDIUM"}}}}
	}
	cases := []struct {
		name       string
		mutate     func(*Evidence, *Evidence)
		equivalent bool
		want       string
	}{
		{"valid_positive_target", func(*Evidence, *Evidence) {}, true, "ACHIEVED_TARGET"},
		{"used_hints", func(_, a *Evidence) { a.Assistance = "SYSTEM_HINTS_USED" }, true, "INSUFFICIENT_EVIDENCE"},
		{"practice_is_not_exam", func(_, a *Evidence) { a.Source = "STUDY_PRACTICE" }, true, "INSUFFICIENT_EVIDENCE"},
		{"unknown_origin", func(b, _ *Evidence) { b.SnapshotOrigin = "UNKNOWN" }, true, "INSUFFICIENT_EVIDENCE"},
		{"partial_grading", func(_, a *Evidence) { a.GradingStatus = "PARTIAL" }, true, "INSUFFICIENT_EVIDENCE"},
		{"minimum_sample", func(_, a *Evidence) { a.ScorableCount = 1 }, true, "INSUFFICIENT_EVIDENCE"},
		{"missing_snapshot", func(b, _ *Evidence) { b.QuestionSnapshot = nil }, true, "INSUFFICIENT_EVIDENCE"},
		{"same_exam", func(b, a *Evidence) { a.ExamID = b.ExamID }, true, "INSUFFICIENT_EVIDENCE"},
		{"same_attempt", func(b, a *Evidence) { a.SourceAttemptID = b.SourceAttemptID }, true, "INSUFFICIENT_EVIDENCE"},
		{"different_student", func(_, a *Evidence) { a.StudentID = uuid.New() }, true, "INSUFFICIENT_EVIDENCE"},
		{"different_class", func(_, a *Evidence) { a.ClassID = uuid.New() }, true, "INSUFFICIENT_EVIDENCE"},
		{"different_subject", func(_, a *Evidence) { a.SubjectID = uuid.New() }, true, "INSUFFICIENT_EVIDENCE"},
		{"different_objective", func(_, a *Evidence) { a.ObjectiveID = uuid.New() }, true, "INSUFFICIENT_EVIDENCE"},
		{"different_rule", func(_, a *Evidence) { a.GradingVersion = "other" }, true, "INSUFFICIENT_EVIDENCE"},
		{"duplicate_question", func(b, a *Evidence) { a.QuestionSnapshot[0].QuestionID = b.QuestionSnapshot[0].QuestionID }, true, "INSUFFICIENT_EVIDENCE"},
		{"before_assignment", func(_, a *Evidence) { a.ObservedAt = now.Add(-time.Minute) }, true, "INSUFFICIENT_EVIDENCE"},
		{"needs_teacher_equivalence", func(*Evidence, *Evidence) {}, false, "INSUFFICIENT_EVIDENCE"},
		{"no_change", func(b, a *Evidence) { a.Accuracy = b.Accuracy }, true, "NO_IMPROVEMENT"},
		{"negative_change", func(_, a *Evidence) { a.Accuracy = ptr(0.) }, true, "NO_IMPROVEMENT"},
		{"below_target", func(_, a *Evidence) { a.Accuracy = ptr(70.) }, true, "IMPROVED_NOT_MET"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b, a := makeEvidence(50), makeEvidence(100)
			tc.mutate(&b, &a)
			r := compareEvidence(&b, &a, 2, ptr(80), now, tc.equivalent)
			if r.Status != tc.want {
				t.Fatalf("%+v", r)
			}
			if tc.want == "INSUFFICIENT_EVIDENCE" && len(r.Reasons) == 0 {
				t.Fatal("missing reason")
			}
		})
	}
	t.Run("missing_both_never_improves", func(t *testing.T) {
		r := compareEvidence(nil, nil, 2, nil, now, false)
		if r.Status != "INSUFFICIENT_EVIDENCE" || r.DeltaPercentagePoints != nil {
			t.Fatal(r)
		}
	})
}
func TestDateFilter(t *testing.T) {
	for _, v := range []struct {
		from, to string
		valid    bool
	}{{"2026-10-16", "2026-10-17", true}, {"2026-10-16T01:00:00Z", "2026-10-16T02:00:00Z", true}, {"bad", "", false}, {"2026-10-17", "2026-10-16", false}} {
		r, e := ParseRange(v.from, v.to)
		if (e == nil) != v.valid {
			t.Fatal(v, e)
		}
		if v.valid && !inRange(*r.From, r) {
			t.Fatal("start excluded")
		}
	}
}
