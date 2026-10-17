// Package reporting composes owning-module read ports in one tenant transaction.
// It owns no grades, attempts, rosters or attendance records.
package reporting

import (
	"context"
	"fmt"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/attendance"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/EStude-IUH/estude-backend/internal/modules/exams"
	"github.com/EStude-IUH/estude-backend/internal/modules/gradebook"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/modules/notifications"
	"github.com/EStude-IUH/estude-backend/internal/modules/progress"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"math"
	"sort"
	"time"
)

type Service struct {
	Store         *tenancy.Store
	Grades        *gradebook.Service
	Exams         *exams.Service
	Attendance    *attendance.Service
	Notifications *notifications.Service
	Progress      *progress.Service
}

func (s *Service) within(ctx context.Context, t tenancy.Tenant, p identity.Principal, permission string, fn func(*gorm.DB, identity.Principal) error) error {
	return s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		live, e := identity.AuthorizeTx(tx, p, permission)
		if e != nil {
			return e
		}
		if e = academic.GateTx(tx, false); e != nil {
			return e
		}
		// Grade writes use this same exclusive content gate; no inconsistent
		// multi-query totals can straddle a score publication or source regrade.
		if e = content.GateTx(tx, true); e != nil {
			return e
		}
		return fn(tx, live)
	})
}

type Policy struct {
	ID           string     `json:"-"`
	Revision     int64      `json:"revision"`
	AbsenceLimit int        `json:"absenceLimit"`
	LowScore     float64    `json:"lowScore"`
	AtRiskScore  float64    `json:"atRiskScore"`
	UpdatedByID  *uuid.UUID `json:"updatedById"`
	UpdatedAt    time.Time  `json:"updatedAt"`
}

func (Policy) TableName() string { return "report_policies" }
func (s *Service) Policy(ctx context.Context, t tenancy.Tenant, p identity.Principal, in *Policy) (Policy, error) {
	var out Policy
	perm := "system_settings.read"
	if in != nil {
		perm = "system_settings.update"
	}
	e := s.within(ctx, t, p, perm, func(tx *gorm.DB, p identity.Principal) error {
		if p.User.Role != "ADMIN" {
			return identity.ErrForbidden
		}
		if e := tx.Take(&out, "id='current'").Error; e != nil {
			return e
		}
		if in == nil {
			return nil
		}
		if in.AbsenceLimit < 1 || in.AbsenceLimit > 1000 || math.IsNaN(in.LowScore) || math.IsNaN(in.AtRiskScore) || in.LowScore < 0 || in.LowScore > 10 || in.AtRiskScore < in.LowScore || in.AtRiskScore > 10 {
			return identity.ErrInvalid
		}
		if in.Revision != out.Revision {
			return &academic.Error{Status: 409, Message: "Cấu hình đã thay đổi; hãy tải lại"}
		}
		now := time.Now().UTC()
		before := out
		out.AbsenceLimit = in.AbsenceLimit
		out.LowScore = in.LowScore
		out.AtRiskScore = in.AtRiskScore
		out.Revision++
		out.UpdatedByID = &p.User.ID
		out.UpdatedAt = now
		if e := tx.Save(&out).Error; e != nil {
			return e
		}
		return gradebook.LogTx(tx, gradebook.Audit{ActorID: p.User.ID, SourceType: "REPORT_POLICY", Action: "REPORT_POLICY_UPDATED", Reason: "Tenant reporting thresholds"}, before, out)
	})
	return out, e
}
func average(items []map[string]any) (any, int) { return gradebook.PublishedRegularAverage(items) }

func filter(items []map[string]any, key string, id uuid.UUID) []map[string]any {
	out := []map[string]any{}
	for _, v := range items {
		if v[key] == id {
			out = append(out, v)
		}
	}
	return out
}
func (s *Service) Student(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, self bool) (map[string]any, error) {
	perm := "student_reports.read"
	if self {
		perm = "learning.read"
	}
	var out map[string]any
	e := s.within(ctx, t, p, perm, func(tx *gorm.DB, p identity.Principal) error {
		if self {
			if p.User.Role != "STUDENT" || id != p.User.ID {
				return identity.ErrForbidden
			}
		} else if p.User.Role != "ADMIN" && p.User.Role != "TEACHER" {
			return identity.ErrForbidden
		}
		if p.User.Role == "ADMIN" && !p.Can("student_reports.view_all") {
			return identity.ErrForbidden
		}
		var e error
		out, e = s.studentTx(tx, p, id)
		return e
	})
	return out, e
}
func (s *Service) studentTx(tx *gorm.DB, p identity.Principal, id uuid.UUID) (map[string]any, error) {
	h, report, e := s.Grades.OverviewTx(tx, p, id)
	if e != nil {
		return nil, e
	}
	u, e := academic.ReportStudentTx(tx, p, id)
	if e != nil {
		return nil, e
	}
	items := report["items"].([]map[string]any)
	subjects := report["subjects"].([]map[string]any)
	summarySubjects := func(rows []map[string]any) []map[string]any {
		out := []map[string]any{}
		for _, sub := range subjects {
			id := sub["id"].(uuid.UUID)
			xs := filter(rows, "subjectId", id)
			avg, n := average(xs)
			code := ""
			for _, s := range h.Subjects {
				if s.ID == id {
					code = s.Code
				}
			}
			out = append(out, map[string]any{"subjectId": id, "subjectCode": code, "subjectName": sub["name"], "examCount": n, "averagePercentage": avg, "classAveragePercentage": nil})
		}
		return out
	}
	sr := summarySubjects(items)
	terms := []map[string]any{}
	termSubs := []map[string]any{}
	for _, term := range h.Terms {
		xs := filter(items, "termId", term.ID)
		avg, n := average(xs)
		yearName := ""
		for _, y := range h.Years {
			if y.ID == term.AcademicYearID {
				yearName = y.Name
			}
		}
		terms = append(terms, map[string]any{"id": term.ID, "name": term.Name, "status": term.Status, "startsAt": term.StartsAt, "endsAt": term.EndsAt, "academicYearId": term.AcademicYearID, "academicYearName": yearName, "examCount": n, "averagePercentage": avg})
		termSubs = append(termSubs, map[string]any{"termId": term.ID, "subjectResults": summarySubjects(xs)})
	}
	ens := []map[string]any{}
	teachers, e := identity.DirectoryTx(tx, identity.DirectoryQuery{Role: "TEACHER"})
	if e != nil {
		return nil, e
	}
	for _, en := range h.Enrollments {
		for _, cl := range h.Classes {
			if en.ClassID != cl.ID {
				continue
			}
			var year any
			for _, y := range h.Years {
				if y.ID == cl.AcademicYearID {
					year = y
				}
			}
			subs := []map[string]any{}
			seen := map[uuid.UUID]bool{}
			for _, a := range h.Assignments {
				if a.ClassID != cl.ID || !h.Allows(cl.ID, a.SubjectID) || seen[a.SubjectID] {
					continue
				}
				for _, sub := range h.Subjects {
					if sub.ID != a.SubjectID {
						continue
					}
					for _, teacher := range teachers {
						if teacher.ID == a.TeacherID {
							seen[sub.ID] = true
							subs = append(subs, map[string]any{"id": sub.ID, "code": sub.Code, "name": sub.Name, "isActive": a.IsActive && a.EffectiveTo == nil, "teacher": map[string]any{"id": teacher.ID, "fullName": teacher.FullName, "accountName": teacher.AccountName}})
						}
					}
				}
			}
			ens = append(ens, map[string]any{"id": en.ID, "joinedAt": en.JoinedAt, "isActive": en.IsActive && en.LeftAt == nil, "class": map[string]any{"id": cl.ID, "code": cl.Code, "name": cl.Name}, "academicYear": year, "subjects": subs})
		}
	}
	warnings := []map[string]any{}
	var policy Policy
	if e = tx.Take(&policy, "id='current'").Error; e != nil {
		return nil, e
	}
	for _, sub := range sr {
		if avg, ok := sub["averagePercentage"].(float64); ok && avg < policy.AtRiskScore*10 {
			level := "MEDIUM"
			if avg < policy.LowScore*10 {
				level = "HIGH"
			}
			warnings = append(warnings, map[string]any{"id": "low-score-" + fmt.Sprint(sub["subjectId"]), "level": level, "type": "LOW_SCORE", "title": fmt.Sprint(sub["subjectName"]) + " cần cải thiện", "description": fmt.Sprintf("Trung bình đánh giá thường xuyên đã công bố: %.1f%%", avg), "subjectId": sub["subjectId"]})
		}
	}
	completed := 0
	for _, i := range items {
		if i["sourceType"] == "EXAM" && i["completed"] == true {
			completed++
		}
		if i["evaluationStatus"] == "MISSING" && i["excused"] != true {
			warnings = append(warnings, map[string]any{"id": "missed-activity-" + fmt.Sprint(i["id"]), "level": "MEDIUM", "type": "MISSED_EXAM", "title": "Chưa hoàn thành " + fmt.Sprint(i["title"]), "description": "Hoạt động quá hạn chưa hoàn thành; không tính điểm 0", "subjectId": i["subjectId"]})
		}
	}
	results, e := exams.ReportAttemptsTx(tx, id, h)
	if e != nil {
		return nil, e
	}
	for _, v := range results {
		for _, i := range items {
			attempt, ok := i["sourceAttemptId"].(*uuid.UUID)
			if ok && attempt != nil && *attempt == v["id"] && i["publicationStatus"] == "PUBLISHED" {
				v["score"] = i["score"]
				v["totalPoints"] = i["maxScore"]
				if n, ok := i["normalizedScore"].(float64); ok {
					v["percentage"] = math.Round(n*100) / 10
				}
			}
		}
		for _, term := range h.Terms {
			if v["termId"] == term.ID {
				v["termName"] = term.Name
				for _, y := range h.Years {
					if y.ID == term.AcademicYearID {
						v["academicYearName"] = y.Name
					}
				}
			}
		}
	}

	attendanceSummary, e := attendance.ReportSummaryTx(tx, id, h)
	if e != nil {
		return nil, e
	}
	for _, row := range attendanceSummary {
		if row["status"] == "ABSENT" && row["count"].(int64) >= int64(policy.AbsenceLimit) {
			warnings = append(warnings, map[string]any{"id": fmt.Sprint("absence-", row["classId"], row["subjectId"], row["termId"]), "level": "HIGH", "type": "ABSENCE", "title": "Vắng học cần phối hợp", "description": fmt.Sprintf("%d buổi vắng đã chốt trong học kỳ", row["count"]), "subjectId": row["subjectId"]})
		}
	}
	progress, e := s.Progress.ReportTx(tx, p, id)
	if e != nil {
		return nil, e
	}
	avg, _ := average(items)
	return map[string]any{"student": u, "attendanceSummary": attendanceSummary, "progress": progress, "summary": map[string]any{"classCount": len(ens), "subjectCount": len(subjects), "completedExamCount": completed, "averagePercentage": avg, "warningCount": len(warnings)}, "enrollments": ens, "subjectResults": sr, "semesterResults": terms, "termSubjectResults": termSubs, "examResults": results, "warnings": warnings, "policyRevision": policy.Revision, "generatedAt": time.Now().UTC(), "scorePolicy": "PUBLISHED_REGULAR_NORMALIZED; missing/ungraded not zero; class averages withheld"}, nil
}
func (s *Service) Parent(ctx context.Context, t tenancy.Tenant, p identity.Principal, student uuid.UUID) (map[string]any, error) {
	var out map[string]any
	e := s.within(ctx, t, p, "children.read", func(tx *gorm.DB, p identity.Principal) error {
		if p.User.Role != "PARENT" {
			return identity.ErrForbidden
		}
		children, e := academic.ReportChildrenTx(tx, p.User.ID)
		if e != nil {
			return e
		}
		selected := []identity.User{}
		for _, c := range children {
			if student == uuid.Nil || student == c.ID {
				selected = append(selected, c)
			}
		}
		if student != uuid.Nil && len(selected) == 0 {
			return identity.ErrForbidden
		}
		att := []map[string]any{}
		upcoming := []map[string]any{}
		reports := []map[string]any{}
		progress := []map[string]any{}
		seen := map[string]bool{}
		for _, c := range selected {
			rows, e := s.Attendance.HistoryTx(tx, p, c.ID, uuid.Nil, uuid.Nil, 50)
			if e != nil {
				return e
			}
			for _, v := range rows {
				v["studentId"] = c.ID
				v["studentName"] = c.FullName
				att = append(att, v)
			}
			xs, e := s.Exams.ParentUpcomingTx(tx, c.ID)
			if e != nil {
				return e
			}
			for _, v := range xs {
				k := fmt.Sprint(v["id"]) + ":" + fmt.Sprint(v["startsAt"]) + ":" + fmt.Sprint(v["endsAt"])
				if !seen[k] {
					seen[k] = true
					upcoming = append(upcoming, v)
				}
			}
			report, e := s.studentTx(tx, p, c.ID)
			if e != nil {
				return e
			}
			reports = append(reports, report)
			progress = append(progress, report["progress"].([]map[string]any)...)
		}
		sort.SliceStable(att, func(i, j int) bool { return att[i]["sessionDate"].(time.Time).After(att[j]["sessionDate"].(time.Time)) })
		if len(att) > 50 {
			att = att[:50]
		}
		sort.SliceStable(upcoming, func(i, j int) bool {
			return upcoming[i]["startsAt"].(time.Time).Before(upcoming[j]["startsAt"].(time.Time))
		})
		if len(upcoming) > 12 {
			upcoming = upcoming[:12]
		}
		notes, e := s.Notifications.ParentInboxTx(tx, p, student, 100)
		if e != nil {
			return e
		}
		alerts := []notifications.Item{}
		ordinary := []notifications.Item{}
		for _, v := range notes {
			if v.ActionURL != nil && len(*v.ActionURL) >= 16 && (*v.ActionURL)[len(*v.ActionURL)-16:] == "#learning-alerts" {
				alerts = append(alerts, v)
			}
			ordinary = append(ordinary, v)
		}
		if len(ordinary) > 25 {
			ordinary = ordinary[:25]
		}
		if len(alerts) > 20 {
			alerts = alerts[:20]
		}
		out = map[string]any{"children": selected, "attendance": att, "upcomingExams": upcoming, "notifications": ordinary, "learningAlerts": alerts, "studentReports": reports, "progress": progress, "generatedAt": time.Now().UTC()}
		return nil
	})
	return out, e
}
