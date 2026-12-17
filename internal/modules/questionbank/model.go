package questionbank

import (
	"context"
	"encoding/json"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/storage"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"golang.org/x/text/unicode/norm"
	"gorm.io/gorm"
	"strings"
	"time"
	"unicode"
)

type Record struct {
	ID        uuid.UUID `json:"id"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func record() Record { now := time.Now().UTC(); return Record{uuid.New(), now, now} }

type Folder struct {
	Record
	TeacherID uuid.UUID  `json:"teacherId"`
	ParentID  *uuid.UUID `json:"parentId"`
	Name      string     `json:"name"`
	NameKey   string     `json:"-"`
	Depth     int        `json:"depth"`
	DeletedAt *time.Time `json:"-"`
	// TrashBatch is the id of the top folder of a deletion; it groups what is restored together.
	TrashBatch *uuid.UUID `json:"-"`
}

func (Folder) TableName() string { return "question_folders" }

type Option struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Text  string `json:"text"`
}
type Question struct {
	Record
	TeacherID        uuid.UUID       `json:"teacherId"`
	FolderID         *uuid.UUID      `json:"folderId"`
	SubjectID        uuid.UUID       `json:"subjectId"`
	SubjectName      string          `json:"subjectName"`
	TopicID          *uuid.UUID      `json:"topicId"`
	TopicName        string          `json:"topicName"`
	Content          string          `json:"content"`
	Type             string          `json:"type"`
	Difficulty       string          `json:"difficulty"`
	Options          []Option        `json:"options" gorm:"serializer:json;type:jsonb"`
	CorrectOptionIDs []string        `json:"correctOptionIds" gorm:"serializer:json;type:jsonb"`
	DefaultPoints    float64         `json:"defaultPoints"`
	Explanation      string          `json:"explanation"`
	Disabled         bool            `json:"disabled"`
	Origin           string          `json:"origin"`
	GeneratedByAI    bool            `json:"generatedByAi" gorm:"-"`
	SourceMaterialID *uuid.UUID      `json:"sourceMaterialId"`
	Source           json.RawMessage `json:"source" gorm:"type:jsonb"`
	Keyword          string          `json:"keyword"`
	ImageObjectID    *uuid.UUID      `json:"-"`
	ImageLayout      string          `json:"imageLayout" gorm:"default:QUESTION"`
	Revision         int64           `json:"revision"`
	DeletedAt        *time.Time      `json:"-"`
	TrashBatch       *uuid.UUID      `json:"-"`
	PurgedAt         *time.Time      `json:"-"`
	ImageEnabled     bool            `json:"imageEnabled" gorm:"-"`
}

func (Question) TableName() string { return "questions" }
func view(q Question) Question {
	q.ImageEnabled = q.ImageObjectID != nil
	q.GeneratedByAI = q.Origin == "AI"
	return q
}

type Input struct {
	FolderID         json.RawMessage `json:"folderId"`
	SubjectID        *uuid.UUID      `json:"subjectId"`
	SubjectName      *string         `json:"subjectName"`
	TopicID          json.RawMessage `json:"topicId"`
	TopicName        *string         `json:"topicName"`
	Content          *string         `json:"content"`
	Type             *string         `json:"type"`
	Difficulty       *string         `json:"difficulty"`
	Options          *[]Option       `json:"options"`
	CorrectOptionIDs *[]string       `json:"correctOptionIds"`
	DefaultPoints    *float64        `json:"defaultPoints"`
	Explanation      *string         `json:"explanation"`
	Disabled         *bool           `json:"disabled"`
}
type Filters struct {
	Search, Type, Difficulty string
	SubjectID, TopicID       *uuid.UUID
	Page, Limit              int
}
type FolderInput struct {
	Name     string     `json:"name"`
	ParentID *uuid.UUID `json:"parentId"`
}
type MoveInput struct {
	QuestionIDs  []uuid.UUID `json:"questionIds"`
	FolderID     *uuid.UUID  `json:"folderId"`
	SubjectID    uuid.UUID   `json:"subjectId"`
	TopicID      *uuid.UUID  `json:"topicId"`
	NewTopicName string      `json:"newTopicName"`
}
type Service struct {
	Store        *tenancy.Store
	Storage      *storage.Service
	BeforeCommit func(*gorm.DB, string) error
}

func invalid(s string) error  { return &academic.Error{Status: 400, Message: s} }
func conflict(s string) error { return &academic.Error{Status: 409, Message: s} }
func GateTx(tx *gorm.DB, write bool) error {
	fn := "pg_advisory_xact_lock_shared"
	if write {
		fn = "pg_advisory_xact_lock"
	}
	return tx.Exec("SELECT " + fn + "(hashtextextended(current_setting('role') || ':question-bank',0))").Error
}
func authorize(tx *gorm.DB, p identity.Principal, write bool, permission string) (identity.Principal, error) {
	actor, e := identity.AuthorizeTx(tx, p, permission)
	if e != nil {
		return actor, e
	}
	if actor.User.Role != "TEACHER" {
		return actor, identity.ErrForbidden
	}
	if e = academic.GateTx(tx, false); e == nil {
		e = content.GateTx(tx, write)
	}
	if e == nil {
		e = GateTx(tx, write)
	}
	return actor, e
}
func (s *Service) within(ctx context.Context, t tenancy.Tenant, p identity.Principal, write bool, permission string, fn func(*gorm.DB, identity.Principal) error) error {
	return s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		actor, e := authorize(tx, p, write, permission)
		if e != nil {
			return e
		}
		return fn(tx, actor)
	})
}
func (s *Service) audit(tx *gorm.DB, p identity.Principal, id uuid.UUID, action string) error {
	if e := tx.Exec("INSERT INTO question_audits(id,actor_id,aggregate_id,action) VALUES(?,?,?,?)", uuid.New(), p.User.ID, id, action).Error; e != nil {
		return e
	}
	if s.BeforeCommit != nil {
		return s.BeforeCommit(tx, action)
	}
	return nil
}
func get(tx *gorm.DB, owner, id uuid.UUID) (Question, error) {
	var q Question
	e := tx.Where("id=? AND teacher_id=? AND deleted_at IS NULL", id, owner).Take(&q).Error
	return q, e
}
func folder(tx *gorm.DB, owner, id uuid.UUID) (Folder, error) {
	var f Folder
	e := tx.Where("id=? AND teacher_id=? AND deleted_at IS NULL", id, owner).Take(&f).Error
	return f, e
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
