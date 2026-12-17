package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestGeminiSendsImagesWithQuestionIDsAndKeepsTextRequestLimit(t *testing.T) {
	calls := 0
	g := &Gemini{Key: "fixture", GenerationModel: "fixture"}
	data := bytes.Repeat([]byte{17}, 512<<10)
	g.Client = &http.Client{Transport: optionsTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		var payload struct {
			Contents []struct {
				Parts []struct {
					Text       string
					InlineData *struct{ MIMEType, Data string }
				}
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		parts := payload.Contents[0].Parts
		if len(parts) != 9 || parts[1].Text != "Ảnh của questionId: q1" {
			t.Fatalf("lost image mapping: %+v", parts)
		}
		for i := 2; i < len(parts); i += 2 {
			decoded, err := base64.StdEncoding.DecodeString(parts[i].InlineData.Data)
			if err != nil || !bytes.Equal(decoded, data) || parts[i].InlineData.MIMEType != "image/jpeg" {
				t.Fatal("image bytes changed")
			}
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":"{}"}]}}]}`)), Header: make(http.Header)}, nil
	})}
	images := []ImageInput{}
	for _, id := range []string{"q1", "q2", "q3", "q4"} {
		images = append(images, ImageInput{ID: id, MIMEType: "image/jpeg", Data: data})
	}
	if _, _, err := g.GenerateWithOptions(context.Background(), "synthetic", map[string]any{"type": "object"}, GenerationOptions{Images: images}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := g.Generate(context.Background(), strings.Repeat("x", 2<<20), nil); err == nil || err.Error() != "AI_INPUT_TOO_LARGE" {
		t.Fatal("text request cap changed", err)
	}
	if calls != 1 {
		t.Fatal("oversized request reached transport")
	}
}

func TestInvalidImagesNeverReachProvider(t *testing.T) {
	g := &Gemini{Key: "fixture", GenerationModel: "fixture", Client: &http.Client{Transport: optionsTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("invalid image reached transport")
		return nil, nil
	})}}
	valid := ImageInput{ID: "q", MIMEType: "image/png", Data: []byte{1}}
	tooMany := make([]ImageInput, 9)
	for i := range tooMany {
		tooMany[i] = valid
	}
	for _, images := range [][]ImageInput{
		{{ID: "q", MIMEType: "text/html", Data: []byte{1}}},
		{{ID: "q", MIMEType: "image/png", Data: make([]byte, (512<<10)+1)}},
		{{ID: "", MIMEType: "image/png", Data: []byte{1}}}, tooMany,
	} {
		if _, _, err := g.GenerateWithOptions(context.Background(), "synthetic", map[string]any{"type": "object"}, GenerationOptions{Images: images}); err == nil {
			t.Fatal("invalid input accepted")
		}
	}
}
