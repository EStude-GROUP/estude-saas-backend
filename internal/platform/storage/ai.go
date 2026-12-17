package storage

import (
	"context"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"io"
)

type AISource struct {
	ObjectID uuid.UUID
	Hash     string
	Key      string
	Size     int64
}

// AI module receives a sealed immutable locator only after domain authorization.
func AIContentSourceTx(tx *gorm.DB, id, owner uuid.UUID) (AISource, error) {
	var obj Object
	e := tx.Where("id=? AND owner_id=? AND purpose='CONTENT' AND status='READY' AND mime_type='application/pdf' AND size<=? AND sealed_token IS NOT NULL", id, owner, 10<<20).Take(&obj).Error
	if e != nil {
		return AISource{}, e
	}
	return AISource{obj.ID, obj.Sha256, "", obj.Size}, nil
}
func (s *Service) ReadAISource(ctx context.Context, t tenancy.Tenant, source AISource) ([]byte, error) {
	return s.readAISource(ctx, t, source, []string{"CONTENT", "STUDY"}, 10<<20)
}

// AIQuestionSourceTx must only receive image IDs from an authorized exam snapshot.
func AIQuestionSourceTx(tx *gorm.DB, id uuid.UUID) (AISource, error) {
	var obj Object
	err := tx.Where("id=? AND purpose='QUESTION' AND status='READY' AND mime_type='image/png' AND size>0 AND size<=? AND sealed_token IS NOT NULL", id, 5<<20).Take(&obj).Error
	if err != nil {
		return AISource{}, err
	}
	return AISource{ObjectID: obj.ID, Hash: obj.Sha256, Size: obj.Size}, nil
}

func (s *Service) ReadAIQuestionSource(ctx context.Context, t tenancy.Tenant, source AISource) ([]byte, error) {
	return s.readAISource(ctx, t, source, []string{"QUESTION"}, 5<<20)
}

func (s *Service) readAISource(ctx context.Context, t tenancy.Tenant, source AISource, purposes []string, maxBytes int64) ([]byte, error) {
	var obj Object
	if e := s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		return tx.Where("id=? AND status='READY' AND sha256=? AND size=? AND size>0 AND size<=? AND purpose IN ? AND sealed_token IS NOT NULL", source.ObjectID, source.Hash, source.Size, maxBytes, purposes).Take(&obj).Error
	}); e != nil {
		return nil, e
	}
	r, e := s.Backend.Read(ctx, sealed(t.ID, obj.ID, *obj.SealedToken))
	if e != nil {
		return nil, e
	}
	defer r.Close()
	data, e := io.ReadAll(io.LimitReader(r, min(source.Size, maxBytes)+1))
	if e != nil {
		return nil, e
	}
	if int64(len(data)) != source.Size || contentDigest(data) != source.Hash {
		return nil, ErrAccess
	}
	return data, nil
}
