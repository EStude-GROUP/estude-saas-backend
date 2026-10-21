package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type optionsTransport func(*http.Request) (*http.Response, error)

func (fn optionsTransport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func TestGenerationOptionsStayScopedAndRespectDeadline(t *testing.T) {
	const response = `{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":"{\"ok\":true}"}]}}]}`
	g := &Gemini{Key: "fixture", GenerationModel: "fixture"}
	wantTokens := 32768
	g.Client = &http.Client{Transport: optionsTransport(func(r *http.Request) (*http.Response, error) {
		deadline, ok := r.Context().Deadline()
		if !ok {
			t.Fatal("missing deadline")
		}
		remaining := time.Until(deadline)
		if wantTokens == 32768 && remaining < time.Minute {
			t.Fatal("study timeout still capped at 25s")
		}
		if wantTokens == MaxOutputTokens && remaining > 26*time.Second {
			t.Fatal("default timeout changed")
		}
		var payload struct {
			Config struct {
				Tokens int `json:"maxOutputTokens"`
			} `json:"generationConfig"`
		}
		_ = json.NewDecoder(r.Body).Decode(&payload)
		if payload.Config.Tokens != wantTokens {
			t.Fatalf("got %d tokens", payload.Config.Tokens)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(response)), Header: make(http.Header)}, nil
	})}
	if _, _, err := g.GenerateWithOptions(context.Background(), "synthetic", map[string]any{"type": "object"}, GenerationOptions{Timeout: 2 * time.Minute, MaxOutputTokens: 32768}); err != nil {
		t.Fatal(err)
	}
	wantTokens = MaxOutputTokens
	if _, _, err := g.Generate(context.Background(), "synthetic", map[string]any{"type": "object"}); err != nil {
		t.Fatal(err)
	}
	g.Client = &http.Client{Transport: optionsTransport(func(r *http.Request) (*http.Response, error) { <-r.Context().Done(); return nil, r.Context().Err() })}
	_, _, err := g.GenerateWithOptions(context.Background(), "synthetic", nil, GenerationOptions{Timeout: time.Millisecond})
	if err == nil || err.Error() != "AI_TIMEOUT" || !Retryable(err) {
		t.Fatal(err)
	}
}
