package learning

import (
	"fmt"
	"strings"

	"github.com/EStude-IUH/estude-backend/internal/modules/exams"
)

func judgement(a *exams.Answer, id string) string {
	if a != nil {
		for _, v := range a.SelectedOptionIDs {
			if v == id {
				return "Đúng"
			}
		}
		for _, v := range a.FalseOptionIDs {
			if v == id {
				return "Sai"
			}
		}
	}
	return "Bỏ trống"
}

func answerFor(q Question, answers []exams.Answer) *exams.Answer {
	for i := range answers {
		if answers[i].QuestionID == q.QuestionID {
			return &answers[i]
		}
	}
	return nil
}

// correctAnswerLines describes the answer key in words, for review screens and study prompts.
// Đúng/Sai sets list every statement with its verdict; short answers list the accepted numbers.
func correctAnswerLines(q Question) []string {
	switch q.Type {
	case "TRUE_FALSE_SET":
		truth := map[string]bool{}
		for _, id := range q.CorrectOptionIDs {
			truth[id] = true
		}
		out := []string{}
		for _, o := range q.Options {
			verdict := "Sai"
			if truth[o.ID] {
				verdict = "Đúng"
			}
			out = append(out, fmt.Sprintf("%s) %s → %s", o.Label, clip(o.Text, 160), verdict))
		}
		return out
	case "SHORT_ANSWER":
		return append([]string{}, q.CorrectOptionIDs...)
	}
	return optionTexts(q, q.CorrectOptionIDs)
}

// studentAnswerLines describes what the student gave, in the same shape as correctAnswerLines.
func studentAnswerLines(q Question, answers []exams.Answer) []string {
	a := answerFor(q, answers)
	switch q.Type {
	case "TRUE_FALSE_SET":
		out := []string{}
		for _, o := range q.Options {
			out = append(out, fmt.Sprintf("%s) %s → %s", o.Label, clip(o.Text, 160), judgement(a, o.ID)))
		}
		return out
	case "SHORT_ANSWER":
		if a == nil || strings.TrimSpace(a.EssayText) == "" {
			return []string{}
		}
		return []string{strings.TrimSpace(a.EssayText)}
	}
	return optionTexts(q, selectedIDs(q, answers))
}
