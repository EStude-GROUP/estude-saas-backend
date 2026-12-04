package academic

import (
	"bytes"
	"context"
	"errors"
	"sort"
	"strconv"
	"strings"

	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
)

// CourseFilter drives the administrator course list. Every filter is applied
// in SQL so that paging and totals describe the whole tenant, not a sample.
type CourseFilter struct {
	AcademicYearID *uuid.UUID
	TermID         *uuid.UUID
	ClassID        *uuid.UUID
	SubjectID      *uuid.UUID
	TeacherID      *uuid.UUID
	Status         string
	GradeLevelID   *uuid.UUID
	Cancelled      bool
	NoPrimary      bool
	Search         string
	Offset, Limit  int
}

type CoursePage struct {
	Items  []CourseView `json:"items"`
	Total  int64        `json:"total"`
	Offset int          `json:"offset"`
	Limit  int          `json:"limit"`
}

const maxCoursePageLimit = 500

const cancelledCourseSQL = "SELECT 1 FROM course_offering_audits au WHERE au.course_offering_id=course_offerings.id AND au.action='DRAFT_CANCELLED'"

func (s *Service) CoursePage(ctx context.Context, t tenancy.Tenant, p identity.Principal, f CourseFilter) (CoursePage, error) {
	out := CoursePage{Items: []CourseView{}, Offset: f.Offset, Limit: f.Limit}
	if out.Limit <= 0 {
		out.Limit = 20
	}
	if out.Limit > maxCoursePageLimit || out.Offset < 0 {
		return out, invalid("Phân trang không hợp lệ")
	}
	switch f.Status {
	case "", "DRAFT", "OPEN", "CLOSED", "ARCHIVED":
	default:
		return out, invalid("Trạng thái không hợp lệ")
	}
	err := s.within(ctx, t, p, false, []string{"course_offerings.read"}, func(tx *gorm.DB, actor identity.Principal) error {
		if actor.User.Role != "ADMIN" {
			return identity.ErrForbidden
		}
		q := tx.Model(&Course{})
		for column, value := range map[string]*uuid.UUID{"academic_year_id": f.AcademicYearID, "term_id": f.TermID, "primary_class_id": f.ClassID, "subject_id": f.SubjectID} {
			if value != nil {
				q = q.Where(column+"=?", *value)
			}
		}
		if f.Status != "" {
			q = q.Where("status=?", f.Status)
		}
		if f.GradeLevelID != nil {
			q = q.Where("EXISTS(SELECT 1 FROM school_classes c WHERE c.id=course_offerings.primary_class_id AND c.grade_level_id=?)", *f.GradeLevelID)
		}
		// Cancelled drafts are ARCHIVED rows marked by their append-only audit.
		if f.Cancelled {
			q = q.Where("EXISTS(" + cancelledCourseSQL + ")")
		} else if f.Status == "ARCHIVED" {
			q = q.Where("NOT EXISTS(" + cancelledCourseSQL + ")")
		}
		if f.TeacherID != nil {
			q = q.Where("EXISTS(SELECT 1 FROM course_teacher_assignments a WHERE a.course_offering_id=course_offerings.id AND a.teacher_id=? AND a.effective_to IS NULL)", *f.TeacherID)
		}
		if f.NoPrimary {
			q = q.Where("NOT EXISTS(SELECT 1 FROM course_teacher_assignments a WHERE a.course_offering_id=course_offerings.id AND a.role='PRIMARY_TEACHER' AND a.effective_to IS NULL)")
		}
		if search := keyword(f.Search); search != "" {
			like := "%" + search + "%"
			q = q.Where(`EXISTS(SELECT 1 FROM subjects s WHERE s.id=course_offerings.subject_id AND s.keyword LIKE ?)
 OR EXISTS(SELECT 1 FROM school_classes c WHERE c.id=course_offerings.primary_class_id AND c.keyword LIKE ?)
 OR EXISTS(SELECT 1 FROM course_teacher_assignments a JOIN users u ON u.id=a.teacher_id WHERE a.course_offering_id=course_offerings.id AND a.effective_to IS NULL AND u.keyword LIKE ?)
 OR lower(coalesce(display_name_override,'')) LIKE lower(?)`, like, like, like, "%"+strings.TrimSpace(f.Search)+"%")
		}
		if err := q.Count(&out.Total).Error; err != nil {
			return err
		}
		var rows []Course
		if err := q.Order(`(SELECT starts_at FROM academic_years y WHERE y.id=course_offerings.academic_year_id) DESC,
 (SELECT display_order FROM terms tm WHERE tm.id=course_offerings.term_id),
 (SELECT name FROM school_classes c WHERE c.id=course_offerings.primary_class_id),
 (SELECT coalesce(nullif(vietnamese_name,''),name) FROM subjects s WHERE s.id=course_offerings.subject_id), section_key, id`).
			Offset(out.Offset).Limit(out.Limit).Find(&rows).Error; err != nil {
			return err
		}
		views, err := courseViewsTx(tx, rows)
		out.Items = views
		return err
	})
	return out, err
}

// CancelCourseDraft retires a draft created by mistake. Course audits are
// append-only, so the row is kept as ARCHIVED without opened_at instead of
// being deleted. Drafts already carrying teaching or grading work are refused.
func (s *Service) CancelCourseDraft(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, reason string) (CourseView, error) {
	var out CourseView
	if len([]rune(strings.TrimSpace(reason))) > 500 {
		return out, invalid("Lý do tối đa 500 ký tự")
	}
	err := s.within(ctx, t, p, true, []string{"course_offerings.lifecycle"}, func(tx *gorm.DB, actor identity.Principal) error {
		if actor.User.Role != "ADMIN" {
			return identity.ErrForbidden
		}
		var row Course
		if err := tx.Where("id=?", id).Take(&row).Error; err != nil {
			return err
		}
		if row.Status != "DRAFT" {
			return conflict("Chỉ hủy được môn học đang ở trạng thái bản nháp")
		}
		var used int64
		if err := tx.Raw(`SELECT
 (SELECT count(*) FROM class_topics WHERE course_offering_id=@id) +
 (SELECT count(*) FROM course_topic_scopes WHERE course_offering_id=@id) +
 (SELECT count(*) FROM lms_assignments WHERE course_offering_id=@id) +
 (SELECT count(*) FROM exams WHERE course_offering_id=@id) +
 (SELECT count(*) FROM grade_items WHERE course_offering_id=@id) +
 (SELECT count(*) FROM attendance_sessions WHERE course_offering_id=@id) +
 (SELECT count(*) FROM online_sessions WHERE course_offering_id=@id) +
 (SELECT count(*) FROM student_grade_records r JOIN gradebooks g ON g.id=r.gradebook_id WHERE g.course_offering_id=@id)`,
			map[string]any{"id": id}).Scan(&used).Error; err != nil {
			return err
		}
		if used > 0 {
			return conflict("Môn học đã có nội dung, bài tập, bài kiểm tra hoặc điểm; không thể hủy bản nháp")
		}
		at := nowUTC()
		row.Status, row.ArchivedAt, row.UpdatedAt = "ARCHIVED", &at, at
		row.Revision++
		if err := tx.Save(&row).Error; err != nil {
			return err
		}
		if err := courseAuditTx(tx, actor, row.ID, "DRAFT_CANCELLED", reason, map[string]string{"status": "DRAFT"}, map[string]string{"status": "ARCHIVED"}); err != nil {
			return err
		}
		var err error
		out, err = courseViewTx(tx, row)
		return err
	})
	return out, err
}

// CourseImportRow carries optional per-row gradebook overrides so the caller
// (which owns the gradebook port) can configure the book in the same savepoint.
type CourseImportRow struct {
	Row            int
	AnnualPeriods  *int
	RegularColumns *int
}

type courseImportCandidate struct {
	CourseImportRow
	classCode, subjectCode, primary, display string
	coTeachers                               []string
}

var courseImportHeaders = []string{"CLASS_CODE", "SUBJECT_CODE", "PRIMARY_TEACHER", "CO_TEACHERS", "DISPLAY_NAME", "ANNUAL_PERIODS", "REGULAR_COLUMNS"}

func CourseTemplate() ([]byte, error) {
	book := excelize.NewFile()
	defer book.Close()
	sheet := book.GetSheetName(0)
	rows := [][]string{
		courseImportHeaders,
		{"10A1", "TOAN", "gv.nguyenvana", "", "", "105", "4"},
		{"10A1", "VAN", "gv.tranthib", "gv.levanc", "", "", ""},
	}
	for r, values := range rows {
		for c, v := range values {
			cell, _ := excelize.CoordinatesToCellName(c+1, r+1)
			if err := book.SetCellStr(sheet, cell, v); err != nil {
				return nil, err
			}
		}
	}
	if _, err := book.NewSheet("HUONG_DAN"); err != nil {
		return nil, err
	}
	for r, line := range []string{
		"CLASS_CODE (bắt buộc): mã lớp trong năm học của học kỳ đã chọn.",
		"SUBJECT_CODE (bắt buộc): mã môn học đang hoạt động.",
		"PRIMARY_TEACHER: tên tài khoản giáo viên chính (có thể để trống, phân công sau).",
		"CO_TEACHERS: tên tài khoản giáo viên đồng giảng, cách nhau bằng dấu phẩy.",
		"DISPLAY_NAME: tên hiển thị; để trống để dùng tên tự động.",
		"ANNUAL_PERIODS: số tiết/năm (35–1000); để trống để dùng cấu hình chung.",
		"REGULAR_COLUMNS: số cột điểm thường xuyên (1–20); để trống để dùng cấu hình chung.",
		"Mỗi dòng tạo một môn học ở trạng thái bản nháp. Dòng lỗi được bỏ qua và báo lại, các dòng hợp lệ vẫn được tạo.",
	} {
		cell, _ := excelize.CoordinatesToCellName(1, r+1)
		if err := book.SetCellStr("HUONG_DAN", cell, line); err != nil {
			return nil, err
		}
	}
	if err := book.SetColWidth("HUONG_DAN", "A", "A", 110); err != nil {
		return nil, err
	}
	if err := book.SetColWidth(sheet, "A", "G", 22); err != nil {
		return nil, err
	}
	if err := book.SetPanes(sheet, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"}); err != nil {
		return nil, err
	}
	b, err := book.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func parseCourseWorkbook(data []byte) ([]courseImportCandidate, ImportResult, bool, error) {
	out := ImportResult{Errors: []ImportError{}}
	if len(data) == 0 || len(data) > 10<<20 {
		return nil, out, false, invalid("Tệp Excel tối đa 10 MiB")
	}
	book, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{UnzipSizeLimit: 64 << 20, UnzipXMLSizeLimit: 16 << 20, RawCellValue: true})
	if err != nil {
		return nil, out, false, invalid("Không đọc được tệp .xlsx")
	}
	defer book.Close()
	sheet := book.GetSheetName(0)
	rows, err := book.Rows(sheet)
	if err != nil {
		return nil, out, false, invalid("Thiếu bảng môn học theo lớp")
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, out, false, invalid("Thiếu tiêu đề")
	}
	headers, err := rows.Columns()
	if err != nil || len(headers) > 100 {
		return nil, out, false, invalid("Tiêu đề không hợp lệ")
	}
	aliases := map[string][]string{
		"class":   {"classcode", "malop", "lop", "class"},
		"subject": {"subjectcode", "mamon", "mamonhoc", "subject"},
		"primary": {"primaryteacher", "giaovienchinh", "gvchinh"},
		"co":      {"coteachers", "giaoviendonggiang", "donggiang"},
		"display": {"displayname", "tenhienthi"},
		"annual":  {"annualperiods", "sotietnam", "sotiet"},
		"regular": {"regularcolumns", "socotthuongxuyen", "socottx"},
	}
	cols := map[string]int{}
	for i, h := range headers {
		h = strings.ReplaceAll(keyword(h), " ", "")
		for field, keys := range aliases {
			for _, key := range keys {
				if key == h {
					if _, ok := cols[field]; ok {
						return nil, out, false, invalid("Tiêu đề bị trùng")
					}
					cols[field] = i
				}
			}
		}
	}
	if _, ok := cols["class"]; !ok {
		return nil, out, false, invalid("Thiếu cột CLASS_CODE")
	}
	if _, ok := cols["subject"]; !ok {
		return nil, out, false, invalid("Thiếu cột SUBJECT_CODE")
	}
	_, hasPrimary := cols["primary"]
	_, hasCo := cols["co"]
	candidates := []courseImportCandidate{}
	seen := map[string]bool{}
	physical := 1
	for rows.Next() {
		physical++
		if physical > 2001 {
			return nil, out, false, invalid("Quá nhiều dòng vật lý")
		}
		cells, err := rows.Columns(excelize.Options{RawCellValue: true})
		if err != nil || len(cells) > 100 {
			return nil, out, false, invalid("Dòng Excel không hợp lệ")
		}
		formula := false
		for col := range cells {
			axis, _ := excelize.CoordinatesToCellName(col+1, physical)
			f, err := book.GetCellFormula(sheet, axis)
			if err != nil {
				return nil, out, false, invalid("Ô Excel không hợp lệ")
			}
			formula = formula || f != ""
		}
		get := func(field string) string {
			i, ok := cols[field]
			if !ok || i >= len(cells) {
				return ""
			}
			return strings.TrimSpace(cells[i])
		}
		c := courseImportCandidate{CourseImportRow: CourseImportRow{Row: physical}, classCode: get("class"), subjectCode: get("subject"), primary: get("primary"), display: get("display")}
		annual, regular, co := get("annual"), get("regular"), get("co")
		if c.classCode+c.subjectCode+c.primary+c.display+annual+regular+co == "" && !formula {
			continue
		}
		out.TotalRows++
		if out.TotalRows > 1000 {
			return nil, out, false, invalid("Tối đa 1000 dòng mỗi lần")
		}
		for _, account := range strings.FieldsFunc(co, func(r rune) bool { return r == ',' || r == ';' || r == '\n' }) {
			if account = strings.TrimSpace(account); account != "" {
				c.coTeachers = append(c.coTeachers, account)
			}
		}
		message := ""
		number := func(raw string, low, high int, label string) *int {
			if raw == "" {
				return nil
			}
			value, err := strconv.Atoi(raw)
			if err != nil || value < low || value > high {
				message = label + " phải là số nguyên từ " + strconv.Itoa(low) + " đến " + strconv.Itoa(high)
				return nil
			}
			return &value
		}
		c.AnnualPeriods = number(annual, 35, 1000, "Số tiết/năm")
		c.RegularColumns = number(regular, 1, 20, "Số cột thường xuyên")
		if len([]rune(c.display)) > 120 {
			message = "Tên hiển thị tối đa 120 ký tự"
		}
		if c.classCode == "" || c.subjectCode == "" {
			message = "Thiếu mã lớp hoặc mã môn"
		}
		key := strings.ToLower(c.classCode) + "\x00" + strings.ToLower(c.subjectCode)
		if message == "" && seen[key] {
			message = "Lớp và môn bị trùng trong tệp"
		}
		if formula {
			message = "Không chấp nhận công thức Excel"
		}
		if message != "" {
			out.Errors = append(out.Errors, ImportError{physical, c.classCode + " / " + c.subjectCode, message})
			continue
		}
		seen[key] = true
		candidates = append(candidates, c)
	}
	if err = rows.Error(); err != nil {
		return nil, out, false, invalid("Không đọc đủ tệp Excel")
	}
	if out.TotalRows == 0 {
		return nil, out, false, invalid("Tệp không có dữ liệu")
	}
	return candidates, out, hasPrimary || hasCo, nil
}

// ImportCourses creates one draft course per row of the workbook for a single
// term. Each row runs in a savepoint: a business error rolls back only that
// row and is reported, while infrastructure errors abort the whole import.
func (s *Service) ImportCourses(ctx context.Context, t tenancy.Tenant, p identity.Principal, termID uuid.UUID, data []byte, setup func(*gorm.DB, identity.Principal, CourseView, CourseImportRow) error) (ImportResult, error) {
	candidates, out, assigns, err := parseCourseWorkbook(data)
	if err != nil {
		return out, err
	}
	permissions := []string{"course_offerings.create"}
	if assigns {
		permissions = append(permissions, "course_offerings.assign")
	}
	err = s.within(ctx, t, p, true, permissions, func(tx *gorm.DB, actor identity.Principal) error {
		if actor.User.Role != "ADMIN" {
			return identity.ErrForbidden
		}
		var term Term
		if err := tx.Where("id=? AND deleted_at IS NULL", termID).Take(&term).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("Học kỳ không tồn tại")
			}
			return err
		}
		if term.Status != "ACTIVE" && term.Status != "UPCOMING" {
			return conflict("Không tạo môn học trong học kỳ đã kết thúc hoặc khóa")
		}
		var classes []Class
		var subjects []Subject
		if err := tx.Where("academic_year_id=? AND deleted_at IS NULL", term.AcademicYearID).Find(&classes).Error; err != nil {
			return err
		}
		if err := tx.Where("deleted_at IS NULL").Find(&subjects).Error; err != nil {
			return err
		}
		teachers, err := identity.DirectoryTx(tx, identity.DirectoryQuery{Role: "TEACHER"})
		if err != nil {
			return err
		}
		classByCode, classByName, subjectByCode := map[string]Class{}, map[string]Class{}, map[string]Subject{}
		for _, c := range classes {
			classByCode[strings.ToLower(c.Code)] = c
			classByName[strings.ToLower(c.Name)] = c
		}
		for _, sub := range subjects {
			subjectByCode[strings.ToLower(sub.Code)] = sub
		}
		teacherByAccount := map[string]identity.User{}
		for _, u := range teachers {
			teacherByAccount[strings.ToLower(u.AccountName)] = u
		}
		for _, c := range candidates {
			fail := func(message string) {
				out.Errors = append(out.Errors, ImportError{c.Row, c.classCode + " / " + c.subjectCode, message})
			}
			class, ok := classByCode[strings.ToLower(c.classCode)]
			if !ok {
				class, ok = classByName[strings.ToLower(c.classCode)]
			}
			if !ok {
				fail("Không tìm thấy lớp trong năm học của học kỳ")
				continue
			}
			subject, ok := subjectByCode[strings.ToLower(c.subjectCode)]
			if !ok {
				fail("Không tìm thấy mã môn học")
				continue
			}
			in := CourseInput{TermID: term.ID, PrimaryClassID: class.ID, SubjectID: subject.ID, SectionKey: "MAIN", EnrollmentMode: "CLASS_ROSTER"}
			if c.display != "" {
				display := c.display
				in.DisplayNameOverride = &display
			}
			teacherError := ""
			for i, account := range append([]string{c.primary}, c.coTeachers...) {
				if account == "" {
					continue
				}
				u, ok := teacherByAccount[strings.ToLower(account)]
				if !ok || u.Status != "ACTIVE" {
					teacherError = "Không tìm thấy giáo viên đang hoạt động: " + account
					break
				}
				role := "CO_TEACHER"
				if i == 0 {
					role = "PRIMARY_TEACHER"
				}
				in.Teachers = append(in.Teachers, CourseTeacherInput{TeacherID: u.ID, Role: role})
			}
			if teacherError != "" {
				fail(teacherError)
				continue
			}
			savepoint := "course_import_" + strconv.Itoa(c.Row)
			if err := tx.SavePoint(savepoint).Error; err != nil {
				return err
			}
			var rowSetup func(*gorm.DB, identity.Principal, CourseView) error
			if setup != nil {
				row := c.CourseImportRow
				rowSetup = func(tx *gorm.DB, actor identity.Principal, view CourseView) error { return setup(tx, actor, view, row) }
			}
			if _, err := s.createCourseTx(tx, actor, in, rowSetup); err != nil {
				var business *Error
				if !errors.As(err, &business) && !errors.Is(err, gorm.ErrRecordNotFound) {
					return err
				}
				if err := tx.RollbackTo(savepoint).Error; err != nil {
					return err
				}
				message := "Không tìm thấy dữ liệu liên quan"
				if business != nil {
					message = business.Message
				}
				fail(message)
				continue
			}
			out.CreatedCount++
		}
		return nil
	})
	sort.Slice(out.Errors, func(i, j int) bool { return out.Errors[i].Row < out.Errors[j].Row })
	out.FailedCount = len(out.Errors)
	return out, err
}
