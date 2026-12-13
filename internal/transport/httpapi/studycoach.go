package httpapi

import (
	"github.com/EStude-IUH/estude-backend/internal/modules/studycoach"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"strconv"
)

func studyQueryID(c *gin.Context, key string) (uuid.UUID, bool) {
	raw := c.Query(key)
	if raw == "" {
		return uuid.Nil, true
	}
	id, e := uuid.Parse(raw)
	if e != nil || id == uuid.Nil {
		Fail(c, 400, "Mã lọc không hợp lệ")
		return uuid.Nil, false
	}
	return id, true
}
func (s *Server) studyCoachRoutes(protected *gin.RouterGroup) {
	protected.GET("/study-coach/capabilities", func(c *gin.Context) {
		v, e := s.StudyCoach.Capabilities(c.Request.Context(), resolved(c).Tenant, principal(c))
		replyResult(c, 200, v, e)
	})
	protected.GET("/study-coach/materials", func(c *gin.Context) {
		page, limit := 1, 6
		for _, item := range []struct {
			key string
			dst *int
		}{{"page", &page}, {"limit", &limit}} {
			if raw := c.Query(item.key); raw != "" {
				n, e := strconv.Atoi(raw)
				if e != nil {
					Fail(c, 400, "Phân trang không hợp lệ")
					return
				}
				*item.dst = n
			}
		}
		v, e := s.StudyCoach.Materials(c.Request.Context(), resolved(c).Tenant, principal(c), page, limit, uuid.Nil)
		replyResult(c, 200, v, e)
	})
	protected.GET("/study-coach/materials/:id", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.StudyCoach.Materials(c.Request.Context(), resolved(c).Tenant, principal(c), 1, 6, id)
		replyResult(c, 200, v, e)
	})
	protected.GET("/study-coach/materials/:id/knowledge-map", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.StudyCoach.KnowledgeMap(c.Request.Context(), resolved(c).Tenant, principal(c), id)
		replyResult(c, 200, v, e)
	})
	protected.POST("/study-coach/materials/upload-url", func(c *gin.Context) {
		var in studycoach.UploadInput
		if !Decode(c, &in) {
			return
		}
		v, e := s.StudyCoach.Upload(c.Request.Context(), resolved(c).Tenant, principal(c), in)
		replyResult(c, 201, v, e)
	})
	protected.POST("/study-coach/materials/:id/confirm", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.StudyCoach.Confirm(c.Request.Context(), resolved(c).Tenant, principal(c), id)
		replyResult(c, 201, v, e)
	})
	protected.GET("/study-coach/materials/:id/practice-generation", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.StudyCoach.PracticeJob(c.Request.Context(), resolved(c).Tenant, principal(c), id)
		replyResult(c, 200, v, e)
	})
	protected.POST("/study-coach/materials/:id/practice-generation", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		var in struct {
			Kind string `json:"kind"`
		}
		if !Decode(c, &in) {
			return
		}
		v, e := s.StudyCoach.GeneratePractice(c.Request.Context(), resolved(c).Tenant, principal(c), id, in.Kind)
		replyResult(c, 202, v, e)
	})
	protected.POST("/study-coach/materials/:id/process", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.StudyCoach.Process(c.Request.Context(), resolved(c).Tenant, principal(c), id)
		replyResult(c, 201, v, e)
	})
	protected.POST("/study-coach/materials/:id/cancel", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.StudyCoach.Cancel(c.Request.Context(), resolved(c).Tenant, principal(c), id, false)
		replyResult(c, 201, v, e)
	})
	protected.DELETE("/study-coach/materials/:id", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.StudyCoach.Cancel(c.Request.Context(), resolved(c).Tenant, principal(c), id, true)
		replyResult(c, 200, v, e)
	})
	protected.GET("/study-coach/jobs/:id", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.StudyCoach.Job(c.Request.Context(), resolved(c).Tenant, principal(c), id)
		replyResult(c, 200, v, e)
	})
	cards := func(queue bool) gin.HandlerFunc {
		return func(c *gin.Context) {
			document, ok := studyQueryID(c, "documentId")
			if !ok {
				return
			}
			concept, ok := studyQueryID(c, "conceptId")
			if !ok {
				return
			}
			f := studycoach.CardFilters{DocumentID: document, ConceptID: concept, Mode: c.DefaultQuery("mode", "DUE")}
			if f.Mode != "DUE" && f.Mode != "ALL" {
				Fail(c, 400, "Chế độ ôn tập không hợp lệ")
				return
			}
			if raw := c.Query("due"); raw != "" {
				value, e := strconv.ParseBool(raw)
				if e != nil {
					Fail(c, 400, "Bộ lọc due không hợp lệ")
					return
				}
				f.Due = value
			}
			if raw := c.Query("limit"); raw != "" {
				n, e := strconv.Atoi(raw)
				if e != nil || n < 1 {
					Fail(c, 400, "Giới hạn không hợp lệ")
					return
				}
				f.Limit = n
			}
			v, e := s.StudyCoach.Cards(c.Request.Context(), resolved(c).Tenant, principal(c), f, uuid.Nil, queue)
			replyResult(c, 200, v, e)
		}
	}
	protected.GET("/study-coach/flashcards", cards(false))
	protected.GET("/study-coach/flashcards/due", cards(true))

	protected.GET("/study-coach/flashcards/:id", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.StudyCoach.Cards(c.Request.Context(), resolved(c).Tenant, principal(c), studycoach.CardFilters{}, id, false)
		replyResult(c, 200, v, e)
	})
	protected.POST("/study-coach/flashcards/:id/review", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		var in struct {
			Rating        int    `json:"rating"`
			ClientEventID string `json:"clientEventId"`
		}
		if !Decode(c, &in) {
			return
		}
		v, e := s.StudyCoach.Review(c.Request.Context(), resolved(c).Tenant, principal(c), id, in.Rating, in.ClientEventID)
		replyResult(c, 201, v, e)
	})
	protected.POST("/study-coach/flashcards/sessions/complete", func(c *gin.Context) {
		var in studycoach.CompleteInput
		if !Decode(c, &in) {
			return
		}
		v, e := s.StudyCoach.CompleteSession(c.Request.Context(), resolved(c).Tenant, principal(c), in)
		replyResult(c, 201, v, e)
	})
	quizzes := func(history bool) gin.HandlerFunc {
		return func(c *gin.Context) {
			id, ok := studyQueryID(c, "documentId")
			if !ok {
				return
			}
			v, e := s.StudyCoach.Quizzes(c.Request.Context(), resolved(c).Tenant, principal(c), id, history)
			replyResult(c, 200, v, e)
		}
	}
	protected.GET("/study-coach/quizzes", quizzes(false))
	protected.GET("/study-coach/quizzes/history", quizzes(true))

	protected.GET("/study-coach/quizzes/:examId/export", func(c *gin.Context) {
		id, ok := parseID(c, "examId")
		if !ok {
			return
		}
		v, e := s.StudyCoach.Export(c.Request.Context(), resolved(c).Tenant, principal(c), id)
		replyResult(c, 200, v, e)
	})
	protected.POST("/study-coach/quizzes/:examId/start", func(c *gin.Context) {
		id, ok := parseID(c, "examId")
		if !ok {
			return
		}
		var in struct {
			ClientEventID string `json:"clientEventId"`
		}
		if !Decode(c, &in) {
			return
		}
		v, e := s.StudyCoach.Start(c.Request.Context(), resolved(c).Tenant, principal(c), id, in.ClientEventID)
		replyResult(c, 201, v, e)
	})
	attempt := func(result bool) gin.HandlerFunc {
		return func(c *gin.Context) {
			id, ok := parseID(c, "attemptId")
			if !ok {
				return
			}
			v, e := s.StudyCoach.Attempt(c.Request.Context(), resolved(c).Tenant, principal(c), id, result)
			replyResult(c, 200, v, e)
		}
	}
	protected.GET("/study-coach/quizzes/attempts/:attemptId", attempt(false))
	protected.GET("/study-coach/quizzes/attempts/:attemptId/result", attempt(true))

	protected.POST("/study-coach/quizzes/attempts/:attemptId/answers", func(c *gin.Context) {
		id, ok := parseID(c, "attemptId")
		if !ok {
			return
		}
		var in studycoach.AnswerInput
		if !Decode(c, &in) {
			return
		}
		v, e := s.StudyCoach.Answer(c.Request.Context(), resolved(c).Tenant, principal(c), id, in)
		replyResult(c, 201, v, e)
	})
	protected.POST("/study-coach/quizzes/attempts/:attemptId/submit", func(c *gin.Context) {
		id, ok := parseID(c, "attemptId")
		if !ok {
			return
		}
		var in struct {
			ClientEventID string `json:"clientEventId"`
		}
		if !Decode(c, &in) {
			return
		}
		v, e := s.StudyCoach.Submit(c.Request.Context(), resolved(c).Tenant, principal(c), id, in.ClientEventID)
		replyResult(c, 201, v, e)
	})
	protected.GET("/study-coach/mastery", func(c *gin.Context) {
		document, ok := studyQueryID(c, "documentId")
		if !ok {
			return
		}
		topic, ok := studyQueryID(c, "topicId")
		if !ok {
			return
		}
		concept, ok := studyQueryID(c, "conceptId")
		if !ok {
			return
		}
		v, e := s.StudyCoach.Mastery(c.Request.Context(), resolved(c).Tenant, principal(c), studycoach.MasteryFilters{DocumentID: document, TopicID: topic, ConceptID: concept, State: c.Query("state")}, false)
		replyResult(c, 200, v, e)
	})
	protected.GET("/study-coach/mastery/concepts/:conceptId", func(c *gin.Context) {
		id, ok := parseID(c, "conceptId")
		if !ok {
			return
		}
		v, e := s.StudyCoach.Mastery(c.Request.Context(), resolved(c).Tenant, principal(c), studycoach.MasteryFilters{ConceptID: id}, true)
		replyResult(c, 200, v, e)
	})
	protected.GET("/study-coach/insights", func(c *gin.Context) {
		document, ok := studyQueryID(c, "documentId")
		if !ok {
			return
		}
		in := studycoach.InsightInput{Scope: c.Query("scope"), Language: c.Query("language")}
		if document != uuid.Nil {
			in.DocumentID = &document
		}
		v, e := s.StudyCoach.Insights(c.Request.Context(), resolved(c).Tenant, principal(c), in, uuid.Nil, false)
		replyResult(c, 200, v, e)
	})
	protected.GET("/study-coach/insights/:id", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.StudyCoach.Insights(c.Request.Context(), resolved(c).Tenant, principal(c), studycoach.InsightInput{}, id, false)
		replyResult(c, 200, v, e)
	})
	protected.POST("/study-coach/insights/generate", func(c *gin.Context) {
		var in studycoach.InsightInput
		if !Decode(c, &in) {
			return
		}
		v, e := s.StudyCoach.Insights(c.Request.Context(), resolved(c).Tenant, principal(c), in, uuid.Nil, true)
		replyResult(c, 201, v, e)
	})
}
