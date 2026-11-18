package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProviderDiagnosticsDoNotLogResponseMessages(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		fmt.Fprint(w, `{"error":{"status":"INVALID_ARGUMENT","message":"private document and secret-key","details":[{"reason":"SCHEMA_REJECTED"}]}}`)
	}))
	defer server.Close()
	g := &Gemini{Key: "secret-key", BaseURL: server.URL, GenerationModel: "fixture"}
	_, _, err := g.Generate(context.Background(), "private document", nil)
	if err == nil || err.Error() != "AI_HTTP_400" {
		t.Fatal(err)
	}
	if !strings.Contains(logs.String(), "INVALID_ARGUMENT") || !strings.Contains(logs.String(), "SCHEMA_REJECTED") {
		t.Fatal("provider diagnostic identifiers missing")
	}
	if strings.Contains(logs.String(), "private document") || strings.Contains(logs.String(), "secret-key") {
		t.Fatal("provider diagnostics exposed response content")
	}
}

func TestGeminiContractAndBoundaries(t *testing.T) {
	mode := "ok"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != "fixture-secret" || r.URL.RawQuery != "" {
			t.Error("API secret must be in header only")
		}
		var in map[string]json.RawMessage
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			t.Error("invalid input")
		}
		switch mode {
		case "429":
			w.WriteHeader(429)
			fmt.Fprint(w, `{"error":"must not leak provider body"}`)
		case "truncated":
			fmt.Fprint(w, `{"candidates":[{"finishReason":"MAX_TOKENS","content":{"parts":[{"text":"{}"}]}}]}`)
		case "embedding":
			values := make([]float32, Dimensions)
			values[0] = 1
			_ = json.NewEncoder(w).Encode(map[string]any{"embeddings": []any{map[string]any{"values": values}}})
		case "wrong-vector":
			fmt.Fprint(w, `{"embeddings":[{"values":[1,2]}]}`)
		default:
			if _, ok := in["generationConfig"]; !ok {
				t.Error("missing JSON schema config")
			}
			fmt.Fprint(w, `{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":"{\"ok\":true}"}]}}],"usageMetadata":{"promptTokenCount":21,"candidatesTokenCount":5}}`)
		}
	}))
	defer server.Close()
	g := &Gemini{Key: "fixture-secret", BaseURL: server.URL, GenerationModel: "fixture-generation", EmbedModel: "fixture-embedding"}
	out, u, e := g.Generate(context.Background(), "fixture", map[string]any{"type": "object"})
	if e != nil || string(out) != `{"ok":true}` || u.Input != 21 || u.Output != 5 {
		t.Fatal(string(out), u, e)
	}
	mode = "429"
	_, _, e = g.Generate(context.Background(), "x", nil)
	if !Retryable(e) || strings.Contains(e.Error(), "leak") {
		t.Fatal(e)
	}
	mode = "truncated"
	if _, _, e = g.Generate(context.Background(), "x", nil); e != ErrOutput {
		t.Fatal(e)
	}
	mode = "embedding"
	v, e := g.Embed(context.Background(), []string{"source"}, false)
	if e != nil || len(v) != 1 || !ValidVector(v[0]) {
		t.Fatal(e)
	}
	mode = "wrong-vector"
	if _, e = g.Embed(context.Background(), []string{"query"}, true); e != ErrOutput {
		t.Fatal(e)
	}
	if _, e = g.Embed(context.Background(), make([]string, 129), false); e == nil {
		t.Fatal("unbounded embedding batch")
	}
}
func TestChunkNormalizationOverlapAndLimits(t *testing.T) {
	text := strings.Repeat("Nguồn kiến thức chuẩn hóa NFC. ", 100)
	chunks, e := ChunkPages([]string{text, "Trang thứ hai có kiến thức riêng."})
	if e != nil || len(chunks) < 3 {
		t.Fatal(e)
	}
	if chunks[0].Page != 1 || chunks[len(chunks)-1].Page != 2 || chunks[0].Hash != Digest([]byte(chunks[0].Text)) {
		t.Fatal(chunks)
	}
	a, b := []rune(chunks[0].Text), []rune(chunks[1].Text)
	if string(a[len(a)-150:]) != string(b[:150]) {
		t.Fatal("lost overlap")
	}
	if _, e = ChunkPages([]string{strings.Repeat("a", MaxTextBytes+1)}); e == nil {
		t.Fatal("text bound missing")
	}
	if _, e = ChunkPages([]string{"scan"}); e == nil {
		t.Fatal("empty scan accepted")
	}
	if _, e = ExtractPDF(context.Background(), []byte("not a PDF")); e == nil {
		t.Fatal("invalid file accepted")
	}
	if Normalize("Ho\u0300a\n  bình") != "Hòa bình" {
		t.Fatal("NFC whitespace normalization")
	}
}

func TestGeminiEnvironmentDefaults(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "")
	if FromEnv() != nil {
		t.Fatal("provider enabled without a key")
	}
	t.Setenv("GEMINI_API_KEY", "fixture-only")
	t.Setenv("GEMINI_MODEL", "")
	t.Setenv("GEMINI_EMBEDDING_MODEL", "")
	p := FromEnv()
	if p.Model() != "gemini-3.8-flash" || p.EmbeddingModel() != "gemini-embedding-001" {
		t.Fatal("unexpected defaults")
	}
	t.Setenv("GEMINI_MODEL", "custom-fixture")
	if FromEnv().Model() != "custom-fixture" {
		t.Fatal("model override ignored")
	}
}

func TestPDFExtractionCancellationWhileBusy(t *testing.T) {
	pdfSlots <- struct{}{}
	defer func() { <-pdfSlots }()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ExtractPDF(ctx, []byte("%PDF-1.4")); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled extraction entered subprocess", err)
	}
}
