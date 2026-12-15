package httpapi

import (
	"github.com/EStude-IUH/estude-backend/internal/modules/attendance"
	"github.com/EStude-IUH/estude-backend/internal/modules/notifications"
	"github.com/gin-gonic/gin"
	"strconv"
)

func queryLimit(c *gin.Context, fallback int) (int, bool) {
	v := c.Query("limit")
	if v == "" {
		return fallback, true
	}
	n, e := strconv.Atoi(v)
	if e != nil || n < 1 || n > 100 {
		Fail(c, 400, "Giới hạn không hợp lệ")
		return 0, false
	}
	return n, true
}
func (s *Server) engagementRoutes(protected *gin.RouterGroup) {
	protected.GET("/teacher/calendar", func(c *gin.Context) {
		v, e := s.Calendar.Teacher(c.Request.Context(), resolved(c).Tenant, principal(c), c.Query("from"), c.Query("to"))
		replyResult(c, 200, v, e)
	})
	protected.GET("/student/calendar", func(c *gin.Context) {
		v, e := s.Calendar.Student(c.Request.Context(), resolved(c).Tenant, principal(c), c.Query("from"), c.Query("to"))
		replyResult(c, 200, v, e)
	})
	protected.GET("/attendance/classes/:classId/sessions", func(c *gin.Context) {
		id, ok := parseID(c, "classId")
		if !ok {
			return
		}
		sub, ok := queryUUID(c, "subjectId", false)
		if !ok {
			return
		}
		v, e := s.Attendance.List(c.Request.Context(), resolved(c).Tenant, principal(c), id, sub, c.Query("date"))
		replyResult(c, 200, v, e)
	})
	protected.POST("/attendance/classes/:classId/sessions", func(c *gin.Context) {
		id, ok := parseID(c, "classId")
		if !ok {
			return
		}
		var in attendance.Create
		if !Decode(c, &in) {
			return
		}
		v, e := s.Attendance.Create(c.Request.Context(), resolved(c).Tenant, principal(c), id, in)
		replyResult(c, 201, v, e)
	})
	protected.GET("/attendance/sessions/:id", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.Attendance.Detail(c.Request.Context(), resolved(c).Tenant, principal(c), id)
		replyResult(c, 200, v, e)
	})
	change := func(action string) gin.HandlerFunc {
		return func(c *gin.Context) {
			id, ok := parseID(c, "id")
			if !ok {
				return
			}
			var in attendance.Change
			switch action {
			case "open", "finalize":
				if !Decode(c, &in.Version) {
					return
				}
			case "reopen":
				var body struct {
					attendance.Version
					Reason string `json:"reason"`
				}
				if !Decode(c, &body) {
					return
				}
				in.Version = body.Version
				in.Reason = body.Reason
			default:
				if !Decode(c, &in) {
					return
				}
			}
			v, e := s.Attendance.Change(c.Request.Context(), resolved(c).Tenant, principal(c), id, action, in)
			status := 201
			if action == "records" {
				status = 200
			}
			replyResult(c, status, v, e)
		}
	}
	protected.POST("/attendance/sessions/:id/open", change("open"))
	protected.PUT("/attendance/sessions/:id/records", change("records"))
	protected.POST("/attendance/sessions/:id/finalize", change("finalize"))
	protected.POST("/attendance/sessions/:id/reopen", change("reopen"))
	protected.GET("/attendance/sessions/:id/audit", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.Attendance.Audit(c.Request.Context(), resolved(c).Tenant, principal(c), id)
		replyResult(c, 200, v, e)
	})
	history := func(c *gin.Context) {
		student := principal(c).User.ID
		if c.Param("studentId") != "" {
			var ok bool
			student, ok = parseID(c, "studentId")
			if !ok {
				return
			}
		}
		term, ok := queryUUID(c, "termId", false)
		if !ok {
			return
		}
		sub, ok := queryUUID(c, "subjectId", false)
		if !ok {
			return
		}
		limit, ok := queryLimit(c, 50)
		if !ok {
			return
		}
		v, e := s.Attendance.History(c.Request.Context(), resolved(c).Tenant, principal(c), student, term, sub, limit)
		replyResult(c, 200, v, e)
	}
	protected.GET("/attendance/me", history)
	protected.GET("/attendance/children/:studentId", history)
	protected.GET("/notifications/me", func(c *gin.Context) {
		n, ok := queryLimit(c, 50)
		if !ok {
			return
		}
		v, e := s.Notifications.Mine(c.Request.Context(), resolved(c).Tenant, principal(c), n)
		replyResult(c, 200, v, e)
	})
	send := func(system bool) gin.HandlerFunc {
		return func(c *gin.Context) {
			var in notifications.Send
			if !Decode(c, &in) {
				return
			}
			v, e := s.Notifications.Send(c.Request.Context(), resolved(c).Tenant, principal(c), system, in)
			replyResult(c, 201, v, e)
		}
	}
	protected.POST("/notifications/class", send(false))
	protected.POST("/notifications/system", send(true))
	protected.PATCH("/notifications/:id/read", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.Notifications.Read(c.Request.Context(), resolved(c).Tenant, principal(c), id)
		replyResult(c, 200, v, e)
	})
}
