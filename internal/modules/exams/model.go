package exams

import (
	"context"
	"encoding/json"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/modules/questionbank"
	"github.com/EStude-IUH/estude-backend/internal/platform/storage"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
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

type Settings struct {
	StartsAt             time.Time `json:"startsAt"`
	EndsAt               time.Time `json:"endsAt"`
	DurationMinutes      int       `json:"durationMinutes"`
	AttemptsAllowed      int       `json:"attemptsAllowed"`
	ExamVersionCount     int       `json:"examVersionCount"`
	ShuffleQuestions     bool      `json:"shuffleQuestions"`
	ShuffleAnswers       bool      `json:"shuffleAnswers"`
	ShowScoreImmediately bool      `json:"showScoreImmediately"`
	ShowCorrectAnswers   bool      `json:"showCorrectAnswers"`
	AnswerReleasePolicy  string    `json:"answerReleasePolicy"`
	PassingScore         *float64  `json:"passingScore,omitempty"`
}
type Question struct {
	QuestionID         uuid.UUID             `json:"questionId"`
	SnapshotID         uuid.UUID             `json:"snapshotId"`
	Points             float64               `json:"points"`
	Order              int                   `json:"order"`
	SubjectID          uuid.UUID             `json:"subjectId"`
	SubjectName        string                `json:"subjectName"`
	TopicID            *uuid.UUID            `json:"topicId"`
	TopicName          string                `json:"topicName"`
	Content            string                `json:"content"`
	Type               string                `json:"type"`
	Difficulty         string                `json:"difficulty"`
	Options            []questionbank.Option `json:"options"`
	CorrectOptionIDs   []string              `json:"correctOptionIds"`
	Explanation        string                `json:"explanation"`
	ImageObjectID      *uuid.UUID            `json:"-"`
	ImageEnabled       bool                  `json:"imageEnabled"`
	ImageLayout        string                `json:"imageLayout,omitempty"`
	FaultPolicy        string                `json:"faultPolicy,omitempty"`
	QuestionResolution string                `json:"questionResolution,omitempty"`
	// AnswerMode only applies to essays: "" or TYPED (type on screen), PHOTO (photograph
	// the handwritten answer) or BOTH. It is part of the frozen exam snapshot.
	AnswerMode string `json:"answerMode,omitempty"`
}

// Image reference must survive JSONB serialization but never enter API DTOs.
type storedQuestion struct {
	Question
	ImageRef *uuid.UUID `json:"imageRef"`
}

func encodeQuestions(rows []Question) json.RawMessage {
	out := []storedQuestion{}
	for _, q := range rows {
		out = append(out, storedQuestion{q, q.ImageObjectID})
	}
	b, _ := json.Marshal(out)
	return b
}
func decodeQuestions(raw json.RawMessage) ([]Question, error) {
	var stored []storedQuestion
	if e := json.Unmarshal(raw, &stored); e != nil {
		return nil, e
	}
	out := []Question{}
	for _, v := range stored {
		v.ImageObjectID = v.ImageRef
		out = append(out, v.Question)
	}
	return out, nil
}

type Exam struct {
	CourseOfferingID *uuid.UUID `json:"courseOfferingId,omitempty"`
	Record
	TeacherID             uuid.UUID       `json:"teacherId"`
	ClassID               uuid.UUID       `json:"classId"`
	SubjectID             uuid.UUID       `json:"subjectId"`
	TermID                uuid.UUID       `json:"termId"`
	LessonID              *uuid.UUID      `json:"lessonId"`
	Title                 string          `json:"title"`
	SubjectName           string          `json:"subjectName"`
	ClassName             string          `json:"className"`
	TopicName             string          `json:"topicName"`
	Description           string          `json:"description"`
	AssessmentPurpose     string          `json:"assessmentPurpose"`
	RequiredForCompletion bool            `json:"requiredForCompletion"`
	CompletionRule        string          `json:"completionRule"`
	Questions             json.RawMessage `json:"-" gorm:"type:jsonb"`
	Settings              Settings        `json:"settings" gorm:"serializer:json;type:jsonb"`
	TotalPoints           float64         `json:"totalPoints"`
	RequiresAccessCode    bool            `json:"requiresAccessCode"`
	AccessCodeHash        *string         `json:"-"`
	Published             bool            `json:"published"`
	PublishedAt           *time.Time      `json:"publishedAt"`
	AudienceProvenance    string          `json:"audienceProvenance"`
	ResultStatus          string          `json:"resultStatus"`
	ResultPublishedAt     *time.Time      `json:"resultPublishedAt"`
	ResultPublishedBy     *uuid.UUID      `json:"-"`
	MakeupOfExamID        *uuid.UUID      `json:"makeupOfExamId"`
	MakeupContext         json.RawMessage `json:"-" gorm:"type:jsonb"`
	RequestKey            *string         `json:"-"`
	PayloadHash           *string         `json:"-"`
	Keyword               string          `json:"keyword"`
	ArchivedAt            *time.Time      `json:"archivedAt"`
	DeletedAt             *time.Time      `json:"-"`
}
type Recipient struct {
	ID               uuid.UUID       `json:"id"`
	ExamID           uuid.UUID       `json:"examId"`
	StudentID        uuid.UUID       `json:"studentId"`
	EnrollmentID     uuid.UUID       `json:"-"`
	StudentName      string          `json:"studentName"`
	StudentCode      string          `json:"studentCode"`
	AssignedAt       time.Time       `json:"assignedAt"`
	Revision         int64           `json:"revision"`
	LearningOverride json.RawMessage `json:"learningOverride" gorm:"type:jsonb"`
}

func (Recipient) TableName() string { return "exam_recipients" }

type Answer struct {
	QuestionID        uuid.UUID `json:"questionId"`
	SelectedOptionIDs []string  `json:"selectedOptionIds"`
	// FalseOptionIDs holds the statements a student judged "Sai" in a TRUE_FALSE_SET
	// question (SelectedOptionIDs holds those judged "Đúng").
	FalseOptionIDs []string   `json:"falseOptionIds,omitempty"`
	EssayText      string     `json:"essayText"`
	Flagged        bool       `json:"flagged"`
	ResponseTimeMs *int       `json:"responseTimeMs,omitempty"`
	FirstViewedAt  *time.Time `json:"firstViewedAt,omitempty"`
	AnsweredAt     *time.Time `json:"answeredAt,omitempty"`
	ChangeCount    *int       `json:"changeCount,omitempty"`
	ClientEventID  string     `json:"clientEventId,omitempty"`
	ClientSequence *int64     `json:"clientSequence,omitempty"`
}
type ManualGrade struct {
	QuestionID uuid.UUID `json:"questionId"`
	Score      float64   `json:"score"`
	Feedback   string    `json:"feedback"`
	GradedBy   uuid.UUID `json:"gradedBy"`
	GradedAt   time.Time `json:"gradedAt"`
}
type Attempt struct {
	Record
	ExamID             uuid.UUID       `json:"examId"`
	StudentID          uuid.UUID       `json:"studentId"`
	StudentName        string          `json:"studentName"`
	StudentCode        string          `json:"studentCode"`
	AttemptNumber      int             `json:"attemptNumber"`
	Status             string          `json:"status"`
	StartedAt          time.Time       `json:"startedAt"`
	ExpiresAt          time.Time       `json:"expiresAt"`
	SubmittedAt        *time.Time      `json:"submittedAt"`
	AutoSubmitEligible bool            `json:"-"`
	QuestionSnapshot   json.RawMessage `json:"-" gorm:"type:jsonb"`
	Answers            []Answer        `json:"answers" gorm:"serializer:json;type:jsonb"`
	ManualGrades       []ManualGrade   `json:"-" gorm:"serializer:json;type:jsonb"`
	MaxScore           float64         `json:"maxScore"`
	Score              *float64        `json:"score"`
	CorrectCount       *int            `json:"correctCount"`
	DurationSeconds    *int            `json:"durationSeconds"`
	GradingStatus      string          `json:"gradingStatus"`
	FinalizedAt        *time.Time      `json:"finalizedAt"`
	FinalizedBy        *uuid.UUID      `json:"-"`
	ScoringVersion     int             `json:"-"`
	ExamCode           *string         `json:"examCode"`
}

func (Attempt) TableName() string { return "exam_attempts" }

type Publication struct {
	ID              uuid.UUID
	ExamID          uuid.UUID
	AttemptID       uuid.UUID
	StudentID       uuid.UUID
	AttemptRevision int64
	Score           float64
	MaxScore        float64
	CorrectCount    *int
	Questions       json.RawMessage `gorm:"type:jsonb"`
	ManualGrades    []ManualGrade   `gorm:"serializer:json;type:jsonb"`
	PublishedBy     uuid.UUID
	PublishedAt     time.Time
}

func (Publication) TableName() string { return "exam_result_publications" }

type Service struct {
	Store                    *tenancy.Store
	Storage                  *storage.Service
	Now                      func() time.Time
	BeforeCommit             func(*gorm.DB, string) error
	ReconcileProgress        func(*gorm.DB, uuid.UUID, uuid.UUID) error
	LearningReviewProjection func(*gorm.DB, uuid.UUID, uuid.UUID, bool) (any, error)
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
func load(tx *gorm.DB, id uuid.UUID) (Exam, error) {
	var out Exam
	e := tx.Where("id=?", id).Take(&out).Error
	return out, e
}
func rec(tx *gorm.DB, id, student uuid.UUID) (Recipient, error) {
	var out Recipient
	e := tx.Where("exam_id=? AND student_id=?", id, student).Take(&out).Error
	return out, e
}
func attempt(tx *gorm.DB, id uuid.UUID) (Attempt, error) {
	var out Attempt
	e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", id).Take(&out).Error
	return out, e
}
func (s *Service) teacher(tx *gorm.DB, p identity.Principal, v Exam, mode string) (academic.AssignmentContext, error) {
	var out academic.AssignmentContext
	if p.User.Role != "TEACHER" {
		return out, identity.ErrForbidden
	}
	if v.DeletedAt != nil {
		return out, gorm.ErrRecordNotFound
	}
	if e := academic.CourseSourceTx(tx, p, v.CourseOfferingID, mode); e != nil {
		return out, e
	}
	if e := academic.AssignmentHistoryTeacherTx(tx, p, v.ClassID, v.SubjectID); e != nil {
		return out, e
	}
	return academic.AssignmentContextTx(tx, v.ClassID, v.SubjectID, v.TermID, mode, s.now())
}
func status(v Exam, now time.Time) string {
	if v.ArchivedAt != nil {
		return "ARCHIVED"
	}
	if !v.Published {
		return "DRAFT"
	}
	if now.Before(v.Settings.StartsAt) {
		return "SCHEDULED"
	}
	if !now.Before(v.Settings.EndsAt) {
		return "ENDED"
	}
	return "ONGOING"
}
func (s *Service) audit(tx *gorm.DB, v Exam, a *Attempt, actor uuid.UUID, action, reason string, before, after any) error {
	b, e := json.Marshal(before)
	if e != nil {
		return e
	}
	c, e := json.Marshal(after)
	if e != nil {
		return e
	}
	kind := "USER"
	var aid *uuid.UUID
	if actor != uuid.Nil {
		aid = &actor
	} else {
		kind = "SYSTEM"
	}
	var at, student *uuid.UUID
	if a != nil {
		at = &a.ID
		student = &a.StudentID
	}
	if e = tx.Exec("INSERT INTO exam_audits(id,exam_id,attempt_id,student_id,actor_id,actor_kind,action,reason,before,after) VALUES(?,?,?,?,?,?,?,?,?,?)", uuid.New(), v.ID, at, student, aid, kind, action, strings.TrimSpace(reason), string(b), string(c)).Error; e != nil {
		return e
	}
	if a != nil && v.LessonID != nil && s.ReconcileProgress != nil {
		if e := s.ReconcileProgress(tx, a.StudentID, *v.LessonID); e != nil {
			return e
		}
	}
	if s.BeforeCommit != nil {
		return s.BeforeCommit(tx, action)
	}
	return nil
}
