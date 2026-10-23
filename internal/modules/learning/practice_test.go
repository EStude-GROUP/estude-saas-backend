package learning

import (
	"testing"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/exams"
	"github.com/google/uuid"
)

func choice(objective uuid.UUID, fault string) Question {
	return Question{
		Question:    exams.Question{QuestionID: uuid.New(), Type: "SINGLE_CHOICE", CorrectOptionIDs: []string{"a"}, FaultPolicy: fault, Points: 1},
		ObjectiveID: objective,
	}
}

func answerWith(q Question, option string) exams.Answer {
	return exams.Answer{QuestionID: q.QuestionID, SelectedOptionIDs: []string{option}}
}

func TestWrongQuestionsKeepsOnlyRealMistakes(t *testing.T) {
	objective := uuid.New()
	right, wrong, unanswered := choice(objective, ""), choice(objective, ""), choice(objective, "")
	excluded, credited := choice(objective, "EXCLUDE"), choice(objective, "FULL_CREDIT")
	essay := choice(objective, "")
	essay.Type = "ESSAY"
	answers := []exams.Answer{
		answerWith(right, "a"), answerWith(wrong, "b"),
		answerWith(excluded, "b"), answerWith(credited, "b"), answerWith(essay, "b"),
	}
	got := wrongQuestions([]Question{right, wrong, unanswered, excluded, credited, essay}, answers)
	if len(got) != 2 || got[0].QuestionID != wrong.QuestionID || got[1].QuestionID != unanswered.QuestionID {
		t.Fatalf("want only the wrong and unanswered questions, got %d: %+v", len(got), got)
	}
}

func TestWrongQuestionsEmptyWhenEveryMistakeWasTheExamsFault(t *testing.T) {
	objective := uuid.New()
	excluded, credited := choice(objective, "EXCLUDE"), choice(objective, "FULL_CREDIT")
	got := wrongQuestions([]Question{excluded, credited}, nil)
	if got == nil || len(got) != 0 {
		t.Fatalf("want a non-nil empty slice, got %#v", got)
	}
}

// A group whose questions are all excluded has no accuracy; the view used to
// dereference a nil pointer and fail the whole request.
func TestFeedbackForSkipsGroupsWithoutGradableQuestions(t *testing.T) {
	faulty, normal := uuid.New(), uuid.New()
	onlyExcluded := choice(faulty, "EXCLUDE")
	scored := choice(normal, "")
	submitted := time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC)
	attempt := PracticeAttempt{
		SubmittedAt:      &submitted,
		QuestionSnapshot: []Question{onlyExcluded, scored},
		Answers:          []exams.Answer{answerWith(scored, "a")},
	}
	var feedback []map[string]any
	func() {
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("feedbackFor panicked: %v", r)
			}
		}()
		feedback = feedbackFor(attempt)
	}()
	if len(feedback) != 1 || feedback[0]["objectiveId"] != normal {
		t.Fatalf("want feedback only for the gradable objective, got %+v", feedback)
	}
	if feedback[0]["accuracy"] != 100. {
		t.Fatalf("accuracy = %v, want 100", feedback[0]["accuracy"])
	}
}

func TestFeedbackForUnsubmittedAttemptIsEmpty(t *testing.T) {
	if got := feedbackFor(PracticeAttempt{}); len(got) != 0 {
		t.Fatalf("want no feedback before submission, got %+v", got)
	}
}
