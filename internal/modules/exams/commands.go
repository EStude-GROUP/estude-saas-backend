package exams

import (
	"context"
	"encoding/json"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/EStude-IUH/estude-backend/internal/modules/gradebook"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/modules/questionbank"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"math"
	"sort"
	"strings"
)

type ItemInput struct {
	QuestionID  uuid.UUID `json:"questionId"`
	Points      float64   `json:"points"`
	Order       int       `json:"order"`
	SubjectID   string    `json:"subjectId,omitempty"`
	SubjectName string    `json:"subjectName,omitempty"`
	TopicID     string    `json:"topicId,omitempty"`
	TopicName   string    `json:"topicName,omitempty"`
	// AnswerMode is read for essay questions only (TYPED, PHOTO or BOTH).
	AnswerMode string `json:"answerMode,omitempty"`
}
type Input struct {
	CourseOfferingID      *uuid.UUID  `json:"courseOfferingId,omitempty"`
	Title                 string      `json:"title"`
	SubjectID             uuid.UUID   `json:"subjectId"`
	ClassID               uuid.UUID   `json:"classId"`
	TermID                uuid.UUID   `json:"termId"`
	SubjectName           string      `json:"subjectName"`
	ClassName             string      `json:"className"`
	TopicName             string      `json:"topicName"`
	Description           string      `json:"description"`
	LessonID              *uuid.UUID  `json:"lessonId"`
	AssessmentPurpose     string      `json:"assessmentPurpose"`
	RequiredForCompletion *bool       `json:"requiredForCompletion"`
	CompletionRule        string      `json:"completionRule"`
	RequiresAccessCode    *bool       `json:"requiresAccessCode"`
	AccessCode            *string     `json:"accessCode"`
	Questions             []ItemInput `json:"questions"`
	Settings              Settings    `json:"settings"`
	Revision              *int64      `json:"revision"`
	StudentIDs            []uuid.UUID `json:"studentIds,omitempty"`
	Reason                string      `json:"reason,omitempty"`
	RequestKey            string      `json:"requestKey,omitempty"`
}

func (s *Service) lesson(tx *gorm.DB, p identity.Principal, v Exam, publish bool) error {
	if v.LessonID == nil {
		return nil
	}
	l, t, e := content.AuthorizeTeacherLessonTx(tx, p, *v.LessonID)
	if e != nil {
		return e
	}
	if t.CourseOfferingID != nil && (v.CourseOfferingID == nil || *t.CourseOfferingID != *v.CourseOfferingID) {
		return invalid("Bài học không thuộc môn học theo lớp của đề")
	}
	if t.ClassID != v.ClassID || t.SubjectID != v.SubjectID || l.Status == "ARCHIVED" || t.Status == "ARCHIVED" {
		return invalid("Bài học không thuộc lớp/môn hợp lệ")
	}
	if publish && (l.Status != "PUBLISHED" || t.Status != "PUBLISHED") {
		return invalid("Cần công bố bài học/chủ đề trước khi phát đề")
	}
	return nil
}
func (s *Service) definition(tx *gorm.DB, p identity.Principal, in Input, old *Exam) (Exam, error) {
	now := s.now()
	v := Exam{Record: record(now), TeacherID: p.User.ID, AssessmentPurpose: "REGULAR", RequiredForCompletion: true, CompletionRule: "FINALIZED", AudienceProvenance: "SNAPSHOT", ResultStatus: "UNPUBLISHED"}
	if old != nil {
		v = *old
		if in.Revision != nil && *in.Revision != v.Revision {
			return v, conflict("Đề vừa thay đổi; tải lại")
		}
	}
	v.Title = strings.TrimSpace(in.Title)
	v.Description = strings.TrimSpace(in.Description)
	v.TopicName = strings.TrimSpace(in.TopicName)
	v.ClassID = in.ClassID
	v.SubjectID = in.SubjectID
	v.TermID = in.TermID
	v.Settings = in.Settings
	if in.LessonID != nil {
		v.LessonID = in.LessonID
	}
	if in.AssessmentPurpose != "" {
		v.AssessmentPurpose = in.AssessmentPurpose
	}
	if in.RequiredForCompletion != nil {
		v.RequiredForCompletion = *in.RequiredForCompletion
	}
	if in.CompletionRule != "" {
		v.CompletionRule = in.CompletionRule
	}
	if len([]rune(v.Title)) < 1 || len([]rune(v.Title)) > 200 || len([]rune(v.Description)) > 2000 || len([]rune(v.TopicName)) > 120 || !map[string]bool{"REGULAR": true, "PRACTICE": true, "MOCK_MIDTERM": true, "MOCK_FINAL": true}[v.AssessmentPurpose] || !map[string]bool{"FINALIZED": true, "PASSED": true}[v.CompletionRule] {
		return v, invalid("Nội dung đề không hợp lệ")
	}
	if e := validateSettings(&v.Settings); e != nil {
		return v, e
	}
	if len(in.Questions) > 500 || in.Questions == nil {
		return v, invalid("Danh sách câu hỏi không hợp lệ")
	}
	var bindErr error
	workspace := in.CourseOfferingID
	if old != nil && workspace == nil {
		workspace = old.CourseOfferingID
	}
	v.CourseOfferingID, bindErr = academic.BindCourseTx(tx, p, v.ClassID, v.SubjectID, v.TermID, workspace, "PLAN")
	if bindErr != nil {
		return v, bindErr
	}
	if old != nil && old.CourseOfferingID != nil && (v.CourseOfferingID == nil || *old.CourseOfferingID != *v.CourseOfferingID) {
		return v, invalid("Không chuyển đề sang môn học theo lớp khác")
	}
	c, e := s.teacher(tx, p, v, "PLAN")
	if e != nil {
		return v, e
	}
	if _, e = academic.ExamWindowTx(tx, v.ClassID, v.SubjectID, v.TermID, v.Settings.StartsAt, v.Settings.EndsAt, "PLAN", now); e != nil {
		return v, e
	}
	v.SubjectName = c.Subject.VietnameseName
	if v.SubjectName == "" {
		v.SubjectName = c.Subject.Name
	}
	v.ClassName = c.Class.Name
	existing := map[uuid.UUID]Question{}
	if old != nil {
		rows, e := decodeQuestions(old.Questions)
		if e != nil {
			return v, e
		}
		for _, q := range rows {
			existing[q.QuestionID] = q
		}
	}
	ids := []uuid.UUID{}
	seen := map[uuid.UUID]bool{}
	orders := map[int]bool{}
	total, roundedTotal := int64(0), int64(0)
	for i, item := range in.Questions {
		if item.QuestionID == uuid.Nil || seen[item.QuestionID] || item.Order < 0 || orders[item.Order] || math.IsNaN(item.Points) || math.IsInf(item.Points, 0) || item.Points < 0.01 || item.Points > 10 {
			return v, invalid("Câu hỏi trùng hoặc điểm/thứ tự không hợp lệ")
		}
		seen[item.QuestionID] = true
		orders[item.Order] = true
		total += int64(math.Round(item.Points * 1e6))
		points, e := gradebook.Normalize(item.Points, 10, 10)
		if e != nil {
			return v, e
		}
		in.Questions[i].Points = points
		roundedTotal += int64(math.Round(points * 100))
		if _, ok := existing[item.QuestionID]; !ok {
			ids = append(ids, item.QuestionID)
		}
	}
	if total > 10000000 || roundedTotal > 1000 {
		return v, invalid("Tổng điểm đề không được vượt quá 10")
	}
	v.TotalPoints = float64(roundedTotal) / 100
	if v.Settings.PassingScore != nil && (!gradebook.ValidScore(*v.Settings.PassingScore, v.TotalPoints)) {
		return v, invalid("Điểm đạt ngoài thang điểm đề")
	}
	if v.CompletionRule == "PASSED" && v.Settings.PassingScore == nil {
		return v, invalid("Cần cấu hình điểm đạt")
	}
	if len(ids) > 0 {
		snaps, e := questionbank.FreezeTx(tx, p, v.SubjectID, ids)
		if e != nil {
			return v, e
		}
		for _, snap := range snaps {
			q, e := questionbank.DecodeSnapshot(snap)
			if e != nil {
				return v, e
			}
			existing[q.ID] = Question{QuestionID: q.ID, SnapshotID: snap.ID, SubjectID: q.SubjectID, SubjectName: q.SubjectName, TopicID: q.TopicID, TopicName: q.TopicName, Content: q.Content, Type: q.Type, Difficulty: q.Difficulty, Options: q.Options, CorrectOptionIDs: q.CorrectOptionIDs, Explanation: q.Explanation, ImageObjectID: snap.ImageObjectID, ImageEnabled: snap.ImageObjectID != nil, ImageLayout: q.ImageLayout}
		}
	}
	rows := []Question{}
	for _, item := range in.Questions {
		q := existing[item.QuestionID]
		if q.SubjectID != v.SubjectID || q.QuestionResolution != "" {
			return v, invalid("Câu hỏi không thuộc môn hoặc đã xử lý lỗi")
		}
		q.Points = gradebook.Quantize(item.Points)
		q.Order = item.Order
		q.AnswerMode = ""
		if q.Type == "ESSAY" {
			mode, e := normalizeAnswerMode(item.AnswerMode)
			if e != nil {
				return v, e
			}
			q.AnswerMode = mode
		}
		rows = append(rows, q)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Order < rows[j].Order })
	v.Questions = encodeQuestions(rows)
	if in.RequiresAccessCode != nil {
		v.RequiresAccessCode = *in.RequiresAccessCode
	}
	if !v.RequiresAccessCode {
		v.AccessCodeHash = nil
	} else if in.AccessCode != nil {
		code := strings.TrimSpace(*in.AccessCode)
		if len(code) < 4 || len(code) > 64 {
			return v, invalid("Mã vào thi phải có 4–64 byte")
		}
		h, e := bcrypt.GenerateFromPassword([]byte(code), bcrypt.DefaultCost)
		if e != nil {
			return v, e
		}
		hash := string(h)
		v.AccessCodeHash = &hash
	}
	if v.RequiresAccessCode && v.AccessCodeHash == nil {
		return v, invalid("Cần nhập mã vào thi")
	}
	if e = s.lesson(tx, p, v, v.Published); e != nil {
		return v, e
	}
	v.Keyword = strings.ToLower(v.Title + " " + v.SubjectName + " " + v.ClassName)
	return v, nil
}
func (s *Service) Save(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, in Input) (map[string]any, error) {
	var out map[string]any
	permission := "exams.update"
	if id == uuid.Nil {
		permission = "exams.create"
	}
	e := s.within(ctx, t, p, true, permission, func(tx *gorm.DB, p identity.Principal) error {
		var old *Exam
		action := "EXAM_CREATED"
		if id != uuid.Nil {
			v, e := load(tx, id)
			if e != nil {
				return e
			}
			if _, e = s.teacher(tx, p, v, "PLAN"); e != nil {
				return e
			}
			if v.ArchivedAt != nil || v.Published && status(v, s.now()) != "SCHEDULED" {
				return conflict("Chỉ sửa đề chưa bắt đầu")
			}
			var n int64
			if e = tx.Model(&Attempt{}).Where("exam_id=?", id).Count(&n).Error; e != nil {
				return e
			}
			if n > 0 {
				return conflict("Đã có lượt làm; không thể sửa đề")
			}
			old = &v
			action = "EXAM_UPDATED"
		}
		v, e := s.definition(tx, p, in, old)
		if e != nil {
			return e
		}
		if old != nil && old.Published {
			if !v.Settings.StartsAt.After(s.now()) || v.ClassID != old.ClassID || v.SubjectID != old.SubjectID || v.TermID != old.TermID || !sameID(v.LessonID, old.LessonID) || v.TotalPoints != old.TotalPoints || v.AssessmentPurpose != old.AssessmentPurpose {
				return invalid("Không đổi context/thang điểm hoặc đưa lịch về quá khứ sau công bố")
			}
		}
		if old != nil && old.MakeupOfExamID != nil {
			if e = s.validateMakeup(tx, p, v); e != nil {
				return e
			}
		}
		if old != nil {
			v.Revision++
			v.UpdatedAt = s.now()
		}
		if e = tx.Save(&v).Error; e != nil {
			return e
		}
		if old != nil && old.Published {
			if e = s.notifyChangeTx(tx, v, "UPDATED"); e != nil {
				return e
			}
			if v.MakeupOfExamID == nil {
				if _, e = s.ensureItem(tx, p.User.ID, v); e != nil {
					return e
				}
			}
			if v.LessonID != nil {
				if e = content.BumpRequirementsTx(tx, *v.LessonID); e != nil {
					return e
				}
			}
		}
		if e = s.audit(tx, v, nil, p.User.ID, action, "", old, v); e != nil {
			return e
		}
		out, e = s.examView(tx, p, v, false)
		return e
	})
	return out, e
}
func sameID(a, b *uuid.UUID) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }
func (s *Service) ensureItem(tx *gorm.DB, actor uuid.UUID, v Exam) (gradebook.Item, error) {
	root := v
	if v.MakeupOfExamID != nil {
		var e error
		root, e = load(tx, *v.MakeupOfExamID)
		if e != nil {
			return gradebook.Item{}, e
		}
	}
	c, e := academic.AssignmentContextTx(tx, root.ClassID, root.SubjectID, root.TermID, "READ", s.now())
	if e != nil {
		return gradebook.Item{}, e
	}
	if root.PublishedAt == nil {
		return gradebook.Item{}, conflict("Nguồn điểm chưa công bố")
	}
	state := "ACTIVE"
	if root.ArchivedAt != nil || root.DeletedAt != nil {
		state = "ARCHIVED"
	}
	return gradebook.EnsureSourceTx(tx, gradebook.Item{CourseOfferingID: root.CourseOfferingID, ClassID: root.ClassID, SubjectID: root.SubjectID, AcademicYearID: c.Year.ID, TermID: root.TermID, SourceType: "EXAM", SourceID: root.ID, Title: root.Title, MaxScore: root.TotalPoints, AssessmentPurpose: root.AssessmentPurpose, Status: state, CreatedByID: root.TeacherID, PublishedAt: *root.PublishedAt}, actor)
}
func (s *Service) Publish(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) (map[string]any, error) {
	var out map[string]any
	e := s.within(ctx, t, p, true, "exams.publish", func(tx *gorm.DB, p identity.Principal) error {
		v, e := load(tx, id)
		if e != nil {
			return e
		}
		if _, e = s.teacher(tx, p, v, "PLAN"); e != nil {
			return e
		}
		if v.ArchivedAt != nil {
			return conflict("Đề đã lưu trữ")
		}
		if v.Published {
			out, e = s.examView(tx, p, v, false)
			return e
		}
		qs, e := decodeQuestions(v.Questions)
		if e != nil {
			return e
		}
		if len(qs) == 0 || v.TotalPoints <= 0 || !v.Settings.EndsAt.After(s.now()) {
			return invalid("Đề cần câu hỏi hợp lệ và chưa hết lịch mở")
		}
		if _, e = academic.ExamWindowTx(tx, v.ClassID, v.SubjectID, v.TermID, v.Settings.StartsAt, v.Settings.EndsAt, "PLAN", s.now()); e != nil {
			return e
		}
		if e = s.lesson(tx, p, v, true); e != nil {
			return e
		}
		if v.MakeupOfExamID != nil {
			if e = s.validateMakeup(tx, p, v); e != nil {
				return e
			}
		}
		rows, us, e := academic.AssignmentRosterTx(tx, v.ClassID, s.now())
		if e != nil {
			return e
		}
		byID := map[uuid.UUID]identity.User{}
		for _, u := range us {
			byID[u.ID] = u
		}
		selected := map[uuid.UUID]bool{}
		if v.MakeupOfExamID != nil {
			var m makeupContext
			if e = json.Unmarshal(v.MakeupContext, &m); e != nil {
				return e
			}
			for _, id := range m.StudentIDs {
				selected[id] = true
			}
		}
		recipients := []Recipient{}
		for _, r := range rows {
			u, ok := byID[r.StudentID]
			if !ok || len(selected) > 0 && !selected[r.StudentID] {
				continue
			}
			recipients = append(recipients, Recipient{ID: uuid.New(), ExamID: v.ID, StudentID: u.ID, EnrollmentID: r.ID, StudentName: u.FullName, StudentCode: u.AccountName, AssignedAt: s.now()})
		}
		if v.MakeupOfExamID != nil && len(recipients) != len(selected) {
			return conflict("Danh sách thi bù đã có học sinh rời lớp")
		}
		now := s.now()
		v.Published = true
		v.PublishedAt = &now
		v.Revision++
		v.UpdatedAt = now
		if e = tx.Save(&v).Error; e != nil {
			return e
		}
		if len(recipients) > 0 {
			if e = tx.Create(&recipients).Error; e != nil {
				return e
			}
		}
		if _, e = s.ensureItem(tx, p.User.ID, v); e != nil {
			return e
		}
		if e = tx.Exec("INSERT INTO exam_scoring_versions(id,exam_id,version,questions,actor_id,reason) VALUES(?,?,1,?,?,?)", uuid.New(), v.ID, v.Questions, p.User.ID, "EXAM_PUBLISHED").Error; e != nil {
			return e
		}
		if v.LessonID != nil {
			if e = content.BumpRequirementsTx(tx, *v.LessonID); e != nil {
				return e
			}
		}
		if e = s.notifyChangeTx(tx, v, "PUBLISHED"); e != nil {
			return e
		}
		if e = s.audit(tx, v, nil, p.User.ID, "EXAM_PUBLISHED", "", nil, map[string]any{"audienceCount": len(recipients), "revision": v.Revision}); e != nil {
			return e
		}
		out, e = s.examView(tx, p, v, false)
		return e
	})
	return out, e
}
