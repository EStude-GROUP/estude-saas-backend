package exams

import (
	"sort"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// QuestionOutcome is how students did on one bank question across several exams, counting each
// student's best finalized attempt per exam. Essays and questions excused by a fault policy are
// not scorable and are left out.
type QuestionOutcome struct {
	QuestionID    uuid.UUID
	Content       string
	Type          string
	Opportunities int
	Correct       int
	Exams         int
	// WrongOptionID is the wrong choice picked most often (choice questions only).
	WrongOptionID    string
	WrongOptionLabel string
	WrongOptionCount int
}

// QuestionOutcomesTx reads attempts only; it never finalizes or changes anything.
func QuestionOutcomesTx(tx *gorm.DB, examIDs []uuid.UUID) ([]QuestionOutcome, error) {
	if len(examIDs) == 0 {
		return nil, nil
	}
	var attempts []Attempt
	if e := tx.Where("exam_id IN ? AND status='SUBMITTED' AND grading_status='FINALIZED'", examIDs).Find(&attempts).Error; e != nil {
		return nil, e
	}
	type key struct{ exam, student uuid.UUID }
	byStudent := map[key][]Attempt{}
	for _, a := range attempts {
		k := key{a.ExamID, a.StudentID}
		byStudent[k] = append(byStudent[k], a)
	}
	type tally struct {
		QuestionOutcome
		exams  map[uuid.UUID]bool
		wrong  map[string]int
		labels map[string]string
	}
	tallies := map[uuid.UUID]*tally{}
	for _, own := range byStudent {
		best := bestAttempt(own)
		if best == nil {
			continue
		}
		snapshots, e := decodeQuestions(best.QuestionSnapshot)
		if e != nil {
			return nil, e
		}
		for _, q := range snapshots {
			if q.Type == "ESSAY" || q.FaultPolicy != "" {
				continue
			}
			t := tallies[q.QuestionID]
			if t == nil {
				t = &tally{QuestionOutcome: QuestionOutcome{QuestionID: q.QuestionID, Type: q.Type}, exams: map[uuid.UUID]bool{}, wrong: map[string]int{}, labels: map[string]string{}}
				tallies[q.QuestionID] = t
			}
			if t.Content == "" {
				t.Content = strings.TrimSpace(q.Content)
			}
			t.exams[best.ExamID] = true
			t.Opportunities++
			answer := answerFor(*best, q.QuestionID)
			if fullyCorrect(q, answer) {
				t.Correct++
				continue
			}
			if q.Type == "SINGLE_CHOICE" || q.Type == "MULTIPLE_CHOICE" || q.Type == "TRUE_FALSE" {
				for _, option := range q.Options {
					t.labels[option.ID] = option.Label
				}
				for _, id := range answer.SelectedOptionIDs {
					if !containsString(q.CorrectOptionIDs, id) {
						t.wrong[id]++
					}
				}
			}
		}
	}
	out := make([]QuestionOutcome, 0, len(tallies))
	for _, t := range tallies {
		t.Exams = len(t.exams)
		for id, n := range t.wrong {
			if n > t.WrongOptionCount || n == t.WrongOptionCount && id < t.WrongOptionID {
				t.WrongOptionID, t.WrongOptionCount, t.WrongOptionLabel = id, n, t.labels[id]
			}
		}
		out = append(out, t.QuestionOutcome)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].QuestionID.String() < out[j].QuestionID.String() })
	return out, nil
}

func containsString(list []string, v string) bool {
	for _, item := range list {
		if item == v {
			return true
		}
	}
	return false
}
