package assignments

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/storage"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"regexp"
	"sort"
	"strings"
)

type SubmitInput struct {
	IdempotencyKey string      `json:"idempotencyKey"`
	TextContent    string      `json:"textContent"`
	FileIDs        []uuid.UUID `json:"fileIds"`
}

var submitKey = regexp.MustCompile(`^[a-zA-Z0-9_-]{16,100}$`)

func (s *Service) Submit(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, in SubmitInput) (Attempt, error) {
	var out Attempt
	in.TextContent = strings.TrimSpace(in.TextContent)
	if !submitKey.MatchString(in.IdempotencyKey) || len([]rune(in.TextContent)) > 50000 || len(in.FileIDs) > 5 {
		return out, invalid("Dữ liệu nộp bài không hợp lệ")
	}
	sort.Slice(in.FileIDs, func(i, j int) bool { return in.FileIDs[i].String() < in.FileIDs[j].String() })
	seen := map[uuid.UUID]bool{}
	for _, id := range in.FileIDs {
		if seen[id] {
			return out, invalid("File không được trùng")
		}
		seen[id] = true
	}
	if in.FileIDs == nil {
		in.FileIDs = []uuid.UUID{}
	}
	data, _ := json.Marshal(struct {
		Text  string      `json:"textContent"`
		Files []uuid.UUID `json:"fileIds"`
	}{in.TextContent, in.FileIDs})
	hash := sha256.Sum256(data)
	fingerprint := hex.EncodeToString(hash[:])
	e := s.within(ctx, t, p, true, "learning.submit", func(tx *gorm.DB, a identity.Principal) error {
		if a.User.Role != "STUDENT" {
			return identity.ErrForbidden
		}
		row, e := load(tx, id)
		if e != nil {
			return e
		}
		rec, e := recipient(tx, id, a.User.ID)
		if e != nil {
			return e
		}
		var existing Submission
		e = tx.Where("assignment_id=? AND student_id=? AND idempotency_key=?", id, a.User.ID, in.IdempotencyKey).Take(&existing).Error
		if e == nil {
			if existing.PayloadHash != fingerprint {
				return conflict("Khóa nộp bài đã dùng cho nội dung khác")
			}
			out, e = attempt(tx, existing, true)
			return e
		}
		if e != gorm.ErrRecordNotFound {
			return e
		}
		_, l, top, policy, e := s.active(tx, a, row, false)
		if e != nil {
			return e
		}
		if _, e = academic.AssignmentContextTx(tx, top.ClassID, top.SubjectID, row.TermID, "LEARN", s.now()); e != nil {
			return e
		}
		if rec.ExcusedAt != nil {
			return conflict("Học sinh được miễn bài tập")
		}
		if !attemptsAllowed(row, rec) {
			return conflict("Đã đạt số lần nộp được phép")
		}
		if in.TextContent == "" && len(in.FileIDs) == 0 || row.SubmissionType == "TEXT" && (in.TextContent == "" || len(in.FileIDs) > 0) || row.SubmissionType == "FILE" && (in.TextContent != "" || len(in.FileIDs) == 0) {
			return invalid("Nội dung không phù hợp loại bài nộp")
		}
		files := []File{}
		if len(in.FileIDs) > 0 {
			if e = tx.Where("id IN ? AND assignment_id=? AND student_id=? AND submission_id IS NULL AND retired_at IS NULL AND status='READY'", in.FileIDs, id, a.User.ID).Find(&files).Error; e != nil {
				return e
			}
		}
		var size int64
		for _, f := range files {
			if e = storage.RequireAssignmentReadyTx(tx, f.ObjectID); e != nil {
				return invalid("File đã hết hạn hoặc chưa sẵn sàng")
			}
			size += f.Size
		}
		if len(files) != len(in.FileIDs) || size > 25<<20 {
			return invalid("File chưa sẵn sàng, đã dùng hoặc vượt tổng 25 MiB")
		}
		at := s.now()
		if !content.Visible(l.State, at) || !content.Visible(top.State, at) {
			return conflict("Bài học hết thời gian truy cập")
		}
		w := Window(policy, at)
		if w != "ON_TIME" && w != "LATE" {
			return conflict("Bài tập chưa mở hoặc hết thời gian nhận bài")
		}
		snap, _ := json.Marshal(policy)
		sub := Submission{Record: record(at), AssignmentID: id, StudentID: a.User.ID, AttemptNumber: rec.LastAttemptNumber + 1, IdempotencyKey: in.IdempotencyKey, PayloadHash: fingerprint, Status: "WAITING_FOR_GRADING", SubmittedAt: at, IsLate: w == "LATE", TextContent: in.TextContent, MaxScore: row.MaxScore, AssignmentSnapshot: snap}
		if e = tx.Create(&sub).Error; e != nil {
			return e
		}
		for _, f := range files {
			r := tx.Model(&File{}).Where("id=? AND submission_id IS NULL", f.ID).Updates(map[string]any{"submission_id": sub.ID, "revision": gorm.Expr("revision+1")})
			if r.Error != nil {
				return r.Error
			}
			if r.RowsAffected != 1 {
				return conflict("File vừa được dùng trong lần nộp khác")
			}
		}
		rec.LastAttemptNumber++
		rec.Revision++
		if e = tx.Save(&rec).Error; e != nil {
			return e
		}
		row.Revision++
		row.UpdatedAt = at
		if e = tx.Save(&row).Error; e != nil {
			return e
		}
		if e = s.audit(tx, a, row, &sub.ID, &a.User.ID, "SUBMISSION_CREATED", "", map[string]any{}, map[string]any{"attempt": sub.ID, "number": sub.AttemptNumber, "isLate": sub.IsLate}); e != nil {
			return e
		}
		out, e = attempt(tx, sub, true)
		if e != nil {
			return e
		}
		return s.finish(tx, row, Changed, &sub.ID, &a.User.ID)
	})
	return out, e
}
