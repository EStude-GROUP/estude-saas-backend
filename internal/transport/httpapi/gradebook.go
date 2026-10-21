package httpapi

import (
	"github.com/EStude-IUH/estude-backend/internal/modules/gradebook"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"io"
	"net/http"
	"strconv"
)

func (s *Server) gradebookRoutes(protected *gin.RouterGroup) {
	protected.GET("/gradebooks", func(c *gin.Context) {
		var in gradebook.Scope
		var ok bool
		if in.ClassID, ok = queryUUID(c, "classId", true); !ok {
			return
		}
		if in.SubjectID, ok = queryUUID(c, "subjectId", true); !ok {
			return
		}
		if in.TermID, ok = queryUUID(c, "termId", true); !ok {
			return
		}
		v, e := s.Gradebook.Get(c.Request.Context(), resolved(c).Tenant, principal(c), in)
		replyResult(c, 200, v, e)
	})
	protected.POST("/gradebooks/configure", func(c *gin.Context) {
		var in gradebook.ConfigureInput
		if !Decode(c, &in) {
			return
		}
		v, e := s.Gradebook.Configure(c.Request.Context(), resolved(c).Tenant, principal(c), in)
		replyResult(c, 201, v, e)
	})
	protected.POST("/gradebooks/:id/items/manual", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		var in gradebook.ManualInput
		if !Decode(c, &in) {
			return
		}
		v, e := s.Gradebook.CreateManual(c.Request.Context(), resolved(c).Tenant, principal(c), id, in)
		replyResult(c, 201, v, e)
	})
	protected.POST("/gradebooks/:id/items/:itemId/grades", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		item, ok := parseID(c, "itemId")
		if !ok {
			return
		}
		var in gradebook.ManualGradeInput
		if !Decode(c, &in) {
			return
		}
		v, e := s.Gradebook.SaveManual(c.Request.Context(), resolved(c).Tenant, principal(c), id, item, in)
		replyResult(c, 201, v, e)
	})
	protected.POST("/gradebooks/:id/items/:itemId/slot", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		item, ok := parseID(c, "itemId")
		if !ok {
			return
		}
		var in gradebook.SlotInput
		if !Decode(c, &in) {
			return
		}
		v, e := s.Gradebook.Map(c.Request.Context(), resolved(c).Tenant, principal(c), id, item, in)
		replyResult(c, 201, v, e)
	})
	protected.POST("/gradebooks/:id/items/:itemId/purpose-review", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		item, ok := parseID(c, "itemId")
		if !ok {
			return
		}
		var in gradebook.PurposeInput
		if !Decode(c, &in) {
			return
		}
		v, e := s.Gradebook.Review(c.Request.Context(), resolved(c).Tenant, principal(c), id, item, in)
		replyResult(c, 201, v, e)
	})
	protected.POST("/gradebooks/:id/records", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		var in gradebook.RecordInput
		if !Decode(c, &in) {
			return
		}
		v, e := s.Gradebook.SaveRecords(c.Request.Context(), resolved(c).Tenant, principal(c), id, gradebook.RecordsInput{Publish: in.Publish, Revision: in.Revision, Records: []gradebook.RowInput{in.RowInput}}, true)
		replyResult(c, 201, v, e)
	})
	protected.POST("/gradebooks/:id/records/bulk", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		var in gradebook.RecordsInput
		if !Decode(c, &in) {
			return
		}
		v, e := s.Gradebook.SaveRecords(c.Request.Context(), resolved(c).Tenant, principal(c), id, in, false)
		replyResult(c, 201, v, e)
	})

	protected.POST("/gradebooks/:id/records/publish", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		var in gradebook.PublishRecordsInput
		if !Decode(c, &in) {
			return
		}
		v, e := s.Gradebook.PublishRecords(c.Request.Context(), resolved(c).Tenant, principal(c), id, in)
		replyResult(c, 200, v, e)
	})
	protected.POST("/gradebooks/:id/adopt-self-study", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		var in gradebook.AdoptInput
		if !Decode(c, &in) {
			return
		}
		v, e := s.Gradebook.Adopt(c.Request.Context(), resolved(c).Tenant, principal(c), id, in)
		replyResult(c, 200, v, e)
	})
	protected.GET("/gradebooks/:id/import-template", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		data, e := s.Gradebook.Template(c.Request.Context(), resolved(c).Tenant, principal(c), id)
		if e != nil {
			HandleError(c, e)
			return
		}
		c.Header("Content-Disposition", `attachment; filename="mau-nhap-diem.xlsx"`)
		c.Data(200, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", data)
	})
	protected.POST("/gradebooks/:id/import-preview", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 6<<20)
		file, e := c.FormFile("file")
		if e != nil || file.Size > 5<<20 {
			Fail(c, 400, "Tệp không hợp lệ hoặc quá 5 MiB")
			return
		}
		defer c.Request.MultipartForm.RemoveAll()
		f, e := file.Open()
		if e != nil {
			Fail(c, 400, "Không đọc được tệp")
			return
		}
		defer f.Close()
		data, e := io.ReadAll(io.LimitReader(f, (5<<20)+1))
		if e != nil {
			Fail(c, 400, "Không đọc được tệp")
			return
		}
		v, e := s.Gradebook.Preview(c.Request.Context(), resolved(c).Tenant, principal(c), id, file.Filename, data)
		replyResult(c, 201, v, e)
	})
	protected.GET("/gradebooks/students/:id", s.gradeReport(false))
	protected.GET("/gradebooks/students/:id/internal-results", s.gradeReport(true))
}
func queryUUID(c *gin.Context, key string, required bool) (uuid.UUID, bool) {
	v := c.Query(key)
	if v == "" && !required {
		return uuid.Nil, true
	}
	id, e := uuid.Parse(v)
	if e != nil || id == uuid.Nil {
		Fail(c, 400, "UUID không hợp lệ: "+key)
		return uuid.Nil, false
	}
	return id, true
}
func (s *Server) gradeReport(internal bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := principal(c).User.ID
		if c.Param("id") != "me" {
			var ok bool
			id, ok = parseID(c, "id")
			if !ok {
				return
			}
		}
		var q gradebook.ReportQuery
		var ok bool
		for key, target := range map[string]*uuid.UUID{"academicYearId": &q.AcademicYearID, "classId": &q.ClassID, "subjectId": &q.SubjectID, "termId": &q.TermID} {
			*target, ok = queryUUID(c, key, false)
			if !ok {
				return
			}
		}
		if v := c.Query("page"); v != "" {
			q.Page, _ = strconv.Atoi(v)
			if q.Page < 1 {
				Fail(c, 400, "Trang không hợp lệ")
				return
			}
		}
		if v := c.Query("pageSize"); v != "" {
			q.PageSize, _ = strconv.Atoi(v)
			if q.PageSize < 1 || q.PageSize > 100 {
				Fail(c, 400, "Cỡ trang không hợp lệ")
				return
			}
		}
		v, e := s.Gradebook.StudentReport(c.Request.Context(), resolved(c).Tenant, principal(c), id, q, internal)
		replyResult(c, 200, v, e)
	}
}
