package exams

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type PrintTemplateSection struct {
	Title       string  `json:"title"`
	Instruction string  `json:"instruction"`
	Type        string  `json:"type"`
	Count       int     `json:"count"`
	Points      float64 `json:"points"`
}

// PrintTemplateConfig affects template previews only, never an existing exam's
// schedule, marking policy or frozen question snapshot.
type PrintTemplateConfig struct {
	SubjectName       string                 `json:"subjectName,omitempty"`
	StructureCode     string                 `json:"structureCode,omitempty"`
	StructureNote     string                 `json:"structureNote,omitempty"`
	Sections          []PrintTemplateSection `json:"sections,omitempty"`
	Title             string                 `json:"title"`
	Subtitle          string                 `json:"subtitle"`
	SchoolMode        string                 `json:"schoolMode"`
	CustomSchoolName  string                 `json:"customSchoolName"`
	DateMode          string                 `json:"dateMode"`
	CustomDate        string                 `json:"customDate"`
	TimeMode          string                 `json:"timeMode"`
	CustomTime        string                 `json:"customTime"`
	DurationMinutes   int                    `json:"durationMinutes"`
	FontSize          int                    `json:"fontSize"`
	ShowCandidateInfo bool                   `json:"showCandidateInfo"`
	ShowCode          bool                   `json:"showCode"`
	ShowQuestionCount bool                   `json:"showQuestionCount"`
	ShowAnswerSheet   bool                   `json:"showAnswerSheet"`
	ShowAnswerKey     bool                   `json:"showAnswerKey"`
	FooterText        string                 `json:"footerText"`
}

type PrintTemplate struct {
	ID        uuid.UUID           `json:"id"`
	Name      string              `json:"name"`
	Config    PrintTemplateConfig `json:"config" gorm:"serializer:json;type:jsonb"`
	IsDefault bool                `json:"isDefault"`
	Revision  int64               `json:"revision"`
	DeletedAt *time.Time          `json:"-"`
	CreatedAt time.Time           `json:"createdAt"`
	UpdatedAt time.Time           `json:"updatedAt"`
}

func (PrintTemplate) TableName() string { return "exam_print_templates" }

type PrintTemplateInput struct {
	Name      string              `json:"name"`
	Config    PrintTemplateConfig `json:"config"`
	IsDefault bool                `json:"isDefault"`
	Revision  int64               `json:"revision"`
}

func (c *PrintTemplateConfig) validate() error {
	c.SubjectName = strings.TrimSpace(c.SubjectName)
	if len([]rune(c.SubjectName)) > 100 || len(c.StructureCode) > 50 || len([]rune(c.StructureNote)) > 1000 || len(c.Sections) > 10 {
		return invalid("Cấu trúc mẫu đề vượt giới hạn")
	}
	count := 0
	for i := range c.Sections {
		section := &c.Sections[i]
		section.Title = strings.TrimSpace(section.Title)
		if section.Title == "" || len([]rune(section.Title)) > 200 || len([]rune(section.Instruction)) > 2000 || section.Count < 1 || section.Count > 200 || math.IsNaN(section.Points) || math.IsInf(section.Points, 0) || section.Points <= 0 || section.Points > 100 {
			return invalid("Phần thi cần tên, 1–200 câu và tổng điểm lớn hơn 0, không quá 100")
		}
		if section.Type != "SINGLE_CHOICE" && section.Type != "TRUE_FALSE_SET" && section.Type != "SHORT_ANSWER" && section.Type != "ESSAY" {
			return invalid("Dạng câu hỏi của mẫu đề không hợp lệ")
		}
		count += section.Count
	}
	if count > 200 {
		return invalid("Mẫu đề tối đa 200 câu")
	}
	c.Title = strings.TrimSpace(c.Title)
	c.Subtitle = strings.TrimSpace(c.Subtitle)
	c.CustomSchoolName = strings.TrimSpace(c.CustomSchoolName)
	c.FooterText = strings.TrimSpace(c.FooterText)
	for _, value := range []struct {
		text  string
		limit int
	}{{c.Title, 200}, {c.Subtitle, 200}, {c.CustomSchoolName, 200}, {c.FooterText, 1000}} {
		if len([]rune(value.text)) > value.limit {
			return invalid("Nội dung mẫu đề vượt quá độ dài cho phép")
		}
	}
	if c.SchoolMode != "CURRENT" && c.SchoolMode != "HIDDEN" && c.SchoolMode != "CUSTOM" || c.SchoolMode == "CUSTOM" && c.CustomSchoolName == "" {
		return invalid("Chọn cách hiển thị tên trường hợp lệ")
	}
	if c.DateMode != "EXAM" && c.DateMode != "HIDDEN" && c.DateMode != "CUSTOM" || c.TimeMode != "EXAM" && c.TimeMode != "HIDDEN" && c.TimeMode != "CUSTOM" {
		return invalid("Cách hiển thị ngày hoặc giờ không hợp lệ")
	}
	if c.CustomDate != "" {
		if _, err := time.Parse("2006-01-02", c.CustomDate); err != nil {
			return invalid("Ngày kiểm tra không hợp lệ")
		}
	}
	if c.CustomTime != "" {
		if _, err := time.Parse("15:04", c.CustomTime); err != nil {
			return invalid("Giờ kiểm tra không hợp lệ")
		}
	}
	if c.DateMode == "CUSTOM" && c.CustomDate == "" || c.TimeMode == "CUSTOM" && c.CustomTime == "" {
		return invalid("Cần nhập ngày hoặc giờ tùy chỉnh")
	}
	if c.DurationMinutes < 0 || c.DurationMinutes > 1440 || c.FontSize < 12 || c.FontSize > 14 {
		return invalid("Thời lượng từ 0–1440 phút; cỡ chữ từ 12–14 pt")
	}
	return nil
}

func (s *Service) PrintTemplates(ctx context.Context, t tenancy.Tenant, p identity.Principal) ([]PrintTemplate, error) {
	out := []PrintTemplate{}
	err := s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		actor, err := identity.AuthorizeTx(tx, p, "system_settings.read", "exams.read", "questions.read")
		if err != nil {
			return err
		}
		if actor.User.Role != "ADMIN" && actor.User.Role != "TEACHER" {
			return identity.ErrForbidden
		}
		return tx.Where("deleted_at IS NULL").Order("is_default DESC,name,id").Find(&out).Error
	})
	return out, err
}

func (s *Service) SavePrintTemplate(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, in PrintTemplateInput, remove bool) (PrintTemplate, error) {
	var out PrintTemplate
	err := s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		actor, err := identity.AuthorizeTx(tx, p, "system_settings.update")
		if err != nil {
			return err
		}
		if actor.User.Role != "ADMIN" {
			return identity.ErrForbidden
		}
		// A single tenant row serializes creation/default switches/deletion so there
		// is always exactly one live default and stale revisions cannot overwrite.
		var lock struct{ ID int }
		if err = tx.Table("exam_print_template_state").Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=1").Take(&lock).Error; err != nil {
			return err
		}
		create := id == uuid.Nil
		if create {
			if remove || in.Revision != 0 {
				return invalid("Phiên bản mẫu đề không hợp lệ")
			}
			var count int64
			if err = tx.Model(&PrintTemplate{}).Where("deleted_at IS NULL").Count(&count).Error; err != nil {
				return err
			}
			if count >= 50 {
				return conflict("Mỗi trường có tối đa 50 mẫu đề")
			}
			out = PrintTemplate{ID: uuid.New(), Revision: 1, CreatedAt: s.now()}
		} else {
			if err = tx.Where("id=? AND deleted_at IS NULL", id).Take(&out).Error; err != nil {
				return err
			}
			if in.Revision != out.Revision {
				return conflict("Mẫu đề vừa thay đổi. Hãy tải lại trước khi lưu")
			}
			out.Revision++
		}
		action := "SAVED"
		if remove {
			if out.IsDefault {
				return conflict("Hãy đặt mẫu khác làm mặc định trước khi xóa mẫu này")
			}
			at := s.now()
			out.DeletedAt = &at
			action = "DELETED"
		} else {
			in.Name = strings.TrimSpace(in.Name)
			if len([]rune(in.Name)) < 2 || len([]rune(in.Name)) > 100 {
				return invalid("Tên mẫu đề từ 2–100 ký tự")
			}
			if err = in.Config.validate(); err != nil {
				return err
			}
			var count int64
			if err = tx.Model(&PrintTemplate{}).Where("deleted_at IS NULL AND lower(name)=lower(?) AND id<>?", in.Name, out.ID).Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				return conflict("Tên mẫu đề đã tồn tại")
			}
			if out.IsDefault && !in.IsDefault {
				return conflict("Hãy đặt mẫu khác làm mặc định trước")
			}
			if in.IsDefault {
				if err = tx.Model(&PrintTemplate{}).Where("is_default AND deleted_at IS NULL AND id<>?", out.ID).Updates(map[string]any{"is_default": false, "revision": gorm.Expr("revision+1"), "updated_at": s.now()}).Error; err != nil {
					return err
				}
			}
			out.Name = in.Name
			out.Config = in.Config
			out.IsDefault = in.IsDefault
		}
		out.UpdatedAt = s.now()
		if err = tx.Save(&out).Error; err != nil {
			return err
		}
		snapshot, err := json.Marshal(out)
		if err != nil {
			return err
		}
		return tx.Exec("INSERT INTO exam_print_template_audits(id,template_id,actor_id,action,snapshot,created_at) VALUES(?,?,?,?,?::jsonb,?)", uuid.New(), out.ID, actor.User.ID, action, string(snapshot), s.now()).Error
	})
	return out, err
}
