package academic

import (
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ContentContextTx checks current scope in the caller's transaction.
func ContentContextTx(tx *gorm.DB, p identity.Principal, classID, subjectID uuid.UUID, student bool) (AssignmentView, error) {
	var out AssignmentView
	var native *uuid.UUID
	if id := WorkCourseID(tx); id != uuid.Nil {
		native = &id
	}
	bound, bindErr := BindCourseTx(tx, p, classID, subjectID, uuid.Nil, native, "READ")
	if bindErr != nil {
		return out, bindErr
	}
	if bound != nil {
		var c Course
		if e := tx.Where("id=?", *bound).Take(&c).Error; e != nil {
			return out, e
		}
		return courseAssignmentViewTx(tx, p, c, student)
	}
	c, e := requireClass(tx, classID)
	if e != nil {
		return out, e
	}
	sub, e := requireSubject(tx, subjectID)
	if e != nil {
		return out, e
	}
	if !c.IsActive || !sub.IsActive {
		return out, gorm.ErrRecordNotFound
	}
	if student {
		if p.User.Role != "STUDENT" {
			return out, identity.ErrForbidden
		}
		if e = RequireCurrentStudentTx(tx, p.User.ID, classID); e != nil {
			return out, e
		}
	} else if p.User.Role != "ADMIN" {
		if e = RequireCurrentTeacherTx(tx, p.User.ID, classID, subjectID); e != nil {
			return out, e
		}
	}
	var a Assignment
	e = tx.Where("class_id=? AND subject_id=? AND effective_from<=? AND (effective_to IS NULL OR effective_to>?)", classID, subjectID, nowUTC(), nowUTC()).Take(&a).Error
	if e != nil {
		if !student && p.User.Role == "ADMIN" {
			return AssignmentView{SchoolClass: c, Subject: sub}, nil
		}
		return out, e
	}
	if _, e = requireUser(tx, a.TeacherID, "TEACHER", true); e != nil {
		return out, gorm.ErrRecordNotFound
	}
	return assignmentViewTx(tx, a)
}
func ContentCoursesTx(tx *gorm.DB, p identity.Principal, student bool) ([]AssignmentView, error) {
	out := []AssignmentView{}
	var native []Course
	q := tx.Model(&Course{})
	if student {
		q = q.Where("status='OPEN' AND EXISTS(SELECT 1 FROM course_enrollments e WHERE e.course_offering_id=course_offerings.id AND e.student_id=? AND e.status='ACTIVE')", p.User.ID)
	} else if p.User.Role == "TEACHER" {
		q = q.Where("status<>'ARCHIVED' AND EXISTS(SELECT 1 FROM course_teacher_assignments a WHERE a.course_offering_id=course_offerings.id AND a.teacher_id=? AND a.effective_to IS NULL)", p.User.ID)
	}
	if e := q.Order("created_at DESC,id").Find(&native).Error; e != nil {
		return out, e
	}
	for _, c := range native {
		v, e := courseAssignmentViewTx(tx, p, c, student)
		if e == gorm.ErrRecordNotFound {
			continue
		}
		if e != nil {
			return out, e
		}
		out = append(out, v)
	}
	if e := tx.Exec("SELECT set_config('estude.work_course','',true)").Error; e != nil {
		return out, e
	}
	var rows []Assignment
	if e := tx.Where("effective_from<=? AND (effective_to IS NULL OR effective_to>?)", nowUTC(), nowUTC()).Order("class_id,subject_id").Find(&rows).Error; e != nil {
		return out, e
	}
	for _, r := range rows {
		var n int64
		if e := tx.Model(&Course{}).Where("primary_class_id=? AND subject_id=?", r.ClassID, r.SubjectID).Count(&n).Error; e != nil {
			return out, e
		}
		if n > 0 {
			continue
		}
		v, e := ContentContextTx(tx, p, r.ClassID, r.SubjectID, student)
		if e == nil {
			out = append(out, v)
		} else if e != gorm.ErrRecordNotFound {
			return out, e
		}
	}
	return out, nil
}
func ContentCalendarTx(tx *gorm.DB, classID uuid.UUID) (Year, []Term, int64, error) {
	c, e := requireClass(tx, classID)
	if e != nil {
		return Year{}, nil, 0, e
	}
	y, e := requireYear(tx, c.AcademicYearID)
	if e != nil {
		return y, nil, 0, e
	}
	terms := []Term{}
	if e = tx.Where("academic_year_id=? AND deleted_at IS NULL", y.ID).Order("display_order").Find(&terms).Error; e != nil {
		return y, terms, 0, e
	}
	var n int64
	e = tx.Model(&Enrollment{}).Where("class_id=? AND joined_at<=? AND (left_at IS NULL OR left_at>?)", classID, nowUTC(), nowUTC()).Count(&n).Error
	return y, terms, n, e
}
func ContentSubjectTx(tx *gorm.DB, id uuid.UUID) (Subject, error) {
	s, e := requireSubject(tx, id)
	if e == nil && !s.IsActive {
		e = gorm.ErrRecordNotFound
	}
	return s, e
}

func ContentEnrollmentTx(tx *gorm.DB, student, class uuid.UUID) (Enrollment, error) {
	var v Enrollment
	if e := CourseStudentTx(tx, student); e != nil {
		return v, e
	}
	e := tx.Where("student_id=? AND class_id=? AND joined_at<=? AND (left_at IS NULL OR left_at>?)", student, class, nowUTC(), nowUTC()).Take(&v).Error
	return v, e
}
