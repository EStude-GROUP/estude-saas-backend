package httpapi

import (
	"github.com/EStude-IUH/estude-backend/internal/modules/exams"
	"github.com/EStude-IUH/estude-backend/internal/modules/learning"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func (s *Server) learningRoutes(protected *gin.RouterGroup) {
	protected.GET("/exam-attempts/:id/study-analysis", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.Learning.Analyze(c.Request.Context(), resolved(c).Tenant, principal(c), uuid.Nil, principal(c).User.ID, id, false, false)
		replyResult(c, 200, v, e)
	})
	protected.POST("/exam-attempts/:id/study-analysis", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.Learning.Analyze(c.Request.Context(), resolved(c).Tenant, principal(c), uuid.Nil, principal(c).User.ID, id, true, false)
		replyResult(c, 201, v, e)
	})
	protected.POST("/exam-attempts/:id/study-analysis/feedback", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		var in learning.FeedbackInput
		if !Decode(c, &in) {
			return
		}
		v, e := s.Learning.Feedback(c.Request.Context(), resolved(c).Tenant, principal(c), uuid.Nil, principal(c).User.ID, id, in)
		replyResult(c, 201, v, e)
	})
	protected.GET("/exams/:id/students/:studentId/attempts/:attemptId/study-analysis", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		studentId, ok := parseID(c, "studentId")
		if !ok {
			return
		}
		attemptId, ok := parseID(c, "attemptId")
		if !ok {
			return
		}
		v, e := s.Learning.Analyze(c.Request.Context(), resolved(c).Tenant, principal(c), id, studentId, attemptId, false, false)
		replyResult(c, 200, v, e)
	})
	protected.POST("/exams/:id/students/:studentId/attempts/:attemptId/study-analysis", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		studentId, ok := parseID(c, "studentId")
		if !ok {
			return
		}
		attemptId, ok := parseID(c, "attemptId")
		if !ok {
			return
		}
		v, e := s.Learning.Analyze(c.Request.Context(), resolved(c).Tenant, principal(c), id, studentId, attemptId, true, c.Query("refresh") == "true")
		replyResult(c, 201, v, e)
	})
	protected.POST("/exams/:id/students/:studentId/attempts/:attemptId/study-analysis/feedback", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		studentId, ok := parseID(c, "studentId")
		if !ok {
			return
		}
		attemptId, ok := parseID(c, "attemptId")
		if !ok {
			return
		}
		var in learning.FeedbackInput
		if !Decode(c, &in) {
			return
		}
		v, e := s.Learning.Feedback(c.Request.Context(), resolved(c).Tenant, principal(c), id, studentId, attemptId, in)
		replyResult(c, 201, v, e)
	})
	protected.POST("/exam-attempts/:id/study-analysis/retry", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.Learning.Analyze(c.Request.Context(), resolved(c).Tenant, principal(c), uuid.Nil, principal(c).User.ID, id, true, true)
		replyResult(c, 201, v, e)
	})
	protected.PATCH("/exams/:id/students/:studentId/attempts/:attemptId/study-analysis/review", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		studentId, ok := parseID(c, "studentId")
		if !ok {
			return
		}
		attemptId, ok := parseID(c, "attemptId")
		if !ok {
			return
		}
		var in learning.ReviewInput
		if !Decode(c, &in) {
			return
		}
		v, e := s.Learning.Review(c.Request.Context(), resolved(c).Tenant, principal(c), id, studentId, attemptId, in)
		replyResult(c, 200, v, e)
	})
	protected.GET("/exams/:id/students/:studentId/evidence", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		studentId, ok := parseID(c, "studentId")
		if !ok {
			return
		}
		v, e := s.Learning.Evidence(c.Request.Context(), resolved(c).Tenant, principal(c), id, studentId)
		replyResult(c, 200, v, e)
	})
	protected.POST("/exams/:id/students/:studentId/baseline", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		studentId, ok := parseID(c, "studentId")
		if !ok {
			return
		}
		var in learning.BaselineInput
		if !Decode(c, &in) {
			return
		}
		v, e := s.Learning.SelectBaseline(c.Request.Context(), resolved(c).Tenant, principal(c), id, studentId, in)
		replyResult(c, 201, v, e)
	})
	protected.GET("/exam-attempts/:id/study-activity", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.Learning.Activity(c.Request.Context(), resolved(c).Tenant, principal(c), uuid.Nil, principal(c).User.ID, id, false)
		replyResult(c, 200, v, e)
	})
	protected.GET("/exams/:id/students/:studentId/attempts/:attemptId/study-activity", func(c *gin.Context) {
		examId, ok := parseID(c, "id")
		if !ok {
			return
		}
		studentId, ok := parseID(c, "studentId")
		if !ok {
			return
		}
		attemptId, ok := parseID(c, "attemptId")
		if !ok {
			return
		}
		v, e := s.Learning.Activity(c.Request.Context(), resolved(c).Tenant, principal(c), examId, studentId, attemptId, false)
		replyResult(c, 200, v, e)
	})
	protected.POST("/exams/:id/students/:studentId/attempts/:attemptId/study-activity/review", func(c *gin.Context) {
		examId, ok := parseID(c, "id")
		if !ok {
			return
		}
		studentId, ok := parseID(c, "studentId")
		if !ok {
			return
		}
		attemptId, ok := parseID(c, "attemptId")
		if !ok {
			return
		}
		v, e := s.Learning.Activity(c.Request.Context(), resolved(c).Tenant, principal(c), examId, studentId, attemptId, true)
		replyResult(c, 201, v, e)
	})
	protected.POST("/exam-attempts/:id/study-activity/materials/:materialId/open", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		materialId, ok := parseID(c, "materialId")
		if !ok {
			return
		}
		v, e := s.Learning.MaterialActivity(c.Request.Context(), resolved(c).Tenant, principal(c), id, materialId, "open", true)
		replyResult(c, 201, v, e)
	})
	protected.POST("/exam-attempts/:id/study-activity/views/:viewId/ping", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		viewId, ok := parseID(c, "viewId")
		if !ok {
			return
		}
		var in struct {
			Visible *bool `json:"visible"`
		}
		if !Decode(c, &in) {
			return
		}
		visible := true
		if in.Visible != nil {
			visible = *in.Visible
		}
		v, e := s.Learning.MaterialActivity(c.Request.Context(), resolved(c).Tenant, principal(c), id, viewId, "ping", visible)
		replyResult(c, 201, v, e)
	})
	protected.POST("/exam-attempts/:id/study-activity/views/:viewId/close", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		viewId, ok := parseID(c, "viewId")
		if !ok {
			return
		}
		var in struct {
			Visible *bool `json:"visible"`
		}
		if !Decode(c, &in) {
			return
		}
		visible := true
		if in.Visible != nil {
			visible = *in.Visible
		}
		v, e := s.Learning.MaterialActivity(c.Request.Context(), resolved(c).Tenant, principal(c), id, viewId, "close", visible)
		replyResult(c, 201, v, e)
	})
	protected.GET("/study-practice-sets/:id", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.Learning.Practice(c.Request.Context(), resolved(c).Tenant, principal(c), id, uuid.Nil)
		replyResult(c, 200, v, e)
	})
	protected.GET("/study-practice-sets/:id/attempts/:attemptId", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		attemptId, ok := parseID(c, "attemptId")
		if !ok {
			return
		}
		v, e := s.Learning.Practice(c.Request.Context(), resolved(c).Tenant, principal(c), id, attemptId)
		replyResult(c, 200, v, e)
	})
	protected.GET("/study-practice-attempts/:attemptId", func(c *gin.Context) {
		attemptId, ok := parseID(c, "attemptId")
		if !ok {
			return
		}
		v, e := s.Learning.PracticeByID(c.Request.Context(), resolved(c).Tenant, principal(c), attemptId)
		replyResult(c, 200, v, e)
	})
	protected.POST("/study-practice-sets/:id/start", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		var in struct {
			AttemptID uuid.UUID `json:"attemptId"`
			Mode      string    `json:"mode"`
		}
		if !Decode(c, &in) {
			return
		}
		v, e := s.Learning.MutatePractice(c.Request.Context(), resolved(c).Tenant, principal(c), id, uuid.Nil, "start", learning.PracticeInput{AttemptID: in.AttemptID, Mode: in.Mode})
		replyResult(c, 201, v, e)
	})
	protected.POST("/study-practice-sets/:id/retry", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		var in struct {
			AttemptID    uuid.UUID `json:"attemptId"`
			PracticeType string    `json:"practiceType"`
		}
		if !Decode(c, &in) {
			return
		}
		v, e := s.Learning.MutatePractice(c.Request.Context(), resolved(c).Tenant, principal(c), id, uuid.Nil, "retry", learning.PracticeInput{AttemptID: in.AttemptID, PracticeType: in.PracticeType})
		replyResult(c, 201, v, e)
	})
	protected.POST("/study-practice-sets/:id/submit", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		var in struct {
			AttemptID uuid.UUID `json:"attemptId"`
			Answers   []struct {
				QuestionID        uuid.UUID `json:"questionId"`
				SelectedOptionIDs []string  `json:"selectedOptionIds"`
				FalseOptionIDs    []string  `json:"falseOptionIds"`
				EssayText         string    `json:"essayText"`
			} `json:"answers"`
		}
		if !Decode(c, &in) {
			return
		}
		answers := []exams.Answer{}
		for _, v := range in.Answers {
			answers = append(answers, exams.Answer{QuestionID: v.QuestionID, SelectedOptionIDs: v.SelectedOptionIDs, FalseOptionIDs: v.FalseOptionIDs, EssayText: v.EssayText})
		}
		v, e := s.Learning.MutatePractice(c.Request.Context(), resolved(c).Tenant, principal(c), id, uuid.Nil, "submit", learning.PracticeInput{AttemptID: in.AttemptID, Answers: answers})
		replyResult(c, 201, v, e)
	})
	protected.POST("/study-practice-sets/:id/questions/:questionId/hint", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		questionId, ok := parseID(c, "questionId")
		if !ok {
			return
		}
		var in struct {
			AttemptID uuid.UUID `json:"attemptId"`
		}
		if !Decode(c, &in) {
			return
		}
		v, e := s.Learning.MutatePractice(c.Request.Context(), resolved(c).Tenant, principal(c), id, questionId, "hint", learning.PracticeInput{AttemptID: in.AttemptID})
		replyResult(c, 201, v, e)
	})
	protected.GET("/exams/:id/students/:studentId/attempts/:attemptId/study-practice-attempts/:practiceAttemptId", func(c *gin.Context) {
		examId, ok := parseID(c, "id")
		if !ok {
			return
		}
		studentId, ok := parseID(c, "studentId")
		if !ok {
			return
		}
		attemptId, ok := parseID(c, "attemptId")
		if !ok {
			return
		}
		practiceAttemptId, ok := parseID(c, "practiceAttemptId")
		if !ok {
			return
		}
		v, e := s.Learning.TeacherPractice(c.Request.Context(), resolved(c).Tenant, principal(c), examId, studentId, attemptId, practiceAttemptId)
		replyResult(c, 200, v, e)
	})
	protected.GET("/learning-plans/teacher/exams/:examId/objectives", func(c *gin.Context) {
		examId, ok := parseID(c, "examId")
		if !ok {
			return
		}
		v, e := s.Learning.Objectives(c.Request.Context(), resolved(c).Tenant, principal(c), examId)
		replyResult(c, 200, v, e)
	})
	protected.POST("/learning-plans/teacher/exams/:examId", func(c *gin.Context) {
		examId, ok := parseID(c, "examId")
		if !ok {
			return
		}
		var in learning.PlanDraft
		if !Decode(c, &in) {
			return
		}
		v, e := s.Learning.CreatePlans(c.Request.Context(), resolved(c).Tenant, principal(c), examId, in)
		replyResult(c, 201, v, e)
	})
	protected.POST("/learning-plans/teacher/exams/:examId/suggestions", func(c *gin.Context) {
		examId, ok := parseID(c, "examId")
		if !ok {
			return
		}
		var in struct {
			StudentID   uuid.UUID `json:"studentId"`
			ObjectiveID uuid.UUID `json:"objectiveId"`
		}
		if !Decode(c, &in) {
			return
		}
		v, e := s.Learning.SuggestPlan(c.Request.Context(), resolved(c).Tenant, principal(c), examId, in.StudentID, in.ObjectiveID)
		replyResult(c, 201, v, e)
	})
	protected.GET("/learning-plans/teacher/exams/:examId", func(c *gin.Context) {
		examId, ok := parseID(c, "examId")
		if !ok {
			return
		}
		v, e := s.Learning.Plans(c.Request.Context(), resolved(c).Tenant, principal(c), examId, uuid.Nil, uuid.Nil)
		replyResult(c, 200, v, e)
	})
	protected.GET("/learning-plans/teacher/scopes/:classId/:subjectId", func(c *gin.Context) {
		classId, ok := parseID(c, "classId")
		if !ok {
			return
		}
		subjectId, ok := parseID(c, "subjectId")
		if !ok {
			return
		}
		v, e := s.Learning.Plans(c.Request.Context(), resolved(c).Tenant, principal(c), uuid.Nil, classId, subjectId)
		replyResult(c, 200, v, e)
	})
	protected.GET("/learning-plans/me", func(c *gin.Context) {
		v, e := s.Learning.Plans(c.Request.Context(), resolved(c).Tenant, principal(c), uuid.Nil, uuid.Nil, uuid.Nil)
		replyResult(c, 200, v, e)
	})
	protected.GET("/learning-plans/teacher/:planId", func(c *gin.Context) {
		planId, ok := parseID(c, "planId")
		if !ok {
			return
		}
		v, e := s.Learning.Plan(c.Request.Context(), resolved(c).Tenant, principal(c), planId)
		replyResult(c, 200, v, e)
	})
	protected.GET("/learning-plans/teacher/:planId/improvement", func(c *gin.Context) {
		planId, ok := parseID(c, "planId")
		if !ok {
			return
		}
		v, e := s.Learning.Improvement(c.Request.Context(), resolved(c).Tenant, principal(c), planId)
		replyResult(c, 200, v, e)
	})
	protected.GET("/learning-plans/:planId", func(c *gin.Context) {
		planId, ok := parseID(c, "planId")
		if !ok {
			return
		}
		v, e := s.Learning.Plan(c.Request.Context(), resolved(c).Tenant, principal(c), planId)
		replyResult(c, 200, v, e)
	})
	protected.GET("/learning-plans/:planId/improvement", func(c *gin.Context) {
		planId, ok := parseID(c, "planId")
		if !ok {
			return
		}
		v, e := s.Learning.Improvement(c.Request.Context(), resolved(c).Tenant, principal(c), planId)
		replyResult(c, 200, v, e)
	})
	protected.GET("/learning-plans/teacher/:planId/practice-preview", func(c *gin.Context) {
		planId, ok := parseID(c, "planId")
		if !ok {
			return
		}
		v, e := s.Learning.PracticePreview(c.Request.Context(), resolved(c).Tenant, principal(c), planId)
		replyResult(c, 200, v, e)
	})
	protected.POST("/learning-plans/teacher/:planId/publish", func(c *gin.Context) {
		planId, ok := parseID(c, "planId")
		if !ok {
			return
		}
		var in struct {
			ExpectedVersion int64 `json:"expectedVersion"`
		}
		if !Decode(c, &in) {
			return
		}
		v, e := s.Learning.PublishPlan(c.Request.Context(), resolved(c).Tenant, principal(c), planId, in.ExpectedVersion)
		replyResult(c, 201, v, e)
	})
	protected.PATCH("/learning-plans/teacher/:planId", func(c *gin.Context) {
		planId, ok := parseID(c, "planId")
		if !ok {
			return
		}
		var in learning.PlanEdit
		if !Decode(c, &in) {
			return
		}
		v, e := s.Learning.EditPlan(c.Request.Context(), resolved(c).Tenant, principal(c), planId, in, false)
		replyResult(c, 200, v, e)
	})
	protected.POST("/learning-plans/teacher/:planId/cancel", func(c *gin.Context) {
		planId, ok := parseID(c, "planId")
		if !ok {
			return
		}
		var in struct {
			ExpectedVersion int64  `json:"expectedVersion"`
			Reason          string `json:"reason"`
		}
		if !Decode(c, &in) {
			return
		}
		v, e := s.Learning.EditPlan(c.Request.Context(), resolved(c).Tenant, principal(c), planId, learning.PlanEdit{ExpectedVersion: in.ExpectedVersion, Reason: in.Reason}, true)
		replyResult(c, 201, v, e)
	})
	protected.PATCH("/learning-plans/teacher/tasks/:taskId", func(c *gin.Context) {
		taskId, ok := parseID(c, "taskId")
		if !ok {
			return
		}
		var in learning.TaskEdit
		if !Decode(c, &in) {
			return
		}
		v, e := s.Learning.EditTask(c.Request.Context(), resolved(c).Tenant, principal(c), taskId, in)
		replyResult(c, 200, v, e)
	})
	protected.POST("/learning-plans/:planId/tasks/:taskId/start", func(c *gin.Context) {
		planId, ok := parseID(c, "planId")
		if !ok {
			return
		}
		taskId, ok := parseID(c, "taskId")
		if !ok {
			return
		}
		v, e := s.Learning.TaskAction(c.Request.Context(), resolved(c).Tenant, principal(c), planId, taskId, false)
		replyResult(c, 201, v, e)
	})
	protected.POST("/learning-plans/:planId/tasks/:taskId/complete", func(c *gin.Context) {
		planId, ok := parseID(c, "planId")
		if !ok {
			return
		}
		taskId, ok := parseID(c, "taskId")
		if !ok {
			return
		}
		v, e := s.Learning.TaskAction(c.Request.Context(), resolved(c).Tenant, principal(c), planId, taskId, true)
		replyResult(c, 201, v, e)
	})
	protected.POST("/learning-plans/:planId/tasks/:taskId/difficulty", func(c *gin.Context) {
		planId, ok := parseID(c, "planId")
		if !ok {
			return
		}
		taskId, ok := parseID(c, "taskId")
		if !ok {
			return
		}
		var in struct {
			Note string `json:"note"`
		}
		if !Decode(c, &in) {
			return
		}
		v, e := s.Learning.Difficulty(c.Request.Context(), resolved(c).Tenant, principal(c), planId, taskId, in.Note)
		replyResult(c, 201, v, e)
	})
	protected.GET("/learning-plans/teacher/cohorts/:cohortId/progress", func(c *gin.Context) {
		cohortId, ok := parseID(c, "cohortId")
		if !ok {
			return
		}
		v, e := s.Learning.Cohort(c.Request.Context(), resolved(c).Tenant, principal(c), cohortId)
		replyResult(c, 200, v, e)
	})
	protected.POST("/learning-plans/teacher/cohorts/:cohortId/publish", func(c *gin.Context) {
		cohortId, ok := parseID(c, "cohortId")
		if !ok {
			return
		}
		v, e := s.Learning.PublishCohort(c.Request.Context(), resolved(c).Tenant, principal(c), cohortId)
		replyResult(c, 201, v, e)
	})
	protected.GET("/learning-plans/:planId/support-requests", func(c *gin.Context) {
		planId, ok := parseID(c, "planId")
		if !ok {
			return
		}
		v, e := s.Learning.SupportList(c.Request.Context(), resolved(c).Tenant, principal(c), planId, "", false)
		replyResult(c, 200, v, e)
	})
	protected.POST("/learning-plans/:planId/support-requests/:requestId/read", func(c *gin.Context) {
		planId, ok := parseID(c, "planId")
		if !ok {
			return
		}
		requestId, ok := parseID(c, "requestId")
		if !ok {
			return
		}
		v, e := s.Learning.SupportAction(c.Request.Context(), resolved(c).Tenant, principal(c), planId, requestId, "read", "")
		replyResult(c, 201, v, e)
	})
	protected.GET("/learning-plans/teacher/support-requests/unread-count", func(c *gin.Context) {
		v, e := s.Learning.SupportList(c.Request.Context(), resolved(c).Tenant, principal(c), uuid.Nil, "", true)
		replyResult(c, 200, v, e)
	})
	protected.GET("/learning-plans/teacher/support-requests", func(c *gin.Context) {
		v, e := s.Learning.SupportList(c.Request.Context(), resolved(c).Tenant, principal(c), uuid.Nil, c.Query("status"), false)
		replyResult(c, 200, v, e)
	})
	protected.GET("/learning-plans/teacher/support-requests/:requestId", func(c *gin.Context) {
		requestId, ok := parseID(c, "requestId")
		if !ok {
			return
		}
		v, e := s.Learning.SupportAction(c.Request.Context(), resolved(c).Tenant, principal(c), uuid.Nil, requestId, "get", "")
		replyResult(c, 200, v, e)
	})
	protected.PATCH("/learning-plans/teacher/support-requests/:requestId/status", func(c *gin.Context) {
		requestId, ok := parseID(c, "requestId")
		if !ok {
			return
		}
		var in struct {
			Status string `json:"status"`
		}
		if !Decode(c, &in) {
			return
		}
		v, e := s.Learning.SupportAction(c.Request.Context(), resolved(c).Tenant, principal(c), uuid.Nil, requestId, "status", in.Status)
		replyResult(c, 200, v, e)
	})
	protected.POST("/learning-plans/teacher/support-requests/:requestId/replies", func(c *gin.Context) {
		requestId, ok := parseID(c, "requestId")
		if !ok {
			return
		}
		var in struct {
			Content string `json:"content"`
		}
		if !Decode(c, &in) {
			return
		}
		v, e := s.Learning.SupportAction(c.Request.Context(), resolved(c).Tenant, principal(c), uuid.Nil, requestId, "reply", in.Content)
		replyResult(c, 201, v, e)
	})
	protected.POST("/learning-plans/teacher/:planId/reassessments/:phase", func(c *gin.Context) {
		planId, ok := parseID(c, "planId")
		if !ok {
			return
		}
		var in learning.AssignReassessment
		if !Decode(c, &in) {
			return
		}
		v, e := s.Learning.AssignReassessment(c.Request.Context(), resolved(c).Tenant, principal(c), planId, c.Param("phase"), in)
		replyResult(c, 201, v, e)
	})
	protected.POST("/learning-plans/teacher/:planId/reassessments/:phase/review", func(c *gin.Context) {
		planId, ok := parseID(c, "planId")
		if !ok {
			return
		}
		var in learning.ReviewReassessment
		if !Decode(c, &in) {
			return
		}
		v, e := s.Learning.ReviewReassessment(c.Request.Context(), resolved(c).Tenant, principal(c), planId, c.Param("phase"), in)
		replyResult(c, 201, v, e)
	})
	protected.POST("/exams/:id/students/:studentId/attempts/:attemptId/study-analysis/topic-suggestions", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		studentId, ok := parseID(c, "studentId")
		if !ok {
			return
		}
		attemptId, ok := parseID(c, "attemptId")
		if !ok {
			return
		}
		v, e := s.Learning.SuggestTopics(c.Request.Context(), resolved(c).Tenant, principal(c), id, studentId, attemptId)
		replyResult(c, 201, v, e)
	})
	protected.POST("/study-material-plans/teacher/exams/:examId/prepare", func(c *gin.Context) {
		examId, ok := parseID(c, "examId")
		if !ok {
			return
		}
		var in struct {
			StudentID  uuid.UUID `json:"studentId"`
			MaterialID uuid.UUID `json:"materialId"`
		}
		if !Decode(c, &in) {
			return
		}
		v, e := s.Learning.PrepareMaterial(c.Request.Context(), resolved(c).Tenant, principal(c), examId, in.StudentID, in.MaterialID)
		replyResult(c, 201, v, e)
	})
	protected.POST("/learning-plans/teacher/:planId/upgrade-material", func(c *gin.Context) {
		planId, ok := parseID(c, "planId")
		if !ok {
			return
		}
		v, e := s.Learning.UpgradeMaterial(c.Request.Context(), resolved(c).Tenant, principal(c), planId)
		replyResult(c, 201, v, e)
	})
	protected.GET("/exams/:id/subject-support", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		dateRange, e := learning.ParseRange(c.Query("from"), c.Query("to"))
		if e != nil {
			HandleError(c, e)
			return
		}
		v, e := s.Learning.SubjectSupport(c.Request.Context(), resolved(c).Tenant, principal(c), id, c.Query("fresh") == "true", dateRange)
		replyResult(c, 200, v, e)
	})
	protected.GET("/exams/support/overview", func(c *gin.Context) {
		dateRange, e := learning.ParseRange(c.Query("from"), c.Query("to"))
		if e != nil {
			HandleError(c, e)
			return
		}
		v, e := s.Learning.SupportOverview(c.Request.Context(), resolved(c).Tenant, principal(c), dateRange)
		replyResult(c, 200, v, e)
	})
	protected.POST("/exams/:id/subject-support/alerts", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		var in learning.SupportAlert
		if !Decode(c, &in) {
			return
		}
		v, e := s.Learning.SupportAlert(c.Request.Context(), resolved(c).Tenant, principal(c), id, in)
		replyResult(c, 201, v, e)
	})
	protected.PATCH("/exams/:id/students/:studentId/review", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		studentId, ok := parseID(c, "studentId")
		if !ok {
			return
		}
		var in struct {
			Comment string `json:"comment"`
			Status  string `json:"status"`
		}
		if !Decode(c, &in) {
			return
		}
		v, e := s.Learning.StudentReview(c.Request.Context(), resolved(c).Tenant, principal(c), id, studentId, in.Comment, in.Status)
		replyResult(c, 200, v, e)
	})
	protected.POST("/exams/:id/class-report/actions", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		var in learning.InsightAction
		if !Decode(c, &in) {
			return
		}
		v, e := s.Learning.InsightAction(c.Request.Context(), resolved(c).Tenant, principal(c), id, in)
		replyResult(c, 201, v, e)
	})
	protected.GET("/learning-plans/teacher/report", func(c *gin.Context) {
		classID, ok := studyQueryID(c, "classId")
		if !ok {
			return
		}
		subjectID, ok := studyQueryID(c, "subjectId")
		if !ok {
			return
		}
		objectiveID, ok := studyQueryID(c, "objectiveId")
		if !ok {
			return
		}
		cohortID, ok := studyQueryID(c, "cohortId")
		if !ok {
			return
		}
		dateRange, e := learning.ParseRange(c.Query("from"), c.Query("to"))
		if e != nil {
			HandleError(c, e)
			return
		}
		v, e := s.Learning.ImprovementReport(c.Request.Context(), resolved(c).Tenant, principal(c), learning.ImprovementFilter{ClassID: classID, SubjectID: subjectID, ObjectiveID: objectiveID, CohortID: cohortID, Range: dateRange})
		replyResult(c, 200, v, e)
	})
}
