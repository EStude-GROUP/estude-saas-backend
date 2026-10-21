package httpapi

import (
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/modules/onlinesessions"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func (s *Server) onlineSessionRoutes(api *gin.RouterGroup) {
	for _, portal := range []string{"teacher", "student", "admin"} {
		prefix := "/" + portal
		if portal == "admin" {
			prefix = ""
		}
		group := api.Group(prefix)
		expected := identity.PortalRole(portal)
		group.Use(func(c *gin.Context) {
			if principal(c).User.Role != expected {
				HandleError(c, identity.ErrForbidden)
				c.Abort()
				return
			}
			c.Next()
		})
		group.GET("/online-sessions", s.onlineList)
		group.GET("/online-sessions/:id", s.onlineDetail)
		group.GET("/course-offerings/:id/online-sessions", s.onlineList)
		if portal != "student" {
			group.GET("/course-offerings/:id/online-session-roster", func(c *gin.Context) {
				id, ok := parseID(c, "id")
				if !ok {
					return
				}
				v, e := s.OnlineSessions.Roster(c.Request.Context(), resolved(c).Tenant, principal(c), id)
				replyResult(c, 200, v, e)
			})
			group.POST("/course-offerings/:id/online-sessions", s.onlineSave(true))
			group.PATCH("/online-sessions/:id", s.onlineSave(false))
			group.POST("/online-sessions/:id/cancel", s.onlineChange(false))
			group.DELETE("/online-sessions/:id", s.onlineChange(true))
			group.GET("/online-sessions/:id/history", func(c *gin.Context) {
				id, ok := parseID(c, "id")
				if !ok {
					return
				}
				v, e := s.OnlineSessions.History(c.Request.Context(), resolved(c).Tenant, principal(c), id)
				replyResult(c, 200, v, e)
			})
		}
		group.POST("/online-sessions/:id/join", func(c *gin.Context) {
			id, ok := parseID(c, "id")
			if !ok {
				return
			}
			v, e := s.OnlineSessions.Join(c.Request.Context(), resolved(c).Tenant, principal(c), id)
			replyResult(c, 200, v, e)
		})
	}
}
func (s *Server) onlineList(c *gin.Context) {
	id := uuid.Nil
	if c.Param("id") != "" {
		var ok bool
		id, ok = parseID(c, "id")
		if !ok {
			return
		}
	}
	v, e := s.OnlineSessions.List(c.Request.Context(), resolved(c).Tenant, principal(c), id)
	replyResult(c, 200, v, e)
}
func (s *Server) onlineDetail(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	v, e := s.OnlineSessions.Detail(c.Request.Context(), resolved(c).Tenant, principal(c), id)
	replyResult(c, 200, v, e)
}
func (s *Server) onlineSave(create bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		var in onlinesessions.Input
		if !Decode(c, &in) {
			return
		}
		course := uuid.Nil
		if create {
			course = id
			id = uuid.Nil
		}
		v, e := s.OnlineSessions.Save(c.Request.Context(), resolved(c).Tenant, principal(c), course, id, in)
		status := 200
		if create {
			status = 201
		}
		replyResult(c, status, v, e)
	}
}
func (s *Server) onlineChange(remove bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		var in struct {
			Revision int64  `json:"revision"`
			Reason   string `json:"reason"`
		}
		if !Decode(c, &in) {
			return
		}
		e := s.OnlineSessions.Change(c.Request.Context(), resolved(c).Tenant, principal(c), id, in.Revision, in.Reason, remove)
		replyResult(c, 200, gin.H{}, e)
	}
}
