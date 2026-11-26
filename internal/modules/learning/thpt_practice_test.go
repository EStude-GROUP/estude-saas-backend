package learning

import (
	"strings"
	"testing"

	"github.com/EStude-IUH/estude-backend/internal/modules/exams"
	"github.com/EStude-IUH/estude-backend/internal/modules/questionbank"
	"github.com/google/uuid"
)

func thptQuestions() (Question, Question) {
	opts := []questionbank.Option{{ID: "a", Label: "a", Text: "Mệnh đề a"}, {ID: "b", Label: "b", Text: "Mệnh đề b"}, {ID: "c", Label: "c", Text: "Mệnh đề c"}, {ID: "d", Label: "d", Text: "Mệnh đề d"}}
	set := Question{Question: exams.Question{QuestionID: uuid.New(), Type: "TRUE_FALSE_SET", Points: 1, Content: "Xét tính đúng sai", Options: opts, CorrectOptionIDs: []string{"a", "c"}}}
	short := Question{Question: exams.Question{QuestionID: uuid.New(), Type: "SHORT_ANSWER", Points: 0.5, Content: "Tính x", CorrectOptionIDs: []string{"-2,5"}}}
	return set, short
}

func TestWrongThptQuestionsEnterMistakePractice(t *testing.T) {
	set, short := thptQuestions()
	good := []exams.Answer{
		{QuestionID: set.QuestionID, SelectedOptionIDs: []string{"a", "c"}, FalseOptionIDs: []string{"b", "d"}},
		{QuestionID: short.QuestionID, SelectedOptionIDs: []string{}, EssayText: "-2.50"},
	}
	if got := wrongQuestions([]Question{set, short}, good); len(got) != 0 {
		t.Fatalf("fully right answers were treated as mistakes: %d", len(got))
	}
	partial := []exams.Answer{
		{QuestionID: set.QuestionID, SelectedOptionIDs: []string{"a"}, FalseOptionIDs: []string{"b", "c"}}, // c judged wrong
		{QuestionID: short.QuestionID, SelectedOptionIDs: []string{}, EssayText: "2,5"},
	}
	got := wrongQuestions([]Question{set, short}, partial)
	if len(got) != 2 {
		t.Fatalf("mistakes %d, want both questions", len(got))
	}
	if blank := wrongQuestions([]Question{set, short}, nil); len(blank) != 2 {
		t.Fatalf("unanswered questions must be practised too, got %d", len(blank))
	}
}

func TestPracticeAnswersForThptQuestionsAreValidatedAndScored(t *testing.T) {
	set, short := thptQuestions()
	qs := []Question{set, short}
	ok := []exams.Answer{
		{QuestionID: set.QuestionID, SelectedOptionIDs: []string{"a", "c"}, FalseOptionIDs: []string{"b", "d"}},
		{QuestionID: short.QuestionID, SelectedOptionIDs: []string{}, EssayText: " −2,5 "},
	}
	if err := validateAnswers(qs, ok); err != nil {
		t.Fatal(err)
	}
	if n, right, score, _, _ := summarize(qs, ok); n != 2 || right != 2 || score == nil || *score != 100 {
		t.Fatalf("summary n=%d right=%d score=%v", n, right, score)
	}
	for name, bad := range map[string]exams.Answer{
		"statement twice":       {QuestionID: set.QuestionID, SelectedOptionIDs: []string{"a"}, FalseOptionIDs: []string{"a"}},
		"unknown statement":     {QuestionID: set.QuestionID, SelectedOptionIDs: []string{"z"}},
		"short answer w/ pick":  {QuestionID: short.QuestionID, SelectedOptionIDs: []string{"x"}},
		"essay text on a set":   {QuestionID: set.QuestionID, SelectedOptionIDs: []string{}, EssayText: "hi"},
		"overlong short answer": {QuestionID: short.QuestionID, SelectedOptionIDs: []string{}, EssayText: strings.Repeat("1", 21)},
	} {
		if validateAnswers(qs, []exams.Answer{bad}) == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestStudyPromptsDescribeThptAnswersInWords(t *testing.T) {
	set, short := thptQuestions()
	answers := []exams.Answer{
		{QuestionID: set.QuestionID, SelectedOptionIDs: []string{"a"}, FalseOptionIDs: []string{"b"}},
		{QuestionID: short.QuestionID, SelectedOptionIDs: []string{}, EssayText: "7"},
	}
	key := strings.Join(correctAnswerLines(set), "|")
	if !strings.Contains(key, "a) Mệnh đề a → Đúng") || !strings.Contains(key, "b) Mệnh đề b → Sai") || !strings.Contains(key, "c) Mệnh đề c → Đúng") {
		t.Fatalf("key %q", key)
	}
	given := strings.Join(studentAnswerLines(set, answers), "|")
	if !strings.Contains(given, "a) Mệnh đề a → Đúng") || !strings.Contains(given, "b) Mệnh đề b → Sai") || !strings.Contains(given, "c) Mệnh đề c → Bỏ trống") {
		t.Fatalf("given %q", given)
	}
	if got := studentAnswerLines(short, answers); len(got) != 1 || got[0] != "7" {
		t.Fatalf("short answer given %v", got)
	}
	if got := correctAnswerLines(short); len(got) != 1 || got[0] != "-2,5" {
		t.Fatalf("short answer key %v", got)
	}
	if got := answerText(short, nil); got != "Chưa trả lời" {
		t.Fatalf("unanswered text %q", got)
	}
}
