package academic

import (
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"time"
)

func GradebookContextTx(tx *gorm.DB, p identity.Principal, class, subject, term uuid.UUID, mode string) (AssignmentContext, error) {
	var c AssignmentContext
	if p.User.Role != "ADMIN" && p.User.Role != "TEACHER" {
		return c, identity.ErrForbidden
	}
	if p.User.Role == "TEACHER" {
		if e := RequireTeacherTx(tx, p.User.ID, class, subject, time.Now().UTC()); e != nil {
			return c, e
		}
	}
	return AssignmentContextTx(tx, class, subject, term, mode, time.Now().UTC())
}
func GradebookEnrollmentTx(tx *gorm.DB, class, student uuid.UUID, current bool) error {
	if current {
		if e := CourseStudentTx(tx, student); e != nil {
			return e
		}
	}
	q := tx.Model(&Enrollment{}).Where("class_id=? AND student_id=?", class, student)
	if current {
		q = q.Where("is_active AND left_at IS NULL")
	}
	var n int64
	if e := q.Count(&n).Error; e != nil {
		return e
	}
	if n == 0 {
		return invalid("Học sinh không thuộc lịch sử lớp hợp lệ")
	}
	_, e := requireUser(tx, student, "STUDENT", false)
	return e
}

type StudentHistory struct {
	Enrollments []Enrollment
	Classes     []Class
	Years       []Year
	Terms       []Term
	Subjects    []Subject
	Assignments []Assignment
	Permitted   []AcademicScope
	All         bool
}

func StudentGradeHistoryTx(tx *gorm.DB, p identity.Principal, student uuid.UUID) (StudentHistory, error) {
	out := StudentHistory{Enrollments: []Enrollment{}, Classes: []Class{}, Years: []Year{}, Terms: []Term{}, Subjects: []Subject{}, Assignments: []Assignment{}, Permitted: []AcademicScope{}}
	if _, e := requireUser(tx, student, "STUDENT", false); e != nil {
		return out, e
	}
	switch p.User.Role {
	case "ADMIN":
		out.All = true
	case "STUDENT":
		if p.User.ID != student {
			return out, identity.ErrForbidden
		}
		out.All = true
	case "PARENT":
		if e := RequireParentTx(tx, p.User.ID, student); e != nil {
			return out, identity.ErrForbidden
		}
		out.All = true
	case "TEACHER":
		var assignments []Assignment
		if e := tx.Where("teacher_id=? AND is_active AND effective_from<=? AND (effective_to IS NULL OR effective_to>?)", p.User.ID, time.Now().UTC(), time.Now().UTC()).Find(&assignments).Error; e != nil {
			return out, e
		}
		for _, a := range assignments {
			out.Permitted = append(out.Permitted, AcademicScope{ClassID: a.ClassID, SubjectID: a.SubjectID})
		}
		var courses []Course
		if e := tx.Where("EXISTS(SELECT 1 FROM course_teacher_assignments a WHERE a.course_offering_id=course_offerings.id AND a.teacher_id=? AND a.effective_to IS NULL) AND EXISTS(SELECT 1 FROM course_enrollments en WHERE en.course_offering_id=course_offerings.id AND en.student_id=?)", p.User.ID, student).Find(&courses).Error; e != nil {
			return out, e
		}
		for _, c := range courses {
			out.Permitted = append(out.Permitted, AcademicScope{ClassID: c.PrimaryClassID, SubjectID: c.SubjectID})
		}
		var home []Homeroom
		if e := tx.Where("teacher_id=? AND is_active AND ended_at IS NULL", p.User.ID).Find(&home).Error; e != nil {
			return out, e
		}
		for _, h := range home {
			out.Permitted = append(out.Permitted, AcademicScope{ClassID: h.ClassID})
		}
	default:
		return out, identity.ErrForbidden
	}

	if p.User.Role == "TEACHER" {
		current := []Enrollment{}
		if e := tx.Where("student_id=? AND is_active AND left_at IS NULL", student).Find(&current).Error; e != nil {
			return out, e
		}
		allowed := []AcademicScope{}
		for _, scope := range out.Permitted {
			for _, en := range current {
				if en.ClassID == scope.ClassID {
					allowed = append(allowed, scope)
					break
				}
			}
		}
		out.Permitted = allowed
		if len(allowed) == 0 {
			return out, identity.ErrForbidden
		}
	}
	if e := tx.Where("student_id=?", student).Order("joined_at DESC,id").Find(&out.Enrollments).Error; e != nil {
		return out, e
	}
	ids := []uuid.UUID{}
	for _, en := range out.Enrollments {
		if out.All || out.Allows(en.ClassID, uuid.Nil) {
			ids = append(ids, en.ClassID)
		}
	}
	if !out.All && len(ids) == 0 {
		return out, identity.ErrForbidden
	}
	if len(ids) == 0 {
		return out, nil
	}
	if e := tx.Where("id IN ?", ids).Order("id").Find(&out.Classes).Error; e != nil {
		return out, e
	}
	years := []uuid.UUID{}
	for _, c := range out.Classes {
		years = append(years, c.AcademicYearID)
	}
	if e := tx.Where("id IN ?", years).Order("starts_at DESC,id").Find(&out.Years).Error; e != nil {
		return out, e
	}
	if e := tx.Where("academic_year_id IN ?", years).Order("display_order,id").Find(&out.Terms).Error; e != nil {
		return out, e
	}
	if e := tx.Where("class_id IN ?", ids).Find(&out.Assignments).Error; e != nil {
		return out, e
	}
	if e := tx.Order("id").Find(&out.Subjects).Error; e != nil {
		return out, e
	}
	return out, nil
}
func (h StudentHistory) Allows(class, subject uuid.UUID) bool {
	if h.All {
		return true
	}
	for _, s := range h.Permitted {
		if s.ClassID == class && (subject == uuid.Nil || s.SubjectID == uuid.Nil || s.SubjectID == subject) {
			return true
		}
	}
	return false
}

func GradebookRosterTx(tx *gorm.DB, class uuid.UUID) ([]Enrollment, []identity.User, error) {
	rows := []Enrollment{}
	if e := tx.Where("class_id=?", class).Order("student_id,joined_at DESC").Find(&rows).Error; e != nil {
		return nil, nil, e
	}
	var filterErr error
	rows, filterErr = CourseRosterTx(tx, rows)
	if filterErr != nil {
		return nil, nil, filterErr
	}
	ids := []uuid.UUID{}
	for _, r := range rows {
		ids = append(ids, r.StudentID)
	}
	if len(ids) == 0 {
		return rows, []identity.User{}, nil
	}
	users, e := identity.DirectoryTx(tx, identity.DirectoryQuery{IDs: ids, Role: "STUDENT"})
	return rows, users, e
}

func ProgressWritableTx(tx *gorm.DB, class uuid.UUID, at time.Time) error {
	c, e := requireClass(tx, class)
	if e != nil {
		return e
	}
	y, e := requireYear(tx, c.AcademicYearID)
	if e != nil {
		return e
	}
	if y.Status != "ACTIVE" || !c.IsActive {
		return conflict("Năm học hoặc lớp đã kết thúc")
	}
	var n int64
	if e = tx.Model(&Term{}).Where("academic_year_id=? AND status='ACTIVE' AND starts_at<=? AND ends_at>? AND deleted_at IS NULL", y.ID, at, at).Count(&n).Error; e != nil {
		return e
	}
	if n == 0 {
		return conflict("Không có học kỳ đang mở")
	}
	return nil
}
