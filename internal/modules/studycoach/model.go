package studycoach

import (
	"context"
	"encoding/json"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/ailearning"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
	"github.com/EStude-IUH/estude-backend/internal/platform/storage"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"time"
)

type Service struct {
	Store           *tenancy.Store
	Storage         *storage.Service
	Provider        ai.Provider
	AI              *ailearning.Service
	InsightsEnabled bool
	BeforePublish   func(*gorm.DB) error
}
type Material struct {
	ID               uuid.UUID  `json:"id"`
	OwnerID          uuid.UUID  `json:"-"`
	SubjectID        uuid.UUID  `json:"subjectId"`
	ObjectID         uuid.UUID  `json:"-"`
	Title            string     `json:"title"`
	MimeType         string     `json:"mimeType"`
	Size             int64      `json:"size"`
	UploadStatus     string     `json:"uploadStatus"`
	ProcessingStatus string     `json:"processingStatus"`
	Version          int        `json:"version"`
	GenerationID     *uuid.UUID `json:"-"`
	FailureCode      *string    `json:"failureCode"`
	PageCount        *int       `json:"pageCount"`
	ProcessedAt      *time.Time `json:"processedAt"`
	DeletedAt        *time.Time `json:"-"`
	CreatedAt        time.Time  `json:"createdAt"`
	UpdatedAt        time.Time  `json:"updatedAt"`
	Lifecycle        string     `json:"lifecycle" gorm:"-"`
	ReadyForStudy    bool       `json:"readyForStudy" gorm:"-"`
	Generation       any        `json:"generation" gorm:"-"`
}

func (Material) TableName() string { return "study_materials" }
func (m Material) view() Material {
	m.Lifecycle = "UPLOAD_PENDING"
	if m.UploadStatus == "READY" {
		m.Lifecycle = "READY_TO_PROCESS"
	}
	switch m.ProcessingStatus {
	case "COMPLETED":
		m.Lifecycle = "READY"
		m.ReadyForStudy = true
	case "PROCESSING":
		m.Lifecycle = "PROCESSING"
	case "FAILED", "CANCELLED":
		m.Lifecycle = m.ProcessingStatus
	}
	if m.GenerationID != nil {
		status := m.ProcessingStatus
		if status == "PENDING" {
			status = "PENDING"
		}
		m.Generation = map[string]any{"jobId": m.GenerationID, "status": status, "version": m.Version, "updatedAt": m.UpdatedAt}
	}
	return m
}

type Job struct {
	BaseBundleID      *uuid.UUID `json:"-"`
	PracticeKind      string     `json:"practiceKind"`
	ID                uuid.UUID  `json:"jobId"`
	OwnerID           uuid.UUID  `json:"-"`
	SessionID         uuid.UUID  `json:"-"`
	MaterialID        uuid.UUID  `json:"documentId"`
	ContentVersion    int        `json:"contentVersion"`
	GenerationVersion int        `json:"generationVersion"`
	SourceHash        string     `json:"-"`
	Status            string     `json:"status"`
	LeaseToken        *uuid.UUID `json:"-"`
	LeaseUntil        *time.Time `json:"-"`
	ReservationID     *uuid.UUID `json:"-"`
	Attempts          int        `json:"-"`
	Model             string     `json:"-"`
	ErrorCode         *string    `json:"errorCode"`
	Retryable         bool       `json:"retryable"`
	CompletedAt       *time.Time `json:"completedAt"`
	CreatedAt         time.Time  `json:"createdAt"`
	UpdatedAt         time.Time  `json:"updatedAt"`
}

func (Job) TableName() string { return "study_generation_jobs" }
func (j Job) principal() identity.Principal {
	return identity.Principal{User: identity.User{ID: j.OwnerID, Role: "STUDENT"}, Session: identity.Session{ID: j.SessionID}}
}

type BundleRow struct {
	ID                uuid.UUID
	MaterialID        uuid.UUID
	OwnerID           uuid.UUID
	GenerationVersion int
	SourceHash        string
	Model             string
	Payload           json.RawMessage `gorm:"type:jsonb"`
	CreatedAt         time.Time
}

func (BundleRow) TableName() string { return "study_bundles" }
func invalid(s string) error        { return &academic.Error{Status: 400, Message: s} }
func conflict(s string) error       { return &academic.Error{Status: 409, Message: s} }
func gate(tx *gorm.DB) error {
	return tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(current_setting('role')||':study-coach',0))").Error
}
func (s *Service) within(ctx context.Context, t tenancy.Tenant, p identity.Principal, permission string, fn func(*gorm.DB, identity.Principal) error) error {
	return s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		actor, e := identity.AuthorizeTx(tx, p, permission)
		if e != nil {
			return e
		}
		if actor.User.Role != "STUDENT" {
			return identity.ErrForbidden
		}
		if e = academic.GateTx(tx, false); e != nil {
			return e
		}
		if e = gate(tx); e != nil {
			return e
		}
		return fn(tx, actor)
	})
}
func materialTx(tx *gorm.DB, owner, id uuid.UUID) (Material, error) {
	var m Material
	e := tx.Where("id=? AND owner_id=? AND deleted_at IS NULL", id, owner).Take(&m).Error
	return m, e
}
func bundleTx(tx *gorm.DB, owner, material uuid.UUID) (Material, BundleRow, Bundle, error) {
	var row BundleRow
	var bundle Bundle
	m, e := materialTx(tx, owner, material)
	if e != nil {
		return m, row, bundle, e
	}
	if m.ProcessingStatus != "COMPLETED" || m.GenerationID == nil {
		return m, row, bundle, conflict("Tài liệu chưa xử lý xong")
	}
	e = tx.Where("id=? AND owner_id=? AND material_id=?", m.GenerationID, owner, m.ID).Take(&row).Error
	if e == nil {
		e = json.Unmarshal(row.Payload, &bundle)
		if e == nil {
			bundle, e = practiceBankTx(tx, row, bundle)
		}
	}
	return m, row, bundle, e
}
