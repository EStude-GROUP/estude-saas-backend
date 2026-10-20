package assignments

import (
	"context"
	"encoding/json"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/EStude-IUH/estude-backend/internal/modules/gradebook"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/storage"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"strings"
	"time"
)

type Record struct {
	ID        uuid.UUID `json:"id"`
	Revision  int64     `json:"revision"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func record(now time.Time) Record { return Record{ID: uuid.New(), CreatedAt: now, UpdatedAt: now} }

type Assignment struct {
	CourseOfferingID *uuid.UUID `json:"courseOfferingId,omitempty"`
	Record
	LessonID              uuid.UUID       `json:"lessonId"`
	TermID                uuid.UUID       `json:"termId"`
	Title                 string          `json:"title"`
	Description           string          `json:"description"`
	Instructions          string          `json:"instructions"`
	Status                string          `json:"status"`
	AssessmentPurpose     string          `json:"assessmentPurpose"`
	RequiredForCompletion bool            `json:"requiredForCompletion"`
	CompletionRule        string          `json:"completionRule"`
	PassingScore          *float64        `json:"passingScore"`
	SubmissionType        string          `json:"submissionType"`
	MaxScore              float64         `json:"maxScore"`
	AvailableFrom         *time.Time      `json:"availableFrom"`
	DueAt                 *time.Time      `json:"dueAt"`
	CutoffAt              *time.Time      `json:"cutoffAt"`
	AllowLateSubmission   bool            `json:"allowLateSubmission"`
	AllowResubmit         bool            `json:"allowResubmit"`
	MaxAttempts           *int            `json:"maxAttempts"`
	CreatedBy             uuid.UUID       `json:"createdBy"`
	PublishedAt           *time.Time      `json:"publishedAt"`
	PublishedSnapshot     json.RawMessage `json:"publishedSnapshot" gorm:"type:jsonb"`
	DeletedAt             *time.Time      `json:"-"`
}

func (Assignment) TableName() string { return "lms_assignments" }

type Override struct {
	DueAt     time.Time `json:"dueAt"`
	CutoffAt  time.Time `json:"cutoffAt"`
	Reason    string    `json:"reason"`
	GrantedBy uuid.UUID `json:"grantedBy"`
	GrantedAt time.Time `json:"grantedAt"`
}
type Recipient struct {
	ID                uuid.UUID       `json:"id"`
	AssignmentID      uuid.UUID       `json:"assignmentId"`
	StudentID         uuid.UUID       `json:"studentId"`
	EnrollmentID      uuid.UUID       `json:"enrollmentId"`
	StudentName       string          `json:"studentName"`
	StudentAccount    string          `json:"studentAccount"`
	AssignedAt        time.Time       `json:"assignedAt"`
	LastAttemptNumber int             `json:"lastAttemptNumber"`
	ExcusedAt         *time.Time      `json:"excusedAt"`
	ExcusedBy         *uuid.UUID      `json:"excusedBy"`
	ExcuseReason      string          `json:"excuseReason"`
	Revision          int64           `json:"revision"`
	LearningOverride  json.RawMessage `json:"learningOverride" gorm:"type:jsonb"`
}

func (Recipient) TableName() string { return "assignment_recipients" }

type Submission struct {
	Record
	AssignmentID       uuid.UUID       `json:"assignmentId"`
	StudentID          uuid.UUID       `json:"studentId"`
	AttemptNumber      int             `json:"attemptNumber"`
	IdempotencyKey     string          `json:"-"`
	PayloadHash        string          `json:"-"`
	Status             string          `json:"status"`
	SubmittedAt        time.Time       `json:"submittedAt"`
	IsLate             bool            `json:"isLate"`
	TextContent        string          `json:"textContent"`
	MaxScore           float64         `json:"maxScore"`
	AssignmentSnapshot json.RawMessage `json:"assignmentSnapshot" gorm:"type:jsonb"`
	Score              *float64        `json:"score"`
	Feedback           string          `json:"feedback"`
	GradedBy           *uuid.UUID      `json:"gradedBy"`
	GradedAt           *time.Time      `json:"gradedAt"`
	ReturnedScore      *float64        `json:"returnedScore"`
	ReturnedFeedback   *string         `json:"returnedFeedback"`
	ReturnedBy         *uuid.UUID      `json:"returnedBy"`
	ReturnedAt         *time.Time      `json:"returnedAt"`
}

func (Submission) TableName() string { return "assignment_submissions" }

type File struct {
	RetiredAt    *time.Time `json:"-"`
	ID           uuid.UUID  `json:"id"`
	AssignmentID uuid.UUID  `json:"-"`
	StudentID    uuid.UUID  `json:"-"`
	SubmissionID *uuid.UUID `json:"-"`
	ObjectID     uuid.UUID  `json:"-"`
	OriginalName string     `json:"originalName"`
	MimeType     string     `json:"mimeType"`
	Size         int64      `json:"size"`
	Sha256       *string    `json:"sha256"`
	Status       string     `json:"status"`
	Revision     int64      `json:"-"`
	CreatedAt    time.Time  `json:"createdAt"`
}

func (File) TableName() string { return "submission_files" }

type Attempt struct {
	Submission
	Files           []File `json:"files"`
	SubmissionState string `json:"submissionState"`
}
type Service struct {
	Store             *tenancy.Store
	Storage           *storage.Service
	Now               func() time.Time
	BeforeCommit      func(*gorm.DB, string) error
	ReconcileProgress func(*gorm.DB, uuid.UUID, uuid.UUID) error
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC().Truncate(time.Microsecond)
	}
	return time.Now().UTC().Truncate(time.Microsecond)
}
func invalid(m string) error  { return &academic.Error{Status: 400, Message: m} }
func conflict(m string) error { return &academic.Error{Status: 409, Message: m} }
func (s *Service) within(ctx context.Context, t tenancy.Tenant, p identity.Principal, write bool, permissions string, fn func(*gorm.DB, identity.Principal) error) error {
	return s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		a, e := identity.AuthorizeTx(tx, p, strings.Fields(permissions)...)
		if e != nil {
			return e
		}
		if e = academic.GateTx(tx, false); e != nil {
			return e
		}
		if e = content.GateTx(tx, write); e != nil {
			return e
		}
		return fn(tx, a)
	})
}
func load(tx *gorm.DB, id uuid.UUID) (Assignment, error) {
	var row Assignment
	e := tx.Where("id=? AND deleted_at IS NULL", id).Take(&row).Error
	return row, e
}
func recipient(tx *gorm.DB, id, student uuid.UUID) (Recipient, error) {
	var r Recipient
	e := tx.Where("assignment_id=? AND student_id=?", id, student).Take(&r).Error
	return r, e
}
func effective(a Assignment, r Recipient) (Assignment, error) {
	if len(r.LearningOverride) > 0 && string(r.LearningOverride) != "null" {
		var v Override
		if json.Unmarshal(r.LearningOverride, &v) != nil || v.DueAt.IsZero() || v.CutoffAt.IsZero() {
			return a, invalid("Lịch riêng không hợp lệ")
		}
		a.DueAt = &v.DueAt
		a.CutoffAt = &v.CutoffAt
	}
	return a, ValidateDeadlines(a)
}
func ValidateDeadlines(a Assignment) error {
	if a.AvailableFrom != nil && a.DueAt != nil && a.AvailableFrom.After(*a.DueAt) || a.DueAt != nil && a.CutoffAt != nil && a.DueAt.After(*a.CutoffAt) || a.AvailableFrom != nil && a.CutoffAt != nil && a.AvailableFrom.After(*a.CutoffAt) {
		return invalid("Thời gian phải thỏa mãn: mở bài ≤ hạn nộp ≤ khóa nộp")
	}
	return nil
}
func Window(a Assignment, now time.Time) string {
	if a.AvailableFrom != nil && now.Before(*a.AvailableFrom) {
		return "NOT_OPEN"
	}
	if a.CutoffAt != nil && !now.Before(*a.CutoffAt) {
		return "CLOSED"
	}
	if a.DueAt != nil && now.After(*a.DueAt) {
		if a.AllowLateSubmission {
			return "LATE"
		}
		return "CLOSED"
	}
	return "ON_TIME"
}
func attemptsAllowed(a Assignment, r Recipient) bool {
	return (a.AllowResubmit || r.LastAttemptNumber == 0) && (a.MaxAttempts == nil || r.LastAttemptNumber < *a.MaxAttempts)
}
func (s *Service) teacher(tx *gorm.DB, p identity.Principal, a Assignment, history bool, mode string) (content.Lesson, content.Topic, academic.AssignmentContext, error) {
	var l content.Lesson
	var top content.Topic
	var e error
	if e = academic.CourseSourceTx(tx, p, a.CourseOfferingID, mode); e != nil {
		return l, top, academic.AssignmentContext{}, e
	}
	if history {
		l, top, e = content.AuthorizeTeacherLessonHistoryTx(tx, p, a.LessonID)
	} else {
		l, top, e = content.AuthorizeTeacherLessonTx(tx, p, a.LessonID)
	}
	if e != nil {
		return l, top, academic.AssignmentContext{}, e
	}
	c, e := academic.AssignmentContextTx(tx, top.ClassID, top.SubjectID, a.TermID, mode, s.now())
	return l, top, c, e
}
func (s *Service) active(tx *gorm.DB, p identity.Principal, a Assignment, preview bool) (Recipient, content.Lesson, content.Topic, Assignment, error) {
	var l content.Lesson
	var top content.Topic
	if p.User.Role != "STUDENT" {
		return Recipient{}, l, top, a, identity.ErrForbidden
	}
	if e := academic.CourseSourceTx(tx, p, a.CourseOfferingID, "READ"); e != nil {
		return Recipient{}, l, top, a, e
	}
	r, e := recipient(tx, a.ID, p.User.ID)
	if e != nil {
		return r, l, top, a, e
	}
	a, e = effective(a, r)
	if e != nil {
		return r, l, top, a, e
	}
	if a.Status != "PUBLISHED" || a.DeletedAt != nil || !preview && Window(a, s.now()) == "NOT_OPEN" {
		return r, l, top, a, gorm.ErrRecordNotFound
	}
	l, top, e = content.AuthorizeStudentLessonTx(tx, p, a.LessonID)
	if e != nil {
		return r, l, top, a, e
	}
	en, e := academic.ContentEnrollmentTx(tx, p.User.ID, top.ClassID)
	if e != nil || en.ID != r.EnrollmentID {
		return r, l, top, a, gorm.ErrRecordNotFound
	}
	return r, l, top, a, nil
}
func (s *Service) audit(tx *gorm.DB, p identity.Principal, a Assignment, sub, student *uuid.UUID, action, reason string, before, after any) error {
	return gradebook.LogTx(tx, gradebook.Audit{AssignmentID: &a.ID, SubmissionID: sub, StudentID: student, ActorID: p.User.ID, SourceType: "ASSIGNMENT", Action: action, Reason: strings.TrimSpace(reason)}, before, after)
}
func (s *Service) item(tx *gorm.DB, p identity.Principal, a Assignment, c academic.AssignmentContext) (gradebook.Item, error) {
	if a.PublishedAt == nil {
		return gradebook.Item{}, conflict("Bài tập chưa công bố")
	}
	return gradebook.EnsureSourceTx(tx, gradebook.Item{CourseOfferingID: a.CourseOfferingID, ClassID: c.Class.ID, SubjectID: c.Subject.ID, AcademicYearID: c.Year.ID, TermID: a.TermID, SourceType: "ASSIGNMENT", SourceID: a.ID, Title: a.Title, MaxScore: a.MaxScore, AssessmentPurpose: a.AssessmentPurpose, Status: a.Status, CreatedByID: a.CreatedBy, PublishedAt: *a.PublishedAt}, p.User.ID)
}

const Changed = "assignments.changed.v1"
const Returned = "assignments.submission-returned.v1"

func (s *Service) finish(tx *gorm.DB, a Assignment, event string, sub, student *uuid.UUID) error {
	if student != nil && s.ReconcileProgress != nil {
		if e := s.ReconcileProgress(tx, *student, a.LessonID); e != nil {
			return e
		}
	}
	if s.BeforeCommit != nil {
		if e := s.BeforeCommit(tx, event); e != nil {
			return e
		}
	}
	return jobs.EmitFor(tx, event, "assignments.projection.v1", a.ID, 1, uuid.New(), map[string]any{"aggregateId": a.ID, "revision": a.Revision, "submissionId": sub, "studentId": student})
}
func HandleChanged(_ context.Context, tx *gorm.DB, e jobs.Event) error {
	var p struct {
		AggregateID uuid.UUID `json:"aggregateId"`
	}
	if e.Consumer != "assignments.projection.v1" || e.EventType != Changed && e.EventType != Returned || json.Unmarshal(e.Payload, &p) != nil || p.AggregateID != e.AggregateID {
		return invalid("Invalid assignment event")
	}
	return tx.Exec("INSERT INTO assignment_projection_versions(aggregate_id) VALUES(?) ON CONFLICT(aggregate_id) DO UPDATE SET revision=assignment_projection_versions.revision+1,updated_at=now()", e.AggregateID).Error
}
