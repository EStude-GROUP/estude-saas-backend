package httpapi

import (
	"encoding/json"
	"github.com/EStude-IUH/estude-backend/internal/modules/assignments"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"strings"
)

func (s *Server) assignmentRoutes(protected *gin.RouterGroup) {
	protected.GET("/teacher/lessons/:id/assignments", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.Assignments.TeacherList(c.Request.Context(), resolved(c).Tenant, principal(c), id)
		replyResult(c, 200, v, e)
	})
	protected.POST("/teacher/lessons/:id/assignments", s.assignmentSave("create"))
	protected.GET("/teacher/assignments/:id", s.assignmentDetail(false))
	protected.GET("/teacher/assignments/:id/preview", s.assignmentDetail(true))
	protected.PATCH("/teacher/assignments/:id", s.assignmentSave("update"))
	protected.PATCH("/teacher/assignments/:id/lifecycle", s.assignmentSave("lifecycle"))
	protected.DELETE("/teacher/assignments/:id", s.assignmentSave("delete"))
	protected.PATCH("/teacher/assignments/:id/recipients/:studentId/excuse", s.assignmentRecipient(false))
	protected.POST("/teacher/assignments/:id/recipients/:studentId/exception", s.assignmentRecipient(true))
	protected.GET("/teacher/assignment-submissions/:id", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.Assignments.TeacherAttempt(c.Request.Context(), resolved(c).Tenant, principal(c), id)
		replyResult(c, 200, v, e)
	})
	protected.PATCH("/teacher/assignment-submissions/:id/grade", s.assignmentGrade(false))
	protected.POST("/teacher/assignment-submissions/:id/return", s.assignmentGrade(true))
	protected.GET("/student/assignments", s.assignmentStudentList(false))
	protected.GET("/student/assignments/history", s.assignmentStudentList(true))
	protected.GET("/student/assignments/:id", s.assignmentStudentDetail(false))
	protected.GET("/student/assignments/:id/history", s.assignmentStudentDetail(true))
	protected.POST("/student/assignments/:id/submissions", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		var in assignments.SubmitInput
		if !Decode(c, &in) {
			return
		}
		v, e := s.Assignments.Submit(c.Request.Context(), resolved(c).Tenant, principal(c), id, in)
		replyResult(c, 201, v, e)
	})
	protected.POST("/student/assignments/:id/files/upload-url", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		var in assignments.UploadInput
		if !Decode(c, &in) {
			return
		}
		v, e := s.Assignments.Upload(c.Request.Context(), resolved(c).Tenant, principal(c), id, in)
		replyResult(c, 201, v, e)
	})
	protected.POST("/student/assignment-files/:id/confirm", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.Assignments.Confirm(c.Request.Context(), resolved(c).Tenant, principal(c), id)
		replyResult(c, 201, v, e)
	})
	protected.GET("/assignment-files/:id/access", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.Assignments.FileAccess(c.Request.Context(), resolved(c).Tenant, principal(c), id)
		replyResult(c, 200, v, e)
	})
}
func assignmentDecode(c *gin.Context, out any, fields string) bool {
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
			Fail(c, 400, "Trường bài tập không được hỗ trợ: "+k)
			return false
		}
	}
	b, _ := json.Marshal(raw)
	if json.Unmarshal(b, out) != nil {
		Fail(c, 400, "Dữ liệu bài tập không hợp lệ")
		return false
	}
	return true
}
func (s *Server) assignmentSave(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		var in assignments.Input
		if action != "delete" {
			fields := "title termId description instructions maxScore availableFrom dueAt cutoffAt allowLateSubmission allowResubmit maxAttempts submissionType assessmentPurpose requiredForCompletion completionRule passingScore"
			if action == "update" {
				fields += " revision"
			}
			if action == "lifecycle" {
				fields = "status revision"
			}
			if !assignmentDecode(c, &in, fields) {
				return
			}
		}
		v, e := s.Assignments.Save(c.Request.Context(), resolved(c).Tenant, principal(c), id, in, action)
		status := 200
		if action == "create" {
			status = 201
		}
		replyResult(c, status, v, e)
	}
}
func (s *Server) assignmentDetail(preview bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		filter := c.DefaultQuery("filter", "ALL")
		if preview {
			filter = "ALL"
		}
		v, e := s.Assignments.TeacherDetail(c.Request.Context(), resolved(c).Tenant, principal(c), id, filter)
		replyResult(c, 200, v, e)
	}
}
func (s *Server) assignmentRecipient(extension bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		student, ok := parseID(c, "studentId")
		if !ok {
			return
		}
		var in assignments.RecipientInput
		fields := "revision reason excused"
		if extension {
			fields = "revision reason dueAt cutoffAt"
		}
		if !assignmentDecode(c, &in, fields) {
			return
		}
		v, e := s.Assignments.RecipientChange(c.Request.Context(), resolved(c).Tenant, principal(c), id, student, in, extension)
		status := 200
		if extension {
			status = 201
		}
		replyResult(c, status, v, e)
	}
}
func (s *Server) assignmentGrade(publish bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		var in assignments.GradeInput
		fields := "score feedback reason revision"
		if publish {
			fields = "reason revision"
		}
		if !assignmentDecode(c, &in, fields) {
			return
		}
		v, e := s.Assignments.Grade(c.Request.Context(), resolved(c).Tenant, principal(c), id, in, publish)
		replyResult(c, 200, v, e)
	}
}
func (s *Server) assignmentStudentList(history bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := uuid.Nil
		if raw := c.Query("lessonId"); raw != "" {
			var e error
			id, e = uuid.Parse(raw)
			if e != nil {
				Fail(c, 400, "lessonId không hợp lệ")
				return
			}
		}
		v, e := s.Assignments.StudentList(c.Request.Context(), resolved(c).Tenant, principal(c), id, history)
		replyResult(c, 200, v, e)
	}
}
func (s *Server) assignmentStudentDetail(history bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.Assignments.StudentDetail(c.Request.Context(), resolved(c).Tenant, principal(c), id, history)
		replyResult(c, 200, v, e)
	}
}
