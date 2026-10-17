package httpapi

import (
	"github.com/gin-gonic/gin"
)

func (s *Server) progressRoutes(protected *gin.RouterGroup) {
	protected.GET("/student/courses/:classId/:subjectId/progress", func(c *gin.Context) {
		class, ok := parseID(c, "classId")
		if !ok {
			return
		}
		subject, ok := parseID(c, "subjectId")
		if !ok {
			return
		}
		v, e := s.Progress.Student(c.Request.Context(), resolved(c).Tenant, principal(c), class, subject)
		replyResult(c, 200, v, e)
	})
	protected.GET("/teacher/assigned-classes/:id/subjects/:subjectId/progress", func(c *gin.Context) {
		class, ok := parseID(c, "id")
		if !ok {
			return
		}
		subject, ok := parseID(c, "subjectId")
		if !ok {
			return
		}
		v, e := s.Progress.Teacher(c.Request.Context(), resolved(c).Tenant, principal(c), class, subject)
		replyResult(c, 200, v, e)
	})
	protected.POST("/student/lessons/:id/complete", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		if c.Request.ContentLength != 0 {
			var in struct{}
			if !Decode(c, &in) {
				return
			}
		}
		v, e := s.Progress.CompleteEmpty(c.Request.Context(), resolved(c).Tenant, principal(c), id)
		replyResult(c, 201, v, e)
	})
	protected.GET("/student/lessons/:id/progress/history", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.Progress.History(c.Request.Context(), resolved(c).Tenant, principal(c), id)
		replyResult(c, 200, v, e)
	})
}
