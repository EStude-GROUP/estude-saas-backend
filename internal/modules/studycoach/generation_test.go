package studycoach

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestGeminiStudySchemaAndBackendLimits(t *testing.T) {
	chunks := []ai.Chunk{{Index: 0, Page: 1, Text: "The derivative of x is one."}}
	raw, _ := json.Marshal(validBundle())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			GenerationConfig struct {
				Schema map[string]any `json:"responseJsonSchema"`
				Tokens int            `json:"maxOutputTokens"`
			} `json:"generationConfig"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
		}
		schema, _ := json.Marshal(request.GenerationConfig.Schema)
		// Reproduce the provider's rejection of the previous bounded schema.
		if strings.Contains(string(schema), "maxItems") || strings.Contains(string(schema), "minItems") {
			w.WriteHeader(400)
			return
		}
		if request.GenerationConfig.Tokens != studyMaxOutputTokens {
			t.Errorf("wrong output budget %d", request.GenerationConfig.Tokens)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"candidates": []any{map[string]any{"finishReason": "STOP", "content": map[string]any{"parts": []any{map[string]any{"text": string(raw)}}}}}})
	}))
	defer server.Close()
	provider := &ai.Gemini{Key: "fixture", GenerationModel: "fixture", BaseURL: server.URL}
	generated, _, err := ai.GenerateWithOptions(context.Background(), provider, generationPrompt(chunks), bundleSchema(), ai.GenerationOptions{Timeout: 2 * time.Minute, MaxOutputTokens: studyMaxOutputTokens})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = validateBundle(generated, chunks); err != nil {
		t.Fatal(err)
	}
	for field, limit := range map[string]int{"topics": maxTopics, "concepts": maxConcepts, "relations": maxRelations, "flashcards": maxFlashcards, "questions": maxQuestions} {
		t.Run(field, func(t *testing.T) {
			var value map[string]any
			_ = json.Unmarshal(raw, &value)
			// Provider grammar accepts the shape; backend must reject excessive arrays.
			prototype := any(map[string]any{"fromConceptStableKey": "derivative", "toConceptStableKey": "derivative", "type": "RELATED_TO", "sourceReferences": []any{}})
			if rows := value[field].([]any); len(rows) > 0 {
				prototype = rows[0]
			}
			rows := make([]any, limit+1)
			for i := range rows {
				rows[i] = prototype
			}
			value[field] = rows
			oversized, _ := json.Marshal(value)
			if ai.ValidateShape(oversized, bundleSchema()) != nil {
				t.Fatal("provider schema unexpectedly imposes bounds")
			}
			if ai.ValidateShape(oversized, bundleValidationSchema()) == nil {
				t.Fatal("backend lost array limit")
			}
			if _, err := validateBundle(oversized, chunks); err == nil {
				t.Fatal("oversized bundle accepted")
			}
		})
	}
}

func TestGenerationPlanScalesPracticeWithSource(t *testing.T) {
	if got := buildGenerationPlan([]ai.Chunk{{Page: 1}, {Page: 1}}); got != (generationPlan{1, 4, 3, 12, 12}) {
		t.Fatal(got)
	}
	chunks := []ai.Chunk{}
	for i := 1; i <= 100; i++ {
		chunks = append(chunks, ai.Chunk{Page: i})
	}
	if got := buildGenerationPlan(chunks); got != (generationPlan{12, 40, 39, 60, 60}) {
		t.Fatal(got)
	}
	prompt := generationPrompt([]ai.Chunk{{Index: 0, Page: 1, Text: "Synthetic source only."}})
	for _, word := range []string{"GENERATION_LIMITS", `"maxFlashcards":12`, `"pageNumber":1`, `"chunkIndex":0`, "FILL_BLANK", "sourceReferences"} {
		if !strings.Contains(prompt, word) {
			t.Fatal(word)
		}
	}
}

func TestGroundedQuoteRepairsLocationWithoutInventingEvidence(t *testing.T) {
	bundle := validBundle()
	bundle.Flashcards[0].SourceReferences[0].PageNumber = 99
	bundle.Flashcards[0].SourceReferences[0].ChunkIndex = 99
	raw, _ := json.Marshal(bundle)
	got, err := validateBundle(raw, []ai.Chunk{{Index: 0, Page: 1, Text: "The derivative of x is one."}})
	if err != nil {
		t.Fatal(err)
	}
	ref := got.Flashcards[0].SourceReferences[0]
	if ref.PageNumber != 1 || ref.ChunkIndex != 0 {
		t.Fatal(ref)
	}
	bundle.Flashcards[0].SourceReferences[0].Excerpt = "This quotation does not exist in the source."
	raw, _ = json.Marshal(bundle)
	if _, err = validateBundle(raw, []ai.Chunk{{Index: 0, Page: 1, Text: "The derivative of x is one."}}); err == nil {
		t.Fatal("fabricated quote accepted")
	}
}

func TestStudyErrorsUsePublicLegacyVocabulary(t *testing.T) {
	for code, want := range map[string]string{"AI_HTTP_400": "AI_REQUEST_INVALID", "AI_HTTP_429": "AI_RATE_LIMIT", "AI_HTTP_403": "AI_CONFIGURATION_ERROR", "AI_NETWORK_ERROR": "TEMPORARY_PROVIDER_ERROR", "PDF_NO_TEXT": "EMPTY_DOCUMENT", "AI_INVALID_OUTPUT": "INVALID_AI_OUTPUT", "AI_TIMEOUT": "AI_TIMEOUT"} {
		if got := studyFailureCode(fmt.Errorf("wrapped: %w", &ai.Error{Code: code})); got != want {
			t.Fatalf("%s: %s", code, got)
		}
	}
	if got := studyFailureCode(context.DeadlineExceeded); got != "AI_TIMEOUT" {
		t.Fatal(got)
	}
}

func TestQuotaFailureIsActionableWithoutProviderDetails(t *testing.T) {
	for _, err := range []error{saas.ErrQuota, &pgconn.PgError{Code: "P0001", Message: "quota exceeded"}, &pgconn.PgError{Code: "42501", Message: "subscription unavailable"}} {
		if studyFailureCode(err) != "AI_QUOTA_EXCEEDED" {
			t.Fatal(err)
		}
	}
}
