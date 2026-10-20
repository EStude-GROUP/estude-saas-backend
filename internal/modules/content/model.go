package content

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/storage"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"strings"
	"time"
)

type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return e.Message }
func invalid(s string) error   { return &Error{400, s} }
func conflict(s string) error  { return &Error{409, s} }

type Record struct {
	ID        uuid.UUID `json:"id"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}
type State struct {
	Status         string     `json:"status"`
	PublishedAt    *time.Time `json:"publishedAt"`
	AvailableFrom  *time.Time `json:"availableFrom"`
	AvailableUntil *time.Time `json:"availableUntil"`
	DeletedAt      *time.Time `json:"deletedAt"`
	Revision       int64      `json:"revision"`
	SortOrder      int        `json:"sortOrder"`
}
type Topic struct {
	CourseOfferingID *uuid.UUID `json:"courseOfferingId,omitempty"`
	Record
	State
	ClassID     uuid.UUID `json:"classId"`
	SubjectID   uuid.UUID `json:"subjectId"`
	TeacherID   uuid.UUID `json:"teacherId"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
}

func (Topic) TableName() string { return "class_topics" }

type Lesson struct {
	Record
	State
	TopicID               uuid.UUID `json:"topicId"`
	Title                 string    `json:"title"`
	Description           string    `json:"description"`
	Content               string    `json:"content"`
	CreatedBy             uuid.UUID `json:"createdBy"`
	RequiredForCompletion bool      `json:"requiredForCompletion"`
	RequirementRevision   int64     `json:"requirementRevision"`
}
type Resource struct {
	Record
	State
	LessonID              uuid.UUID  `json:"lessonId"`
	MaterialID            *uuid.UUID `json:"materialId"`
	Title                 string     `json:"title"`
	Description           string     `json:"description"`
	Type                  string     `json:"type"`
	LinkURL               *string    `json:"linkUrl"`
	CreatedBy             uuid.UUID  `json:"createdBy"`
	RequiredForCompletion bool       `json:"requiredForCompletion"`
}

func (Resource) TableName() string { return "lesson_resources" }

type Material struct {
	Record
	TeacherID    uuid.UUID  `json:"teacherId"`
	ObjectID     uuid.UUID  `json:"-"`
	OriginalName string     `json:"originalName"`
	MimeType     string     `json:"mimeType"`
	Size         int64      `json:"size"`
	Status       string     `json:"status"`
	DeletedAt    *time.Time `json:"-"`
}

func (Material) TableName() string { return "learning_materials" }

type CatalogTopic struct {
	Record
	SubjectID   uuid.UUID `json:"subjectId"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Keyword     string    `json:"keyword"`
	IsActive    bool      `json:"isActive"`
}

func (CatalogTopic) TableName() string { return "topics" }

type ResourceView struct {
	Resource
	Material *Material `json:"material"`
}
type LessonView struct {
	Lesson
	Resources []ResourceView `json:"resources"`
}
type TopicView struct {
	Topic
	CreatedBy uuid.UUID        `json:"createdBy"`
	Subject   academic.Subject `json:"subject"`
	Lessons   []LessonView     `json:"lessons"`
	Materials []Material       `json:"materials"`
}

// Activity owners register synchronous checks before enabling assignment/exam writes.
// Content gate must also be acquired by those source writers after academic gate.
type ActivityGuard func(tx *gorm.DB, lessonIDs []uuid.UUID, action string) error
type Service struct {
	Store             *tenancy.Store
	Storage           *storage.Service
	ActivityGuards    []ActivityGuard
	ReconcileProgress func(*gorm.DB, uuid.UUID, uuid.UUID) error
}

func GateTx(tx *gorm.DB, write bool) error {
	fn := "pg_advisory_xact_lock_shared"
	if write {
		fn = "pg_advisory_xact_lock"
	}
	return tx.Exec("SELECT " + fn + "(hashtextextended(current_setting('role') || ':content',0))").Error
}
func (s *Service) within(ctx context.Context, t tenancy.Tenant, p identity.Principal, write bool, permission string, fn func(*gorm.DB, identity.Principal) error) error {
	return s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		actor, e := identity.AuthorizeTx(tx, p, strings.Fields(permission)...)
		if e != nil {
			return e
		}
		if e = academic.GateTx(tx, false); e != nil {
			return e
		}
		if e = GateTx(tx, write); e != nil {
			return e
		}
		if e = fn(tx, actor); e != nil {
			return e
		}
		if write {
			if id := academic.WorkCourseID(tx); id != uuid.Nil {
				return academic.CourseSourceTx(tx, actor, &id, "PLAN")
			}
		}
		return nil
	})
}
func record() Record {
	n := time.Now().UTC().Truncate(time.Microsecond)
	return Record{uuid.New(), n, n}
}
func state() State { return State{Status: "DRAFT", Revision: 1} }
func Visible(s State, now time.Time) bool {
	return s.DeletedAt == nil && s.Status == "PUBLISHED" && (s.AvailableFrom == nil || !now.Before(*s.AvailableFrom)) && (s.AvailableUntil == nil || now.Before(*s.AvailableUntil))
}
func teacher(tx *gorm.DB, p identity.Principal, class, subject uuid.UUID) error {
	if p.User.Role != "ADMIN" && p.User.Role != "TEACHER" {
		return identity.ErrForbidden
	}
	_, e := academic.ContentContextTx(tx, p, class, subject, false)
	return e
}
func topic(tx *gorm.DB, p identity.Principal, id uuid.UUID, student bool) (Topic, error) {
	var v Topic
	e := tx.Where("id=? AND deleted_at IS NULL", id).Take(&v).Error
	if e != nil {
		return v, e
	}
	if e = academic.CourseSourceTx(tx, p, v.CourseOfferingID, "READ"); e != nil {
		return v, e
	}
	if student {
		_, e = academic.ContentContextTx(tx, p, v.ClassID, v.SubjectID, true)
		if e == nil && !Visible(v.State, time.Now()) {
			e = gorm.ErrRecordNotFound
		}
	} else {
		e = teacher(tx, p, v.ClassID, v.SubjectID)
	}
	return v, e
}
func lesson(tx *gorm.DB, p identity.Principal, id uuid.UUID, student bool) (Lesson, Topic, error) {
	var v Lesson
	e := tx.Where("id=? AND deleted_at IS NULL", id).Take(&v).Error
	if e != nil {
		return v, Topic{}, e
	}
	parent, e := topic(tx, p, v.TopicID, student)
	if e == nil && student && !Visible(v.State, time.Now()) {
		e = gorm.ErrRecordNotFound
	}
	return v, parent, e
}
func resource(tx *gorm.DB, p identity.Principal, id uuid.UUID, student bool) (Resource, Lesson, Topic, error) {
	var v Resource
	e := tx.Where("id=? AND deleted_at IS NULL", id).Take(&v).Error
	if e != nil {
		return v, Lesson{}, Topic{}, e
	}
	l, t, e := lesson(tx, p, v.LessonID, student)
	if e == nil && student && !Visible(v.State, time.Now()) {
		e = gorm.ErrRecordNotFound
	}
	return v, l, t, e
}

const Changed = "content.changed.v1"

func audit(tx *gorm.DB, p identity.Principal, id uuid.UUID, action string) error {
	if e := tx.Exec("INSERT INTO content_audits(id,actor_id,aggregate_id,action) VALUES(?,?,?,?)", uuid.New(), p.User.ID, id, action).Error; e != nil {
		return e
	}
	return jobs.EmitFor(tx, Changed, "content.projection.v1", id, 1, uuid.New(), map[string]any{"aggregateId": id})
}
func HandleChanged(_ context.Context, tx *gorm.DB, e jobs.Event) error {
	var p struct {
		AggregateID uuid.UUID `json:"aggregateId"`
	}
	if e.EventType != Changed || e.Consumer != "content.projection.v1" || json.Unmarshal(e.Payload, &p) != nil || p.AggregateID != e.AggregateID {
		return errors.New("invalid content event")
	}
	return tx.Exec("INSERT INTO content_projection_versions(aggregate_id) VALUES(?) ON CONFLICT(aggregate_id) DO UPDATE SET revision=content_projection_versions.revision+1,updated_at=now()", e.AggregateID).Error
}
func validText(s string, min, max int) bool {
	n := len([]rune(strings.TrimSpace(s)))
	return n >= min && len([]rune(s)) <= max
}
