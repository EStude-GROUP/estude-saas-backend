package studycoach

import (
	"context"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"math"
	"time"
)

type masteryRow struct {
	OwnerID           uuid.UUID
	ConceptID         uuid.UUID
	BundleID          uuid.UUID
	CorrectEvidence   float64
	IncorrectEvidence float64
	UpdatedAt         time.Time
}

func (masteryRow) TableName() string { return "study_concept_masteries" }

type Mastery struct {
	ConceptID         uuid.UUID `json:"conceptId"`
	ConceptName       string    `json:"conceptName"`
	TopicID           uuid.UUID `json:"topicId"`
	DocumentID        uuid.UUID `json:"documentId"`
	MasteryScore      float64   `json:"masteryScore"`
	EvidenceCount     float64   `json:"evidenceCount"`
	CorrectEvidence   float64   `json:"correctEvidence"`
	IncorrectEvidence float64   `json:"incorrectEvidence"`
	State             string    `json:"state"`
	TargetDifficulty  string    `json:"targetDifficulty"`
	UpdatedAt         time.Time `json:"updatedAt"`
}

func masteryState(correct, incorrect float64) (state, target string, score float64) {
	score = (1 + correct) / (2 + correct + incorrect)
	state = "NEW"
	if correct+incorrect >= 3-1e-9 {
		switch {
		case score < 0.6:
			state = "NEEDS_SUPPORT"
		case score < 0.75:
			state = "DEVELOPING"
		case score < 0.9:
			state = "PROFICIENT"
		default:
			state = "STRONG"
		}
	}
	target = "EASY"
	if state == "DEVELOPING" || state == "PROFICIENT" {
		target = "MEDIUM"
	}
	if state == "STRONG" {
		target = "HARD"
	}
	return
}
func applyMasteryTx(tx *gorm.DB, owner, bundle uuid.UUID, concepts []uuid.UUID, correct bool) error {
	if len(concepts) == 0 {
		return invalid("Câu hỏi thiếu khái niệm")
	}
	weight := 1 / float64(len(concepts))
	yes, no := 0.0, 0.0
	if correct {
		yes = weight
	} else {
		no = weight
	}
	for _, id := range concepts {
		if e := tx.Exec("INSERT INTO study_concept_masteries(owner_id,concept_id,bundle_id,correct_evidence,incorrect_evidence) VALUES(?,?,?,?,?) ON CONFLICT(owner_id,concept_id) DO UPDATE SET correct_evidence=study_concept_masteries.correct_evidence+EXCLUDED.correct_evidence,incorrect_evidence=study_concept_masteries.incorrect_evidence+EXCLUDED.incorrect_evidence,updated_at=now()", owner, id, bundle, yes, no).Error; e != nil {
			return e
		}
	}
	return nil
}

type MasteryFilters struct {
	DocumentID, TopicID, ConceptID uuid.UUID
	State                          string
}

func masteriesTx(tx *gorm.DB, owner uuid.UUID, f MasteryFilters) ([]Mastery, map[string]int64, error) {
	if f.State != "" && !map[string]bool{"NEW": true, "NEEDS_SUPPORT": true, "DEVELOPING": true, "PROFICIENT": true, "STRONG": true}[f.State] {
		return nil, nil, invalid("Trạng thái mastery không hợp lệ")
	}
	bundles, e := bundlesTx(tx, owner, f.DocumentID)
	if e != nil {
		return nil, nil, e
	}
	rows := []masteryRow{}
	if e = tx.Where("owner_id=?", owner).Limit(3000).Find(&rows).Error; e != nil {
		return nil, nil, e
	}
	byID := map[uuid.UUID]masteryRow{}
	for _, r := range rows {
		byID[r.ConceptID] = r
	}
	out := []Mastery{}
	for _, b := range bundles {
		for _, c := range b.Bundle.Concepts {
			cid := stableID(b.Row.ID, "concept", c.StableKey)
			tid := stableID(b.Row.ID, "topic", c.TopicStableKey)
			if f.ConceptID != uuid.Nil && f.ConceptID != cid || f.TopicID != uuid.Nil && f.TopicID != tid {
				continue
			}
			row, ok := byID[cid]
			if !ok {
				row.UpdatedAt = b.Row.CreatedAt
			}
			state, target, score := masteryState(row.CorrectEvidence, row.IncorrectEvidence)
			if f.State != "" && f.State != state {
				continue
			}
			out = append(out, Mastery{cid, c.Title, tid, b.Material.ID, score, row.CorrectEvidence + row.IncorrectEvidence, row.CorrectEvidence, row.IncorrectEvidence, state, target, row.UpdatedAt})
		}
	}
	activity := map[string]int64{"flashcardReviewCount": 0, "quizAnswerCount": 0, "flashcardSessionCount": 0, "quizCompletionCount": 0, "totalCompletedSessions": 0, "totalActivityCount": 0}
	var counts []struct {
		Kind  string
		Total int64
	}
	q := tx.Model(&Event{}).Select("kind,count(*) AS total").Where("owner_id=?", owner)
	if f.DocumentID != uuid.Nil {
		q = q.Where("material_id=?", f.DocumentID)
	}
	if e = q.Group("kind").Scan(&counts).Error; e != nil {
		return nil, nil, e
	}
	for _, c := range counts {
		key := map[string]string{"FLASHCARD_REVIEWED": "flashcardReviewCount", "QUIZ_ANSWERED": "quizAnswerCount", "FLASHCARD_SESSION_COMPLETED": "flashcardSessionCount", "QUIZ_SUBMITTED": "quizCompletionCount"}[c.Kind]
		if key != "" {
			activity[key] = c.Total
			activity["totalActivityCount"] += c.Total
		}
	}
	activity["totalCompletedSessions"] = activity["flashcardSessionCount"] + activity["quizCompletionCount"]
	return out, activity, nil
}
func (s *Service) Mastery(ctx context.Context, t tenancy.Tenant, p identity.Principal, f MasteryFilters, single bool) (any, error) {
	var out any
	e := s.within(ctx, t, p, "study.read", func(tx *gorm.DB, p identity.Principal) error {
		items, activity, e := masteriesTx(tx, p.User.ID, f)
		if e != nil {
			return e
		}
		if single {
			if len(items) != 1 {
				return gorm.ErrRecordNotFound
			}
			out = items[0]
			return nil
		}
		out = map[string]any{"items": items, "total": len(items), "activity": activity, "policy": map[string]any{"minimumEvidenceRequired": 3}}
		return nil
	})
	return out, e
}
func round(v float64) float64 { return math.Round(v*10000) / 10000 }
