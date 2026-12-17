package httpapi

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/gradebook"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func RequireAny(keys ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		for _, key := range keys {
			if principal(c).Can(key) {
				c.Next()
				return
			}
		}
		HandleError(c, identity.ErrForbidden)
	}
}
func (s *Server) academicRoutes(protected *gin.RouterGroup) {
	protected.GET("/academic-years", RequireAny("academic.read", "reference.read"), s.academicList("year"))
	protected.POST("/academic-years", Require("academic.create"), s.academicSave("year"))
	protected.PATCH("/academic-years/:id", Require("academic.update"), s.academicSave("year"))
	protected.DELETE("/academic-years/:id", Require("academic.delete"), s.academicSave("year"))
	protected.GET("/terms", RequireAny("academic.read", "reference.read"), s.academicList("term"))
	protected.GET("/terms/:id/closure-checklist", Require("academic.read"), func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		target := c.DefaultQuery("target", "COMPLETED")
		out, e := s.Academic.ClosureChecklist(c.Request.Context(), resolved(c).Tenant, principal(c), id, target)
		replyResult(c, 200, out, e)
	})
	protected.POST("/terms", Require("academic.create"), s.academicSave("term"))
	protected.PATCH("/terms/:id", Require("academic.update"), s.academicSave("term"))
	protected.DELETE("/terms/:id", Require("academic.delete"), s.academicSave("term"))
	protected.GET("/subjects", RequireAny("subjects.read", "reference.read", "study.create"), s.academicList("subject"))
	protected.GET("/subjects/import-template", Require("subjects.import"), func(c *gin.Context) {
		data, e := academic.SubjectTemplate()
		if e != nil {
			HandleError(c, e)
			return
		}
		replyWorkbook(c, data, nil, "mau-import-mon-hoc.xlsx")
	})
	protected.POST("/subjects/import", Require("subjects.import"), func(c *gin.Context) {
		data, ok := uploadFile(c, 10<<20)
		if !ok {
			return
		}
		headers := c.Request.MultipartForm.File["file"]
		if len(headers) != 1 || !strings.HasSuffix(strings.ToLower(headers[0].Filename), ".xlsx") {
			Fail(c, 400, "Chỉ hỗ trợ tệp Excel định dạng .xlsx")
			return
		}
		out, e := s.Academic.ImportSubjects(c.Request.Context(), resolved(c).Tenant, principal(c), data)
		replyResult(c, 201, out, e)
	})
	protected.POST("/subjects", Require("subjects.create"), s.academicSave("subject"))
	protected.PATCH("/subjects/:id", Require("subjects.update"), s.academicSave("subject"))
	protected.DELETE("/subjects/:id", Require("subjects.delete"), s.academicSave("subject"))
	protected.GET("/grade-components", RequireAny("academic.read", "reference.read"), s.academicList("grade"))
	protected.POST("/grade-components", Require("academic.create"), retiredGradeComponents)
	protected.PATCH("/grade-components/:id", Require("academic.update"), retiredGradeComponents)
	protected.DELETE("/grade-components/:id", Require("academic.delete"), retiredGradeComponents)
	protected.POST("/grade-components/validate", Require("academic.update"), retiredGradeComponents)
	protected.GET("/year-promotions", Require("academic.read"), s.yearPromotions)
	protected.POST("/year-promotions", Require("classes.assign"), s.schedulePromotion)
	protected.POST("/year-promotions/preview", Require("classes.assign"), s.previewPromotion)
	protected.DELETE("/year-promotions/:id", Require("classes.assign"), s.cancelPromotion)
	protected.GET("/grade-levels", RequireAny("classes.read", "reference.read"), s.gradeLevels)
	protected.POST("/grade-levels", Require("classes.create"), s.saveGradeLevel(false))
	protected.PATCH("/grade-levels/:id", Require("classes.update"), s.saveGradeLevel(false))
	protected.DELETE("/grade-levels/:id", Require("classes.delete"), s.saveGradeLevel(true))
	protected.GET("/classes", RequireAny("classes.read", "reference.read"), s.academicList("class"))
	protected.POST("/classes", Require("classes.create"), s.academicSave("class"))
	protected.PATCH("/classes/:id", Require("classes.update"), s.academicSave("class"))
	protected.DELETE("/classes/:id", Require("classes.delete"), s.academicSave("class"))
	protected.GET("/classes/:id/roster", Require("classes.read"), s.academicRoster(false))
	protected.GET("/classes/:id/available-students", Require("classes.assign"), s.availableStudents)
	protected.POST("/classes/:id/teachers", Require("classes.assign"), s.classMember(true, false))
	protected.DELETE("/classes/:id/teachers/:teacherId", Require("classes.assign"), s.classMember(true, true))
	protected.POST("/classes/:id/students", Require("classes.assign"), s.classMember(false, false))
	protected.POST("/classes/:id/students/bulk", Require("classes.assign"), s.assignClassStudents)
	protected.POST("/classes/:id/students/:studentId/transfer", Require("classes.assign"), s.transferClassStudent)
	protected.DELETE("/classes/:id/students/:studentId", Require("classes.assign"), s.classMember(false, true))
	protected.GET("/teacher/assigned-classes", Require("teaching.read"), s.teacherClasses)
	protected.GET("/teacher/students", Require("teaching.read"), func(c *gin.Context) {
		out, e := s.Academic.TeacherStudents(c.Request.Context(), resolved(c).Tenant, principal(c))
		replyResult(c, 200, out, e)
	})
	protected.GET("/teacher/assigned-classes/:id", Require("teaching.read"), s.teacherClasses)
	protected.GET("/teacher/assigned-classes/:id/roster", Require("teaching.read"), s.academicRoster(true))
	protected.GET("/subject-teacher-assignments", Require("assignments.read"), s.academicList("assignment"))
	protected.POST("/subject-teacher-assignments", Require("assignments.create"), s.academicSave("assignment"))
	protected.PATCH("/subject-teacher-assignments/:id", Require("assignments.update"), s.academicSave("assignment"))
	protected.DELETE("/subject-teacher-assignments/:id", Require("assignments.delete"), s.academicSave("assignment"))
	protected.GET("/users/me/children", Require("children.read"), s.children(true))
	protected.GET("/users/parent-student-links", Require("parent_links.read"), s.parentLinks)
	protected.POST("/users/parent-student-links", Require("parent_links.assign"), s.createLinks)
	protected.GET("/users/parent-link-settings", Require("system_settings.read"), s.parentSettings)
	protected.PATCH("/users/parent-link-settings", Require("system_settings.update"), s.parentSettings)
	// Gin shares the existing /users/:id wildcard; its name does not change URL semantics.
	protected.GET("/users/:id/children", Require("parent_links.read"), s.children(false))
	protected.POST("/users/:id/children/:studentId", Require("parent_links.assign"), s.linkChange("CREATE"))
	protected.PATCH("/users/:id/children/:studentId/approve", Require("parent_links.approve"), s.linkChange("APPROVED"))
	protected.PATCH("/users/:id/children/:studentId", Require("parent_links.update"), s.linkChange("UPDATED_METADATA"))
	protected.PATCH("/users/:id/children/:studentId/reject", Require("parent_links.approve"), s.linkChange("REJECTED"))
	protected.DELETE("/users/:id/children/:studentId", Require("parent_links.delete"), s.linkChange("REVOKED"))
	protected.GET("/course-offerings", Require("course_offerings.read"), s.courses("list"))
	protected.GET("/course-offerings/readiness", Require("course_offerings.read"), s.courses("readiness"))
	protected.GET("/course-offerings/export", Require("course_offerings.read"), s.exportCourses)
	protected.GET("/course-offerings/page", Require("course_offerings.read"), s.coursePage)
	protected.GET("/course-offerings/import-template", Require("course_offerings.create"), func(c *gin.Context) {
		data, e := academic.CourseTemplate()
		replyWorkbook(c, data, e, "mau-import-mon-hoc-theo-lop.xlsx")
	})
	protected.POST("/course-offerings/import", Require("course_offerings.create"), s.importCourses)
	protected.POST("/course-offerings/bulk-status", Require("course_offerings.lifecycle"), s.bulkCourseStatus)
	protected.POST("/course-offerings/copy", Require("course_offerings.create"), s.copyCourses)
	protected.POST("/course-offerings/:id/cancel", Require("course_offerings.lifecycle"), s.cancelCourseDraft)
	protected.GET("/course-offerings/my-history", Require("course_offerings.read"), s.courses("history"))
	protected.GET("/course-offerings/:id", Require("course_offerings.read"), s.courses("get"))
	protected.GET("/course-offerings/:id/members", Require("course_offerings.read"), s.courses("members"))
	protected.POST("/course-offerings", Require("course_offerings.create"), s.courseWrite("create", "course_offerings.create"))
	protected.PATCH("/course-offerings/:id", Require("course_offerings.update"), s.courseWrite("update", "course_offerings.update"))
	protected.PATCH("/course-offerings/:id/configuration", Require("course_offerings.update"), s.courseConfiguration)
	protected.POST("/course-offerings/:id/teachers", Require("course_offerings.assign"), s.courseWrite("teacher", "course_offerings.assign"))
	protected.POST("/course-offerings/:id/primary-teacher", Require("course_offerings.assign"), s.courseWrite("primary", "course_offerings.assign"))
	protected.DELETE("/course-offerings/:id/teachers/:teacherId", Require("course_offerings.assign"), s.courseWrite("endTeacher", "course_offerings.assign"))
	protected.POST("/course-offerings/:id/students", Require("course_offerings.enroll"), s.courseWrite("enroll", "course_offerings.enroll"))
	protected.DELETE("/course-offerings/:id/students/:studentId", Require("course_offerings.enroll"), s.courseWrite("withdraw", "course_offerings.enroll"))
	protected.POST("/course-offerings/:id/open", Require("course_offerings.lifecycle"), s.courseWrite("open", "course_offerings.lifecycle"))
	protected.POST("/course-offerings/:id/close", Require("course_offerings.lifecycle"), s.courseWrite("close", "course_offerings.lifecycle"))
	protected.POST("/course-offerings/:id/archive", Require("course_offerings.lifecycle"), s.courseWrite("archive", "course_offerings.lifecycle"))
}
func retiredGradeComponents(c *gin.Context) {
	Fail(c, 400, "Cấu hình hệ số TX/GK/CK đã ngừng sử dụng. Hãy cấu hình sổ điểm tại Môn học theo lớp.")
}

func academicFilter(c *gin.Context) (academic.Filter, bool) {
	f := academic.Filter{Search: strings.TrimSpace(c.Query("search"))}
	if len(f.Search) > 400 {
		HandleError(c, identity.ErrInvalid)
		return f, false
	}
	if v := c.Query("includeInactive"); v != "" {
		if v != "true" && v != "false" {
			HandleError(c, identity.ErrInvalid)
			return f, false
		}
		f.IncludeInactive = v == "true"
	}
	for key, target := range map[string]**uuid.UUID{"academicYearId": &f.YearID, "classId": &f.ClassID, "subjectId": &f.SubjectID, "teacherId": &f.TeacherID} {
		if v, ok := c.GetQuery(key); ok {
			id, e := uuid.Parse(v)
			if e != nil || id == uuid.Nil {
				HandleError(c, identity.ErrInvalid)
				return f, false
			}
			*target = &id
		}
	}
	for key, target := range map[string]*int{"limit": &f.Limit, "offset": &f.Offset} {
		if v, ok := c.GetQuery(key); ok {
			n, e := strconv.Atoi(v)
			if e != nil || n < 0 || key == "limit" && (n < 1 || n > 100) || n > 1000000 {
				HandleError(c, identity.ErrInvalid)
				return f, false
			}
			*target = n
		}
	}
	return f, true
}
func (s *Server) academicList(kind string) gin.HandlerFunc {
	return func(c *gin.Context) {
		f, ok := academicFilter(c)
		if !ok {
			return
		}
		ctx, t, p := c.Request.Context(), resolved(c).Tenant, principal(c)
		var out any
		var e error
		switch kind {
		case "year":
			out, e = s.Academic.Years(ctx, t, p)
		case "term":
			out, e = s.Academic.Terms(ctx, t, p, f.YearID)
		case "subject":
			out, e = s.Academic.Subjects(ctx, t, p, f)
		case "class":
			out, e = s.Academic.Classes(ctx, t, p, f)
		case "grade":
			out, e = s.Academic.Grades(ctx, t, p, f)
		case "assignment":
			out, e = s.Academic.Assignments(ctx, t, p, f)
		}
		replyResult(c, 200, out, e)
	}
}
func (s *Server) academicSave(kind string) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := uuid.Nil
		var ok bool
		if c.Param("id") != "" {
			id, ok = parseID(c, "id")
			if !ok {
				return
			}
		}
		remove := c.Request.Method == "DELETE"
		ctx, t, p := c.Request.Context(), resolved(c).Tenant, principal(c)
		var out any
		var e error
		switch kind {
		case "year":
			var in academic.YearInput
			if !remove && !Decode(c, &in) {
				return
			}
			out, e = s.Academic.SaveYear(ctx, t, p, id, in, remove)
		case "term":
			var in academic.TermInput
			if !remove && !Decode(c, &in) {
				return
			}
			out, e = s.Academic.SaveTerm(ctx, t, p, id, in, remove)
		case "subject":
			var in academic.SubjectInput
			if !remove && !Decode(c, &in) {
				return
			}
			out, e = s.Academic.SaveSubject(ctx, t, p, id, in, remove)
		case "class":
			var in academic.ClassInput
			if !remove && !Decode(c, &in) {
				return
			}
			out, e = s.Academic.SaveClass(ctx, t, p, id, in, remove)
		case "grade":
			var in academic.GradeInput
			if !remove && !Decode(c, &in) {
				return
			}
			out, e = s.Academic.SaveGrade(ctx, t, p, id, in, remove)
		case "assignment":
			var in academic.AssignmentInput
			if !remove && !Decode(c, &in) {
				return
			}
			out, e = s.Academic.SaveAssignment(ctx, t, p, id, in, remove)
		}
		status := 200
		if c.Request.Method == "POST" {
			status = 201
		}
		replyResult(c, status, out, e)
	}
}
func (s *Server) academicRoster(teacher bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		out, e := s.Academic.Roster(c.Request.Context(), resolved(c).Tenant, principal(c), id, teacher)
		replyResult(c, 200, out, e)
	}
}
func (s *Server) availableStudents(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	f, ok := academicFilter(c)
	if !ok {
		return
	}
	out, e := s.Academic.Available(c.Request.Context(), resolved(c).Tenant, principal(c), id, f)
	replyResult(c, 200, out, e)
}
func (s *Server) classMember(teacher, remove bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		var member uuid.UUID
		if remove {
			key := "studentId"
			if teacher {
				key = "teacherId"
			}
			member, ok = parseID(c, key)
			if !ok {
				return
			}
		} else {
			var in struct {
				UserID uuid.UUID `json:"userId"`
			}
			if !Decode(c, &in) {
				return
			}
			member = in.UserID
			if member == uuid.Nil {
				HandleError(c, identity.ErrInvalid)
				return
			}
		}
		out, e := s.Academic.ClassMember(c.Request.Context(), resolved(c).Tenant, principal(c), id, member, teacher, remove)
		status := 201
		if remove {
			status = 200
		}
		replyResult(c, status, out, e)
	}
}
func (s *Server) teacherClasses(c *gin.Context) {
	var id *uuid.UUID
	if c.Param("id") != "" {
		v, ok := parseID(c, "id")
		if !ok {
			return
		}
		id = &v
	}
	out, e := s.Academic.TeacherClasses(c.Request.Context(), resolved(c).Tenant, principal(c), id)
	replyResult(c, 200, out, e)
}
func (s *Server) children(own bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := uuid.Nil
		if !own {
			var ok bool
			id, ok = parseID(c, "id")
			if !ok {
				return
			}
		}
		out, e := s.Academic.Children(c.Request.Context(), resolved(c).Tenant, principal(c), id, own)
		replyResult(c, 200, out, e)
	}
}
func (s *Server) parentSettings(c *gin.Context) {
	var update *bool
	if c.Request.Method == "PATCH" {
		var in struct {
			RequireApproval *bool `json:"requireApproval"`
		}
		if !Decode(c, &in) {
			return
		}
		if in.RequireApproval == nil {
			HandleError(c, identity.ErrInvalid)
			return
		}
		update = in.RequireApproval
	}
	out, e := s.Academic.LinkSettings(c.Request.Context(), resolved(c).Tenant, principal(c), update)
	replyResult(c, 200, out, e)
}
func (s *Server) createLinks(c *gin.Context) {
	var in academic.LinkInput
	if !Decode(c, &in) {
		return
	}
	out, e := s.Academic.CreateLinks(c.Request.Context(), resolved(c).Tenant, principal(c), in)
	replyResult(c, 201, out, e)
}
func (s *Server) linkChange(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		parentID, ok := parseID(c, "id")
		if !ok {
			return
		}
		studentID, ok := parseID(c, "studentId")
		if !ok {
			return
		}
		ctx, t, p := c.Request.Context(), resolved(c).Tenant, principal(c)
		if action == "CREATE" {
			out, e := s.Academic.CreateSingleLink(ctx, t, p, parentID, studentID)
			replyResult(c, 201, out, e)
			return
		}
		var in academic.LinkMetadata
		if action == "UPDATED_METADATA" && !Decode(c, &in) {
			return
		}
		e := s.Academic.ChangeLink(ctx, t, p, parentID, studentID, action, in)
		replyResult(c, 200, gin.H{}, e)
	}
}
func (s *Server) parentLinks(c *gin.Context) {
	f := academic.LinkFilter{Page: 1, Limit: 20, Search: strings.TrimSpace(c.Query("search")), Status: c.Query("status")}
	for key, target := range map[string]*int{"page": &f.Page, "limit": &f.Limit} {
		if v, ok := c.GetQuery(key); ok {
			n, e := strconv.Atoi(v)
			if e != nil {
				HandleError(c, identity.ErrInvalid)
				return
			}
			*target = n
		}
	}
	if v, ok := c.GetQuery("classId"); ok {
		id, e := uuid.Parse(v)
		if e != nil || id == uuid.Nil {
			HandleError(c, identity.ErrInvalid)
			return
		}
		f.ClassID = &id
	}
	for key, target := range map[string]**time.Time{"createdFrom": &f.CreatedFrom, "createdTo": &f.CreatedTo} {
		if v, ok := c.GetQuery(key); ok {
			d, e := time.Parse("2006-01-02", v)
			if e != nil {
				HandleError(c, identity.ErrInvalid)
				return
			}
			if key == "createdTo" {
				d = d.AddDate(0, 0, 1)
			}
			*target = &d
		}
	}
	if f.CreatedFrom != nil && f.CreatedTo != nil && !f.CreatedFrom.Before(*f.CreatedTo) {
		HandleError(c, identity.ErrInvalid)
		return
	}
	out, e := s.Academic.Links(c.Request.Context(), resolved(c).Tenant, principal(c), f)
	replyResult(c, 200, out, e)
}
func (s *Server) courses(mode string) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := uuid.Nil
		if c.Param("id") != "" {
			var ok bool
			id, ok = parseID(c, "id")
			if !ok {
				return
			}
		}
		out, e := s.Academic.Courses(c.Request.Context(), resolved(c).Tenant, principal(c), mode, id)
		replyResult(c, 200, out, e)
	}
}
func (s *Server) courseConfiguration(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	var in struct {
		academic.CourseConfiguration
		Gradebook *struct {
			gradebook.Policy
			Revision int64 `json:"revision"`
		} `json:"gradebook,omitempty"`
	}
	if !Decode(c, &in) {
		return
	}
	var setup func(*gorm.DB, identity.Principal, academic.CourseView) error
	if in.Gradebook != nil {
		setup = func(tx *gorm.DB, actor identity.Principal, course academic.CourseView) error {
			_, err := s.Gradebook.ConfigureTx(tx, actor, gradebook.ConfigureInput{CourseOfferingID: &course.ID, Scope: gradebook.Scope{ClassID: course.PrimaryClassID, SubjectID: course.SubjectID, TermID: course.TermID}, Policy: in.Gradebook.Policy, Revision: in.Gradebook.Revision})
			return err
		}
	}
	out, err := s.Academic.ConfigureCourse(c.Request.Context(), resolved(c).Tenant, principal(c), id, in.CourseConfiguration, setup)
	replyResult(c, 200, out, err)
}

func (s *Server) courseWrite(kind, permission string) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, member := uuid.Nil, uuid.Nil
		if c.Param("id") != "" {
			var ok bool
			id, ok = parseID(c, "id")
			if !ok {
				return
			}
		}
		for _, key := range []string{"teacherId", "studentId"} {
			if c.Param(key) != "" {
				var ok bool
				member, ok = parseID(c, key)
				if !ok {
					return
				}
			}
		}
		if kind == "create" {
			var in struct {
				academic.CourseInput
				Gradebook *gradebook.Policy `json:"gradebook,omitempty"`
			}
			if !Decode(c, &in) {
				return
			}
			var setup func(*gorm.DB, identity.Principal, academic.CourseView) error
			if s.Gradebook != nil {
				setup = func(tx *gorm.DB, actor identity.Principal, course academic.CourseView) error {
					policy, err := courseGradebookPolicyTx(tx, course.SubjectID, in.Gradebook)
					if err != nil {
						return err
					}
					_, err = s.Gradebook.ConfigureTx(tx, actor, gradebook.ConfigureInput{CourseOfferingID: &course.ID, Scope: gradebook.Scope{ClassID: course.PrimaryClassID, SubjectID: course.SubjectID, TermID: course.TermID}, Policy: policy})
					return err
				}
			}
			out, err := s.Academic.CreateCourseWithSetup(c.Request.Context(), resolved(c).Tenant, principal(c), in.CourseInput, setup)
			replyResult(c, 201, out, err)
			return
		}
		var in academic.CourseChange
		if c.Request.Method != "DELETE" && c.Request.ContentLength != 0 {
			if !Decode(c, &in) {
				return
			}
		}
		out, err := s.Academic.ChangeCourse(c.Request.Context(), resolved(c).Tenant, principal(c), id, member, kind, in)
		replyResult(c, 200, out, err)
	}
}

func courseFilter(c *gin.Context) (academic.CourseFilter, bool) {
	f := academic.CourseFilter{Status: c.Query("status"), Search: c.Query("search"), Cancelled: c.Query("cancelled") == "true", NoPrimary: c.Query("noPrimaryTeacher") == "true"}
	for name, target := range map[string]**uuid.UUID{"academicYearId": &f.AcademicYearID, "termId": &f.TermID, "classId": &f.ClassID, "subjectId": &f.SubjectID, "teacherId": &f.TeacherID, "gradeLevelId": &f.GradeLevelID} {
		if raw := c.Query(name); raw != "" {
			id, err := uuid.Parse(raw)
			if err != nil {
				Fail(c, 400, "Bộ lọc không hợp lệ")
				return f, false
			}
			*target = &id
		}
	}
	for name, target := range map[string]*int{"offset": &f.Offset, "limit": &f.Limit} {
		if raw := c.Query(name); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil {
				Fail(c, 400, "Phân trang không hợp lệ")
				return f, false
			}
			*target = n
		}
	}
	return f, true
}
func (s *Server) exportCourses(c *gin.Context) {
	f, ok := courseFilter(c)
	if !ok {
		return
	}
	data, err := s.Academic.ExportCourses(c.Request.Context(), resolved(c).Tenant, principal(c), f)
	replyWorkbook(c, data, err, "mon-hoc-theo-lop.xlsx")
}
func (s *Server) coursePage(c *gin.Context) {
	f, ok := courseFilter(c)
	if !ok {
		return
	}
	out, err := s.Academic.CoursePage(c.Request.Context(), resolved(c).Tenant, principal(c), f)
	replyResult(c, 200, out, err)
}

func (s *Server) cancelCourseDraft(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if c.Request.ContentLength != 0 && !Decode(c, &in) {
		return
	}
	out, err := s.Academic.CancelCourseDraft(c.Request.Context(), resolved(c).Tenant, principal(c), id, in.Reason)
	replyResult(c, 200, out, err)
}

// New courses inherit their subject template unless an older client supplies
// an explicit policy. Each new book gets its own snapshot of the template.
func courseGradebookPolicyTx(tx *gorm.DB, subjectID uuid.UUID, override *gradebook.Policy) (gradebook.Policy, error) {
	if override != nil {
		return *override, nil
	}
	var subject academic.Subject
	if err := tx.Where("id=?", subjectID).Take(&subject).Error; err != nil {
		return gradebook.Policy{}, err
	}
	p := subject.GradebookPolicy
	return gradebook.Policy{ResultMode: "DUAL", AssessmentMode: p.AssessmentMode, Specialized: p.Specialized, RegularColumns: p.RegularColumns, RegularWeight: p.RegularWeight, MidtermWeight: p.MidtermWeight, FinalWeight: p.FinalWeight}, nil
}

// Imports use each subject's defaults, with optional legacy client/row overrides.
func (s *Server) importCourses(c *gin.Context) {
	data, ok := uploadFile(c, 10<<20)
	if !ok {
		return
	}
	headers := c.Request.MultipartForm.File["file"]
	if len(headers) != 1 || !strings.HasSuffix(strings.ToLower(headers[0].Filename), ".xlsx") {
		Fail(c, 400, "Chỉ hỗ trợ tệp Excel định dạng .xlsx")
		return
	}
	termID, err := uuid.Parse(c.Request.FormValue("termId"))
	if err != nil {
		Fail(c, 400, "Cần chọn học kỳ")
		return
	}
	var policy *gradebook.Policy
	if raw := c.Request.FormValue("gradebook"); raw != "" {
		policy = &gradebook.Policy{}
		if err := json.Unmarshal([]byte(raw), policy); err != nil {
			Fail(c, 400, "Cấu hình sổ điểm không hợp lệ")
			return
		}
	}
	var setup func(*gorm.DB, identity.Principal, academic.CourseView, academic.CourseImportRow) error
	if s.Gradebook != nil {
		setup = func(tx *gorm.DB, actor identity.Principal, course academic.CourseView, row academic.CourseImportRow) error {
			rowPolicy, err := courseGradebookPolicyTx(tx, course.SubjectID, policy)
			if err != nil {
				return err
			}
			if row.RegularColumns != nil {
				rowPolicy.RegularColumns = *row.RegularColumns
			}
			_, err = s.Gradebook.ConfigureTx(tx, actor, gradebook.ConfigureInput{CourseOfferingID: &course.ID, Scope: gradebook.Scope{ClassID: course.PrimaryClassID, SubjectID: course.SubjectID, TermID: course.TermID}, Policy: rowPolicy})
			return err
		}
	}
	out, err := s.Academic.ImportCourses(c.Request.Context(), resolved(c).Tenant, principal(c), termID, data, setup)
	replyResult(c, 201, out, err)
}

func (s *Server) bulkCourseStatus(c *gin.Context) {
	var in struct {
		Action    string      `json:"action"`
		CourseIDs []uuid.UUID `json:"courseIds"`
	}
	if !Decode(c, &in) {
		return
	}
	out, err := s.Academic.BulkCourseStatus(c.Request.Context(), resolved(c).Tenant, principal(c), in.Action, in.CourseIDs)
	replyResult(c, 200, out, err)
}

// copyCourses carries each source course's gradebook policy to its copy, in
// the same savepoint as the course itself.
func (s *Server) copyCourses(c *gin.Context) {
	var in academic.CopyCoursesInput
	if !Decode(c, &in) {
		return
	}
	setup := func(tx *gorm.DB, actor identity.Principal, course academic.CourseView, source academic.Course) error {
		var books []gradebook.Book
		if err := tx.Where("course_offering_id=?", source.ID).Limit(1).Find(&books).Error; err != nil {
			return err
		}
		if len(books) == 0 {
			return nil
		}
		policy := books[0].Policy
		if policy.ResultMode != "INTERNAL" && policy.ResultMode != "LEGACY" {
			policy.ResultMode = "DUAL"
		}
		_, err := s.Gradebook.ConfigureTx(tx, actor, gradebook.ConfigureInput{CourseOfferingID: &course.ID, Scope: gradebook.Scope{ClassID: course.PrimaryClassID, SubjectID: course.SubjectID, TermID: course.TermID}, Policy: policy})
		return err
	}
	out, err := s.Academic.CopyCourses(c.Request.Context(), resolved(c).Tenant, principal(c), in, setup)
	replyResult(c, 201, out, err)
}

func (s *Server) gradeLevels(c *gin.Context) {
	out, err := s.Academic.GradeLevels(c.Request.Context(), resolved(c).Tenant, principal(c))
	replyResult(c, 200, out, err)
}

func (s *Server) saveGradeLevel(remove bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		var id uuid.UUID
		if c.Param("id") != "" {
			var ok bool
			if id, ok = parseID(c, "id"); !ok {
				return
			}
		}
		var in academic.GradeLevelInput
		if !remove && !Decode(c, &in) {
			return
		}
		out, err := s.Academic.SaveGradeLevel(c.Request.Context(), resolved(c).Tenant, principal(c), id, in, remove)
		status := 200
		if c.Request.Method == "POST" {
			status = 201
		}
		replyResult(c, status, out, err)
	}
}

func (s *Server) yearPromotions(c *gin.Context) {
	out, err := s.Academic.Promotions(c.Request.Context(), resolved(c).Tenant, principal(c))
	replyResult(c, 200, out, err)
}
func (s *Server) previewPromotion(c *gin.Context) {
	var in academic.PromotionPlan
	if !Decode(c, &in) {
		return
	}
	out, err := s.Academic.PreviewPromotion(c.Request.Context(), resolved(c).Tenant, principal(c), in)
	replyResult(c, 200, out, err)
}
func (s *Server) schedulePromotion(c *gin.Context) {
	var in academic.SchedulePromotionInput
	if !Decode(c, &in) {
		return
	}
	out, err := s.Academic.SchedulePromotion(c.Request.Context(), resolved(c).Tenant, principal(c), in)
	replyResult(c, 201, out, err)
}
func (s *Server) cancelPromotion(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	err := s.Academic.CancelPromotion(c.Request.Context(), resolved(c).Tenant, principal(c), id)
	replyResult(c, 200, gin.H{"cancelled": true}, err)
}
func (s *Server) transferClassStudent(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	studentID, ok := parseID(c, "studentId")
	if !ok {
		return
	}
	var in academic.ClassTransferInput
	if !Decode(c, &in) {
		return
	}
	var carry academic.TransferMarks
	if s.Gradebook != nil {
		carry = s.Gradebook.TransferMarksTx
	}
	out, err := s.Academic.TransferClassStudent(c.Request.Context(), resolved(c).Tenant, principal(c), id, studentID, in, carry)
	replyResult(c, 200, out, err)
}

func (s *Server) assignClassStudents(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	var in struct {
		StudentIDs []uuid.UUID `json:"studentIds"`
	}
	if !Decode(c, &in) {
		return
	}
	out, err := s.Academic.AssignClassStudents(c.Request.Context(), resolved(c).Tenant, principal(c), id, in.StudentIDs)
	replyResult(c, 201, out, err)
}
