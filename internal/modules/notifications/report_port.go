package notifications

import (
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"strings"
)

// ParentInboxTx filters BEFORE pagination. A previously frozen recipient is not
// continuing authorization to view a child's private alert after link revocation.
func (s *Service) ParentInboxTx(tx *gorm.DB, p identity.Principal, selected uuid.UUID, limit int) ([]Item, error) {
	children, e := academic.ReportChildrenTx(tx, p.User.ID)
	if e != nil {
		return nil, e
	}
	ids := []uuid.UUID{}
	classes := map[uuid.UUID]bool{}
	for _, c := range children {
		if selected == uuid.Nil || c.ID == selected {
			ids = append(ids, c.ID)
			h, e := academic.StudentGradeHistoryTx(tx, p, c.ID)
			if e != nil {
				return nil, e
			}
			for _, en := range h.Enrollments {
				if en.IsActive && en.LeftAt == nil {
					classes[en.ClassID] = true
				}
			}
		}
	}
	if selected != uuid.Nil && len(ids) == 0 {
		return nil, identity.ErrForbidden
	}
	rows := []Item{}
	out := []Item{}
	if e = tx.Table("notifications").Select("notification_id AS id,id AS recipient_id,sender_id,sender_name,kind,title,message,action_url,read_at,created_at,class_id,subject_id,target_role,exam_id,student_id").Where("recipient_id=?", p.User.ID).Order("created_at DESC,id DESC").Find(&rows).Error; e != nil {
		return nil, e
	}
	contains := func(id uuid.UUID) bool {
		for _, v := range ids {
			if id == v {
				return true
			}
		}
		return false
	}
	for _, v := range rows {
		if v.StudentID != nil {
			if !contains(*v.StudentID) {
				continue
			}
		} else if v.ActionURL != nil && strings.HasSuffix(*v.ActionURL, "#learning-alerts") {
			part := strings.TrimSuffix(strings.TrimPrefix(*v.ActionURL, "/parent/dashboard/"), "#learning-alerts")
			id, e := uuid.Parse(part)
			if e != nil || !contains(id) {
				continue
			}
		} else if v.ExamID != nil {
			if s.ParentExamVisible == nil {
				continue
			}
			ok, e := s.ParentExamVisible(tx, *v.ExamID, ids)
			if e != nil {
				return nil, e
			}
			if !ok {
				continue
			}
		} else if v.ClassID != nil {
			if !classes[*v.ClassID] {
				continue
			}
		} else if v.Kind != "SYSTEM" {
			continue
		}
		out = append(out, v)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}
