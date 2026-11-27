package questionbank

import (
	"context"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"strings"
	"time"
)

func (s *Service) List(ctx context.Context, t tenancy.Tenant, p identity.Principal, f Filters) ([]Question, error) {
	out := []Question{}
	e := s.within(ctx, t, p, false, "questions.read", func(tx *gorm.DB, p identity.Principal) error {
		if f.Page < 0 || f.Limit < 0 || f.Limit > 100 || f.Page > 1000000 {
			return invalid("Phân trang không hợp lệ")
		}
		if f.SubjectID != nil {
			if _, e := academic.QuestionSubjectTx(tx, p, *f.SubjectID, true); e != nil {
				return e
			}
		}
		if f.Type != "" && !map[string]bool{"SINGLE_CHOICE": true, "MULTIPLE_CHOICE": true, "TRUE_FALSE": true, "TRUE_FALSE_SET": true, "SHORT_ANSWER": true, "ESSAY": true}[f.Type] {
			return invalid("Loại câu hỏi không hợp lệ")
		}
		if f.Difficulty != "" && !map[string]bool{"EASY": true, "MEDIUM": true, "HARD": true, "VERY_HARD": true}[f.Difficulty] {
			return invalid("Độ khó không hợp lệ")
		}
		q := tx.Where("teacher_id=? AND deleted_at IS NULL", p.User.ID)
		if f.SubjectID != nil {
			q = q.Where("subject_id=?", *f.SubjectID)
		}
		if f.TopicID != nil {
			q = q.Where("topic_id=?", *f.TopicID)
		}
		if f.Type != "" {
			q = q.Where("type=?", f.Type)
		}
		if f.Difficulty != "" {
			q = q.Where("difficulty=?", f.Difficulty)
		}
		if f.Search != "" {
			q = q.Where("keyword LIKE ?", "%"+keyword(f.Search)+"%")
		}
		if f.Limit > 0 {
			page := f.Page
			if page == 0 {
				page = 1
			}
			q = q.Limit(f.Limit).Offset((page - 1) * f.Limit)
		}
		if e := q.Order("updated_at DESC,id").Find(&out).Error; e != nil {
			return e
		}
		for i := range out {
			out[i] = view(out[i])
		}
		return nil
	})
	return out, e
}
func (s *Service) Get(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) (Question, error) {
	var out Question
	e := s.within(ctx, t, p, false, "questions.read", func(tx *gorm.DB, p identity.Principal) error { var e error; out, e = get(tx, p.User.ID, id); return e })
	return view(out), e
}
func classify(tx *gorm.DB, p identity.Principal, q *Question, assigned bool) error {
	sub, e := academic.QuestionSubjectTx(tx, p, q.SubjectID, assigned)
	if e != nil {
		return e
	}
	q.SubjectName = sub.VietnameseName
	if q.SubjectName == "" {
		q.SubjectName = sub.Name
	}
	q.TopicName = ""
	if topic, e := content.QuestionCatalogTx(tx, p, q.SubjectID, q.TopicID, ""); e != nil {
		return e
	} else if topic != nil {
		q.TopicName = topic.Name
	}

	if q.FolderID != nil {
		if _, e = folder(tx, p.User.ID, *q.FolderID); e != nil {
			return e
		}
	}
	q.Keyword = keyword(q.Content, q.SubjectName, q.TopicName, q.Explanation)
	return nil
}
func (s *Service) Save(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, in Input) (Question, error) {
	var out Question
	create := id == uuid.Nil
	permission := "questions.update"
	if create {
		permission = "questions.create"
	}
	e := s.within(ctx, t, p, true, permission, func(tx *gorm.DB, p identity.Principal) error {
		var e error
		if create {
			out = Question{Record: record(), TeacherID: p.User.ID, Origin: "MANUAL", DefaultPoints: 1, Revision: 1}
			if in.Content == nil || in.Type == nil || in.Difficulty == nil || in.Options == nil || in.CorrectOptionIDs == nil {
				return invalid("Thiếu nội dung, loại câu hỏi hoặc đáp án")
			}
		} else {
			out, e = get(tx, p.User.ID, id)
			if e != nil {
				return e
			}
		}
		onlyDisabled := in.Disabled != nil && in.SubjectID == nil && in.SubjectName == nil && in.TopicID == nil && in.TopicName == nil && in.FolderID == nil && in.Content == nil && in.Type == nil && in.Difficulty == nil && in.Options == nil && in.CorrectOptionIDs == nil && in.DefaultPoints == nil && in.Explanation == nil
		if e = apply(&out, in); e != nil {
			return e
		}
		if !onlyDisabled || create {
			if e = classify(tx, p, &out, true); e != nil {
				return e
			}
		}
		action := "question.created"
		if !create {
			out.Revision++
			out.UpdatedAt = time.Now().UTC()
			action = "question.updated"
		}
		if create {
			e = tx.Create(&out).Error
		} else {
			e = tx.Save(&out).Error
		}
		if e != nil {
			return e
		}
		return s.audit(tx, p, out.ID, action)
	})
	return view(out), e
}
func (s *Service) Delete(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) error {
	return s.within(ctx, t, p, true, "questions.delete", func(tx *gorm.DB, p identity.Principal) error {
		q, e := get(tx, p.User.ID, id)
		if e != nil {
			return e
		}
		if e = tx.Model(&q).Updates(map[string]any{"deleted_at": time.Now().UTC(), "updated_at": time.Now().UTC(), "revision": q.Revision + 1}).Error; e != nil {
			return e
		}
		if q.ImageObjectID != nil {
			if e = retireImage(tx, *q.ImageObjectID); e != nil {
				return e
			}
		}
		return s.audit(tx, p, id, "question.deleted")
	})
}
func validateIDs(ids []uuid.UUID) error {
	if len(ids) == 0 || len(ids) > 500 {
		return invalid("Chọn từ 1 đến 500 câu hỏi")
	}
	seen := map[uuid.UUID]bool{}
	for _, id := range ids {
		if id == uuid.Nil || seen[id] {
			return invalid("Mã câu hỏi không hợp lệ hoặc trùng lặp")
		}
		seen[id] = true
	}
	return nil
}
func (s *Service) Move(ctx context.Context, t tenancy.Tenant, p identity.Principal, in MoveInput, toFolder bool) (map[string]any, error) {
	out := map[string]any{}
	if e := validateIDs(in.QuestionIDs); e != nil {
		return out, e
	}
	e := s.within(ctx, t, p, true, "questions.update", func(tx *gorm.DB, p identity.Principal) error {
		rows := []Question{}
		if e := tx.Where("teacher_id=? AND id IN ? AND deleted_at IS NULL", p.User.ID, in.QuestionIDs).Find(&rows).Error; e != nil {
			return e
		}
		if len(rows) != len(in.QuestionIDs) {
			return gorm.ErrRecordNotFound
		}
		if toFolder {
			if in.FolderID != nil {
				if _, e := folder(tx, p.User.ID, *in.FolderID); e != nil {
					return e
				}
			}
			if e := tx.Model(&Question{}).Where("id IN ?", in.QuestionIDs).Updates(map[string]any{"folder_id": in.FolderID, "updated_at": time.Now().UTC(), "revision": gorm.Expr("revision+1")}).Error; e != nil {
				return e
			}
			out = map[string]any{"movedCount": len(rows), "folderId": in.FolderID}
		} else {
			if in.SubjectID == uuid.Nil {
				return invalid("Chọn môn học đích")
			}
			name := strings.TrimSpace(in.NewTopicName)
			if name != "" && in.TopicID != nil {
				return invalid("Chỉ chọn chủ đề có sẵn hoặc tạo mới")
			}
			if _, e := academic.QuestionSubjectTx(tx, p, in.SubjectID, false); e != nil {
				return e
			}
			top, e := content.QuestionCatalogTx(tx, p, in.SubjectID, in.TopicID, name)
			if e != nil {
				return e
			}
			if top != nil {
				in.TopicID = &top.ID
			}

			byID := map[uuid.UUID]Question{}
			for _, q := range rows {
				q.SubjectID = in.SubjectID
				q.TopicID = in.TopicID
				q.Revision++
				q.UpdatedAt = time.Now().UTC()
				if e := classify(tx, p, &q, false); e != nil {
					return e
				}
				if e := tx.Save(&q).Error; e != nil {
					return e
				}
				byID[q.ID] = view(q)
			}
			ordered := []Question{}
			for _, id := range in.QuestionIDs {
				ordered = append(ordered, byID[id])
			}
			out = map[string]any{"topic": top, "questions": ordered}
		}
		for _, id := range in.QuestionIDs {
			if e := s.audit(tx, p, id, "question.moved"); e != nil {
				return e
			}
		}
		return nil
	})
	return out, e
}
