package studycoach

import (
	"encoding/json"
	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
	"github.com/google/uuid"
	"testing"
	"time"
)

func validBundle() Bundle {
	r := []Reference{{PageNumber: 1, ChunkIndex: 0, Excerpt: "The derivative of x is one."}}
	b := Bundle{Topics: []Topic{{StableKey: "calculus", Title: "Calculus", Description: "Derivative basics", SourceReferences: r}}, Concepts: []Concept{{StableKey: "derivative", TopicStableKey: "calculus", Title: "Derivative", Explanation: "The derivative of x is one.", Importance: "CORE", SourceReferences: r}}, Relations: []Relation{}, Flashcards: []Card{{ConceptStableKey: "derivative", Front: "The derivative of x?", Back: "One", Difficulty: "EASY", SourceReferences: r}}, Questions: []Question{{Type: "SINGLE_CHOICE", Stem: "What is the derivative of x?", Options: []string{"one", "zero"}, CorrectOptionIndexes: []int{0}, Explanation: "The source gives this rule.", Difficulty: "EASY", ConceptStableKeys: []string{"derivative"}, SourceReferences: r}}}
	b.KnowledgeMap.Title = "Calculus"
	b.KnowledgeMap.Summary = "The derivative of x is one."
	return b
}
func TestAtomicBundleValidation(t *testing.T) {
	chunks := []ai.Chunk{{Index: 0, Page: 1, Text: "The derivative of x is one. This is a rule."}}
	check := func(b Bundle) error { raw, _ := json.Marshal(b); _, e := validateBundle(raw, chunks); return e }
	if e := check(validBundle()); e != nil {
		t.Fatal(e)
	}
	for _, mutate := range []func(*Bundle){func(b *Bundle) { b.Topics[0].ParentTopicStableKey = &b.Topics[0].StableKey }, func(b *Bundle) { b.Concepts[0].TopicStableKey = "missing" }, func(b *Bundle) { b.Flashcards[0].SourceReferences[0].Excerpt = "Fabricated source reference" }, func(b *Bundle) { b.Questions[0].CorrectOptionIndexes = []int{5} }, func(b *Bundle) { b.Questions[0].Options = []string{"same", "same"} }, func(b *Bundle) { b.Questions[0].Type = "TRUE_FALSE" }, func(b *Bundle) {
		b.Relations = []Relation{{FromConceptStableKey: "derivative", ToConceptStableKey: "derivative", Type: "PREREQUISITE", SourceReferences: []Reference{}}}
	}, func(b *Bundle) { b.Flashcards[0].SourceReferences[0].PageNumber = 2 }} {
		b := validBundle()
		mutate(&b)
		if check(b) == nil {
			t.Fatal("invalid bundle accepted")
		}
	}
	raw, _ := json.Marshal(validBundle())
	var data map[string]any
	_ = json.Unmarshal(raw, &data)
	delete(data, "relations")
	raw, _ = json.Marshal(data)
	if _, e := validateBundle(raw, chunks); e == nil {
		t.Fatal("required field omission accepted")
	}
}
func TestReviewAndMasteryPolicy(t *testing.T) {
	now := time.Now().UTC()
	s := Schedule{EaseFactor: 2.5}
	s = nextSchedule(s, 3, now)
	if s.IntervalDays != 1 || s.Repetitions != 1 {
		t.Fatal(s)
	}
	s = nextSchedule(s, 3, now)
	if s.IntervalDays != 6 {
		t.Fatal(s)
	}
	s = nextSchedule(s, 4, now)
	if s.IntervalDays != 16 || s.EaseFactor != 2.6 {
		t.Fatal(s)
	}
	s = nextSchedule(s, 1, now)
	if s.Repetitions != 0 || s.Lapses != 1 || s.IntervalDays != 1 {
		t.Fatal(s)
	}
	if state, _, _ := masteryState(2, 0); state != "NEW" {
		t.Fatal("insufficient evidence")
	}
	if state, difficulty, _ := masteryState(4, 0); state != "PROFICIENT" || difficulty != "MEDIUM" {
		t.Fatal(state, difficulty)
	}
	if state, _, _ := masteryState(0, 4); state != "NEEDS_SUPPORT" {
		t.Fatal(state)
	}
}
func TestQuizScoringAndPublicRedaction(t *testing.T) {
	q := QuizQuestion{Question: Question{Type: "FILL_BLANK", Stem: "Derivative is ___", Options: []string{"one", "1"}, CorrectOptionIndexes: []int{0, 1}}, ID: uuid.New(), ConceptIDs: []uuid.UUID{uuid.New()}}
	if normalizeAnswer("  ĐẠO   HÀM!!! ") != "dao ham" {
		t.Fatal("Vietnamese answer normalization")
	}
	answer := " ONE "
	if !isCorrect(q, Answer{TextAnswer: &answer}) {
		t.Fatal("fill blank normalization")
	}
	public, _ := json.Marshal(publicQuestion(q, 0))
	var view map[string]any
	_ = json.Unmarshal(public, &view)
	if len(view["options"].([]any)) != 0 {
		t.Fatal("fill blank keys exposed")
	}
	if _, ok := view["correctOptionIndexes"]; ok {
		t.Fatal("answer key exposed")
	}
	q.Type = "MULTIPLE_CHOICE"
	q.CorrectOptionIndexes = []int{0, 1}
	if !isCorrect(q, Answer{SelectedOptionIndexes: []int{1, 0}}) || isCorrect(q, Answer{SelectedOptionIndexes: []int{0}}) {
		t.Fatal("choice set grading")
	}
}
