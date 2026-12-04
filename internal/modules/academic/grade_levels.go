package academic

import (
	"context"
	"strings"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// GradeLevel is one entry of the school's own catalogue (e.g. "Khối 10").
type GradeLevel struct {
	Record
	DeletedAt *time.Time `json:"-"`
	Name      string     `json:"name"`
	SortOrder int        `json:"sortOrder"`
}

func (GradeLevel) TableName() string { return "grade_levels" }

type GradeLevelInput struct {
	Name      *string `json:"name"`
	SortOrder *int    `json:"sortOrder"`
}

func (s *Service) GradeLevels(ctx context.Context, t tenancy.Tenant, p identity.Principal) ([]GradeLevel, error) {
	out := []GradeLevel{}
	e := s.within(ctx, t, p, false, []string{"classes.read", "reference.read"}, func(tx *gorm.DB, _ identity.Principal) error {
		return tx.Where("deleted_at IS NULL").Order("sort_order,name,id").Find(&out).Error
	})
	return out, e
}

// SaveGradeLevel creates, edits or removes a grade level. A level still used
// by a class cannot be removed. Permissions follow class management.
func (s *Service) SaveGradeLevel(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, in GradeLevelInput, remove bool) (GradeLevel, error) {
	var out GradeLevel
	perm := "classes.update"
	if id == uuid.Nil {
		perm = "classes.create"
	}
	if remove {
		perm = "classes.delete"
	}
	e := s.within(ctx, t, p, true, []string{perm}, func(tx *gorm.DB, actor identity.Principal) error {
		if actor.User.Role != "ADMIN" {
			return identity.ErrForbidden
		}
		if id == uuid.Nil {
			out = GradeLevel{Record: nowRecord()}
		} else if err := tx.Where("id=? AND deleted_at IS NULL", id).Take(&out).Error; err != nil {
			return err
		}
		if remove {
			var used int64
			if err := tx.Model(&Class{}).Where("grade_level_id=? AND deleted_at IS NULL", id).Count(&used).Error; err != nil {
				return err
			}
			if used > 0 {
				return conflict("Khối đang có lớp học; hãy chuyển các lớp sang khối khác trước khi xóa")
			}
			at := nowUTC()
			out.DeletedAt = &at
		} else {
			if in.Name != nil {
				out.Name = strings.Join(strings.Fields(*in.Name), " ")
			}
			if in.SortOrder != nil {
				out.SortOrder = *in.SortOrder
			}
			if n := len([]rune(out.Name)); n < 1 || n > 60 {
				return invalid("Tên khối dài từ 1 đến 60 ký tự")
			}
			if out.SortOrder < 0 || out.SortOrder > 1000 {
				return invalid("Thứ tự khối từ 0 đến 1000")
			}
			var same int64
			if err := tx.Model(&GradeLevel{}).Where("lower(name)=lower(?) AND id<>? AND deleted_at IS NULL", out.Name, out.ID).Count(&same).Error; err != nil {
				return err
			}
			if same > 0 {
				return conflict("Tên khối đã tồn tại")
			}
		}
		out.UpdatedAt = nowUTC()
		if err := tx.Save(&out).Error; err != nil {
			return err
		}
		return audit(tx, actor, out.ID, "grade_level.save")
	})
	return out, e
}
