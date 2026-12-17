package ailearning

import (
	"context"
	"encoding/json"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/EStude-IUH/estude-backend/internal/modules/exams"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/modules/questionbank"
	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
	"github.com/EStude-IUH/estude-backend/internal/platform/aiqueue"
	"github.com/EStude-IUH/estude-backend/internal/platform/storage"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"os"
	"sync"
	"time"
)

type Service struct {
	Store    *tenancy.Store
	Storage  *storage.Service
	Bank     *questionbank.Service
	Exams    *exams.Service
	Provider ai.Provider
	// Hooks are for fault injection and are never configured by request input.
	BeforePublish func(*gorm.DB) error
	// Queue schedules AI work per school; nil means a queue built from the environment.
	Queue     *aiqueue.Queue
	queueOnce sync.Once
}
type Generated struct {
	ID                 uuid.UUID
	TeacherID          uuid.UUID
	MaterialID         uuid.UUID
	OperationID        uuid.UUID
	SubjectID          uuid.UUID
	TopicID            *uuid.UUID
	Payload            json.RawMessage `gorm:"type:jsonb"`
	Status             string
	ApprovedQuestionID *uuid.UUID
	Revision           int64
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

func (Generated) TableName() string { return "generated_questions" }

type Source struct {
	DocumentName      string `json:"documentName"`
	Page              int    `json:"page"`
	Excerpt           string `json:"excerpt"`
	LearningObjective string `json:"learningObjective,omitempty"`
	Verification      string `json:"verification"`
	ChunkIndex        int    `json:"chunkIndex"`
	SourceHash        string `json:"sourceHash"`
}
type Question struct {
	questionbank.Question
	MaterialID    uuid.UUID `json:"materialId"`
	Figure        *Figure   `json:"figure,omitempty"`
	PreferFigures bool      `json:"preferFigures,omitempty"`
	Status        string    `json:"status"`
	GeneratedByAI bool      `json:"generatedByAi"`
	Source        Source    `json:"source"`
	SourceFocus   string    `json:"sourceFocus"`
	Revision      int64     `json:"revision"`
}

func (g Generated) view() Question {
	var q Question
	_ = json.Unmarshal(g.Payload, &q)
	q.ID = g.ID
	q.TeacherID = g.TeacherID
	q.MaterialID = g.MaterialID
	q.SubjectID = g.SubjectID
	q.TopicID = g.TopicID
	q.Status = g.Status
	q.Revision = g.Revision
	q.CreatedAt = g.CreatedAt
	q.UpdatedAt = g.UpdatedAt
	q.GeneratedByAI = true
	return q
}

type GenerateInput struct {
	MaterialID         uuid.UUID  `json:"materialId"`
	SubjectID          *uuid.UUID `json:"subjectId"`
	TopicID            *uuid.UUID `json:"topicId"`
	SourceFocus        string     `json:"sourceFocus"`
	LearningObjective  string     `json:"learningObjective"`
	QuestionType       string     `json:"questionType"`
	Difficulty         string     `json:"difficulty"`
	Quantity           int        `json:"quantity"`
	IncludeExplanation bool       `json:"includeExplanation"`
	PreferFigures      bool       `json:"preferFigures,omitempty"`
	DefaultPoints      *float64   `json:"defaultPoints,omitempty"`
}
type Operation struct {
	ID             uuid.UUID
	OwnerID        uuid.UUID
	Kind           string
	ClientKey      string
	InputHash      string
	ReservationID  uuid.UUID
	Status         string
	LeaseToken     uuid.UUID
	LeaseUntil     time.Time
	Result         json.RawMessage `gorm:"type:jsonb"`
	Model          string
	EmbeddingModel string
	InputTokens    int
	OutputTokens   int
	ErrorCode      *string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (Operation) TableName() string { return "ai_operations" }
func invalid(s string) error        { return &academic.Error{Status: 400, Message: s} }
func conflict(s string) error       { return &academic.Error{Status: 409, Message: s} }
func gate(tx *gorm.DB) error {
	return tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(current_setting('role')||':ai-learning',0))").Error
}
func authorize(tx *gorm.DB, p identity.Principal, permission, role string) (identity.Principal, error) {
	actor, e := identity.AuthorizeTx(tx, p, permission)
	if e != nil {
		return actor, e
	}
	if actor.User.Role != role {
		return actor, identity.ErrForbidden
	}
	if e = academic.GateTx(tx, false); e == nil {
		e = content.GateTx(tx, true)
	}
	if e == nil {
		e = gate(tx)
	}
	return actor, e
}
func (s *Service) within(ctx context.Context, t tenancy.Tenant, p identity.Principal, permission, role string, fn func(*gorm.DB, identity.Principal) error) error {
	return s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		actor, e := authorize(tx, p, permission, role)
		if e != nil {
			return e
		}
		return fn(tx, actor)
	})
}
func audit(tx *gorm.DB, actor, id uuid.UUID, action string) error {
	return tx.Exec("INSERT INTO ai_audits(id,actor_id,aggregate_id,action) VALUES(?,?,?,?)", uuid.New(), actor, id, action).Error
}

// Slot waits in the school's AI queue. A *aiqueue.BusyError means "try again
// shortly": the caller keeps its place in line for a few minutes.
func (s *Service) Slot(ctx context.Context, t tenancy.Tenant, owner uuid.UUID, kind string, lane aiqueue.Lane, hold time.Duration) (*aiqueue.Lease, error) {
	s.queueOnce.Do(func() {
		if s.Queue == nil {
			s.Queue = aiqueue.New(s.Store, aiqueue.ConfigFromEnv(os.Getenv))
		}
	})
	return s.Queue.Acquire(ctx, t, aiqueue.Request{Owner: owner, Kind: kind, Lane: lane, Hold: hold})
}
