package saas

import (
	"errors"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

var ErrInvalid = errors.New("invalid SaaS request")
var ErrConflict = errors.New("operation conflicts with current state")
var ErrQuota = errors.New("quota exceeded or resource not entitled")

// These functions require a tenant transaction. PostgreSQL derives tenant identity
// from its local role; runtime logins cannot mutate platform tables directly.
func Reserve(tx *gorm.DB, resource string, amount int64, key string) (uuid.UUID, error) {
	if amount <= 0 || len(key) == 0 || len(key) > 160 || strings.TrimSpace(resource) == "" {
		return uuid.Nil, ErrInvalid
	}
	var id uuid.UUID
	err := tx.Raw(`SELECT platform.reserve_quota(?,?,?,?)`, resource, amount, key, uuid.New()).Row().Scan(&id)
	return id, err
}
func Settle(tx *gorm.DB, id uuid.UUID, capture bool) error {
	if id == uuid.Nil {
		return ErrInvalid
	}
	return tx.Exec(`SELECT platform.settle_quota(?,?)`, id, capture).Error
}
func Entitled(tx *gorm.DB, feature string) (bool, error) {
	var ok bool
	err := tx.Raw(`SELECT platform.tenant_entitled(?)`, feature).Scan(&ok).Error
	return ok, err
}
