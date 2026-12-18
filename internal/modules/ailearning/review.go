package ailearning

import (
	"context"
	"encoding/json"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/modules/questionbank"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"strings"
	"time"
)

type EditInput struct {
	Content          *string                `json:"content"`
	Difficulty       *string                `json:"difficulty"`
	Options          *[]questionbank.Option `json:"options"`
	CorrectOptionIDs *[]string              `json:"correctOptionIds"`
	Explanation      *string                `json:"explanation"`
	ExpectedRevision *int64                 `json:"expectedRevision,omitempty"`
}

func (s *Service) Edit(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, in EditInput, reject bool) (Question, error) {
	var out Question
	permission := "ai_questions.update"
	if reject {
		permission = "ai_questions.approve"
	}
	e := s.within(ctx, t, p, permission, "TEACHER", func(tx *gorm.DB, p identity.Principal) error {
		var g Generated
		if e := tx.Where("id=? AND teacher_id=?", id, p.User.ID).Take(&g).Error; e != nil {
			return e
		}
		if g.Status != "PENDING" {
			return conflict("Chỉ chỉnh sửa câu hỏi đang chờ duyệt")
		}
		if in.ExpectedRevision != nil && *in.ExpectedRevision != g.Revision {
			return conflict("Câu hỏi đã thay đổi")
		}
		out = g.view()
		if reject {
			g.Status = "REJECTED"
			out.Status = g.Status
		} else {
			if in.Content == nil && in.Difficulty == nil && in.Options == nil && in.CorrectOptionIDs == nil && in.Explanation == nil {
				return invalid("Thiếu nội dung cần sửa")
			}
			if in.Content != nil {
				out.Content = strings.TrimSpace(*in.Content)
			}
			if in.Difficulty != nil {
				out.Difficulty = *in.Difficulty
			}
			if in.Options != nil {
				out.Options = *in.Options
			}
			if in.CorrectOptionIDs != nil {
				out.CorrectOptionIDs = *in.CorrectOptionIDs
			}
			if in.Explanation != nil {
				out.Explanation = *in.Explanation
			}
			if e := questionbank.Validate(out.Question); e != nil {
				return e
			}
			if len(out.Options) > 4 {
				return invalid("Tối đa 4 lựa chọn")
			}
			if out.Type == "ESSAY" && (len(out.Options) != 0 || len(out.CorrectOptionIDs) != 0) {
				return invalid("Tự luận không có lựa chọn hoặc đáp án trắc nghiệm")
			}
			out.Source.Verification = "TEACHER_EDITED"
		}
		out.Revision++
		out.UpdatedAt = time.Now().UTC()
		payload, _ := json.Marshal(out)
		if e := tx.Model(&g).Updates(map[string]any{"payload": json.RawMessage(payload), "status": g.Status, "revision": out.Revision, "updated_at": out.UpdatedAt}).Error; e != nil {
			return e
		}
		action := "ai.question.edited"
		if reject {
			action = "ai.question.rejected"
		}
		return audit(tx, p.User.ID, id, action)
	})
	return out, e
}

type Approved struct {
	GeneratedQuestion Question              `json:"generatedQuestion"`
	Question          questionbank.Question `json:"question"`
}

func (s *Service) Approve(ctx context.Context, t tenancy.Tenant, p identity.Principal, ids []uuid.UUID, folder *uuid.UUID) ([]Approved, error) {
	if len(ids) < 1 || len(ids) > 200 {
		return nil, invalid("Chọn từ 1 đến 200 câu hỏi")
	}
	seen := map[uuid.UUID]bool{}
	for _, id := range ids {
		if id == uuid.Nil || seen[id] {
			return nil, invalid("Mã câu hỏi không hợp lệ hoặc trùng")
		}
		seen[id] = true
	}
	out := []Approved{}
	e := s.within(ctx, t, p, "ai_questions.approve", "TEACHER", func(tx *gorm.DB, p identity.Principal) error {
		var err error
		out, err = s.approveQuestionsTx(tx, p, ids, folder)
		return err
	})
	return out, e
}

func (s *Service) approveQuestionsTx(tx *gorm.DB, p identity.Principal, ids []uuid.UUID, folder *uuid.UUID) ([]Approved, error) {
	out := []Approved{}
	for _, id := range ids {
		var g Generated
		if e := tx.Where("id=? AND teacher_id=?", id, p.User.ID).Take(&g).Error; e != nil {
			return out, e
		}
		if g.Status == "REJECTED" {
			return out, conflict("Câu hỏi đã bị từ chối")
		}
		q := g.view()
		var bank questionbank.Question
		var e error
		if g.Status == "APPROVED" {
			if g.ApprovedQuestionID == nil {
				return out, conflict("Thiếu câu hỏi đã duyệt")
			}
			bank, e = s.Bank.ApprovedAITx(tx, p.User.ID, *g.ApprovedQuestionID)
			if e != nil {
				return out, e
			}
			if folder != nil && (bank.FolderID == nil || *folder != *bank.FolderID) {
				return out, conflict("Câu hỏi đã được duyệt vào thư mục khác")
			}
			out = append(out, Approved{q, bank})
			continue
		}
		if _, e = content.AIStudySourceTx(tx, p, g.MaterialID); e != nil {
			return out, e
		}
		if _, e = academic.QuestionSubjectTx(tx, p, g.SubjectID, true); e != nil {
			return out, e
		}
		q.Question.SourceMaterialID = &g.MaterialID
		source, _ := json.Marshal(q.Source)
		q.Question.Source = json.RawMessage(source)
		q.Question.FolderID = folder
		bank, e = s.Bank.ApproveAITx(tx, p, q.Question)
		if e != nil {
			return out, e
		}
		q.Status = "APPROVED"
		q.UpdatedAt = time.Now().UTC()
		q.Revision++
		payload, _ := json.Marshal(q)
		if e = tx.Model(&g).Updates(map[string]any{"status": "APPROVED", "approved_question_id": bank.ID, "payload": json.RawMessage(payload), "revision": q.Revision, "updated_at": q.UpdatedAt}).Error; e != nil {
			return out, e
		}
		if e = audit(tx, p.User.ID, id, "ai.question.approved"); e != nil {
			return out, e
		}
		out = append(out, Approved{q, bank})
	}
	if s.BeforePublish != nil {
		if err := s.BeforePublish(tx); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Service) Regenerate(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, key string) (Question, error) {
	var g Generated
	e := s.within(ctx, t, p, "ai_questions.create", "TEACHER", func(tx *gorm.DB, p identity.Principal) error {
		return tx.Where("id=? AND teacher_id=? AND status='PENDING'", id, p.User.ID).Take(&g).Error
	})
	if e != nil {
		return Question{}, e
	}
	q := g.view()
	in := GenerateInput{MaterialID: g.MaterialID, SubjectID: &g.SubjectID, TopicID: g.TopicID, SourceFocus: q.SourceFocus, LearningObjective: q.Source.LearningObjective, QuestionType: q.Type, Difficulty: q.Difficulty, Quantity: 1, IncludeExplanation: q.Explanation != "", PreferFigures: q.PreferFigures || q.Figure != nil, DefaultPoints: &q.DefaultPoints}
	out, e := s.Generate(ctx, t, p, in, key, id)
	if e != nil {
		return Question{}, e
	}
	return out[0], nil
}
