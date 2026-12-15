package academic

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type LinkInput struct {
	ParentID         uuid.UUID   `json:"parentId"`
	StudentIDs       []uuid.UUID `json:"studentIds"`
	RelationshipType string      `json:"relationshipType"`
	Note             *string     `json:"note"`
}
type LinkMetadata struct {
	RelationshipType string  `json:"relationshipType"`
	Note             *string `json:"note"`
}
type LinkResult struct {
	CreatedStudentIDs   []uuid.UUID `json:"createdStudentIds"`
	DuplicateStudentIDs []uuid.UUID `json:"duplicateStudentIds"`
	Status              string      `json:"status"`
}
type LinkFilter struct {
	Page, Limit            int
	Search, Status         string
	ClassID                *uuid.UUID
	CreatedFrom, CreatedTo *time.Time
}
type LinkView struct {
	Link
	Parent  identity.User `json:"parent" gorm:"-"`
	Student identity.User `json:"student" gorm:"-"`
}
type PageMeta struct {
	Page       int   `json:"page"`
	Limit      int   `json:"limit"`
	Total      int64 `json:"total"`
	TotalPages int64 `json:"totalPages"`
}
type LinkPage struct {
	Items []LinkView `json:"items"`
	Meta  PageMeta   `json:"meta"`
}

func redactStudent(u identity.User) identity.User {
	u.PhoneNumber = nil
	u.Email = nil
	u.EmailVerifiedAt = nil
	u.Birthday = nil
	u.ProvinceCity = nil
	u.SpecificAddress = nil
	u.Cccd = nil
	u.LastLoginAt = nil
	u.UpdatedByID = nil
	u.UpdatedByAccountName = nil
	u.UpdatedByAt = nil
	u.UpdatedByFullName = nil
	u.UpdatedByAvatarURL = nil
	return u
}
func validRelationship(v string) bool {
	return v == "FATHER" || v == "MOTHER" || v == "GUARDIAN" || v == "OTHER"
}
func cleanNote(v *string) (*string, error) {
	if v == nil {
		return nil, nil
	}
	s := strings.TrimSpace(*v)
	if len([]rune(s)) > 500 {
		return nil, invalid("Ghi chú tối đa 500 ký tự")
	}
	if s == "" {
		return nil, nil
	}
	return &s, nil
}
func manageLinks(p identity.Principal) error {
	if p.User.Role == "PARENT" || p.User.Role == "STUDENT" {
		return identity.ErrForbidden
	}
	return nil
}
func (s *Service) LinkSettings(ctx context.Context, t tenancy.Tenant, p identity.Principal, update *bool) (Settings, error) {
	var out Settings
	perm := "system_settings.read"
	if update != nil {
		perm = "system_settings.update"
	}
	e := s.within(ctx, t, p, update != nil, []string{perm}, func(tx *gorm.DB, actor identity.Principal) error {
		if e := tx.Where("key='default'").Take(&out).Error; e != nil {
			return e
		}
		if update != nil {
			at := nowUTC()
			out.RequireApproval = *update
			out.UpdatedAt = &at
			out.UpdatedByID = &actor.User.ID
			if e := tx.Save(&out).Error; e != nil {
				return e
			}
			return audit(tx, actor, actor.User.ID, "parent.settings.updated")
		}
		return nil
	})
	return out, e
}
func linkAudit(tx *gorm.DB, p identity.Principal, row Link, action string) error {
	if e := tx.Exec(`INSERT INTO parent_student_link_audits(id,link_id,parent_id,student_id,actor_id,action,revision,status,relationship_type,note) VALUES(?,?,?,?,?,?,?,?,?,?)`, uuid.New(), row.ID, row.ParentID, row.StudentID, p.User.ID, action, row.Revision, row.Status, row.RelationshipType, row.Note).Error; e != nil {
		return e
	}
	return auditEvent(tx, p, row.ID, "parent.link."+action, ParentLinkChanged, ParentLinkChangedPayload{AggregateID: row.ID, ParentID: row.ParentID, StudentID: row.StudentID, Revision: row.Revision, Status: row.Status})
}
func (s *Service) CreateLinks(ctx context.Context, t tenancy.Tenant, p identity.Principal, in LinkInput) (LinkResult, error) {
	var out LinkResult
	err := s.within(ctx, t, p, true, []string{"parent_links.assign"}, func(tx *gorm.DB, actor identity.Principal) error {
		var e error
		out, e = createLinksTx(tx, actor, in)
		return e
	})
	return out, err
}
func (s *Service) CreateSingleLink(ctx context.Context, t tenancy.Tenant, p identity.Principal, parentID, studentID uuid.UUID) ([]identity.User, error) {
	out := []identity.User{}
	err := s.within(ctx, t, p, true, []string{"parent_links.assign"}, func(tx *gorm.DB, actor identity.Principal) error {
		if _, e := createLinksTx(tx, actor, LinkInput{ParentID: parentID, StudentIDs: []uuid.UUID{studentID}, RelationshipType: "GUARDIAN"}); e != nil {
			return e
		}
		var e error
		out, e = childrenTx(tx, parentID)
		return e
	})
	return out, err
}
func createLinksTx(tx *gorm.DB, actor identity.Principal, in LinkInput) (LinkResult, error) {
	out := LinkResult{CreatedStudentIDs: []uuid.UUID{}, DuplicateStudentIDs: []uuid.UUID{}}
	if in.RelationshipType == "" {
		in.RelationshipType = "GUARDIAN"
	}
	if !validRelationship(in.RelationshipType) || len(in.StudentIDs) < 1 || len(in.StudentIDs) > 50 {
		return out, invalid("Cần 1–50 học sinh và quan hệ hợp lệ")
	}
	note, e := cleanNote(in.Note)
	if e != nil {
		return out, e
	}
	seen := map[uuid.UUID]bool{}
	for _, id := range in.StudentIDs {
		if id == uuid.Nil || seen[id] {
			return out, invalid("ID học sinh trùng hoặc không hợp lệ")
		}
		seen[id] = true
	}
	e = func() error {
		if e := manageLinks(actor); e != nil {
			return e
		}
		if _, e := requireUser(tx, in.ParentID, "PARENT", true); e != nil {
			return e
		}
		for _, id := range in.StudentIDs {
			if _, e := requireUser(tx, id, "STUDENT", true); e != nil {
				return e
			}
		}
		var settings Settings
		if e := tx.Where("key='default'").Take(&settings).Error; e != nil {
			return e
		}
		out.Status = "ACTIVE"
		if settings.RequireApproval {
			out.Status = "PENDING"
		}
		for _, studentID := range in.StudentIDs {
			var row Link
			e := tx.Where("parent_id=? AND student_id=?", in.ParentID, studentID).Take(&row).Error
			if e != nil && !errors.Is(e, gorm.ErrRecordNotFound) {
				return e
			}
			if e == nil && (row.Status == "ACTIVE" || row.Status == "PENDING") {
				out.DuplicateStudentIDs = append(out.DuplicateStudentIDs, studentID)
				continue
			}
			action := "CREATED"
			if out.Status == "PENDING" {
				action = "REQUESTED"
			}
			if e != nil {
				row = Link{Record: nowRecord(), ParentID: in.ParentID, StudentID: studentID, Revision: 1}
			} else {
				row.Revision++
				action = "REACTIVATED"
			}
			row.Status = out.Status
			row.RelationshipType = in.RelationshipType
			row.Note = note
			row.CreatedByID = actor.User.ID
			row.ApprovedByID = nil
			row.ApprovedAt = nil
			row.RevokedByID = nil
			row.RevokedAt = nil
			row.RejectedByID = nil
			row.RejectedAt = nil
			at := nowUTC()
			row.UpdatedAt = at
			if row.Status == "ACTIVE" {
				row.ApprovedByID = &actor.User.ID
				row.ApprovedAt = &at
			}
			if e = tx.Save(&row).Error; e != nil {
				return e
			}
			if e = linkAudit(tx, actor, row, action); e != nil {
				return e
			}
			out.CreatedStudentIDs = append(out.CreatedStudentIDs, studentID)
		}
		return nil
	}()
	return out, e
}
func (s *Service) ChangeLink(ctx context.Context, t tenancy.Tenant, p identity.Principal, parentID, studentID uuid.UUID, action string, in LinkMetadata) error {
	perm := "parent_links.approve"
	if action == "UPDATED_METADATA" {
		perm = "parent_links.update"
	}
	if action == "REVOKED" {
		perm = "parent_links.delete"
	}
	return s.within(ctx, t, p, true, []string{perm}, func(tx *gorm.DB, actor identity.Principal) error {
		if e := manageLinks(actor); e != nil {
			return e
		}
		var row Link
		if e := tx.Where("parent_id=? AND student_id=?", parentID, studentID).Take(&row).Error; e != nil {
			return e
		}
		at := nowUTC()
		switch action {
		case "APPROVED", "REJECTED":
			if row.Status != "PENDING" {
				return conflict("Liên kết không ở trạng thái chờ duyệt")
			}
			if action == "APPROVED" {
				if _, e := requireUser(tx, parentID, "PARENT", true); e != nil {
					return e
				}
				if _, e := requireUser(tx, studentID, "STUDENT", true); e != nil {
					return e
				}
				row.Status = "ACTIVE"
				row.ApprovedByID = &actor.User.ID
				row.ApprovedAt = &at
			} else {
				row.Status = "REJECTED"
				row.RejectedByID = &actor.User.ID
				row.RejectedAt = &at
			}
		case "REVOKED":
			if row.Status != "ACTIVE" && row.Status != "PENDING" {
				return conflict("Liên kết không còn hiệu lực để hủy")
			}
			row.Status = "REVOKED"
			row.RevokedByID = &actor.User.ID
			row.RevokedAt = &at
		case "UPDATED_METADATA":
			if !validRelationship(in.RelationshipType) {
				return invalid("Quan hệ phụ huynh không hợp lệ")
			}
			note, e := cleanNote(in.Note)
			if e != nil {
				return e
			}
			row.RelationshipType = in.RelationshipType
			row.Note = note
		default:
			return invalid("Thao tác liên kết không hợp lệ")
		}
		row.Revision++
		row.UpdatedAt = at
		if e := tx.Save(&row).Error; e != nil {
			return e
		}
		return linkAudit(tx, actor, row, action)
	})
}
func childrenTx(tx *gorm.DB, parentID uuid.UUID) ([]identity.User, error) {
	out := []identity.User{}
	if _, e := requireUser(tx, parentID, "PARENT", false); e != nil {
		return out, e
	}
	var ids []uuid.UUID
	if e := tx.Model(&Link{}).Where("parent_id=? AND status='ACTIVE'", parentID).Pluck("student_id", &ids).Error; e != nil {
		return out, e
	}
	users, e := identity.DirectoryTx(tx, identity.DirectoryQuery{IDs: ids, Role: "STUDENT"})
	if e != nil {
		return out, e
	}
	ptrs := []*identity.User{}
	for i := range users {
		ptrs = append(ptrs, &users[i])
	}
	if e = ClassProjection(tx, ptrs...); e != nil {
		return out, e
	}
	for _, u := range users {
		out = append(out, redactStudent(u))
	}
	return out, nil
}
func (s *Service) Children(ctx context.Context, t tenancy.Tenant, p identity.Principal, parentID uuid.UUID, own bool) ([]identity.User, error) {
	out := []identity.User{}
	perm := "parent_links.read"
	if own {
		perm = "children.read"
	}
	e := s.within(ctx, t, p, false, []string{perm}, func(tx *gorm.DB, actor identity.Principal) error {
		if own {
			if actor.User.Role != "PARENT" {
				return identity.ErrForbidden
			}
			parentID = actor.User.ID
		}
		var e error
		out, e = childrenTx(tx, parentID)
		return e
	})
	return out, e
}
func (s *Service) Links(ctx context.Context, t tenancy.Tenant, p identity.Principal, f LinkFilter) (LinkPage, error) {
	out := LinkPage{Items: []LinkView{}, Meta: PageMeta{Page: f.Page, Limit: f.Limit}}
	if f.Page < 1 || f.Limit < 1 || f.Limit > 100 || f.Page > 100000 || len(f.Search) > 400 {
		return out, invalid("Bộ lọc liên kết không hợp lệ")
	}
	if f.Status != "" && f.Status != "ACTIVE" && f.Status != "PENDING" && f.Status != "REVOKED" && f.Status != "REJECTED" {
		return out, invalid("Trạng thái liên kết không hợp lệ")
	}
	e := s.within(ctx, t, p, false, []string{"parent_links.read"}, func(tx *gorm.DB, _ identity.Principal) error {
		q := tx.Model(&Link{})
		if f.Status != "" {
			q = q.Where("status=?", f.Status)
		}
		users, e := identity.DirectoryTx(tx, identity.DirectoryQuery{})
		if e != nil {
			return e
		}
		by := map[uuid.UUID]identity.User{}
		valid := []uuid.UUID{}
		matching := []uuid.UUID{}
		for _, u := range users {
			by[u.ID] = u
			valid = append(valid, u.ID)
			if f.Search != "" && contains(u.Keyword, keyword(f.Search)) {
				matching = append(matching, u.ID)
			}
		}
		q = q.Where("parent_id IN ? AND student_id IN ?", valid, valid)
		if f.Search != "" {
			q = q.Where("(parent_id IN ? OR student_id IN ?)", matching, matching)
		}
		if f.ClassID != nil {
			q = q.Where("student_id IN(SELECT student_id FROM class_student_enrollments WHERE class_id=? AND left_at IS NULL)", *f.ClassID)
		}
		if f.CreatedFrom != nil {
			q = q.Where("created_at>=?", *f.CreatedFrom)
		}
		if f.CreatedTo != nil {
			q = q.Where("created_at<?", *f.CreatedTo)
		}
		if e = q.Count(&out.Meta.Total).Error; e != nil {
			return e
		}
		out.Meta.TotalPages = (out.Meta.Total + int64(f.Limit) - 1) / int64(f.Limit)
		var rows []Link
		if e = q.Order("CASE WHEN status='REVOKED' THEN 1 ELSE 0 END").Order("created_at DESC,id").Offset((f.Page - 1) * f.Limit).Limit(f.Limit).Find(&rows).Error; e != nil {
			return e
		}
		for _, row := range rows {
			parent, student := by[row.ParentID], by[row.StudentID]
			if e = ClassProjection(tx, &parent, &student); e != nil {
				return e
			}
			out.Items = append(out.Items, LinkView{row, parent, redactStudent(student)})
		}
		return nil
	})
	return out, e
}

// RequireParentTx rechecks approved scope while holding the shared gate to
// commit. Revoke takes the exclusive gate; future reads/pushes cannot use a
// cached link, even if the projection worker has not processed its event.
func RequireParentTx(tx *gorm.DB, parentID, studentID uuid.UUID) error {
	if e := GateTx(tx, false); e != nil {
		return e
	}
	if _, e := requireUser(tx, parentID, "PARENT", true); e != nil {
		return gorm.ErrRecordNotFound
	}
	if _, e := requireUser(tx, studentID, "STUDENT", true); e != nil {
		return gorm.ErrRecordNotFound
	}
	var n int64
	if e := tx.Model(&Link{}).Where("parent_id=? AND student_id=? AND status='ACTIVE'", parentID, studentID).Count(&n).Error; e != nil {
		return e
	}
	if n == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}
