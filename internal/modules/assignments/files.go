package assignments

import (
	"context"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/storage"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type UploadInput struct {
	FileName    string `json:"fileName"`
	ContentType string `json:"contentType"`
	FileSize    int64  `json:"fileSize"`
	Sha256      string `json:"sha256"`
}

func (s *Service) fileGrant(tx *gorm.DB, p identity.Principal, row Assignment) error {
	r, _, top, policy, e := s.active(tx, p, row, false)
	if e != nil {
		return e
	}
	if _, e = academic.AssignmentContextTx(tx, top.ClassID, top.SubjectID, row.TermID, "LEARN", s.now()); e != nil {
		return e
	}
	if r.ExcusedAt != nil || !attemptsAllowed(row, r) {
		return conflict("Học sinh được miễn hoặc đã hết số lần nộp")
	}
	w := Window(policy, s.now())
	if w != "ON_TIME" && w != "LATE" {
		return conflict("Ngoài thời gian nhận bài")
	}
	if row.SubmissionType == "TEXT" {
		return invalid("Bài tập chỉ nhận văn bản")
	}
	return nil
}
func (s *Service) Upload(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, in UploadInput) (any, error) {
	var out any
	if s.Storage == nil {
		return out, &academic.Error{Status: 503, Message: "Chưa cấu hình lưu trữ file bài nộp"}
	}
	si := storage.UploadInput{OriginalName: in.FileName, MimeType: in.ContentType, Size: in.FileSize, Sha256: in.Sha256}
	if e := storage.ValidateAssignment(si); e != nil {
		return out, e
	}
	e := s.within(ctx, t, p, true, "learning.submit", func(tx *gorm.DB, a identity.Principal) error {
		row, e := load(tx, id)
		if e != nil {
			return e
		}
		if e = s.fileGrant(tx, a, row); e != nil {
			return e
		}
		u, e := s.Storage.BeginAssignmentTx(ctx, tx, t, a.User.ID, si)
		if e != nil {
			return e
		}
		f := File{ID: uuid.New(), AssignmentID: id, StudentID: a.User.ID, ObjectID: u.Object.ID, OriginalName: in.FileName, MimeType: in.ContentType, Size: in.FileSize, Status: "PENDING", CreatedAt: s.now()}
		if e = tx.Create(&f).Error; e != nil {
			return e
		}
		out = map[string]any{"file": f, "uploadUrl": u.URL, "method": "PUT", "expiresIn": 600}
		return s.finish(tx, row, Changed, nil, &a.User.ID)
	})
	return out, e
}
func (s *Service) Confirm(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) (File, error) {
	var f File
	if s.Storage == nil {
		return f, &academic.Error{Status: 503, Message: "Chưa cấu hình lưu trữ file bài nộp"}
	}
	guard := func(tx *gorm.DB) error {
		a, e := identity.AuthorizeTx(tx, p, "learning.submit")
		if e != nil {
			return e
		}
		if e = academic.GateTx(tx, false); e != nil {
			return e
		}
		if e = content.GateTx(tx, false); e != nil {
			return e
		}
		if a.User.Role != "STUDENT" {
			return identity.ErrForbidden
		}
		if e = tx.Where("id=? AND student_id=?", id, a.User.ID).Take(&f).Error; e != nil {
			return e
		}
		row, e := load(tx, f.AssignmentID)
		if e != nil {
			return e
		}
		if f.RetiredAt != nil {
			return gorm.ErrRecordNotFound
		}
		if f.Status == "READY" {
			return nil
		}
		return s.fileGrant(tx, a, row)
	}
	if e := s.Store.Within(ctx, t, guard); e != nil {
		return f, e
	}
	obj, e := s.Storage.ConfirmAssignment(ctx, t, f.ObjectID, guard)
	if e != nil {
		return f, e
	}
	e = s.within(ctx, t, p, true, "learning.submit", func(tx *gorm.DB, a identity.Principal) error {
		if a.User.Role != "STUDENT" {
			return identity.ErrForbidden
		}
		if e := tx.Where("id=? AND student_id=?", id, a.User.ID).Take(&f).Error; e != nil {
			return e
		}
		if f.RetiredAt != nil {
			return gorm.ErrRecordNotFound
		}
		if f.Status == "READY" {
			return nil
		}
		row, e := load(tx, f.AssignmentID)
		if e != nil {
			return e
		}
		if e = s.fileGrant(tx, a, row); e != nil {
			return e
		}
		f.Status = "READY"
		f.Sha256 = &obj.Sha256
		f.Revision++
		return tx.Save(&f).Error
	})
	return f, e
}
func (s *Service) FileAccess(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) (any, error) {
	var out any
	e := s.within(ctx, t, p, false, "learning.download teaching.read academic.read", func(tx *gorm.DB, a identity.Principal) error {
		var f File
		if e := tx.Where("id=? AND status='READY' AND retired_at IS NULL", id).Take(&f).Error; e != nil {
			return e
		}
		row, e := load(tx, f.AssignmentID)
		if e != nil {
			return e
		}
		if a.User.Role == "STUDENT" {
			if f.StudentID != a.User.ID {
				return gorm.ErrRecordNotFound
			}
			if _, e = recipient(tx, row.ID, a.User.ID); e != nil {
				return e
			}
			if f.SubmissionID == nil {
				if _, _, _, _, e = s.active(tx, a, row, false); e != nil {
					return e
				}
			}
		} else {
			if f.SubmissionID == nil {
				return gorm.ErrRecordNotFound
			}
			if _, _, _, e = s.teacher(tx, a, row, true, "READ"); e != nil {
				return e
			}
		}
		if s.Storage == nil {
			return &academic.Error{Status: 503, Message: "Chưa cấu hình lưu trữ file bài nộp"}
		}
		u, e := s.Storage.AccessAssignmentTx(ctx, tx, t, f.ObjectID)
		if e != nil {
			return e
		}
		out = map[string]any{"url": u, "expiresIn": 60}
		return nil
	})
	return out, e
}
