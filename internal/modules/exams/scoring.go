package exams

import (
	"github.com/EStude-IUH/estude-backend/internal/modules/gradebook"
	"math"
	"sort"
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
			if a.QuestionID == q.QuestionID && equalIDs(a.SelectedOptionIDs, q.CorrectOptionIDs) {
				earned += q.Points
				correct++
				break
			}
		}
	}
	if total <= 0 || included <= 0 || math.IsNaN(earned) {
		return 0, 0, false, conflict("Snapshot/thang điểm không hợp lệ")
	}
	score, e := gradebook.Normalize(earned, included, total)
	return score, correct, pending, e
}
func validateAnswer(a *Answer, q Question) error {
	if a.SelectedOptionIDs == nil || len(a.SelectedOptionIDs) > 100 || len([]rune(a.EssayText)) > 20000 || len(a.ClientEventID) > 128 || a.ClientSequence != nil && *a.ClientSequence < 0 || a.ResponseTimeMs != nil && (*a.ResponseTimeMs < 0 || *a.ResponseTimeMs > 86400000) || a.ChangeCount != nil && (*a.ChangeCount < 0 || *a.ChangeCount > 10000) {
		return invalid("Câu trả lời/telemetry không hợp lệ")
	}
	if q.Type == "ESSAY" {
		if len(a.SelectedOptionIDs) > 0 {
			return invalid("Tự luận không nhận lựa chọn")
		}
		return nil
	}
	a.EssayText = ""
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
