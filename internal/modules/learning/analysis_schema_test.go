package learning

import (
	"encoding/json"
	"testing"

	"github.com/EStude-IUH/estude-backend/internal/modules/ailearning"
	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
	"github.com/google/uuid"
)

func TestStudyGenerationSchemaKeepsStrictServerValidation(t *testing.T) {
	material, area, subject := uuid.New(), uuid.New(), uuid.New()
	chunks := []ailearning.RAGChunk{{MaterialID: material, Index: 0, Page: 1, Text: "The derivative of x is one."}}
	areas := []WeakArea{{ID: area}}
	fixture := func() map[string]any {
		return map[string]any{
			"summary": "Review the derivative rule from the source.",
			"areas": []any{map[string]any{
				"id": area.String(), "diagnosis": "Review the derivative rule.", "reviewSummary": "The derivative of x is one.",
				"keyPoints":        []any{"Apply the rule"},
				"sourceReferences": []any{map[string]any{"materialId": material.String(), "chunkIndex": 0, "excerpt": "The derivative of x is one."}},
				"questions": []any{map[string]any{
					"content": "What is the derivative of x?", "explanation": "The derivative of x is one.",
					"correctOptionIds": []any{"a"},
					"options": []any{
						map[string]any{"id": "a", "label": "A", "text": "1"},
						map[string]any{"id": "b", "label": "B", "text": "0"},
						map[string]any{"id": "c", "label": "C", "text": "x"},
						map[string]any{"id": "d", "label": "D", "text": "2x"},
					},
				}},
			}},
		}
	}
	encode := func(v any) json.RawMessage {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	valid := encode(fixture())
	if _, err := validateStudyOutput(valid, areas, chunks, subject); err != nil {
		t.Fatal("valid grounded output rejected", err)
	}
	var schema map[string]any
	if err := json.Unmarshal(encode(studyGenerationSchema()), &schema); err != nil {
		t.Fatal(err)
	}
	var inspect func(any)
	inspect = func(value any) {
		switch v := value.(type) {
		case map[string]any:
			if v["type"] == "array" {
				if v["minItems"] != nil || v["maxItems"] != nil || v["description"] == nil {
					t.Fatal("generation arrays must describe bounds without compiling them", v)
				}
			}
			for _, child := range v {
				inspect(child)
			}
		case []any:
			for _, child := range v {
				inspect(child)
			}
		}
	}
	inspect(schema)
	for _, tc := range []struct {
		name string
		edit func(map[string]any)
	}{
		{"empty questions", func(a map[string]any) { a["questions"] = []any{} }},
		{"too many questions", func(a map[string]any) { q := a["questions"].([]any)[0]; a["questions"] = []any{q, q, q, q} }},
		{"no sources", func(a map[string]any) { a["sourceReferences"] = []any{} }},
		{"too many sources", func(a map[string]any) {
			r := a["sourceReferences"].([]any)[0]
			a["sourceReferences"] = []any{r, r, r, r, r}
		}},
		{"missing key points", func(a map[string]any) { a["keyPoints"] = []any{} }},
		{"wrong option count", func(a map[string]any) {
			q := a["questions"].([]any)[0].(map[string]any)
			q["options"] = q["options"].([]any)[:3]
		}},
		{"multiple correct options", func(a map[string]any) {
			a["questions"].([]any)[0].(map[string]any)["correctOptionIds"] = []any{"a", "b"}
		}},
		{"ungrounded source", func(a map[string]any) {
			a["sourceReferences"].([]any)[0].(map[string]any)["excerpt"] = "An invented claim absent from the source."
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := fixture()
			tc.edit(v["areas"].([]any)[0].(map[string]any))
			b := encode(v)
			// Gemini may return structurally valid output outside our bounds.
			if err := ai.ValidateShape(b, studyGenerationSchema()); err != nil {
				t.Fatal("fixture should pass the provider schema", err)
			}
			if _, err := validateStudyOutput(b, areas, chunks, subject); err == nil {
				t.Fatal("invalid generation passed server quality checks")
			}
		})
	}
}

func TestTopicGenerationSchemaKeepsStrictReferenceLimits(t *testing.T) {
	ref := map[string]any{"materialId": uuid.NewString(), "chunkIndex": 0, "excerpt": "An exact excerpt from the supplied source."}
	suggestion := func(refs []any) map[string]any {
		return map[string]any{"questionId": uuid.NewString(), "topicName": "Chủ đề nguồn", "sourceReferences": refs}
	}
	for _, tc := range []struct {
		name  string
		items []any
		valid bool
	}{
		{"empty supported topics", []any{}, true},
		{"one grounded candidate", []any{suggestion([]any{ref})}, true},
		{"missing references", []any{suggestion([]any{})}, false},
		{"too many references", []any{suggestion([]any{ref, ref, ref, ref})}, false},
		{"too many topics", func() []any {
			out := []any{}
			for i := 0; i < 21; i++ {
				out = append(out, suggestion([]any{ref}))
			}
			return out
		}(), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, err := json.Marshal(map[string]any{"suggestions": tc.items})
			if err != nil {
				t.Fatal(err)
			}
			if err = ai.ValidateShape(b, topicSuggestionSchema(false)); err != nil {
				t.Fatal("provider schema unexpectedly bounded", err)
			}
			if err = ai.ValidateShape(b, topicSuggestionSchema(true)); (err == nil) != tc.valid {
				t.Fatalf("strict validation error=%v valid=%v", err, tc.valid)
			}
		})
	}
}
