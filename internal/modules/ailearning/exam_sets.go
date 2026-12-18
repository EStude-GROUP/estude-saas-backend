package ailearning

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/exams"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type ExamSetSection struct {
	Key        string  `json:"key"`
	Title      string  `json:"title"`
	Type       string  `json:"type"`
	Count      int     `json:"count"`
	PointsEach float64 `json:"pointsEach"`
	Difficulty string  `json:"difficulty"`
	Enabled    bool    `json:"enabled"`
}
type ExamSetUnit struct {
	Key        string       `json:"key"`
	SectionKey string       `json:"sectionKey"`
	Difficulty string       `json:"difficulty"`
	Count      int          `json:"count"`
	JobID      uuid.UUID    `json:"jobId"`
	Job        *QuestionJob `json:"job,omitempty" gorm:"-"`
}
type ExamSetInput struct {
	Template           *ExamSetTemplate `json:"template,omitempty"`
	Title              string           `json:"title"`
	SubjectID          uuid.UUID        `json:"subjectId"`
	MaterialID         uuid.UUID        `json:"materialId"`
	SourceFocus        string           `json:"sourceFocus"`
	BlueprintCode      string           `json:"blueprintCode"`
	Minutes            int              `json:"minutes"`
	IncludeExplanation bool             `json:"includeExplanation"`
	PreferFigures      bool             `json:"preferFigures"`
	Sections           []ExamSetSection `json:"sections"`
	Plan               []ExamSetUnit    `json:"plan"`
}
type ExamSetTemplate struct {
	ID       uuid.UUID                 `json:"id"`
	Name     string                    `json:"name"`
	Revision int64                     `json:"revision"`
	Config   exams.PrintTemplateConfig `json:"config"`
}
type ExamSetItem struct {
	QuestionID uuid.UUID `json:"questionId"`
	Points     float64   `json:"points"`
}
type ExamSet struct {
	ID         uuid.UUID     `json:"id"`
	TeacherID  uuid.UUID     `json:"-"`
	ClientKey  string        `json:"-"`
	Input      ExamSetInput  `json:"input" gorm:"serializer:json;type:jsonb"`
	Units      []ExamSetUnit `json:"units" gorm:"serializer:json;type:jsonb"`
	FolderID   *uuid.UUID    `json:"folderId"`
	FolderName string        `json:"folderName"`
	Items      []ExamSetItem `json:"items" gorm:"serializer:json;type:jsonb"`
	ApprovedAt *time.Time    `json:"approvedAt"`
	CreatedAt  time.Time     `json:"createdAt"`
	UpdatedAt  time.Time     `json:"updatedAt"`
	Status     string        `json:"status" gorm:"-"`
	Quantity   int           `json:"quantity" gorm:"-"`
	Completed  int           `json:"completed" gorm:"-"`
}

func (ExamSet) TableName() string { return "ai_exam_sets" }

func validateExamSet(in ExamSetInput) error {
	if in.Template != nil && (in.Template.ID == uuid.Nil || in.Template.Revision < 1) {
		return invalid("Mẫu bộ đề không hợp lệ")
	}
	if strings.TrimSpace(in.Title) == "" || len([]rune(in.Title)) > 80 || in.SubjectID == uuid.Nil || in.MaterialID == uuid.Nil || in.Minutes < 1 || in.Minutes > 600 || len(in.BlueprintCode) > 80 || len(in.SourceFocus) > 4000 || len(in.Sections) < 1 || len(in.Sections) > 10 || len(in.Plan) < 1 || len(in.Plan) > 40 {
		return invalid("Thông tin bộ đề không hợp lệ")
	}
	sections := map[string]ExamSetSection{}
	counts := map[string]int{}
	total := 0
	for _, section := range in.Sections {
		if section.Key == "" || len(section.Key) > 80 || sections[section.Key].Key != "" || len([]rune(section.Title)) > 200 {
			return invalid("Phần đề không hợp lệ")
		}
		if section.Enabled {
			if !validGeneratedType(section.Type) || section.Count < 1 || section.Count > 200 || math.IsNaN(section.PointsEach) || math.IsInf(section.PointsEach, 0) || section.PointsEach <= 0 || section.PointsEach > 10 {
				return invalid("Số câu hoặc điểm của phần đề không hợp lệ")
			}
			total += section.Count
		}
		sections[section.Key] = section
	}
	keys := map[string]bool{}
	for _, unit := range in.Plan {
		section, ok := sections[unit.SectionKey]
		if !ok || !section.Enabled || unit.Key == "" || len(unit.Key) > 100 || keys[unit.Key] || unit.Count < 1 || unit.Count > 200 || (section.Difficulty != "MIXED" && section.Difficulty != unit.Difficulty) {
			return invalid("Các đợt tạo không khớp cấu trúc đề")
		}
		keys[unit.Key] = true
		if err := validateQuestionJob(examSetGenerateInput(in, section, unit)); err != nil {
			return err
		}
		counts[unit.SectionKey] += unit.Count
	}
	for _, section := range in.Sections {
		if section.Enabled && counts[section.Key] != section.Count {
			return invalid("Số câu các đợt tạo không khớp phần đề")
		}
	}
	if total < 1 || total > 200 {
		return invalid("Mỗi bộ đề từ 1 đến 200 câu")
	}
	return nil
}
func examSetGenerateInput(in ExamSetInput, section ExamSetSection, unit ExamSetUnit) GenerateInput {
	objective := []rune(section.Title + " của " + strings.TrimSpace(in.Title))
	if len(objective) > 160 {
		objective = objective[:160]
	}
	return GenerateInput{MaterialID: in.MaterialID, SubjectID: &in.SubjectID, SourceFocus: in.SourceFocus, LearningObjective: string(objective), QuestionType: section.Type, Difficulty: unit.Difficulty, Quantity: unit.Count, IncludeExplanation: in.IncludeExplanation, PreferFigures: in.PreferFigures, DefaultPoints: &section.PointsEach}
}
func (s *Service) CreateExamSet(ctx context.Context, t tenancy.Tenant, p identity.Principal, in ExamSetInput, key string) (ExamSet, error) {
	var out ExamSet
	// Server-owned job identifiers are never accepted from the client.
	for i := range in.Plan {
		in.Plan[i].JobID = uuid.Nil
		in.Plan[i].Job = nil
	}
	if err := validateExamSet(in); err != nil {
		return out, err
	}
	if key == "" || len(key) > 120 || strings.IndexFunc(key, func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
		return out, invalid("Idempotency-Key không hợp lệ")
	}
	err := s.within(ctx, t, p, "ai_questions.create", "TEACHER", func(tx *gorm.DB, p identity.Principal) error {
		err := tx.Where("teacher_id=? AND client_key=?", p.User.ID, key).Take(&out).Error
		if err == nil {
			a, _ := json.Marshal(in)
			b, _ := json.Marshal(out.Input)
			if string(a) != string(b) {
				return conflict("Khóa yêu cầu đã được dùng cho bộ đề khác")
			}
			return loadExamSet(tx, &out, true)
		}
		if err != gorm.ErrRecordNotFound {
			return err
		}
		if s.Provider == nil {
			return ai.ErrDisabled
		}
		if in.Template != nil {
			if _, err = identity.AuthorizeTx(tx, p, "system_settings.read", "exams.read", "questions.read"); err != nil {
				return err
			}
			var template exams.PrintTemplate
			if err = tx.Where("id=? AND deleted_at IS NULL", in.Template.ID).Take(&template).Error; err != nil {
				return err
			}
			if template.Revision != in.Template.Revision {
				return conflict("Mẫu đề đã thay đổi. Hãy chọn lại mẫu trước khi tạo bộ đề.")
			}
			// Keep an authoritative snapshot: later admin edits do not alter this paper.
			in.Template = &ExamSetTemplate{ID: template.ID, Name: template.Name, Revision: template.Revision, Config: template.Config}
		}
		var count int64
		if err = tx.Model(&ExamSet{}).Where("teacher_id=? AND EXISTS (SELECT 1 FROM ai_question_jobs j WHERE j.exam_set_id=ai_exam_sets.id AND j.status IN ('QUEUED','PROCESSING'))", p.User.ID).Count(&count).Error; err != nil {
			return err
		}
		if count >= 3 {
			return conflict("Bạn đã có 3 bộ đề đang chờ hoặc đang tạo")
		}
		if err = tx.Model(&QuestionJob{}).Where("status IN ('QUEUED','PROCESSING')").Count(&count).Error; err != nil {
			return err
		}
		if count+int64(len(in.Plan)) > 200 {
			return &academic.Error{Status: 429, Message: "Hàng đợi của trường đang đầy"}
		}
		now := time.Now().UTC()
		out = ExamSet{ID: uuid.New(), TeacherID: p.User.ID, ClientKey: key, Input: in, Units: append([]ExamSetUnit{}, in.Plan...), Items: []ExamSetItem{}, CreatedAt: now, UpdatedAt: now}
		for i := range out.Units {
			out.Units[i].JobID = uuid.New()
		}
		if err = tx.Create(&out).Error; err != nil {
			return err
		}
		sections := map[string]ExamSetSection{}
		for _, section := range in.Sections {
			sections[section.Key] = section
		}
		for _, unit := range out.Units {
			input := examSetGenerateInput(in, sections[unit.SectionKey], unit)
			src, err := sourceTx(tx, p, input)
			if err != nil {
				return err
			}
			job := QuestionJob{ExamSetID: &out.ID, ID: unit.JobID, TeacherID: p.User.ID, SessionID: p.Session.ID, ClientKey: "exam-set:" + unit.JobID.String(), Input: input, SourceHash: src.Object.Hash, Instruction: src.Instruction, Status: "QUEUED", Quantity: unit.Count, QuestionIDs: []uuid.UUID{}, DispatchID: uuid.New(), CreatedAt: now, UpdatedAt: now}
			if err = tx.Create(&job).Error; err != nil {
				return err
			}
			if err = emitQuestionJob(tx, job, 0); err != nil {
				return err
			}
		}
		return loadExamSet(tx, &out, true)
	})
	return out, err
}
func loadExamSet(tx *gorm.DB, out *ExamSet, details bool) error {
	var jobs []QuestionJob
	if err := tx.Where("exam_set_id=? AND teacher_id=?", out.ID, out.TeacherID).Find(&jobs).Error; err != nil {
		return err
	}
	for i := range jobs {
		if details {
			if err := loadQuestionJobResults(tx, &jobs[i]); err != nil {
				return err
			}
		}
	}
	return applyExamSetProgress(out, jobs, details)
}

func applyExamSetProgress(out *ExamSet, jobs []QuestionJob, details bool) error {
	byID := map[uuid.UUID]*QuestionJob{}
	for i := range jobs {
		byID[jobs[i].ID] = &jobs[i]
	}
	out.Status = "READY"
	out.Completed = 0
	out.Quantity = 0
	failed, processing, queued := false, false, false
	for i := range out.Units {
		job := byID[out.Units[i].JobID]
		if job == nil {
			return conflict("Thiếu đợt tạo của bộ đề")
		}
		out.Quantity += job.Quantity
		out.Completed += job.Completed
		if job.UpdatedAt.After(out.UpdatedAt) {
			out.UpdatedAt = job.UpdatedAt
		}
		failed = failed || job.Status == "FAILED"
		processing = processing || job.Status == "PROCESSING"
		queued = queued || job.Status == "QUEUED"
		if details {
			out.Units[i].Job = job
		}
	}
	if failed {
		out.Status = "FAILED"
	} else if processing || queued && out.Completed > 0 {
		out.Status = "PROCESSING"
	} else if queued {
		out.Status = "QUEUED"
	}
	if out.ApprovedAt != nil {
		out.Status = "APPROVED"
	}
	return nil
}
func (s *Service) ExamSets(ctx context.Context, t tenancy.Tenant, p identity.Principal) ([]ExamSet, error) {
	out := []ExamSet{}
	err := s.within(ctx, t, p, "ai_questions.create", "TEACHER", func(tx *gorm.DB, p identity.Principal) error {
		if err := tx.Where("teacher_id=?", p.User.ID).Order("created_at DESC,id").Limit(50).Find(&out).Error; err != nil {
			return err
		}
		if len(out) == 0 {
			return nil
		}
		ids := make([]uuid.UUID, len(out))
		for i := range out {
			ids[i] = out[i].ID
		}
		var jobs []QuestionJob
		if err := tx.Select("id,exam_set_id,status,quantity,completed,updated_at").Where("teacher_id=? AND exam_set_id IN ?", p.User.ID, ids).Find(&jobs).Error; err != nil {
			return err
		}
		grouped := map[uuid.UUID][]QuestionJob{}
		for _, job := range jobs {
			if job.ExamSetID != nil {
				grouped[*job.ExamSetID] = append(grouped[*job.ExamSetID], job)
			}
		}
		for i := range out {
			if err := applyExamSetProgress(&out[i], grouped[out[i].ID], false); err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}

// The exam wizard needs only approved sets, under the same permission as its bank picker.
func (s *Service) SavedExamSets(ctx context.Context, t tenancy.Tenant, p identity.Principal) ([]ExamSet, error) {
	out := []ExamSet{}
	err := s.within(ctx, t, p, "questions.read", "TEACHER", func(tx *gorm.DB, p identity.Principal) error {
		if err := tx.Where("teacher_id=? AND approved_at IS NOT NULL AND EXISTS (SELECT 1 FROM question_folders f WHERE f.id=ai_exam_sets.folder_id AND f.teacher_id=? AND f.deleted_at IS NULL)", p.User.ID, p.User.ID).Order("approved_at DESC,id").Find(&out).Error; err != nil {
			return err
		}
		for i := range out {
			out[i].Status = "APPROVED"
			out[i].Quantity = len(out[i].Items)
			out[i].Completed = len(out[i].Items)
		}
		return nil
	})
	return out, err
}
func (s *Service) GetExamSet(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, retry bool) (ExamSet, error) {
	var out ExamSet
	err := s.within(ctx, t, p, "ai_questions.create", "TEACHER", func(tx *gorm.DB, p identity.Principal) error {
		if err := tx.Where("id=? AND teacher_id=?", id, p.User.ID).Take(&out).Error; err != nil {
			return err
		}
		if retry && out.ApprovedAt == nil {
			var active, failed int64
			if err := tx.Model(&ExamSet{}).Where("teacher_id=? AND id<>? AND EXISTS (SELECT 1 FROM ai_question_jobs j WHERE j.exam_set_id=ai_exam_sets.id AND j.status IN ('QUEUED','PROCESSING'))", p.User.ID, id).Count(&active).Error; err != nil {
				return err
			}
			if active >= 3 {
				return conflict("Bạn đã có 3 bộ đề đang chờ hoặc đang tạo")
			}
			if err := tx.Model(&QuestionJob{}).Where("exam_set_id=? AND status='FAILED'", id).Count(&failed).Error; err != nil {
				return err
			}
			if err := tx.Model(&QuestionJob{}).Where("status IN ('QUEUED','PROCESSING')").Count(&active).Error; err != nil {
				return err
			}
			if active+failed > 200 {
				return conflict("Hàng đợi của trường đang đầy")
			}
			var jobs []QuestionJob
			if err := tx.Where("exam_set_id=? AND teacher_id=? AND status='FAILED'", id, p.User.ID).Find(&jobs).Error; err != nil {
				return err
			}
			for _, job := range jobs {
				src, err := sourceTx(tx, p, job.Input)
				if err != nil {
					return err
				}
				if src.Object.Hash != job.SourceHash || src.Instruction != job.Instruction {
					return conflict("Tài liệu hoặc cấu hình đã thay đổi; hãy tạo bộ đề mới")
				}
				job.Status = "QUEUED"
				job.Attempts = 0
				job.ErrorCode = nil
				job.SessionID = p.Session.ID
				job.DispatchID = uuid.New()
				job.LeaseToken = nil
				job.LeaseUntil = nil
				job.UpdatedAt = time.Now().UTC()
				if err = tx.Save(&job).Error; err != nil {
					return err
				}
				if err = emitQuestionJob(tx, job, 0); err != nil {
					return err
				}
			}
		}
		return loadExamSet(tx, &out, true)
	})
	return out, err
}

type ApprovedExamSet struct {
	Set       ExamSet    `json:"set"`
	Questions []Approved `json:"questions"`
}

func (s *Service) ApproveExamSet(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) (ApprovedExamSet, error) {
	var out ApprovedExamSet
	err := s.within(ctx, t, p, "ai_questions.approve", "TEACHER", func(tx *gorm.DB, p identity.Principal) error {
		if err := tx.Where("id=? AND teacher_id=?", id, p.User.ID).Take(&out.Set).Error; err != nil {
			return err
		}
		if err := loadExamSet(tx, &out.Set, true); err != nil {
			return err
		}
		if out.Set.ApprovedAt != nil {
			out.Questions = []Approved{}
			// Replaying a lost approval response must still supply the bank rows for
			// illustration attachment, without approving or creating anything again.
			bankIDs := make([]uuid.UUID, len(out.Set.Items))
			for i, item := range out.Set.Items {
				bankIDs[i] = item.QuestionID
			}
			var generated []Generated
			if err := tx.Where("teacher_id=? AND status='APPROVED' AND approved_question_id IN ?", p.User.ID, bankIDs).Find(&generated).Error; err != nil {
				return err
			}
			for _, g := range generated {
				bank, err := s.Bank.ApprovedAITx(tx, p.User.ID, *g.ApprovedQuestionID)
				if err == gorm.ErrRecordNotFound {
					continue
				}
				if err != nil {
					return err
				}
				out.Questions = append(out.Questions, Approved{GeneratedQuestion: g.view(), Question: bank})
			}
			return nil
		}
		if out.Set.Status != "READY" {
			return conflict("Bộ đề chưa tạo xong")
		}
		ids := []uuid.UUID{}
		points := map[uuid.UUID]float64{}
		for _, unit := range out.Set.Units {
			for _, question := range unit.Job.Questions {
				if question.Status == "REJECTED" {
					continue
				}
				ids = append(ids, question.ID)
				for _, section := range out.Set.Input.Sections {
					if section.Key == unit.SectionKey {
						points[question.ID] = section.PointsEach
					}
				}
			}
		}
		if len(ids) == 0 {
			return conflict("Bộ đề không còn câu hỏi để duyệt")
		}
		name := []rune("Đề AI — " + strings.TrimSpace(out.Set.Input.Title))
		if len(name) > 80 {
			name = name[:80]
		}
		folder, err := s.Bank.CreateAIFolderTx(tx, p, string(name))
		if err != nil {
			return err
		}
		out.Set.FolderID = &folder.ID
		out.Set.FolderName = folder.Name
		out.Questions, err = s.approveQuestionsTx(tx, p, ids, &folder.ID)
		if err != nil {
			return err
		}
		out.Set.Items = []ExamSetItem{}
		for _, approved := range out.Questions {
			out.Set.Items = append(out.Set.Items, ExamSetItem{QuestionID: approved.Question.ID, Points: points[approved.GeneratedQuestion.ID]})
		}
		now := time.Now().UTC()
		out.Set.ApprovedAt = &now
		out.Set.UpdatedAt = now
		out.Set.Status = "APPROVED"
		items, _ := json.Marshal(out.Set.Items)
		if err = tx.Model(&ExamSet{}).Where("id=?", id).Updates(map[string]any{"folder_id": folder.ID, "folder_name": folder.Name, "items": json.RawMessage(items), "approved_at": now, "updated_at": now}).Error; err != nil {
			return err
		}
		if err = audit(tx, p.User.ID, id, "ai.exam_set.approved"); err != nil {
			return err
		}
		return loadExamSet(tx, &out.Set, true)
	})
	return out, err
}
