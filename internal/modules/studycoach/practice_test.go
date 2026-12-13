package studycoach

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
	"github.com/google/uuid"
)

func TestAppendPracticePreservesOriginalContentAndRejectsDuplicates(t *testing.T) {
	base := validBundle()
	added := base.Flashcards[0]
	added.Front = "Compare the derivative of x and a constant"
	merged, err := appendPractice(base, Bundle{Flashcards: []Card{base.Flashcards[0], added}})
	if err != nil || len(merged.Flashcards) != 2 {
		t.Fatalf("%+v %v", merged, err)
	}
	before, _ := json.Marshal(base.Flashcards[0])
	after, _ := json.Marshal(merged.Flashcards[0])
	if string(before) != string(after) || merged.Concepts[0].StableKey != base.Concepts[0].StableKey {
		t.Fatal("existing content changed")
	}
	if _, err := appendPractice(base, Bundle{Questions: base.Questions}); err == nil {
		t.Fatal("duplicate-only generation must not report success")
	}
	if !similarPractice("What does the derivative of x represent?", "What does the derivative of x represent!") {
		t.Fatal("near duplicate accepted")
	}
	if similarPractice("Define the derivative of a constant", "Compare the properties of acids and bases") {
		t.Fatal("distinct content rejected")
	}
}

func TestPracticeValidationKeepsCanonicalConceptsAndSource(t *testing.T) {
	base := validBundle()
	chunks := []ai.Chunk{{Index: 0, Page: 1, Text: "The derivative of x is one."}}
	raw, _ := json.Marshal(map[string]any{"flashcards": base.Flashcards})
	got, err := validatePractice(raw, chunks, base, "FLASHCARDS")
	if err != nil || len(got.Flashcards) != 1 || len(got.Questions) != 0 {
		t.Fatalf("%+v %v", got, err)
	}
	base.Flashcards[0].ConceptStableKey = "invented"
	raw, _ = json.Marshal(map[string]any{"flashcards": base.Flashcards})
	if _, err := validatePractice(raw, chunks, validBundle(), "FLASHCARDS"); err == nil {
		t.Fatal("invented concept accepted")
	}
	if _, err := validatePractice([]byte(`{"flashcards":[]}`), chunks, validBundle(), "FLASHCARDS"); studyFailureCode(err) != "STUDY_NO_NEW_CONTENT" {
		t.Fatal(err)
	}
}

func TestEasyCardsWaitLongerAndDifficultCardsReturnSoon(t *testing.T) {
	now := time.Now().UTC()
	again := nextSchedule(Schedule{EaseFactor: 2.5}, 1, now)
	hard := nextSchedule(Schedule{EaseFactor: 2.5}, 2, now)
	good := nextSchedule(Schedule{EaseFactor: 2.5}, 3, now)
	easy := nextSchedule(Schedule{EaseFactor: 2.5}, 4, now)
	if !again.NextReviewAt.Before(hard.NextReviewAt) || !hard.NextReviewAt.Before(good.NextReviewAt) || !good.NextReviewAt.Before(easy.NextReviewAt) {
		t.Fatal("ratings must have distinct first-review intervals")
	}
}

func TestQuizPrefersUnseenThenIncorrectThenOldCorrectQuestions(t *testing.T) {
	now := time.Now().UTC()
	if compareExposure(exposure{}, exposure{Count: 1, Incorrect: true, Last: now}) >= 0 {
		t.Fatal("unseen question lost priority")
	}
	if compareExposure(exposure{Count: 1, Incorrect: true}, exposure{Count: 1}) >= 0 {
		t.Fatal("incorrect question lost priority")
	}
	if compareExposure(exposure{Count: 1, Last: now.Add(-time.Hour)}, exposure{Count: 1, Last: now}) >= 0 {
		t.Fatal("recent correct question repeated first")
	}
	id := uuid.New()
	remaining := removeAnswer([]Answer{{QuestionID: id}, {QuestionID: uuid.New()}}, id)
	if len(remaining) != 1 || remaining[0].QuestionID == id {
		t.Fatal("cleared answer still present")
	}
}

func TestFeedbackExplainsWrongAndMissingChoices(t *testing.T) {
	q := QuizQuestion{Question: Question{Type: "MULTIPLE_CHOICE", Options: []string{"First", "Second", "Third"}, CorrectOptionIndexes: []int{0, 2}}}
	feedback := quizAnswerFeedback(q, Answer{SelectedOptionIndexes: []int{0, 1}}, true)
	if !strings.Contains(feedback, "không đúng: B") || !strings.Contains(feedback, "chưa chọn phương án đúng: C") {
		t.Fatal(feedback)
	}
}
