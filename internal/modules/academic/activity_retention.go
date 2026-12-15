package academic

import (
	"context"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const activityLogRetention = 30 * 24 * time.Hour
const activityLogCleanupBatch = 1000

// CleanupActivityLog is called by scheduled maintenance. The persisted due date
// survives worker restarts; a row lock serializes workers for the same tenant.
// Large cleanups resume in bounded transactions until all expired entries go.
func (s *Service) CleanupActivityLog(ctx context.Context, t tenancy.Tenant, now time.Time) (int64, error) {
	var deleted int64
	now = now.UTC().Truncate(time.Microsecond)
	err := s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		var state struct{ NextRunAt time.Time }
		if err := tx.Table("activity_log_retention").Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=1").Take(&state).Error; err != nil {
			return err
		}
		if now.Before(state.NextRunAt) {
			return nil
		}
		cutoff := now.Add(-activityLogRetention)
		result := tx.Exec(`DELETE FROM activity_log_entries WHERE (source,id) IN (
 SELECT source,id FROM activity_log_entries WHERE created_at<? ORDER BY created_at,source,id LIMIT ?
)`, cutoff, activityLogCleanupBatch)
		if result.Error != nil {
			return result.Error
		}
		deleted = result.RowsAffected
		var remaining bool
		if err := tx.Raw(`SELECT EXISTS(SELECT 1 FROM activity_log_entries WHERE created_at<?)`, cutoff).Scan(&remaining).Error; err != nil {
			return err
		}
		if remaining {
			return nil
		}
		return tx.Table("activity_log_retention").Where("id=1").Updates(map[string]any{"last_run_at": now, "next_run_at": now.Add(activityLogRetention)}).Error
	})
	if err != nil {
		return 0, err
	}
	return deleted, nil
}
