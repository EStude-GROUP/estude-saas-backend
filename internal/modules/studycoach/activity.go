package studycoach

import (
	"context"
	"encoding/json"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"math"
	"sort"
	"strings"
	"time"
)

type Event struct {
	ID          uuid.UUID
	OwnerID     uuid.UUID
	MaterialID  uuid.UUID
	ClientKey   string
	Kind        string
	PayloadHash string
	Result      json.RawMessage `gorm:"type:jsonb"`
	CreatedAt   time.Time
}

func (Event) TableName() string { return "study_learning_events" }

type Schedule struct {
	OwnerID        uuid.UUID  `json:"-" gorm:"primaryKey"`
	FlashcardID    uuid.UUID  `json:"-" gorm:"primaryKey"`
	BundleID       uuid.UUID  `json:"-"`
	IntervalDays   int        `json:"intervalDays"`
	EaseFactor     float64    `json:"easeFactor"`
	Repetitions    int        `json:"repetitions"`
	Lapses         int        `json:"lapses"`
	LastRating     *int       `json:"lastRating"`
	LastReviewedAt *time.Time `json:"lastReviewedAt"`
	NextReviewAt   time.Time  `json:"nextReviewAt"`
}

func (Schedule) TableName() string { return "study_review_schedules" }

type CardView struct {
	ID                uuid.UUID      `json:"id"`
	Document          map[string]any `json:"document"`
	Concept           map[string]any `json:"concept"`
	Front             string         `json:"front"`
	Back              string         `json:"back"`
	Difficulty        string         `json:"difficulty"`
	SourceReferences  []Reference    `json:"sourceReferences"`
	GenerationVersion int            `json:"generationVersion"`
	QueueKind         string         `json:"queueKind"`
	Review            *Schedule      `json:"review"`
	BundleID          uuid.UUID      `json:"-"`
}

func eventReplay(tx *gorm.DB, owner uuid.UUID, key, kind string, input any) (map[string]any, bool, error) {
	if !text(key, 1, 128) || strings.TrimSpace(key) != key {
		return nil, false, invalid("clientEventId phải từ 1 đến 128 ký tự")
	}
	raw, _ := json.Marshal(struct {
		Kind  string
		Input any
	}{kind, input})
	hash := ai.Digest(raw)
	var old Event
	e := tx.Where("owner_id=? AND client_key=?", owner, key).Take(&old).Error
	if e == gorm.ErrRecordNotFound {
		return nil, false, nil
	}
	if e != nil {
		return nil, false, e
	}
	if old.PayloadHash != hash || old.Kind != kind {
		return nil, false, conflict("clientEventId đã được dùng cho hoạt động khác")
	}
	var out map[string]any
	if e = json.Unmarshal(old.Result, &out); e != nil {
		return nil, false, e
	}
	out["idempotentReplay"] = true
	return out, true, nil
}
func saveEvent(tx *gorm.DB, owner, material uuid.UUID, key, kind string, input any, out map[string]any, id uuid.UUID) error {
	payload, _ := json.Marshal(struct {
		Kind  string
		Input any
	}{kind, input})
	result, _ := json.Marshal(out)
	return tx.Create(&Event{ID: id, OwnerID: owner, MaterialID: material, ClientKey: key, Kind: kind, PayloadHash: ai.Digest(payload), Result: result, CreatedAt: time.Now().UTC()}).Error
}

type ownedBundle struct {
	Row      BundleRow
	Material Material
	Bundle   Bundle
}

func bundlesTx(tx *gorm.DB, owner, document uuid.UUID) ([]ownedBundle, error) {
	rows := []BundleRow{}
	q := tx.Table("study_bundles b").Select("b.*").Joins("JOIN study_materials m ON m.generation_id=b.id AND m.owner_id=b.owner_id").Where("b.owner_id=? AND m.deleted_at IS NULL AND m.processing_status='COMPLETED'", owner)
	if document != uuid.Nil {
		if _, e := materialTx(tx, owner, document); e != nil {
			return nil, e
		}
		q = q.Where("m.id=?", document)
	}
	if e := q.Order("b.created_at,b.id").Limit(100).Scan(&rows).Error; e != nil {
		return nil, e
	}
	out := []ownedBundle{}
	for _, row := range rows {
		m, e := materialTx(tx, owner, row.MaterialID)
		if e != nil {
			return nil, e
		}
		var b Bundle
		if e = json.Unmarshal(row.Payload, &b); e != nil {
			return nil, e
		}
		b, e = practiceBankTx(tx, row, b)
		if e != nil {
			return nil, e
		}
		out = append(out, ownedBundle{row, m, b})
	}
	return out, nil
}
func cardsTx(tx *gorm.DB, owner, document, concept uuid.UUID) ([]CardView, error) {
	bundles, e := bundlesTx(tx, owner, document)
	if e != nil {
		return nil, e
	}
	schedules := []Schedule{}
	if e = tx.Where("owner_id=?", owner).Limit(4000).Find(&schedules).Error; e != nil {
		return nil, e
	}
	byID := map[uuid.UUID]Schedule{}
	for _, s := range schedules {
		byID[s.FlashcardID] = s
	}
	out := []CardView{}
	now := time.Now().UTC()
	for _, b := range bundles {
		names := map[string]string{}
		for _, c := range b.Bundle.Concepts {
			names[c.StableKey] = c.Title
		}
		for i, c := range b.Bundle.Flashcards {
			id := stableID(b.Row.ID, "card", stringID(i))
			cid := stableID(b.Row.ID, "concept", c.ConceptStableKey)
			if concept != uuid.Nil && cid != concept {
				continue
			}
			v := CardView{ID: id, Document: map[string]any{"id": b.Material.ID, "name": b.Material.Title}, Concept: map[string]any{"id": cid, "title": names[c.ConceptStableKey]}, Front: c.Front, Back: c.Back, Difficulty: c.Difficulty, SourceReferences: c.SourceReferences, GenerationVersion: b.Row.GenerationVersion, QueueKind: "NEW", BundleID: b.Row.ID}
			if s, ok := byID[id]; ok {
				v.Review = &s
				v.QueueKind = "DUE"
				if s.NextReviewAt.After(now) {
					v.QueueKind = "PRACTICE"
				}
			}
			out = append(out, v)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		rank := map[string]int{"DUE": 0, "NEW": 1, "PRACTICE": 2}
		a, b := out[i], out[j]
		if rank[a.QueueKind] != rank[b.QueueKind] {
			return rank[a.QueueKind] < rank[b.QueueKind]
		}
		if a.Review != nil && b.Review != nil && !a.Review.NextReviewAt.Equal(b.Review.NextReviewAt) {
			return a.Review.NextReviewAt.Before(b.Review.NextReviewAt)
		}
		return a.ID.String() < b.ID.String()
	})
	return out, nil
}
func queue(cards []CardView, all bool, limit int) map[string]any {
	due, newCount, scheduled := 0, 0, 0
	selected := []CardView{}
	for _, c := range cards {
		switch c.QueueKind {
		case "DUE":
			due++
		case "NEW":
			newCount++
		case "PRACTICE":
			scheduled++
		}
		if (all || c.QueueKind != "PRACTICE") && len(selected) < limit {
			selected = append(selected, c)
		}
	}
	mode := "DUE"
	if all {
		mode = "ALL"
	}
	return map[string]any{"cards": selected, "actualSize": len(selected), "dueCount": due, "newCount": newCount, "scheduledCount": scheduled, "totalAvailable": due + newCount, "totalCards": len(cards), "mode": mode, "asOf": time.Now().UTC()}
}

type CardFilters struct {
	DocumentID, ConceptID uuid.UUID
	Due                   bool
	Limit                 int
	Mode                  string
}

func (s *Service) Cards(ctx context.Context, t tenancy.Tenant, p identity.Principal, f CardFilters, id uuid.UUID, asQueue bool) (any, error) {
	if f.Limit == 0 {
		f.Limit = 100
	}
	if f.Limit < 1 || f.Limit > 100 {
		return nil, invalid("Giới hạn flashcard phải từ 1 đến 100")
	}
	var out any
	e := s.within(ctx, t, p, "study.read", func(tx *gorm.DB, p identity.Principal) error {
		cards, e := cardsTx(tx, p.User.ID, f.DocumentID, f.ConceptID)
		if e != nil {
			return e
		}
		if id != uuid.Nil {
			for _, c := range cards {
				if c.ID == id {
					out = c
					return nil
				}
			}
			return gorm.ErrRecordNotFound
		}
		if asQueue {
			out = queue(cards, f.Mode == "ALL", min(f.Limit, 20))
			return nil
		}
		filtered := []CardView{}
		for _, c := range cards {
			if !f.Due || c.QueueKind != "PRACTICE" {
				filtered = append(filtered, c)
			}
		}
		out = map[string]any{"items": filtered[:min(len(filtered), f.Limit)], "total": len(filtered)}
		return nil
	})
	return out, e
}
func nextSchedule(before Schedule, rating int, now time.Time) Schedule {
	before.EaseFactor = math.Max(1.3, before.EaseFactor)
	if before.EaseFactor == 1.3 && before.LastRating == nil {
		before.EaseFactor = 2.5
	}
	if rating <= 2 {
		before.Repetitions = 0
		before.Lapses++
		before.IntervalDays = 0
		drop := 0.15
		if rating == 1 {
			drop = 0.2
		}
		before.EaseFactor = math.Max(1.3, before.EaseFactor-drop)
	} else {
		before.Repetitions++
		if rating == 4 {
			before.EaseFactor += 0.1
		}
		switch before.Repetitions {
		case 1:
			before.IntervalDays = 1
			if rating == 4 {
				before.IntervalDays = 4
			}
		case 2:
			before.IntervalDays = 6
			if rating == 4 {
				before.IntervalDays = 10
			}
		default:
			before.IntervalDays = max(1, int(math.Round(float64(before.IntervalDays)*before.EaseFactor)))
		}
	}
	before.IntervalDays = min(before.IntervalDays, 3650)
	before.LastRating = &rating
	before.LastReviewedAt = &now
	before.NextReviewAt = now.Add(time.Duration(before.IntervalDays) * 24 * time.Hour)
	if rating == 1 {
		before.NextReviewAt = now.Add(time.Minute)
	}
	if rating == 2 {
		before.NextReviewAt = now.Add(10 * time.Minute)
	}
	return before
}
func (s *Service) Review(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, rating int, key string) (map[string]any, error) {
	if rating < 1 || rating > 4 {
		return nil, invalid("Đánh giá phải từ 1 đến 4")
	}
	var out map[string]any
	input := struct {
		ID     uuid.UUID
		Rating int
	}{id, rating}
	e := s.within(ctx, t, p, "study.submit", func(tx *gorm.DB, p identity.Principal) error {
		var replay bool
		var e error
		out, replay, e = eventReplay(tx, p.User.ID, key, "FLASHCARD_REVIEWED", input)
		if e != nil || replay {
			return e
		}
		cards, e := cardsTx(tx, p.User.ID, uuid.Nil, uuid.Nil)
		if e != nil {
			return e
		}
		var card *CardView
		for i := range cards {
			if cards[i].ID == id {
				card = &cards[i]
				break
			}
		}
		if card == nil {
			return gorm.ErrRecordNotFound
		}
		before := Schedule{OwnerID: p.User.ID, FlashcardID: id, BundleID: card.BundleID, EaseFactor: 2.5}
		if card.Review != nil {
			before = *card.Review
		}
		now := time.Now().UTC()
		next := nextSchedule(before, rating, now)
		if e = tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&next).Error; e != nil {
			return e
		}
		card.Review = &next
		card.QueueKind = "PRACTICE"
		q := queue(cards, false, 20)
		event := uuid.New()
		out = map[string]any{"flashcardId": id, "conceptId": card.Concept["id"], "eventId": event, "idempotentReplay": false, "reviewedAt": now, "schedule": next, "remaining": map[string]any{"due": q["dueCount"], "new": q["newCount"], "total": q["totalAvailable"]}}
		return saveEvent(tx, p.User.ID, card.Document["id"].(uuid.UUID), key, "FLASHCARD_REVIEWED", input, out, event)
	})
	return out, e
}

type CompleteInput struct {
	DocumentID        uuid.UUID `json:"documentId"`
	ReviewedCardCount int       `json:"reviewedCardCount"`
	Mode              string    `json:"mode"`
	ClientEventID     string    `json:"clientEventId"`
}

func (s *Service) CompleteSession(ctx context.Context, t tenancy.Tenant, p identity.Principal, in CompleteInput) (map[string]any, error) {
	if in.DocumentID == uuid.Nil || in.ReviewedCardCount < 1 || in.ReviewedCardCount > 40 || (in.Mode != "DUE" && in.Mode != "ALL") {
		return nil, invalid("Phiên flashcard không hợp lệ")
	}
	var out map[string]any
	e := s.within(ctx, t, p, "study.submit", func(tx *gorm.DB, p identity.Principal) error {
		var replay bool
		var e error
		out, replay, e = eventReplay(tx, p.User.ID, in.ClientEventID, "FLASHCARD_SESSION_COMPLETED", in)
		if e != nil || replay {
			return e
		}
		cards, e := cardsTx(tx, p.User.ID, in.DocumentID, uuid.Nil)
		if e != nil {
			return e
		}
		if in.ReviewedCardCount > len(cards) {
			return invalid("Số thẻ vượt tài liệu")
		}
		var count int64
		if e = tx.Model(&Event{}).Where("owner_id=? AND material_id=? AND kind='FLASHCARD_REVIEWED' AND created_at>now()-interval '1 day'", p.User.ID, in.DocumentID).Count(&count).Error; e != nil {
			return e
		}
		var consumed int64
		if e = tx.Model(&Event{}).Select("COALESCE(sum((result->>'reviewedCardCount')::int),0)").Where("owner_id=? AND material_id=? AND kind='FLASHCARD_SESSION_COMPLETED' AND created_at>now()-interval '1 day'", p.User.ID, in.DocumentID).Scan(&consumed).Error; e != nil {
			return e
		}
		if int64(in.ReviewedCardCount) > count-consumed {
			return conflict("Chưa có đủ lượt ôn tập thực tế")
		}
		id := uuid.New()
		out = map[string]any{"eventId": id, "completedAt": time.Now().UTC(), "idempotentReplay": false, "reviewedCardCount": in.ReviewedCardCount}
		return saveEvent(tx, p.User.ID, in.DocumentID, in.ClientEventID, "FLASHCARD_SESSION_COMPLETED", in, out, id)
	})
	return out, e
}
