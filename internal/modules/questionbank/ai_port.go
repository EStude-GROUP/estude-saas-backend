package questionbank

import (
	"fmt"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/google/uuid"
	"golang.org/x/text/unicode/norm"
	"gorm.io/gorm"
	"strings"
	"time"
)

// CreateAIFolderTx shares the AI approval transaction: no empty folder is left
// behind when any question fails validation. The caller holds the AI gates.
func (s *Service) CreateAIFolderTx(tx *gorm.DB, p identity.Principal, name string) (Folder, error) {
	var out Folder
	actor, err := identity.AuthorizeTx(tx, p, "questions.create")
	if err != nil {
		return out, err
	}
	if actor.User.Role != "TEACHER" {
		return out, identity.ErrForbidden
	}
	if err = GateTx(tx, true); err != nil {
		return out, err
	}
	name = strings.TrimSpace(norm.NFC.String(name))
	if len([]rune(name)) < 1 || len([]rune(name)) > 80 {
		return out, invalid("Tên thư mục từ 1 đến 80 ký tự")
	}
	// Choose a human-readable unique name while holding the bank gate.
	base := name
	for n := 1; ; n++ {
		var count int64
		if err = tx.Model(&Folder{}).Where("teacher_id=? AND parent_id IS NULL AND name_key=? AND deleted_at IS NULL", actor.User.ID, strings.ToLower(name)).Count(&count).Error; err != nil {
			return out, err
		}
		if count == 0 {
			break
		}
		suffix := fmt.Sprintf(" (%d)", n+1)
		runes := []rune(base)
		if len(runes) > 80-len([]rune(suffix)) {
			runes = runes[:80-len([]rune(suffix))]
		}
		name = string(runes) + suffix
	}
	out = Folder{Record: record(), TeacherID: actor.User.ID, Name: name, NameKey: strings.ToLower(name), Depth: 1}
	if err = tx.Create(&out).Error; err != nil {
		return out, err
	}
	return out, s.audit(tx, actor, out.ID, "folder.created")
}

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
