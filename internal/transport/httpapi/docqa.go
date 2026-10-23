package httpapi

import (
	"strconv"
	"strings"

	"github.com/EStude-IUH/estude-backend/internal/modules/docqa"
	"github.com/gin-gonic/gin"
)

// docQAKind maps the URL segment to a document kind; anything else is rejected.
func docQAKind(c *gin.Context) (string, bool) {
	switch strings.ToLower(c.Param("kind")) {
	case "own":
		return docqa.KindOwn, true
	case "course":
		return docqa.KindCourse, true
	}
	Fail(c, 404, "Loại tài liệu không hợp lệ")
	return "", false
}

func (s *Server) docQARoutes(protected *gin.RouterGroup) {
	protected.GET("/study-qa/limits", func(c *gin.Context) {
		v, e := s.DocQA.Limits(c.Request.Context(), resolved(c).Tenant, principal(c))
		replyResult(c, 200, v, e)
	})
	protected.GET("/study-qa/documents/:kind/:id/messages", func(c *gin.Context) {
		kind, ok := docQAKind(c)
		if !ok {
			return
		}
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		limit := 30
		if raw := c.Query("limit"); raw != "" {
			n, e := strconv.Atoi(raw)
			if e != nil || n < 1 || n > 100 {
				Fail(c, 400, "Giới hạn không hợp lệ")
				return
			}
			limit = n
		}
		v, e := s.DocQA.History(c.Request.Context(), resolved(c).Tenant, principal(c), kind, id, limit)
		replyResult(c, 200, v, e)
	})
	protected.POST("/study-qa/documents/:kind/:id/ask", s.rateLimit(20, "study-qa"), func(c *gin.Context) {
		kind, ok := docQAKind(c)
		if !ok {
			return
		}
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		var in docqa.AskInput
		if !Decode(c, &in) {
			return
		}
		v, e := s.DocQA.Ask(c.Request.Context(), resolved(c).Tenant, principal(c), kind, id, in)
		replyResult(c, 201, v, e)
	})
}
