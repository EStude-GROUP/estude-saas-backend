package exams

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/modules/questionbank"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"sort"
	"strings"
	"time"
)

type makeupContext struct {
	StudentIDs []uuid.UUID `json:"studentIds"`
	Reason     string      `json:"reason"`
}
type Exception struct {
	Revision        int64     `json:"revision"`
	Reason          string    `json:"reason"`
	StartsAt        time.Time `json:"startsAt"`
	EndsAt          time.Time `json:"endsAt"`
	DurationMinutes int       `json:"durationMinutes"`
	AttemptsAllowed int       `json:"attemptsAllowed"`
	Kind            string    `json:"kind"`
	GrantedBy       uuid.UUID `json:"grantedBy,omitempty"`
	GrantedAt       time.Time `json:"grantedAt"`
}

func (s *Service) validateMakeup(tx *gorm.DB, p identity.Principal, v Exam) error {
	if v.MakeupOfExamID == nil {
		return nil
	}
	root, e := load(tx, *v.MakeupOfExamID)
	if e != nil {
		return e
	}
	if _, e = s.teacher(tx, p, root, "PLAN"); e != nil {
		return e
	}
	if !root.Published || root.MakeupOfExamID != nil || root.ArchivedAt != nil || root.ClassID != v.ClassID || root.SubjectID != v.SubjectID || root.TermID != v.TermID || !sameID(root.LessonID, v.LessonID) || v.RequiredForCompletion {
		return invalid("Đề thi bù không khớp bài gốc")
	}
	old, e := decodeQuestions(root.Questions)
	if e != nil {
		return e
	}
	qs, e := decodeQuestions(v.Questions)
	if e != nil {
		return e
	}
	for _, q := range qs {
		for _, r := range old {
			if q.QuestionID == r.QuestionID {
				return invalid("Thi bù phải dùng câu hỏi riêng")
			}
		}
	}
	var m makeupContext
	if json.Unmarshal(v.MakeupContext, &m) != nil || len(m.StudentIDs) == 0 {
		return invalid("Thiếu danh sách thi bù")
	}
	return nil
}

func (s *Service) Makeup(ctx context.Context, t tenancy.Tenant, p identity.Principal, rootID uuid.UUID, in Input) (map[string]any, error) {
	var out map[string]any
	if len(in.RequestKey) < 8 || len(in.RequestKey) > 100 || len(strings.TrimSpace(in.Reason)) < 3 || len([]rune(in.Reason)) > 1000 || len(in.StudentIDs) < 1 || len(in.StudentIDs) > 1000 {
		return out, invalid("Danh sách, mã yêu cầu hoặc lý do thi bù không hợp lệ")
	}
	seen := map[uuid.UUID]bool{}
	for _, id := range in.StudentIDs {
		if id == uuid.Nil || seen[id] {
			return out, invalid("Học sinh thi bù không hợp lệ hoặc trùng")
		}
		seen[id] = true
	}
	sort.Slice(in.StudentIDs, func(i, j int) bool { return in.StudentIDs[i].String() < in.StudentIDs[j].String() })
	payload, _ := json.Marshal(in)
	sum := sha256.Sum256(payload)
	digest := hex.EncodeToString(sum[:])
	e := s.within(ctx, t, p, true, "exams.create", func(tx *gorm.DB, p identity.Principal) error {
		root, e := load(tx, rootID)
		if e != nil {
			return e
		}
		if _, e = s.teacher(tx, p, root, "PLAN"); e != nil {
			return e
		}
		var old Exam
		e = tx.Where("makeup_of_exam_id=? AND request_key=?", rootID, in.RequestKey).Take(&old).Error
		if e == nil {
			if old.PayloadHash == nil || *old.PayloadHash != digest {
				return conflict("Mã yêu cầu đã dùng với nội dung khác")
			}
			out, e = s.examView(tx, p, old, false)
			return e
		}
		if e != gorm.ErrRecordNotFound {
			return e
		}
		if !root.Published || root.MakeupOfExamID != nil || root.ArchivedAt != nil || status(root, s.now()) != "ENDED" {
			return conflict("Chỉ tạo thi bù từ đề gốc đã kết thúc")
		}
		if in.ClassID != root.ClassID || in.SubjectID != root.SubjectID || in.TermID != root.TermID || in.LessonID != nil && !sameID(in.LessonID, root.LessonID) {
			return invalid("Thi bù phải giữ context bài gốc")
		}
		if !in.Settings.StartsAt.After(s.now()) {
			return invalid("Lịch thi bù phải ở tương lai")
		}
		if in.CourseOfferingID != nil && (root.CourseOfferingID == nil || *in.CourseOfferingID != *root.CourseOfferingID) {
			return invalid("Thi bù phải giữ môn học theo lớp của đề gốc")
		}
		in.CourseOfferingID = root.CourseOfferingID
		in.LessonID = root.LessonID
		in.RequiredForCompletion = g07bool(false)
		in.CompletionRule = root.CompletionRule
		in.AssessmentPurpose = root.AssessmentPurpose
		v, e := s.definition(tx, p, in, nil)
		if e != nil {
			return e
		}
		v.MakeupOfExamID = &rootID
		mc := makeupContext{StudentIDs: in.StudentIDs, Reason: strings.TrimSpace(in.Reason)}
		v.MakeupContext, _ = json.Marshal(mc)
		v.RequestKey = &in.RequestKey
		v.PayloadHash = &digest
		if e = s.validateMakeup(tx, p, v); e != nil {
			return e
		}
		for _, student := range in.StudentIDs {
			if _, e = academic.ContentEnrollmentTx(tx, student, root.ClassID); e != nil {
				return e
			}
		}
		if _, e = s.ensureItem(tx, p.User.ID, root); e != nil {
			return e
		}
		if e = tx.Create(&v).Error; e != nil {
			return e
		}
		if e = s.audit(tx, v, nil, p.User.ID, "EXAM_MAKEUP_CREATED", in.Reason, nil, map[string]any{"makeupOfExamId": root.ID, "studentIds": in.StudentIDs}); e != nil {
			return e
		}
		out, e = s.examView(tx, p, v, false)
		return e
	})
	return out, e
}
func g07bool(b bool) *bool { return &b }
func (s *Service) Exceptions(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) ([]Recipient, error) {
	out := []Recipient{}
	e := s.within(ctx, t, p, false, "exams.update", func(tx *gorm.DB, p identity.Principal) error {
		v, e := load(tx, id)
		if e != nil {
			return e
		}
		if _, e = s.teacher(tx, p, v, "READ"); e != nil {
			return e
		}
		return tx.Where("exam_id=?", id).Order("student_id").Find(&out).Error
	})
	return out, e
}
func (s *Service) GrantException(ctx context.Context, t tenancy.Tenant, p identity.Principal, id, student uuid.UUID, in Exception) (Recipient, error) {
	var out Recipient
	e := s.within(ctx, t, p, true, "exams.update", func(tx *gorm.DB, p identity.Principal) error {
		v, e := load(tx, id)
		if e != nil {
			return e
		}
		c, e := s.teacher(tx, p, v, "LEARN")
		if e != nil {
			return e
		}
		if !v.Published || v.ArchivedAt != nil || v.ResultStatus == "PUBLISHED" || v.Settings.AnswerReleasePolicy != "NEVER" {
			return conflict("Đề đóng hoặc có chính sách trả đáp án; hãy tạo đề thi bù riêng")
		}
		qs, e := decodeQuestions(v.Questions)
		if e != nil {
			return e
		}
		for _, q := range qs {
			if q.QuestionResolution != "" {
				return conflict("Đề đã xử lý câu lỗi; dùng đề thi bù riêng")
			}
		}
		if v.MakeupOfExamID != nil {
			var m makeupContext
			_ = json.Unmarshal(v.MakeupContext, &m)
			found := false
			for _, id := range m.StudentIDs {
				found = found || id == student
			}
			if !found {
				return identity.ErrForbidden
			}
		}
		if in.Kind == "" {
			in.Kind = "EXTENSION"
		}
		if !map[string]bool{"EXTENSION": true, "MAKEUP": true, "LATE_ENROLLMENT": true}[in.Kind] || len(strings.TrimSpace(in.Reason)) < 3 || len([]rune(in.Reason)) > 1000 || !in.EndsAt.After(in.StartsAt) || !in.EndsAt.After(s.now()) || in.StartsAt.Before(c.Term.StartsAt) || in.EndsAt.After(c.Term.EndsAt) || in.DurationMinutes < 1 || in.DurationMinutes > 1440 || in.AttemptsAllowed < 1 || in.AttemptsAllowed > 1000 {
			return invalid("Lịch riêng, lượt hoặc lý do không hợp lệ")
		}
		en, e := academic.ContentEnrollmentTx(tx, student, v.ClassID)
		if e != nil {
			return e
		}
		us, e := identity.DirectoryTx(tx, identity.DirectoryQuery{IDs: []uuid.UUID{student}, Role: "STUDENT", Active: true})
		if e != nil {
			return e
		}
		if len(us) != 1 {
			return gorm.ErrRecordNotFound
		}
		old, e := rec(tx, id, student)
		if e != nil && e != gorm.ErrRecordNotFound {
			return e
		}
		if old.Revision != in.Revision {
			return conflict("Lịch riêng vừa thay đổi")
		}
		var used, active int64
		if e = tx.Model(&Attempt{}).Where("exam_id=? AND student_id=?", id, student).Count(&used).Error; e != nil {
			return e
		}
		if e = tx.Model(&Attempt{}).Where("exam_id=? AND student_id=? AND status='IN_PROGRESS'", id, student).Count(&active).Error; e != nil {
			return e
		}
		if active > 0 || in.AttemptsAllowed <= int(used) {
			return conflict("Cần đóng lượt cũ và cấp số lượt lớn hơn đã dùng")
		}
		before, e := effective(v, old)
		if e != nil {
			return e
		}
		if in.Kind == "EXTENSION" && (in.StartsAt.After(before.Settings.StartsAt) || in.EndsAt.Before(before.Settings.EndsAt) || in.DurationMinutes < before.Settings.DurationMinutes || in.AttemptsAllowed < before.Settings.AttemptsAllowed) {
			return conflict("Gia hạn không được giảm quyền đã cấp")
		}
		out = old
		if out.ID == uuid.Nil {
			out = Recipient{ID: uuid.New(), ExamID: id, StudentID: student, AssignedAt: s.now()}
		}
		out.EnrollmentID = en.ID
		out.StudentName = us[0].FullName
		out.StudentCode = us[0].AccountName
		out.Revision++
		in.GrantedBy = p.User.ID
		in.GrantedAt = s.now()
		out.LearningOverride, _ = json.Marshal(in)
		if e = tx.Save(&out).Error; e != nil {
			return e
		}
		v.Revision++
		v.UpdatedAt = s.now()
		if e = tx.Save(&v).Error; e != nil {
			return e
		}
		return s.audit(tx, v, nil, p.User.ID, "EXAM_"+in.Kind, in.Reason, old, out)
	})
	return out, e
}

type Resolution struct {
	QuestionID        uuid.UUID  `json:"questionId"`
	Mode              string     `json:"mode"`
	CorrectOptionIDs  []string   `json:"correctOptionIds"`
	ExpectedUpdatedAt *time.Time `json:"expectedUpdatedAt"`
	Reason            string     `json:"reason"`
}

func (s *Service) Resolve(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, in Resolution) (map[string]any, error) {
	out := map[string]any{}
	e := s.within(ctx, t, p, true, "exams.submissions", func(tx *gorm.DB, p identity.Principal) error {
		v, e := load(tx, id)
		if e != nil {
			return e
		}
		if _, e = s.teacher(tx, p, v, "GRADE"); e != nil {
			return e
		}
		if !v.Published || v.ArchivedAt != nil || status(v, s.now()) != "ENDED" {
			return conflict("Chỉ xử lý đề đã kết thúc, chưa lưu trữ")
		}
		if in.ExpectedUpdatedAt != nil && !in.ExpectedUpdatedAt.Equal(v.UpdatedAt) {
			return conflict("Đề vừa thay đổi; tải lại")
		}
		if len(strings.TrimSpace(in.Reason)) < 1 || len([]rune(in.Reason)) > 1000 || !map[string]bool{"CORRECT_KEY": true, "FULL_CREDIT": true, "EXCLUDE": true}[in.Mode] {
			return invalid("Quyết định hoặc lý do không hợp lệ")
		}
		var active int64
		if e = tx.Model(&Attempt{}).Where("exam_id=? AND status='IN_PROGRESS'", id).Count(&active).Error; e != nil {
			return e
		}
		if active > 0 {
			return conflict("Còn lượt đang làm")
		}
		var recipients []Recipient
		if e = tx.Where("exam_id=?", id).Find(&recipients).Error; e != nil {
			return e
		}
		for _, r := range recipients {
			eff, e := effective(v, r)
			if e != nil {
				return e
			}
			if eff.Settings.EndsAt.After(s.now()) {
				return conflict("Còn lịch riêng chưa kết thúc")
			}
		}
		qs, e := decodeQuestions(v.Questions)
		if e != nil {
			return e
		}
		var target *Question
		for i := range qs {
			if qs[i].QuestionID == in.QuestionID {
				target = &qs[i]
				break
			}
		}
		if target == nil {
			return invalid("Câu không thuộc đề")
		}
		previous := *target
		if in.Mode == "CORRECT_KEY" {
			q := questionbank.Question{SubjectID: target.SubjectID, Content: target.Content, Type: target.Type, Difficulty: target.Difficulty, DefaultPoints: target.Points, Options: target.Options, CorrectOptionIDs: in.CorrectOptionIDs}
			if target.Type == "ESSAY" || questionbank.Validate(q) != nil {
				return invalid("Đáp án mới không hợp lệ")
			}
			target.CorrectOptionIDs = append([]string{}, in.CorrectOptionIDs...)
			target.FaultPolicy = ""
		} else {
			target.FaultPolicy = in.Mode
		}
		target.QuestionResolution = in.Mode
		remaining := 0.0
		for _, q := range qs {
			if q.FaultPolicy != "EXCLUDE" {
				remaining += q.Points
			}
		}
		if remaining <= 0 {
			return invalid("Không thể loại toàn bộ câu hỏi")
		}
		var rows []Attempt
		if e = tx.Where("exam_id=? AND status='SUBMITTED'", id).Find(&rows).Error; e != nil {
			return e
		}
		students := map[uuid.UUID]bool{}
		for _, a := range rows {
			snapshots, e := decodeQuestions(a.QuestionSnapshot)
			if e != nil {
				return e
			}
			if len(snapshots) != len(qs) || a.MaxScore != v.TotalPoints {
				return conflict("Một lượt có snapshot/thang điểm không khớp")
			}
			found := false
			for i, q := range snapshots {
				if q.QuestionID == in.QuestionID {
					found = true
					if q.Points != previous.Points || q.Type != previous.Type || q.FaultPolicy != previous.FaultPolicy || !equalIDs(q.CorrectOptionIDs, previous.CorrectOptionIDs) {
						return conflict("Đáp án lịch sử không nhất quán; dừng toàn bộ")
					}
					snapshots[i] = *target
				}
			}
			if !found {
				return conflict("Snapshot thiếu câu cần xử lý")
			}
			score, correct, pending, e := scoreQuestions(snapshots, a.Answers, a.ManualGrades)
			if e != nil {
				return e
			}
			old := a
			a.QuestionSnapshot = encodeQuestions(snapshots)
			a.ScoringVersion++
			a.Score = &score
			a.CorrectCount = &correct
			a.GradingStatus = "FINALIZED"
			now := s.now()
			a.FinalizedAt = &now
			a.FinalizedBy = &p.User.ID
			if pending {
				a.GradingStatus = "PARTIAL"
				a.FinalizedAt = nil
				a.FinalizedBy = nil
			}
			a.Revision++
			a.UpdatedAt = now
			if e = tx.Save(&a).Error; e != nil {
				return e
			}
			if e = s.audit(tx, v, &a, p.User.ID, "EXAM_QUESTION_RESCORED", in.Reason, map[string]any{"score": old.Score, "question": previous}, map[string]any{"score": a.Score, "question": target}); e != nil {
				return e
			}
			students[a.StudentID] = true
		}
		for student := range students {
			if e = s.syncDraft(tx, v, student, p.User.ID, "EXAM_QUESTION_RECOVERY"); e != nil {
				return e
			}
		}
		v.Questions = encodeQuestions(qs)
		v.Revision++
		next := s.now()
		if !next.After(v.UpdatedAt) {
			next = v.UpdatedAt.Add(time.Microsecond)
		}
		v.UpdatedAt = next
		if e = tx.Save(&v).Error; e != nil {
			return e
		}
		var version int
		if e = tx.Table("exam_scoring_versions").Where("exam_id=?", id).Select("coalesce(max(version),0)+1").Scan(&version).Error; e != nil {
			return e
		}
		if e = tx.Exec("INSERT INTO exam_scoring_versions(id,exam_id,version,questions,actor_id,reason) VALUES(?,?,?,?,?,?)", uuid.New(), id, version, string(v.Questions), p.User.ID, in.Reason).Error; e != nil {
			return e
		}
		if e = s.audit(tx, v, nil, p.User.ID, "EXAM_QUESTION_RESOLVED", in.Reason, previous, target); e != nil {
			return e
		}
		out = map[string]any{"regradedAttempts": len(rows), "changedGrades": len(students), "requiresResultPublication": true}
		return nil
	})
	return out, e
}
