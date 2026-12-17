package academic

import (
	"context"
	"strings"

	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Filter struct {
	YearID, SubjectID, ClassID, TeacherID *uuid.UUID
	Search                                string
	IncludeInactive                       bool
	Limit, Offset                         int
}
type SubjectInput struct {
	Code            *string                 `json:"code"`
	Name            *string                 `json:"name"`
	VietnameseName  *string                 `json:"vietnameseName"`
	Description     *string                 `json:"description"`
	IsActive        *bool                   `json:"isActive"`
	GradebookPolicy *SubjectGradebookPolicy `json:"gradebookPolicy"`
}
type ClassInput struct {
	AcademicYearID *uuid.UUID `json:"academicYearId"`
	Code           *string    `json:"code"`
	Name           *string    `json:"name"`
	IsActive       *bool      `json:"isActive"`
	// GradeLevelID keeps the current value when omitted; the nil UUID clears it.
	GradeLevelID *uuid.UUID `json:"gradeLevelId"`
}
type GradeInput struct {
	SubjectID                      *uuid.UUID `json:"subjectId"`
	Code                           *string    `json:"code"`
	Name                           *string    `json:"name"`
	RequiredColumns                *int       `json:"requiredColumns"`
	Weight                         *float64   `json:"weight"`
	TeacherCanConfigureCalculation *bool      `json:"teacherCanConfigureCalculation"`
	SortOrder                      *int       `json:"sortOrder"`
	IsActive                       *bool      `json:"isActive"`
}

func (s *Service) Subjects(ctx context.Context, t tenancy.Tenant, p identity.Principal, f Filter) ([]Subject, error) {
	out := []Subject{}
	e := s.within(ctx, t, p, false, []string{"subjects.read", "reference.read", "study.create"}, func(tx *gorm.DB, _ identity.Principal) error {
		q := tx.Model(&Subject{}).Where("deleted_at IS NULL")
		if !f.IncludeInactive {
			q = q.Where("is_active")
		}
		if f.Search != "" {
			q = q.Where("keyword LIKE ?", "%"+keyword(f.Search)+"%")
		}
		if f.Limit > 0 {
			q = q.Limit(f.Limit)
		}
		if err := q.Order("name,id").Find(&out).Error; err != nil {
			return err
		}
		return subjectAvailabilityTx(tx, out)
	})
	return out, e
}

const subjectPendingTerms = "Chỉ được tắt môn học khi tất cả học kỳ liên quan đã hoàn tất hoặc khóa"

// Called under the academic gate shared with term changes and teacher assignment.
// Legacy assignments without a course use the class's academic calendar.
func subjectAvailabilityTx(tx *gorm.DB, rows []Subject) error {
	if len(rows) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(rows))
	for i := range rows {
		ids[i] = rows[i].ID
	}
	var blocked []uuid.UUID
	err := tx.Raw(`SELECT DISTINCT subject_id FROM (
        SELECT c.subject_id FROM course_offerings c JOIN terms t ON t.id=c.term_id
        WHERE c.subject_id IN ? AND t.status NOT IN ('COMPLETED','LOCKED')
        UNION
        SELECT a.subject_id FROM subject_teacher_assignments a
        JOIN school_classes cl ON cl.id=a.class_id JOIN academic_years y ON y.id=cl.academic_year_id
        LEFT JOIN terms t ON t.academic_year_id=cl.academic_year_id AND t.deleted_at IS NULL
        WHERE a.subject_id IN ? AND a.effective_to IS NULL
          AND NOT EXISTS (SELECT 1 FROM course_offerings c WHERE c.subject_id=a.subject_id AND c.primary_class_id=a.class_id)
          AND (t.status NOT IN ('COMPLETED','LOCKED') OR t.id IS NULL AND y.status<>'COMPLETED')
    ) pending`, ids, ids).Scan(&blocked).Error
	if err != nil {
		return err
	}
	pending := make(map[uuid.UUID]bool, len(blocked))
	for _, id := range blocked {
		pending[id] = true
	}
	for i := range rows {
		allowed := !pending[rows[i].ID]
		rows[i].CanDeactivate = &allowed
		if !allowed {
			rows[i].DeactivationBlockedReason = subjectPendingTerms
		}
	}
	return nil
}

func assignableSubjectTx(tx *gorm.DB, id uuid.UUID) error {
	subject, err := requireSubject(tx, id)
	if err != nil {
		return err
	}
	if !subject.IsActive {
		return conflict("Môn học không hoạt động; không được phân công thêm giáo viên")
	}
	return nil
}

func (s *Service) SaveSubject(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, in SubjectInput, remove bool) (Subject, error) {
	var out Subject
	perm := "subjects.update"
	if id == uuid.Nil {
		perm = "subjects.create"
	}
	if remove {
		perm = "subjects.delete"
	}
	e := s.within(ctx, t, p, true, []string{perm}, func(tx *gorm.DB, actor identity.Principal) error {
		create := id == uuid.Nil
		if create {
			out = Subject{Record: nowRecord(), Live: Live{IsActive: true}, CreatedByID: &actor.User.ID, GradebookPolicy: DefaultSubjectGradebookPolicy()}
			if in.IsActive != nil {
				return invalid("Dùng API cập nhật để ngừng hoạt động môn")
			}
		} else {
			var e error
			out, e = requireSubject(tx, id)
			if e != nil {
				return e
			}
		}
		if remove {
			return conflict("Không được xóa môn học. Hãy thay đổi trạng thái hoạt động")
		}
		if in.IsActive != nil && !*in.IsActive && out.IsActive {
			available := []Subject{out}
			if err := subjectAvailabilityTx(tx, available); err != nil {
				return err
			}
			if !*available[0].CanDeactivate {
				return conflict(available[0].DeactivationBlockedReason)
			}
		}
		if in.Code != nil {
			out.Code = strings.TrimSpace(*in.Code)
		}
		if in.Name != nil {
			out.Name = strings.TrimSpace(*in.Name)
		}
		if in.VietnameseName != nil {
			out.VietnameseName = strings.TrimSpace(*in.VietnameseName)
		}
		if create && in.VietnameseName == nil {
			out.VietnameseName = out.Name
		}
		if in.Description != nil {
			out.Description = strings.TrimSpace(*in.Description)
		}
		if in.GradebookPolicy != nil {
			if err := in.GradebookPolicy.validate(); err != nil {
				return err
			}
			out.GradebookPolicy = *in.GradebookPolicy
		}
		if in.IsActive != nil {
			out.IsActive = *in.IsActive
		}
		if !textOK(out.Code, 2) || !textOK(out.Name, 2) || !textOK(out.VietnameseName, 2) || len(out.Description) > 20000 {
			return invalid("Mã và tên môn học tối thiểu 2 ký tự")
		}
		var n int64
		if e := tx.Model(&Subject{}).Where("lower(code)=lower(?) AND id<>?", out.Code, out.ID).Count(&n).Error; e != nil {
			return e
		}
		if n > 0 {
			return conflict("Mã môn học đã tồn tại")
		}
		out.Keyword = keyword(out.Code, out.Name, out.VietnameseName, out.Description)
		out.UpdatedAt = nowUTC()
		if e := tx.Save(&out).Error; e != nil {
			return e
		}
		return audit(tx, actor, out.ID, "subject.save")
	})
	return out, e
}
func (s *Service) Classes(ctx context.Context, t tenancy.Tenant, p identity.Principal, f Filter) ([]Class, error) {
	out := []Class{}
	e := s.within(ctx, t, p, false, []string{"classes.read", "reference.read"}, func(tx *gorm.DB, _ identity.Principal) error {
		q := tx.Where("deleted_at IS NULL")
		if !f.IncludeInactive {
			q = q.Where("is_active")
		}
		if f.YearID != nil {
			q = q.Where("academic_year_id=?", *f.YearID)
		}
		if f.Search != "" {
			q = q.Where("keyword LIKE ?", "%"+keyword(f.Search)+"%")
		}
		if f.Limit > 0 {
			q = q.Limit(f.Limit)
		}
		return q.Order("code,id").Find(&out).Error
	})
	return out, e
}
func (s *Service) SaveClass(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, in ClassInput, remove bool) (Class, error) {
	var out Class
	perm := "classes.update"
	if id == uuid.Nil {
		perm = "classes.create"
	}
	if remove {
		perm = "classes.delete"
	}
	e := s.within(ctx, t, p, true, []string{perm}, func(tx *gorm.DB, actor identity.Principal) error {
		if id == uuid.Nil {
			out = Class{Record: nowRecord(), Live: Live{IsActive: true}}
			if in.AcademicYearID == nil {
				return invalid("Thiếu năm học")
			}
			out.AcademicYearID = *in.AcademicYearID
		} else {
			var e error
			out, e = requireClass(tx, id)
			if e != nil {
				return e
			}
		}
		if in.AcademicYearID != nil && *in.AcademicYearID != out.AcademicYearID {
			return invalid("Không chuyển lớp sang năm học khác")
		}
		if _, e := requireYear(tx, out.AcademicYearID); e != nil {
			return e
		}
		if remove || in.IsActive != nil && !*in.IsActive {
			var n int64
			if e := tx.Table("course_offerings").Where("primary_class_id=?", out.ID).Count(&n).Error; e != nil {
				return e
			}
			if n > 0 {
				return conflict("Lớp đã có Course; không được xóa hoặc ngừng hoạt động")
			}
		}
		if remove {
			at := nowUTC()
			out.DeletedAt = &at
			out.IsActive = false
		} else {
			if in.Code != nil {
				out.Code = strings.TrimSpace(*in.Code)
			}
			if in.Name != nil {
				out.Name = strings.TrimSpace(*in.Name)
			}
			if in.IsActive != nil {
				out.IsActive = *in.IsActive
			}
			if !textOK(out.Code, 2) || !textOK(out.Name, 2) {
				return invalid("Mã và tên lớp tối thiểu 2 ký tự")
			}
			out.Keyword = keyword(out.Code, out.Name)
			if in.GradeLevelID != nil {
				if *in.GradeLevelID == uuid.Nil {
					out.GradeLevelID = nil
				} else {
					var n int64
					if e := tx.Model(&GradeLevel{}).Where("id=? AND deleted_at IS NULL", *in.GradeLevelID).Count(&n).Error; e != nil {
						return e
					}
					if n == 0 {
						return invalid("Khối không tồn tại")
					}
					out.GradeLevelID = in.GradeLevelID
				}
			}
		}
		out.UpdatedAt = nowUTC()
		if e := tx.Save(&out).Error; e != nil {
			return e
		}
		return audit(tx, actor, out.ID, "class.save")
	})
	return out, e
}
func (s *Service) Grades(ctx context.Context, t tenancy.Tenant, p identity.Principal, f Filter) ([]GradeComponent, error) {
	out := []GradeComponent{}
	e := s.within(ctx, t, p, false, []string{"academic.read", "reference.read"}, func(tx *gorm.DB, _ identity.Principal) error {
		q := tx.Where("deleted_at IS NULL")
		if !f.IncludeInactive {
			q = q.Where("is_active")
		}
		if f.SubjectID != nil {
			q = q.Where("subject_id=?", *f.SubjectID)
		}
		return q.Order("sort_order,created_at,id").Find(&out).Error
	})
	return out, e
}
func validateGrade(v GradeComponent) error {
	if !textOK(v.Name, 2) || v.SortOrder < 0 || v.TeacherCanConfigureCalculation {
		return invalid("Cấu hình thành phần điểm THPT không hợp lệ")
	}
	switch v.Code {
	case "TX":
		if v.Weight == 1 && (v.RequiredColumns == 2 || v.RequiredColumns == 3 || v.RequiredColumns == 4) {
			return nil
		}
	case "GK":
		if v.Weight == 2 && v.RequiredColumns == 1 {
			return nil
		}
	case "CK":
		if v.Weight == 3 && v.RequiredColumns == 1 {
			return nil
		}
	}
	return invalid("Chỉ hỗ trợ TX hệ số 1 (2–4 cột), GK hệ số 2 (1 cột), CK hệ số 3 (1 cột)")
}
func (s *Service) SaveGrade(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, in GradeInput, remove bool) (GradeComponent, error) {
	var out GradeComponent
	perm := "academic.update"
	if id == uuid.Nil {
		perm = "academic.create"
	}
	if remove {
		perm = "academic.delete"
	}
	e := s.within(ctx, t, p, true, []string{perm}, func(tx *gorm.DB, actor identity.Principal) error {
		if id == uuid.Nil {
			out = GradeComponent{Record: nowRecord(), Live: Live{IsActive: true}}
			if in.SubjectID == nil {
				return invalid("Thiếu môn học")
			}
			out.SubjectID = *in.SubjectID
		} else {
			if e := tx.Where("id=? AND deleted_at IS NULL", id).Take(&out).Error; e != nil {
				return e
			}
			if in.SubjectID != nil && *in.SubjectID != out.SubjectID {
				return invalid("Không chuyển thành phần điểm sang môn khác")
			}
		}
		if _, e := requireSubject(tx, out.SubjectID); e != nil {
			return e
		}
		if remove {
			at := nowUTC()
			out.IsActive = false
			out.DeletedAt = &at
		} else {
			if in.Code != nil {
				out.Code = strings.ToUpper(strings.TrimSpace(*in.Code))
			}
			if in.Name != nil {
				out.Name = strings.TrimSpace(*in.Name)
			}
			if in.Weight != nil {
				out.Weight = *in.Weight
			}
			if in.RequiredColumns != nil {
				out.RequiredColumns = *in.RequiredColumns
			}
			if in.SortOrder != nil {
				out.SortOrder = *in.SortOrder
			}
			if in.IsActive != nil {
				out.IsActive = *in.IsActive
			}
			if in.TeacherCanConfigureCalculation != nil {
				out.TeacherCanConfigureCalculation = *in.TeacherCanConfigureCalculation
			}
			if e := validateGrade(out); e != nil {
				return e
			}
		}
		out.UpdatedAt = nowUTC()
		if e := tx.Save(&out).Error; e != nil {
			return e
		}
		return audit(tx, actor, out.ID, "grade_component.save")
	})
	return out, e
}
func (s *Service) ValidateGrades(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) (map[string]any, error) {
	e := s.within(ctx, t, p, false, []string{"academic.update"}, func(tx *gorm.DB, _ identity.Principal) error {
		if _, e := requireSubject(tx, id); e != nil {
			return e
		}
		var rows []GradeComponent
		if e := tx.Where("subject_id=? AND is_active AND deleted_at IS NULL", id).Find(&rows).Error; e != nil {
			return e
		}
		if len(rows) != 3 {
			return invalid("Cần đủ ba thành phần TX, GK, CK đang hoạt động")
		}
		for _, v := range rows {
			if e := validateGrade(v); e != nil {
				return e
			}
		}
		return nil
	})
	return map[string]any{"subjectId": id, "totalWeight": 6, "valid": e == nil}, e
}
