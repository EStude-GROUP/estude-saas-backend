package identity

import (
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// AuthorizeTx keeps a module operation in the same identity snapshot as its
// writes. Lock order: tenant lifecycle -> identity -> module. No cached grants.
func AuthorizeTx(tx *gorm.DB, p Principal, anyOf ...string) (Principal, error) {
	if err := identityReadLock(tx); err != nil {
		return p, err
	}
	live, err := liveActor(tx, p, "")
	if err != nil {
		return p, err
	}
	if len(anyOf) == 0 {
		return live, nil
	}
	for _, key := range anyOf {
		if live.Can(key) {
			return live, nil
		}
	}
	return live, ErrForbidden
}

// DirectoryTx is an explicitly public read facade. Other modules never mutate
// identity tables or receive password hashes through this projection.
type DirectoryQuery struct {
	IDs          []uuid.UUID
	Exclude      []uuid.UUID
	Role, Search string
	Active       bool
}

func DirectoryTx(tx *gorm.DB, q DirectoryQuery) ([]User, error) {
	out := []User{}
	db := tx.Model(&User{}).Omit("password_hash").Where("deleted_at IS NULL")
	if q.IDs != nil {
		if len(q.IDs) == 0 {
			return out, nil
		}
		db = db.Where("id IN ?", q.IDs)
	}
	if len(q.Exclude) > 0 {
		db = db.Where("id NOT IN ?", q.Exclude)
	}
	if q.Role != "" {
		db = db.Where("role=?", q.Role)
	}
	if q.Active {
		db = db.Where("status='ACTIVE'")
	}
	if q.Search != "" {
		db = db.Where("keyword LIKE ?", "%"+searchKeyword(q.Search)+"%")
	}
	err := db.Order("full_name,id").Find(&out).Error
	return out, err
}

func (s *Service) hydrate(tx *gorm.DB, users ...*User) error {
	if err := hydrateActors(tx, users...); err != nil {
		return err
	}
	if s.ClassProjection != nil {
		return s.ClassProjection(tx, users...)
	}
	return nil
}
