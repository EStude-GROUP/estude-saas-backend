package progress

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/assignments"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/EStude-IUH/estude-backend/internal/modules/exams"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"math"
	"strings"
	"time"
)

type Completion struct {
	ID                  uuid.UUID       `json:"-"`
	StudentID           uuid.UUID       `json:"-"`
	LessonID            uuid.UUID       `json:"-"`
	RequirementRevision int64           `json:"requirementRevision"`
	RequirementSnapshot json.RawMessage `json:"-" gorm:"type:jsonb"`
	CompletedAt         time.Time       `json:"completedAt"`
}

func (Completion) TableName() string { return "student_lesson_completions" }

type Service struct {
	Store        *tenancy.Store
	Now          func() time.Time
	BeforeCommit func(*gorm.DB, string) error
}

func (s *Service) within(ctx context.Context, t tenancy.Tenant, p identity.Principal, permissions string, fn func(*gorm.DB, identity.Principal) error) error {
	return s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		p, e := identity.AuthorizeTx(tx, p, strings.Fields(permissions)...)
		if e != nil {
			return e
		}
		if e = academic.GateTx(tx, false); e != nil {
			return e
		}
		if e = content.GateTx(tx, false); e != nil {
			return e
		}
		return fn(tx, p)
	})
}
func percentage(done, total int) float64 {
	if total == 0 {
		return 0
	}
	return math.Round(float64(done)*10000/float64(total)) / 100
}
func persist(tx *gorm.DB, student, lesson uuid.UUID, revision int64, activities []content.ActivityEvidence, at time.Time) error {
	snapshot, e := json.Marshal(map[string]any{"required": activities})
	if e != nil {
		return e
	}
	row := Completion{ID: uuid.New(), StudentID: student, LessonID: lesson, RequirementRevision: revision, RequirementSnapshot: snapshot, CompletedAt: at}
	result := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "student_id"}, {Name: "lesson_id"}, {Name: "requirement_revision"}}, DoNothing: true}).Create(&row)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 1 {
		return tx.Exec("INSERT INTO progress_audits(id,student_id,lesson_id,action,requirement_revision) VALUES(?,?,?,'LESSON_COMPLETED',?)", uuid.New(), student, lesson, revision).Error
	}
	return nil
}
func (s *Service) evaluate(tx *gorm.DB, student, class, subject uuid.UUID, save bool) (map[string]any, error) {
	now := s.now()
	topics, e := content.ProgressContentTx(tx, class, subject, student, now)
	if e != nil {
		return nil, e
	}
	topicViews := []map[string]any{}
	total, done, inProgress := 0, 0, 0
	for _, topic := range topics {
		lessons := []map[string]any{}
		requiredLessons, completedLessons, startedLessons := 0, 0, 0
		for _, pl := range topic.Lessons {
			l := pl.Lesson
			activities := append([]content.ActivityEvidence{}, pl.Resources...)
			a, e := assignments.ProgressActivitiesTx(tx, l.ID, student, now)
			if e != nil {
				return nil, e
			}
			activities = append(activities, a...)
			x, e := exams.ProgressActivitiesTx(tx, l.ID, student, now)
			if e != nil {
				return nil, e
			}
			activities = append(activities, x...)
			required := []content.ActivityEvidence{}
			satisfied := 0
			started := false
			completedAt := time.Time{}
			for _, a := range activities {
				if a.Required {
					required = append(required, a)
					started = started || a.Status != "NOT_STARTED"
					if a.Status == "COMPLETED" || a.Status == "EXCUSED" {
						satisfied++
						if a.CompletedAt != nil && a.CompletedAt.After(completedAt) {
							completedAt = *a.CompletedAt
						}
					}
				}
			}
			var old []Completion
			if e = tx.Where("student_id=? AND lesson_id=?", student, l.ID).Order("completed_at DESC,requirement_revision DESC").Find(&old).Error; e != nil {
				return nil, e
			}
			var current, prior *Completion
			for i := range old {
				if old[i].RequirementRevision == l.RequirementRevision {
					current = &old[i]
				}
				if prior == nil {
					prior = &old[i]
				}
			}
			natural := len(required) > 0 && satisfied == len(required)
			if natural && current == nil && save {
				if e = persist(tx, student, l.ID, l.RequirementRevision, required, completedAt); e != nil {
					return nil, e
				}
			}
			status := "NOT_STARTED"
			percent := percentage(satisfied, len(required))
			var revision any
			var at *time.Time
			if prior != nil {
				revision = prior.RequirementRevision
				at = &prior.CompletedAt
			}
			if current != nil {
				revision = current.RequirementRevision
				at = &current.CompletedAt
			}
			if natural {
				revision = l.RequirementRevision
				at = &completedAt
			}
			if prior != nil || natural {
				status = "COMPLETED"
				percent = 100
			} else if started {
				status = "IN_PROGRESS"
			}
			protected := prior != nil && current == nil && !natural && prior.RequirementRevision != l.RequirementRevision
			lessons = append(lessons, map[string]any{"id": l.ID, "title": l.Title, "required": l.RequiredForCompletion, "status": status, "percent": percent, "completedActivities": satisfied, "requiredActivities": len(required), "requirementRevision": l.RequirementRevision, "completedRevision": revision, "completedAt": at, "protectedByPriorRevision": protected, "activities": activities})
			if l.RequiredForCompletion {
				requiredLessons++
				if status == "COMPLETED" {
					completedLessons++
				} else if status == "IN_PROGRESS" {
					startedLessons++
				}
			}
		}
		state := "NOT_STARTED"
		if requiredLessons > 0 && completedLessons == requiredLessons {
			state = "COMPLETED"
		} else if completedLessons > 0 || startedLessons > 0 {
			state = "IN_PROGRESS"
		}
		topicViews = append(topicViews, map[string]any{"id": topic.Topic.ID, "name": topic.Topic.Name, "status": state, "percent": percentage(completedLessons, requiredLessons), "completedLessons": completedLessons, "requiredLessons": requiredLessons, "lessons": lessons})
		total += requiredLessons
		done += completedLessons
		inProgress += startedLessons
	}
	return map[string]any{"classId": class, "subjectId": subject, "studentId": student, "percent": percentage(done, total), "completedLessons": done, "requiredLessons": total, "inProgressLessons": inProgress, "notStartedLessons": total - done - inProgress, "topics": topicViews}, nil
}
func (s *Service) Student(ctx context.Context, t tenancy.Tenant, p identity.Principal, class, subject uuid.UUID) (map[string]any, error) {
	var out map[string]any
	e := s.within(ctx, t, p, "learning.read", func(tx *gorm.DB, p identity.Principal) error {
		if e := content.ProgressStudentContextTx(tx, p, class, subject); e != nil {
			return e
		}
		save, e := canPersist(tx, class, s.now())
		if e != nil {
			return e
		}
		out, e = s.evaluate(tx, p.User.ID, class, subject, save)
		return e
	})
	return out, e
}
func (s *Service) Teacher(ctx context.Context, t tenancy.Tenant, p identity.Principal, class, subject uuid.UUID) (map[string]any, error) {
	var out map[string]any
	e := s.within(ctx, t, p, "teaching.read academic.read", func(tx *gorm.DB, p identity.Principal) error {
		if _, e := academic.ContentContextTx(tx, p, class, subject, false); e != nil {
			return e
		}
		_, users, e := academic.AssignmentRosterTx(tx, class, s.now())
		if e != nil {
			return e
		}
		students := []map[string]any{}
		for _, u := range users {
			v, e := s.evaluate(tx, u.ID, class, subject, false)
			if e != nil {
				return e
			}
			v["fullName"] = u.FullName
			v["accountName"] = u.AccountName
			students = append(students, v)
		}
		out = map[string]any{"classId": class, "subjectId": subject, "students": students}
		return nil
	})
	return out, e
}
func (s *Service) CompleteEmpty(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) (map[string]any, error) {
	var out map[string]any
	e := s.within(ctx, t, p, "learning.read", func(tx *gorm.DB, p identity.Principal) error {
		l, topic, e := content.AuthorizeStudentLessonTx(tx, p, id)
		if e != nil {
			return e
		}
		if e = academic.ProgressWritableTx(tx, topic.ClassID, s.now()); e != nil {
			return e
		}
		result, e := s.evaluate(tx, p.User.ID, topic.ClassID, topic.SubjectID, false)
		if e != nil {
			return e
		}
		for _, t := range result["topics"].([]map[string]any) {
			for _, lesson := range t["lessons"].([]map[string]any) {
				if lesson["id"] == id {
					if lesson["requiredActivities"].(int) != 0 {
						return &academic.Error{Status: 409, Message: "Bài học còn hoạt động bắt buộc"}
					}
					if e = persist(tx, p.User.ID, id, l.RequirementRevision, []content.ActivityEvidence{}, s.now()); e != nil {
						return e
					}
					if s.BeforeCommit != nil {
						if e = s.BeforeCommit(tx, "EMPTY_LESSON_COMPLETED"); e != nil {
							return e
						}
					}
					out = map[string]any{"lessonId": id, "status": "COMPLETED"}
					return nil
				}
			}
		}
		return gorm.ErrRecordNotFound
	})
	return out, e
}
func (s *Service) History(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) (map[string]any, error) {
	var out map[string]any
	e := s.within(ctx, t, p, "learning.read", func(tx *gorm.DB, p identity.Principal) error {
		if p.User.Role != "STUDENT" {
			return identity.ErrForbidden
		}
		rows := []Completion{}
		if e := tx.Where("student_id=? AND lesson_id=?", p.User.ID, id).Order("requirement_revision").Find(&rows).Error; e != nil {
			return e
		}
		if len(rows) == 0 {
			return gorm.ErrRecordNotFound
		}
		out = map[string]any{"lessonId": id, "completions": rows}
		return nil
	})
	return out, e
}
func (s *Service) ReconcileTx(tx *gorm.DB, student, lesson uuid.UUID) error {
	l, t, e := content.ProgressLessonContextTx(tx, lesson)
	if e != nil {
		return e
	}
	if !content.Visible(l.State, s.now()) || !content.Visible(t.State, s.now()) {
		return nil
	}
	save, e := canPersist(tx, t.ClassID, s.now())
	if e != nil {
		return e
	}
	if !save {
		return nil
	}
	if _, e = academic.ContentEnrollmentTx(tx, student, t.ClassID); e == gorm.ErrRecordNotFound {
		return nil
	} else if e != nil {
		return e
	}
	_, e = s.evaluate(tx, student, t.ClassID, t.SubjectID, true)
	return e
}

// A closed academic window permits historical reads, but never new completion rows.
func canPersist(tx *gorm.DB, class uuid.UUID, at time.Time) (bool, error) {
	e := academic.ProgressWritableTx(tx, class, at)
	if e == nil {
		return true, nil
	}
	var business *academic.Error
	if errors.As(e, &business) && business.Status == 409 {
		return false, nil
	}
	return false, e
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}
