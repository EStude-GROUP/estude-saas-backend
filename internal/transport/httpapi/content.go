package httpapi

import (
	"encoding/json"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"strings"
)

func (s *Server) contentRoutes(protected *gin.RouterGroup) {
	protected.GET("/student/courses", func(c *gin.Context) {
		v, e := s.Content.Courses(c.Request.Context(), resolved(c).Tenant, principal(c), uuid.Nil, uuid.Nil)
		replyResult(c, 200, v, e)
	})
	protected.GET("/student/courses/:classId/:subjectId", func(c *gin.Context) {
		cl, ok := parseID(c, "classId")
		if !ok {
			return
		}
		su, ok := parseID(c, "subjectId")
		if !ok {
			return
		}
		v, e := s.Content.Courses(c.Request.Context(), resolved(c).Tenant, principal(c), cl, su)
		replyResult(c, 200, v, e)
	})
	protected.GET("/teacher/assigned-classes/:id/topics", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		su := uuid.Nil
		if raw := c.Query("subjectId"); raw != "" {
			var e error
			su, e = uuid.Parse(raw)
			if e != nil {
				Fail(c, 400, "subjectId không hợp lệ")
				return
			}
		}
		v, e := s.Content.Topics(c.Request.Context(), resolved(c).Tenant, principal(c), id, su, false)
		replyResult(c, 200, v, e)
	})
	protected.POST("/teacher/assigned-classes/:id/topics", s.contentMutation("topic", "create"))
	protected.PATCH("/teacher/class-topics/:id", s.contentMutation("topic", "update"))
	protected.DELETE("/teacher/class-topics/:id", s.contentMutation("topic", "delete"))
	protected.GET("/teacher/class-topics/:id/preview", s.contentView("topic", false, false))
	protected.PATCH("/teacher/class-topics/:id/lifecycle", s.contentMutation("topic", "lifecycle"))
	protected.POST("/teacher/assigned-classes/:id/subjects/:subjectId/topics/reorder", s.contentReorder("topic"))
	protected.GET("/teacher/class-topics/:id/lessons", s.contentView("topic", false, true))
	protected.POST("/teacher/class-topics/:id/lessons", s.contentMutation("lesson", "create"))
	protected.PATCH("/teacher/lessons/:id", s.contentMutation("lesson", "update"))
	protected.DELETE("/teacher/lessons/:id", s.contentMutation("lesson", "delete"))
	protected.PATCH("/teacher/lessons/:id/lifecycle", s.contentMutation("lesson", "lifecycle"))
	protected.POST("/teacher/class-topics/:id/lessons/reorder", s.contentReorder("lesson"))
	protected.POST("/teacher/lessons/:id/resources", s.contentMutation("resource", "create"))
	protected.PATCH("/teacher/lesson-resources/:id", s.contentMutation("resource", "update"))
	protected.DELETE("/teacher/lesson-resources/:id", s.contentMutation("resource", "delete"))
	protected.PATCH("/teacher/lesson-resources/:id/lifecycle", s.contentMutation("resource", "lifecycle"))
	protected.POST("/teacher/lessons/:id/resources/reorder", s.contentReorder("resource"))
	protected.POST("/teacher/lesson-resources/:id/show-to-students", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.Content.Show(c.Request.Context(), resolved(c).Tenant, principal(c), id)
		replyResult(c, 201, v, e)
	})
	protected.GET("/student/lessons/:id", s.contentView("lesson", true, false))
	protected.GET("/student/lesson-resources/:id/access", s.contentAccess(true, true, true))
	protected.GET("/teacher/lesson-resources/:id/access", s.contentAccess(true, false, true))
	protected.POST("/teacher/class-topics/:id/materials/upload-url", s.contentUpload("topic"))
	protected.POST("/teacher/lessons/:id/materials/upload-url", s.contentUpload("lesson"))
	protected.POST("/teacher/material-library/upload-url", s.contentUpload("library"))
	protected.GET("/teacher/material-library", func(c *gin.Context) {
		v, e := s.Content.Library(c.Request.Context(), resolved(c).Tenant, principal(c))
		replyResult(c, 200, v, e)
	})
	protected.POST("/teacher/material-library/assign", func(c *gin.Context) {
		var in content.AssignInput
		if !Decode(c, &in) {
			return
		}
		v, e := s.Content.Assign(c.Request.Context(), resolved(c).Tenant, principal(c), in)
		replyResult(c, 201, v, e)
	})
	protected.DELETE("/teacher/class-topics/:id/materials/:materialId", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		m, ok := parseID(c, "materialId")
		if !ok {
			return
		}
		v, e := s.Content.Remove(c.Request.Context(), resolved(c).Tenant, principal(c), id, m)
		replyResult(c, 200, v, e)
	})
	protected.POST("/teacher/materials/:id/confirm", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.Content.Confirm(c.Request.Context(), resolved(c).Tenant, principal(c), id)
		replyResult(c, 201, v, e)
	})
	protected.GET("/teacher/materials/:id/download-url", s.contentAccess(false, false, false))
	protected.GET("/teacher/materials/:id/preview-url", s.contentAccess(false, false, true))
	protected.GET("/student/materials/:id/download-url", s.contentAccess(false, true, false))
	protected.GET("/student/materials/:id/preview-url", s.contentAccess(false, true, true))
	protected.DELETE("/teacher/materials/:id", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.Content.DeleteMaterial(c.Request.Context(), resolved(c).Tenant, principal(c), id)
		replyResult(c, 200, v, e)
	})
	protected.GET("/topics", func(c *gin.Context) {
		id := uuid.Nil
		if raw := c.Query("subjectId"); raw != "" {
			var e error
			id, e = uuid.Parse(raw)
			if e != nil {
				Fail(c, 400, "subjectId không hợp lệ")
				return
			}
		}
		v, e := s.Content.Catalog(c.Request.Context(), resolved(c).Tenant, principal(c), id, nil)
		replyResult(c, 200, v, e)
	})
	protected.POST("/topics", func(c *gin.Context) {
		var in content.Input
		if !contentDecode(c, &in, "subjectId name description") {
			return
		}
		v, e := s.Content.Catalog(c.Request.Context(), resolved(c).Tenant, principal(c), uuid.Nil, &in)
		if e != nil {
			HandleError(c, e)
			return
		}
		Reply(c, 201, v[0])
	})
}

// Reject unsupported fields per operation, including immutable creator/scope.
func contentDecode(c *gin.Context, in *content.Input, fields string) bool {
	var raw map[string]json.RawMessage
	if !Decode(c, &raw) {
		return false
	}
	allowed := map[string]bool{}
	for _, f := range strings.Fields(fields) {
		allowed[f] = true
	}
	for k := range raw {
		if !allowed[k] {
			Fail(c, 400, "Trường nội dung không được hỗ trợ: "+k)
			return false
		}
	}
	b, _ := json.Marshal(raw)
	if json.Unmarshal(b, in) != nil {
		Fail(c, 400, "Dữ liệu nội dung không hợp lệ")
		return false
	}
	return true
}
func (s *Server) contentMutation(kind, action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		var in content.Input
		if action != "delete" {
			fields := "description sortOrder availableFrom availableUntil"
			if kind == "topic" {
				fields += " name"
				if action == "create" {
					fields += " subjectId courseOfferingId"
				}
			} else {
				fields += " title requiredForCompletion"
				if kind == "lesson" {
					fields += " content"
				} else if action == "create" {
					fields += " type materialId linkUrl"
				}
			}
			if action == "lifecycle" {
				fields = "status availableFrom availableUntil"
			}
			if !contentDecode(c, &in, fields) {
				return
			}
		}
		v, e := s.Content.Mutate(c.Request.Context(), resolved(c).Tenant, principal(c), kind, action, id, in)
		status := 200
		if action == "create" {
			status = 201
		}
		replyResult(c, status, v, e)
	}
}
func (s *Server) contentView(kind string, student, lessons bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.Content.View(c.Request.Context(), resolved(c).Tenant, principal(c), kind, id, student)
		if lessons && e == nil {
			v = v.(content.TopicView).Lessons
		}
		replyResult(c, 200, v, e)
	}
}
func (s *Server) contentReorder(kind string) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		sub := uuid.Nil
		if kind == "topic" {
			sub, ok = parseID(c, "subjectId")
			if !ok {
				return
			}
		}
		var in content.Input
		if !contentDecode(c, &in, "ids") {
			return
		}
		v, e := s.Content.Reorder(c.Request.Context(), resolved(c).Tenant, principal(c), kind, id, sub, in.IDs)
		replyResult(c, 201, v, e)
	}
}
func (s *Server) contentUpload(kind string) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := uuid.Nil
		if kind != "library" {
			var ok bool
			id, ok = parseID(c, "id")
			if !ok {
				return
			}
		}
		var in content.UploadInput
		if !Decode(c, &in) {
			return
		}
		v, e := s.Content.Upload(c.Request.Context(), resolved(c).Tenant, principal(c), kind, id, in)
		replyResult(c, 201, v, e)
	}
}
func (s *Server) contentAccess(placement, student, preview bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.Content.Access(c.Request.Context(), resolved(c).Tenant, principal(c), id, placement, student, preview)
		replyResult(c, 200, v, e)
	}
}
