package learning

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/EStude-IUH/estude-backend/internal/modules/exams"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/modules/notifications"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"sort"
	"strings"
	"time"
)

type SupportCache struct {
	ID         uuid.UUID
	TeacherID  uuid.UUID
	ClassID    uuid.UUID
	SubjectID  uuid.UUID
	InputHash  string
	Result     json.RawMessage `gorm:"type:jsonb"`
	Status     string
	LeaseToken *uuid.UUID
	LeaseUntil *time.Time
	ExpiresAt  *time.Time
	UpdatedAt  time.Time
}

func (SupportCache) TableName() string { return "subject_support_report_cache" }

type StudentReview struct {
	ID               uuid.UUID  `json:"id"`
	ExamID           uuid.UUID  `json:"examId"`
	StudentID        uuid.UUID  `json:"studentId"`
	TeacherID        uuid.UUID  `json:"teacherId"`
	Comment          string     `json:"comment"`
	Status           string     `json:"status"`
	Version          int64      `json:"version"`
	UpdatedAt        time.Time  `json:"updatedAt"`
	PublishedComment *string    `json:"-"`
	PublishedAt      *time.Time `json:"publishedAt"`
}

func (StudentReview) TableName() string { return "exam_student_teacher_reviews" }

type DateRange struct {
	From *time.Time
	To   *time.Time
}

func ParseRange(from, to string) (DateRange, error) {
	r := DateRange{}
	for k, v := range map[string]string{"from": from, "to": to} {
		if v == "" {
			continue
		}
		at, e := time.Parse(time.RFC3339, v)
		if e != nil {
			at, e = time.Parse("2006-01-02", v)
			if e == nil && k == "to" {
				at = at.Add(24*time.Hour - time.Nanosecond)
			}
		}
		if e != nil {
			return r, invalid("Khoảng ngày không hợp lệ")
		}
		if k == "from" {
			r.From = &at
		} else {
			r.To = &at
		}
	}
	if r.From != nil && r.To != nil && r.From.After(*r.To) {
		return r, invalid("Ngày bắt đầu sau ngày kết thúc")
	}
	return r, nil
}
func inRange(at time.Time, r DateRange) bool {
	return (r.From == nil || !at.Before(*r.From)) && (r.To == nil || !at.After(*r.To))
}
func (s *Service) subjectReportTx(tx *gorm.DB, p identity.Principal, exam exams.Exam, r DateRange) (map[string]any, error) {
	// An exam identifies its workspace exactly. Do not inherit the workspace of
	// the preceding overview row or resolve an ambiguous class/subject pair.
	if e := tx.Exec("SELECT set_config('estude.work_course','',true)").Error; e != nil {
		return nil, e
	}
	if e := academic.CourseSourceTx(tx, p, exam.CourseOfferingID, "READ"); e != nil {
		return nil, e
	}
	enrollments, users, e := academic.LearningRosterTx(tx, p, exam.ClassID, exam.SubjectID, s.now())
	if e != nil {
		return nil, e
	}
	materials, e := content.LearningMaterialsTx(tx, p, exam.ClassID, exam.SubjectID, p.User.ID)
	if e != nil {
		return nil, e
	}
	owned, e := s.Exams.LearningExamsTx(tx, p, exam.ClassID, exam.SubjectID)
	if e != nil {
		return nil, e
	}
	type source struct {
		Exam   exams.Exam
		Report map[string]any
	}
	sources := []source{}
	for _, x := range owned {
		if x.Settings.StartsAt.After(s.now()) || !inRange(x.Settings.StartsAt, r) {
			continue
		}
		v, e := s.Exams.LearningReportTx(tx, p, x.ID)
		if e != nil {
			return nil, e
		}
		sources = append(sources, source{x, v})
	}
	sort.Slice(sources, func(i, j int) bool {
		if sources[i].Exam.Settings.EndsAt.Equal(sources[j].Exam.Settings.EndsAt) {
			return sources[i].Exam.ID.String() < sources[j].Exam.ID.String()
		}
		return sources[i].Exam.Settings.EndsAt.Before(sources[j].Exam.Settings.EndsAt)
	})
	students := []map[string]any{}
	levels := map[string]int{"HIGH": 0, "WATCH": 0, "STABLE": 0, "INSUFFICIENT": 0}
	risk, evaluated := 0, 0
	for _, u := range users {
		joined := s.now()
		for _, en := range enrollments {
			if en.StudentID == u.ID {
				joined = en.JoinedAt
				break
			}
		}
		parents, e := academic.NotificationParentsTx(tx, []uuid.UUID{u.ID})
		if e != nil {
			return nil, e
		}
		history := []map[string]any{}
		gaps := []any{}
		scores := []float64{}
		overdue, submitted := 0, 0
		for _, src := range sources {
			var selected map[string]any
			for _, st := range src.Report["students"].([]map[string]any) {
				if fmt.Sprint(st["id"]) == u.ID.String() {
					selected, _ = st["selectedAttempt"].(map[string]any)
					break
				}
			}
			isSubmitted := selected != nil && selected["status"] == "SUBMITTED"
			if src.Exam.Settings.EndsAt.Before(joined) && !isSubmitted {
				continue
			}
			state := "OPEN"
			var percentage any
			var attemptID any
			awaiting := false
			if isSubmitted {
				submitted++
				state = "SUBMITTED"
				attemptID = selected["id"]
				percentage = selected["percentage"]
				if selected["gradingStatus"] != "COMPLETE" {
					percentage = nil
					awaiting = true
				}
				if n, ok := percentage.(float64); ok {
					scores = append(scores, n)
				}
				for _, q := range src.Report["questionPerformance"].([]map[string]any) {
					if q["accuracy"] == nil {
						continue
					}
					ids, _ := q["supportStudentIds"].([]uuid.UUID)
					for _, id := range ids {
						if id == u.ID {
							gaps = append(gaps, map[string]any{"examId": src.Exam.ID, "examTitle": src.Exam.Title, "questionId": q["questionId"], "questionNumber": q["order"], "content": q["content"], "topicName": q["topicName"]})
						}
					}
				}
			} else if !s.now().Before(src.Exam.Settings.EndsAt) {
				state = "OVERDUE"
				overdue++
			}
			history = append(history, map[string]any{"examId": src.Exam.ID, "title": src.Exam.Title, "endsAt": src.Exam.Settings.EndsAt, "attemptId": attemptID, "status": state, "percentage": percentage, "awaitingGrading": awaiting})
		}
		avg := average(scores)
		recent := average(scores[max(0, len(scores)-3):])
		var trend *float64
		if len(scores) >= 3 {
			trend = ptr(number(scores[len(scores)-1] - (scores[len(scores)-2]+scores[len(scores)-3])/2))
		}
		level := "INSUFFICIENT"
		if recent != nil && *recent < 50 {
			level = "HIGH"
		} else if len(scores) >= 2 {
			level = "STABLE"
			if recent != nil && *recent < 60 || trend != nil && *trend <= -15 {
				level = "WATCH"
			}
		}
		reasons := []string{}
		if len(scores) < 2 {
			reasons = append(reasons, fmt.Sprintf("Mới có %d bài có điểm đầy đủ; chưa đủ dữ liệu kết luận xu hướng dài hạn.", len(scores)))
		}
		if recent != nil {
			reasons = append(reasons, fmt.Sprintf("Trung bình %d bài gần nhất: %.2f%%.", min(3, len(scores)), *recent))
		}
		if overdue > 0 {
			reasons = append(reasons, fmt.Sprintf("%d bài hết hạn chưa nộp; không quy đổi thành điểm 0.", overdue))
		}
		follow := one(level, "HIGH", "WATCH") || overdue > 0 || recent != nil && *recent < 60
		levels[level]++
		if level != "INSUFFICIENT" {
			evaluated++
		}
		if one(level, "HIGH", "WATCH") {
			risk++
		}
		students = append(students, map[string]any{"id": u.ID, "fullName": u.FullName, "studentCode": u.AccountName, "parentCount": len(parents), "level": level, "needsFollowUp": follow, "averagePercentage": avg, "recentAveragePercentage": recent, "trendPercentagePoints": trend, "scoredExamCount": len(scores), "submittedExamCount": submitted, "overdueExamCount": overdue, "reasons": reasons, "history": history, "gaps": gaps})
	}
	sort.SliceStable(students, func(i, j int) bool {
		ranks := map[string]int{"HIGH": 0, "WATCH": 1, "INSUFFICIENT": 2, "STABLE": 3}
		a, b := students[i], students[j]
		if a["needsFollowUp"] != b["needsFollowUp"] {
			return a["needsFollowUp"].(bool)
		}
		if ranks[a["level"].(string)] != ranks[b["level"].(string)] {
			return ranks[a["level"].(string)] < ranks[b["level"].(string)]
		}
		return a["fullName"].(string) < b["fullName"].(string)
	})
	var rate *float64
	if evaluated > 0 {
		rate = ptr(number(float64(risk) * 100 / float64(evaluated)))
	}
	policy := "Các bài đã công bố và đã mở, cùng lớp/môn, mỗi bài dùng quy tắc chọn lượt đã chấm của Exams. Bài chưa nộp không tính điểm 0. Một bài đầy đủ dưới 50% cần ưu tiên hỗ trợ; cần ít nhất hai bài để đánh giá mức ổn định và ba bài để tính xu hướng. Chỉ báo hỗ trợ không phải xếp loại học lực."
	materialContext := map[string]any{"available": len(materials) > 0, "readyMaterialCount": len(materials)}
	version := digest([]any{4, exam.CourseOfferingID, exam.TermID, exam.ClassID, exam.SubjectID, students, materialContext})
	return map[string]any{"courseOfferingId": exam.CourseOfferingID, "termId": exam.TermID, "classId": exam.ClassID, "className": exam.ClassName, "subjectId": exam.SubjectID, "subjectName": exam.SubjectName, "version": version, "generatedAt": s.now(), "examCount": len(sources), "students": students, "riskSummary": map[string]any{"basis": "EXAM_RESULTS_ONLY", "atRiskStudentCount": risk, "evaluatedStudentCount": evaluated, "atRiskPercentage": rate}, "materialContext": materialContext, "levelCounts": levels, "policy": policy}, nil
}
func average(xs []float64) *float64 {
	if len(xs) == 0 {
		return nil
	}
	total := 0.
	for _, n := range xs {
		total += n
	}
	return ptr(number(total / float64(len(xs))))
}
func (s *Service) SubjectSupport(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, fresh bool, r DateRange) (map[string]any, error) {
	var out map[string]any
	e := s.within(ctx, t, p, "exams.submissions", func(tx *gorm.DB, p identity.Principal) error {
		exam, e := s.Exams.LearningExamTx(tx, p, id, uuid.Nil, false)
		if e != nil {
			return e
		}
		out, e = s.subjectReportTx(tx, p, exam, r)
		if e != nil {
			return e
		}
		if r.From != nil || r.To != nil {
			return nil
		}
		cache := SupportCache{}
		e = tx.Where("teacher_id=? AND class_id=? AND subject_id=?", p.User.ID, exam.ClassID, exam.SubjectID).Take(&cache).Error
		if e != nil && e != gorm.ErrRecordNotFound {
			return e
		}
		if !fresh && cache.ID != uuid.Nil && cache.InputHash == out["version"] && cache.Status == "READY" && cache.ExpiresAt != nil && s.now().Before(*cache.ExpiresAt) {
			if e = json.Unmarshal(cache.Result, &out); e != nil {
				return e
			}
			out["cache"] = map[string]any{"source": "CACHE", "stale": false, "expiresAt": cache.ExpiresAt}
			return nil
		}
		cache = SupportCache{ID: stable("support-cache", p.User.ID, exam.ClassID, exam.SubjectID), TeacherID: p.User.ID, ClassID: exam.ClassID, SubjectID: exam.SubjectID, InputHash: out["version"].(string), Result: raw(out), Status: "READY", ExpiresAt: ptr(s.now().Add(5 * time.Minute)), UpdatedAt: s.now()}
		if e = tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&cache).Error; e != nil {
			return e
		}
		out["cache"] = map[string]any{"source": "COMPUTED", "stale": false, "expiresAt": cache.ExpiresAt}
		return s.before(tx, "support.report")
	})
	return out, e
}
func (s *Service) SupportOverview(ctx context.Context, t tenancy.Tenant, p identity.Principal, r DateRange) (map[string]any, error) {
	var out map[string]any
	e := s.within(ctx, t, p, "exams.submissions", func(tx *gorm.DB, p identity.Principal) error {
		scopes, e := academic.ContentCoursesTx(tx, p, false)
		if e != nil {
			return e
		}
		items := []any{}
		seen := map[string]bool{}
		students, risk, missing, evaluated := 0, 0, 0, 0
		classes := map[uuid.UUID]bool{}
		for _, scope := range scopes {
			key := scopeLabel(scope.ClassID, scope.SubjectID)
			if scope.CourseOfferingID != nil {
				key = scope.CourseOfferingID.String()
			}
			if seen[key] {
				continue
			}
			seen[key] = true
			if e := tx.Exec("SELECT set_config('estude.work_course','',true)").Error; e != nil {
				return e
			}
			if e := academic.CourseSourceTx(tx, p, scope.CourseOfferingID, "READ"); e != nil {
				return e
			}
			exs, e := s.Exams.LearningExamsTx(tx, p, scope.ClassID, scope.SubjectID)
			if e != nil {
				return e
			}
			opened := exs[:0]
			for _, exam := range exs {
				if !exam.Settings.StartsAt.After(s.now()) && inRange(exam.Settings.StartsAt, r) {
					opened = append(opened, exam)
				}
			}
			exs = opened
			if len(exs) == 0 && (r.From != nil || r.To != nil) {
				continue
			}
			v := map[string]any{"courseOfferingId": scope.CourseOfferingID, "term": scope.Term, "sectionKey": scope.SectionKey, "displayName": scope.DisplayName, "classId": scope.ClassID, "classCode": scope.SchoolClass.Code, "className": scope.SchoolClass.Name, "subjectId": scope.SubjectID, "subjectCode": scope.Subject.Code, "subjectName": scope.Subject.Name, "anchorExamId": nil, "error": nil, "examCount": 0, "generatedAt": nil, "riskSummary": nil, "materialContext": nil, "levelCounts": map[string]int{"HIGH": 0, "WATCH": 0, "STABLE": 0, "INSUFFICIENT": 0}, "studentCount": 0}
			if len(exs) > 0 {
				anchor := exs[len(exs)-1]
				report, e := s.subjectReportTx(tx, p, anchor, r)
				if e != nil {
					return e
				}
				for _, k := range []string{"examCount", "generatedAt", "riskSummary", "materialContext", "levelCounts"} {
					v[k] = report[k]
				}
				v["anchorExamId"] = anchor.ID
				v["studentCount"] = len(report["students"].([]map[string]any))
				students += v["studentCount"].(int)
				risk += report["riskSummary"].(map[string]any)["atRiskStudentCount"].(int)
				evaluated += report["riskSummary"].(map[string]any)["evaluatedStudentCount"].(int)
				if !report["materialContext"].(map[string]any)["available"].(bool) {
					missing++
				}
			}
			if len(exs) == 0 {
				_, roster, e := academic.LearningRosterTx(tx, p, scope.ClassID, scope.SubjectID, s.now())
				if e != nil {
					return e
				}
				ms, e := content.LearningMaterialsTx(tx, p, scope.ClassID, scope.SubjectID, p.User.ID)
				if e != nil {
					return e
				}
				v["studentCount"] = len(roster)
				students += len(roster)
				v["materialContext"] = map[string]any{"available": len(ms) > 0, "readyMaterialCount": len(ms)}
				v["levelCounts"] = map[string]int{"HIGH": 0, "WATCH": 0, "STABLE": 0, "INSUFFICIENT": len(roster)}
				if len(ms) == 0 {
					missing++
				}
			}

			classes[scope.ClassID] = true
			items = append(items, v)
		}
		out = map[string]any{"scopes": items, "generatedAt": s.now(), "totals": map[string]int{"scopeCount": len(items), "classCount": len(classes), "studentCount": students, "evaluatedStudentCount": evaluated, "atRiskStudentCount": risk, "missingMaterialScopeCount": missing}}
		return nil
	})
	return out, e
}

type SupportAlert struct {
	StudentID uuid.UUID `json:"studentId"`
	Audience  string    `json:"audience"`
	Version   string    `json:"version"`
	Message   string    `json:"message"`
}

func (s *Service) SupportAlert(ctx context.Context, t tenancy.Tenant, p identity.Principal, examID uuid.UUID, in SupportAlert) (map[string]any, error) {
	if in.StudentID == uuid.Nil || !one(in.Audience, "STUDENT", "PARENTS") || !text(in.Message, 1, 2000) || len(in.Version) != 64 {
		return nil, invalid("Thông báo hỗ trợ không hợp lệ")
	}
	var out map[string]any
	e := s.within(ctx, t, p, "notifications.send", func(tx *gorm.DB, p identity.Principal) error {
		if p.User.Role != "TEACHER" {
			return identity.ErrForbidden
		}
		exam, e := s.Exams.LearningExamTx(tx, p, examID, in.StudentID, true)
		if e != nil {
			return e
		}
		report, e := s.subjectReportTx(tx, p, exam, DateRange{})
		if e != nil {
			return e
		}
		if report["version"] != in.Version {
			return conflict("Dữ liệu đã thay đổi; tải lại đánh giá trước khi gửi")
		}
		var learner map[string]any
		for _, v := range report["students"].([]map[string]any) {
			if v["id"] == in.StudentID {
				learner = v
			}
		}
		if learner == nil {
			return gorm.ErrRecordNotFound
		}
		if !learner["needsFollowUp"].(bool) {
			return invalid("Chưa có chỉ báo cần đôn đốc")
		}
		recipients := []uuid.UUID{in.StudentID}
		if in.Audience == "PARENTS" {
			recipients, e = academic.NotificationParentsTx(tx, recipients)
			if e != nil {
				return e
			}
			if len(recipients) == 0 {
				return invalid("Học sinh chưa liên kết phụ huynh")
			}
		}
		id := stable("support-alert", p.User.ID, exam.ClassID, exam.SubjectID, in.StudentID, in.Audience, in.Version, strings.TrimSpace(in.Message))
		var n int64
		if e = tx.Table("learning_audits").Where("id=?", id).Count(&n).Error; e != nil {
			return e
		}
		if n == 0 {
			for _, recipient := range recipients {
				url := "/student/exams"
				if in.Audience == "PARENTS" {
					url = "/parent/dashboard/" + in.StudentID.String() + "#learning-alerts"
				}
				message := fmt.Sprintf("Môn %s · Lớp %s\n%s\nGiáo viên đề nghị: %s", exam.SubjectName, exam.ClassName, strings.Join(learner["reasons"].([]string), "\n"), strings.TrimSpace(in.Message))
				if e = notifications.LearningTx(tx, stable("support-alert-recipient", id, recipient), recipient, id, "Cần phối hợp học tập: "+fmt.Sprint(learner["fullName"]), message, url); e != nil {
					return e
				}
			}
			if e = tx.Exec("INSERT INTO learning_audits(id,actor_id,aggregate_id,action,snapshot,created_at) VALUES(?,?,?,'support.alert',?,?)", id, p.User.ID, exam.ID, raw(in), s.now()).Error; e != nil {
				return e
			}
		}
		out = map[string]any{"id": id, "recipientCount": len(recipients), "alreadySent": n > 0}
		return s.before(tx, "support.alert")
	})
	return out, e
}
func (s *Service) StudentReview(ctx context.Context, t tenancy.Tenant, p identity.Principal, examID, student uuid.UUID, comment, status string) (StudentReview, error) {
	v := StudentReview{}
	if !text(comment, 0, 2000) || !one(status, "DRAFT", "PUBLISHED") || status == "PUBLISHED" && !text(comment, 1, 2000) {
		return v, invalid("Nhận xét không hợp lệ")
	}
	e := s.within(ctx, t, p, "exams.submissions", func(tx *gorm.DB, p identity.Principal) error {
		if _, e := s.Exams.LearningReviewTx(tx, p, examID, student, strings.TrimSpace(comment), status == "PUBLISHED"); e != nil {
			return e
		}
		e := tx.Where("exam_id=? AND student_id=?", examID, student).Take(&v).Error
		if e != nil && e != gorm.ErrRecordNotFound {
			return e
		}
		if v.ID == uuid.Nil {
			v = StudentReview{ID: stable("student-review", examID, student), ExamID: examID, StudentID: student, TeacherID: p.User.ID}
		}
		if status == "PUBLISHED" {
			v.PublishedComment = ptr(strings.TrimSpace(comment))
			v.PublishedAt = ptr(s.now())
		}
		v.Comment = strings.TrimSpace(comment)
		v.Status = status
		v.Version++
		v.UpdatedAt = s.now()
		if e = tx.Save(&v).Error; e != nil {
			return e
		}
		if status == "PUBLISHED" {
			if e = notifications.LearningTx(tx, stable("student-review-published", v.ID, digest(v.Comment)), student, v.ID, "Giáo viên đã nhận xét bài kiểm tra", v.Comment, "/student/exams/"+examID.String()); e != nil {
				return e
			}
		}
		if e = s.before(tx, "student.review"); e != nil {
			return e
		}
		return s.audit(tx, p, v.ID, "student.review", v)
	})
	return v, e
}

type InsightAction struct {
	Kind       string      `json:"kind"`
	StudentIDs []uuid.UUID `json:"studentIds"`
	Title      string      `json:"title"`
	Message    string      `json:"message"`
	GroupLabel string      `json:"groupLabel"`
	DueAt      *string     `json:"dueAt"`
}

// ASSIGNMENT is the legacy targeted study reminder, not a graded assignment.
func (s *Service) InsightAction(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, in InsightAction) (map[string]any, error) {
	if !one(in.Kind, "ASSIGNMENT", "NOTIFICATION") || len(in.StudentIDs) < 1 || len(in.StudentIDs) > 100 || !text(in.Title, 1, 160) || !text(in.Message, 1, 2000) || !text(in.GroupLabel, 1, 160) {
		return nil, invalid("Công việc hỗ trợ không hợp lệ")
	}
	due, e := s.future(in.DueAt)
	if e != nil {
		return nil, e
	}
	seen := map[uuid.UUID]bool{}
	for _, id := range in.StudentIDs {
		if id == uuid.Nil || seen[id] {
			return nil, invalid("Danh sách học sinh không hợp lệ")
		}
		seen[id] = true
	}
	var out map[string]any
	e = s.within(ctx, t, p, "notifications.send", func(tx *gorm.DB, p identity.Principal) error {
		if p.User.Role != "TEACHER" {
			return identity.ErrForbidden
		}
		exam, e := s.Exams.LearningExamTx(tx, p, id, uuid.Nil, true)
		if e != nil {
			return e
		}
		for _, student := range in.StudentIDs {
			if _, e = s.Exams.LearningExamTx(tx, p, id, student, true); e != nil {
				return e
			}
			if e = academicStudent(tx, student, exam.ClassID); e != nil {
				return e
			}
		}
		ids := append([]uuid.UUID{}, in.StudentIDs...)
		sort.Slice(ids, func(i, j int) bool { return ids[i].String() < ids[j].String() })
		operation := stable("insight-action", p.User.ID, id, in.Kind, ids, strings.TrimSpace(in.Title), strings.TrimSpace(in.Message), strings.TrimSpace(in.GroupLabel), due)
		var n int64
		if e = tx.Table("learning_audits").Where("id=?", operation).Count(&n).Error; e != nil {
			return e
		}
		if n == 0 {
			for _, student := range ids {
				url := "/student/exams/" + id.String()
				title := in.Title
				if in.Kind == "ASSIGNMENT" {
					url = "/student/courses/" + exam.ClassID.String() + "/" + exam.SubjectID.String()
					title = "Bài ôn tập: " + title
				}
				message := "Nhóm học sinh: " + in.GroupLabel + "\n\n" + in.Message
				if due != nil {
					message += "\nHạn hoàn thành: " + due.In(vietnam).Format(time.RFC3339)
				}
				if e = notifications.LearningTx(tx, stable("insight-recipient", operation, student), student, operation, title, message, url); e != nil {
					return e
				}
			}
			if e = tx.Exec("INSERT INTO learning_audits(id,actor_id,aggregate_id,action,snapshot,created_at) VALUES(?,?,?,'insight.action',?,?)", operation, p.User.ID, id, raw(in), s.now()).Error; e != nil {
				return e
			}
		}
		out = map[string]any{"id": operation, "recipientCount": len(ids), "alreadySent": n > 0}
		return s.before(tx, "insight.action")
	})
	return out, e
}

type ImprovementFilter struct {
	ClassID, SubjectID, ObjectiveID, CohortID uuid.UUID
	Range                                     DateRange
}

func (s *Service) ImprovementReport(ctx context.Context, t tenancy.Tenant, p identity.Principal, f ImprovementFilter) (map[string]any, error) {
	var out map[string]any
	if f.ClassID == uuid.Nil || f.SubjectID == uuid.Nil {
		return nil, invalid("Cần chọn lớp và môn")
	}
	e := s.within(ctx, t, p, "exams.submissions", func(tx *gorm.DB, p identity.Principal) error {
		if e := academic.RequireCurrentTeacherTx(tx, p.User.ID, f.ClassID, f.SubjectID); e != nil {
			return e
		}
		q := tx.Where("teacher_id=? AND class_id=? AND subject_id=? AND status NOT IN ('DRAFT','CANCELLED')", p.User.ID, f.ClassID, f.SubjectID)
		if f.ObjectiveID != uuid.Nil {
			q = q.Where("objective_id=?", f.ObjectiveID)
		}
		if f.CohortID != uuid.Nil {
			q = q.Where("cohort_id=?", f.CohortID)
		}
		if f.Range.From != nil {
			q = q.Where("approved_at>=?", f.Range.From)
		}
		if f.Range.To != nil {
			q = q.Where("approved_at<=?", f.Range.To)
		}
		plans := []Plan{}
		if e := q.Order("approved_at DESC,id").Limit(1000).Find(&plans).Error; e != nil {
			return e
		}
		rows := []any{}
		counts := map[string]int{"assigned": 0, "inProgress": 0, "waitingReassessment": 0, "overdue": 0, "achieved": 0, "needsAdjustment": 0, "insufficientEvidence": 0, "awaitingTeacher": 0}
		deltas := []float64{}
		for _, plan := range plans {
			if _, _, e := s.planContextTx(ctx, tx, t, p, plan.ID, false); e != nil {
				if e == identity.ErrForbidden || e == gorm.ErrRecordNotFound {
					continue
				}
				return e
			}
			view, e := s.planViewTx(tx, plan)
			if e != nil {
				return e
			}
			user, e := personTx(tx, plan.StudentID)
			if e != nil {
				return e
			}
			var objective Objective
			if e = tx.Where("id=?", plan.ObjectiveID).Take(&objective).Error; e != nil {
				return e
			}
			b, e := baselineTx(tx, plan)
			if e != nil {
				return e
			}
			assessments := []Reassessment{}
			if e = tx.Where("plan_id=?", plan.ID).Find(&assessments).Error; e != nil {
				return e
			}
			var after, retention *Reassessment
			for i := range assessments {
				if assessments[i].Phase == "AFTER" {
					after = &assessments[i]
				} else {
					retention = &assessments[i]
				}
			}
			paired := false
			var afterAccuracy, delta *float64
			var afterStatus, retentionStatus *string
			submitted, awaiting := false, false
			if after != nil {
				afterStatus = after.ComputedStatus
				v, e := s.reassessmentViewTx(ctx, tx, t, p, plan, *after, b)
				if e != nil {
					return e
				}
				submitted = len(v["candidates"].([]any)) > 0
				awaiting = submitted && after.ReviewedAt == nil
				comparison := v["comparison"].(Comparison)
				paired = after.Decision != nil && *after.Decision == "CONFIRMED" && comparison.Status != "INSUFFICIENT_EVIDENCE"
				if paired {
					afterAccuracy = comparison.AfterAccuracy
					delta = comparison.DeltaPercentagePoints
					if delta != nil {
						deltas = append(deltas, *delta)
					}
				}
			}
			if retention != nil {
				retentionStatus = retention.ComputedStatus
			}
			completed, total, overdue := 0, 0, false
			for _, v := range view["tasks"].([]any) {
				task := v.(map[string]any)
				if task["status"] != "CANCELLED" {
					total++
				}
				if task["overdue"] == true {
					overdue = true
				}
				if progress, ok := task["progress"].(Progress); ok && progress.Status == "COMPLETED" {
					completed++
				}
			}
			if after != nil && after.DueAt != nil && s.now().After(*after.DueAt) && after.ReviewedAt == nil {
				overdue = true
			}
			var baselineAccuracy *float64
			if b != nil {
				baselineAccuracy = b.Accuracy
			}
			row := map[string]any{"planId": plan.ID, "studentId": plan.StudentID, "studentName": user.FullName, "cohortId": plan.CohortID, "objectiveId": plan.ObjectiveID, "objectiveTitle": objective.Title, "title": plan.Title, "status": plan.Status, "taskCompleted": completed, "taskTotal": total, "overdue": overdue, "baselineAccuracy": baselineAccuracy, "afterAccuracy": afterAccuracy, "deltaPercentagePoints": delta, "afterStatus": afterStatus, "retentionStatus": retentionStatus, "hasSubmittedReassessment": submitted, "paired": paired, "awaitingTeacher": awaiting}
			rows = append(rows, row)
			counts["assigned"]++
			if plan.Status == "IN_PROGRESS" {
				counts["inProgress"]++
			}
			if plan.Status == "WAITING_REASSESSMENT" {
				counts["waitingReassessment"]++
			}
			if plan.Status == "ACHIEVED" && paired {
				counts["achieved"]++
			}
			if plan.Status == "NEEDS_ADJUSTMENT" {
				counts["needsAdjustment"]++
			}
			if !paired {
				counts["insufficientEvidence"]++
			}
			if overdue {
				counts["overdue"]++
			}
			if awaiting {
				counts["awaitingTeacher"]++
			}
		}
		var achievedRate, coverage *float64
		if len(deltas) > 0 {
			achievedRate = ptr(number(float64(counts["achieved"]) * 100 / float64(len(deltas))))
		}
		if len(rows) > 0 {
			coverage = ptr(number(float64(len(deltas)) * 100 / float64(len(rows))))
		}
		out = map[string]any{"filters": map[string]any{"classId": f.ClassID, "subjectId": f.SubjectID}, "denominator": map[string]int{"assignedPlans": len(rows), "pairedStudents": len(deltas)}, "counts": counts, "achievedRateAmongPaired": achievedRate, "reassessmentCoverage": coverage, "averagePairedChange": average(deltas), "method": "So sánh từng học sinh cùng mục tiêu trên hai bài tự làm hợp lệ được giáo viên xác nhận tương đương. Không đưa bài thiếu, có gợi ý hay chưa xác nhận vào mẫu số.", "rows": rows}
		return nil
	})
	return out, e
}

// ReviewProjectionTx is called by Exams only after it has authorized its source.
func ReviewProjectionTx(tx *gorm.DB, exam, student uuid.UUID, teacher bool) (any, error) {
	var r StudentReview
	e := tx.Where("exam_id=? AND student_id=?", exam, student).Take(&r).Error
	if e == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	if teacher {
		return r, nil
	}
	if r.PublishedComment == nil {
		return nil, nil
	}
	return map[string]any{"comment": *r.PublishedComment, "status": "PUBLISHED", "publishedAt": r.PublishedAt, "updatedAt": r.PublishedAt}, nil
}
