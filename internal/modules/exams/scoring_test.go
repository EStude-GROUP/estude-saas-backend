package exams

import (
	"github.com/EStude-IUH/estude-backend/internal/modules/questionbank"
	"github.com/google/uuid"
	"math"
	"reflect"
	"testing"
	"time"
)

func TestObjectiveEssayAndFaultScoring(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	qs := []Question{{QuestionID: a, Type: "MULTIPLE_CHOICE", Points: 2, CorrectOptionIDs: []string{"a", "b"}}, {QuestionID: b, Type: "SINGLE_CHOICE", Points: 3, CorrectOptionIDs: []string{"a"}}, {QuestionID: c, Type: "ESSAY", Points: 5}}
	answers := []Answer{{QuestionID: a, SelectedOptionIDs: []string{"b", "a"}}, {QuestionID: b, SelectedOptionIDs: []string{"b"}}}
	score, correct, pending, e := scoreQuestions(qs, answers, nil)
	if e != nil || score != 2 || correct != 1 || !pending {
		t.Fatal(score, correct, pending, e)
	}
	score, _, pending, e = scoreQuestions(qs, answers, []ManualGrade{{QuestionID: c, Score: 4}})
	if e != nil || score != 6 || pending {
		t.Fatal(score, pending, e)
	}
	qs[1].FaultPolicy = "FULL_CREDIT"
	score, _, _, e = scoreQuestions(qs, answers, []ManualGrade{{QuestionID: c, Score: 4}})
	if e != nil || score != 9 {
		t.Fatal(score, e)
	}
	qs[1].FaultPolicy = "EXCLUDE"
	score, _, _, e = scoreQuestions(qs, answers, []ManualGrade{{QuestionID: c, Score: 4}})
	if e != nil || score != 8.57 {
		t.Fatal(score, e)
	}
	qs[0].FaultPolicy = "EXCLUDE"
	qs[2].FaultPolicy = "EXCLUDE"
	if _, _, _, e = scoreQuestions(qs, answers, nil); e == nil {
		t.Fatal("all excluded accepted")
	}
}
func TestAnswerValidationBoundsAndForgery(t *testing.T) {
	q := Question{Type: "SINGLE_CHOICE", Options: []questionbank.Option{{ID: "a"}, {ID: "b"}}}
	for _, a := range []Answer{{}, {SelectedOptionIDs: []string{"missing"}}, {SelectedOptionIDs: []string{"a", "a"}}, {SelectedOptionIDs: []string{"a", "b"}}} {
		if validateAnswer(&a, q) == nil {
			t.Fatal(a)
		}
	}
	a := Answer{SelectedOptionIDs: []string{"a"}, EssayText: "ignored"}
	if e := validateAnswer(&a, q); e != nil || a.EssayText != "" {
		t.Fatal(a, e)
	}
	q.Type = "ESSAY"
	a = Answer{SelectedOptionIDs: []string{}, EssayText: "Lời giải"}
	if e := validateAnswer(&a, q); e != nil {
		t.Fatal(e)
	}
}
func TestBestFinalizedNormalizedAttemptAndZero(t *testing.T) {
	now := time.Now()
	zero, seven, eight := 0.0, 7.0, 8.0
	rows := []Attempt{{Record: Record{ID: uuid.New()}, Status: "SUBMITTED", GradingStatus: "FINALIZED", Score: &zero, MaxScore: 10, SubmittedAt: &now}, {Status: "SUBMITTED", GradingStatus: "PARTIAL", Score: &eight, MaxScore: 10, SubmittedAt: &now}}
	if bestAttempt(rows) != &rows[0] {
		t.Fatal("zero discarded or partial selected")
	}
	rows = append(rows, Attempt{Status: "SUBMITTED", GradingStatus: "FINALIZED", Score: &seven, MaxScore: 8, SubmittedAt: &now})
	if bestAttempt(rows) != &rows[2] {
		t.Fatal("normalized highest not selected")
	}
}
func TestStableShuffleDoesNotMutateAndVersionRange(t *testing.T) {
	items := []string{"a", "b", "c", "d", "e"}
	original := append([]string{}, items...)
	if !reflect.DeepEqual(shuffled(items, "seed"), shuffled(items, "seed")) || !reflect.DeepEqual(items, original) {
		t.Fatal("unstable or mutating shuffle")
	}
	for i := 0; i < 100; i++ {
		v := version(uuid.New(), uuid.New(), 10)
		if v < 1 || v > 10 {
			t.Fatal(v)
		}
	}
}
func TestSettingsAndEmptyStatisticalEvidence(t *testing.T) {
	now := time.Now()
	s := Settings{StartsAt: now, EndsAt: now.Add(time.Hour), DurationMinutes: 30, AttemptsAllowed: 1, ExamVersionCount: 2}
	if e := validateSettings(&s); e != nil || !s.ShuffleAnswers || !s.ShuffleQuestions || s.AnswerReleasePolicy != "NEVER" {
		t.Fatal(s, e)
	}
	s.EndsAt = now
	if validateSettings(&s) == nil {
		t.Fatal("zero window")
	}
	if mean(nil) != nil || median(nil) != nil || correlation([][2]float64{}) != nil {
		t.Fatal("insufficient evidence converted to zero")
	}
	pairs := make([][2]float64, 10)
	for i := range pairs {
		pairs[i] = [2]float64{float64(i), float64(i)}
	}
	if n := correlation(pairs); n == nil || math.Abs(*n-1) > 0.0001 {
		t.Fatal(n)
	}
}
