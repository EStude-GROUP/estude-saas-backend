package billing

import (
	"context"
	"errors"

	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/EStude-IUH/estude-backend/internal/platform/security"
	"github.com/jackc/pgx/v5/pgconn"
)

// CompleteSchool accepts credentials only from the holder of a paid new order.
// The locked database function enforces the same gate against concurrent requests.
func (s *Service) CompleteSchool(ctx context.Context, code int64, token string, school NewSchool) (StatusView, error) {
	var order Order
	r := s.DB.WithContext(ctx).Select(controlOrderColumns).Where("order_code=?", code).Limit(1).Find(&order)
	if r.Error != nil {
		return StatusView{}, r.Error
	}
	if r.RowsAffected != 1 || !s.orderTokenMatches(order, token) {
		return StatusView{}, ErrNotFound
	}
	if order.Kind != "NEW" || order.Status != StatusPaid {
		return StatusView{}, ErrPaymentRequired
	}
	if err := school.validate(); err != nil {
		return StatusView{}, err
	}
	if order.Slug != nil {
		if *order.Slug != school.Slug || order.SchoolName == nil || *order.SchoolName != school.Name || order.AdminAccount == nil || *order.AdminAccount != school.AdminAccount {
			return StatusView{}, saas.ErrConflict
		}
		return s.view(ctx, order, true)
	}
	hash, err := security.HashPassword(school.AdminPassword)
	if err != nil {
		return StatusView{}, err
	}
	err = s.DB.WithContext(ctx).Exec(`SELECT platform.billing_complete_setup(?,?,?,?,?,?)`, code, order.AccessTokenHash, school.Slug, school.Name, school.AdminAccount, hash).Error
	if err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "55000" {
			return StatusView{}, ErrPaymentRequired
		}
		return StatusView{}, mapDBError(err)
	}
	return s.PublicStatus(ctx, code, token)
}
