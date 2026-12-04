package academic

import (
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"time"
)

type AssignmentContext struct {
	Class   Class
	Subject Subject
	Year    Year
	Term    Term
}

func AssignmentContextTx(tx *gorm.DB, class, subject, term uuid.UUID, mode string, at time.Time) (AssignmentContext, error) {
	var out AssignmentContext
	var e error
	if e = GateTx(tx, false); e != nil {
		return out, e
	}
	out.Class, e = requireClass(tx, class)
	if e != nil {
		return out, e
	}
	out.Subject, e = requireSubject(tx, subject)
	if e != nil {
		return out, e
	}
	if e = tx.Where("id=?", term).Take(&out.Term).Error; e != nil {
		return out, e
	}
	out.Year, e = requireYear(tx, out.Class.AcademicYearID)
	if e != nil {
		return out, e
	}
	if out.Term.AcademicYearID != out.Year.ID {
		return out, invalid("Học kỳ không thuộc năm học của lớp")
	}
	if courseID := WorkCourseID(tx); courseID != uuid.Nil {
		var course Course
		if e = tx.Where("id=?", courseID).Take(&course).Error; e != nil {
			return out, e
		}
		if course.TermID != term || course.PrimaryClassID != class || course.SubjectID != subject {
			return out, invalid("Nội dung không thuộc môn học theo lớp đã chọn")
		}
		if mode != "READ" && (course.Status == "ARCHIVED" || mode != "GRADE" && course.Status == "CLOSED" || mode == "LEARN" && course.Status != "OPEN") {
			return out, conflict("Môn học theo lớp không còn cho phép thao tác này")
		}
	}
	if mode == "READ" {
		return out, nil
	}
	allowed := out.Term.Status == "ACTIVE" || mode == "PLAN" && out.Term.Status == "UPCOMING" || mode == "GRADE" && out.Term.Status == "COMPLETED"
	if !out.Class.IsActive || out.Term.DeletedAt != nil || out.Year.Status == "COMPLETED" || !allowed || mode != "PLAN" && out.Year.Status != "ACTIVE" {
		return out, conflict("Lớp, năm học hoặc học kỳ đã kết thúc/khóa")
	}
	if mode == "LEARN" && (at.Before(out.Term.StartsAt) || !at.Before(out.Term.EndsAt) || at.Before(out.Year.StartsAt) || !at.Before(out.Year.EndsAt)) {
		return out, conflict("Ngoài thời gian học kỳ")
	}
	return out, nil
}

// Historical work still requires the current subject teacher, but not active parents.
func AssignmentHistoryTeacherTx(tx *gorm.DB, p identity.Principal, class, subject uuid.UUID) error {
	if p.User.Role == "ADMIN" {
		return nil
	}
	if p.User.Role != "TEACHER" {
		return identity.ErrForbidden
	}
	return RequireTeacherTx(tx, p.User.ID, class, subject, time.Now().UTC())
}
func AssignmentRosterTx(tx *gorm.DB, class uuid.UUID, at time.Time) ([]Enrollment, []identity.User, error) {
	var rows []Enrollment
	e := tx.Where("class_id=? AND joined_at<=? AND (left_at IS NULL OR left_at>?)", class, at, at).Order("student_id").Find(&rows).Error
	if e != nil {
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
		return []Enrollment{}, []identity.User{}, nil
	}
	us, e := identity.DirectoryTx(tx, identity.DirectoryQuery{IDs: ids, Role: "STUDENT", Active: true})
	return rows, us, e
}
func AssignmentEnrollmentTx(tx *gorm.DB, id uuid.UUID) (Enrollment, error) {
	var row Enrollment
	e := tx.First(&row, "id=?", id).Error
	return row, e
}
