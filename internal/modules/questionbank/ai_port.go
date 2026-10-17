package questionbank

import (
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"time"
)

// ApproveAITx runs in the generation owner's transaction, so a bank insert and
// PENDING -> APPROVED transition either both commit or neither does. The caller
// holds academic/content gates before acquiring the bank gate through this port.
func (s *Service) ApproveAITx(tx *gorm.DB, p identity.Principal, q Question) (Question, error) {
	actor, e := identity.AuthorizeTx(tx, p, "ai_questions.approve")
	if e != nil {
		return q, e
	}
	if actor.User.Role != "TEACHER" {
		return q, identity.ErrForbidden
	}
	if e = GateTx(tx, true); e != nil {
		return q, e
	}
	q.Record = record()
	q.TeacherID = actor.User.ID
	q.Origin = "AI"
	q.Revision = 1
	q.DeletedAt = nil
	q.Disabled = false
	q.ImageObjectID = nil
	if e = Validate(q); e != nil {
		return q, e
	}
	if e = classify(tx, actor, &q, true); e != nil {
		return q, e
	}
	q.UpdatedAt = time.Now().UTC()
	if e = tx.Create(&q).Error; e != nil {
		return q, e
	}
	return view(q), s.audit(tx, actor, q.ID, "question.ai_approved")
}
func (s *Service) ApprovedAITx(tx *gorm.DB, owner, id uuid.UUID) (Question, error) {
	q, e := get(tx, owner, id)
	return view(q), e
}
