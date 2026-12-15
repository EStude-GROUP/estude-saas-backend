package exams

import (
	"errors"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"time"
)

// TeacherCalendarTx returns published schedules in the teacher's authorized
// courses. It includes an exam closing at the start of the requested range so
// the teacher can see that closing milestone as well as opening milestones.
func (s *Service) TeacherCalendarTx(tx *gorm.DB, p identity.Principal, from, to time.Time) ([]academic.CalendarEvent, error) {
	out := []academic.CalendarEvent{}
	if p.User.Role != "TEACHER" || !p.Can("exams.read") {
		return out, nil
	}
	var rows []Exam
	if err := tx.Omit("questions").Where(`published AND deleted_at IS NULL AND archived_at IS NULL AND (settings->>'startsAt')::timestamptz<? AND (settings->>'endsAt')::timestamptz>=?`, to, from).Order("id").Find(&rows).Error; err != nil {
		return out, err
	}
	for _, row := range rows {
		if err := tx.Exec("SELECT set_config('estude.work_course','',true)").Error; err != nil {
			return out, err
		}
		context, err := s.teacher(tx, p, row, "READ")
		if errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, identity.ErrForbidden) {
			continue
		}
		if err != nil {
			return out, err
		}
		subject, class := academic.CalendarLabels(context)
		if context.Subject.VietnameseName != "" {
			subject["name"] = context.Subject.VietnameseName
		}
		out = append(out, academic.CalendarEvent{Type: "EXAM", SourceID: row.ID, Title: row.Title, StartAt: row.Settings.StartsAt, EndAt: &row.Settings.EndsAt, Status: status(row, s.now()), Subject: subject, SchoolClass: class, SourceURL: "/teacher/exams/" + row.ID.String()})
	}
	return out, nil
}

func (s *Service) CalendarTx(tx *gorm.DB, p identity.Principal, from, to time.Time) ([]academic.CalendarEvent, error) {
	out := []academic.CalendarEvent{}
	rows := []Exam{}
	// Filter by both effective personal windows and server-owned continuation intervals.
	if e := tx.Omit("questions").Where(`id IN(SELECT exam_id FROM exam_recipients r WHERE r.student_id=? AND coalesce((r.learning_override->>'startsAt')::timestamptz,(exams.settings->>'startsAt')::timestamptz)<? AND coalesce((r.learning_override->>'endsAt')::timestamptz,(exams.settings->>'endsAt')::timestamptz)>?) OR id IN(SELECT exam_id FROM exam_attempts WHERE student_id=? AND status='IN_PROGRESS' AND started_at<? AND expires_at>?)`, p.User.ID, to, from, p.User.ID, to, from).Order("id").Find(&rows).Error; e != nil {
		return out, e
	}
	for _, v := range rows {
		if e := tx.Exec("SELECT set_config('estude.work_course','',true)").Error; e != nil {
			return out, e
		}
		if v.DeletedAt != nil || v.ArchivedAt != nil {
			continue
		}
		r, e := rec(tx, v.ID, p.User.ID)
		if e != nil && e != gorm.ErrRecordNotFound {
			return out, e
		}
		policy, e := effective(v, r)
		if e != nil {
			return out, e
		}
		own := []Attempt{}
		if e = tx.Where("exam_id=? AND student_id=?", v.ID, p.User.ID).Order("started_at DESC,id DESC").Find(&own).Error; e != nil {
			return out, e
		}
		access := calendarMembership(tx, p, v, r)
		current := access == nil
		if access != nil && !errors.Is(access, gorm.ErrRecordNotFound) && !errors.Is(access, identity.ErrForbidden) {
			var ae *academic.Error
			if !errors.As(access, &ae) {
				return out, access
			}
		}
		var running *Attempt
		for i := range own {
			if own[i].Status == "IN_PROGRESS" && s.now().Before(own[i].ExpiresAt) && s.continuation(tx, v, own[i]) == nil {
				running = &own[i]
				break
			}
		}
		if !current && running == nil && len(own) == 0 {
			continue
		}
		if !v.Published && running == nil {
			continue
		}
		start, end := policy.Settings.StartsAt, policy.Settings.EndsAt
		if running != nil {
			start, end = running.StartedAt, running.ExpiresAt
		}
		if !start.Before(to) || !end.After(from) {
			continue
		}
		c, e := academic.AssignmentContextTx(tx, v.ClassID, v.SubjectID, v.TermID, "READ", s.now())
		if e != nil {
			return out, e
		}
		sub, cls := academic.CalendarLabels(c)
		state := "OPEN"
		if s.now().Before(policy.Settings.StartsAt) {
			state = "UPCOMING"
		} else if !s.now().Before(policy.Settings.EndsAt) {
			state = "ENDED"
		}
		if len(own) > 0 {
			state = "SUBMITTED"
		}
		for _, a := range own {
			if a.GradingStatus == "FINALIZED" {
				state = "FINALIZED"
				break
			}
		}
		personal := len(r.LearningOverride) > 0 && string(r.LearningOverride) != "null"
		if personal && s.now().Before(policy.Settings.StartsAt) {
			state = "UPCOMING"
		}
		if running != nil {
			state = "IN_PROGRESS"
		}
		url := "/student/exams/" + v.ID.String()
		if running != nil {
			url = "/student/attempts/" + running.ID.String()
		}
		out = append(out, academic.CalendarEvent{Type: "EXAM", SourceID: v.ID, Title: v.Title, StartAt: start, EndAt: &end, AvailableFrom: &policy.Settings.StartsAt, Subject: sub, SchoolClass: cls, Status: state, SourceURL: url, HasPersonalSchedule: personal, CanStart: current && learningWritable(tx, v, s.now()) && running == nil && s.now().Before(policy.Settings.EndsAt) && !s.now().Before(policy.Settings.StartsAt) && len(own) < policy.Settings.AttemptsAllowed, CanResume: running != nil, HistoryOnly: !current})
	}
	return out, nil
}

// Calendar metadata stays visible for upcoming/closed terms. Starting remains
// governed by the same live academic window as the attempt command.
func calendarMembership(tx *gorm.DB, p identity.Principal, v Exam, r Recipient) error {
	if !v.Published || v.ArchivedAt != nil || v.DeletedAt != nil || r.ID == uuid.Nil {
		return gorm.ErrRecordNotFound
	}
	if e := academic.CourseSourceTx(tx, p, v.CourseOfferingID, "READ"); e != nil {
		return e
	}
	en, e := academic.ContentEnrollmentTx(tx, p.User.ID, v.ClassID)
	if e != nil {
		return e
	}
	if en.ID != r.EnrollmentID {
		return gorm.ErrRecordNotFound
	}
	if _, e = academic.ContentContextTx(tx, p, v.ClassID, v.SubjectID, true); e != nil {
		return e
	}
	if v.LessonID != nil {
		_, _, e = content.AuthorizeStudentLessonTx(tx, p, *v.LessonID)
	}
	return e
}
func learningWritable(tx *gorm.DB, v Exam, now time.Time) bool {
	_, e := academic.AssignmentContextTx(tx, v.ClassID, v.SubjectID, v.TermID, "LEARN", now)
	return e == nil
}
