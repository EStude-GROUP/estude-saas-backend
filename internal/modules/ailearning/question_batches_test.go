package ailearning

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/questionbank"
	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
)

type batchProvider struct {
	prompts []string
	respond func(int, int) (json.RawMessage, error)
}

func (p *batchProvider) Generate(_ context.Context, prompt string, _ any) (json.RawMessage, ai.Usage, error) {
	p.prompts = append(p.prompts, prompt)
	var n int
	_, _ = fmt.Sscanf(prompt, "Tạo đúng %d câu hỏi", &n)
	raw, err := p.respond(len(p.prompts), n)
	return raw, ai.Usage{Input: 7, Output: 11}, err
}
func (*batchProvider) Embed(context.Context, []string, bool) ([][]float32, error) {
	panic("batch generation must not re-embed")
}
func (*batchProvider) Model() string          { return "fixture" }
func (*batchProvider) EmbeddingModel() string { return "fixture-embedding" }

const batchEvidence = "This is the original source evidence for every question."

func batchResponse(batch, n int, invalidSource bool) json.RawMessage {
	questions := []candidate{}
	for i := 0; i < n; i++ {
		q := candidate{Content: fmt.Sprintf("Question from batch %d number %d?", batch, i+1), Type: "SINGLE_CHOICE", Difficulty: "MEDIUM", Options: []questionbank.Option{{ID: "a", Label: "A", Text: "First answer"}, {ID: "b", Label: "B", Text: "Second answer"}}, CorrectOptionIDs: []string{"a"}, Explanation: "Supported by the source evidence."}
		q.Source.ChunkIndex = 4
		q.Source.Excerpt = batchEvidence
		if invalidSource && i == 0 {
			q.Source.Excerpt = "A fabricated or reconstructed excerpt that was never in the source."
		}
		questions = append(questions, q)
	}
	raw, _ := json.Marshal(map[string]any{"questions": questions})
	return raw
}

func runBatches(ctx context.Context, p ai.Provider, quantity int, budget int64) ([]candidate, ai.Usage, int, int64, error) {
	return generateQuestionBatches(ctx, p, GenerateInput{QuestionType: "SINGLE_CHOICE", Difficulty: "MEDIUM", Quantity: quantity, IncludeExplanation: true}, "fixture", []ai.Chunk{{Index: 4, Page: 1, Text: batchEvidence}}, nil, budget, 100)
}

func TestQuestionBatchRetryPreservesCompletedBatchesAndAccountsForUsage(t *testing.T) {
	p := &batchProvider{respond: func(call, n int) (json.RawMessage, error) {
		if call == 1 {
			return batchResponse(1, n, false), nil
		}
		return batchResponse(2, n, call == 2), nil
	}}
	questions, usage, completed, spent, err := runBatches(context.Background(), p, 10, 1_000_000)
	if err != nil || len(questions) != 10 || completed != 2 || len(p.prompts) != 3 {
		t.Fatalf("failed batch was not retried in isolation: %d %+v %d %v", len(questions), usage, completed, err)
	}
	if questions[0].Content != "Question from batch 1 number 1?" || questions[5].Content != "Question from batch 2 number 1?" {
		t.Fatal("completed batch replaced during retry")
	}
	if !strings.Contains(p.prompts[2], questionSourceRetryInstruction) || !strings.Contains(p.prompts[2], questions[0].Content) || strings.Contains(p.prompts[2], "A fabricated or reconstructed excerpt") {
		t.Fatal("retry must retain exclusions, add grounding instructions, and omit rejected content")
	}
	if usage.Input != 21 || usage.Output != 33 {
		t.Fatal("discarded provider call not accounted for", usage)
	}
	wantSpent := int64(100)
	for _, prompt := range p.prompts {
		wantSpent += int64(len(prompt) + ai.MaxOutputTokens)
	}
	if spent != wantSpent {
		t.Fatalf("reservation bound ignored a retry: got %d want %d", spent, wantSpent)
	}
}

func TestQuestionBatchRetryIsBoundedAndNeverReturnsPartialResults(t *testing.T) {
	for _, later := range []bool{false, true} {
		p := &batchProvider{respond: func(call, n int) (json.RawMessage, error) {
			return batchResponse(call, n, !(later && call == 2)), nil
		}}
		questions, _, completed, _, err := runBatches(context.Background(), p, 10, 1_000_000)
		wantCalls, wantCompleted := 2, 0
		if later {
			wantCalls, wantCompleted = 3, 1
		}
		if !errors.Is(err, ai.ErrOutput) || questions != nil || completed != wantCompleted || len(p.prompts) != wantCalls {
			t.Fatalf("unbounded retries or leaked partial output: later=%t calls=%d completed=%d err=%v", later, len(p.prompts), completed, err)
		}
	}
}

func TestQuestionBatchDoesNotRetryOtherErrorsOrWhenDeadlineIsNear(t *testing.T) {
	for _, tc := range []struct {
		name string
		raw  json.RawMessage
		err  error
	}{
		{"provider_failure", nil, &ai.Error{Code: "AI_HTTP_429"}},
		{"malformed_output", json.RawMessage(`{"questions":[]}`), nil},
		{"source_failure_near_deadline", batchResponse(1, 5, true), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			if tc.name == "source_failure_near_deadline" {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, time.Second)
				defer cancel()
			}
			p := &batchProvider{respond: func(int, int) (json.RawMessage, error) { return tc.raw, tc.err }}
			questions, _, _, _, err := runBatches(ctx, p, 5, 1_000_000)
			if err == nil || questions != nil || len(p.prompts) != 1 {
				t.Fatal("unexpected retry or invalid output accepted", err)
			}
		})
	}
}

func TestQuestionBatchEnforcesBudgetAndCancellationBeforeProviderCall(t *testing.T) {
	p := &batchProvider{respond: func(int, int) (json.RawMessage, error) { panic("provider called") }}
	if _, _, _, _, err := runBatches(context.Background(), p, 5, 1); err == nil || len(p.prompts) != 0 {
		t.Fatal("budget exceeded before provider call", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, _, _, err := runBatches(ctx, p, 5, 1_000_000); !errors.Is(err, context.Canceled) || len(p.prompts) != 0 {
		t.Fatal("cancelled request entered provider", err)
	}
}

func TestEssayBatchesAskForOpenQuestionsAndKeepOptionsEmpty(t *testing.T) {
	p := &batchProvider{respond: func(call, n int) (json.RawMessage, error) {
		questions := []candidate{}
		for i := 0; i < n; i++ {
			q := candidate{Content: fmt.Sprintf("Analyse the source evidence in depth, essay %d.%d.", call, i+1), Type: "ESSAY", Difficulty: "MEDIUM", Options: []questionbank.Option{}, CorrectOptionIDs: []string{}, Explanation: "Key points: evidence (1); reasoning (1)."}
			q.Source.ChunkIndex = 4
			q.Source.Excerpt = batchEvidence
			questions = append(questions, q)
		}
		raw, _ := json.Marshal(map[string]any{"questions": questions})
		return raw, nil
	}}
	in := GenerateInput{QuestionType: "ESSAY", Difficulty: "MEDIUM", Quantity: 7, IncludeExplanation: true}
	questions, _, completed, _, err := generateQuestionBatches(context.Background(), p, in, "fixture", []ai.Chunk{{Index: 4, Page: 1, Text: batchEvidence}}, nil, 1_000_000, 100)
	if err != nil || len(questions) != 7 || completed != 2 {
		t.Fatalf("essay batches: %d questions, %d batches, %v", len(questions), completed, err)
	}
	for _, q := range questions {
		if q.Type != "ESSAY" || len(q.Options) != 0 || len(q.CorrectOptionIDs) != 0 || q.Explanation == "" {
			t.Fatalf("malformed essay %+v", q)
		}
	}
	for _, prompt := range p.prompts {
		if !strings.Contains(prompt, "tự luận") || strings.Contains(prompt, "2–4 lựa chọn") {
			t.Fatal("essay batch used the objective prompt")
		}
	}
	// A provider that falls back to multiple choice must not slip into the question bank.
	choice := &batchProvider{respond: func(call, n int) (json.RawMessage, error) { return batchResponse(call, n, false), nil }}
	if _, _, _, _, err := generateQuestionBatches(context.Background(), choice, in, "fixture", []ai.Chunk{{Index: 4, Page: 1, Text: batchEvidence}}, nil, 1_000_000, 100); err == nil {
		t.Fatal("objective questions were accepted for an essay request")
	}
}

func TestFigurePreferenceReachesEveryQuestionFormWithoutForcingUnrelatedImages(t *testing.T) {
	for _, kind := range []string{"SINGLE_CHOICE", "TRUE_FALSE", "TRUE_FALSE_SET", "SHORT_ANSWER", "ESSAY"} {
		t.Run(kind, func(t *testing.T) {
			in := GenerateInput{QuestionType: kind, Difficulty: "MEDIUM", PreferFigures: true}
			prompt := batchPrompt(2, in, "fixture", []byte("[]"), []byte("[]"))
			for _, want := range []string{"Ưu tiên hình minh họa:", "chủ động tạo câu hỏi có figure hợp lệ", "Không ép tạo hình cho câu lý thuyết", "Không bịa thêm dữ kiện", "Không đưa đáp án vào hình"} {
				if !strings.Contains(prompt, want) {
					t.Fatalf("missing figure instruction %q", want)
				}
			}
			in.PreferFigures = false
			if strings.Contains(batchPrompt(2, in, "fixture", []byte("[]"), []byte("[]")), "Ưu tiên hình minh họa:") {
				t.Fatal("default requests must not opt into figure preference")
			}
		})
	}
}

func TestFigurePreferencePreservesValidDrawingsAcrossBatchesAndAllowsTextOnlyQuestions(t *testing.T) {
	p := &batchProvider{respond: func(call, n int) (json.RawMessage, error) {
		var body struct {
			Questions []candidate `json:"questions"`
		}
		_ = json.Unmarshal(batchResponse(call, n, false), &body)
		body.Questions[0].Figure = &Figure{Kind: "GRAPH", Functions: []FigureFunction{{Expr: "x^2", Label: "y = x²"}}, XMin: -3, XMax: 3, YMin: -1, YMax: 9, Points: []FigurePoint{}, Segments: []FigureSegment{}, Circles: []FigureCircle{}, RightAngles: []FigureAngle{}, Shapes: []FigureShape{}}
		raw, err := json.Marshal(body)
		return raw, err
	}}
	in := GenerateInput{QuestionType: "SINGLE_CHOICE", Difficulty: "MEDIUM", Quantity: 6, IncludeExplanation: true, PreferFigures: true}
	questions, _, completed, _, err := generateQuestionBatches(context.Background(), p, in, "fixture", []ai.Chunk{{Index: 4, Page: 1, Text: batchEvidence}}, nil, 1_000_000, 100)
	if err != nil || completed != 2 || len(questions) != 6 {
		t.Fatalf("figure generation failed: %d %d %v", completed, len(questions), err)
	}
	if questions[0].Figure == nil || questions[5].Figure == nil || questions[1].Figure != nil {
		t.Fatal("batching lost a diagram or forced a diagram on text-only content")
	}
	for _, prompt := range p.prompts {
		if !strings.Contains(prompt, "Ưu tiên hình minh họa:") {
			t.Fatal("later batch lost figure preference")
		}
	}
}

func TestFigurePreferenceIsBackwardCompatibleAndSurvivesStoredQuestionPayload(t *testing.T) {
	raw, _ := json.Marshal(GenerateInput{})
	if strings.Contains(string(raw), "preferFigures") {
		t.Fatal("default request JSON changed; old job fingerprints must remain valid")
	}
	var draft DraftInput
	dec := json.NewDecoder(strings.NewReader(`{"form":{"preferFigures":true}}`))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&draft); err != nil || !draft.Form.PreferFigures {
		t.Fatalf("draft rejected the job's figure preference: %v", err)
	}
	raw, _ = json.Marshal(Question{PreferFigures: true})
	if q := (Generated{Payload: raw}).view(); !q.PreferFigures {
		t.Fatal("stored question lost the preference needed for regeneration")
	}
}
