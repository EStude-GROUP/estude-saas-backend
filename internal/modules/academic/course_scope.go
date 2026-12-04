package academic

import (
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func WorkCourseID(tx *gorm.DB) uuid.UUID {
	var raw string
	if tx.Raw(`SELECT coalesce(current_setting('estude.work_course',true),'')`).Scan(&raw).Error != nil {
		return uuid.Nil
	}
	id, _ := uuid.Parse(raw)
	return id
}

func CourseSourceTx(tx *gorm.DB, p identity.Principal, id *uuid.UUID, mode string) error {
	if id == nil || *id == uuid.Nil {
		return nil
	}
	if requested := tenancy.CourseID(tx.Statement.Context); requested != uuid.Nil && requested != *id {
		return gorm.ErrRecordNotFound
	}
	var c Course
	if err := tx.Where("id=?", *id).Take(&c).Error; err != nil {
		return err
	}
	switch p.User.Role {
	case "ADMIN":
	case "TEACHER":
		var n int64
		if err := tx.Model(&CourseTeacher{}).Where("course_offering_id=? AND teacher_id=? AND effective_to IS NULL", c.ID, p.User.ID).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			return gorm.ErrRecordNotFound
		}
	case "STUDENT":
		var n int64
		q := tx.Model(&CourseEnrollment{}).Where("course_offering_id=? AND student_id=?", c.ID, p.User.ID)
		if mode != "HISTORY" {
			q = q.Where("status='ACTIVE' AND EXISTS(SELECT 1 FROM class_student_enrollments en JOIN school_classes cl ON cl.id=en.class_id AND cl.is_active AND cl.deleted_at IS NULL JOIN subjects sub ON sub.id=? AND sub.is_active AND sub.deleted_at IS NULL WHERE en.class_id=? AND en.student_id=course_enrollments.student_id AND en.is_active AND en.left_at IS NULL)", c.SubjectID, c.PrimaryClassID)
			if c.Status != "OPEN" {
				return gorm.ErrRecordNotFound
			}
		}
		if err := q.Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			return gorm.ErrRecordNotFound
		}
	default:
		return identity.ErrForbidden
	}
	if mode == "PLAN" && (c.Status != "DRAFT" && c.Status != "OPEN") || mode == "LEARN" && c.Status != "OPEN" || mode == "GRADE" && c.Status == "ARCHIVED" {
		return conflict("Môn học đã kết thúc hoặc lưu trữ, không cho phép thao tác này")
	}
	return tx.Exec(`SELECT set_config('estude.work_course',?,true)`, c.ID.String()).Error
}

// Legacy class/subject endpoints resolve a unique workspace, preserving links.
// Parallel sections must supply courseOfferingId rather than silently choosing.
func BindCourseTx(tx *gorm.DB, p identity.Principal, class, subject, term uuid.UUID, id *uuid.UUID, mode string) (*uuid.UUID, error) {
	if id == nil {
		if requested := tenancy.CourseID(tx.Statement.Context); requested != uuid.Nil {
			id = &requested
		}
	}
	if id == nil {
		var rows []Course
		q := tx.Where("primary_class_id=? AND subject_id=?", class, subject)
		if term != uuid.Nil {
			q = q.Where("term_id=?", term)
		} else {
			q = q.Where("status IN('DRAFT','OPEN')")
		}
		if p.User.Role == "TEACHER" {
			q = q.Where("EXISTS(SELECT 1 FROM course_teacher_assignments a WHERE a.course_offering_id=course_offerings.id AND a.teacher_id=? AND a.effective_to IS NULL)", p.User.ID)
		}
		if p.User.Role == "STUDENT" {
			q = q.Where("status='OPEN' AND EXISTS(SELECT 1 FROM course_enrollments e WHERE e.course_offering_id=course_offerings.id AND e.student_id=? AND e.status='ACTIVE')", p.User.ID)
		}
		if err := q.Order("id").Limit(2).Find(&rows).Error; err != nil {
			return nil, err
		}
		if len(rows) > 1 {
			return nil, conflict("Có nhiều môn học theo lớp; hãy chọn đúng học kỳ và nhóm")
		}
		if len(rows) == 1 {
			id = &rows[0].ID
		}
	}
	if id == nil {
		return nil, nil
	} // retained unconverted source fixtures / legacy API
	var c Course
	if err := tx.Where("id=? AND primary_class_id=? AND subject_id=?", *id, class, subject).Take(&c).Error; err != nil {
		return nil, err
	}
	if term != uuid.Nil && c.TermID != term {
		return nil, invalid("Học kỳ không thuộc môn học theo lớp đã chọn")
	}
	return id, CourseSourceTx(tx, p, id, mode)
}

func CourseRows(tx *gorm.DB, column string) *gorm.DB {
	if id := WorkCourseID(tx); id != uuid.Nil {
		return tx.Where(column+"=?", id)
	}
	return tx.Where(column + " IS NULL")
}

func courseAssignmentViewTx(tx *gorm.DB, p identity.Principal, c Course, student bool) (AssignmentView, error) {
	var out AssignmentView
	if err := CourseSourceTx(tx, p, &c.ID, "READ"); err != nil {
		return out, err
	}
	if student && c.Status != "OPEN" {
		return out, gorm.ErrRecordNotFound
	}
	v, err := courseViewTx(tx, c)
	if err != nil {
		return out, err
	}
	var primary CourseTeacher
	if err = tx.Where("course_offering_id=? AND role='PRIMARY_TEACHER' AND effective_to IS NULL", c.ID).Take(&primary).Error; err != nil {
		return out, err
	}
	u, err := requireUser(tx, primary.TeacherID, "TEACHER", true)
	if err != nil {
		return out, gorm.ErrRecordNotFound
	}
	out = AssignmentView{Assignment: Assignment{Record: c.Record, ClassID: c.PrimaryClassID, SubjectID: c.SubjectID, TeacherID: primary.TeacherID, EffectiveFrom: primary.EffectiveFrom, IsActive: c.Status == "OPEN"}, Teacher: summary(u), SchoolClass: v.SchoolClass, Subject: v.Subject, CourseOfferingID: &c.ID, Term: &v.Term, CourseStatus: c.Status}
	out.SectionKey, out.DisplayName = c.SectionKey, v.DisplayName
	return out, nil
}

func CourseRosterTx(tx *gorm.DB, rows []Enrollment) ([]Enrollment, error) {
	id := WorkCourseID(tx)
	if id == uuid.Nil {
		return rows, nil
	}
	var enrollments []CourseEnrollment
	if err := tx.Where("course_offering_id=? AND status='ACTIVE'", id).Find(&enrollments).Error; err != nil {
		return nil, err
	}
	allowed := map[uuid.UUID]bool{}
	for _, en := range enrollments {
		allowed[en.StudentID] = true
	}
	out := []Enrollment{}
	for _, en := range rows {
		if allowed[en.StudentID] {
			out = append(out, en)
		}
	}
	return out, nil
}

func CourseStudentTx(tx *gorm.DB, student uuid.UUID) error {
	if id := WorkCourseID(tx); id != uuid.Nil {
		var n int64
		if err := tx.Model(&CourseEnrollment{}).Where("course_offering_id=? AND student_id=? AND status='ACTIVE'", id, student).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			return gorm.ErrRecordNotFound
		}
	}
	return nil
}
