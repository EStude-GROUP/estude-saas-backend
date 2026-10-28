package attendance

import (
	"context"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

type Service struct{ Store *tenancy.Store }

func invalid(s string) error  { return &academic.Error{Status: 400, Message: s} }
func conflict(s string) error { return &academic.Error{Status: 409, Message: s} }

var zone, _ = time.LoadLocation("Asia/Ho_Chi_Minh")
var clock = regexp.MustCompile(`^(?:[01][0-9]|2[0-3]):[0-5][0-9]$`)

func Day(v string) (time.Time, error) {
	d, e := time.ParseInLocation("2006-01-02", v, zone)
	if e != nil || d.Year() < 1 || d.Format("2006-01-02") != v {
		return d, invalid("Ngày không hợp lệ")
	}
	return d, nil
}
func (s *Service) within(ctx context.Context, t tenancy.Tenant, p identity.Principal, permission string, fn func(*gorm.DB, identity.Principal) error) error {
	return s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		p, e := identity.AuthorizeTx(tx, p, permission)
		if e != nil {
			return e
		}
		if e = academic.GateTx(tx, false); e != nil {
			return e
		}
		return fn(tx, p)
	})
}
func scope(tx *gorm.DB, p identity.Principal, c, sub uuid.UUID) error {
	if p.User.Role != "TEACHER" && p.User.Role != "ADMIN" {
		return identity.ErrForbidden
	}
	v, e := academic.ContentContextTx(tx, p, c, sub, false)
	if e != nil {
		if e == gorm.ErrRecordNotFound {
			return identity.ErrForbidden
		}
		return e
	}
	if v.ID == uuid.Nil {
		return identity.ErrForbidden
	}
	return nil
}
func writable(tx *gorm.DB, row Session, mode string) error {
	c, e := academic.AssignmentContextTx(tx, row.ClassID, row.SubjectID, row.TermID, mode, time.Now().UTC())
	if e != nil {
		return e
	}
	day := row.SessionDate.Format("2006-01-02")
	from := c.Term.StartsAt.In(zone).Format("2006-01-02")
	to := c.Term.EndsAt.Add(-time.Nanosecond).In(zone).Format("2006-01-02")
	if day < from || day > to {
		return invalid("Ngày điểm danh nằm ngoài học kỳ")
	}
	return nil
}
func (s *Service) Create(ctx context.Context, t tenancy.Tenant, p identity.Principal, class uuid.UUID, in Create) (Session, error) {
	var out Session
	d, e := Day(in.Date)
	if e != nil {
		return out, e
	}
	if in.SubjectID == uuid.Nil {
		return out, invalid("Cần chọn môn học")
	}
	key := "DEFAULT"
	trim := func(v *string, max int) (*string, error) {
		if v == nil {
			return nil, nil
		}
		s := strings.TrimSpace(*v)
		if utf8.RuneCountInString(s) > max {
			return nil, invalid("Nhãn quá dài")
		}
		if s == "" {
			return nil, nil
		}
		return &s, nil
	}
	in.Period, e = trim(in.Period, 60)
	if e != nil {
		return out, e
	}
	in.Label, e = trim(in.Label, 80)
	if e != nil {
		return out, e
	}
	for _, v := range []*string{in.StartTime, in.EndTime} {
		if v != nil && !clock.MatchString(*v) {
			return out, invalid("Giờ không hợp lệ")
		}
	}
	if in.EndTime != nil && (in.StartTime == nil || *in.EndTime <= *in.StartTime) {
		return out, invalid("Giờ kết thúc phải sau giờ bắt đầu")
	}
	if in.StartTime != nil {
		key = "TIME:" + *in.StartTime
	} else if in.Period != nil {
		key = "PERIOD:" + strings.ToUpper(*in.Period)
	} else if in.Label != nil {
		key = "LABEL:" + strings.ToUpper(*in.Label)
	}
	if in.Status == "" {
		in.Status = "OPEN"
	}
	if in.Status != "OPEN" && in.Status != "DRAFT" {
		return out, invalid("Trạng thái không hợp lệ")
	}
	e = s.within(ctx, t, p, "attendance.update", func(tx *gorm.DB, p identity.Principal) error {
		if e := academic.CourseSourceTx(tx, p, in.CourseOfferingID, "PLAN"); e != nil {
			return e
		}
		if e := scope(tx, p, class, in.SubjectID); e != nil {
			return e
		}
		_, terms, _, e := academic.ContentCalendarTx(tx, class)
		if e != nil {
			return e
		}
		candidates := []academic.Term{}
		for _, term := range terms {
			if in.Date >= term.StartsAt.In(zone).Format("2006-01-02") && in.Date <= term.EndsAt.Add(-time.Nanosecond).In(zone).Format("2006-01-02") && (in.TermID == uuid.Nil || in.TermID == term.ID) {
				candidates = append(candidates, term)
			}
		}
		if len(candidates) != 1 {
			return invalid("Cần chọn học kỳ phù hợp với ngày điểm danh")
		}
		now := time.Now().UTC().Truncate(time.Millisecond)
		out = Session{ID: uuid.New(), ClassID: class, SubjectID: in.SubjectID, TermID: candidates[0].ID, SessionDate: time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC), SlotKey: key, StartTime: in.StartTime, EndTime: in.EndTime, Period: in.Period, Label: in.Label, Status: in.Status, CreatedBy: p.User.ID, CreatedAt: now, UpdatedAt: now}
		out.CourseOfferingID, e = academic.BindCourseTx(tx, p, class, in.SubjectID, out.TermID, in.CourseOfferingID, "PLAN")
		if e != nil {
			return e
		}
		if e = writable(tx, out, "PLAN"); e != nil {
			return e
		}
		ens, users, e := academic.AttendanceRosterTx(tx, class, d.AddDate(0, 0, 1))
		if e != nil {
			return e
		}
		if len(users) == 0 {
			return invalid("Không có học sinh hợp lệ để điểm danh")
		}
		if e = tx.Create(&out).Error; e != nil {
			return e
		}
		for _, u := range users {
			for _, en := range ens {
				if en.StudentID == u.ID {
					r := Recipient{ID: uuid.New(), SessionID: out.ID, StudentID: u.ID, EnrollmentID: en.ID, StudentName: u.FullName, StudentAccount: u.AccountName, AssignedAt: now}
					if e = tx.Create(&r).Error; e != nil {
						return e
					}
					break
				}
			}
		}
		out.RecipientCount = len(users)
		if out.Status == "OPEN" {
			return audit(tx, out.ID, p.User.ID, "SESSION_OPENED", "")
		}
		return nil
	})
	return out, e
}
func audit(tx *gorm.DB, id, actor uuid.UUID, action, reason string) error {
	return tx.Create(&Audit{ID: uuid.New(), SessionID: id, ActorID: actor, Action: action, Reason: reason, CreatedAt: time.Now().UTC()}).Error
}
func load(tx *gorm.DB, p identity.Principal, id uuid.UUID, lock bool) (Session, error) {
	var row Session
	q := tx
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if e := q.Take(&row, "id=?", id).Error; e != nil {
		return row, e
	}
	if e := academic.CourseSourceTx(tx, p, row.CourseOfferingID, "READ"); e != nil {
		return row, e
	}
	return row, scope(tx, p, row.ClassID, row.SubjectID)
}
func (s *Service) List(ctx context.Context, t tenancy.Tenant, p identity.Principal, class, sub uuid.UUID, date string) ([]Session, error) {
	out := []Session{}
	if sub == uuid.Nil {
		return out, invalid("Cần chọn môn học")
	}
	if date != "" {
		if _, e := Day(date); e != nil {
			return out, e
		}
	}
	e := s.within(ctx, t, p, "attendance.read", func(tx *gorm.DB, p identity.Principal) error {
		if e := scope(tx, p, class, sub); e != nil {
			return e
		}
		q := academic.CourseRows(tx, "course_offering_id").Where("class_id=? AND subject_id=?", class, sub)
		if date != "" {
			q = q.Where("session_date=?", date)
		}
		if e := q.Clauses(clause.Locking{Strength: "SHARE"}).Order("session_date DESC,start_time ASC,created_at ASC,id").Limit(100).Find(&out).Error; e != nil {
			return e
		}
		for i := range out {
			out[i].Count = map[string]int64{}
			for name, model := range map[string]any{"recipients": &Recipient{}, "records": &Record{}} {
				var n int64
				if e := tx.Model(model).Where("session_id=?", out[i].ID).Count(&n).Error; e != nil {
					return e
				}
				out[i].Count[name] = n
			}
		}
		return nil
	})
	return out, e
}
func (s *Service) Detail(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) (map[string]any, error) {
	var out map[string]any
	e := s.within(ctx, t, p, "attendance.read", func(tx *gorm.DB, p identity.Principal) error {
		row, e := load(tx, p, id, true)
		if e != nil {
			return e
		}
		rs := []Recipient{}
		marks := []Record{}
		if e = tx.Where("session_id=?", id).Order("student_name,student_id").Find(&rs).Error; e != nil {
			return e
		}
		if e = tx.Where("session_id=?", id).Find(&marks).Error; e != nil {
			return e
		}
		students := []map[string]any{}
		summary := map[string]int{}
		for _, v := range statuses {
			summary[v] = 0
		}
		for _, r := range rs {
			var mark *Record
			status := "NOT_MARKED"
			for i := range marks {
				if marks[i].StudentID == r.StudentID {
					mark = &marks[i]
					status = mark.Status
					break
				}
			}
			summary[status]++
			students = append(students, map[string]any{"id": r.StudentID, "fullName": r.StudentName, "accountName": r.StudentAccount, "assignedAt": r.AssignedAt, "attendance": mark, "status": status})
		}
		out = map[string]any{"session": row, "students": students, "summary": summary}
		return nil
	})
	return out, e
}
func (s *Service) Change(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, action string, in Change) (any, error) {
	var out any
	if in.ExpectedUpdatedAt.IsZero() || in.ExpectedReopenedCount == nil || *in.ExpectedReopenedCount < 0 {
		return nil, invalid("Cần phiên bản buổi điểm danh hợp lệ")
	}
	if len(in.Records) > 200 || utf8.RuneCountInString(in.Reason) > 500 {
		return nil, invalid("Dữ liệu vượt giới hạn")
	}
	seen := map[uuid.UUID]bool{}
	for _, r := range in.Records {
		if r.StudentID == uuid.Nil || seen[r.StudentID] || !slices.Contains(statuses, r.Status) || utf8.RuneCountInString(r.Note) > 500 {
			return nil, invalid("Danh sách điểm danh không hợp lệ")
		}
		seen[r.StudentID] = true
	}
	e := s.within(ctx, t, p, "attendance.update", func(tx *gorm.DB, p identity.Principal) error {
		row, e := load(tx, p, id, true)
		if e != nil {
			return e
		}
		if in.ExpectedReopenedCount == nil || *in.ExpectedReopenedCount != row.ReopenedCount || !in.ExpectedUpdatedAt.Equal(row.UpdatedAt) {
			return conflict("Buổi điểm danh đã thay đổi; tải lại trước khi lưu")
		}
		if e = writable(tx, row, "GRADE"); e != nil {
			return e
		}
		expected := "OPEN"
		if action == "open" {
			expected = "DRAFT"
		}
		if action == "reopen" {
			expected = "FINALIZED"
		}
		if row.Status != expected {
			return conflict("Trạng thái buổi điểm danh đã thay đổi")
		}
		now := time.Now().UTC().Truncate(time.Millisecond)
		if !now.After(row.UpdatedAt) {
			now = row.UpdatedAt.Add(time.Millisecond)
		}
		row.UpdatedAt = now
		reason := strings.TrimSpace(in.Reason)
		switch action {
		case "records":
			if in.Records == nil {
				return invalid("Cần danh sách điểm danh")
			}
			if row.ReopenedCount > 0 && utf8.RuneCountInString(reason) < 3 {
				return invalid("Sửa sau khi mở lại cần lý do ít nhất 3 ký tự")
			}
			changed := 0
			for _, m := range in.Records {
				var recipient Recipient
				if e = tx.Take(&recipient, "session_id=? AND student_id=?", id, m.StudentID).Error; e != nil {
					if e == gorm.ErrRecordNotFound {
						return identity.ErrForbidden
					}
					return e
				}
				var old Record
				e = tx.Take(&old, "session_id=? AND student_id=?", id, m.StudentID).Error
				if e != nil && e != gorm.ErrRecordNotFound {
					return e
				}
				exists := e == nil
				note := strings.TrimSpace(m.Note)
				if exists && old.Status == m.Status && old.Note == note || !exists && m.Status == "NOT_MARKED" && note == "" {
					continue
				}
				prevStatus, prevNote := "NOT_MARKED", ""
				if exists {
					prevStatus, prevNote = old.Status, old.Note
				}
				mark := old
				if !exists {
					mark = Record{ID: uuid.NewSHA1(id, []byte(m.StudentID.String())), SessionID: id, StudentID: m.StudentID, ClassID: row.ClassID, SubjectID: row.SubjectID, SessionDate: row.SessionDate, TeacherID: p.User.ID, MarkedBy: p.User.ID, MarkedAt: now}
				}
				mark.Status = m.Status
				mark.Note = note
				mark.UpdatedBy = p.User.ID
				mark.UpdatedAt = now
				if e = tx.Save(&mark).Error; e != nil {
					return e
				}
				a := "MARK_CREATED"
				if exists {
					a = "MARK_UPDATED"
				}
				if e = tx.Create(&Audit{ID: uuid.New(), SessionID: id, StudentID: &m.StudentID, ActorID: p.User.ID, Action: a, OldStatus: &prevStatus, NewStatus: &mark.Status, OldNote: &prevNote, NewNote: &note, Reason: reason, CreatedAt: now}).Error; e != nil {
					return e
				}
				changed++
			}
			out = map[string]any{"sessionId": id, "changed": changed, "unchanged": len(in.Records) - changed, "updatedAt": row.UpdatedAt, "reopenedCount": row.ReopenedCount}
		case "finalize":
			var total, missing int64
			if e = tx.Model(&Recipient{}).Where("session_id=?", id).Count(&total).Error; e != nil {
				return e
			}
			if e = tx.Model(&Recipient{}).Where("session_id=? AND NOT EXISTS(SELECT 1 FROM attendance_records r WHERE r.session_id=attendance_session_recipients.session_id AND r.student_id=attendance_session_recipients.student_id AND r.status<>'NOT_MARKED')", id).Count(&missing).Error; e != nil {
				return e
			}
			if total == 0 || missing > 0 {
				return conflict("Còn học sinh chưa được điểm danh")
			}
			row.Status = "FINALIZED"
			row.FinalizedAt = &now
			row.FinalizedBy = &p.User.ID
			if e = audit(tx, id, p.User.ID, "SESSION_FINALIZED", ""); e != nil {
				return e
			}
		case "open":
			row.Status = "OPEN"
			if e = audit(tx, id, p.User.ID, "SESSION_OPENED", ""); e != nil {
				return e
			}
		case "reopen":
			if utf8.RuneCountInString(reason) < 3 {
				return invalid("Cần lý do mở lại")
			}
			row.Status = "OPEN"
			row.ReopenedCount++
			if e = audit(tx, id, p.User.ID, "SESSION_REOPENED", reason); e != nil {
				return e
			}
		default:
			return invalid("Thao tác không hợp lệ")
		}
		if e = tx.Save(&row).Error; e != nil {
			return e
		}
		if action != "records" {
			out = row
		}
		return nil
	})
	return out, e
}
func (s *Service) Audit(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) ([]Audit, error) {
	out := []Audit{}
	e := s.within(ctx, t, p, "attendance.read", func(tx *gorm.DB, p identity.Principal) error {
		if _, e := load(tx, p, id, false); e != nil {
			return e
		}
		return tx.Where("session_id=?", id).Order("created_at,id").Find(&out).Error
	})
	return out, e
}
func (s *Service) History(ctx context.Context, t tenancy.Tenant, p identity.Principal, student, term, subject uuid.UUID, limit int) ([]map[string]any, error) {
	out := []map[string]any{}
	if limit < 1 || limit > 100 {
		return out, invalid("Giới hạn không hợp lệ")
	}
	e := s.within(ctx, t, p, "attendance.read", func(tx *gorm.DB, p identity.Principal) error {
		var e error
		out, e = s.HistoryTx(tx, p, student, term, subject, limit)
		return e
	})
	return out, e
}
func ClosureValidator(tx *gorm.DB, term uuid.UUID, target string) error {
	return closureValidator(tx, term, target, nil)
}

// Run under the exclusive academic gate; unrelated courses do not block archive.
func CourseArchiveValidator(tx *gorm.DB, term, course uuid.UUID) error {
	return closureValidator(tx, term, "LOCKED", &course)
}
func closureValidator(tx *gorm.DB, term uuid.UUID, target string, course *uuid.UUID) error {
	rows := []Session{}
	if e := tx.Where("term_id=? AND status<>'FINALIZED'", term).Where("(?::uuid IS NULL OR course_offering_id=?)", course, course).Order("id").Find(&rows).Error; e != nil {
		return e
	}
	sources := []any{}
	for _, r := range rows {
		sources = append(sources, map[string]any{"id": r.ID, "type": "ATTENDANCE", "title": r.SessionDate.Format("2006-01-02"), "status": r.Status})
	}
	issues := []academic.ClosureIssue{}
	academic.AddClosureIssue(&issues, "ATTENDANCE_UNFINALIZED", "Buổi điểm danh chưa chốt", sources)
	return academic.ClosureResult(issues)
}

// HistoryTx is shared by parent dashboards and the dedicated attendance API.
// The outer application transaction holds identity, academic and content gates.
func (s *Service) HistoryTx(tx *gorm.DB, p identity.Principal, student, term, subject uuid.UUID, limit int) ([]map[string]any, error) {
	out := []map[string]any{}
	e := func() error {
		if p.User.Role == "STUDENT" {
			if p.User.ID != student {
				return identity.ErrForbidden
			}
		} else if p.User.Role == "PARENT" {
			if e := academic.RequireParentTx(tx, p.User.ID, student); e != nil {
				if e == gorm.ErrRecordNotFound {
					return identity.ErrForbidden
				}
				return e
			}
		} else {
			return identity.ErrForbidden
		}
		history, e := academic.StudentGradeHistoryTx(tx, p, student)
		if e != nil {
			return e
		}
		rows := []Session{}
		q := tx.Where("id IN(SELECT session_id FROM attendance_session_recipients WHERE student_id=?) AND (status='FINALIZED' OR (status='OPEN' AND reopened_count>0))", student)
		if term != uuid.Nil {
			q = q.Where("term_id=?", term)
		}
		if subject != uuid.Nil {
			q = q.Where("subject_id=?", subject)
		}
		if e = q.Clauses(clause.Locking{Strength: "SHARE"}).Order("session_date DESC,start_time DESC,id").Limit(limit).Find(&rows).Error; e != nil {
			return e
		}
		for _, row := range rows {
			var mark Record
			var markedAt *time.Time
			status, note := "UNDER_REVIEW", ""
			id := row.ID
			if row.Status == "FINALIZED" {
				e = tx.Take(&mark, "session_id=? AND student_id=?", row.ID, student).Error
				if e != nil && e != gorm.ErrRecordNotFound {
					return e
				}
				status = "NOT_MARKED"
				if e == nil {
					status, note, id = mark.Status, mark.Note, mark.ID
					markedAt = &mark.MarkedAt
				}
			}
			var cls any
			var sub any
			var trm any
			for _, c := range history.Classes {
				if c.ID == row.ClassID {
					cls = map[string]any{"id": c.ID, "name": c.Name, "code": c.Code}
				}
			}
			for _, v := range history.Subjects {
				if v.ID == row.SubjectID {
					sub = map[string]any{"id": v.ID, "name": v.Name, "vietnameseName": v.VietnameseName}
				}
			}
			for _, v := range history.Terms {
				if v.ID == row.TermID {
					trm = map[string]any{"id": v.ID, "name": v.Name}
				}
			}
			out = append(out, map[string]any{"id": id, "sessionId": row.ID, "classId": row.ClassID, "subjectId": row.SubjectID, "termId": row.TermID, "sessionDate": row.SessionDate, "startTime": row.StartTime, "endTime": row.EndTime, "period": row.Period, "label": row.Label, "status": status, "note": note, "markedAt": markedAt, "legacy": false, "class": cls, "subject": sub, "term": trm})
		}
		return nil
	}()
	return out, e
}
