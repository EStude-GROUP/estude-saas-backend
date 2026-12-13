package studycoach

import (
	"context"
	"encoding/json"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"golang.org/x/text/unicode/norm"
	"gorm.io/gorm"
	"math"
	"sort"
	"strings"
	"time"
	"unicode"
)

type QuizQuestion struct {
	Question
	ID         uuid.UUID   `json:"id"`
	ConceptIDs []uuid.UUID `json:"conceptIds"`
}
type Answer struct {
	QuestionID            uuid.UUID `json:"questionId"`
	SelectedOptionIndexes []int     `json:"selectedOptionIndexes"`
	TextAnswer            *string   `json:"textAnswer"`
	AnsweredAt            time.Time `json:"answeredAt"`
	ResponseTimeMs        int64     `json:"responseTimeMs"`
}
type Attempt struct {
	ID          uuid.UUID
	OwnerID     uuid.UUID
	BundleID    uuid.UUID
	MaterialID  uuid.UUID
	Status      string
	Questions   []QuizQuestion  `gorm:"serializer:json;type:jsonb"`
	Answers     []Answer        `gorm:"serializer:json;type:jsonb"`
	Result      json.RawMessage `gorm:"type:jsonb"`
	StartedAt   time.Time
	SubmittedAt *time.Time
	UpdatedAt   time.Time
}

func (Attempt) TableName() string { return "study_quiz_attempts" }
func quizQuestions(row BundleRow, b Bundle) []QuizQuestion {
	out := []QuizQuestion{}
	for i, q := range b.Questions {
		cs := []uuid.UUID{}
		for _, c := range q.ConceptStableKeys {
			cs = append(cs, stableID(row.ID, "concept", c))
		}
		out = append(out, QuizQuestion{q, stableID(row.ID, "question", stringID(i)), cs})
	}
	return out
}
func options(q Question) []map[string]string {
	out := []map[string]string{}
	if q.Type == "FILL_BLANK" {
		return out
	}
	for i, o := range q.Options {
		out = append(out, map[string]string{"id": stringID(i), "label": string(rune('A' + i)), "text": o})
	}
	return out
}
func publicQuestion(q QuizQuestion, order int) map[string]any {
	return map[string]any{"questionId": q.ID, "order": order, "type": q.Type, "content": q.Stem, "options": options(q.Question), "score": 1, "maxScore": 1, "conceptIds": q.ConceptIDs, "sourceReferences": q.SourceReferences, "difficulty": q.Difficulty}
}
func attemptView(a Attempt, m Material) map[string]any {
	if a.Status == "SUBMITTED" {
		var out map[string]any
		_ = json.Unmarshal(a.Result, &out)
		if rows, ok := out["questions"].([]any); ok {
			for _, item := range rows {
				row, ok := item.(map[string]any)
				if !ok {
					continue
				}
				for _, q := range a.Questions {
					if row["questionId"] == q.ID.String() {
						row["explanation"] = q.Explanation
						answer, answered := Answer{}, false
						for _, saved := range a.Answers {
							if saved.QuestionID == q.ID {
								answer, answered = saved, true
								break
							}
						}
						row["answerFeedback"] = quizAnswerFeedback(q, answer, answered)
						row["sourceReferences"] = q.SourceReferences
						row["correctOptionIndexes"] = q.CorrectOptionIndexes
					}
				}
			}
		}
		return out
	}
	answered := map[uuid.UUID]bool{}
	for _, v := range a.Answers {
		answered[v.QuestionID] = true
	}
	qs := []any{}
	current := 0
	found := false
	for i, q := range a.Questions {
		v := publicQuestion(q, i+1)
		v["answerState"] = "UNANSWERED"
		if answered[q.ID] {
			v["answerState"] = "ANSWERED"
		} else if !found {
			current = i
			found = true
		}
		qs = append(qs, v)
	}
	return map[string]any{"attemptId": a.ID, "examId": a.BundleID, "status": "IN_PROGRESS", "title": m.Title, "documentId": m.ID, "startedAt": a.StartedAt, "totalQuestions": len(a.Questions), "answeredCount": len(a.Answers), "unansweredCount": len(a.Questions) - len(a.Answers), "currentQuestionIndex": current, "questions": qs, "answers": a.Answers}
}
func (s *Service) Quizzes(ctx context.Context, t tenancy.Tenant, p identity.Principal, document uuid.UUID, history bool) (any, error) {
	var out any
	e := s.within(ctx, t, p, "study.read", func(tx *gorm.DB, p identity.Principal) error {
		if history {
			rows := []Attempt{}
			q := tx.Where("owner_id=? AND status='SUBMITTED'", p.User.ID)
			if document != uuid.Nil {
				if _, e := materialTx(tx, p.User.ID, document); e != nil {
					return e
				}
				q = q.Where("material_id=?", document)
			}
			if e := q.Order("submitted_at DESC,id").Limit(100).Find(&rows).Error; e != nil {
				return e
			}
			items := []any{}
			for _, a := range rows {
				m, e := materialTx(tx, p.User.ID, a.MaterialID)
				if e == gorm.ErrRecordNotFound {
					continue
				}
				if e != nil {
					return e
				}
				var result map[string]any
				if e = json.Unmarshal(a.Result, &result); e != nil {
					return e
				}
				result["document"] = map[string]any{"id": m.ID, "name": m.Title}
				items = append(items, result)
			}
			out = map[string]any{"items": items, "total": len(items)}
			return nil
		}
		bundles, e := bundlesTx(tx, p.User.ID, document)
		if e != nil {
			return e
		}
		items := []any{}
		for _, b := range bundles {
			var active Attempt
			var activeID any
			e = tx.Where("owner_id=? AND bundle_id=? AND status='IN_PROGRESS'", p.User.ID, b.Row.ID).Take(&active).Error
			if e == nil {
				activeID = active.ID
			} else if e != gorm.ErrRecordNotFound {
				return e
			}
			sub, e := academic.ContentSubjectTx(tx, b.Material.SubjectID)
			if e != nil {
				return e
			}
			name := sub.VietnameseName
			if name == "" {
				name = sub.Name
			}
			items = append(items, map[string]any{"id": b.Row.ID, "title": b.Material.Title, "description": b.Bundle.KnowledgeMap.Summary, "subject": map[string]any{"id": sub.ID, "name": name}, "document": map[string]any{"id": b.Material.ID, "name": b.Material.Title}, "availableQuestionCount": len(b.Bundle.Questions), "activeAttemptId": activeID})
		}
		out = map[string]any{"items": items, "total": len(items)}
		return nil
	})
	return out, e
}
func quizTx(tx *gorm.DB, owner, exam uuid.UUID) (Material, BundleRow, Bundle, error) {
	var row BundleRow
	var b Bundle
	e := tx.Where("id=? AND owner_id=?", exam, owner).Take(&row).Error
	if e != nil {
		return Material{}, row, b, e
	}
	return bundleTx(tx, owner, row.MaterialID)
}
func (s *Service) Export(ctx context.Context, t tenancy.Tenant, p identity.Principal, exam uuid.UUID) (any, error) {
	var out any
	e := s.within(ctx, t, p, "study.read", func(tx *gorm.DB, p identity.Principal) error {
		m, row, b, e := quizTx(tx, p.User.ID, exam)
		if e != nil {
			return e
		}
		items := []any{}
		for i, q := range quizQuestions(row, b) {
			items = append(items, publicQuestion(q, i+1))
		}
		out = map[string]any{"examId": row.ID, "title": m.Title, "documentId": m.ID, "exportedAt": time.Now().UTC(), "questions": items}
		return nil
	})
	return out, e
}
func (s *Service) Start(ctx context.Context, t tenancy.Tenant, p identity.Principal, exam uuid.UUID, key string) (map[string]any, error) {
	var out map[string]any
	e := s.within(ctx, t, p, "study.create", func(tx *gorm.DB, p identity.Principal) error {
		var replay bool
		var e error
		out, replay, e = eventReplay(tx, p.User.ID, key, "QUIZ_STARTED", exam)
		if e != nil || replay {
			return e
		}
		m, row, b, e := quizTx(tx, p.User.ID, exam)
		if e != nil {
			return e
		}
		var a Attempt
		e = tx.Where("owner_id=? AND bundle_id=? AND status='IN_PROGRESS'", p.User.ID, exam).Take(&a).Error
		if e != nil && e != gorm.ErrRecordNotFound {
			return e
		}
		if e == gorm.ErrRecordNotFound {
			id := uuid.New()
			qs := quizQuestions(row, b)
			previous := []Attempt{}
			if e = tx.Where("owner_id=? AND material_id=? AND status='SUBMITTED'", p.User.ID, m.ID).Order("submitted_at DESC").Limit(100).Find(&previous).Error; e != nil {
				return e
			}
			exposure := quizExposure(previous)
			masters := []masteryRow{}
			if e = tx.Where("owner_id=? AND bundle_id=?", p.User.ID, row.ID).Find(&masters).Error; e != nil {
				return e
			}
			scores := map[uuid.UUID]masteryRow{}
			for _, v := range masters {
				scores[v.ConceptID] = v
			}
			priority := func(q QuizQuestion) (int, float64, int) {
				rank, score, distance := 9, 1.0, 3
				for _, cid := range q.ConceptIDs {
					v := scores[cid]
					state, target, s := masteryState(v.CorrectEvidence, v.IncorrectEvidence)
					r := map[string]int{"NEEDS_SUPPORT": 0, "NEW": 1, "DEVELOPING": 2, "PROFICIENT": 3, "STRONG": 4}[state]
					if r < rank || r == rank && s < score {
						rank = r
						score = s
						levels := map[string]int{"EASY": 0, "MEDIUM": 1, "HARD": 2}
						distance = levels[q.Difficulty] - levels[target]
						if distance < 0 {
							distance = -distance
						}
					}
				}
				return rank, score, distance
			}
			sort.SliceStable(qs, func(i, j int) bool {
				if order := compareExposure(exposure[qs[i].ID], exposure[qs[j].ID]); order != 0 {
					return order < 0
				}
				ri, si, di := priority(qs[i])
				rj, sj, dj := priority(qs[j])
				if ri != rj {
					return ri < rj
				}
				if si != sj {
					return si < sj
				}
				if di != dj {
					return di < dj
				}
				return stableID(id, "order", qs[i].ID.String()).String() < stableID(id, "order", qs[j].ID.String()).String()
			})
			now := time.Now().UTC()
			a = Attempt{ID: id, OwnerID: p.User.ID, BundleID: row.ID, MaterialID: m.ID, Status: "IN_PROGRESS", Questions: qs[:min(len(qs), 30)], Answers: []Answer{}, StartedAt: now, UpdatedAt: now}
			if e = tx.Create(&a).Error; e != nil {
				return e
			}
		}
		out = attemptView(a, m)
		out["idempotentReplay"] = false
		return saveEvent(tx, p.User.ID, m.ID, key, "QUIZ_STARTED", exam, out, uuid.New())
	})
	return out, e
}
func getAttempt(tx *gorm.DB, owner, id uuid.UUID) (Attempt, Material, error) {
	var a Attempt
	e := tx.Where("id=? AND owner_id=?", id, owner).Take(&a).Error
	if e != nil {
		return a, Material{}, e
	}
	m, e := materialTx(tx, owner, a.MaterialID)
	return a, m, e
}
func (s *Service) Attempt(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, resultOnly bool) (any, error) {
	var out any
	e := s.within(ctx, t, p, "study.read", func(tx *gorm.DB, p identity.Principal) error {
		a, m, e := getAttempt(tx, p.User.ID, id)
		if e != nil {
			return e
		}
		if resultOnly && a.Status != "SUBMITTED" {
			return conflict("Chưa nộp bài ôn tập")
		}
		out = attemptView(a, m)
		return nil
	})
	return out, e
}

type AnswerInput struct {
	QuestionID            uuid.UUID `json:"questionId"`
	SelectedOptionIndexes []int     `json:"selectedOptionIndexes"`
	TextAnswer            *string   `json:"textAnswer"`
	ClientEventID         string    `json:"clientEventId"`
}

func (s *Service) Answer(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, in AnswerInput) (map[string]any, error) {
	var out map[string]any
	input := struct {
		Attempt uuid.UUID
		Answer  AnswerInput
	}{id, in}
	e := s.within(ctx, t, p, "study.submit", func(tx *gorm.DB, p identity.Principal) error {
		var replay bool
		var e error
		out, replay, e = eventReplay(tx, p.User.ID, in.ClientEventID, "QUIZ_ANSWERED", input)
		if e != nil || replay {
			return e
		}
		a, m, e := getAttempt(tx, p.User.ID, id)
		if e != nil {
			return e
		}
		if a.Status != "IN_PROGRESS" {
			return conflict("Bài ôn tập đã nộp")
		}
		var q *QuizQuestion
		for i := range a.Questions {
			if a.Questions[i].ID == in.QuestionID {
				q = &a.Questions[i]
				break
			}
		}
		if q == nil {
			return gorm.ErrRecordNotFound
		}
		clearing := len(in.SelectedOptionIndexes) == 0 && (in.TextAnswer == nil || strings.TrimSpace(*in.TextAnswer) == "")
		if !clearing && q.Type == "FILL_BLANK" {
			if in.TextAnswer == nil || !text(*in.TextAnswer, 1, 500) || len(in.SelectedOptionIndexes) != 0 {
				return invalid("Nhập đáp án văn bản")
			}
		} else if !clearing {
			if in.TextAnswer != nil || len(in.SelectedOptionIndexes) < 1 || len(in.SelectedOptionIndexes) > len(q.Options) {
				return invalid("Chọn đáp án hợp lệ")
			}
			seen := map[int]bool{}
			for _, i := range in.SelectedOptionIndexes {
				if i < 0 || i >= len(q.Options) || seen[i] {
					return invalid("Lựa chọn không hợp lệ hoặc trùng")
				}
				seen[i] = true
			}
			if q.Type != "MULTIPLE_CHOICE" && len(in.SelectedOptionIndexes) != 1 {
				return invalid("Chỉ chọn một đáp án")
			}
		}
		now := time.Now().UTC()
		answer := Answer{QuestionID: q.ID, SelectedOptionIndexes: in.SelectedOptionIndexes, TextAnswer: in.TextAnswer, AnsweredAt: now, ResponseTimeMs: max(0, now.Sub(a.UpdatedAt).Milliseconds())}
		if answer.SelectedOptionIndexes == nil {
			answer.SelectedOptionIndexes = []int{}
		}
		if clearing {
			a.Answers = removeAnswer(a.Answers, q.ID)
			answer.SelectedOptionIndexes = []int{}
			answer.TextAnswer = nil
		}
		replaced := clearing
		for i := range a.Answers {
			if !clearing && a.Answers[i].QuestionID == q.ID {
				a.Answers[i] = answer
				replaced = true
				break
			}
		}
		if !replaced {
			a.Answers = append(a.Answers, answer)
		}
		raw, _ := json.Marshal(a.Answers)
		if e = tx.Model(&a).Updates(map[string]any{"answers": json.RawMessage(raw), "updated_at": now}).Error; e != nil {
			return e
		}
		out = map[string]any{"attemptId": a.ID, "examId": a.BundleID, "questionId": q.ID, "cleared": clearing, "selectedOptionIndexes": answer.SelectedOptionIndexes, "textAnswer": answer.TextAnswer, "answeredAt": now, "responseTimeMs": answer.ResponseTimeMs, "idempotentReplay": false, "progress": map[string]any{"answeredCount": len(a.Answers), "totalQuestions": len(a.Questions)}}
		return saveEvent(tx, p.User.ID, m.ID, in.ClientEventID, "QUIZ_ANSWERED", input, out, uuid.New())
	})
	return out, e
}
func normalizeAnswer(s string) string {
	value := strings.TrimRight(strings.ToLower(ai.Normalize(norm.NFKC.String(s))), ".,;:!?")
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.M, r) {
			return -1
		}
		if r == 'đ' {
			return 'd'
		}
		return r
	}, norm.NFD.String(value))
}
func isCorrect(q QuizQuestion, a Answer) bool {
	if q.Type == "FILL_BLANK" {
		if a.TextAnswer == nil {
			return false
		}
		key := normalizeAnswer(*a.TextAnswer)
		for _, s := range q.Options {
			if key == normalizeAnswer(s) {
				return true
			}
		}
		return false
	}
	if len(a.SelectedOptionIndexes) != len(q.CorrectOptionIndexes) {
		return false
	}
	want := map[int]bool{}
	for _, i := range q.CorrectOptionIndexes {
		want[i] = true
	}
	for _, i := range a.SelectedOptionIndexes {
		if !want[i] {
			return false
		}
	}
	return true
}
func (s *Service) Submit(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, key string) (map[string]any, error) {
	var out map[string]any
	e := s.within(ctx, t, p, "study.submit", func(tx *gorm.DB, p identity.Principal) error {
		var replay bool
		var e error
		out, replay, e = eventReplay(tx, p.User.ID, key, "QUIZ_SUBMITTED", id)
		if e != nil || replay {
			return e
		}
		a, m, e := getAttempt(tx, p.User.ID, id)
		if e != nil {
			return e
		}
		if a.Status == "SUBMITTED" {
			out = attemptView(a, m)
			out["idempotentReplay"] = true
			return nil
		}
		answers := map[uuid.UUID]Answer{}
		for _, v := range a.Answers {
			answers[v.QuestionID] = v
		}
		correct, incorrect, unanswered := 0, 0, 0
		rows := []any{}
		for i, q := range a.Questions {
			answer, ok := answers[q.ID]
			right := ok && isCorrect(q, answer)
			score := 0
			if !ok {
				unanswered++
			} else if right {
				correct++
				score = 1
			} else {
				incorrect++
			}
			if ok {
				if e = applyMasteryTx(tx, p.User.ID, a.BundleID, q.ConceptIDs, right); e != nil {
					return e
				}
			}
			accepted := []string{}
			for _, index := range q.CorrectOptionIndexes {
				accepted = append(accepted, q.Options[index])
			}
			if answer.SelectedOptionIndexes == nil {
				answer.SelectedOptionIndexes = []int{}
			}
			rows = append(rows, map[string]any{"questionId": q.ID, "order": i + 1, "isCorrect": right, "selectedOptionIndexes": answer.SelectedOptionIndexes, "textAnswer": answer.TextAnswer, "correctAnswers": accepted, "score": score, "maxScore": 1, "type": q.Type, "content": q.Stem, "options": options(q.Question), "conceptIds": q.ConceptIDs, "explanation": q.Explanation, "answerFeedback": quizAnswerFeedback(q, answer, ok), "sourceReferences": q.SourceReferences, "correctOptionIndexes": q.CorrectOptionIndexes})
		}
		now := time.Now().UTC()
		out = map[string]any{"attemptId": a.ID, "examId": a.BundleID, "status": "SUBMITTED", "title": m.Title, "submittedAt": now, "durationSeconds": max(0, int(now.Sub(a.StartedAt).Seconds())), "idempotentReplay": false, "totalQuestions": len(a.Questions), "answeredCount": len(a.Answers), "correctCount": correct, "incorrectCount": incorrect, "unansweredCount": unanswered, "percentage": math.Round(float64(correct)*10000/float64(len(a.Questions))) / 100, "score": correct, "maxScore": len(a.Questions), "questions": rows}
		result, _ := json.Marshal(out)
		if e = tx.Model(&a).Updates(map[string]any{"status": "SUBMITTED", "result": json.RawMessage(result), "submitted_at": now, "updated_at": now}).Error; e != nil {
			return e
		}
		return saveEvent(tx, p.User.ID, m.ID, key, "QUIZ_SUBMITTED", id, out, uuid.New())
	})
	return out, e
}
