package exams

import (
	"math"
	"testing"

	"github.com/EStude-IUH/estude-backend/internal/modules/questionbank"
	"github.com/google/uuid"
)

func tfSet() Question {
	opts := []questionbank.Option{{ID: "a", Label: "a", Text: "A"}, {ID: "b", Label: "b", Text: "B"}, {ID: "c", Label: "c", Text: "C"}, {ID: "d", Label: "d", Text: "D"}}
	return Question{QuestionID: uuid.New(), Type: "TRUE_FALSE_SET", Points: 1, Options: opts, CorrectOptionIDs: []string{"a", "c"}}
}

func TestTrueFalseSetUsesTheOfficialPartialCreditScale(t *testing.T) {
	q := tfSet()
	cases := []struct {
		name         string
		yes, no      []string
		want         float64
		validateFail bool
	}{
		{"all four right", []string{"a", "c"}, []string{"b", "d"}, 1, false},
		{"three right", []string{"a", "c"}, []string{"b"}, 0.5, false},
		{"two right", []string{"a"}, []string{"b"}, 0.25, false},
		{"one right", []string{"a"}, nil, 0.1, false},
		{"all wrong", []string{"b", "d"}, []string{"a", "c"}, 0, false},
		{"unanswered earns nothing", nil, nil, 0, false},
		{"unknown statement", []string{"z"}, nil, 0, true},
		{"statement judged twice", []string{"a"}, []string{"a"}, 0, true},
	}
	for _, c := range cases {
		a := Answer{QuestionID: q.QuestionID, SelectedOptionIDs: append([]string{}, c.yes...), FalseOptionIDs: c.no}
		if a.SelectedOptionIDs == nil {
			a.SelectedOptionIDs = []string{}
		}
		err := validateAnswer(&a, q)
		if (err != nil) != c.validateFail {
			t.Fatalf("%s: validate err=%v", c.name, err)
		}
		if c.validateFail {
			continue
		}
		if got := QuestionScore(q, a); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("%s: score %v want %v", c.name, got, c.want)
		}
	}
}

func TestShortAnswerAcceptsEquivalentNumbers(t *testing.T) {
	q := Question{QuestionID: uuid.New(), Type: "SHORT_ANSWER", Points: 0.5, CorrectOptionIDs: []string{"-2,5"}}
	for text, want := range map[string]float64{"-2,5": 0.5, " −2.50 ": 0.5, "-2.5": 0.5, "2,5": 0, "": 0, "abc": 0} {
		a := Answer{QuestionID: q.QuestionID, SelectedOptionIDs: []string{}, EssayText: text}
		if err := validateAnswer(&a, q); err != nil {
			t.Fatalf("%q: %v", text, err)
		}
		if got := QuestionScore(q, a); got != want {
			t.Errorf("%q: %v want %v", text, got, want)
		}
	}
	long := Answer{QuestionID: q.QuestionID, SelectedOptionIDs: []string{}, EssayText: "123456789012345678901"}
	if validateAnswer(&long, q) == nil {
		t.Error("overlong short answer accepted")
	}
	picked := Answer{QuestionID: q.QuestionID, SelectedOptionIDs: []string{"x"}}
	if validateAnswer(&picked, q) == nil {
		t.Error("short answer must not carry options")
	}
}

func TestScoreQuestionsMixesThptParts(t *testing.T) {
	mc := Question{QuestionID: uuid.New(), Type: "SINGLE_CHOICE", Points: 0.25, Options: []questionbank.Option{{ID: "a", Text: "x"}, {ID: "b", Text: "y"}}, CorrectOptionIDs: []string{"a"}}
	set, short := tfSet(), Question{QuestionID: uuid.New(), Type: "SHORT_ANSWER", Points: 0.5, CorrectOptionIDs: []string{"3"}}
	answers := []Answer{
		{QuestionID: mc.QuestionID, SelectedOptionIDs: []string{"a"}},
		{QuestionID: set.QuestionID, SelectedOptionIDs: []string{"a", "c"}, FalseOptionIDs: []string{"b"}}, // 3 right = 0.5
		{QuestionID: short.QuestionID, SelectedOptionIDs: []string{}, EssayText: "3"},
	}
	score, correct, pending, err := scoreQuestions([]Question{mc, set, short}, answers, nil)
	if err != nil || pending {
		t.Fatalf("err=%v pending=%v", err, pending)
	}
	// earned 0.25+0.5+0.5 of 2.0 total, normalised to 10 points by gradebook.
	if correct != 2 {
		t.Errorf("fully correct count %d want 2 (partial set does not count)", correct)
	}
	if score <= 0 {
		t.Errorf("score %v", score)
	}
}
