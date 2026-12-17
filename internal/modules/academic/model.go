package academic

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode"

	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"golang.org/x/text/unicode/norm"
	"gorm.io/gorm"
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
type Live struct {
	IsActive  bool       `json:"isActive"`
	DeletedAt *time.Time `json:"deletedAt"`
}
type Year struct {
	Record
	Live
	Name             string    `json:"name"`
	StartsAt         time.Time `json:"startsAt"`
	EndsAt           time.Time `json:"endsAt"`
	DateBoundaryMode string    `json:"dateBoundaryMode"`
	Status           string    `json:"status"`
}

func (Year) TableName() string { return "academic_years" }

type Term struct {
	Record
	Live
	AcademicYearID   uuid.UUID `json:"academicYearId"`
	Name             string    `json:"name"`
	StartsAt         time.Time `json:"startsAt"`
	EndsAt           time.Time `json:"endsAt"`
	DateBoundaryMode string    `json:"dateBoundaryMode"`
	Status           string    `json:"status"`
	DisplayOrder     int       `json:"displayOrder"`
	GradeRevision    int64     `json:"gradeRevision"`
}

func (Term) TableName() string { return "terms" }

type Subject struct {
	Record
	Live
	Code                      string                 `json:"code"`
	Name                      string                 `json:"name"`
	VietnameseName            string                 `json:"vietnameseName"`
	Description               string                 `json:"description"`
	GradebookPolicy           SubjectGradebookPolicy `json:"gradebookPolicy" gorm:"embedded;embeddedPrefix:gradebook_"`
	Keyword                   string                 `json:"keyword"`
	CreatedByID               *uuid.UUID             `json:"createdById"`
	CanDeactivate             *bool                  `json:"canDeactivate,omitempty" gorm:"-"`
	DeactivationBlockedReason string                 `json:"deactivationBlockedReason,omitempty" gorm:"-"`
}
type GradeComponent struct {
	Record
	Live
	SubjectID                      uuid.UUID `json:"subjectId"`
	Code                           string    `json:"code"`
	Name                           string    `json:"name"`
	RequiredColumns                int       `json:"requiredColumns"`
	Weight                         float64   `json:"weight"`
	TeacherCanConfigureCalculation bool      `json:"teacherCanConfigureCalculation"`
	SortOrder                      int       `json:"sortOrder"`
}
type Class struct {
	Record
	Live
	AcademicYearID uuid.UUID `json:"academicYearId"`
	Code           string    `json:"code"`
	Name           string    `json:"name"`
	Keyword        string    `json:"keyword"`
	// GradeLevelID points into the school's catalogue; nil when not assigned.
	GradeLevelID *uuid.UUID `json:"gradeLevelId"`
}

func (Class) TableName() string { return "school_classes" }

type Homeroom struct {
	Record
	ClassID    uuid.UUID  `json:"classId"`
	TeacherID  uuid.UUID  `json:"teacherId"`
	AssignedAt time.Time  `json:"assignedAt"`
	EndedAt    *time.Time `json:"endedAt"`
	IsActive   bool       `json:"isActive"`
}

func (Homeroom) TableName() string { return "class_teacher_assignments" }

type Enrollment struct {
	Record
	ClassID        uuid.UUID  `json:"classId"`
	AcademicYearID uuid.UUID  `json:"academicYearId"`
	StudentID      uuid.UUID  `json:"studentId"`
	JoinedAt       time.Time  `json:"joinedAt"`
	LeftAt         *time.Time `json:"leftAt"`
	IsActive       bool       `json:"isActive"`
}

func (Enrollment) TableName() string { return "class_student_enrollments" }

type Assignment struct {
	Record
	ClassID       uuid.UUID  `json:"classId"`
	SubjectID     uuid.UUID  `json:"subjectId"`
	TeacherID     uuid.UUID  `json:"teacherId"`
	EffectiveFrom time.Time  `json:"effectiveFrom"`
	EffectiveTo   *time.Time `json:"effectiveTo"`
	IsActive      bool       `json:"isActive"`
	Keyword       string     `json:"keyword"`
}

func (Assignment) TableName() string { return "subject_teacher_assignments" }

type Link struct {
	Record
	ParentID         uuid.UUID  `json:"parentId"`
	StudentID        uuid.UUID  `json:"studentId"`
	Status           string     `json:"status"`
	RelationshipType string     `json:"relationshipType"`
	Note             *string    `json:"note"`
	Revision         int64      `json:"revision"`
	CreatedByID      uuid.UUID  `json:"createdById"`
	ApprovedByID     *uuid.UUID `json:"approvedById"`
	ApprovedAt       *time.Time `json:"approvedAt"`
	RevokedByID      *uuid.UUID `json:"revokedById"`
	RevokedAt        *time.Time `json:"revokedAt"`
	RejectedByID     *uuid.UUID `json:"rejectedById"`
	RejectedAt       *time.Time `json:"rejectedAt"`
}

func (Link) TableName() string { return "parent_student_links" }

type Settings struct {
	Key             string     `json:"-" gorm:"primaryKey"`
	RequireApproval bool       `json:"requireApproval"`
	UpdatedByID     *uuid.UUID `json:"-"`
	UpdatedAt       *time.Time `json:"updatedAt"`
}

func (Settings) TableName() string { return "system_parent_link_settings" }

// Source owners added in G04–G09 register synchronous settlement checks here
// before enabling their writes. Checks run under the SAME exclusive gate and tx.
type ClosureValidator func(*gorm.DB, uuid.UUID, string) error
type Service struct {
	Store                   *tenancy.Store
	ClosureValidators       []ClosureValidator
	CourseArchiveValidators []func(*gorm.DB, uuid.UUID, uuid.UUID) error
}

// A tenant-local module gate deliberately serializes academic mutations in G03.
// Reads and future source writes share it; close/reassign/revoke take exclusive.
// Keeping it to commit prevents stale multi-query scopes and closure races.
func GateTx(tx *gorm.DB, write bool) error {
	fn := "pg_advisory_xact_lock_shared"
	if write {
		fn = "pg_advisory_xact_lock"
	}
	if e := tx.Exec("SELECT " + fn + "(hashtextextended(current_setting('role') || ':academic',0))").Error; e != nil {
		return e
	}
	if write {
		r := tx.Exec("UPDATE academic_calendar_state SET revision=revision+1 WHERE id='current'")
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return gorm.ErrRecordNotFound
		}
	}
	return nil
}
func (s *Service) within(ctx context.Context, t tenancy.Tenant, p identity.Principal, write bool, permissions []string, fn func(*gorm.DB, identity.Principal) error) error {
	return s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		actor, e := identity.AuthorizeTx(tx, p, permissions...)
		if e != nil {
			return e
		}
		if e = GateTx(tx, write); e != nil {
			return e
		}
		return fn(tx, actor)
	})
}
func keyword(values ...string) string {
	v := strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		r = unicode.ToLower(r)
		if r == 'đ' {
			return 'd'
		}
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return ' '
	}, norm.NFD.String(strings.Join(values, " ")))
	return strings.Join(strings.Fields(v), " ")
}
func textOK(s string, n int) bool {
	return len([]rune(strings.TrimSpace(s))) >= n && len([]rune(s)) <= 2000
}
func nowRecord() Record {
	return Record{ID: uuid.New(), CreatedAt: nowUTC(), UpdatedAt: nowUTC()}
}
func requireYear(tx *gorm.DB, id uuid.UUID) (Year, error) {
	var v Year
	e := tx.Where("id=? AND deleted_at IS NULL", id).Take(&v).Error
	return v, e
}
func requireClass(tx *gorm.DB, id uuid.UUID) (Class, error) {
	var v Class
	e := tx.Where("id=? AND deleted_at IS NULL", id).Take(&v).Error
	return v, e
}
func requireSubject(tx *gorm.DB, id uuid.UUID) (Subject, error) {
	var v Subject
	e := tx.Where("id=? AND deleted_at IS NULL", id).Take(&v).Error
	return v, e
}
func requireUser(tx *gorm.DB, id uuid.UUID, role string, active bool) (identity.User, error) {
	rows, e := identity.DirectoryTx(tx, identity.DirectoryQuery{IDs: []uuid.UUID{id}, Role: role, Active: active})
	if e != nil {
		return identity.User{}, e
	}
	if len(rows) != 1 {
		return identity.User{}, invalid("Tài khoản không đúng vai trò hoặc không hoạt động")
	}
	return rows[0], nil
}

const (
	Changed           = "academic.changed.v1"
	EnrollmentChanged = "academic.enrollment-changed.v1"
	ParentLinkChanged = "academic.parent-link-changed.v1"
)

type EnrollmentChangedPayload struct {
	AggregateID    uuid.UUID  `json:"aggregateId"`
	ClassID        uuid.UUID  `json:"classId"`
	AcademicYearID uuid.UUID  `json:"academicYearId"`
	StudentID      uuid.UUID  `json:"studentId"`
	Revision       int        `json:"revision"`
	JoinedAt       time.Time  `json:"joinedAt"`
	LeftAt         *time.Time `json:"leftAt"`
}
type ParentLinkChangedPayload struct {
	AggregateID uuid.UUID `json:"aggregateId"`
	ParentID    uuid.UUID `json:"parentId"`
	StudentID   uuid.UUID `json:"studentId"`
	Revision    int64     `json:"revision"`
	Status      string    `json:"status"`
}

func audit(tx *gorm.DB, p identity.Principal, id uuid.UUID, action string) error {
	return auditEvent(tx, p, id, action, Changed, map[string]any{"aggregateId": id})
}
func auditEvent(tx *gorm.DB, p identity.Principal, id uuid.UUID, action, eventType string, payload any) error {
	if e := tx.Exec(`INSERT INTO academic_audits(id,actor_id,aggregate_id,action) VALUES(?,?,?,?)`, uuid.New(), p.User.ID, id, action).Error; e != nil {
		return e
	}
	return jobs.EmitFor(tx, eventType, "academic.projection.v1", id, 1, uuid.New(), payload)
}

// HandleChanged performs only durable invalidation. Future module consumers must
// be added explicitly; it does not claim to recompute progress or send notifications.
func HandleChanged(_ context.Context, tx *gorm.DB, e jobs.Event) error {
	if e.EventType != Changed && e.EventType != EnrollmentChanged && e.EventType != ParentLinkChanged || e.Consumer != "academic.projection.v1" {
		return errors.New("unsupported academic event")
	}
	var payload struct {
		AggregateID uuid.UUID `json:"aggregateId"`
	}
	if json.Unmarshal(e.Payload, &payload) != nil || payload.AggregateID != e.AggregateID {
		return errors.New("invalid academic projection payload")
	}
	switch e.EventType {
	case EnrollmentChanged:
		var p EnrollmentChangedPayload
		if json.Unmarshal(e.Payload, &p) != nil || p.ClassID == uuid.Nil || p.StudentID == uuid.Nil || p.AcademicYearID == uuid.Nil || p.JoinedAt.IsZero() || p.Revision != 1 && p.Revision != 2 || p.Revision == 1 && p.LeftAt != nil || p.Revision == 2 && (p.LeftAt == nil || p.LeftAt.Before(p.JoinedAt)) {
			return errors.New("invalid enrollment event")
		}
	case ParentLinkChanged:
		var p ParentLinkChangedPayload
		if json.Unmarshal(e.Payload, &p) != nil || p.ParentID == uuid.Nil || p.StudentID == uuid.Nil || p.Revision < 1 || p.Status != "PENDING" && p.Status != "ACTIVE" && p.Status != "REJECTED" && p.Status != "REVOKED" {
			return errors.New("invalid parent link event")
		}
	}
	return tx.Exec(`INSERT INTO academic_projection_versions(aggregate_id) VALUES(?) ON CONFLICT(aggregate_id) DO UPDATE SET revision=academic_projection_versions.revision+1,updated_at=now()`, e.AggregateID).Error
}

// PostgreSQL timestamptz stores microseconds; return exactly the persisted boundary.
func nowUTC() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }
