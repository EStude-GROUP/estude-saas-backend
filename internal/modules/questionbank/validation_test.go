package questionbank

import (
	"encoding/json"
	"github.com/google/uuid"
	"testing"
)

func TestDefinitionValidation(t *testing.T) {
	base := Question{SubjectID: uuid.New(), Content: "Câu hỏi", Type: "SINGLE_CHOICE", Difficulty: "MEDIUM", DefaultPoints: 1, Options: []Option{{ID: "a", Text: "Đáp án A"}, {ID: "b", Text: "Đáp án B"}}, CorrectOptionIDs: []string{"a"}}
	if e := Validate(base); e != nil {
		t.Fatal(e)
	}
	for _, kind := range []string{"SINGLE_CHOICE", "MULTIPLE_CHOICE", "TRUE_FALSE", "ESSAY"} {
		q := base
		q.Type = kind
		if kind == "ESSAY" {
			q.CorrectOptionIDs = []string{}
		}
		if e := Validate(q); e != nil {
			t.Fatalf("%s: %v", kind, e)
		}
	}
	for name, change := range map[string]func(*Question){"blank": func(q *Question) { q.Content = " " }, "duplicate option": func(q *Question) { q.Options = []Option{{ID: "a", Text: "A"}, {ID: "a", Text: "B"}} }, "duplicate answer": func(q *Question) { q.Type = "MULTIPLE_CHOICE"; q.CorrectOptionIDs = []string{"a", "a"} }, "foreign answer": func(q *Question) { q.CorrectOptionIDs = []string{"c"} }, "two single answers": func(q *Question) { q.CorrectOptionIDs = []string{"a", "b"} }, "fill blank": func(q *Question) { q.Type = "FILL_BLANK" }, "negative points": func(q *Question) { q.DefaultPoints = -1 }, "empty answer": func(q *Question) { q.CorrectOptionIDs = []string{} }, "bad difficulty": func(q *Question) { q.Difficulty = "INVALID" }} {
		t.Run(name, func(t *testing.T) {
			q := base
			change(&q)
			if Validate(q) == nil {
				t.Fatal("invalid definition accepted")
			}
		})
	}
}
func TestPatchNullableAndEssayTransition(t *testing.T) {
	id := uuid.New()
	q := Question{FolderID: &id, TopicID: &id, SubjectID: uuid.New(), Content: "Câu hỏi", Type: "ESSAY", Difficulty: "HARD", DefaultPoints: 1, CorrectOptionIDs: []string{"stale"}}
	if e := apply(&q, Input{FolderID: json.RawMessage("null")}); e != nil {
		t.Fatal(e)
	}
	if q.FolderID != nil || q.TopicID == nil || len(q.CorrectOptionIDs) != 0 {
		t.Fatal("patch lost presence semantics or retained objective answer")
	}
	if _, e := nullableID(json.RawMessage(`"not-a-uuid"`), nil); e == nil {
		t.Fatal("invalid ID")
	}
	if keyword("Đạo hàm") != "dao ham" {
		t.Fatal("Vietnamese search")
	}
}
