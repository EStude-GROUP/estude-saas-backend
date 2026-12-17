package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"image/jpeg"
	"strings"
	"testing"

	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
	"github.com/google/uuid"
)

// A deterministic provider verifies the real authorization, sealed storage,
// shared AI quota path, image preparation and publish flow without paid calls.
type studyImageProvider struct {
	t          *testing.T
	questionID uuid.UUID
	calls      int
	fail       bool
}

func (p *studyImageProvider) Model() string          { return "study-image-fixture" }
func (p *studyImageProvider) EmbeddingModel() string { return "unused" }
func (p *studyImageProvider) Embed(context.Context, []string, bool) ([][]float32, error) {
	p.t.Fatal("exam-only analysis embedded documents")
	return nil, nil
}
func (p *studyImageProvider) Generate(context.Context, string, any) (json.RawMessage, ai.Usage, error) {
	p.t.Fatal("image analysis used text-only generation")
	return nil, ai.Usage{}, nil
}
func (p *studyImageProvider) GenerateWithOptions(_ context.Context, prompt string, _ any, opts ai.GenerationOptions) (json.RawMessage, ai.Usage, error) {
	p.calls++
	if len(opts.Images) != 1 || opts.Images[0].ID != p.questionID.String() || opts.Timeout.Seconds() < 60 {
		p.t.Fatal("lost image or analysis timeout", opts.Timeout, len(opts.Images))
	}
	if _, err := jpeg.Decode(bytes.NewReader(opts.Images[0].Data)); err != nil {
		p.t.Fatal("provider did not receive image bytes", err)
	}
	if p.fail {
		return nil, ai.Usage{}, &ai.Error{Code: "AI_TIMEOUT", Retryable: true}
	}
	_, input, ok := strings.Cut(prompt, "Dữ liệu: ")
	if !ok {
		p.t.Fatal("missing exam input")
	}
	var payload struct {
		Areas []struct {
			ID             string
			WrongQuestions []struct {
				QuestionID    string
				ImageAttached bool
			}
		}
	}
	if err := json.Unmarshal([]byte(input), &payload); err != nil {
		p.t.Fatal(err)
	}
	areas := []any{}
	for _, a := range payload.Areas {
		if len(a.WrongQuestions) != 1 || !a.WrongQuestions[0].ImageAttached || a.WrongQuestions[0].QuestionID != p.questionID.String() {
			p.t.Fatal("wrong image evidence in prompt")
		}
		areas = append(areas, map[string]any{"id": a.ID, "diagnosis": "Cần kiểm tra lại quy tắc đạo hàm cơ bản.", "reviewSummary": "Ôn lại quy tắc đạo hàm hàm số bậc nhất.", "keyPoints": []string{"Đạo hàm của ax là a."}, "questionIds": []string{p.questionID.String()}, "questions": []any{map[string]any{"content": "Đạo hàm của hàm số y = 7x bằng bao nhiêu?", "options": []map[string]string{{"id": "a", "label": "A", "text": "7"}, {"id": "b", "label": "B", "text": "0"}, {"id": "c", "label": "C", "text": "x"}, {"id": "d", "label": "D", "text": "1"}}, "correctOptionIds": []string{"a"}, "explanation": "Áp dụng quy tắc đạo hàm hàm số bậc nhất, kết quả bằng 7."}}})
	}
	out, err := json.Marshal(map[string]any{"summary": "Học sinh cần ôn lại kiến thức về đạo hàm cơ bản.", "areas": areas})
	return out, ai.Usage{Input: 80, Output: 120}, err
}
