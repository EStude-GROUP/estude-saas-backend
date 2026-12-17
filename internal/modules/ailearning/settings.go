package ailearning

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"io"
	"sort"
	"strings"
	"time"
)

type Level struct {
	Code        string `json:"code"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

var defaultLevels = []Level{{"EASY", "Dễ", "Nhận biết và ghi nhớ kiến thức trực tiếp."}, {"MEDIUM", "Trung bình", "Áp dụng và liên kết các ý trong tài liệu."}, {"HARD", "Khó", "Phân tích và suy luận từ nhiều thông tin."}}

type SettingsInput struct {
	Levels          []Level `json:"levels"`
	MaxQuestions    *int    `json:"maxQuestionsPerGeneration"`
	DefaultQuantity *int    `json:"defaultQuantity"`
}
type setting struct {
	OwnerKey        string  `gorm:"primaryKey"`
	Levels          []Level `gorm:"serializer:json;type:jsonb"`
	MaxQuestions    int
	DefaultQuantity int
	UpdatedBy       string
	UpdatedAt       time.Time
}

func (setting) TableName() string { return "ai_question_settings" }
func settingsTx(tx *gorm.DB, owner string) (map[string]any, error) {
	system := setting{OwnerKey: "system", Levels: defaultLevels, MaxQuestions: 200, DefaultQuantity: 5}
	var row setting
	e := tx.Where("owner_key='system'").Take(&row).Error
	configured := e == nil
	if e != nil && e != gorm.ErrRecordNotFound {
		return nil, e
	}
	if configured {
		system = row
	}
	if owner == "system" {
		return map[string]any{"levels": system.Levels, "maxQuestionsPerGeneration": system.MaxQuestions, "configured": configured}, nil
	}
	custom := []Level(nil)
	qty := min(5, system.MaxQuestions)
	e = tx.Where("owner_key=?", owner).Take(&row).Error
	if e != nil && e != gorm.ErrRecordNotFound {
		return nil, e
	}
	if e == nil {
		custom = row.Levels
		qty = min(row.DefaultQuantity, system.MaxQuestions)
	}
	effective := append([]Level{}, system.Levels...)
	if len(custom) > 0 {
		effective = append([]Level{}, custom...)
		for i, v := range effective {
			fallbacks := append(append([]Level{}, defaultLevels...), Level{"VERY_HARD", "Rất khó", "Tổng hợp, đánh giá và suy luận từ nhiều phần của tài liệu."})
			for i, def := range fallbacks {
				for _, systemLevel := range system.Levels {
					if systemLevel.Code == def.Code {
						fallbacks[i] = systemLevel
					}
				}
			}
			for _, def := range fallbacks {
				if def.Code == v.Code {
					if v.Label == "" {
						effective[i].Label = def.Label
					}
					if v.Description == "" {
						effective[i].Description = def.Description
					}
				}
			}
		}
	}
	return map[string]any{"systemLevels": system.Levels, "customLevels": custom, "effectiveLevels": effective, "maxQuestionsPerGeneration": system.MaxQuestions, "defaultQuantity": qty, "usingSystemDefaults": len(custom) == 0}, nil
}
func validateLevels(levels []Level, system bool) error {
	if !system && len(levels) == 0 {
		return nil
	}
	if len(levels) < 3 || len(levels) > 4 {
		return invalid("Cần 3 mức Dễ, Trung bình, Khó; có thể thêm Rất khó")
	}
	seen := map[string]bool{}
	for _, l := range levels {
		if seen[l.Code] || !map[string]bool{"EASY": true, "MEDIUM": true, "HARD": true, "VERY_HARD": true}[l.Code] || len([]rune(l.Label)) > 100 || len([]rune(l.Description)) > 2000 || system && (strings.TrimSpace(l.Label) == "" || strings.TrimSpace(l.Description) == "") {
			return invalid("Cấu hình độ khó không hợp lệ")
		}
		seen[l.Code] = true
	}
	if !seen["EASY"] || !seen["MEDIUM"] || !seen["HARD"] {
		return invalid("Thiếu mức độ khó bắt buộc")
	}
	return nil
}
func (s *Service) Settings(ctx context.Context, t tenancy.Tenant, p identity.Principal, system bool, in *SettingsInput) (map[string]any, error) {
	owner := p.User.ID.String()
	role := "TEACHER"
	permission := "teacher_settings.read"
	if in != nil {
		permission = "teacher_settings.update"
	}
	if system {
		owner = "system"
		role = "ADMIN"
		permission = "ai_settings.read"
		if in != nil {
			permission = "ai_settings.update"
		}
	}
	var out map[string]any
	e := s.within(ctx, t, p, permission, role, func(tx *gorm.DB, p identity.Principal) error {
		if in != nil {
			var row setting
			e := tx.Where("owner_key=?", owner).Take(&row).Error
			if e != nil && e != gorm.ErrRecordNotFound {
				return e
			}
			if e == gorm.ErrRecordNotFound {
				row = setting{OwnerKey: owner, Levels: []Level{}, MaxQuestions: 200, DefaultQuantity: 5}
				if system {
					row.Levels = defaultLevels
				}
			}
			if in.Levels != nil {
				in.Levels = append([]Level{}, in.Levels...)
				for i := range in.Levels {
					in.Levels[i].Label = strings.TrimSpace(in.Levels[i].Label)
					in.Levels[i].Description = strings.TrimSpace(in.Levels[i].Description)
				}
				sort.Slice(in.Levels, func(i, j int) bool {
					rank := map[string]int{"EASY": 0, "MEDIUM": 1, "HARD": 2, "VERY_HARD": 3}
					return rank[in.Levels[i].Code] < rank[in.Levels[j].Code]
				})
				if e = validateLevels(in.Levels, system); e != nil {
					return e
				}
				row.Levels = in.Levels
			}
			if in.MaxQuestions != nil {
				if !system || *in.MaxQuestions < 1 || *in.MaxQuestions > 200 {
					return invalid("Giới hạn phải từ 1 đến 200")
				}
				row.MaxQuestions = *in.MaxQuestions
			}
			if in.DefaultQuantity != nil {
				if system || *in.DefaultQuantity < 1 {
					return invalid("Số câu mặc định không hợp lệ")
				}
				sys, e := settingsTx(tx, "system")
				if e != nil {
					return e
				}
				if *in.DefaultQuantity > sys["maxQuestionsPerGeneration"].(int) {
					return invalid("Vượt số câu tối đa")
				}
				row.DefaultQuantity = *in.DefaultQuantity
			}
			row.UpdatedBy = p.User.ID.String()
			row.UpdatedAt = time.Now().UTC()
			if e = tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&row).Error; e != nil {
				return e
			}
			if e = audit(tx, p.User.ID, p.User.ID, "ai.settings.updated"); e != nil {
				return e
			}
		}
		var e error
		out, e = settingsTx(tx, owner)
		return e
	})
	return out, e
}

type DraftForm struct {
	MaterialID         string  `json:"materialId"`
	SubjectID          *string `json:"subjectId,omitempty"`
	TopicID            *string `json:"topicId,omitempty"`
	SourceFocus        string  `json:"sourceFocus,omitempty"`
	LearningObjective  string  `json:"learningObjective,omitempty"`
	QuestionType       string  `json:"questionType"`
	Difficulty         string  `json:"difficulty"`
	Quantity           int     `json:"quantity"`
	IncludeExplanation bool    `json:"includeExplanation"`
	PreferFigures      bool    `json:"preferFigures,omitempty"`
}
type DraftInput struct {
	Form            DraftForm         `json:"form"`
	QuestionIDs     []string          `json:"questionIds"`
	Edits           []json.RawMessage `json:"edits"`
	ExpectedVersion int64             `json:"expectedVersion"`
}
type draft struct {
	TeacherID string          `gorm:"primaryKey"`
	Payload   json.RawMessage `gorm:"type:jsonb"`
	Version   int64
	UpdatedAt time.Time
}

func (draft) TableName() string { return "ai_question_drafts" }
func (s *Service) Draft(ctx context.Context, t tenancy.Tenant, p identity.Principal, in *DraftInput) (any, error) {
	var out any
	e := s.within(ctx, t, p, "ai_questions.create", "TEACHER", func(tx *gorm.DB, p identity.Principal) error {
		var row draft
		e := tx.Where("teacher_id=?", p.User.ID).Take(&row).Error
		if e != nil && e != gorm.ErrRecordNotFound {
			return e
		}
		if in == nil && e == gorm.ErrRecordNotFound {
			return nil
		}
		if in != nil {
			if in.ExpectedVersion < 0 || in.QuestionIDs == nil || in.Edits == nil || len(in.QuestionIDs) > 200 || len(in.Edits) > 200 {
				return invalid("Bản nháp không hợp lệ hoặc vượt giới hạn")
			}
			if in.ExpectedVersion != row.Version {
				return conflict("Bản nháp đã thay đổi hoặc vượt giới hạn")
			}
			if !validGeneratedType(in.Form.QuestionType) || !map[string]bool{"EASY": true, "MEDIUM": true, "HARD": true, "VERY_HARD": true}[in.Form.Difficulty] || in.Form.Quantity < 0 || in.Form.Quantity > 200 || len([]rune(in.Form.SourceFocus)) > 200 || len([]rune(in.Form.LearningObjective)) > 500 {
				return invalid("Bản nháp vượt giới hạn")
			}
			for _, value := range []*string{&in.Form.MaterialID, in.Form.SubjectID, in.Form.TopicID} {
				if value != nil && *value != "" {
					id, e := uuid.Parse(*value)
					if e != nil || id == uuid.Nil {
						return invalid("Mã phân loại bản nháp không hợp lệ")
					}
				}
			}
			seen := map[string]bool{}
			for _, id := range in.QuestionIDs {
				if _, e := uuid.Parse(id); e != nil {
					return invalid("Mã câu hỏi không hợp lệ")
				}
				if seen[id] {
					return invalid("Câu hỏi trùng lặp")
				}
				seen[id] = true
				var n int64
				if e = tx.Model(&Generated{}).Where("id=? AND teacher_id=?", id, p.User.ID).Count(&n).Error; e != nil {
					return e
				}
				if n != 1 {
					return gorm.ErrRecordNotFound
				}
			}
			editSeen := map[string]bool{}
			for _, raw := range in.Edits {
				var edit struct {
					QuestionID string `json:"questionId"`
					Content    string `json:"content"`
					Difficulty string `json:"difficulty"`
					Options    []struct {
						ID    string `json:"id"`
						Label string `json:"label"`
						Text  string `json:"text"`
					} `json:"options"`
					CorrectOptionIDs []string `json:"correctOptionIds"`
					Explanation      string   `json:"explanation"`
				}
				dec := json.NewDecoder(bytes.NewReader(raw))
				dec.DisallowUnknownFields()
				if len(raw) > 120000 || dec.Decode(&edit) != nil || dec.Decode(&struct{}{}) != io.EOF || !seen[edit.QuestionID] || editSeen[edit.QuestionID] || len([]rune(edit.Content)) > 20000 || len([]rune(edit.Explanation)) > 20000 || len(edit.Options) > 4 || len(edit.CorrectOptionIDs) > 1 || !map[string]bool{"EASY": true, "MEDIUM": true, "HARD": true, "VERY_HARD": true}[edit.Difficulty] {
					return invalid("Bản sửa không hợp lệ")
				}
				for _, option := range edit.Options {
					if len(option.ID) > 50 || len(option.Label) > 50 || len([]rune(option.Text)) > 20000 {
						return invalid("Lựa chọn bản nháp vượt giới hạn")
					}
				}
				editSeen[edit.QuestionID] = true
			}
			payload, _ := json.Marshal(in)
			row = draft{p.User.ID.String(), payload, row.Version + 1, time.Now().UTC()}
			if e = tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&row).Error; e != nil {
				return e
			}
			out = map[string]any{"version": row.Version, "savedAt": row.UpdatedAt}
			return nil
		}
		var saved DraftInput
		if json.Unmarshal(row.Payload, &saved) != nil {
			return invalid("Không thể đọc bản nháp")
		}
		questions := []Question{}
		missing := []string{}
		for _, id := range saved.QuestionIDs {
			var g Generated
			e = tx.Where("id=? AND teacher_id=?", id, p.User.ID).Take(&g).Error
			if e == gorm.ErrRecordNotFound {
				missing = append(missing, id)
				continue
			}
			if e != nil {
				return e
			}
			questions = append(questions, g.view())
		}
		out = map[string]any{"form": saved.Form, "questionIds": saved.QuestionIDs, "edits": saved.Edits, "version": row.Version, "savedAt": row.UpdatedAt, "questions": questions, "missingQuestionIds": missing}
		return nil
	})
	return out, e
}
