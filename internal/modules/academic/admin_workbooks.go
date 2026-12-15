package academic

import (
	"bytes"
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
)

const maxImportRows = 2000

type sheetSpec struct {
	Name    string
	Headers []string
	Rows    [][]string
}

// writeWorkbook builds a plain text workbook; every cell is written as a string
// so spreadsheet programs never evaluate user data as a formula.
func writeWorkbook(sheets []sheetSpec) ([]byte, error) {
	book := excelize.NewFile()
	defer book.Close()
	for index, sheet := range sheets {
		if index == 0 {
			if err := book.SetSheetName(book.GetSheetName(0), sheet.Name); err != nil {
				return nil, err
			}
		} else if _, err := book.NewSheet(sheet.Name); err != nil {
			return nil, err
		}
		for r, values := range append([][]string{sheet.Headers}, sheet.Rows...) {
			for c, v := range values {
				cell, _ := excelize.CoordinatesToCellName(c+1, r+1)
				if err := book.SetCellStr(sheet.Name, cell, v); err != nil {
					return nil, err
				}
			}
		}
		last, _ := excelize.ColumnNumberToName(max(1, len(sheet.Headers)))
		if err := book.SetColWidth(sheet.Name, "A", last, 24); err != nil {
			return nil, err
		}
		if err := book.SetPanes(sheet.Name, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"}); err != nil {
			return nil, err
		}
	}
	b, err := book.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

type sheetRow struct {
	Number int
	Values map[string]string
}

// readSheet maps the columns of one sheet by header name. A missing sheet gives
// no rows; formulas are refused.
func readSheet(book *excelize.File, sheet string, columns []string, required []string) ([]sheetRow, error) {
	if index, err := book.GetSheetIndex(sheet); err != nil || index < 0 {
		return nil, nil
	}
	rows, err := book.Rows(sheet)
	if err != nil {
		return nil, invalid("Không đọc được trang " + sheet)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, nil
	}
	headers, err := rows.Columns()
	if err != nil || len(headers) > 100 {
		return nil, invalid("Tiêu đề không hợp lệ")
	}
	plain := func(v string) string { return strings.ReplaceAll(keyword(v), " ", "") }
	position := map[string]int{}
	for i, header := range headers {
		for _, column := range columns {
			if plain(header) == plain(column) {
				position[column] = i
			}
		}
	}
	for _, column := range required {
		if _, ok := position[column]; !ok {
			return nil, invalid("Trang " + sheet + " thiếu cột " + column)
		}
	}
	out := []sheetRow{}
	number := 1
	for rows.Next() {
		number++
		if number > maxImportRows+1 {
			return nil, invalid("Tối đa " + strconv.Itoa(maxImportRows) + " dòng mỗi trang")
		}
		cells, err := rows.Columns(excelize.Options{RawCellValue: true})
		if err != nil || len(cells) > 100 {
			return nil, invalid("Dòng Excel không hợp lệ")
		}
		row, filled := sheetRow{Number: number, Values: map[string]string{}}, false
		for column, i := range position {
			if i >= len(cells) {
				continue
			}
			axis, _ := excelize.CoordinatesToCellName(i+1, number)
			if formula, err := book.GetCellFormula(sheet, axis); err != nil || formula != "" {
				return nil, invalid("Không chấp nhận công thức Excel (trang " + sheet + ", dòng " + strconv.Itoa(number) + ")")
			}
			row.Values[column] = strings.TrimSpace(cells[i])
			filled = filled || row.Values[column] != ""
		}
		if filled {
			out = append(out, row)
		}
	}
	if err = rows.Error(); err != nil {
		return nil, invalid("Không đọc đủ tệp Excel")
	}
	return out, nil
}

func openUpload(data []byte) (*excelize.File, error) {
	if len(data) == 0 || len(data) > 10<<20 {
		return nil, invalid("Tệp Excel tối đa 10 MiB")
	}
	book, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{UnzipSizeLimit: 64 << 20, UnzipXMLSizeLimit: 16 << 20, RawCellValue: true})
	if err != nil {
		return nil, invalid("Không đọc được tệp .xlsx")
	}
	return book, nil
}

func accountMap(tx *gorm.DB, role string) (map[string]identity.User, error) {
	users, err := identity.DirectoryTx(tx, identity.DirectoryQuery{Role: role, Active: true})
	if err != nil {
		return nil, err
	}
	out := map[string]identity.User{}
	for _, u := range users {
		out[strings.ToLower(u.AccountName)] = u
	}
	return out, nil
}

const classSheet, studentSheet = "LOP", "HOC_SINH"

func ClassTemplate() ([]byte, error) {
	return writeWorkbook([]sheetSpec{
		{Name: classSheet, Headers: []string{"CLASS_CODE", "CLASS_NAME", "GRADE_LEVEL", "HOMEROOM_TEACHER"}, Rows: [][]string{{"10A1", "10A1", "Khối 10", "gv.nguyenvana"}}},
		{Name: studentSheet, Headers: []string{"CLASS_CODE", "STUDENT_ACCOUNT"}, Rows: [][]string{{"10A1", "hs.tranvanb"}}},
		{Name: "HUONG_DAN", Headers: []string{"Hướng dẫn"}, Rows: [][]string{
			{"Trang LOP: mỗi dòng một lớp. Mã lớp đã có thì giữ nguyên lớp, không sửa."},
			{"GRADE_LEVEL: tên khối trong danh mục (hoặc để trống)."},
			{"HOMEROOM_TEACHER: tên tài khoản giáo viên chủ nhiệm; chỉ gán khi lớp chưa có."},
			{"Trang HOC_SINH: mã lớp và tên tài khoản học sinh. Học sinh đã thuộc lớp khác trong năm sẽ được báo lỗi."},
			{"Xóa các dòng ví dụ trước khi nhập."},
		}},
	})
}

type ClassImportResult struct {
	ImportResult
	ExistingCount        int `json:"existingCount"`
	StudentsAddedCount   int `json:"studentsAddedCount"`
	StudentsSkippedCount int `json:"studentsSkippedCount"`
}

// ImportClasses creates the classes of one year and puts students into them.
// Every row runs in a savepoint, so a wrong row does not stop the others and
// importing the same file again changes nothing.
func (s *Service) ImportClasses(ctx context.Context, t tenancy.Tenant, p identity.Principal, yearID uuid.UUID, data []byte) (ClassImportResult, error) {
	out := ClassImportResult{ImportResult: ImportResult{Errors: []ImportError{}}}
	book, err := openUpload(data)
	if err != nil {
		return out, err
	}
	defer book.Close()
	classRows, err := readSheet(book, classSheet, []string{"CLASS_CODE", "CLASS_NAME", "GRADE_LEVEL", "HOMEROOM_TEACHER"}, []string{"CLASS_CODE"})
	if err != nil {
		return out, err
	}
	studentRows, err := readSheet(book, studentSheet, []string{"CLASS_CODE", "STUDENT_ACCOUNT"}, []string{"CLASS_CODE", "STUDENT_ACCOUNT"})
	if err != nil {
		return out, err
	}
	out.TotalRows = len(classRows) + len(studentRows)
	if out.TotalRows == 0 {
		return out, invalid("Tệp không có dữ liệu ở trang LOP hoặc HOC_SINH")
	}
	err = s.within(ctx, t, p, true, []string{"classes.create"}, func(tx *gorm.DB, actor identity.Principal) error {
		if actor.User.Role != "ADMIN" || !actor.Can("classes.create") || !actor.Can("classes.assign") {
			return identity.ErrForbidden
		}
		year, err := requireYear(tx, yearID)
		if err != nil {
			return err
		}
		if year.Status == "COMPLETED" {
			return conflict("Năm học đã kết thúc")
		}
		var classes []Class
		var levels []GradeLevel
		if err = tx.Where("academic_year_id=?", year.ID).Find(&classes).Error; err != nil {
			return err
		}
		if err = tx.Where("deleted_at IS NULL").Find(&levels).Error; err != nil {
			return err
		}
		classByCode, levelByName := map[string]Class{}, map[string]uuid.UUID{}
		for _, c := range classes {
			classByCode[strings.ToLower(c.Code)] = c
		}
		for _, level := range levels {
			levelByName[keyword(level.Name)] = level.ID
		}
		teachers, err := accountMap(tx, "TEACHER")
		if err != nil {
			return err
		}
		students, err := accountMap(tx, "STUDENT")
		if err != nil {
			return err
		}
		fail := func(sheet string, row sheetRow, code, message string) {
			out.Errors = append(out.Errors, ImportError{row.Number, sheet + " · " + code, message})
		}
		for _, row := range classRows {
			code, name := row.Values["CLASS_CODE"], row.Values["CLASS_NAME"]
			if name == "" {
				name = code
			}
			var teacher *identity.User
			if account := row.Values["HOMEROOM_TEACHER"]; account != "" {
				u, ok := teachers[strings.ToLower(account)]
				if !ok {
					fail(classSheet, row, code, "Không tìm thấy giáo viên đang hoạt động: "+account)
					continue
				}
				teacher = &u
			}
			var level *uuid.UUID
			if raw := row.Values["GRADE_LEVEL"]; raw != "" {
				id, ok := levelByName[keyword(raw)]
				if !ok {
					id, ok = levelByName[keyword("Khối "+raw)]
				}
				if !ok {
					fail(classSheet, row, code, "Khối không có trong danh mục: "+raw)
					continue
				}
				level = &id
			}
			class, found := classByCode[strings.ToLower(code)]
			if found && class.DeletedAt != nil {
				fail(classSheet, row, code, "Mã lớp thuộc một lớp đã xóa; hãy khôi phục lớp đó")
				continue
			}
			if !found {
				if !textOK(code, 2) || !textOK(name, 2) {
					fail(classSheet, row, code, "Mã và tên lớp tối thiểu 2 ký tự")
					continue
				}
				class = Class{Record: nowRecord(), Live: Live{IsActive: true}, AcademicYearID: year.ID, Code: code, Name: name, Keyword: keyword(code, name), GradeLevelID: level}
				if err = tx.Create(&class).Error; err != nil {
					return err
				}
				if err = audit(tx, actor, class.ID, "class.import"); err != nil {
					return err
				}
				classByCode[strings.ToLower(code)] = class
				out.CreatedCount++
			} else {
				out.ExistingCount++
			}
			if teacher != nil {
				var current int64
				if err = tx.Model(&Homeroom{}).Where("class_id=? AND ended_at IS NULL", class.ID).Count(&current).Error; err != nil {
					return err
				}
				if current == 0 {
					at := nowUTC()
					if err = tx.Create(&Homeroom{Record: nowRecord(), ClassID: class.ID, TeacherID: teacher.ID, AssignedAt: at, IsActive: true}).Error; err != nil {
						return err
					}
					if err = audit(tx, actor, class.ID, "class.homeroom.import"); err != nil {
						return err
					}
				}
			}
		}
		for _, row := range studentRows {
			code, account := row.Values["CLASS_CODE"], row.Values["STUDENT_ACCOUNT"]
			class, ok := classByCode[strings.ToLower(code)]
			if !ok || class.DeletedAt != nil || !class.IsActive {
				fail(studentSheet, row, code, "Không có lớp đang hoạt động với mã này")
				continue
			}
			student, ok := students[strings.ToLower(account)]
			if !ok {
				fail(studentSheet, row, account, "Không tìm thấy học sinh đang hoạt động")
				continue
			}
			var current Enrollment
			err = tx.Where("academic_year_id=? AND student_id=? AND left_at IS NULL", year.ID, student.ID).Take(&current).Error
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			if err == nil {
				if current.ClassID == class.ID {
					out.StudentsSkippedCount++
				} else {
					fail(studentSheet, row, account, "Học sinh đã thuộc lớp khác trong năm học")
				}
				continue
			}
			enrolled := Enrollment{Record: nowRecord(), ClassID: class.ID, AcademicYearID: year.ID, StudentID: student.ID, JoinedAt: nowUTC(), IsActive: true}
			if err = tx.Create(&enrolled).Error; err != nil {
				return err
			}
			if err = syncCourseRosterTx(tx, actor, enrolled); err != nil {
				return err
			}
			if err = auditEvent(tx, actor, enrolled.ID, "class.enrollment.changed", EnrollmentChanged, EnrollmentChangedPayload{AggregateID: enrolled.ID, ClassID: class.ID, AcademicYearID: year.ID, StudentID: student.ID, Revision: 1, JoinedAt: enrolled.JoinedAt}); err != nil {
				return err
			}
			out.StudentsAddedCount++
		}
		out.FailedCount = len(out.Errors)
		return nil
	})
	return out, err
}

const teacherSheet = "PHAN_CONG"

func TeacherAssignmentTemplate() ([]byte, error) {
	return writeWorkbook([]sheetSpec{
		{Name: teacherSheet, Headers: []string{"CLASS_CODE", "SUBJECT_CODE", "PRIMARY_TEACHER"}, Rows: [][]string{{"10A1", "TOAN", "gv.nguyenvana"}}},
		{Name: "HUONG_DAN", Headers: []string{"Hướng dẫn"}, Rows: [][]string{
			{"Phân công cho môn học theo lớp ĐÃ CÓ trong học kỳ đã chọn."},
			{"PRIMARY_TEACHER: một giáo viên phụ trách; khác người hiện tại thì thay thế."},
			{"Mỗi lớp–môn chỉ có một giáo viên. Tệp cũ có CO_TEACHERS phải để trống cột này."},
			{"Ô để trống không làm thay đổi phân công hiện tại. Xóa dòng ví dụ trước khi nhập."},
		}},
	})
}

type TeacherImportResult struct {
	TotalRows     int           `json:"totalRows"`
	AssignedCount int           `json:"assignedCount"`
	SkippedCount  int           `json:"skippedCount"`
	Errors        []ImportError `json:"errors"`
}

// ImportTeachers assigns teachers to the existing courses of one term. A row is
// applied completely or not at all.
func (s *Service) ImportTeachers(ctx context.Context, t tenancy.Tenant, p identity.Principal, termID uuid.UUID, data []byte) (TeacherImportResult, error) {
	out := TeacherImportResult{Errors: []ImportError{}}
	book, err := openUpload(data)
	if err != nil {
		return out, err
	}
	defer book.Close()
	rows, err := readSheet(book, teacherSheet, []string{"CLASS_CODE", "SUBJECT_CODE", "PRIMARY_TEACHER", "CO_TEACHERS"}, []string{"CLASS_CODE", "SUBJECT_CODE"})
	if err != nil {
		return out, err
	}
	if len(rows) == 0 {
		return out, invalid("Tệp không có dữ liệu ở trang PHAN_CONG")
	}
	out.TotalRows = len(rows)
	err = s.within(ctx, t, p, true, []string{"course_offerings.assign"}, func(tx *gorm.DB, actor identity.Principal) error {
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
			return conflict("Không phân công cho học kỳ đã kết thúc hoặc khóa")
		}
		teachers, err := accountMap(tx, "TEACHER")
		if err != nil {
			return err
		}
		for _, row := range rows {
			classCode, subjectCode := row.Values["CLASS_CODE"], row.Values["SUBJECT_CODE"]
			label := classCode + " / " + subjectCode
			if strings.TrimSpace(row.Values["CO_TEACHERS"]) != "" {
				out.Errors = append(out.Errors, ImportError{row.Number, label, "Mỗi lớp–môn chỉ có một giáo viên. Hãy để trống cột CO_TEACHERS"})
				continue
			}
			var courses []Course
			if err := tx.Where(`term_id=? AND status<>'ARCHIVED'
 AND primary_class_id IN(SELECT id FROM school_classes WHERE academic_year_id=? AND lower(code)=lower(?))
 AND subject_id IN(SELECT id FROM subjects WHERE lower(code)=lower(?) AND deleted_at IS NULL)`, term.ID, term.AcademicYearID, classCode, subjectCode).Find(&courses).Error; err != nil {
				return err
			}
			if len(courses) != 1 {
				message := "Không có môn học này của lớp trong học kỳ"
				if len(courses) > 1 {
					message = "Lớp có nhiều nhóm của môn này; hãy phân công trên màn hình"
				}
				out.Errors = append(out.Errors, ImportError{row.Number, label, message})
				continue
			}
			course := courses[0]
			changes := 0
			err := tx.Transaction(func(inner *gorm.DB) error {
				var current []CourseTeacher
				if err := inner.Where("course_offering_id=? AND effective_to IS NULL", course.ID).Find(&current).Error; err != nil {
					return err
				}
				roles := map[uuid.UUID]string{}
				for _, c := range current {
					roles[c.TeacherID] = c.Role
				}
				apply := func(account, action, role string) error {
					u, ok := teachers[strings.ToLower(account)]
					if !ok {
						return invalid("Không tìm thấy giáo viên đang hoạt động: " + account)
					}
					if action == "primary" && len(current) == 1 && roles[u.ID] == "PRIMARY_TEACHER" {
						return nil
					}
					if action == "teacher" && roles[u.ID] != "" {
						return nil
					}
					if _, err := courseTeacherTx(inner, actor, course, uuid.Nil, action, CourseChange{TeacherID: u.ID, Role: role}, nowUTC()); err != nil {
						return err
					}
					roles[u.ID] = role
					changes++
					return nil
				}
				if primary := row.Values["PRIMARY_TEACHER"]; primary != "" {
					if err := apply(primary, "primary", "PRIMARY_TEACHER"); err != nil {
						return err
					}
				}
				if changes == 0 {
					return nil
				}
				return inner.Model(&Course{}).Where("id=?", course.ID).Updates(map[string]any{"revision": gorm.Expr("revision+1"), "updated_at": nowUTC()}).Error
			})
			if err != nil {
				message, ok := businessMessage(err)
				if !ok {
					return err
				}
				out.Errors = append(out.Errors, ImportError{row.Number, label, message})
				continue
			}
			if changes == 0 {
				out.SkippedCount++
			} else {
				out.AssignedCount++
			}
		}
		return nil
	})
	return out, err
}

// ExportClasses lists the classes of the school (optionally one year or grade
// level) with their homeroom teacher and current student count.
func (s *Service) ExportClasses(ctx context.Context, t tenancy.Tenant, p identity.Principal, yearID, gradeLevelID *uuid.UUID) ([]byte, error) {
	rows := [][]string{}
	err := s.within(ctx, t, p, false, []string{"classes.read"}, func(tx *gorm.DB, actor identity.Principal) error {
		if actor.User.Role != "ADMIN" {
			return identity.ErrForbidden
		}
		var found []struct {
			Code, Name, Year, Grade, Teacher, Account string
			IsActive                                  bool
			Students                                  int
		}
		query := `SELECT c.code,c.name,y.name AS year,coalesce(g.name,'') AS grade,coalesce(u.full_name,'') AS teacher,coalesce(u.account_name,'') AS account,c.is_active,
 (SELECT count(*) FROM class_student_enrollments e WHERE e.class_id=c.id AND e.left_at IS NULL) AS students
 FROM school_classes c JOIN academic_years y ON y.id=c.academic_year_id
 LEFT JOIN grade_levels g ON g.id=c.grade_level_id
 LEFT JOIN class_teacher_assignments h ON h.class_id=c.id AND h.ended_at IS NULL
 LEFT JOIN users u ON u.id=h.teacher_id
 WHERE c.deleted_at IS NULL`
		args := []any{}
		if yearID != nil {
			query += " AND c.academic_year_id=?"
			args = append(args, *yearID)
		}
		if gradeLevelID != nil {
			query += " AND c.grade_level_id=?"
			args = append(args, *gradeLevelID)
		}
		if err := tx.Raw(query+" ORDER BY y.starts_at DESC,c.code,c.id", args...).Scan(&found).Error; err != nil {
			return err
		}
		for _, v := range found {
			state := "Đang hoạt động"
			if !v.IsActive {
				state = "Ngừng hoạt động"
			}
			rows = append(rows, []string{v.Code, v.Name, v.Grade, v.Year, v.Teacher, v.Account, strconv.Itoa(v.Students), state})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return writeWorkbook([]sheetSpec{{Name: "LOP", Headers: []string{"Mã lớp", "Tên lớp", "Khối", "Năm học", "Giáo viên chủ nhiệm", "Tài khoản GVCN", "Sĩ số", "Trạng thái"}, Rows: rows}})
}

// ExportCourses writes every course matching the list filter.
func (s *Service) ExportCourses(ctx context.Context, t tenancy.Tenant, p identity.Principal, f CourseFilter) ([]byte, error) {
	f.Offset, f.Limit = 0, maxCoursePageLimit
	status := map[string]string{"DRAFT": "Bản nháp", "OPEN": "Đang giảng dạy", "CLOSED": "Đã kết thúc", "ARCHIVED": "Lưu trữ"}
	names := map[uuid.UUID]identity.User{}
	if err := s.within(ctx, t, p, false, []string{"course_offerings.read"}, func(tx *gorm.DB, actor identity.Principal) error {
		users, err := identity.DirectoryTx(tx, identity.DirectoryQuery{Role: "TEACHER"})
		for _, u := range users {
			names[u.ID] = u
		}
		return err
	}); err != nil {
		return nil, err
	}
	rows := [][]string{}
	for {
		page, err := s.CoursePage(ctx, t, p, f)
		if err != nil {
			return nil, err
		}
		for _, c := range page.Items {
			teacher := courseTeacherExportLabel(c.ActiveTeachers, names)
			state := status[c.Status]
			if c.Cancelled {
				state = "Đã hủy"
			}
			rows = append(rows, []string{c.DisplayName, c.SchoolClass.Code, c.Subject.Code, c.AcademicYear.Name, c.Term.Name, teacher, strconv.FormatInt(c.ActiveStudentCount, 10), state})
		}
		f.Offset += len(page.Items)
		if len(page.Items) == 0 || int64(f.Offset) >= page.Total {
			break
		}
		if f.Offset > 20000 {
			return nil, invalid("Quá nhiều môn học; hãy lọc theo năm học hoặc học kỳ")
		}
	}
	return writeWorkbook([]sheetSpec{{Name: "MON_HOC", Headers: []string{"Tên môn học theo lớp", "Mã lớp", "Mã môn", "Năm học", "Học kỳ", "Giáo viên phụ trách", "Số học sinh", "Trạng thái"}, Rows: rows}})
}

func courseTeacherExportLabel(teachers []CourseTeacher, names map[uuid.UUID]identity.User) string {
	if len(teachers) == 0 {
		return ""
	}
	// Legacy assignments need explicit review, as in the editor. Export must
	// not silently select or promote one of the teachers.
	if len(teachers) != 1 || teachers[0].Role != "PRIMARY_TEACHER" {
		return "Cần rà soát phân công"
	}
	u, ok := names[teachers[0].TeacherID]
	if !ok {
		return "Cần rà soát phân công"
	}
	return u.FullName + " (" + u.AccountName + ")"
}
