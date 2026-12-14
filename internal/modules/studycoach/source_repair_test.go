package studycoach

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
)

type repairTestProvider struct {
	outputs []json.RawMessage
	calls   int
	before  func(int)
	usage   ai.Usage
}

func (*repairTestProvider) Model() string          { return "fixture" }
func (*repairTestProvider) EmbeddingModel() string { return "fixture" }
func (*repairTestProvider) Embed(context.Context, []string, bool) ([][]float32, error) {
	return nil, nil
}
func (p *repairTestProvider) Generate(ctx context.Context, prompt string, schema any) (json.RawMessage, ai.Usage, error) {
	return p.GenerateWithOptions(ctx, prompt, schema, ai.GenerationOptions{})
}
func (p *repairTestProvider) GenerateWithOptions(_ context.Context, _ string, schema any, _ ai.GenerationOptions) (json.RawMessage, ai.Usage, error) {
	p.calls++
	if p.before != nil {
		p.before(p.calls)
	}
	if p.calls > len(p.outputs) {
		return nil, p.usage, errors.New("unexpected provider call")
	}
	output := p.outputs[p.calls-1]
	if ai.ValidateShape(output, schema) != nil {
		return nil, p.usage, ai.ErrOutput
	}
	return output, p.usage, nil
}

func sourceRepairFixture(t *testing.T) ([]byte, []byte, []ai.Chunk) {
	t.Helper()
	valid, _ := json.Marshal(validBundle())
	var broken map[string]any
	json.Unmarshal(valid, &broken)
	for _, field := range []string{"concepts", "flashcards"} {
		item := broken[field].([]any)[0].(map[string]any)
		item["sourceReferences"].([]any)[0].(map[string]any)["excerpt"] = "Unsupported paraphrase which is absent from the source."
	}
	raw, _ := json.Marshal(broken)
	var original map[string]json.RawMessage
	json.Unmarshal(valid, &original)
	var concepts, cards []json.RawMessage
	json.Unmarshal(original["concepts"], &concepts)
	json.Unmarshal(original["flashcards"], &cards)
	patch := map[string][]sourcePatch{"topics": {}, "concepts": {{Index: 0, Value: concepts[0]}}, "flashcards": {{Index: 0, Value: cards[0]}}, "questions": {}}
	repaired, _ := json.Marshal(patch)
	return raw, repaired, []ai.Chunk{{Index: 0, Page: 1, Text: "The derivative of x is one."}}
}

func TestSourceRepairPreservesValidItemsAndAccountsBothCalls(t *testing.T) {
	raw, patch, chunks := sourceRepairFixture(t)
	_, err := validateBundle(raw, chunks)
	var rejected *sourceReferenceError
	if !errors.As(err, &rejected) || !reflect.DeepEqual(rejected.Issues, []referenceIssue{{"concepts", 0}, {"flashcards", 0}}) || studyFailureCode(err) != "SOURCE_REFERENCE_INVALID" {
		t.Fatalf("missing scoped source diagnostics: %v", err)
	}
	provider := &repairTestProvider{outputs: []json.RawMessage{raw, patch}, usage: ai.Usage{Input: 10, Output: 20}}
	reserves := 0
	bundle, usage, err := generateStudyContent(context.Background(), provider, "fixture", bundleSchema(), chunks,
		func(raw []byte) (Bundle, error) { return validateBundle(raw, chunks) }, func(amount int64) error {
			reserves++
			if amount <= studyMaxOutputTokens {
				t.Fatal("repair budget omits prompt")
			}
			return nil
		})
	if err != nil || provider.calls != 2 || reserves != 1 || usage != (ai.Usage{Input: 20, Output: 40}) {
		t.Fatalf("unexpected repair outcome: %v %v", usage, err)
	}
	if !reflect.DeepEqual(bundle, validBundle()) {
		t.Fatal("valid content changed or rejected content was not replaced")
	}
	prompt, _ := sourceRepairPrompt(raw, chunks, rejected.Issues)
	if strings.Contains(prompt, `"knowledgeMap"`) || strings.Contains(prompt, `"title":"Calculus"`) {
		t.Fatal("repair resends valid map/items")
	}
}

func TestSourceRepairIsBoundedAndKeepsValidation(t *testing.T) {
	raw, patch, chunks := sourceRepairFixture(t)
	var bad map[string][]sourcePatch
	json.Unmarshal(patch, &bad)
	var item Concept
	json.Unmarshal(bad["concepts"][0].Value, &item)
	item.SourceReferences[0].Excerpt = "This citation is still absent from the source."
	bad["concepts"][0].Value, _ = json.Marshal(item)
	invalid, _ := json.Marshal(bad)
	provider := &repairTestProvider{outputs: []json.RawMessage{raw, invalid}, usage: ai.Usage{Input: 1, Output: 1}}
	_, _, err := generateStudyContent(context.Background(), provider, "fixture", bundleSchema(), chunks,
		func(raw []byte) (Bundle, error) { return validateBundle(raw, chunks) }, func(int64) error { return nil })
	if studyFailureCode(err) != "SOURCE_REFERENCE_INVALID" || provider.calls != 2 {
		t.Fatalf("unbounded or unvalidated repair: %v", err)
	}
	if !errors.Is(err, ai.ErrOutput) {
		t.Fatal("lost output error compatibility")
	}
}

func TestSourceRepairRejectsOutOfScopeAndIdentityChanges(t *testing.T) {
	raw, patch, _ := sourceRepairFixture(t)
	issues := []referenceIssue{{"concepts", 0}, {"flashcards", 0}}
	for _, kind := range []string{"extra", "duplicate", "missing", "identity", "non_source_rule"} {
		t.Run(kind, func(t *testing.T) {
			var value map[string][]sourcePatch
			json.Unmarshal(patch, &value)
			switch kind {
			case "extra":
				value["questions"] = []sourcePatch{{Index: 0, Value: []byte(`{}`)}}
			case "duplicate":
				value["concepts"] = append(value["concepts"], value["concepts"][0])
			case "missing":
				value["flashcards"] = []sourcePatch{}
			case "identity":
				var item Concept
				json.Unmarshal(value["concepts"][0].Value, &item)
				item.StableKey = "changed-identity"
				value["concepts"][0].Value, _ = json.Marshal(item)
			case "non_source_rule":
				var item Card
				json.Unmarshal(value["flashcards"][0].Value, &item)
				item.Front = "x"
				value["flashcards"][0].Value, _ = json.Marshal(item)
			}
			encoded, _ := json.Marshal(value)
			merged, err := applySourceRepair(raw, encoded, issues)
			if kind == "non_source_rule" && err == nil {
				_, err = validateBundle(merged, []ai.Chunk{{Index: 0, Page: 1, Text: "The derivative of x is one."}})
			}
			if err == nil {
				t.Fatal("repair bypassed validation/scope")
			}
		})
	}
}

func TestSourceRepairSkipsInvalidShapeDeadlineAndQuota(t *testing.T) {
	raw, patch, chunks := sourceRepairFixture(t)
	for _, kind := range []string{"valid", "shape", "deadline", "quota", "cancelled"} {
		t.Run(kind, func(t *testing.T) {
			input := raw
			ctx := context.Background()
			if kind == "valid" {
				input, _ = json.Marshal(validBundle())
			}
			if kind == "shape" {
				input = []byte(`{}`)
			}
			if kind == "deadline" {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, time.Second)
				defer cancel()
			}
			provider := &repairTestProvider{outputs: []json.RawMessage{input, patch}, usage: ai.Usage{Input: 1, Output: 1}}
			reserves := 0
			_, _, err := generateStudyContent(ctx, provider, "fixture", bundleSchema(), chunks, func(raw []byte) (Bundle, error) { return validateBundle(raw, chunks) }, func(int64) error {
				reserves++
				if kind == "quota" {
					return saas.ErrQuota
				}
				if kind == "cancelled" {
					return context.Canceled
				}
				return nil
			})
			if provider.calls != 1 {
				t.Fatal("unexpected repair provider call")
			}
			if kind == "valid" && err != nil {
				t.Fatal(err)
			}
			if kind != "valid" && err == nil {
				t.Fatal("invalid output accepted")
			}
			if kind == "quota" && !errors.Is(err, saas.ErrQuota) {
				t.Fatal(err)
			}
			if kind != "quota" && kind != "cancelled" && reserves != 0 {
				t.Fatal("repair quota unnecessarily reserved")
			}
		})
	}
}

func TestSourceRepairCountsUnknownUsagePerCall(t *testing.T) {
	raw, patch, chunks := sourceRepairFixture(t)
	provider := &repairTestProvider{outputs: []json.RawMessage{raw, patch}}
	var extra int64
	_, usage, err := generateStudyContent(context.Background(), provider, "fixture", bundleSchema(), chunks, func(raw []byte) (Bundle, error) { return validateBundle(raw, chunks) }, func(amount int64) error { extra = amount; return nil })
	if err != nil || int64(usage.Input+usage.Output) != int64(len("fixture")+studyMaxOutputTokens)+extra {
		t.Fatalf("unaccounted provider call: %+v %v", usage, err)
	}
}

func TestSourceRepairSupportsPracticeWithoutReplacingBase(t *testing.T) {
	base := validBundle()
	card := base.Flashcards[0]
	card.Front = "Which value is given by the source for the derivative?"
	valid, _ := json.Marshal(card)
	card.SourceReferences = []Reference{{PageNumber: 1, ChunkIndex: 0, Excerpt: "Absent citation in new practice only."}}
	raw, _ := json.Marshal(map[string]any{"flashcards": []Card{card}})
	patch, _ := json.Marshal(map[string][]sourcePatch{"topics": {}, "concepts": {}, "flashcards": {{Index: 0, Value: valid}}, "questions": {}})
	provider := &repairTestProvider{outputs: []json.RawMessage{raw, patch}, usage: ai.Usage{Input: 1, Output: 1}}
	chunks := []ai.Chunk{{Index: 0, Page: 1, Text: "The derivative of x is one."}}
	got, _, err := generateStudyContent(context.Background(), provider, "practice", practiceSchema("FLASHCARDS", false), chunks,
		func(raw []byte) (Bundle, error) { return validatePractice(raw, chunks, base, "FLASHCARDS") }, func(int64) error { return nil })
	if err != nil || len(got.Flashcards) != 1 || len(got.Topics) != 0 || len(got.Concepts) != 0 || len(got.Questions) != 0 || base.Flashcards[0].Front == card.Front {
		t.Fatalf("practice repair replaced immutable base: %v", err)
	}
}
