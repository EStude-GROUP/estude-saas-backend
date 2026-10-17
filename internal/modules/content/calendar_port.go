package content

import (
	"errors"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"gorm.io/gorm"
	"time"
)

// Only published lessons currently visible to this enrollment contribute opening milestones.
// An availability date is not interpreted as a scheduled classroom meeting.
func (s *Service) CalendarTx(tx *gorm.DB, p identity.Principal, from, to time.Time) ([]academic.CalendarEvent, error) {
	out := []academic.CalendarEvent{}
	rows := []Lesson{}
	if e := tx.Where("status='PUBLISHED' AND deleted_at IS NULL AND available_from>=? AND available_from<? AND topic_id IN(SELECT id FROM class_topics WHERE class_id IN(SELECT class_id FROM class_student_enrollments WHERE student_id=? AND is_active AND left_at IS NULL))", from, to, p.User.ID).Order("id").Find(&rows).Error; e != nil {
		return out, e
	}
	for _, l := range rows {
		_, top, e := AuthorizeStudentLessonTx(tx, p, l.ID)
		if e != nil {
			if errors.Is(e, gorm.ErrRecordNotFound) || errors.Is(e, identity.ErrForbidden) {
				continue
			}
			return out, e
		}
		c, e := academic.ContentContextTx(tx, p, top.ClassID, top.SubjectID, true)
		if e != nil {
			return out, e
		}
		out = append(out, academic.CalendarEvent{Type: "LESSON_AVAILABLE", SourceID: l.ID, Title: l.Title, StartAt: *l.AvailableFrom, AvailableFrom: l.AvailableFrom, Status: "OPEN", Subject: map[string]any{"id": c.Subject.ID, "name": c.Subject.Name}, SchoolClass: map[string]any{"id": c.SchoolClass.ID, "name": c.SchoolClass.Name, "code": c.SchoolClass.Code}, SourceURL: "/student/courses/" + top.ClassID.String() + "/" + top.SubjectID.String()})
	}
	return out, nil
}
