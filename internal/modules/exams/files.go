package exams

import (
	"context"
	"errors"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/EStude-IUH/estude-backend/internal/platform/storage"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Photographed answers for essay questions. A student may attach a few photos of the
// handwritten solution to a question whose answer mode is PHOTO or BOTH. The photos
// are private storage objects bound to the attempt: only that student and the teachers
// of the class can open them, and uploads stop when the attempt ends.
const (
	maxPhotosPerQuestion = 5
	maxPhotosPerAttempt  = 40
)

// AnswerFile is one stored photo.
type AnswerFile struct {
	ID         uuid.UUID  `json:"id"`
	AttemptID  uuid.UUID  `json:"-"`
	ExamID     uuid.UUID  `json:"-"`
	QuestionID uuid.UUID  `json:"questionId"`
	StudentID  uuid.UUID  `json:"-"`
	ObjectID   uuid.UUID  `json:"-"`
	Name       string     `json:"originalName" gorm:"column:original_name"`
	MimeType   string     `json:"mimeType"`
	Size       int64      `json:"size"`
	Sha256     *string    `json:"-"`
	Status     string     `json:"status"`
	RetiredAt  *time.Time `json:"-"`
	Revision   int64      `json:"-"`
	CreatedAt  time.Time  `json:"createdAt"`
}

func (AnswerFile) TableName() string { return "exam_answer_files" }

// AnswerUploadInput describes one photo about to be uploaded.
type AnswerUploadInput struct {
	FileName    string `json:"fileName"`
	ContentType string `json:"contentType"`
	FileSize    int64  `json:"fileSize"`
	Sha256      string `json:"sha256"`
}

func normalizeAnswerMode(mode string) (string, error) {
	switch mode {
	case "", "TYPED":
		return "", nil
	case "PHOTO", "BOTH":
		return mode, nil
	}
	return "", invalid("Cách nộp bài tự luận không hợp lệ")
}

// answerModeOf is TYPED for anything that is not an essay with a photo option.
func answerModeOf(q Question) string {
	if q.Type != "ESSAY" || q.AnswerMode == "" {
		return "TYPED"
	}
	return q.AnswerMode
}

func (q Question) acceptsPhotos() bool {
	mode := answerModeOf(q)
	return q.Type == "ESSAY" && (mode == "PHOTO" || mode == "BOTH")
}

// answerFilesView lists the usable photos of an attempt grouped by question.
func answerFilesView(tx *gorm.DB, attemptID uuid.UUID) (map[string][]AnswerFile, error) {
	var rows []AnswerFile
	if e := tx.Where("attempt_id=? AND status='READY' AND retired_at IS NULL", attemptID).Order("created_at,id").Find(&rows).Error; e != nil {
		return nil, e
	}
	out := map[string][]AnswerFile{}
	for _, row := range rows {
		key := row.QuestionID.String()
		out[key] = append(out[key], row)
	}
	return out, nil
}

// photoGrant checks the student may still change photos of this attempt.
func (s *Service) photoGrant(tx *gorm.DB, p identity.Principal, a Attempt) (Exam, error) {
	var v Exam
	if p.User.Role != "STUDENT" || a.StudentID != p.User.ID {
		return v, gorm.ErrRecordNotFound
	}
	v, e := load(tx, a.ExamID)
	if e != nil {
		return v, e
	}
	if a.Status != "IN_PROGRESS" {
		return v, conflict("Bài đã nộp, không thể thay đổi ảnh bài làm")
	}
	if !s.now().Before(a.ExpiresAt) {
		return v, conflict("Đã hết thời gian làm bài")
	}
	return v, s.continuation(tx, v, a)
}

func (s *Service) storageReady() error {
	if s.Storage == nil {
		return &academic.Error{Status: 503, Message: "Chưa cấu hình lưu trữ ảnh bài làm"}
	}
	return nil
}

// UploadAnswerFile reserves storage for one photo and returns the pre-signed upload URL.
func (s *Service) UploadAnswerFile(ctx context.Context, t tenancy.Tenant, p identity.Principal, attemptID, questionID uuid.UUID, in AnswerUploadInput) (map[string]any, error) {
	var out map[string]any
	if e := s.storageReady(); e != nil {
		return out, e
	}
	si := storage.UploadInput{OriginalName: in.FileName, MimeType: in.ContentType, Size: in.FileSize, Sha256: in.Sha256}
	if e := storage.ValidateExamAnswer(si); e != nil {
		return out, invalid("Ảnh phải là JPG, PNG hoặc WebP, tối đa 10 MB")
	}
	e := s.within(ctx, t, p, true, "learning.submit", func(tx *gorm.DB, a identity.Principal) error {
		at, e := attempt(tx, attemptID)
		if e != nil {
			return e
		}
		if _, e = s.photoGrant(tx, a, at); e != nil {
			return e
		}
		qs, e := decodeQuestions(at.QuestionSnapshot)
		if e != nil {
			return e
		}
		allowed := false
		for _, q := range qs {
			if q.QuestionID == questionID {
				allowed = q.acceptsPhotos()
			}
		}
		if !allowed {
			return invalid("Câu hỏi này không nhận ảnh bài làm")
		}
		// A photo that was never confirmed only holds its slot while its upload window is open.
		window := s.now().Add(-15 * time.Minute)
		var onQuestion, onAttempt int64
		if e = tx.Model(&AnswerFile{}).Where("attempt_id=? AND question_id=? AND retired_at IS NULL AND (status='READY' OR created_at>?)", at.ID, questionID, window).Count(&onQuestion).Error; e != nil {
			return e
		}
		if e = tx.Model(&AnswerFile{}).Where("attempt_id=? AND retired_at IS NULL AND (status='READY' OR created_at>?)", at.ID, window).Count(&onAttempt).Error; e != nil {
			return e
		}
		if onQuestion >= maxPhotosPerQuestion || onAttempt >= maxPhotosPerAttempt {
			return conflict("Đã đạt số ảnh tối đa cho câu hỏi này")
		}
		up, e := s.Storage.BeginExamAnswerTx(ctx, tx, t, a.User.ID, si)
		if e != nil {
			return e
		}
		f := AnswerFile{ID: uuid.New(), AttemptID: at.ID, ExamID: at.ExamID, QuestionID: questionID, StudentID: a.User.ID, ObjectID: up.Object.ID, Name: in.FileName, MimeType: in.ContentType, Size: in.FileSize, Status: "PENDING", CreatedAt: s.now()}
		if e = tx.Create(&f).Error; e != nil {
			return e
		}
		out = map[string]any{"file": f, "uploadUrl": up.URL, "method": "PUT", "expiresIn": 600}
		return nil
	})
	return out, e
}

// ConfirmAnswerFile verifies the uploaded bytes and makes the photo visible.
func (s *Service) ConfirmAnswerFile(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) (AnswerFile, error) {
	var f AnswerFile
	if e := s.storageReady(); e != nil {
		return f, e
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
		if e = tx.Where("id=? AND student_id=?", id, a.User.ID).Take(&f).Error; e != nil {
			return e
		}
		if f.RetiredAt != nil {
			return gorm.ErrRecordNotFound
		}
		if f.Status == "READY" {
			return nil
		}
		at, e := attempt(tx, f.AttemptID)
		if e != nil {
			return e
		}
		_, e = s.photoGrant(tx, a, at)
		return e
	}
	if e := s.Store.Within(ctx, t, guard); e != nil {
		return f, e
	}
	obj, e := s.Storage.ConfirmExamAnswer(ctx, t, f.ObjectID, guard)
	if e != nil {
		if errors.Is(e, saas.ErrInvalid) {
			// The bytes are not the declared image: free the slot instead of keeping a dead row.
			_ = s.Store.Within(ctx, t, func(tx *gorm.DB) error {
				return tx.Model(&AnswerFile{}).Where("id=? AND status='PENDING'", f.ID).Update("retired_at", s.now()).Error
			})
		}
		return f, e
	}
	e = s.within(ctx, t, p, true, "learning.submit", func(tx *gorm.DB, a identity.Principal) error {
		if e := tx.Where("id=? AND student_id=?", id, a.User.ID).Take(&f).Error; e != nil {
			return e
		}
		if f.RetiredAt != nil {
			return gorm.ErrRecordNotFound
		}
		if f.Status == "READY" {
			return nil
		}
		f.Status = "READY"
		f.Sha256 = &obj.Sha256
		f.Revision++
		return tx.Save(&f).Error
	})
	return f, e
}

// DeleteAnswerFile removes a photo the student no longer wants (before submitting).
func (s *Service) DeleteAnswerFile(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) error {
	return s.within(ctx, t, p, true, "learning.submit", func(tx *gorm.DB, a identity.Principal) error {
		var f AnswerFile
		if e := tx.Where("id=? AND student_id=? AND retired_at IS NULL", id, a.User.ID).Take(&f).Error; e != nil {
			return e
		}
		at, e := attempt(tx, f.AttemptID)
		if e != nil {
			return e
		}
		if _, e = s.photoGrant(tx, a, at); e != nil {
			return e
		}
		now := s.now()
		if e = tx.Model(&AnswerFile{}).Where("id=?", f.ID).Update("retired_at", now).Error; e != nil {
			return e
		}
		if f.Status == "READY" {
			return storage.RetireExamAnswerTx(tx, f.ObjectID)
		}
		return nil
	})
}

// AnswerFileAccess returns a one-minute URL to view a photo: the owning student, or a
// teacher who may read the exam's submissions.
func (s *Service) AnswerFileAccess(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) (map[string]any, error) {
	var out map[string]any
	if e := s.storageReady(); e != nil {
		return out, e
	}
	e := s.within(ctx, t, p, false, "learning.read exams.submissions", func(tx *gorm.DB, a identity.Principal) error {
		var f AnswerFile
		if e := tx.Where("id=? AND status='READY' AND retired_at IS NULL", id).Take(&f).Error; e != nil {
			return e
		}
		v, e := load(tx, f.ExamID)
		if e != nil {
			return e
		}
		if a.User.Role == "STUDENT" {
			if f.StudentID != a.User.ID {
				return gorm.ErrRecordNotFound
			}
		} else if _, e = s.teacher(tx, a, v, "READ"); e != nil {
			return e
		}
		u, e := s.Storage.AccessExamAnswerTx(ctx, tx, t, f.ObjectID)
		if e != nil {
			return e
		}
		out = map[string]any{"url": u, "expiresIn": 60}
		return nil
	})
	return out, e
}

// answeredByPhoto marks the (attempt, question) pairs answered with at least one photo,
// so reports do not count a photographed essay as unanswered.
func answeredByPhoto(tx *gorm.DB, examID uuid.UUID) (map[[2]uuid.UUID]bool, error) {
	var rows []struct{ AttemptID, QuestionID uuid.UUID }
	if e := tx.Raw(`SELECT DISTINCT attempt_id,question_id FROM exam_answer_files WHERE exam_id=? AND status='READY' AND retired_at IS NULL`, examID).Scan(&rows).Error; e != nil {
		return nil, e
	}
	out := map[[2]uuid.UUID]bool{}
	for _, row := range rows {
		out[[2]uuid.UUID{row.AttemptID, row.QuestionID}] = true
	}
	return out, nil
}
