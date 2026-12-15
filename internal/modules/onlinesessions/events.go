package onlinesessions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"gorm.io/gorm"
)

const Reminder = "online-session.reminder.v1"

func jsonDetails(row Session, students []uuid.UUID) (json.RawMessage, error) {
	return json.Marshal(map[string]any{"title": row.Title, "description": row.Description, "organizerId": row.OrganizerID, "platform": row.Platform, "startsAt": row.StartsAt, "endsAt": row.EndsAt, "status": row.Status, "audience": row.Audience, "studentIds": students, "cancelReason": row.CancelReason, "linkFingerprint": hash(row.MeetingURL)})
}
func recipientsTx(tx *gorm.DB, row Session, c academic.Course) ([]Person, error) {
	students, e := participantsTx(tx, c)
	if e != nil {
		return nil, e
	}
	if row.Audience != "SELECTED" {
		return students, nil
	}
	ids, e := selectedTx(tx, row.ID)
	if e != nil {
		return nil, e
	}
	allow := map[uuid.UUID]bool{}
	for _, id := range ids {
		allow[id] = true
	}
	out := []Person{}
	for _, v := range students {
		if allow[v.ID] {
			out = append(out, v)
		}
	}
	return out, nil
}
func notifyPeopleTx(tx *gorm.DB, row Session, people []Person, title, message, kind string) error {
	for _, person := range people {
		id := uuid.NewSHA1(row.ID, []byte(fmt.Sprintf("%d:%s:%s", row.Revision, kind, person.ID)))
		if e := tx.Exec("INSERT INTO notifications(id,recipient_id,kind,title,message,action_url,source_id) VALUES(?,?,'SYSTEM',?,?,?,?) ON CONFLICT(id) DO NOTHING", id, person.ID, title, message, "/student/online-sessions/"+row.ID.String(), row.ID).Error; e != nil {
			return e
		}
	}
	return nil
}
func notifyTx(tx *gorm.DB, row Session, c academic.Course, title, message string) error {
	people, e := recipientsTx(tx, row, c)
	if e != nil {
		return e
	}
	return notifyPeopleTx(tx, row, people, title, row.Title+" · "+message, title)
}
func notifyChangeTx(tx *gorm.DB, before, row Session, c academic.Course, old []Person) error {
	title := "Có buổi học online mới"
	if before.Status == "SCHEDULED" {
		title = "Buổi học online đã được cập nhật"
	}
	people, e := recipientsTx(tx, row, c)
	if e != nil {
		return e
	}
	if e = notifyPeopleTx(tx, row, people, title, row.Title+" · "+row.StartsAt.In(time.FixedZone("Asia/Ho_Chi_Minh", 7*3600)).Format("15:04 02/01/2006"), "changed"); e != nil {
		return e
	}
	if before.Status == "SCHEDULED" {
		current := map[uuid.UUID]bool{}
		for _, p := range people {
			current[p.ID] = true
		}
		removed := []Person{}
		for _, p := range old {
			if !current[p.ID] {
				removed = append(removed, p)
			}
		}
		return notifyPeopleTx(tx, row, removed, "Lời mời buổi học đã thay đổi", row.Title+" · Bạn không còn trong danh sách tham gia.", "removed")
	}
	return nil
}
func scheduleTx(tx *gorm.DB, row Session, now time.Time) error {
	id := uuid.NewSHA1(row.ID, []byte(fmt.Sprintf("reminder:%d", row.Revision)))
	payload, _ := json.Marshal(map[string]any{"revision": row.Revision})
	event := jobs.Event{ID: id, EventType: Reminder, Consumer: "online-sessions.v1", AggregateID: row.ID, Payload: payload, OccurredAt: now, PayloadVersion: 1, OperationID: id}
	if e := tx.Create(&event).Error; e != nil {
		return e
	}
	tenancy.MarkOutbox(tx)
	at := row.StartsAt.Add(-15 * time.Minute)
	if at.Before(now) {
		at = now
	}
	return tx.Exec("UPDATE outbox_events SET available_at=? WHERE id=?", at, id).Error
}

// The consumer executes this transaction once per event. Re-check current
// schedule, organizer and membership; old revisions never send stale reminders.
func HandleReminder(_ context.Context, tx *gorm.DB, event jobs.Event) error {
	return remindTx(tx, event, time.Now().UTC())
}
func (s *Service) HandleReminder(_ context.Context, tx *gorm.DB, event jobs.Event) error {
	return remindTx(tx, event, s.now())
}
func remindTx(tx *gorm.DB, event jobs.Event, now time.Time) error {
	var input struct {
		Revision int64 `json:"revision"`
	}
	if event.PayloadVersion != 1 || event.EventType != Reminder || json.Unmarshal(event.Payload, &input) != nil || input.Revision < 1 {
		return asynq.SkipRetry
	}
	// Lock identity before academic, matching HTTP writers.
	var row Session
	if e := tx.Where("id=? AND deleted_at IS NULL", event.AggregateID).Take(&row).Error; errors.Is(e, gorm.ErrRecordNotFound) {
		return nil
	} else if e != nil {
		return e
	}
	actor, e := identity.ServiceActorTx(tx, row.OrganizerID, "TEACHER", "online_sessions.read")
	if errors.Is(e, gorm.ErrRecordNotFound) || errors.Is(e, identity.ErrForbidden) {
		return nil
	}
	if e != nil {
		return e
	}
	if e = academic.GateTx(tx, false); e != nil {
		return e
	}
	if e = tx.Where("id=? AND deleted_at IS NULL", event.AggregateID).Take(&row).Error; errors.Is(e, gorm.ErrRecordNotFound) {
		return nil
	} else if e != nil {
		return e
	}
	if row.OrganizerID != actor.User.ID || row.Revision != input.Revision || row.Status != "SCHEDULED" || now.Before(row.StartsAt.Add(-15*time.Minute)) || !now.Before(row.StartsAt) {
		return nil
	}
	c, e := courseTx(tx, actor, row.CourseOfferingID, "LEARN")
	if e != nil {
		var business *academic.Error
		if errors.Is(e, gorm.ErrRecordNotFound) || errors.Is(e, identity.ErrForbidden) || errors.As(e, &business) {
			return nil
		}
		return e
	}
	if e = academic.RequireWritableTx(tx, academic.AcademicScope{ClassID: c.PrimaryClassID, SubjectID: c.SubjectID, TermID: c.TermID}, now); e != nil {
		var business *academic.Error
		if errors.Is(e, gorm.ErrRecordNotFound) || errors.As(e, &business) {
			return nil
		}
		return e
	}
	return notifyTx(tx, row, c, "Sắp đến giờ học online", "Buổi học sắp bắt đầu. Mở chi tiết để vào học.")
}
func (s *Service) CalendarTx(tx *gorm.DB, p identity.Principal, from, to time.Time) ([]academic.CalendarEvent, error) {
	out := []academic.CalendarEvent{}
	if !p.Can("online_sessions.read") {
		return out, nil
	}
	rows := []Session{}
	query := tx.Where("status<>'DRAFT' AND deleted_at IS NULL AND starts_at<? AND ends_at>?", to, from)
	if p.User.Role == "TEACHER" {
		query = query.Where(`course_offering_id IN (SELECT course_offering_id FROM course_teacher_assignments WHERE teacher_id=? AND effective_to IS NULL AND effective_from<=now())`, p.User.ID)
	}
	if e := query.Order("starts_at,id").Find(&rows).Error; e != nil {
		return out, e
	}
	for _, row := range rows {
		if e := tx.Exec("SELECT set_config('estude.work_course','',true)").Error; e != nil {
			return out, e
		}
		c, e := authorizeRow(tx, p, row, false)
		if errors.Is(e, gorm.ErrRecordNotFound) {
			continue
		}
		if e != nil {
			return out, e
		}
		v, e := s.viewTx(tx, p, row, c)
		if e != nil {
			return out, e
		}
		portal := "/student"
		if p.User.Role == "TEACHER" {
			portal = "/teacher"
		}
		out = append(out, academic.CalendarEvent{Type: "ONLINE_SESSION", SourceID: row.ID, Title: row.Title, StartAt: row.StartsAt, EndAt: &row.EndsAt, Status: v.State, AvailableFrom: &v.JoinOpensAt, Subject: map[string]any{"id": c.SubjectID, "name": v.SubjectName}, SchoolClass: map[string]any{"id": c.PrimaryClassID, "name": v.ClassName, "code": v.ClassCode}, SourceURL: portal + "/online-sessions/" + row.ID.String()})
	}
	return out, nil
}
