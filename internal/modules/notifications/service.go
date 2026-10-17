package notifications

import (
	"context"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"strings"
	"time"
	"unicode/utf8"
)

type Service struct {
	Store             *tenancy.Store
	ParentExamVisible func(*gorm.DB, uuid.UUID, []uuid.UUID) (bool, error)
}
type Send struct {
	ClassID    uuid.UUID `json:"classId"`
	SubjectID  uuid.UUID `json:"subjectId"`
	Audience   string    `json:"audience"`
	TargetRole string    `json:"targetRole"`
	Title      string    `json:"title"`
	Message    string    `json:"message"`
}

func (s *Service) within(ctx context.Context, t tenancy.Tenant, p identity.Principal, permission string, fn func(*gorm.DB, identity.Principal) error) error {
	return s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		p, e := identity.AuthorizeTx(tx, p, permission)
		if e != nil {
			return e
		}
		if e = academic.GateTx(tx, false); e != nil {
			return e
		}
		return fn(tx, p)
	})
}
func (s *Service) Send(ctx context.Context, t tenancy.Tenant, p identity.Principal, system bool, in Send) (map[string]any, error) {
	in.Title = strings.TrimSpace(in.Title)
	in.Message = strings.TrimSpace(in.Message)
	if in.Title == "" || in.Message == "" || utf8.RuneCountInString(in.Title) > 160 || utf8.RuneCountInString(in.Message) > 5000 {
		return nil, identity.ErrInvalid
	}
	var out map[string]any
	permission := "notifications.send"
	if system {
		permission = "notifications.broadcast"
	}
	e := s.within(ctx, t, p, permission, func(tx *gorm.DB, p identity.Principal) error {
		var users []identity.User
		var e error
		kind := "SYSTEM"
		if system {
			if p.User.Role != "ADMIN" {
				return identity.ErrForbidden
			}
			if in.TargetRole != "" && identity.PortalRole(strings.ToLower(in.TargetRole)) == "" {
				return identity.ErrInvalid
			}
			users, e = identity.DirectoryTx(tx, identity.DirectoryQuery{Role: in.TargetRole, Active: true})
		} else {
			if p.User.Role != "TEACHER" {
				return identity.ErrForbidden
			}
			if in.Audience != "STUDENTS" && in.Audience != "PARENTS" {
				return identity.ErrInvalid
			}
			if _, e = academic.ContentContextTx(tx, p, in.ClassID, in.SubjectID, false); e != nil {
				if e == gorm.ErrRecordNotFound {
					return identity.ErrForbidden
				}
				return e
			}
			_, users, e = academic.AssignmentRosterTx(tx, in.ClassID, time.Now().UTC())
			if e != nil {
				return e
			}
			kind = "CLASS_" + in.Audience
			if in.Audience == "PARENTS" {
				ids := []uuid.UUID{}
				for _, u := range users {
					ids = append(ids, u.ID)
				}
				ids, e = academic.NotificationParentsTx(tx, ids)
				if e != nil {
					return e
				}
				users = []identity.User{}
				if len(ids) > 0 {
					users, e = identity.DirectoryTx(tx, identity.DirectoryQuery{IDs: ids, Role: "PARENT", Active: true})
				}
			}
		}
		if e != nil {
			return e
		}
		id := uuid.New()
		now := time.Now().UTC()
		count := 0
		sender := p.User.FullName
		if sender == "" {
			sender = p.User.AccountName
		}
		var class, sub *uuid.UUID
		var role *string
		if !system {
			class, sub = &in.ClassID, &in.SubjectID
		}
		if in.TargetRole != "" {
			role = &in.TargetRole
		}
		for _, u := range users {
			if u.ID == p.User.ID {
				continue
			}
			rid := uuid.NewSHA1(id, []byte(u.ID.String()))
			if e = tx.Exec("INSERT INTO notifications(id,notification_id,recipient_id,sender_id,sender_name,kind,class_id,subject_id,target_role,title,message,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(notification_id,recipient_id) DO NOTHING", rid, id, u.ID, p.User.ID, sender, kind, class, sub, role, in.Title, in.Message, now).Error; e != nil {
				return e
			}
			count++
		}
		if count == 0 {
			return &academic.Error{Status: 400, Message: "Không có người nhận phù hợp"}
		}
		out = map[string]any{"id": id, "senderId": p.User.ID, "senderName": sender, "kind": kind, "classId": class, "subjectId": sub, "targetRole": role, "title": in.Title, "message": in.Message, "createdAt": now, "recipientCount": count}
		return nil
	})
	return out, e
}
func (s *Service) Mine(ctx context.Context, t tenancy.Tenant, p identity.Principal, limit int) ([]Item, error) {
	out := []Item{}
	if limit < 1 || limit > 100 {
		return out, identity.ErrInvalid
	}
	e := s.within(ctx, t, p, "notifications.read", func(tx *gorm.DB, p identity.Principal) error {
		if p.User.Role == "PARENT" {
			var e error
			out, e = s.ParentInboxTx(tx, p, uuid.Nil, limit)
			return e
		}
		return tx.Table("notifications").Select("notification_id AS id,id AS recipient_id,sender_id,sender_name,kind,title,message,action_url,read_at,created_at,class_id,subject_id,target_role,exam_id,student_id").Where("recipient_id=?", p.User.ID).Order("created_at DESC,id DESC").Limit(limit).Find(&out).Error
	})
	return out, e
}
func (s *Service) Read(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) (map[string]any, error) {
	e := s.within(ctx, t, p, "notifications.read", func(tx *gorm.DB, p identity.Principal) error {
		if p.User.Role == "PARENT" {
			rows, e := s.ParentInboxTx(tx, p, uuid.Nil, 0)
			if e != nil {
				return e
			}
			found := false
			for _, v := range rows {
				found = found || v.ID == id
			}
			if !found {
				return gorm.ErrRecordNotFound
			}
		}
		r := tx.Exec("UPDATE notifications SET read_at=coalesce(read_at,now()) WHERE notification_id=? AND recipient_id=?", id, p.User.ID)
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return gorm.ErrRecordNotFound
		}
		return nil
	})
	return map[string]any{}, e
}
