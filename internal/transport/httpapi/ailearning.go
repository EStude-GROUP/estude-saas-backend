package httpapi

import (
	"github.com/EStude-IUH/estude-backend/internal/modules/ailearning"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func (s *Server) aiLearningRoutes(protected *gin.RouterGroup) {
	protected.GET("/question-bank/exam-sets", func(c *gin.Context) {
		v, e := s.AILearning.SavedExamSets(c.Request.Context(), resolved(c).Tenant, principal(c))
		replyResult(c, 200, v, e)
	})
	protected.POST("/ai-exam-sets", func(c *gin.Context) {
		var in ailearning.ExamSetInput
		if !Decode(c, &in) {
			return
		}
		v, e := s.AILearning.CreateExamSet(c.Request.Context(), resolved(c).Tenant, principal(c), in, c.GetHeader("Idempotency-Key"))
		replyResult(c, 202, v, e)
	})
	protected.GET("/ai-exam-sets", func(c *gin.Context) {
		v, e := s.AILearning.ExamSets(c.Request.Context(), resolved(c).Tenant, principal(c))
		replyResult(c, 200, v, e)
	})
	getSet := func(retry bool) gin.HandlerFunc {
		return func(c *gin.Context) {
			id, ok := parseID(c, "id")
			if !ok {
				return
			}
			v, e := s.AILearning.GetExamSet(c.Request.Context(), resolved(c).Tenant, principal(c), id, retry)
			replyResult(c, 200, v, e)
		}
	}
	protected.GET("/ai-exam-sets/:id", getSet(false))
	protected.POST("/ai-exam-sets/:id/retry", getSet(true))
	protected.POST("/ai-exam-sets/:id/approve", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.AILearning.ApproveExamSet(c.Request.Context(), resolved(c).Tenant, principal(c), id)
		replyResult(c, 200, v, e)
	})
	protected.POST("/exams/list/ai-analysis", func(c *gin.Context) {
		var in ailearning.AnalysisListInput
		if !Decode(c, &in) {
			return
		}
		v, e := s.AILearning.AnalysisList(c.Request.Context(), resolved(c).Tenant, principal(c), in)
		replyResult(c, 201, v, e)
	})
	protected.GET("/exams/:id/class-report/ai-analysis", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.AILearning.Analysis(c.Request.Context(), resolved(c).Tenant, principal(c), id, false, false)
		replyResult(c, 200, v, e)
	})
	protected.POST("/exams/:id/class-report/ai-analysis", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		var in struct {
			Refresh bool `json:"refresh"`
		}
		if !Decode(c, &in) {
			return
		}
		v, e := s.AILearning.Analysis(c.Request.Context(), resolved(c).Tenant, principal(c), id, true, in.Refresh)
		replyResult(c, 201, v, e)
	})

	protected.GET("/ai-questions/draft", func(c *gin.Context) {
		v, e := s.AILearning.Draft(c.Request.Context(), resolved(c).Tenant, principal(c), nil)
		replyResult(c, 200, v, e)
	})
	protected.POST("/ai-questions/draft", func(c *gin.Context) {
		var in ailearning.DraftInput
		if !Decode(c, &in) {
			return
		}
		v, e := s.AILearning.Draft(c.Request.Context(), resolved(c).Tenant, principal(c), &in)
		replyResult(c, 201, v, e)
	})
	protected.POST("/ai-questions/jobs", func(c *gin.Context) {
		var in ailearning.GenerateInput
		if !Decode(c, &in) {
			return
		}
		v, e := s.AILearning.CreateQuestionJob(c.Request.Context(), resolved(c).Tenant, principal(c), in, c.GetHeader("Idempotency-Key"))
		replyResult(c, 202, v, e)
	})
	protected.GET("/ai-questions/jobs", func(c *gin.Context) {
		v, e := s.AILearning.QuestionJobs(c.Request.Context(), resolved(c).Tenant, principal(c))
		replyResult(c, 200, v, e)
	})
	getJob := func(retry bool) gin.HandlerFunc {
		return func(c *gin.Context) {
			id, ok := parseID(c, "id")
			if !ok {
				return
			}
			v, e := s.AILearning.GetQuestionJob(c.Request.Context(), resolved(c).Tenant, principal(c), id, retry)
			replyResult(c, 200, v, e)
		}
	}
	protected.GET("/ai-questions/jobs/:id", getJob(false))
	protected.POST("/ai-questions/jobs/:id/retry", getJob(true))
	protected.POST("/ai-questions/generate", func(c *gin.Context) {
		var in ailearning.GenerateInput
		if !Decode(c, &in) {
			return
		}
		v, e := s.AILearning.Generate(c.Request.Context(), resolved(c).Tenant, principal(c), in, c.GetHeader("Idempotency-Key"), uuid.Nil)
		replyResult(c, 201, v, e)
	})
	protected.PATCH("/ai-questions/:id", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		var in ailearning.EditInput
		if !Decode(c, &in) {
			return
		}
		v, e := s.AILearning.Edit(c.Request.Context(), resolved(c).Tenant, principal(c), id, in, false)
		replyResult(c, 200, v, e)
	})
	protected.POST("/ai-questions/:id/reject", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.AILearning.Edit(c.Request.Context(), resolved(c).Tenant, principal(c), id, ailearning.EditInput{}, true)
		replyResult(c, 201, v, e)
	})
	protected.POST("/ai-questions/:id/regenerate", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.AILearning.Regenerate(c.Request.Context(), resolved(c).Tenant, principal(c), id, c.GetHeader("Idempotency-Key"))
		replyResult(c, 201, v, e)
	})
	approve := func(bulk bool) gin.HandlerFunc {
		return func(c *gin.Context) {
			var in struct {
				QuestionIDs []uuid.UUID `json:"questionIds"`
				FolderID    *uuid.UUID  `json:"folderId"`
			}
			fields := "folderId"
			if bulk {
				fields += " questionIds"
			}
			if !assignmentDecode(c, &in, fields) {
				return
			}
			if !bulk {
				id, ok := parseID(c, "id")
				if !ok {
					return
				}
				in.QuestionIDs = []uuid.UUID{id}
			}
			v, e := s.AILearning.Approve(c.Request.Context(), resolved(c).Tenant, principal(c), in.QuestionIDs, in.FolderID)
			if !bulk && e == nil {
				replyResult(c, 201, v[0], nil)
				return
			}
			replyResult(c, 201, v, e)
		}
	}
	protected.POST("/ai-questions/:id/approve", approve(false))
	protected.POST("/ai-questions/approve-bulk", approve(true))

	getSettings := func(system bool) gin.HandlerFunc {
		return func(c *gin.Context) {
			v, e := s.AILearning.Settings(c.Request.Context(), resolved(c).Tenant, principal(c), system, nil)
			replyResult(c, 200, v, e)
		}
	}
	protected.GET("/ai-question-settings/me", getSettings(false))
	protected.GET("/ai-question-settings/system", getSettings(true))
	putSettings := func(system bool) gin.HandlerFunc {
		return func(c *gin.Context) {
			var in ailearning.SettingsInput
			fields := "levels defaultQuantity"
			if system {
				fields = "levels maxQuestionsPerGeneration"
			}
			if !assignmentDecode(c, &in, fields) {
				return
			}
			v, e := s.AILearning.Settings(c.Request.Context(), resolved(c).Tenant, principal(c), system, &in)
			replyResult(c, 200, v, e)
		}
	}
	protected.PUT("/ai-question-settings/me", putSettings(false))
	protected.PUT("/ai-question-settings/system", putSettings(true))

}
