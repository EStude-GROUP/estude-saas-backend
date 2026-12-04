package httpapi

import (
	"log/slog"
	"time"

	"github.com/gin-gonic/gin"
)

// backupRoutes exposes a read-only summary of the off-site backup bucket.
// The console can see when backups ran and how long they stay locked; it can
// never download, restore or delete them.
func (s *Server) backupRoutes(protected *gin.RouterGroup) {
	protected.GET("/backups", func(c *gin.Context) {
		report, err := s.Backups.Report(c.Request.Context(), time.Now())
		if err != nil {
			slog.Warn("backup inventory unavailable", "error_kind", "s3")
			c.Set("error_code", "BACKUP_STORAGE_UNAVAILABLE")
			Fail(c, 503, "Không đọc được trạng thái sao lưu; kiểm tra quyền IAM chỉ đọc và kết nối S3")
			return
		}
		Reply(c, 200, report)
	})
}
