package assignments

import (
	"context"
	"encoding/json"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/gradebook"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"strings"
	"time"
)

type RecipientInput struct {
	Revision *int64     `json:"revision"`
	Reason   string     `json:"reason"`
	Excused  *bool      `json:"excused"`
	DueAt    *time.Time `json:"dueAt"`
	CutoffAt *time.Time `json:"cutoffAt"`
}

func (s *Service) RecipientChange(ctx context.Context, t tenancy.Tenant, p identity.Principal, id, student uuid.UUID, in RecipientInput, extension bool) (any, error) {
	var out any
	if in.Revision == nil || *in.Revision < 0 || len([]rune(strings.TrimSpace(in.Reason))) < 2 || len([]rune(in.Reason)) > 1000 {
		return out, invalid("Cần revision và lý do hợp lệ")
	}
	e := s.within(ctx, t, p, true, "teaching.update academic.update", func(tx *gorm.DB, a identity.Principal) error {
		row, e := load(tx, id)
		if e != nil {
			return e
		}
		_, top, c, e := s.teacher(tx, a, row, !extension, "PLAN")
		if e != nil {
			return e
		}
		r, e := recipient(tx, id, student)
		if e != nil && (!extension || e != gorm.ErrRecordNotFound) {
			return e
		}
		before := r
		now := s.now()
		action := "EXCUSED"
		if extension {
			if row.Status != "PUBLISHED" || row.Revision != *in.Revision {
				return conflict("Bài tập chưa công bố hoặc vừa thay đổi")
			}
			if len([]rune(strings.TrimSpace(in.Reason))) < 3 || in.DueAt == nil || in.CutoffAt == nil {
				return invalid("Gia hạn cần lý do và thời gian có múi giờ")
			}
			due, cutoff := in.DueAt.UTC(), in.CutoffAt.UTC()
			test := row
			test.DueAt = &due
			test.CutoffAt = &cutoff
			if e = ValidateDeadlines(test); e != nil {
				return e
			}
			if !cutoff.After(now) || row.DueAt != nil && due.Before(*row.DueAt) || row.CutoffAt != nil && cutoff.Before(*row.CutoffAt) {
				return invalid("Không được rút ngắn thời hạn chung")
			}
			l, _, _, e := s.teacher(tx, a, row, false, "PLAN")
			if e != nil {
				return e
			}
			if due.Before(c.Term.StartsAt) || cutoff.After(c.Term.EndsAt) || l.AvailableUntil != nil && cutoff.After(*l.AvailableUntil) || top.AvailableUntil != nil && cutoff.After(*top.AvailableUntil) {
				return conflict("Gia hạn phải nằm trong học kỳ và lịch mở nội dung cha")
			}
			if r.ExcusedAt != nil {
				return conflict("Bỏ miễn trước khi gia hạn")
			}
			old, e := effective(row, r)
			if e != nil {
				return e
			}
			if len(r.LearningOverride) > 0 && (old.DueAt != nil && due.Before(*old.DueAt) || old.CutoffAt != nil && cutoff.Before(*old.CutoffAt)) {
				return conflict("Không rút ngắn gia hạn cá nhân")
			}
			en, e := academic.ContentEnrollmentTx(tx, student, top.ClassID)
			if e != nil {
				return e
			}
			users, e := identity.DirectoryTx(tx, identity.DirectoryQuery{IDs: []uuid.UUID{student}, Role: "STUDENT", Active: true})
			if e != nil {
				return e
			}
			if len(users) != 1 {
				return gorm.ErrRecordNotFound
			}
			if r.ID == uuid.Nil {
				r = Recipient{ID: uuid.New(), AssignmentID: id, StudentID: student, EnrollmentID: en.ID, StudentName: users[0].FullName, StudentAccount: users[0].AccountName, AssignedAt: now}
				action = "LATE_ENROLLMENT_ASSIGNED"
			} else {
				action = "INDIVIDUAL_EXTENSION"
			}
			r.EnrollmentID = en.ID
			r.LearningOverride, _ = json.Marshal(Override{due, cutoff, strings.TrimSpace(in.Reason), a.User.ID, now})
			row.Revision++
			row.UpdatedAt = now
			if e = tx.Save(&row).Error; e != nil {
				return e
			}
		} else {
			if in.Excused == nil {
				return invalid("Cần trạng thái miễn bài")
			}
			if r.Revision != *in.Revision {
				return conflict("Trạng thái học sinh vừa thay đổi")
			}
			r.ExcusedAt = nil
			r.ExcusedBy = nil
			action = "EXCUSE_REMOVED"
			if *in.Excused {
				r.ExcusedAt = &now
				r.ExcusedBy = &a.User.ID
				action = "EXCUSED"
			}
			r.ExcuseReason = strings.TrimSpace(in.Reason)
			item, e := s.item(tx, a, row, c)
			if e != nil {
				return e
			}
			change := gradebook.Change{Item: item, StudentID: student, Evaluation: "NOT_GRADED", ActorID: a.User.ID, Publish: true, At: now, Reason: in.Reason}
			if *in.Excused {
				change.Evaluation = "EXCUSED"
			} else {
				best, e := selected(tx, id, student)
				if e != nil {
					return e
				}
				if best != nil {
					change.Evaluation = "GRADED"
					v, e := gradebook.Normalize(*best.ReturnedScore, best.MaxScore, item.MaxScore)
					if e != nil {
						return e
					}
					change.Score = &v
					change.AttemptID = &best.ID
					change.GradedAt = best.GradedAt
					if best.ReturnedFeedback != nil {
						change.Feedback = *best.ReturnedFeedback
					}
				}
			}
			if _, e = gradebook.SetSourceTx(tx, change); e != nil {
				return e
			}
		}
		r.Revision++
		if e = tx.Save(&r).Error; e != nil {
			return e
		}
		if e = s.audit(tx, a, row, nil, &student, action, in.Reason, before, r); e != nil {
			return e
		}
		if e = s.finish(tx, row, Changed, nil, &student); e != nil {
			return e
		}
		if extension {
			out = map[string]any{"recipient": r, "assignmentRevision": row.Revision}
		} else {
			out = r
		}
		return nil
	})
	return out, e
}
