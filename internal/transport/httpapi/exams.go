package httpapi

import (
	"github.com/EStude-IUH/estude-backend/internal/modules/exams"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func (s *Server) examRoutes(protected *gin.RouterGroup) {
	protected.GET("/student/exam-reviews", func(c *gin.Context) {
		v, e := s.Exams.StudentExamReviews(c.Request.Context(), resolved(c).Tenant, principal(c))
		replyResult(c, 200, v, e)
	})
	protected.GET("/exam-print-templates", func(c *gin.Context) {
		out, err := s.Exams.PrintTemplates(c.Request.Context(), resolved(c).Tenant, principal(c))
		replyResult(c, 200, out, err)
	})
	protected.POST("/exam-print-templates", s.examPrintTemplateWrite("create"))
	protected.PUT("/exam-print-templates/:id", s.examPrintTemplateWrite("update"))
	protected.DELETE("/exam-print-templates/:id", s.examPrintTemplateWrite("delete"))
	protected.GET("/teacher-settings/exam-defaults", s.examDefaults(false))
	protected.PUT("/teacher-settings/exam-defaults", s.examDefaults(true))
	protected.GET("/exams", func(c *gin.Context) {
		v, e := s.Exams.List(c.Request.Context(), resolved(c).Tenant, principal(c))
		replyResult(c, 200, v, e)
	})
	protected.GET("/exams/:id", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.Exams.Get(c.Request.Context(), resolved(c).Tenant, principal(c), id)
		replyResult(c, 200, v, e)
	})
	protected.POST("/exams", s.examSave(true))
	protected.PATCH("/exams/:id", s.examSave(false))
	protected.POST("/exams/:id/publish", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.Exams.Publish(c.Request.Context(), resolved(c).Tenant, principal(c), id)
		replyResult(c, 201, v, e)
	})
	protected.GET("/exams/:id/class-report", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.Exams.Report(c.Request.Context(), resolved(c).Tenant, principal(c), id)
		replyResult(c, 200, v, e)
	})
	protected.GET("/exams/:id/submissions", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.Exams.Submissions(c.Request.Context(), resolved(c).Tenant, principal(c), id)
		replyResult(c, 200, v, e)
	})
	protected.POST("/exams/:id/results/publish", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.Exams.PublishResults(c.Request.Context(), resolved(c).Tenant, principal(c), id)
		replyResult(c, 201, v, e)
	})
	protected.PATCH("/exam-attempts/:id/essay-grades/:questionId", s.examGrade(false))
	protected.POST("/exam-attempts/:id/finalize", s.examGrade(true))
	protected.DELETE("/exams/:id", s.examLifecycle(false))
	protected.POST("/exams/:id/archive", s.examLifecycle(true))
	protected.POST("/exams/:id/makeup", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		var in exams.Input
		if !Decode(c, &in) {
			return
		}
		v, e := s.Exams.Makeup(c.Request.Context(), resolved(c).Tenant, principal(c), id, in)
		replyResult(c, 201, v, e)
	})
	protected.GET("/exams/:id/learning-exceptions", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.Exams.Exceptions(c.Request.Context(), resolved(c).Tenant, principal(c), id)
		replyResult(c, 200, v, e)
	})
	protected.POST("/exams/:id/students/:studentId/exception", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		student, ok := parseID(c, "studentId")
		if !ok {
			return
		}
		var in exams.Exception
		if !assignmentDecode(c, &in, "revision reason startsAt endsAt durationMinutes attemptsAllowed kind") {
			return
		}
		v, e := s.Exams.GrantException(c.Request.Context(), resolved(c).Tenant, principal(c), id, student, in)
		replyResult(c, 201, v, e)
	})
	protected.POST("/exams/:id/question-resolution", s.examResolve(false))
	protected.POST("/exams/:id/regrade-answer-key", s.examResolve(true))
	protected.POST("/exams/:id/attempts", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		var in struct {
			AccessCode string `json:"accessCode"`
		}
		if !Decode(c, &in) {
			return
		}
		if len(in.AccessCode) > 64 {
			Fail(c, 400, "Mã quá dài")
			return
		}
		v, e := s.Exams.Start(c.Request.Context(), resolved(c).Tenant, principal(c), id, in.AccessCode)
		replyResult(c, 201, v, e)
	})
	protected.GET("/exam-attempts/:id", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.Exams.GetAttempt(c.Request.Context(), resolved(c).Tenant, principal(c), id)
		replyResult(c, 200, v, e)
	})
	protected.PATCH("/exam-attempts/:id/answer", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		var in exams.Answer
		if !Decode(c, &in) {
			return
		}
		v, e := s.Exams.SaveAnswer(c.Request.Context(), resolved(c).Tenant, principal(c), id, in)
		replyResult(c, 200, v, e)
	})
	// Photographed answers for essay questions (answer mode PHOTO or BOTH).
	protected.POST("/exam-attempts/:id/questions/:questionId/files/upload-url", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		questionID, ok := parseID(c, "questionId")
		if !ok {
			return
		}
		var in exams.AnswerUploadInput
		if !Decode(c, &in) {
			return
		}
		v, e := s.Exams.UploadAnswerFile(c.Request.Context(), resolved(c).Tenant, principal(c), id, questionID, in)
		replyResult(c, 201, v, e)
	})
	protected.POST("/student/exam-answer-files/:id/confirm", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.Exams.ConfirmAnswerFile(c.Request.Context(), resolved(c).Tenant, principal(c), id)
		replyResult(c, 201, v, e)
	})
	protected.DELETE("/student/exam-answer-files/:id", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		e := s.Exams.DeleteAnswerFile(c.Request.Context(), resolved(c).Tenant, principal(c), id)
		replyResult(c, 200, gin.H{"deleted": true}, e)
	})
	protected.GET("/exam-answer-files/:id/access", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.Exams.AnswerFileAccess(c.Request.Context(), resolved(c).Tenant, principal(c), id)
		replyResult(c, 200, v, e)
	})
	protected.POST("/exam-attempts/:id/submit", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		var in struct {
			Answers []exams.Answer `json:"answers"`
		}
		if !Decode(c, &in) {
			return
		}
		v, e := s.Exams.Submit(c.Request.Context(), resolved(c).Tenant, principal(c), id, in.Answers)
		replyResult(c, 201, v, e)
	})
}
func (s *Server) examSave(create bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := uuid.Nil
		if !create {
			var ok bool
			id, ok = parseID(c, "id")
			if !ok {
				return
			}
		}
		var in exams.Input
		if !Decode(c, &in) {
			return
		}
		if len(in.StudentIDs) > 0 || in.RequestKey != "" || in.Reason != "" {
			Fail(c, 400, "Trường thi bù chỉ dùng tại endpoint thi bù")
			return
		}
		v, e := s.Exams.Save(c.Request.Context(), resolved(c).Tenant, principal(c), id, in)
		status := 200
		if create {
			status = 201
		}
		replyResult(c, status, v, e)
	}
}
func (s *Server) examDefaults(save bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in *exams.Defaults
		if save {
			in = &exams.Defaults{}
			if !Decode(c, in) {
				return
			}
		}
		v, e := s.Exams.Defaults(c.Request.Context(), resolved(c).Tenant, principal(c), in)
		replyResult(c, 200, v, e)
	}
}

func (s *Server) examGrade(final bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		question := uuid.Nil
		if !final {
			question, ok = parseID(c, "questionId")
			if !ok {
				return
			}
		}
		var in exams.GradeInput
		if final {
			var reason struct {
				Reason   string `json:"reason"`
				Revision *int64 `json:"revision"`
			}
			if !Decode(c, &reason) {
				return
			}
			in.Reason = reason.Reason
			in.Revision = reason.Revision
		} else {
			if !Decode(c, &in) {
				return
			}
		}
		v, e := s.Exams.Grade(c.Request.Context(), resolved(c).Tenant, principal(c), id, question, in, final)
		code := 200
		if final {
			code = 201
		}
		replyResult(c, code, v, e)
	}
}

func (s *Server) examLifecycle(archive bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.Exams.Lifecycle(c.Request.Context(), resolved(c).Tenant, principal(c), id, archive)
		code := 200
		if archive {
			code = 201
		}
		replyResult(c, code, v, e)
	}
}
func (s *Server) examResolve(key bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		var in exams.Resolution
		fields := "questionId mode correctOptionIds expectedUpdatedAt reason"
		if key {
			fields = "questionId correctOptionIds reason"
		}
		if !assignmentDecode(c, &in, fields) {
			return
		}
		if key {
			in.Mode = "CORRECT_KEY"
		} else if in.ExpectedUpdatedAt == nil {
			Fail(c, 400, "Thiếu phiên bản đề")
			return
		}
		v, e := s.Exams.Resolve(c.Request.Context(), resolved(c).Tenant, principal(c), id, in)
		replyResult(c, 201, v, e)
	}
}

func (s *Server) examPrintTemplateWrite(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := uuid.Nil
		if action != "create" {
			var ok bool
			id, ok = parseID(c, "id")
			if !ok {
				return
			}
		}
		var in exams.PrintTemplateInput
		if !Decode(c, &in) {
			return
		}
		out, err := s.Exams.SavePrintTemplate(c.Request.Context(), resolved(c).Tenant, principal(c), id, in, action == "delete")
		status := 200
		if action == "create" {
			status = 201
		}
		replyResult(c, status, out, err)
	}
}
