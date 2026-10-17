package reporting

import (
	"context"
	"fmt"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/exams"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/modules/questionbank"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"sort"
	"time"
)

func (s *Service) Dashboard(ctx context.Context, t tenancy.Tenant, p identity.Principal) (map[string]any, error) {
	var out map[string]any
	e := s.within(ctx, t, p, "dashboard.read", func(tx *gorm.DB, p identity.Principal) error {
		if p.User.Role != "ADMIN" && p.User.Role != "TEACHER" {
			return identity.ErrForbidden
		}
		if p.User.Role == "ADMIN" && !p.Can("dashboard.view_all") {
			return identity.ErrForbidden
		}
		now := time.Now().UTC()
		scope, e := academic.DashboardTx(tx, p, now)
		if e != nil {
			return e
		}
		var year, term any
		if scope.Year != nil {
			year = scope.Year.Name
		}
		if scope.Term != nil {
			term = scope.Term.Name
		}
		metrics := []map[string]any{}
		attention := []map[string]any{}
		coverage := []map[string]any{}
		recent := []map[string]any{}
		growth := []map[string]any{}
		upcoming := []map[string]any{}
		metric := func(key, label string, n any, helper, tone string) {
			metrics = append(metrics, map[string]any{"key": key, "label": label, "value": n, "helper": helper, "tone": tone})
		}
		warn := func(key, title, desc string, n int, href string) {
			severity := "info"
			if n > 0 {
				severity = "warning"
			}
			attention = append(attention, map[string]any{"key": key, "title": title, "description": desc, "count": n, "href": href, "severity": severity})
		}
		if p.Can("dashboard.view_all") {
			users, e := identity.DirectoryTx(tx, identity.DirectoryQuery{})
			if e != nil {
				return e
			}
			students, teachers, activeStudents, activeTeachers, pending, locked := 0, 0, 0, 0, 0, 0
			for _, u := range users {
				switch u.Role {
				case "STUDENT":
					students++
					if u.Status == "ACTIVE" {
						activeStudents++
					}
				case "TEACHER":
					teachers++
					if u.Status == "ACTIVE" {
						activeTeachers++
					}
				}
				if u.Status == "PENDING" {
					pending++
				}
				if u.Status == "LOCKED" {
					locked++
				}
			}
			missing, unassigned := 0, 0
			for _, sub := range scope.Subjects {
				found := false
				for _, c := range scope.Components {
					found = found || c.SubjectID == sub.ID
				}
				if !found {
					missing++
				}
			}
			for _, cl := range scope.Classes {
				a, n := 0, 0
				for _, v := range scope.Assignments {
					if v.ClassID == cl.ID {
						a++
					}
				}
				for _, v := range scope.Enrollments {
					if v.ClassID == cl.ID {
						n++
					}
				}
				if a == 0 {
					unassigned++
				}
				coverage = append(coverage, map[string]any{"id": cl.ID, "code": cl.Code, "name": cl.Name, "students": n, "assignments": a})
			}
			metric("students", "Học viên", students, fmt.Sprintf("%d tài khoản đang hoạt động", activeStudents), "brand")
			metric("teachers", "Giảng viên", teachers, fmt.Sprintf("%d tài khoản đang hoạt động", activeTeachers), "cyan")
			metric("classes", "Lớp đang mở", len(scope.Classes), fmt.Sprintf("%d lớp chưa phân công bộ môn", unassigned), "violet")
			metric("subjects", "Môn học", len(scope.Subjects), fmt.Sprintf("%d môn chưa cấu hình thành phần điểm", missing), "emerald")
			warn("pending-accounts", "Tài khoản chờ kích hoạt", "Kiểm tra trước khi cấp quyền truy cập.", pending, "/admin/accounts")
			warn("locked-accounts", "Tài khoản đang bị khóa", "Rà soát quyền truy cập.", locked, "/admin/accounts")
			warn("unassigned-classes", "Lớp chưa phân công bộ môn", "Bổ sung môn học và giáo viên.", unassigned, "/admin/subject-assignments")
			warn("missing-grade-config", "Môn học thiếu cấu hình điểm", "Hoàn thiện trước khi nhập kết quả.", missing, "/admin/academic-data")
			zone, _ := time.LoadLocation("Asia/Ho_Chi_Minh")
			local := now.In(zone)
			month := time.Date(local.Year(), local.Month(), 1, 0, 0, 0, 0, zone)
			for i := 5; i >= 0; i-- {
				start := month.AddDate(0, -i, 0)
				end := start.AddDate(0, 1, 0)
				st, te := 0, 0
				for _, u := range users {
					if !u.CreatedAt.Before(start) && u.CreatedAt.Before(end) {
						if u.Role == "STUDENT" {
							st++
						}
						if u.Role == "TEACHER" {
							te++
						}
					}
				}
				growth = append(growth, map[string]any{"label": fmt.Sprintf("Thg %d", start.Month()), "students": st, "teachers": te})
			}
			sort.Slice(users, func(i, j int) bool {
				if users[i].CreatedAt.Equal(users[j].CreatedAt) {
					return users[i].ID.String() < users[j].ID.String()
				}
				return users[i].CreatedAt.After(users[j].CreatedAt)
			})
			for _, u := range users {
				if u.Role != "STUDENT" && u.Role != "TEACHER" {
					continue
				}
				recent = append(recent, map[string]any{"id": u.ID, "title": u.FullName, "description": u.Role + " · " + u.AccountName, "occurredAt": u.CreatedAt, "href": "/admin/users", "category": "user"})
				if len(recent) == 5 {
					break
				}
			}
		} else {
			xs, e := exams.DashboardTx(tx, p, scope.Assignments, now)
			if e != nil {
				return e
			}
			questions, e := questionbank.ReportCountTx(tx, p.User.ID)
			if e != nil {
				return e
			}
			classes := map[uuid.UUID]bool{}
			students := map[uuid.UUID]bool{}
			for _, en := range scope.Enrollments {
				students[en.StudentID] = true
			}
			for _, a := range scope.Assignments {
				classes[a.ClassID] = true
			}
			published, drafts := 0, 0
			for _, v := range xs.Exams {
				if v.Published {
					published++
				} else {
					drafts++
				}
				if v.Published && v.Settings.EndsAt.After(now) {
					upcoming = append(upcoming, map[string]any{"id": v.ID, "title": v.Title, "subjectName": v.SubjectName, "className": v.ClassName, "startsAt": v.Settings.StartsAt, "endsAt": v.Settings.EndsAt})
				}
				if len(recent) < 5 {
					recent = append(recent, map[string]any{"id": v.ID, "title": v.Title, "description": v.SubjectName + " · " + v.ClassName, "occurredAt": v.UpdatedAt, "href": "/teacher/exams/" + v.ID.String(), "category": "exam"})
				}
			}
			for _, a := range scope.Assignments {
				for _, cl := range scope.Classes {
					if cl.ID == a.ClassID {
						n := 0
						for _, en := range scope.Enrollments {
							if en.ClassID == cl.ID {
								n++
							}
						}
						code, name := cl.Code, cl.Name
						for _, sub := range scope.Subjects {
							if sub.ID == a.SubjectID {
								code += " · " + sub.Code
								name = sub.Name + " — " + name
							}
						}
						coverage = append(coverage, map[string]any{"id": a.ID, "code": code, "name": name, "students": n, "assignments": 1})
					}
				}
			}
			metric("classes", "Lớp phụ trách", len(classes), fmt.Sprintf("%d phân công bộ môn", len(scope.Assignments)), "brand")
			metric("students", "Học viên", len(students), "Học sinh hiện đang thuộc lớp được phân công", "cyan")
			metric("questions", "Câu hỏi", questions, "Ngân hàng câu hỏi của bạn", "violet")
			metric("exams", "Bài kiểm tra", published, fmt.Sprintf("%d lượt bài đã nộp", xs.Submitted), "emerald")
			warn("draft-exams", "Bài kiểm tra chưa công bố", "Hoàn thiện nội dung và lịch mở.", drafts, "/teacher/exams")
			warn("upcoming-exams", "Bài kiểm tra sắp diễn ra", "Theo dõi lịch mở và tình trạng bài nộp.", len(upcoming), "/teacher/exams")
		}
		sort.Slice(upcoming, func(i, j int) bool {
			return upcoming[i]["startsAt"].(time.Time).Before(upcoming[j]["startsAt"].(time.Time))
		})
		if len(upcoming) > 5 {
			upcoming = upcoming[:5]
		}
		if len(coverage) > 6 {
			coverage = coverage[:6]
		}
		out = map[string]any{"role": p.User.Role, "generatedAt": now, "academicContext": map[string]any{"academicYear": year, "term": term}, "metrics": metrics, "growth": growth, "attention": attention, "coverage": coverage, "recentActivity": recent, "upcomingExams": upcoming, "timeZone": "Asia/Ho_Chi_Minh"}
		return nil
	})
	return out, e
}
