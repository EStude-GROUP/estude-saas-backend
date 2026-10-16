package questionbank

import (
	"encoding/json"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/storage"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"time"
)

// Snapshot is an internal teacher/assessment projection containing answer keys.
// G07 must expose a separate student projection and enforce exam/attempt access.
// Payload and image references are immutable; no signed URL is ever persisted.
type Snapshot struct {
	SchemaVersion    int             `json:"schemaVersion"`
	ID               uuid.UUID       `json:"id"`
	QuestionID       uuid.UUID       `json:"questionId"`
	TeacherID        uuid.UUID       `json:"-"`
	QuestionRevision int64           `json:"questionRevision"`
	Payload          json.RawMessage `json:"payload" gorm:"type:jsonb"`
	ImageObjectID    *uuid.UUID      `json:"-"`
	CreatedAt        time.Time       `json:"createdAt"`
}

func (Snapshot) TableName() string { return "question_snapshots" }

// FreezeTx is called INSIDE the exam creation/publication transaction, after
// exam authorization, before any exam writes. Lock order: identity -> academic
// -> content exclusive -> question bank. Caller must roll back on error.
// A caller already holding a content lock must acquire it exclusive initially.
// Persisted snapshots remain usable after source edits, moves, disable or delete.
func FreezeTx(tx *gorm.DB, p identity.Principal, subject uuid.UUID, ids []uuid.UUID) ([]Snapshot, error) {
	out := []Snapshot{}
	if e := validateIDs(ids); e != nil {
		return out, e
	}
	actor, e := authorize(tx, p, true, "questions.read")
	if e != nil {
		return out, e
	}
	for _, id := range ids {
		q, e := get(tx, actor.User.ID, id)
		if e != nil {
			return nil, e
		}
		if q.Disabled || q.SubjectID != subject {
			return nil, invalid("Câu hỏi bị vô hiệu hóa hoặc không thuộc môn của đề")
		}
		if e = Validate(q); e != nil {
			return nil, e
		}
		if q.ImageObjectID != nil {
			var n int64
			if e = tx.Model(&storage.Object{}).Where("id=? AND purpose='QUESTION' AND status='READY' AND sealed_token IS NOT NULL", *q.ImageObjectID).Count(&n).Error; e != nil {
				return nil, e
			}
			if n != 1 {
				return nil, storage.ErrAccess
			}
		}
		data, e := json.Marshal(view(q))
		if e != nil {
			return nil, e
		}
		v := Snapshot{SchemaVersion: 1, ID: uuid.New(), QuestionID: q.ID, TeacherID: actor.User.ID, QuestionRevision: q.Revision, Payload: data, ImageObjectID: q.ImageObjectID, CreatedAt: time.Now().UTC()}
		if e = tx.Create(&v).Error; e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, nil
}

// DecodeSnapshot validates the versioned stored definition. It is an internal
// answer-bearing projection, never a student response DTO.
func DecodeSnapshot(s Snapshot) (Question, error) {
	var q Question
	if s.SchemaVersion != 1 {
		return q, invalid("Phiên bản snapshot không được hỗ trợ")
	}
	if e := json.Unmarshal(s.Payload, &q); e != nil {
		return q, e
	}
	if q.ID != s.QuestionID || q.TeacherID != s.TeacherID || q.Revision != s.QuestionRevision {
		return q, invalid("Snapshot không khớp nguồn")
	}
	return q, Validate(q)
}
