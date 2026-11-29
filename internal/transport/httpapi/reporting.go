package httpapi

import (
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/reporting"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func (s *Server) reportingRoutes(protected *gin.RouterGroup) {
	protected.GET("/dashboard/overview", func(c *gin.Context) {
		v, e := s.Reporting.Dashboard(c.Request.Context(), resolved(c).Tenant, principal(c))
		replyResult(c, 200, v, e)
	})
	protected.GET("/dashboard/teacher-overview", func(c *gin.Context) {
		v, e := s.Reporting.TeacherOverview(c.Request.Context(), resolved(c).Tenant, principal(c))
		replyResult(c, 200, v, e)
	})
	protected.GET("/dashboard/teacher-overview/export", func(c *gin.Context) {
		data, e := s.Reporting.ExportTeacherReport(c.Request.Context(), resolved(c).Tenant, principal(c))
		replyWorkbook(c, data, e, "bao-cao-giao-vien-"+time.Now().Format("20060102")+".xlsx")
	})
	protected.GET("/users/me/student-overview", func(c *gin.Context) {
		v, e := s.Reporting.Student(c.Request.Context(), resolved(c).Tenant, principal(c), principal(c).User.ID, true)
		replyResult(c, 200, v, e)
	})
	protected.GET("/users/:id/student-overview", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.Reporting.Student(c.Request.Context(), resolved(c).Tenant, principal(c), id, false)
		replyResult(c, 200, v, e)
	})
	protected.GET("/parent/overview", func(c *gin.Context) {
		v, e := s.Reporting.Parent(c.Request.Context(), resolved(c).Tenant, principal(c), uuid.Nil)
		replyResult(c, 200, v, e)
	})
	protected.GET("/parent/children/:studentId/overview", func(c *gin.Context) {
		id, ok := parseID(c, "studentId")
		if !ok {
			return
		}
		v, e := s.Reporting.Parent(c.Request.Context(), resolved(c).Tenant, principal(c), id)
		replyResult(c, 200, v, e)
	})
	protected.GET("/reporting/policy", func(c *gin.Context) {
		v, e := s.Reporting.Policy(c.Request.Context(), resolved(c).Tenant, principal(c), nil)
		replyResult(c, 200, v, e)
	})
	protected.PUT("/reporting/policy", func(c *gin.Context) {
		var in reporting.Policy
		if !Decode(c, &in) {
			return
		}
		v, e := s.Reporting.Policy(c.Request.Context(), resolved(c).Tenant, principal(c), &in)
		replyResult(c, 200, v, e)
	})
}
