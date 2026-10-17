package attendance

import (
	"errors"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"time"
)

func (s *Service) CalendarTx(tx *gorm.DB, p identity.Principal, from, to time.Time) ([]academic.CalendarEvent, error) {
	out := []academic.CalendarEvent{}
	rows := []Session{}
	if !p.Can("attendance.read") {
		return out, nil
	}
	first, last := from.In(zone).Format("2006-01-02"), to.In(zone).Format("2006-01-02")
	if e := tx.Clauses(clause.Locking{Strength: "SHARE"}).Where("session_date>=? AND session_date<? AND status<>'DRAFT' AND id IN(SELECT session_id FROM attendance_session_recipients WHERE student_id=?)", first, last, p.User.ID).Order("id").Find(&rows).Error; e != nil {
		return out, e
	}
	for _, row := range rows {
		c, e := academic.AssignmentContextTx(tx, row.ClassID, row.SubjectID, row.TermID, "READ", time.Now().UTC())
		if e != nil {
			return out, e
		}
		current := academic.RequireCurrentStudentTx(tx, p.User.ID, row.ClassID)
		if current != nil {
			if !errors.Is(current, gorm.ErrRecordNotFound) && !errors.Is(current, identity.ErrForbidden) {
				return out, current
			}
			if row.Status != "FINALIZED" && row.ReopenedCount == 0 {
				continue
			}
		}
		day := row.SessionDate.Format("2006-01-02")
		start, e := Day(day)
		if e != nil {
			return out, e
		}
		if row.StartTime != nil {
			start, e = time.ParseInLocation("2006-01-02 15:04", day+" "+*row.StartTime, zone)
			if e != nil {
				return out, e
			}
		}
		var end *time.Time
		if row.EndTime != nil {
			at, e := time.ParseInLocation("2006-01-02 15:04", day+" "+*row.EndTime, zone)
			if e != nil {
				return out, e
			}
			end = &at
		}
		status := "OPEN"
		if row.Status == "FINALIZED" {
			var mark Record
			if e = tx.Take(&mark, "session_id=? AND student_id=?", row.ID, p.User.ID).Error; e != nil {
				return out, e
			}
			status = mark.Status
		} else if row.ReopenedCount > 0 {
			status = "UNDER_REVIEW"
		}
		title := "Điểm danh"
		if row.Label != nil {
			title += " · " + *row.Label
		}
		sub, cls := academic.CalendarLabels(c)
		out = append(out, academic.CalendarEvent{Type: "ATTENDANCE", SourceID: row.ID, Title: title, StartAt: start.UTC(), EndAt: end, Subject: sub, SchoolClass: cls, Status: status, SourceURL: "/student/activity", HistoryOnly: current != nil})
	}
	return out, nil
}
