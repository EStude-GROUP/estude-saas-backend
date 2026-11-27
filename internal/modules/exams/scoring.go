package exams

import (
	"github.com/EStude-IUH/estude-backend/internal/modules/gradebook"
	"github.com/EStude-IUH/estude-backend/internal/modules/questionbank"
	"math"
	"sort"
	"strings"
)

func equalIDs(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	aa := append([]string{}, a...)
	bb := append([]string{}, b...)
	sort.Strings(aa)
	sort.Strings(bb)
	for i := range aa {
		if aa[i] != bb[i] {
			return false
		}
	}
	return true
}
func scoreQuestions(qs []Question, answers []Answer, manual []ManualGrade) (float64, int, bool, error) {
	total, included, earned := 0.0, 0.0, 0.0
	correct := 0
	pending := false
	for _, q := range qs {
		total += q.Points
		if q.FaultPolicy == "EXCLUDE" {
			continue
		}
		included += q.Points
		if q.FaultPolicy == "FULL_CREDIT" {
			earned += q.Points
			continue
		}
		if q.Type == "ESSAY" {
			found := false
			for _, g := range manual {
				if g.QuestionID == q.QuestionID {
					if !gradebook.ValidScore(g.Score, q.Points) {
						return 0, 0, false, invalid("Điểm tự luận không hợp lệ")
					}
					earned += g.Score
					found = true
					break
				}
			}
			pending = pending || !found
			continue
		}
		for _, a := range answers {
			if a.QuestionID != q.QuestionID {
				continue
			}
			got := QuestionScore(q, a)
			earned += got
			if got >= q.Points {
				correct++
			}
			break
		}
	}
	if total <= 0 || included <= 0 || math.IsNaN(earned) {
		return 0, 0, false, conflict("Snapshot/thang điểm không hợp lệ")
	}
	score, e := gradebook.Normalize(earned, included, total)
	return score, correct, pending, e
}

// QuestionScore returns the points one answer earns on an objective question.
// "Đúng/Sai" sets use the official partial-credit scale; short answers are all or nothing.
func QuestionScore(q Question, a Answer) float64 {
	switch q.Type {
	case "TRUE_FALSE_SET":
		truth := map[string]bool{}
		for _, id := range q.CorrectOptionIDs {
			truth[id] = true
		}
		judged := map[string]bool{}
		right := 0
		for _, id := range a.SelectedOptionIDs {
			judged[id] = true
			if truth[id] {
				right++
			}
		}
		for _, id := range a.FalseOptionIDs {
			if judged[id] {
				continue
			}
			judged[id] = true
			if !truth[id] {
				right++
			}
		}
		return q.Points * questionbank.TrueFalseSetRatio(right)
	case "SHORT_ANSWER":
		for _, accepted := range q.CorrectOptionIDs {
			if questionbank.ShortAnswerMatches(a.EssayText, accepted) {
				return q.Points
			}
		}
		return 0
	}
	if equalIDs(a.SelectedOptionIDs, q.CorrectOptionIDs) {
		return q.Points
	}
	return 0
}

// fullyCorrect is the "answered this question completely right" test used by reports.
func fullyCorrect(q Question, a Answer) bool {
	if q.Type == "TRUE_FALSE_SET" || q.Type == "SHORT_ANSWER" {
		return q.Points > 0 && QuestionScore(q, a) >= q.Points
	}
	return equalIDs(a.SelectedOptionIDs, q.CorrectOptionIDs)
}

func validateAnswer(a *Answer, q Question) error {
	if a.SelectedOptionIDs == nil || len(a.SelectedOptionIDs) > 100 || len(a.FalseOptionIDs) > 100 || len([]rune(a.EssayText)) > 20000 || len(a.ClientEventID) > 128 || a.ClientSequence != nil && *a.ClientSequence < 0 || a.ResponseTimeMs != nil && (*a.ResponseTimeMs < 0 || *a.ResponseTimeMs > 86400000) || a.ChangeCount != nil && (*a.ChangeCount < 0 || *a.ChangeCount > 10000) {
		return invalid("Câu trả lời/telemetry không hợp lệ")
	}
	if q.Type == "ESSAY" {
		if len(a.SelectedOptionIDs) > 0 {
			return invalid("Tự luận không nhận lựa chọn")
		}
		return nil
	}
	if q.Type == "SHORT_ANSWER" {
		a.EssayText = strings.TrimSpace(a.EssayText)
		if len(a.SelectedOptionIDs) > 0 || len(a.FalseOptionIDs) > 0 || len([]rune(a.EssayText)) > 20 {
			return invalid("Câu trả lời ngắn không hợp lệ")
		}
		return nil
	}
	a.EssayText = ""
	if q.Type == "TRUE_FALSE_SET" {
		allowed := map[string]bool{}
		for _, o := range q.Options {
			allowed[o.ID] = true
		}
		seen := map[string]bool{}
		for _, id := range append(append([]string{}, a.SelectedOptionIDs...), a.FalseOptionIDs...) {
			if !allowed[id] || seen[id] {
				return invalid("Mệnh đề sai hoặc được chọn hai lần")
			}
			seen[id] = true
		}
		return nil
	}
	if len(a.FalseOptionIDs) > 0 {
		return invalid("Câu này không nhận đáp án Sai theo từng mệnh đề")
	}
	if q.Type != "MULTIPLE_CHOICE" && len(a.SelectedOptionIDs) > 1 {
		return invalid("Chỉ được chọn một đáp án")
	}
	allowed := map[string]bool{}
	for _, o := range q.Options {
		allowed[o.ID] = true
	}
	seen := map[string]bool{}
	for _, id := range a.SelectedOptionIDs {
		if !allowed[id] || seen[id] {
			return invalid("Lựa chọn sai hoặc trùng")
		}
		seen[id] = true
	}
	return nil
}
func bestAttempt(rows []Attempt) *Attempt {
	var best *Attempt
	for i := range rows {
		a := &rows[i]
		if a.Status != "SUBMITTED" || a.GradingStatus != "FINALIZED" || a.Score == nil || !gradebook.ValidScore(*a.Score, a.MaxScore) {
			continue
		}
		if best == nil || *a.Score/a.MaxScore > *best.Score/best.MaxScore || *a.Score/a.MaxScore == *best.Score/best.MaxScore && (a.SubmittedAt.After(*best.SubmittedAt) || a.SubmittedAt.Equal(*best.SubmittedAt) && a.ID.String() > best.ID.String()) {
			best = a
		}
	}
	return best
}
