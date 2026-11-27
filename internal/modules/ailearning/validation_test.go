package ailearning

import (
	"encoding/json"
	"github.com/EStude-IUH/estude-backend/internal/modules/questionbank"
	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
	"strings"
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

func TestEssayGenerationHasNoOptionsAndStaysGroundedInTheSource(t *testing.T) {
	chunks := []ai.Chunk{{Index: 2, Page: 1, Text: "Photosynthesis converts light energy into chemical energy stored in glucose."}}
	in := GenerateInput{QuestionType: "ESSAY", Difficulty: "MEDIUM", Quantity: 1, IncludeExplanation: true}
	valid := candidate{Content: "Explain how photosynthesis stores energy and why it matters to ecosystems.", Type: "ESSAY", Difficulty: "MEDIUM", Options: []questionbank.Option{}, CorrectOptionIDs: []string{}, Explanation: "Marking guide: light to chemical energy (1 pt); glucose storage (1 pt)."}
	valid.Source.ChunkIndex = 2
	valid.Source.Excerpt = "converts light energy into chemical energy"
	encode := func(c candidate) []byte {
		raw, _ := json.Marshal(map[string]any{"questions": []candidate{c}})
		return raw
	}
	out, e := decodeCandidates(encode(valid), 1, in, chunks)
	if e != nil || len(out) != 1 || out[0].Type != "ESSAY" || len(out[0].Options) != 0 {
		t.Fatalf("a well-formed essay was rejected: %v", e)
	}
	for name, mutation := range map[string]func(*candidate){
		"options": func(c *candidate) {
			c.Options = []questionbank.Option{{ID: "a", Label: "A", Text: "x"}, {ID: "b", Label: "B", Text: "y"}}
		},
		"answer key":     func(c *candidate) { c.CorrectOptionIDs = []string{"a"} },
		"fabricated":     func(c *candidate) { c.Source.Excerpt = "Text that never appears in the source" },
		"wrong type":     func(c *candidate) { c.Type = "SINGLE_CHOICE" },
		"no marking":     func(c *candidate) { c.Explanation = "" },
		"too short":      func(c *candidate) { c.Content = "Why?" },
		"unknown source": func(c *candidate) { c.Source.ChunkIndex = 9 },
	} {
		c := valid
		c.Options = []questionbank.Option{}
		c.CorrectOptionIDs = []string{}
		mutation(&c)
		if _, e := decodeCandidates(encode(c), 1, in, chunks); e == nil {
			t.Fatalf("invalid essay accepted: %s", name)
		}
	}
	// Without the marking-guide toggle the explanation is dropped, never stored.
	plain := in
	plain.IncludeExplanation = false
	c := valid
	c.Explanation = ""
	if out, e := decodeCandidates(encode(c), 1, plain, chunks); e != nil || out[0].Explanation != "" {
		t.Fatalf("essay without a marking guide: %v", e)
	}
}

func TestGeneratedTypesAndPrompts(t *testing.T) {
	for _, ok := range []string{"SINGLE_CHOICE", "TRUE_FALSE", "ESSAY"} {
		if !validGeneratedType(ok) {
			t.Fatalf("%s should be generatable", ok)
		}
	}
	if validGeneratedType("MULTIPLE_CHOICE") || validGeneratedType("") {
		t.Fatal("unsupported type accepted")
	}
	if validateGenerate(GenerateInput{MaterialID: [16]byte{1}, Quantity: 3, QuestionType: "ESSAY"}) != nil {
		t.Fatal("essay generation request rejected")
	}
	essay := batchPrompt(2, GenerateInput{QuestionType: "ESSAY", Difficulty: "HARD", IncludeExplanation: true}, "khó", []byte("[]"), []byte("[]"))
	for _, want := range []string{"tự luận", "ESSAY", "mảng rỗng", "gợi ý đáp án", "Unicode", "không dùng LaTeX"} {
		if !strings.Contains(essay, want) {
			t.Fatalf("essay prompt is missing %q", want)
		}
	}
	if strings.Contains(essay, "2–4 lựa chọn") {
		t.Fatal("essay prompt asks for options")
	}
	objective := batchPrompt(2, GenerateInput{QuestionType: "SINGLE_CHOICE", Difficulty: "EASY"}, "dễ", []byte("[]"), []byte("[]"))
	if !strings.Contains(objective, "2–4 lựa chọn") || strings.Contains(objective, "ESSAY") || !strings.Contains(objective, "không dùng LaTeX") {
		t.Fatal("objective prompt changed")
	}
	// The provider grammar for essays forbids options; objective questions still need 2-4.
	if e := ai.ValidateShape([]byte(`{"questions":[{"content":"c","type":"ESSAY","difficulty":"EASY","options":[],"correctOptionIds":[],"explanation":"","source":{"chunkIndex":1,"excerpt":"x"}}]}`), questionSchema(1, true)); e != nil {
		t.Fatal("essay shape rejected:", e)
	}
	if e := ai.ValidateShape([]byte(`{"questions":[{"content":"c","type":"ESSAY","difficulty":"EASY","options":[],"correctOptionIds":[],"explanation":"","source":{"chunkIndex":1,"excerpt":"x"}}]}`), questionSchema(1, false)); e == nil {
		t.Fatal("objective schema accepted an option-less question")
	}
}
