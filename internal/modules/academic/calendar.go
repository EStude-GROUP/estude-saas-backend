package academic

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Dates struct {
	StartsAt string `json:"startsAt"`
	EndsAt   string `json:"endsAt"`
}
type YearInput struct {
	Name     *string `json:"name"`
	StartsAt *string `json:"startsAt"`
	EndsAt   *string `json:"endsAt"`
	IsActive *bool   `json:"isActive"`
	Status   *string `json:"status"`
	Terms    []Dates `json:"terms,omitempty"`
}
type TermInput struct {
	AcademicYearID *uuid.UUID `json:"academicYearId"`
	Name           *string    `json:"name"`
	StartsAt       *string    `json:"startsAt"`
	EndsAt         *string    `json:"endsAt"`
	DisplayOrder   *int       `json:"displayOrder"`
	IsActive       *bool      `json:"isActive"`
	Status         *string    `json:"status"`
}

func Date(value string, end bool) (time.Time, error) {
	if len(value) == 10 {
		t, e := time.ParseInLocation("2006-01-02", value, time.FixedZone("Asia/Ho_Chi_Minh", 7*3600))
		if e != nil {
			return t, invalid("Ngày học không tồn tại")
		}
		if end {
			t = t.AddDate(0, 0, 1)
		}
		return t.UTC(), nil
	}
	t, e := time.Parse(time.RFC3339Nano, value)
	if e != nil {
		return t, invalid("Ngày học không hợp lệ")
	}
	return t.UTC(), nil
}
func setDates(start, end *string, a, b *time.Time) error {
	var e error
	if start != nil {
		*a, e = Date(*start, false)
		if e != nil {
			return e
		}
	}
	if end != nil {
		*b, e = Date(*end, true)
		if e != nil {
			return e
		}
	}
	if a.IsZero() || b.IsZero() || !b.After(*a) {
		return invalid("Khoảng thời gian học không hợp lệ")
	}
	return nil
}
func state(current string, status *string, active *bool) string {
	if status != nil {
		return *status
	}
	if active != nil {
		if *active {
			return "ACTIVE"
		}
		return "COMPLETED"
	}
	return current
}
func (s *Service) Years(ctx context.Context, t tenancy.Tenant, p identity.Principal) ([]Year, error) {
	out := []Year{}
	e := s.within(ctx, t, p, false, []string{"academic.read", "reference.read"}, func(tx *gorm.DB, _ identity.Principal) error {
		return tx.Where("deleted_at IS NULL").Order("status, starts_at DESC,id").Find(&out).Error
	})
	return out, e
}
func (s *Service) SaveYear(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, in YearInput, remove bool) (Year, error) {
	var out Year
	perm := "academic.update"
	if id == uuid.Nil {
		perm = "academic.create"
	}
	if remove {
		perm = "academic.delete"
	}
	e := s.within(ctx, t, p, true, []string{perm}, func(tx *gorm.DB, actor identity.Principal) error {
		create := id == uuid.Nil
		if create {
			out = Year{Record: nowRecord(), Status: "UPCOMING", DateBoundaryMode: "EXCLUSIVE"}
			if len(in.Terms) != 2 {
				return invalid("Năm học phải có đúng hai học kỳ")
			}
		} else {
			var e error
			out, e = requireYear(tx, id)
			if e != nil {
				return e
			}
			if len(in.Terms) > 0 {
				return invalid("Cập nhật học kỳ qua API học kỳ")
			}
		}
		if remove {
			var n int64
			if e := tx.Model(&Class{}).Where("academic_year_id=?", out.ID).Count(&n).Error; e != nil {
				return e
			}
			if n > 0 {
				return conflict("Năm học đã có lớp; không được xóa")
			}
			now := nowUTC()
			out.IsActive = false
			out.Status = "COMPLETED"
			out.DeletedAt = &now
			if e := tx.Model(&Term{}).Where("academic_year_id=? AND deleted_at IS NULL", id).Updates(map[string]any{"deleted_at": now, "is_active": false, "status": "LOCKED", "grade_revision": gorm.Expr("grade_revision+1"), "updated_at": now}).Error; e != nil {
				return e
			}
		} else {
			if out.Status == "COMPLETED" {
				return conflict("Năm học đã hoàn tất chỉ được xem")
			}
			if in.Name != nil {
				out.Name = strings.TrimSpace(*in.Name)
			}
			if !textOK(out.Name, 4) {
				return invalid("Tên năm học tối thiểu 4 ký tự")
			}
			if e := setDates(in.StartsAt, in.EndsAt, &out.StartsAt, &out.EndsAt); e != nil {
				return e
			}
			next := state(out.Status, in.Status, in.IsActive)
			if next != "UPCOMING" && next != "ACTIVE" && next != "COMPLETED" {
				return invalid("Trạng thái năm học không hợp lệ")
			}
			if create && next == "COMPLETED" || out.Status == "ACTIVE" && next == "UPCOMING" {
				return conflict("Không thể chuyển trạng thái năm học")
			}
			var terms []Term
			if e := tx.Where("academic_year_id=? AND deleted_at IS NULL", out.ID).Find(&terms).Error; e != nil {
				return e
			}
			for _, term := range terms {
				if term.StartsAt.Before(out.StartsAt) || term.EndsAt.After(out.EndsAt) {
					return invalid("Học kỳ phải nằm trong năm học")
				}
			}
			if next == "COMPLETED" {
				if len(terms) != 2 {
					return conflict("Năm học phải có hai học kỳ đã khóa")
				}
				for _, term := range terms {
					if term.Status != "LOCKED" {
						return conflict("Phải khóa tất cả học kỳ trước khi hoàn tất năm học")
					}
				}
			}
			if next == "ACTIVE" {
				var n int64
				if e := tx.Model(&Year{}).Where("status='ACTIVE' AND deleted_at IS NULL AND id<>?", out.ID).Count(&n).Error; e != nil {
					return e
				}
				if n > 0 {
					return conflict("Đã có một năm học đang hoạt động")
				}
			}
			out.Status = next
			out.IsActive = next == "ACTIVE"
		}
		out.UpdatedAt = nowUTC()
		if e := tx.Save(&out).Error; e != nil {
			return e
		}
		if create {
			if e := createTermsTx(tx, out, in.Terms); e != nil {
				return e
			}
		}
		return audit(tx, actor, out.ID, "year.save")
	})
	return out, e
}

// createTermsTx adds the two terms of a new academic year.
func createTermsTx(tx *gorm.DB, year Year, dates []Dates) error {
	var previousEnd time.Time
	for i, d := range dates {
		a, e := Date(d.StartsAt, false)
		if e != nil {
			return e
		}
		b, e := Date(d.EndsAt, true)
		if e != nil {
			return e
		}
		if !b.After(a) || a.Before(year.StartsAt) || b.After(year.EndsAt) || i > 0 && a.Before(previousEnd) {
			return invalid("Hai học kỳ phải đúng thứ tự, không chồng lấn và nằm trong năm học")
		}
		term := Term{Record: nowRecord(), AcademicYearID: year.ID, Name: fmt.Sprintf("Học kỳ %d", i+1), StartsAt: a, EndsAt: b, DisplayOrder: i + 1, Status: "UPCOMING", DateBoundaryMode: "EXCLUSIVE"}
		if e = tx.Create(&term).Error; e != nil {
			return e
		}
		previousEnd = b
	}
	return nil
}
func (s *Service) Terms(ctx context.Context, t tenancy.Tenant, p identity.Principal, year *uuid.UUID) ([]Term, error) {
	out := []Term{}
	e := s.within(ctx, t, p, false, []string{"academic.read", "reference.read"}, func(tx *gorm.DB, _ identity.Principal) error {
		q := tx.Where("deleted_at IS NULL")
		if year != nil {
			q = q.Where("academic_year_id=?", *year)
		}
		return q.Order("display_order,starts_at,id").Find(&out).Error
	})
	return out, e
}
func (s *Service) SaveTerm(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, in TermInput, remove bool) (Term, error) {
	var out Term
	perm := "academic.update"
	if id == uuid.Nil {
		perm = "academic.create"
	}
	if remove {
		perm = "academic.delete"
	}
	e := s.within(ctx, t, p, true, []string{perm}, func(tx *gorm.DB, actor identity.Principal) error {
		create := id == uuid.Nil
		if create {
			out = Term{Record: nowRecord(), Status: "UPCOMING", DisplayOrder: 1, DateBoundaryMode: "EXCLUSIVE"}
			if in.AcademicYearID == nil {
				return invalid("Thiếu năm học")
			}
			out.AcademicYearID = *in.AcademicYearID
		} else {
			if e := tx.Where("id=? AND deleted_at IS NULL", id).Take(&out).Error; e != nil {
				return e
			}
		}
		if out.Status == "LOCKED" {
			return conflict("Học kỳ đã khóa chỉ được xem")
		}
		if in.AcademicYearID != nil && *in.AcademicYearID != out.AcademicYearID {
			return invalid("Không được chuyển học kỳ sang năm khác")
		}
		year, e := requireYear(tx, out.AcademicYearID)
		if e != nil {
			return e
		}
		if year.Status == "COMPLETED" {
			return conflict("Năm học đã hoàn tất")
		}
		if remove {
			var n int64
			if e = tx.Table("course_offerings").Where("term_id=?", id).Count(&n).Error; e != nil {
				return e
			}
			if n > 0 {
				return conflict("Học kỳ đã có Course; không được xóa")
			}
			at := nowUTC()
			out.DeletedAt = &at
			out.IsActive = false
			out.Status = "COMPLETED"
		} else {
			if in.Name != nil {
				out.Name = strings.TrimSpace(*in.Name)
			}
			if !textOK(out.Name, 2) {
				return invalid("Tên học kỳ tối thiểu 2 ký tự")
			}
			if e = setDates(in.StartsAt, in.EndsAt, &out.StartsAt, &out.EndsAt); e != nil {
				return e
			}
			if out.StartsAt.Before(year.StartsAt) || out.EndsAt.After(year.EndsAt) {
				return invalid("Học kỳ phải nằm trong năm học")
			}
			if in.DisplayOrder != nil {
				out.DisplayOrder = *in.DisplayOrder
			}
			if out.DisplayOrder < 1 || out.DisplayOrder > 2 {
				return invalid("Chỉ có học kỳ 1 và 2")
			}
			next := state(out.Status, in.Status, in.IsActive)
			allowed := map[string]map[string]bool{"UPCOMING": {"UPCOMING": true, "ACTIVE": true}, "ACTIVE": {"ACTIVE": true, "COMPLETED": true}, "COMPLETED": {"COMPLETED": true, "LOCKED": true}}
			if !allowed[out.Status][next] || create && next != "UPCOMING" && next != "ACTIVE" {
				return conflict("Không thể chuyển trạng thái học kỳ")
			}
			if next == "ACTIVE" && year.Status != "ACTIVE" {
				return conflict("Phải kích hoạt năm học trước")
			}
			var others []Term
			if e = tx.Where("academic_year_id=? AND id<>? AND deleted_at IS NULL", year.ID, out.ID).Find(&others).Error; e != nil {
				return e
			}
			for _, v := range others {
				if out.DisplayOrder == v.DisplayOrder {
					return conflict("Thứ tự học kỳ đã tồn tại")
				}
				if out.StartsAt.Before(v.EndsAt) && v.StartsAt.Before(out.EndsAt) || out.DisplayOrder < v.DisplayOrder && out.EndsAt.After(v.StartsAt) || out.DisplayOrder > v.DisplayOrder && out.StartsAt.Before(v.EndsAt) {
					return invalid("Khoảng học kỳ chồng lấn hoặc sai thứ tự")
				}
				if next == "ACTIVE" && v.Status == "ACTIVE" {
					return conflict("Đã có học kỳ đang hoạt động")
				}
			}
			if next != out.Status && (next == "COMPLETED" || next == "LOCKED") {
				if e = checkClosureTx(tx, out.ID); e != nil {
					return e
				}
				for _, check := range s.ClosureValidators {
					if e = check(tx, out.ID, next); e != nil {
						return e
					}
				}
			}
			out.Status = next
			out.IsActive = next == "ACTIVE"
		}
		out.GradeRevision++
		out.UpdatedAt = nowUTC()
		if e = tx.Save(&out).Error; e != nil {
			return e
		}
		return audit(tx, actor, out.ID, "term.save")
	})
	return out, e
}

// This G03 barrier checks academic-owned dependencies. G08/G09 must extend it
// with their source settlement validators before exposing those source writes.
func checkClosureTx(tx *gorm.DB, id uuid.UUID) error {
	var n int64
	if e := tx.Table("course_offerings").Where("term_id=? AND status='OPEN'", id).Count(&n).Error; e != nil {
		return e
	}
	if n > 0 {
		return conflict("Còn Course đang mở")
	}
	return nil
}

type ClosureIssue struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Count   int    `json:"count"`
	Sources []any  `json:"sources"`
}
type ClosureChecklist struct {
	TermID       uuid.UUID      `json:"termId"`
	TargetStatus string         `json:"targetStatus"`
	CanProceed   bool           `json:"canProceed"`
	Issues       []ClosureIssue `json:"issues"`
}

// The checklist route belongs to G08 overall. G03 supplies its academic-owned
// dependencies so calendar UI works on the fresh system, without accepting the
// future assignment/exam/gradebook settlement contracts ahead of those modules.
func (s *Service) ClosureChecklist(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, target string) (ClosureChecklist, error) {
	out := ClosureChecklist{TermID: id, TargetStatus: target, CanProceed: true, Issues: []ClosureIssue{}}
	if target != "COMPLETED" && target != "LOCKED" {
		return out, invalid("Trạng thái chốt học kỳ không hợp lệ")
	}
	e := s.within(ctx, t, p, false, []string{"academic.read"}, func(tx *gorm.DB, _ identity.Principal) error {
		var term Term
		if e := tx.Where("id=? AND deleted_at IS NULL", id).Take(&term).Error; e != nil {
			return e
		}
		checks := append([]ClosureValidator{func(tx *gorm.DB, id uuid.UUID, _ string) error { return checkClosureTx(tx, id) }}, s.ClosureValidators...)
		for _, check := range checks {
			if e := check(tx, id, target); e != nil {
				var details *ClosureBlockers
				if errors.As(e, &details) {
					out.CanProceed = false
					out.Issues = append(out.Issues, details.Issues...)
					continue
				}
				var business *Error
				if !errors.As(e, &business) {
					return e
				}
				out.CanProceed = false
				out.Issues = append(out.Issues, ClosureIssue{"UNSETTLED_ACADEMIC_WORK", business.Message, 1, []any{}})
			}
		}
		return nil
	})
	return out, e
}

type AcademicScope struct{ ClassID, SubjectID, TermID uuid.UUID }

// RequireWritableTx must be called after identity authorization in the caller's
// transaction. The shared gate remains held until commit, excluding term closure.
func RequireWritableTx(tx *gorm.DB, scope AcademicScope, at time.Time) error {
	if e := GateTx(tx, false); e != nil {
		return e
	}
	var term Term
	if e := tx.Where("id=? AND deleted_at IS NULL", scope.TermID).Take(&term).Error; e != nil {
		return e
	}
	year, e := requireYear(tx, term.AcademicYearID)
	if e != nil {
		return e
	}
	class, e := requireClass(tx, scope.ClassID)
	if e != nil {
		return e
	}
	subject, e := requireSubject(tx, scope.SubjectID)
	if e != nil {
		return e
	}
	if !class.IsActive || !subject.IsActive || class.AcademicYearID != year.ID || year.Status != "ACTIVE" || term.Status != "ACTIVE" || at.Before(year.StartsAt) || !at.Before(year.EndsAt) || at.Before(term.StartsAt) || !at.Before(term.EndsAt) {
		return conflict("Phạm vi hoặc học kỳ không cho phép ghi")
	}
	return nil
}
