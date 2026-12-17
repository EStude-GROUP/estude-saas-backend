package httpapi

import (
	"github.com/EStude-IUH/estude-backend/internal/modules/questionbank"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"io"
	"net/http"
	"strconv"
)

func (s *Server) questionBankRoutes(protected *gin.RouterGroup) {
	protected.GET("/question-bank", func(c *gin.Context) {
		f := questionbank.Filters{Search: c.Query("search"), Type: c.Query("type"), Difficulty: c.Query("difficulty")}
		for _, v := range []struct {
			key string
			dst **uuid.UUID
		}{{"subjectId", &f.SubjectID}, {"topicId", &f.TopicID}} {
			if raw := c.Query(v.key); raw != "" {
				id, e := uuid.Parse(raw)
				if e != nil || id == uuid.Nil {
					Fail(c, 400, "Mã phân loại không hợp lệ")
					return
				}
				*v.dst = &id
			}
		}
		for _, v := range []struct {
			key string
			dst *int
		}{{"page", &f.Page}, {"limit", &f.Limit}} {
			if raw := c.Query(v.key); raw != "" {
				n, e := strconv.Atoi(raw)
				if e != nil || n < 1 {
					Fail(c, 400, "Phân trang không hợp lệ")
					return
				}
				*v.dst = n
			}
		}
		out, e := s.QuestionBank.List(c.Request.Context(), resolved(c).Tenant, principal(c), f)
		replyResult(c, 200, out, e)
	})
	protected.GET("/question-bank/folders", func(c *gin.Context) {
		v, e := s.QuestionBank.Folders(c.Request.Context(), resolved(c).Tenant, principal(c))
		replyResult(c, 200, v, e)
	})
	protected.POST("/question-bank/folders", s.questionFolderSave(true))
	protected.PATCH("/question-bank/folders/:id", s.questionFolderSave(false))
	protected.DELETE("/question-bank/folders/:id", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.QuestionBank.DeleteFolder(c.Request.Context(), resolved(c).Tenant, principal(c), id)
		replyResult(c, 200, v, e)
	})
	protected.GET("/question-bank/trash", func(c *gin.Context) {
		v, e := s.QuestionBank.Trash(c.Request.Context(), resolved(c).Tenant, principal(c))
		replyResult(c, 200, v, e)
	})
	protected.POST("/question-bank/trash/folders/:id/restore", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.QuestionBank.RestoreFolder(c.Request.Context(), resolved(c).Tenant, principal(c), id)
		replyResult(c, 200, v, e)
	})
	protected.POST("/question-bank/trash/questions/:id/restore", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.QuestionBank.RestoreQuestion(c.Request.Context(), resolved(c).Tenant, principal(c), id)
		replyResult(c, 200, v, e)
	})
	protected.POST("/question-bank/move-folder", s.questionMove(true))
	protected.POST("/question-bank/move-topic", s.questionMove(false))
	protected.GET("/question-bank/:id", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.QuestionBank.Get(c.Request.Context(), resolved(c).Tenant, principal(c), id)
		replyResult(c, 200, v, e)
	})
	protected.POST("/question-bank", s.questionSave(true))
	protected.PATCH("/question-bank/:id", s.questionSave(false))
	protected.DELETE("/question-bank/:id", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		e := s.QuestionBank.Delete(c.Request.Context(), resolved(c).Tenant, principal(c), id)
		replyResult(c, 200, gin.H{}, e)
	})
	protected.POST("/question-bank/:id/image", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		// Authorize before parsing an expensive image, then recheck around storage IO.
		if e := s.QuestionBank.AuthorizeImageUpload(c.Request.Context(), resolved(c).Tenant, principal(c), id); e != nil {
			HandleError(c, e)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, (5<<20)+(64<<10))
		if e := c.Request.ParseMultipartForm(1 << 20); e != nil {
			Fail(c, 400, "Chọn một ảnh PNG tối đa 5 MB")
			return
		}
		defer c.Request.MultipartForm.RemoveAll()
		if len(c.Request.MultipartForm.File) != 1 || len(c.Request.MultipartForm.File["file"]) != 1 || len(c.Request.MultipartForm.Value) > 1 || len(c.Request.MultipartForm.Value) == 1 && len(c.Request.MultipartForm.Value["layout"]) != 1 {
			Fail(c, 400, "Chỉ chấp nhận một file ảnh")
			return
		}
		file, header, e := c.Request.FormFile("file")
		if e != nil {
			Fail(c, 400, "Thiếu file ảnh")
			return
		}
		defer file.Close()
		if header.Header.Get("Content-Type") != "image/png" || header.Size > 5<<20 {
			Fail(c, 400, "Ảnh phải là PNG tối đa 5 MB")
			return
		}
		data, e := io.ReadAll(io.LimitReader(file, (5<<20)+1))
		if e != nil {
			Fail(c, 400, "Không thể đọc ảnh")
			return
		}
		v, e := s.QuestionBank.UploadImage(c.Request.Context(), resolved(c).Tenant, principal(c), id, data, c.PostForm("layout"))
		replyResult(c, 201, v, e)
	})
	protected.GET("/question-bank/:id/image", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		v, e := s.QuestionBank.Image(c.Request.Context(), resolved(c).Tenant, principal(c), id)
		replyResult(c, 200, v, e)
	})
	protected.DELETE("/question-bank/:id/image", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		e := s.QuestionBank.RemoveImage(c.Request.Context(), resolved(c).Tenant, principal(c), id)
		replyResult(c, 200, gin.H{}, e)
	})
}
func (s *Server) questionSave(create bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := uuid.Nil
		if !create {
			var ok bool
			id, ok = parseID(c, "id")
			if !ok {
				return
			}
		}
		var in questionbank.Input
		if !Decode(c, &in) {
			return
		}
		v, e := s.QuestionBank.Save(c.Request.Context(), resolved(c).Tenant, principal(c), id, in)
		status := 200
		if create {
			status = 201
		}
		replyResult(c, status, v, e)
	}
}
func (s *Server) questionFolderSave(create bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := uuid.Nil
		if !create {
			var ok bool
			id, ok = parseID(c, "id")
			if !ok {
				return
			}
		}
		var in questionbank.FolderInput
		if create {
			if !Decode(c, &in) {
				return
			}
		} else {
			var rename struct {
				Name string `json:"name"`
			}
			if !Decode(c, &rename) {
				return
			}
			in.Name = rename.Name
		}
		v, e := s.QuestionBank.SaveFolder(c.Request.Context(), resolved(c).Tenant, principal(c), id, in)
		status := 200
		if create {
			status = 201
		}
		replyResult(c, status, v, e)
	}
}
func (s *Server) questionMove(toFolder bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in questionbank.MoveInput
		fields := "questionIds subjectId topicId newTopicName"
		if toFolder {
			fields = "questionIds folderId"
		}
		if !assignmentDecode(c, &in, fields) {
			return
		}
		v, e := s.QuestionBank.Move(c.Request.Context(), resolved(c).Tenant, principal(c), in, toFolder)
		replyResult(c, 201, v, e)
	}
}
