package assignments

import (
	"errors"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"gorm.io/gorm"
	"time"
)

// Calendar uses the same current-membership, visibility and exception policy as submission.
func (s *Service) CalendarTx(tx *gorm.DB, p identity.Principal, from, to time.Time) ([]academic.CalendarEvent, error) {
	out := []academic.CalendarEvent{}
	rows := []Assignment{}
	if e := tx.Where("status='PUBLISHED' AND published_at IS NOT NULL AND deleted_at IS NULL AND id IN(SELECT assignment_id FROM assignment_recipients WHERE student_id=? AND ((learning_override->>'dueAt')::timestamptz>=? AND (learning_override->>'dueAt')::timestamptz<? OR (learning_override IS NULL OR learning_override='null'::jsonb) AND lms_assignments.due_at>=? AND lms_assignments.due_at<?))", p.User.ID, from, to, from, to).Order("id").Find(&rows).Error; e != nil {
		return out, e
	}
	for _, row := range rows {
		r, _, top, policy, e := s.active(tx, p, row, true)
		if e != nil {
			if errors.Is(e, gorm.ErrRecordNotFound) || errors.Is(e, identity.ErrForbidden) {
				continue
			}
			var ae *academic.Error
			if errors.As(e, &ae) {
				continue
			}
			return out, e
		}
		if policy.DueAt == nil || policy.DueAt.Before(from) || !policy.DueAt.Before(to) {
			continue
		}
		c, e := academic.AssignmentContextTx(tx, top.ClassID, top.SubjectID, row.TermID, "READ", s.now())
		if e != nil {
			return out, e
		}
		own, e := attempts(tx, row.ID, p.User.ID, true)
		if e != nil {
			return out, e
		}
		state := "OPEN"
		window := Window(policy, s.now())
		switch window {
		case "NOT_OPEN":
			state = "UPCOMING"
		case "LATE":
			state = "OVERDUE"
		case "CLOSED":
			state = "CLOSED"
		}
		if len(own) > 0 {
			state = "SUBMITTED"
		}
		if r.ExcusedAt != nil {
			state = "EXCUSED"
		}
		_, writable := academic.AssignmentContextTx(tx, top.ClassID, top.SubjectID, row.TermID, "LEARN", s.now())
		sub, cls := academic.CalendarLabels(c)
		out = append(out, academic.CalendarEvent{Type: "ASSIGNMENT_DEADLINE", SourceID: row.ID, Title: row.Title, StartAt: *policy.DueAt, DueAt: policy.DueAt, AvailableFrom: policy.AvailableFrom, Subject: sub, SchoolClass: cls, Status: state, SourceURL: "/student/assignments/" + row.ID.String(), HasPersonalSchedule: len(r.LearningOverride) > 0 && string(r.LearningOverride) != "null", CanSubmit: writable == nil && r.ExcusedAt == nil && attemptsAllowed(policy, r) && (window == "ON_TIME" || window == "LATE")})
	}
	return out, nil
}
