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
		return tx.Where("teacher_id=? AND deleted_at IS NULL", p.User.ID).Order("depth,name,id").Find(&out).Error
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

// DeleteResult tells the caller how much went to the trash.
type DeleteResult struct {
	Folders   int `json:"folders"`
	Questions int `json:"questions"`
}

// DeleteFolder moves the folder, its subfolders and every question inside to the trash
// (restorable until the daily purge, see TrashRetentionDays).
func (s *Service) DeleteFolder(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) (DeleteResult, error) {
	var out DeleteResult
	e := s.within(ctx, t, p, true, "questions.delete", func(tx *gorm.DB, p identity.Principal) error {
		if _, e := folder(tx, p.User.ID, id); e != nil {
			return e
		}
		now := time.Now().UTC()
		// The folder and all of its live descendants.
		var ids []uuid.UUID
		if e := tx.Raw(`WITH RECURSIVE tree AS (
			SELECT id FROM question_folders WHERE id=? AND teacher_id=? AND deleted_at IS NULL
			UNION ALL
			SELECT f.id FROM question_folders f JOIN tree ON f.parent_id=tree.id WHERE f.teacher_id=? AND f.deleted_at IS NULL
		) SELECT id FROM tree`, id, p.User.ID, p.User.ID).Scan(&ids).Error; e != nil {
			return e
		}
		r := tx.Exec("UPDATE question_folders SET deleted_at=?,trash_batch=?,updated_at=? WHERE id IN ?", now, id, now, ids)
		if r.Error != nil {
			return r.Error
		}
		out.Folders = int(r.RowsAffected)
		r = tx.Exec("UPDATE questions SET deleted_at=?,trash_batch=?,updated_at=?,revision=revision+1 WHERE teacher_id=? AND folder_id IN ? AND deleted_at IS NULL", now, id, now, p.User.ID, ids)
		if r.Error != nil {
			return r.Error
		}
		out.Questions = int(r.RowsAffected)
		return s.audit(tx, p, id, "folder.deleted")
	})
	return out, e
}
