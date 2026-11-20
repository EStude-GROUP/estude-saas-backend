package ailearning

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
)

func generateQuestionBatches(ctx context.Context, provider ai.Provider, in GenerateInput, instruction string, chunks []ai.Chunk, excluded []string, budget, spentBound int64) ([]candidate, ai.Usage, int, int64, error) {
	contextJSON, _ := json.Marshal(chunks)
	excluded = append([]string(nil), excluded...)
	all := []candidate{}
	usage := ai.Usage{}
	completed, retriesLeft := 0, questionSourceRetryLimit
	for len(all) < in.Quantity {
		n := min(questionBatchSize, in.Quantity-len(all))
		avoid, _ := json.Marshal(excluded)
		prompt := fmt.Sprintf("Tạo đúng %d câu hỏi %s, độ khó %s (%s), giải thích=%t. Mỗi câu có 2–4 lựa chọn, đúng 1 correctOptionIds khớp id lựa chọn; TRUE_FALSE có đúng 2 lựa chọn. Mục tiêu: %s. Chỉ dùng nguồn JSON sau và trích nguyên văn một đoạn liền mạch dài 12–120 ký tự từ text vào source.excerpt cùng chunkIndex. Không ghép các đoạn rời nhau, không diễn đạt lại trích dẫn. Không tạo câu trùng danh sách loại trừ.\nNguồn: %s\nLoại trừ: %s", n, in.QuestionType, in.Difficulty, instruction, in.IncludeExplanation, in.LearningObjective, contextJSON, avoid)
		for {
			if err := ctx.Err(); err != nil {
				return nil, usage, completed, spentBound, err
			}
			spentBound += int64(len(prompt) + ai.MaxOutputTokens)
			if spentBound > budget {
				return nil, usage, completed, spentBound, &ai.Error{Code: "AI_INPUT_TOO_LARGE"}
			}
			raw, u, err := ai.GenerateWithOptions(ctx, provider, prompt, questionProviderSchema(), ai.GenerationOptions{Timeout: questionBatchTimeout, MaxOutputTokens: ai.MaxOutputTokens})
			usage.Input += u.Input
			usage.Output += u.Output
			if err != nil {
				return nil, usage, completed, spentBound, err
			}
			items, err := decodeCandidates(raw, n, in, chunks)
			if err != nil {
				var sourceError *questionSourceError
				deadline, bounded := ctx.Deadline()
				if retriesLeft > 0 && errors.As(err, &sourceError) && ctx.Err() == nil && (!bounded || time.Until(deadline) >= questionSourceRetryMinTime) {
					retriesLeft--
					slog.InfoContext(ctx, "Retrying AI question batch after source validation", "completed_batches", completed, "quantity", n)
					prompt += questionSourceRetryInstruction
					continue
				}
				return nil, usage, completed, spentBound, err
			}
			for _, q := range items {
				key := strings.ToLower(ai.Normalize(q.Content))
				for _, prev := range excluded {
					if key == strings.ToLower(ai.Normalize(prev)) {
						return nil, usage, completed, spentBound, invalidQuestionOutput("excluded_question")
					}
				}
				excluded = append(excluded, q.Content)
			}
			all = append(all, items...)
			completed++
			break
		}
	}
	return all, usage, completed, spentBound, nil
}
