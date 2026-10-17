package ailearning

import (
	"encoding/json"
	"github.com/EStude-IUH/estude-backend/internal/modules/questionbank"
	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
	"testing"
)

func TestGeneratedQuestionValidationRejectsUngroundedOrMalformedAnswers(t *testing.T) {
	chunks := []ai.Chunk{{Index: 4, Page: 2, Text: "The derivative of x is one. This is source evidence."}}
	in := GenerateInput{QuestionType: "SINGLE_CHOICE", Difficulty: "EASY", Quantity: 1, IncludeExplanation: true}
	valid := candidate{Content: "What is the derivative of x?", Type: "SINGLE_CHOICE", Difficulty: "EASY", Options: []questionbank.Option{{ID: "a", Label: "A", Text: "one"}, {ID: "b", Label: "B", Text: "zero"}}, CorrectOptionIDs: []string{"a"}, Explanation: "The source states one."}
	valid.Source.ChunkIndex = 4
	valid.Source.Excerpt = "The derivative of x is one."
	encode := func(c candidate) []byte {
		raw, _ := json.Marshal(map[string]any{"questions": []candidate{c}})
		return raw
	}
	if _, e := decodeCandidates(encode(valid), 1, in, chunks); e != nil {
		t.Fatal(e)
	}
	for _, mutation := range []func(*candidate){func(c *candidate) { c.Source.ChunkIndex = 0 }, func(c *candidate) { c.Source.Excerpt = "Fabricated content never present in source" }, func(c *candidate) { c.CorrectOptionIDs = []string{"missing"} }, func(c *candidate) { c.Options[1].Text = "one" }, func(c *candidate) { c.Explanation = "" }, func(c *candidate) { c.Type = "ESSAY" }, func(c *candidate) { c.Difficulty = "HARD" }} {
		raw := encode(valid)
		var env struct{ Questions []candidate }
		_ = json.Unmarshal(raw, &env)
		mutation(&env.Questions[0])
		if _, e := decodeCandidates(encode(env.Questions[0]), 1, in, chunks); e == nil {
			t.Fatal("invalid provider output accepted")
		}
	}
	if _, e := decodeCandidates([]byte(`{"questions":[],"extra":true}`), 1, in, chunks); e == nil {
		t.Fatal("unexpected JSON accepted")
	}
}
func TestDifficultyPolicy(t *testing.T) {
	if validateLevels(defaultLevels, true) != nil {
		t.Fatal("default levels")
	}
	if validateLevels([]Level{{Code: "EASY"}, {Code: "EASY"}, {Code: "HARD"}}, false) == nil {
		t.Fatal("duplicate levels")
	}
	if validateLevels([]Level{{Code: "EASY"}, {Code: "MEDIUM"}, {Code: "HARD"}}, true) == nil {
		t.Fatal("blank system policy")
	}
	if validateLevels([]Level{}, false) != nil {
		t.Fatal("teacher cannot reset policy")
	}
}
