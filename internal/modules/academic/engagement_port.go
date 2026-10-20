package academic

import (
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Attendance takes a snapshot of current members who joined before the local day ends.
func AttendanceRosterTx(tx *gorm.DB, class uuid.UUID, end time.Time) ([]Enrollment, []identity.User, error) {
	rows := []Enrollment{}
	if e := tx.Where("class_id=? AND is_active AND left_at IS NULL AND joined_at<?", class, end).Order("student_id").Find(&rows).Error; e != nil {
		return nil, nil, e
	}
	var filterErr error
	rows, filterErr = CourseRosterTx(tx, rows)
	if filterErr != nil {
		return nil, nil, filterErr
	}
	ids := []uuid.UUID{}
	for _, r := range rows {
		ids = append(ids, r.StudentID)
	}
	if len(ids) == 0 {
		return rows, []identity.User{}, nil
	}
	us, e := identity.DirectoryTx(tx, identity.DirectoryQuery{IDs: ids, Role: "STUDENT", Active: true})
	return rows, us, e
}
func ChatParticipantTx(tx *gorm.DB, p identity.Principal, class uuid.UUID) error {
	c, e := requireClass(tx, class)
	if e != nil {
		return e
	}
	if !c.IsActive {
		return identity.ErrForbidden
	}
	switch p.User.Role {
	case "STUDENT":
		e := RequireCurrentStudentTx(tx, p.User.ID, class)
		if e == gorm.ErrRecordNotFound {
			return identity.ErrForbidden
		}
		return e
	case "TEACHER":
		var n int64
		if e = tx.Model(&Homeroom{}).Where("class_id=? AND teacher_id=? AND is_active AND ended_at IS NULL", class, p.User.ID).Count(&n).Error; e != nil {
			return e
		}
		if n > 0 {
			return nil
		}
		var rows []Assignment
		now := time.Now().UTC()
		if e = tx.Where("class_id=? AND teacher_id=? AND is_active AND effective_from<=? AND (effective_to IS NULL OR effective_to>?)", class, p.User.ID, now, now).Find(&rows).Error; e != nil {
			return e
		}
		for _, r := range rows {
			if sub, e := requireSubject(tx, r.SubjectID); e == nil && sub.IsActive {
				return nil
			}
		}
	}
	return identity.ErrForbidden
}
func NotificationParentsTx(tx *gorm.DB, students []uuid.UUID) ([]uuid.UUID, error) {
	ids := []uuid.UUID{}
	if len(students) == 0 {
		return ids, nil
	}
	var links []Link
	if e := tx.Where("student_id IN ? AND status='ACTIVE'", students).Find(&links).Error; e != nil {
		return nil, e
	}
	seen := map[uuid.UUID]bool{}
	for _, l := range links {
		if !seen[l.ParentID] {
			seen[l.ParentID] = true
			ids = append(ids, l.ParentID)
		}
	}
	return ids, nil
}

type CalendarEvent struct {
	Type                string         `json:"type"`
	SourceID            uuid.UUID      `json:"sourceId"`
	Title               string         `json:"title"`
	StartAt             time.Time      `json:"startAt"`
	EndAt               *time.Time     `json:"endAt"`
	DueAt               *time.Time     `json:"dueAt"`
	AvailableFrom       *time.Time     `json:"availableFrom"`
	Subject             map[string]any `json:"subject"`
	SchoolClass         map[string]any `json:"schoolClass"`
	Status              string         `json:"status"`
	SourceURL           string         `json:"sourceUrl"`
	HasPersonalSchedule bool           `json:"hasPersonalSchedule"`
	CanStart            bool           `json:"canStart"`
	CanSubmit           bool           `json:"canSubmit"`
	CanResume           bool           `json:"canResume"`
	HistoryOnly         bool           `json:"historyOnly,omitempty"`
}

func CalendarLabels(c AssignmentContext) (map[string]any, map[string]any) {
	return map[string]any{"id": c.Subject.ID, "name": c.Subject.Name}, map[string]any{"id": c.Class.ID, "name": c.Class.Name, "code": c.Class.Code}
}

func CalendarRevisionTx(tx *gorm.DB) (int64, error) {
	var revision int64
	e := tx.Raw("SELECT revision FROM academic_calendar_state WHERE id='current'").Scan(&revision).Error
	return revision, e
}
