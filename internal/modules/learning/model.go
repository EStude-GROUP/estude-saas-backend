// Package learning owns exam-study evidence, intervention and support histories.
package learning

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/ailearning"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/EStude-IUH/estude-backend/internal/modules/exams"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
	"github.com/EStude-IUH/estude-backend/internal/platform/storage"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"strings"
	"time"
	"unicode/utf8"
)

type Service struct {
	Store        *tenancy.Store
	Exams        *exams.Service
	AI           *ailearning.Service
	Storage      *storage.Service
	Now          func() time.Time
	BeforeCommit func(*gorm.DB, string) error
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}
func invalid(m string) error  { return &academic.Error{Status: 400, Message: m} }
func conflict(m string) error { return &academic.Error{Status: 409, Message: m} }
func GateTx(tx *gorm.DB) error {
	return tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(current_setting('role')||':learning',0))").Error
}
func (s *Service) within(ctx context.Context, t tenancy.Tenant, p identity.Principal, perm string, fn func(*gorm.DB, identity.Principal) error) error {
	return s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		a, e := identity.AuthorizeTx(tx, p, strings.Fields(perm)...)
		if e != nil {
			return e
		}
		if a.User.Role != "TEACHER" && a.User.Role != "STUDENT" {
			return identity.ErrForbidden
		}
		if strings.HasPrefix(perm, "exams.") && a.User.Role != "TEACHER" {
			return identity.ErrForbidden
		}
		if e = academic.GateTx(tx, false); e != nil {
			return e
		}
		if e = content.GateTx(tx, true); e != nil {
			return e
		}
		if e = GateTx(tx); e != nil {
			return e
		}
		return fn(tx, a)
	})
}
func (s *Service) before(tx *gorm.DB, action string) error {
	if s.BeforeCommit != nil {
		return s.BeforeCommit(tx, action)
	}
	return nil
}
func stable(kind string, values ...any) uuid.UUID {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte(kind+":"+string(raw(values))))
}
func raw(v any) json.RawMessage {
	b, e := json.Marshal(v)
	if e != nil {
		panic(e)
	}
	return b
}
func obj(v any) map[string]any { m := map[string]any{}; _ = json.Unmarshal(raw(v), &m); return m }
func digest(v any) string      { return ai.Digest(raw(v)) }
func text(s string, min, max int) bool {
	n := utf8.RuneCountInString(strings.TrimSpace(s))
	return n >= min && n <= max
}
func one(v string, values ...string) bool {
	for _, x := range values {
		if v == x {
			return true
		}
	}
	return false
}
func ptr[T any](v T) *T        { return &v }
func number(v float64) float64 { return float64(int(v*100+0.5)) / 100 }

const gradingVersion = "exact-options-v1"

type Objective struct {
	ID          uuid.UUID  `json:"id"`
	ClassID     uuid.UUID  `json:"classId"`
	SubjectID   uuid.UUID  `json:"subjectId"`
	Key         string     `json:"key"`
	Title       string     `json:"title"`
	TopicID     *uuid.UUID `json:"topicId"`
	Granularity string     `json:"granularity"`
	Version     int        `json:"version"`
}

func (Objective) TableName() string { return "learning_objectives" }

type Question struct {
	exams.Question
	ObjectiveID uuid.UUID  `json:"objectiveId"`
	SourceType  string     `json:"sourceType"`
	ImageRef    *uuid.UUID `json:"imageRef,omitempty"`
}
type Evidence struct {
	ID               uuid.UUID      `json:"id"`
	StudentID        uuid.UUID      `json:"studentId"`
	ClassID          uuid.UUID      `json:"classId"`
	SubjectID        uuid.UUID      `json:"subjectId"`
	ObjectiveID      uuid.UUID      `json:"objectiveId"`
	ExamID           uuid.UUID      `json:"examId"`
	SourceAttemptID  uuid.UUID      `json:"sourceAttemptId"`
	Source           string         `json:"source"`
	SourceTitle      string         `json:"sourceTitle"`
	Version          string         `json:"version"`
	GradingVersion   string         `json:"gradingVersion"`
	GradingStatus    string         `json:"gradingStatus"`
	SnapshotOrigin   string         `json:"snapshotOrigin"`
	Assistance       string         `json:"assistance"`
	TotalQuestions   int            `json:"totalQuestions"`
	ScorableCount    int            `json:"scorableCount"`
	CorrectCount     int            `json:"correctCount"`
	Accuracy         *float64       `json:"accuracy"`
	PointsEarned     float64        `json:"pointsEarned"`
	PointsPossible   float64        `json:"pointsPossible"`
	QuestionSnapshot []Question     `json:"questionSnapshot" gorm:"serializer:json;type:jsonb"`
	Answers          []exams.Answer `json:"answers" gorm:"serializer:json;type:jsonb"`
	ObservedAt       time.Time      `json:"observedAt"`
	CreatedAt        time.Time      `json:"createdAt"`
}

func (Evidence) TableName() string { return "assessment_evidence" }

type Baseline struct {
	ID          uuid.UUID `json:"id"`
	StudentID   uuid.UUID `json:"studentId"`
	ObjectiveID uuid.UUID `json:"objectiveId"`
	EvidenceID  uuid.UUID `json:"evidenceId"`
	TeacherID   uuid.UUID `json:"teacherId"`
	Reason      string    `json:"reason"`
	Version     int64     `json:"version"`
	SelectedAt  time.Time `json:"selectedAt"`
}

func (Baseline) TableName() string { return "baseline_selections" }

type BaselineHistory struct {
	Baseline
	SelectionID uuid.UUID `json:"selectionId"`
}

func (BaselineHistory) TableName() string { return "baseline_selection_history" }

type Analysis struct {
	DocumentID     *uuid.UUID      `json:"documentId"`
	ID             uuid.UUID       `json:"id"`
	ScopeType      string          `json:"scopeType"`
	AttemptID      *uuid.UUID      `json:"attemptId"`
	ExamID         uuid.UUID       `json:"examId"`
	StudentID      uuid.UUID       `json:"studentId"`
	ClassID        uuid.UUID       `json:"classId"`
	SubjectID      uuid.UUID       `json:"subjectId"`
	InputHash      string          `json:"inputHash"`
	Report         json.RawMessage `json:"report" gorm:"type:jsonb"`
	Version        int64           `json:"version"`
	ActivityReview json.RawMessage `json:"-" gorm:"type:jsonb"`
	GeneratedAt    time.Time       `json:"generatedAt"`
	UpdatedAt      time.Time       `json:"updatedAt"`
}

func (Analysis) TableName() string { return "study_analyses" }

type PracticeSet struct {
	ID              uuid.UUID  `json:"id"`
	AnalysisID      uuid.UUID  `json:"analysisId"`
	StudentID       uuid.UUID  `json:"studentId"`
	Questions       []Question `json:"-" gorm:"serializer:json;type:jsonb"`
	SourceHash      string     `json:"-"`
	ActiveAttemptID *uuid.UUID `json:"activeAttemptId"`
	CreatedAt       time.Time  `json:"createdAt"`
}

func (PracticeSet) TableName() string { return "study_practice_sets" }

type PracticeAttempt struct {
	ID               uuid.UUID      `json:"id"`
	PracticeSetID    uuid.UUID      `json:"practiceSetId"`
	StudentID        uuid.UUID      `json:"-"`
	AttemptNumber    int            `json:"attemptNumber"`
	QuestionSnapshot []Question     `json:"-" gorm:"serializer:json;type:jsonb"`
	SnapshotVersion  string         `json:"snapshotVersion"`
	GradingVersion   string         `json:"gradingVersion"`
	Answers          []exams.Answer `json:"-" gorm:"serializer:json;type:jsonb"`
	Status           string         `json:"status"`
	Score            *float64       `json:"score"`
	CorrectCount     *int           `json:"correctCount"`
	Assistance       string         `json:"assistance"`
	Mode             string         `json:"mode"`
	PracticeType     string         `json:"practiceType"`
	HintQuestionIDs  []uuid.UUID    `json:"hintQuestionIds" gorm:"serializer:json;type:jsonb"`
	StartedAt        *time.Time     `json:"startedAt"`
	SubmittedAt      *time.Time     `json:"submittedAt"`
	DurationSeconds  *int           `json:"durationSeconds"`
	CreatedAt        time.Time      `json:"-"`
}

func (PracticeAttempt) TableName() string { return "study_practice_attempts" }

type History struct {
	ID          uuid.UUID       `json:"id"`
	AggregateID uuid.UUID       `json:"-"`
	Version     int64           `json:"version"`
	ActorID     uuid.UUID       `json:"actorId"`
	Reason      string          `json:"reason"`
	Snapshot    json.RawMessage `json:"snapshot" gorm:"type:jsonb"`
	ChangedAt   time.Time       `json:"changedAt"`
}

func (s *Service) history(tx *gorm.DB, table string, id uuid.UUID, version int64, p identity.Principal, reason string, snapshot any) error {
	return tx.Table(table).Create(&History{uuid.New(), id, version, p.User.ID, reason, raw(snapshot), s.now()}).Error
}
func (s *Service) audit(tx *gorm.DB, p identity.Principal, id uuid.UUID, action string, v any) error {
	return tx.Exec("INSERT INTO learning_audits(id,actor_id,aggregate_id,action,snapshot,created_at) VALUES(?,?,?,?,?::jsonb,?)", uuid.New(), p.User.ID, id, action, string(raw(v)), s.now()).Error
}
func due(value *string) (*time.Time, error) {
	if value == nil {
		return nil, nil
	}
	d, e := time.Parse(time.RFC3339, *value)
	if e != nil {
		return nil, invalid("Hạn cần có ngày, giờ và múi giờ hợp lệ")
	}
	return ptr(d.UTC()), nil
}
func sourceVersion(s exams.LearningSource) string {
	return digest([]any{s.Questions, s.Attempt.Answers, s.Attempt.ManualGrades, s.Attempt.ScoringVersion, s.Attempt.Revision, s.Attempt.Score, s.Attempt.GradingStatus})
}
func scopeLabel(class, subject uuid.UUID) string { return fmt.Sprintf("%s:%s", class, subject) }
