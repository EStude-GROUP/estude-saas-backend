package assignments

import (
	"context"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/EStude-IUH/estude-backend/internal/platform/storage"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"time"
)

// G08 receives source observations, not an eagerly materialized completion.
type CompletionEvidence struct {
	AssignmentID   uuid.UUID
	StudentID      uuid.UUID
	Revision       int64
	Required       bool
	Rule           string
	PassingScore   *float64
	Excused        bool
	Submitted      bool
	Returned       bool
	PublishedScore *float64
	MaxScore       float64
}

func CompletionEvidenceTx(tx *gorm.DB, id, student uuid.UUID) (CompletionEvidence, error) {
	var out CompletionEvidence
	a, e := load(tx, id)
	if e != nil {
		return out, e
	}
	r, e := recipient(tx, id, student)
	if e != nil {
		return out, e
	}
	out = CompletionEvidence{AssignmentID: id, StudentID: student, Revision: a.Revision + r.Revision, Required: a.RequiredForCompletion, Rule: a.CompletionRule, PassingScore: a.PassingScore, Excused: r.ExcusedAt != nil, Submitted: r.LastAttemptNumber > 0, MaxScore: a.MaxScore}
	v, e := selected(tx, id, student)
	if e != nil {
		return out, e
	}
	if v != nil {
		out.Returned = true
		out.PublishedScore = v.ReturnedScore
	}
	return out, nil
}

// Maintenance uses the same source gate as submit. A file retired here can no
// longer be attached, even before the storage cleaner removes its bytes.
func (s *Service) CleanupUnusedFiles(ctx context.Context, t tenancy.Tenant) (int, error) {
	count := 0
	e := s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		if e := academic.GateTx(tx, false); e != nil {
			return e
		}
		if e := content.GateTx(tx, true); e != nil {
			return e
		}
		var fs []File
		if e := tx.Where("submission_id IS NULL AND retired_at IS NULL AND created_at<?", s.now().Add(-24*time.Hour)).Order("created_at,id").Limit(25).Find(&fs).Error; e != nil {
			return e
		}
		for _, f := range fs {
			if e := storage.RetireAssignmentTx(tx, f.ObjectID); e != nil {
				return e
			}
			now := s.now()
			if e := tx.Model(&File{}).Where("id=?", f.ID).Update("retired_at", now).Error; e != nil {
				return e
			}
			count++
		}
		return nil
	})
	return count, e
}
