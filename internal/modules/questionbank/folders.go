package questionbank

import (
	"context"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"golang.org/x/text/unicode/norm"
	"gorm.io/gorm"
	"strings"
	"time"
)

func (s *Service) Folders(ctx context.Context, t tenancy.Tenant, p identity.Principal) ([]Folder, error) {
	out := []Folder{}
	e := s.within(ctx, t, p, false, "questions.read", func(tx *gorm.DB, p identity.Principal) error {
		return tx.Where("teacher_id=?", p.User.ID).Order("depth,name,id").Find(&out).Error
	})
	return out, e
}
func (s *Service) SaveFolder(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, in FolderInput) (Folder, error) {
	var out Folder
	permission := "questions.update"
	if id == uuid.Nil {
		permission = "questions.create"
	}
	e := s.within(ctx, t, p, true, permission, func(tx *gorm.DB, p identity.Principal) error {
		name := strings.TrimSpace(norm.NFC.String(in.Name))
		if len([]rune(name)) < 1 || len([]rune(name)) > 80 {
			return invalid("Tên thư mục từ 1 đến 80 ký tự")
		}
		action := "folder.renamed"
		if id == uuid.Nil {
			out = Folder{Record: record(), TeacherID: p.User.ID, ParentID: in.ParentID, Depth: 1}
			if in.ParentID != nil {
				parent, e := folder(tx, p.User.ID, *in.ParentID)
				if e != nil {
					return e
				}
				out.Depth = parent.Depth + 1
			}
			if out.Depth > 3 {
				return invalid("Thư mục chỉ được tạo tối đa 3 cấp")
			}
			action = "folder.created"
		} else {
			var e error
			out, e = folder(tx, p.User.ID, id)
			if e != nil {
				return e
			}
			if in.ParentID != nil {
				return invalid("Không thể thay đổi thư mục cha khi đổi tên")
			}
		}
		out.Name = name
		out.NameKey = strings.ToLower(name)
		out.UpdatedAt = time.Now().UTC()
		var e error
		if id == uuid.Nil {
			e = tx.Create(&out).Error
		} else {
			e = tx.Save(&out).Error
		}
		if e != nil {
			return e
		}
		return s.audit(tx, p, out.ID, action)
	})
	return out, e
}
func (s *Service) DeleteFolder(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) error {
	return s.within(ctx, t, p, true, "questions.delete", func(tx *gorm.DB, p identity.Principal) error {
		if _, e := folder(tx, p.User.ID, id); e != nil {
			return e
		}
		var n int64
		if e := tx.Model(&Folder{}).Where("parent_id=?", id).Count(&n).Error; e != nil {
			return e
		}
		if n > 0 {
			return invalid("Hãy xóa thư mục con trước")
		}
		if e := tx.Model(&Question{}).Where("folder_id=? AND deleted_at IS NULL", id).Count(&n).Error; e != nil {
			return e
		}
		if n > 0 {
			return invalid("Hãy chuyển hoặc xóa câu hỏi trước")
		}
		// Soft-deleted bank entries keep their history while releasing an empty folder.
		if e := tx.Model(&Question{}).Where("folder_id=? AND deleted_at IS NOT NULL", id).Update("folder_id", nil).Error; e != nil {
			return e
		}
		if e := tx.Delete(&Folder{}, "id=?", id).Error; e != nil {
			return e
		}
		return s.audit(tx, p, id, "folder.deleted")
	})
}
