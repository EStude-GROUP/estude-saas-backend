package learning

import (
	"context"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/modules/notifications"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"strings"
	"time"
)

type SupportRequest struct {
	ID            uuid.UUID  `json:"id"`
	PlanID        uuid.UUID  `json:"planId"`
	TaskID        uuid.UUID  `json:"taskId"`
	StudentID     uuid.UUID  `json:"studentId"`
	TeacherID     uuid.UUID  `json:"teacherId"`
	Status        string     `json:"status"`
	TeacherReadAt *time.Time `json:"teacherReadAt"`
	StudentReadAt *time.Time `json:"studentReadAt"`
	ResolvedAt    *time.Time `json:"resolvedAt"`
	CreatedAt     time.Time  `json:"createdAt"`
	UpdatedAt     time.Time  `json:"updatedAt"`
}

func (SupportRequest) TableName() string { return "learning_support_requests" }

type SupportMessage struct {
	ID         uuid.UUID `json:"id"`
	RequestID  uuid.UUID `json:"requestId"`
	AuthorID   uuid.UUID `json:"authorId"`
	AuthorRole string    `json:"authorRole"`
	AuthorName string    `json:"authorName"`
	Content    string    `json:"content"`
	CreatedAt  time.Time `json:"createdAt"`
}

func (SupportMessage) TableName() string { return "learning_support_messages" }
func (s *Service) supportViewTx(tx *gorm.DB, r SupportRequest, full bool) (map[string]any, error) {
	out := obj(r)
	var plan Plan
	var task Task
	if e := tx.Where("id=?", r.PlanID).Take(&plan).Error; e != nil {
		return nil, e
	}
	if e := tx.Where("id=? AND plan_id=?", r.TaskID, plan.ID).Take(&task).Error; e != nil {
		return nil, e
	}
	out["planTitle"], out["classId"], out["subjectId"] = plan.Title, plan.ClassID, plan.SubjectID
	out["taskTitle"], out["taskOrder"], out["taskKind"] = task.Title, task.Order, task.Kind
	for label, id := range map[string]uuid.UUID{"studentName": r.StudentID, "teacherName": r.TeacherID} {
		u, e := personTx(tx, id)
		if e != nil {
			return nil, e
		}
		out[label] = u.FullName
	}
	out["unreadForTeacher"], out["unreadForStudent"] = r.TeacherReadAt == nil, r.StudentReadAt == nil
	messages := []SupportMessage{}
	q := tx.Where("request_id=?", r.ID)
	if !full {
		q = q.Order("created_at DESC,id DESC").Limit(1)
	} else {
		q = q.Order("created_at,id")
	}
	if e := q.Find(&messages).Error; e != nil {
		return nil, e
	}
	out["messages"], out["latestMessage"] = messages, nil
	if len(messages) > 0 {
		out["latestMessage"] = messages[len(messages)-1]
	}
	return out, nil
}
func (s *Service) Difficulty(ctx context.Context, t tenancy.Tenant, p identity.Principal, planID, taskID uuid.UUID, note string) (map[string]any, error) {
	if !text(note, 1, 2000) {
		return nil, invalid("Cần mô tả khó khăn, tối đa 2000 ký tự")
	}
	var out map[string]any
	e := s.within(ctx, t, p, "study.submit", func(tx *gorm.DB, p identity.Principal) error {
		if p.User.Role != "STUDENT" {
			return identity.ErrForbidden
		}
		plan, _, e := s.planContextTx(ctx, tx, t, p, planID, true)
		if e != nil {
			return e
		}
		if one(plan.Status, "DRAFT", "CANCELLED") {
			return conflict("Lộ trình không còn nhận yêu cầu")
		}
		var task Task
		if e = tx.Where("id=? AND plan_id=? AND status='ASSIGNED'", taskID, plan.ID).Take(&task).Error; e != nil {
			return e
		}
		var progress Progress
		if e = tx.Where("task_id=? AND student_id=?", task.ID, p.User.ID).Take(&progress).Error; e != nil {
			return e
		}
		r := SupportRequest{}
		e = tx.Where("plan_id=? AND task_id=?", plan.ID, task.ID).Take(&r).Error
		if e != nil && e != gorm.ErrRecordNotFound {
			return e
		}
		if r.ID == uuid.Nil {
			r = SupportRequest{ID: uuid.New(), PlanID: plan.ID, TaskID: task.ID, StudentID: plan.StudentID, TeacherID: plan.TeacherID, CreatedAt: s.now()}
		}
		r.Status = "OPEN"
		r.TeacherReadAt = nil
		r.StudentReadAt = ptr(s.now())
		r.ResolvedAt = nil
		r.UpdatedAt = s.now()
		if e = tx.Save(&r).Error; e != nil {
			return e
		}
		m := SupportMessage{uuid.New(), r.ID, p.User.ID, "STUDENT", p.User.FullName, strings.TrimSpace(note), s.now()}
		if e = tx.Create(&m).Error; e != nil {
			return e
		}
		if e = tx.Model(&Progress{}).Where("task_id=?", task.ID).Update("difficulty_note", m.Content).Error; e != nil {
			return e
		}
		if e = notifications.LearningTx(tx, stable("support-message", m.ID), r.TeacherID, r.ID, "Học sinh cần hỗ trợ", m.Content, "/teacher/support-requests?request="+r.ID.String()); e != nil {
			return e
		}
		if e = s.before(tx, "support.difficulty"); e != nil {
			return e
		}
		out, e = s.supportViewTx(tx, r, true)
		return e
	})
	return out, e
}
func (s *Service) SupportList(ctx context.Context, t tenancy.Tenant, p identity.Principal, planID uuid.UUID, status string, countOnly bool) (any, error) {
	if status != "" && !one(status, "OPEN", "IN_PROGRESS", "RESOLVED") {
		return nil, invalid("Trạng thái không hợp lệ")
	}
	var out any
	perm := "exams.submissions"
	if planID != uuid.Nil {
		perm = "study.read"
	}
	e := s.within(ctx, t, p, perm, func(tx *gorm.DB, p identity.Principal) error {
		q := tx.Where("teacher_id=?", p.User.ID)
		if planID != uuid.Nil {
			if p.User.Role != "STUDENT" {
				return identity.ErrForbidden
			}
			if _, _, e := s.planContextTx(ctx, tx, t, p, planID, false); e != nil {
				return e
			}
			q = tx.Where("plan_id=? AND student_id=?", planID, p.User.ID)
		}
		rows := []SupportRequest{}
		if e := q.Order("updated_at DESC,id").Limit(1000).Find(&rows).Error; e != nil {
			return e
		}
		items := []any{}
		counts := map[string]int{"all": 0, "open": 0, "inProgress": 0, "resolved": 0}
		unread := 0
		for _, r := range rows {
			if _, _, e := s.planContextTx(ctx, tx, t, p, r.PlanID, false); e != nil {
				if e == identity.ErrForbidden || e == gorm.ErrRecordNotFound {
					continue
				}
				return e
			}
			counts["all"]++
			switch r.Status {
			case "OPEN":
				counts["open"]++
			case "IN_PROGRESS":
				counts["inProgress"]++
			case "RESOLVED":
				counts["resolved"]++
			}
			if r.TeacherReadAt == nil {
				unread++
			}
			if status == "" || status == r.Status {
				v, e := s.supportViewTx(tx, r, planID != uuid.Nil)
				if e != nil {
					return e
				}
				items = append(items, v)
			}
		}
		out = map[string]any{"items": items, "counts": counts, "unreadCount": unread}
		if countOnly {
			out = map[string]int{"count": unread}
		} else if planID != uuid.Nil {
			out = items
		}
		return nil
	})
	return out, e
}
func (s *Service) SupportAction(ctx context.Context, t tenancy.Tenant, p identity.Principal, planID, id uuid.UUID, action, value string) (map[string]any, error) {
	var out map[string]any
	perm := "exams.submissions"
	if action == "read" {
		perm = "study.read"
	}
	e := s.within(ctx, t, p, perm, func(tx *gorm.DB, p identity.Principal) error {
		var r SupportRequest
		if e := tx.Where("id=?", id).Take(&r).Error; e != nil {
			return e
		}
		if action == "read" {
			if p.User.Role != "STUDENT" || r.StudentID != p.User.ID || r.PlanID != planID {
				return gorm.ErrRecordNotFound
			}
		} else if p.User.Role != "TEACHER" || r.TeacherID != p.User.ID {
			return gorm.ErrRecordNotFound
		}
		if _, _, e := s.planContextTx(ctx, tx, t, p, r.PlanID, false); e != nil {
			return e
		}
		now := s.now()
		switch action {
		case "read":
			r.StudentReadAt = &now
		case "get":
			r.TeacherReadAt = &now
		case "status":
			if !one(value, "OPEN", "IN_PROGRESS", "RESOLVED") {
				return invalid("Trạng thái không hợp lệ")
			}
			r.Status = value
			r.TeacherReadAt = &now
			r.ResolvedAt = nil
			if value == "RESOLVED" {
				r.ResolvedAt = &now
			}
		case "reply":
			if !text(value, 1, 4000) {
				return invalid("Phản hồi không hợp lệ")
			}
			m := SupportMessage{uuid.New(), r.ID, p.User.ID, "TEACHER", p.User.FullName, strings.TrimSpace(value), now}
			if e := tx.Create(&m).Error; e != nil {
				return e
			}
			r.TeacherReadAt = &now
			r.StudentReadAt = nil
			if r.Status == "OPEN" {
				r.Status = "IN_PROGRESS"
			}
			if e := notifications.LearningTx(tx, stable("support-message", m.ID), r.StudentID, r.ID, "Giáo viên đã phản hồi", m.Content, "/student/learning-plans/"+r.PlanID.String()); e != nil {
				return e
			}
		default:
			return invalid("Thao tác không hợp lệ")
		}
		r.UpdatedAt = now
		if e := tx.Save(&r).Error; e != nil {
			return e
		}
		if e := s.before(tx, "support."+action); e != nil {
			return e
		}
		var e error
		out, e = s.supportViewTx(tx, r, true)
		return e
	})
	return out, e
}
