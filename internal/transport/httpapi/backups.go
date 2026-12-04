package httpapi

import (
	"errors"
	"log/slog"
	"strconv"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/platform/backup"

	"github.com/gin-gonic/gin"
)

// backupRoutes exposes a read-only summary of the off-site backup bucket.
// The console can see when backups ran and how long they stay locked; it can
// never download, restore or delete them.
func (s *Server) backupRoutes(protected *gin.RouterGroup) {
	protected.GET("/backups", func(c *gin.Context) {
		limit, ok := queryLimit(c, 20)
		if !ok {
			return
		}
		offset, err := strconv.Atoi(c.DefaultQuery("offset", "0"))
		if err != nil || limit > backup.MaxPageSize || offset < 0 || offset > 100000 {
			Fail(c, 400, "Trang hoặc giới hạn không hợp lệ")
			return
		}
		report, err := s.Backups.Report(c.Request.Context(), time.Now(), limit, offset)
		if errors.Is(err, backup.ErrInvalidPage) {
			Fail(c, 400, "Trang hoặc giới hạn không hợp lệ")
			return
		}
		if err != nil {
			slog.Warn("backup inventory unavailable", "error_kind", "s3")
			c.Set("error_code", "BACKUP_STORAGE_UNAVAILABLE")
			Fail(c, 503, "Không đọc được trạng thái sao lưu; kiểm tra quyền IAM chỉ đọc và kết nối S3")
			return
		}
		Reply(c, 200, report)
	})
}
