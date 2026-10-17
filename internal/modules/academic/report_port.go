package academic

import (
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"time"
)

// ReportChildrenTx deliberately shares the same redaction and live-link policy
// as the directory; inactive children never contribute private aggregate data.
func ReportChildrenTx(tx *gorm.DB, parent uuid.UUID) ([]identity.User, error) {
	rows, e := childrenTx(tx, parent)
	if e != nil {
		return nil, e
	}
	out := []identity.User{}
	for _, v := range rows {
		if v.Status == "ACTIVE" {
			out = append(out, v)
		}
	}
	return out, nil
}
func ReportStudentTx(tx *gorm.DB, p identity.Principal, id uuid.UUID) (identity.User, error) {
	u, e := requireUser(tx, id, "STUDENT", false)
	if e != nil {
		return u, e
	}
	if p.User.Role != "ADMIN" && p.User.ID != id {
		u = identity.User{ID: u.ID, FullName: u.FullName, AccountName: u.AccountName, AvatarURL: u.AvatarURL, Role: u.Role, Status: u.Status}
	}
	e = ClassProjection(tx, &u)
	return u, e
}

type DashboardScope struct {
	Classes     []Class
	Subjects    []Subject
	Assignments []Assignment
	Enrollments []Enrollment
	Components  []GradeComponent
	Year        *Year
	Term        *Term
}

func DashboardTx(tx *gorm.DB, p identity.Principal, at time.Time) (DashboardScope, error) {
	v := DashboardScope{Classes: []Class{}, Subjects: []Subject{}, Assignments: []Assignment{}, Enrollments: []Enrollment{}, Components: []GradeComponent{}}
	var y Year
	e := tx.Where("status='ACTIVE' AND deleted_at IS NULL").Order("starts_at DESC,id").Take(&y).Error
	if e != nil && e != gorm.ErrRecordNotFound {
		return v, e
	}
	if e == nil {
		v.Year = &y
		var term Term
		e = tx.Where("academic_year_id=? AND status='ACTIVE' AND deleted_at IS NULL", y.ID).Order("display_order,id").Take(&term).Error
		if e != nil && e != gorm.ErrRecordNotFound {
			return v, e
		}
		if e == nil {
			v.Term = &term
		}
	}
	q := tx.Where("is_active AND deleted_at IS NULL")
	if !p.Can("dashboard.view_all") {
		q = q.Where("id IN(SELECT class_id FROM subject_teacher_assignments WHERE teacher_id=? AND is_active AND effective_from<=? AND (effective_to IS NULL OR effective_to>?))", p.User.ID, at, at)
	}
	if e = q.Order("updated_at DESC,id").Find(&v.Classes).Error; e != nil {
		return v, e
	}
	ids := []uuid.UUID{}
	for _, c := range v.Classes {
		ids = append(ids, c.ID)
	}
	if e = tx.Where("is_active AND deleted_at IS NULL").Order("id").Find(&v.Subjects).Error; e != nil {
		return v, e
	}
	if e = tx.Where("is_active AND deleted_at IS NULL").Find(&v.Components).Error; e != nil {
		return v, e
	}
	if len(ids) > 0 {
		q = tx.Where("class_id IN ? AND is_active AND effective_from<=? AND (effective_to IS NULL OR effective_to>?)", ids, at, at)
		if !p.Can("dashboard.view_all") {
			q = q.Where("teacher_id=?", p.User.ID)
		}
		if e = q.Order("class_id,subject_id,id").Find(&v.Assignments).Error; e != nil {
			return v, e
		}
		if e = tx.Where("class_id IN ? AND is_active AND left_at IS NULL AND joined_at<=?", ids, at).Find(&v.Enrollments).Error; e != nil {
			return v, e
		}
	}
	return v, nil
}
