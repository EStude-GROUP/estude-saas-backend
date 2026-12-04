package httpapi

import (
	"strconv"
	"strings"

	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// optionalUUID reads a query value; an unreadable one is refused.
func optionalUUID(c *gin.Context, key string) (*uuid.UUID, bool) {
	raw := c.Query(key)
	if raw == "" {
		return nil, true
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		Fail(c, 400, "Bộ lọc không hợp lệ")
		return nil, false
	}
	return &id, true
}

func workbookUpload(c *gin.Context) ([]byte, bool) {
	data, ok := uploadFile(c, 10<<20)
	if !ok {
		return nil, false
	}
	headers := c.Request.MultipartForm.File["file"]
	if len(headers) != 1 || !strings.HasSuffix(strings.ToLower(headers[0].Filename), ".xlsx") {
		Fail(c, 400, "Chỉ hỗ trợ tệp Excel định dạng .xlsx")
		return nil, false
	}
	return data, true
}

func (s *Server) adminToolRoutes(protected *gin.RouterGroup) {
	template := func(build func() ([]byte, error), name string) gin.HandlerFunc {
		return func(c *gin.Context) {
			data, err := build()
			replyWorkbook(c, data, err, name)
		}
	}
	protected.GET("/classes/import-template", Require("classes.create"), template(academic.ClassTemplate, "mau-lop-hoc.xlsx"))
	protected.POST("/classes/import", Require("classes.create"), func(c *gin.Context) {
		data, ok := workbookUpload(c)
		if !ok {
			return
		}
		yearID, err := uuid.Parse(c.Request.FormValue("academicYearId"))
		if err != nil {
			Fail(c, 400, "Cần chọn năm học")
			return
		}
		out, err := s.Academic.ImportClasses(c.Request.Context(), resolved(c).Tenant, principal(c), yearID, data)
		replyResult(c, 200, out, err)
	})
	protected.GET("/classes/export", Require("classes.read"), func(c *gin.Context) {
		year, ok := optionalUUID(c, "academicYearId")
		if !ok {
			return
		}
		level, ok := optionalUUID(c, "gradeLevelId")
		if !ok {
			return
		}
		data, err := s.Academic.ExportClasses(c.Request.Context(), resolved(c).Tenant, principal(c), year, level)
		replyWorkbook(c, data, err, "danh-sach-lop.xlsx")
	})
	protected.GET("/course-offerings/teacher-import-template", Require("course_offerings.assign"), template(academic.TeacherAssignmentTemplate, "mau-phan-cong-giang-day.xlsx"))
	protected.POST("/course-offerings/import-teachers", Require("course_offerings.assign"), func(c *gin.Context) {
		data, ok := workbookUpload(c)
		if !ok {
			return
		}
		termID, err := uuid.Parse(c.Request.FormValue("termId"))
		if err != nil {
			Fail(c, 400, "Cần chọn học kỳ")
			return
		}
		out, err := s.Academic.ImportTeachers(c.Request.Context(), resolved(c).Tenant, principal(c), termID, data)
		replyResult(c, 200, out, err)
	})
	protected.GET("/activity-log", Require("system_settings.read"), func(c *gin.Context) {
		offset, _ := strconv.Atoi(c.Query("offset"))
		limit, _ := strconv.Atoi(c.Query("limit"))
		out, err := s.Academic.ActivityLog(c.Request.Context(), resolved(c).Tenant, principal(c), academic.ActivityFilter{Source: c.Query("source"), Search: c.Query("search"), From: c.Query("from"), To: c.Query("to"), Offset: offset, Limit: limit})
		replyResult(c, 200, out, err)
	})
	protected.GET("/teacher-loads", Require("course_offerings.read"), func(c *gin.Context) {
		termID, err := uuid.Parse(c.Query("termId"))
		if err != nil {
			Fail(c, 400, "Cần chọn học kỳ")
			return
		}
		out, err := s.Academic.TeacherLoads(c.Request.Context(), resolved(c).Tenant, principal(c), termID)
		replyResult(c, 200, out, err)
	})
	protected.GET("/academic-trash", Require("academic.read"), func(c *gin.Context) {
		out, err := s.Academic.AcademicTrash(c.Request.Context(), resolved(c).Tenant, principal(c))
		replyResult(c, 200, out, err)
	})
	for path, item := range map[string][2]string{"/academic-years/:id/restore": {"year", "academic.delete"}, "/terms/:id/restore": {"term", "academic.delete"}, "/classes/:id/restore": {"class", "classes.delete"}} {
		kind := item[0]
		protected.POST(path, Require(item[1]), func(c *gin.Context) {
			id, ok := parseID(c, "id")
			if !ok {
				return
			}
			err := s.Academic.Restore(c.Request.Context(), resolved(c).Tenant, principal(c), kind, id)
			replyResult(c, 200, gin.H{"restored": true}, err)
		})
	}
}
