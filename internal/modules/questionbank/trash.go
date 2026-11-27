package questionbank

import (
	"context"
	"strings"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// TrashRetentionDays is how long deleted folders and questions can be restored.
const TrashRetentionDays = 15

type TrashFolder struct {
	ID         uuid.UUID `json:"id"`
	Name       string    `json:"name"`
	DeletedAt  time.Time `json:"deletedAt"`
	PurgeAt    time.Time `json:"purgeAt"`
	Subfolders int       `json:"subfolders"`
	Questions  int       `json:"questions"`
}

type TrashQuestion struct {
	ID          uuid.UUID `json:"id"`
	Content     string    `json:"content"`
	Type        string    `json:"type"`
	Difficulty  string    `json:"difficulty"`
	SubjectName string    `json:"subjectName"`
	DeletedAt   time.Time `json:"deletedAt"`
	PurgeAt     time.Time `json:"purgeAt"`
}

type Trash struct {
	RetentionDays int             `json:"retentionDays"`
	Folders       []TrashFolder   `json:"folders"`
	Questions     []TrashQuestion `json:"questions"`
}

func purgeAt(deleted time.Time) time.Time {
	return deleted.Add(time.Duration(TrashRetentionDays) * 24 * time.Hour)
}

// Trash lists what the teacher deleted and can still restore: whole folders (with their
// contents) and questions deleted on their own.
func (s *Service) Trash(ctx context.Context, t tenancy.Tenant, p identity.Principal) (Trash, error) {
	out := Trash{RetentionDays: TrashRetentionDays, Folders: []TrashFolder{}, Questions: []TrashQuestion{}}
	e := s.within(ctx, t, p, false, "questions.read", func(tx *gorm.DB, p identity.Principal) error {
		var folders []Folder
		if e := tx.Where("teacher_id=? AND deleted_at IS NOT NULL AND trash_batch=id", p.User.ID).Order("deleted_at DESC,id").Find(&folders).Error; e != nil {
			return e
		}
		for _, f := range folders {
			item := TrashFolder{ID: f.ID, Name: f.Name, DeletedAt: *f.DeletedAt, PurgeAt: purgeAt(*f.DeletedAt)}
			var n int64
			if e := tx.Model(&Folder{}).Where("teacher_id=? AND trash_batch=? AND id<>?", p.User.ID, f.ID, f.ID).Count(&n).Error; e != nil {
				return e
			}
			item.Subfolders = int(n)
			if e := tx.Model(&Question{}).Where("teacher_id=? AND trash_batch=? AND purged_at IS NULL", p.User.ID, f.ID).Count(&n).Error; e != nil {
				return e
			}
			item.Questions = int(n)
			out.Folders = append(out.Folders, item)
		}
		var questions []Question
		if e := tx.Where("teacher_id=? AND deleted_at IS NOT NULL AND purged_at IS NULL AND trash_batch IS NULL", p.User.ID).Order("deleted_at DESC,id").Limit(500).Find(&questions).Error; e != nil {
			return e
		}
		for _, q := range questions {
			content := strings.TrimSpace(q.Content)
			if r := []rune(content); len(r) > 200 {
				content = string(r[:200]) + "…"
			}
			out.Questions = append(out.Questions, TrashQuestion{ID: q.ID, Content: content, Type: q.Type, Difficulty: q.Difficulty, SubjectName: q.SubjectName, DeletedAt: *q.DeletedAt, PurgeAt: purgeAt(*q.DeletedAt)})
		}
		return nil
	})
	return out, e
}

// RestoreQuestion brings back a question deleted on its own. It returns to its folder when
// that folder still exists, otherwise to "Chưa xếp thư mục".
func (s *Service) RestoreQuestion(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) (Question, error) {
	var out Question
	e := s.within(ctx, t, p, true, "questions.delete", func(tx *gorm.DB, p identity.Principal) error {
		if e := tx.Where("id=? AND teacher_id=? AND deleted_at IS NOT NULL AND purged_at IS NULL", id, p.User.ID).Take(&out).Error; e != nil {
			return e
		}
		if out.FolderID != nil {
			var n int64
			if e := tx.Model(&Folder{}).Where("id=? AND teacher_id=? AND deleted_at IS NULL", *out.FolderID, p.User.ID).Count(&n).Error; e != nil {
				return e
			}
			if n == 0 {
				out.FolderID = nil
			}
		}
		out.DeletedAt, out.TrashBatch = nil, nil
		out.Revision++
		out.UpdatedAt = time.Now().UTC()
		if e := tx.Save(&out).Error; e != nil {
			return e
		}
		return s.audit(tx, p, id, "question.restored")
	})
	return view(out), e
}

// RestoreFolder restores a deleted folder with its subfolders and questions. If the parent
// folder is gone the folder returns to the top level; a name already taken is suffixed.
func (s *Service) RestoreFolder(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) (Folder, error) {
	var root Folder
	e := s.within(ctx, t, p, true, "questions.delete", func(tx *gorm.DB, p identity.Principal) error {
		if e := tx.Where("id=? AND teacher_id=? AND deleted_at IS NOT NULL AND trash_batch=id", id, p.User.ID).Take(&root).Error; e != nil {
			return e
		}
		depth := 1
		var parent *uuid.UUID
		if root.ParentID != nil {
			var up Folder
			if e := tx.Where("id=? AND teacher_id=? AND deleted_at IS NULL", *root.ParentID, p.User.ID).Take(&up).Error; e == nil {
				parent, depth = root.ParentID, up.Depth+1
			} else if e != gorm.ErrRecordNotFound {
				return e
			}
		}
		delta := depth - root.Depth
		// Everything below must still fit in three levels.
		var deepest int
		if e := tx.Raw("SELECT coalesce(max(depth),0) FROM question_folders WHERE teacher_id=? AND trash_batch=?", p.User.ID, id).Scan(&deepest).Error; e != nil {
			return e
		}
		if deepest+delta > 3 {
			parent, delta = nil, 1-root.Depth
		}
		name, key, e := freeFolderName(tx, p.User.ID, parent, root.Name)
		if e != nil {
			return e
		}
		now := time.Now().UTC()
		if e := tx.Exec("UPDATE question_folders SET depth=depth+?,updated_at=? WHERE teacher_id=? AND trash_batch=?", delta, now, p.User.ID, id).Error; e != nil {
			return e
		}
		if e := tx.Exec("UPDATE question_folders SET parent_id=?,name=?,name_key=? WHERE id=?", parent, name, key, id).Error; e != nil {
			return e
		}
		if e := tx.Exec("UPDATE question_folders SET deleted_at=NULL,trash_batch=NULL WHERE teacher_id=? AND trash_batch=?", p.User.ID, id).Error; e != nil {
			return e
		}
		if e := tx.Exec("UPDATE questions SET deleted_at=NULL,trash_batch=NULL,updated_at=?,revision=revision+1 WHERE teacher_id=? AND trash_batch=? AND purged_at IS NULL", now, p.User.ID, id).Error; e != nil {
			return e
		}
		if e := tx.Where("id=?", id).Take(&root).Error; e != nil {
			return e
		}
		return s.audit(tx, p, id, "folder.restored")
	})
	return root, e
}

func freeFolderName(tx *gorm.DB, teacher uuid.UUID, parent *uuid.UUID, name string) (string, string, error) {
	candidate := name
	for i := 1; i <= 50; i++ {
		key := strings.ToLower(candidate)
		q := tx.Model(&Folder{}).Where("teacher_id=? AND name_key=? AND deleted_at IS NULL", teacher, key)
		if parent == nil {
			q = q.Where("parent_id IS NULL")
		} else {
			q = q.Where("parent_id=?", *parent)
		}
		var n int64
		if e := q.Count(&n).Error; e != nil {
			return "", "", e
		}
		if n == 0 {
			return candidate, key, nil
		}
		suffix := " (khôi phục)"
		if i > 1 {
			suffix = " (khôi phục " + itoa(i) + ")"
		}
		base := []rune(name)
		if max := 80 - len([]rune(suffix)); len(base) > max {
			base = base[:max]
		}
		candidate = string(base) + suffix
	}
	return "", "", conflict("Không tìm được tên trống cho thư mục khôi phục")
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

// PurgeTrash permanently erases what has sat in the trash longer than the retention window:
// questions are wiped (see purgeQuestion) and folders deleted. It works in bounded passes and
// returns how many questions and folders were erased.
func (s *Service) PurgeTrash(ctx context.Context, t tenancy.Tenant) (int, int, error) {
	questions, folders := 0, 0
	for pass := 0; pass < 25; pass++ {
		q, f, e := s.purgePass(ctx, t)
		questions, folders = questions+q, folders+f
		if e != nil || (q < 200 && f < 200) {
			return questions, folders, e
		}
	}
	return questions, folders, nil
}

func (s *Service) purgePass(ctx context.Context, t tenancy.Tenant) (int, int, error) {
	questions, folders := 0, 0
	e := s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		if e := GateTx(tx, true); e != nil {
			return e
		}
		cutoff := time.Now().UTC().Add(-time.Duration(TrashRetentionDays) * 24 * time.Hour)
		var expired []Question
		if e := tx.Where("deleted_at IS NOT NULL AND deleted_at<? AND purged_at IS NULL", cutoff).Order("deleted_at").Limit(200).Find(&expired).Error; e != nil {
			return e
		}
		for _, q := range expired {
			if e := purgeQuestion(tx, q); e != nil {
				return e
			}
			questions++
		}
		var gone []Folder
		if e := tx.Where("deleted_at IS NOT NULL AND deleted_at<?", cutoff).Order("depth DESC,deleted_at").Limit(200).Find(&gone).Error; e != nil {
			return e
		}
		for _, f := range gone {
			// Questions still pointing here (trashed on their own earlier) lose the folder link.
			if e := tx.Exec("UPDATE questions SET folder_id=NULL WHERE folder_id=? AND teacher_id=?", f.ID, f.TeacherID).Error; e != nil {
				return e
			}
			if e := tx.Exec("UPDATE question_folders SET parent_id=NULL WHERE parent_id=? AND teacher_id=?", f.ID, f.TeacherID).Error; e != nil {
				return e
			}
			if e := tx.Exec("DELETE FROM question_folders WHERE id=?", f.ID).Error; e != nil {
				return e
			}
			folders++
		}
		return nil
	})
	return questions, folders, e
}

// purgeQuestion permanently erases a question. The database role may not DELETE from
// questions (history and exam snapshots point at them), so the row stays as an empty,
// purged tombstone: content, options, explanation, source and image are wiped and it appears
// in no list or trash.
func purgeQuestion(tx *gorm.DB, q Question) error {
	e := tx.Exec(`UPDATE questions SET purged_at=?,folder_id=NULL,trash_batch=NULL,image_object_id=NULL,
		content='[đã xóa]',options='[]',correct_option_ids='[]',explanation='',keyword='',
		source=CASE WHEN origin='AI' THEN '{}'::jsonb ELSE NULL END WHERE id=?`, time.Now().UTC(), q.ID).Error
	if e != nil {
		return e
	}
	if q.ImageObjectID != nil {
		return retireImage(tx, *q.ImageObjectID)
	}
	return nil
}
