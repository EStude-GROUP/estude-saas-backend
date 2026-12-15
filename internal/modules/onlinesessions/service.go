package onlinesessions

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func courseTx(tx *gorm.DB, p identity.Principal, id uuid.UUID, mode string) (academic.Course, error) {
	var c academic.Course
	if id == uuid.Nil {
		return c, invalid("Cần chọn môn học theo lớp")
	}
	if p.User.Role == "ADMIN" && !p.Can("online_sessions.manage") {
		return c, identity.ErrForbidden
	}
	if e := academic.CourseSourceTx(tx, p, &id, mode); e != nil {
		return c, e
	}
	e := tx.Where("id=?", id).Take(&c).Error
	if e == nil && p.User.Role == "TEACHER" {
		var n int64
		e = tx.Model(&academic.CourseTeacher{}).Where("course_offering_id=? AND teacher_id=? AND effective_to IS NULL AND effective_from<=now()", id, p.User.ID).Count(&n).Error
		if e == nil && n == 0 {
			e = gorm.ErrRecordNotFound
		}
	}
	return c, e
}
func participantsTx(tx *gorm.DB, c academic.Course) ([]Person, error) {
	out := []Person{}
	e := tx.Table("users u").Select("u.id,u.full_name,u.account_name").Where("u.role='STUDENT' AND u.status='ACTIVE' AND u.deleted_at IS NULL").
		Where("EXISTS(SELECT 1 FROM course_enrollments e WHERE e.course_offering_id=? AND e.student_id=u.id AND e.status='ACTIVE')", c.ID).
		Where("EXISTS(SELECT 1 FROM class_student_enrollments e WHERE e.class_id=? AND e.student_id=u.id AND e.is_active AND e.left_at IS NULL)", c.PrimaryClassID).Order("u.full_name,u.id").Scan(&out).Error
	return out, e
}
func teachersTx(tx *gorm.DB, c academic.Course) ([]Person, error) {
	out := []Person{}
	e := tx.Table("users u").Select("u.id,u.full_name,u.account_name").Where("u.role='TEACHER' AND u.status='ACTIVE' AND u.deleted_at IS NULL").Where("EXISTS(SELECT 1 FROM course_teacher_assignments a WHERE a.course_offering_id=? AND a.teacher_id=u.id AND a.effective_to IS NULL AND a.effective_from<=now())", c.ID).Order("u.full_name,u.id").Scan(&out).Error
	return out, e
}
func selectedTx(tx *gorm.DB, id uuid.UUID) ([]uuid.UUID, error) {
	ids := []uuid.UUID{}
	e := tx.Table("online_session_recipients").Where("session_id=?", id).Order("student_id").Pluck("student_id", &ids).Error
	return ids, e
}
func authorizeRow(tx *gorm.DB, p identity.Principal, row Session, write bool) (academic.Course, error) {
	mode := "READ"
	if write {
		mode = "PLAN"
	}
	c, e := courseTx(tx, p, row.CourseOfferingID, mode)
	if e != nil {
		return c, e
	}
	if write && (p.User.Role == "STUDENT" || p.User.Role == "TEACHER" && row.OrganizerID != p.User.ID) {
		return c, identity.ErrForbidden
	}
	if p.User.Role == "STUDENT" {
		if row.Status == "DRAFT" {
			return c, gorm.ErrRecordNotFound
		}
		if row.Audience == "SELECTED" {
			var n int64
			if e = tx.Table("online_session_recipients").Where("session_id=? AND student_id=?", row.ID, p.User.ID).Count(&n).Error; e != nil {
				return c, e
			}
			if n == 0 {
				return c, gorm.ErrRecordNotFound
			}
		}
	}
	return c, nil
}
func (s *Service) viewTx(tx *gorm.DB, p identity.Principal, row Session, c academic.Course) (View, error) {
	now := s.now()
	v := View{Session: row, ClassID: c.PrimaryClassID, TermID: c.TermID, State: State(row, now), JoinOpensAt: row.StartsAt.Add(-15 * time.Minute), ServerNow: now, StudentIDs: []uuid.UUID{}}
	var names struct{ ClassName, ClassCode, SubjectName, CourseName, OrganizerName string }
	if e := tx.Raw("SELECT cl.name AS class_name,cl.code AS class_code,coalesce(nullif(sub.vietnamese_name,''),sub.name) AS subject_name,coalesce(nullif(c.display_name_override,''),coalesce(nullif(sub.vietnamese_name,''),sub.name)||' · '||cl.name||' · '||t.name) AS course_name,u.full_name AS organizer_name FROM course_offerings c JOIN school_classes cl ON cl.id=c.primary_class_id JOIN subjects sub ON sub.id=c.subject_id JOIN terms t ON t.id=c.term_id JOIN users u ON u.id=? WHERE c.id=?", row.OrganizerID, c.ID).Scan(&names).Error; e != nil {
		return v, e
	}
	v.ClassCode = names.ClassCode
	v.ClassName, v.SubjectName, v.CourseName, v.OrganizerName = names.ClassName, names.SubjectName, names.CourseName, names.OrganizerName
	own := p.User.Role == "ADMIN" && p.Can("online_sessions.manage") || p.User.Role == "TEACHER" && row.OrganizerID == p.User.ID
	writable := row.Status != "CANCELLED" && now.Before(row.EndsAt) && (c.Status == "DRAFT" || c.Status == "OPEN")
	v.CanEdit = own && writable && p.Can("online_sessions.update")
	v.CanCancel = own && writable && row.Status == "SCHEDULED" && p.Can("online_sessions.cancel")
	v.CanJoin = Joinable(row, now) && c.Status == "OPEN"
	if p.User.Role == "STUDENT" {
		v.MeetingURL = ""
		v.MeetingPasscode = ""
	} else {
		var e error
		v.StudentIDs, e = selectedTx(tx, row.ID)
		if e != nil {
			return v, e
		}
	}
	return v, nil
}
func (s *Service) Roster(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) (map[string]any, error) {
	var out map[string]any
	e := s.within(ctx, t, p, false, "online_sessions.read", func(tx *gorm.DB, a identity.Principal) error {
		if a.User.Role == "STUDENT" {
			return identity.ErrForbidden
		}
		c, e := courseTx(tx, a, id, "READ")
		if e != nil {
			return e
		}
		students, e := participantsTx(tx, c)
		if e != nil {
			return e
		}
		teachers, e := teachersTx(tx, c)
		out = map[string]any{"students": students, "teachers": teachers}
		return e
	})
	return out, e
}
func (s *Service) List(ctx context.Context, t tenancy.Tenant, p identity.Principal, courseID uuid.UUID) ([]View, error) {
	out := []View{}
	e := s.within(ctx, t, p, false, "online_sessions.read", func(tx *gorm.DB, a identity.Principal) error {
		if courseID == uuid.Nil && a.User.Role != "TEACHER" && (a.User.Role != "ADMIN" || !a.Can("online_sessions.manage")) {
			return identity.ErrForbidden
		}
		q := tx.Where("deleted_at IS NULL")
		if a.User.Role == "TEACHER" {
			q = q.Where(`course_offering_id IN (SELECT course_offering_id FROM course_teacher_assignments WHERE teacher_id=? AND effective_to IS NULL AND effective_from<=now())`, a.User.ID)
		}
		if courseID != uuid.Nil {
			if _, e := courseTx(tx, a, courseID, "READ"); e != nil {
				return e
			}
			q = q.Where("course_offering_id=?", courseID)
		}
		rows := []Session{}
		if e := q.Order("starts_at DESC,id").Limit(1000).Find(&rows).Error; e != nil {
			return e
		}
		for _, row := range rows {
			if e := tx.Exec("SELECT set_config('estude.work_course','',true)").Error; e != nil {
				return e
			}
			c, e := authorizeRow(tx, a, row, false)
			if errors.Is(e, gorm.ErrRecordNotFound) {
				continue
			}
			if e != nil {
				return e
			}
			v, e := s.viewTx(tx, a, row, c)
			if e != nil {
				return e
			}
			out = append(out, v)
		}
		return nil
	})
	return out, e
}
func (s *Service) Detail(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) (View, error) {
	var out View
	e := s.within(ctx, t, p, false, "online_sessions.read", func(tx *gorm.DB, a identity.Principal) error {
		var row Session
		if e := tx.Where("id=? AND deleted_at IS NULL", id).Take(&row).Error; e != nil {
			return e
		}
		c, e := authorizeRow(tx, a, row, false)
		if e != nil {
			return e
		}
		out, e = s.viewTx(tx, a, row, c)
		return e
	})
	return out, e
}
func (s *Service) Save(ctx context.Context, t tenancy.Tenant, p identity.Principal, courseID, id uuid.UUID, in Input) (View, error) {
	var out View
	perm := "online_sessions.update"
	if id == uuid.Nil {
		perm = "online_sessions.create"
	}
	e := s.within(ctx, t, p, true, perm, func(tx *gorm.DB, a identity.Principal) error {
		if a.User.Role == "STUDENT" {
			return identity.ErrForbidden
		}
		now := s.now()
		row := Session{}
		create := id == uuid.Nil
		if create {
			if in.RequestKey == uuid.Nil {
				return invalid("Thiếu mã yêu cầu tạo buổi học")
			}
			var previous Session
			e := tx.Where("created_by=? AND request_key=?", a.User.ID, in.RequestKey).Take(&previous).Error
			if e == nil {
				if previous.CourseOfferingID != courseID || previous.RequestHash != hash(in) {
					return conflict("Mã yêu cầu đã được sử dụng cho nội dung khác")
				}
				if previous.DeletedAt != nil {
					return conflict("Buổi học đã được xóa")
				}
				c, e := authorizeRow(tx, a, previous, false)
				if e != nil {
					return e
				}
				out, e = s.viewTx(tx, a, previous, c)
				return e
			}
			if !errors.Is(e, gorm.ErrRecordNotFound) {
				return e
			}
			row = Session{ID: uuid.New(), CourseOfferingID: courseID, CreatedBy: a.User.ID, CreatedAt: now, Revision: 1, RequestKey: in.RequestKey, RequestHash: hash(in)}
		} else {
			if e := tx.Where("id=? AND deleted_at IS NULL", id).Take(&row).Error; e != nil {
				return e
			}
			if row.Revision != in.Revision {
				return conflict("Buổi học đã thay đổi, vui lòng tải lại")
			}
			if row.Status == "CANCELLED" || !now.Before(row.EndsAt) {
				return conflict("Buổi học đã hủy hoặc kết thúc chỉ được xem")
			}
			if row.Status == "SCHEDULED" && in.Status != "SCHEDULED" {
				return conflict("Buổi đã công bố chỉ được cập nhật hoặc hủy")
			}
			row.Revision++
		}
		if create {
			row.OrganizerID = a.User.ID
		}
		c, e := authorizeRow(tx, a, row, true)
		if e != nil {
			return e
		}
		if in.OrganizerID == uuid.Nil {
			if create {
				in.OrganizerID = a.User.ID
			} else {
				in.OrganizerID = row.OrganizerID
			}
		}
		if a.User.Role == "TEACHER" && in.OrganizerID != a.User.ID {
			return identity.ErrForbidden
		}
		teachers, e := teachersTx(tx, c)
		if e != nil {
			return e
		}
		organizerOK := false
		for _, v := range teachers {
			if v.ID == in.OrganizerID {
				organizerOK = true
			}
		}
		if !organizerOK {
			return invalid("Người tổ chức phải là giáo viên đang được phân công")
		}
		if len([]rune(strings.TrimSpace(in.Title))) < 2 || len([]rune(in.Title)) > 200 || len([]rune(in.Description)) > 4000 {
			return invalid("Tên buổi học từ 2–200 ký tự, mô tả tối đa 4000 ký tự")
		}
		if in.Platform != "MEET" && in.Platform != "ZOOM" || in.Status != "DRAFT" && in.Status != "SCHEDULED" || in.Audience != "ALL" && in.Audience != "SELECTED" {
			return invalid("Nền tảng, trạng thái hoặc đối tượng không hợp lệ")
		}
		if in.StartsAt.IsZero() || !in.EndsAt.After(in.StartsAt) {
			return invalid("Giờ kết thúc phải sau giờ bắt đầu")
		}
		var term academic.Term
		if e = tx.Where("id=?", c.TermID).Take(&term).Error; e != nil {
			return e
		}
		if in.StartsAt.Before(term.StartsAt) || in.EndsAt.After(term.EndsAt) {
			return invalid("Lịch học phải nằm trong học kỳ")
		}
		if term.Status == "LOCKED" || term.Status == "COMPLETED" {
			return conflict("Học kỳ đã kết thúc hoặc khóa")
		}
		if in.Status == "SCHEDULED" {
			if c.Status != "OPEN" {
				return conflict("Cần bắt đầu giảng dạy môn học trước khi công bố")
			}
			if e = academic.RequireWritableTx(tx, academic.AcademicScope{ClassID: c.PrimaryClassID, SubjectID: c.SubjectID, TermID: c.TermID}, now); e != nil {
				return e
			}
			// A live meeting can still update its description/link, but never be moved
			// back to an already elapsed start time.
			if !in.StartsAt.After(now) && (create || row.Status != "SCHEDULED" || !in.StartsAt.Equal(row.StartsAt) || !in.EndsAt.Equal(row.EndsAt)) {
				return invalid("Không thể công bố lịch bắt đầu trong quá khứ")
			}
		}
		link := strings.TrimSpace(in.MeetingURL)
		if (link != "" || in.Status == "SCHEDULED") && !ValidateURL(in.Platform, link) {
			return invalid("Nhập đường dẫn HTTPS tham gia Google Meet hoặc Zoom hợp lệ")
		}
		passcode := row.MeetingPasscode
		if in.MeetingPasscode != nil {
			passcode = strings.TrimSpace(*in.MeetingPasscode)
			if !validPasscode(passcode) {
				return invalid("Mật khẩu tham gia tối đa 128 ký tự, không chứa ký tự điều khiển")
			}
		}
		if in.Platform != "ZOOM" {
			passcode = ""
		}
		students, e := participantsTx(tx, c)
		if e != nil {
			return e
		}
		valid := map[uuid.UUID]bool{}
		for _, v := range students {
			valid[v.ID] = true
		}
		seen := map[uuid.UUID]bool{}
		if in.Audience == "ALL" && len(in.StudentIDs) > 0 {
			return invalid("Cả lớp không nhận danh sách nhóm riêng")
		}
		if in.Audience == "SELECTED" && (len(in.StudentIDs) == 0 || len(in.StudentIDs) > 1000) {
			return invalid("Chọn ít nhất một học sinh")
		}
		for _, v := range in.StudentIDs {
			if !valid[v] || seen[v] {
				return invalid("Học sinh không thuộc môn học theo lớp hoặc bị chọn trùng")
			}
			seen[v] = true
		}
		before := row
		oldRecipients, e := recipientsTx(tx, row, c)
		if e != nil {
			return e
		}
		row.OrganizerID, row.Title, row.Description, row.Platform, row.MeetingURL = in.OrganizerID, strings.TrimSpace(in.Title), strings.TrimSpace(in.Description), in.Platform, link
		row.MeetingPasscode = passcode
		row.StartsAt, row.EndsAt, row.Audience, row.Status, row.UpdatedAt = in.StartsAt.UTC(), in.EndsAt.UTC(), in.Audience, in.Status, now
		if create {
			e = tx.Create(&row).Error
		} else {
			e = tx.Save(&row).Error
		}
		if e != nil {
			return e
		}
		if e = tx.Exec("DELETE FROM online_session_recipients WHERE session_id=?", row.ID).Error; e != nil {
			return e
		}
		for _, student := range in.StudentIDs {
			if e = tx.Exec("INSERT INTO online_session_recipients(session_id,student_id) VALUES(?,?)", row.ID, student).Error; e != nil {
				return e
			}
		}
		action := "UPDATED"
		if create {
			action = "CREATED"
		}
		if e = auditTx(tx, a, row, action, in.StudentIDs); e != nil {
			return e
		}
		if row.Status == "SCHEDULED" {
			if e = notifyChangeTx(tx, before, row, c, oldRecipients); e != nil {
				return e
			}
			if e = scheduleTx(tx, row, now); e != nil {
				return e
			}
		}
		out, e = s.viewTx(tx, a, row, c)
		return e
	})
	return out, e
}
func auditTx(tx *gorm.DB, a identity.Principal, row Session, action string, students []uuid.UUID) error {
	details, _ := jsonDetails(row, students)
	return tx.Create(&Audit{ID: uuid.New(), SessionID: row.ID, ActorID: a.User.ID, Revision: row.Revision, Action: action, Details: details, CreatedAt: row.UpdatedAt}).Error
}
func (s *Service) Change(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, revision int64, reason string, remove bool) error {
	perm := "online_sessions.cancel"
	if remove {
		perm = "online_sessions.update"
	}
	return s.within(ctx, t, p, true, perm, func(tx *gorm.DB, a identity.Principal) error {
		var row Session
		if e := tx.Where("id=? AND deleted_at IS NULL", id).Take(&row).Error; e != nil {
			return e
		}
		c, e := authorizeRow(tx, a, row, true)
		if e != nil {
			return e
		}
		if row.Revision != revision {
			return conflict("Buổi học đã thay đổi, vui lòng tải lại")
		}
		if row.Status == "CANCELLED" || !s.now().Before(row.EndsAt) {
			return conflict("Buổi học đã hủy hoặc kết thúc")
		}
		if remove && row.Status != "DRAFT" {
			return conflict("Chỉ được xóa bản nháp")
		}
		if !remove && (row.Status != "SCHEDULED" || len([]rune(strings.TrimSpace(reason))) < 2 || len([]rune(reason)) > 1000) {
			return invalid("Cần lý do hủy buổi đã công bố (2–1000 ký tự)")
		}
		row.UpdatedAt = s.now()
		row.Revision++
		action := "DELETED"
		if remove {
			row.DeletedAt = &row.UpdatedAt
		} else {
			row.Status = "CANCELLED"
			row.CancelReason = strings.TrimSpace(reason)
			row.CancelledBy = &a.User.ID
			row.CancelledAt = &row.UpdatedAt
			action = "CANCELLED"
		}
		if e = tx.Save(&row).Error; e != nil {
			return e
		}
		if e = auditTx(tx, a, row, action, nil); e != nil {
			return e
		}
		if !remove {
			return notifyTx(tx, row, c, "Đã hủy buổi học online", row.CancelReason)
		}
		return nil
	})
}
func (s *Service) Join(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) (map[string]any, error) {
	var out map[string]any
	e := s.within(ctx, t, p, false, "online_sessions.read", func(tx *gorm.DB, a identity.Principal) error {
		var row Session
		if e := tx.Where("id=? AND deleted_at IS NULL", id).Take(&row).Error; e != nil {
			return e
		}
		c, e := authorizeRow(tx, a, row, false)
		if e != nil {
			return e
		}
		if !Joinable(row, s.now()) || c.Status != "OPEN" {
			return conflict("Chỉ vào học từ 15 phút trước giờ bắt đầu đến giờ kết thúc")
		}
		if e = academic.RequireWritableTx(tx, academic.AcademicScope{ClassID: c.PrimaryClassID, SubjectID: c.SubjectID, TermID: c.TermID}, s.now()); e != nil {
			return e
		}
		teachers, e := teachersTx(tx, c)
		if e != nil {
			return e
		}
		found := false
		for _, teacher := range teachers {
			if teacher.ID == row.OrganizerID {
				found = true
			}
		}
		if !found {
			return conflict("Buổi học cần nhà trường cập nhật người tổ chức")
		}
		if !ValidateURL(row.Platform, row.MeetingURL) {
			return conflict("Đường dẫn buổi học không hợp lệ")
		}
		if e = tx.Exec("INSERT INTO online_session_join_events(id,session_id,user_id,revision,created_at) VALUES(?,?,?,?,?)", uuid.New(), row.ID, a.User.ID, row.Revision, s.now()).Error; e != nil {
			return e
		}
		out = map[string]any{"url": row.MeetingURL, "meetingPasscode": row.MeetingPasscode}
		return nil
	})
	return out, e
}
func (s *Service) History(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) (map[string]any, error) {
	var out map[string]any
	e := s.within(ctx, t, p, false, "online_sessions.read", func(tx *gorm.DB, a identity.Principal) error {
		if a.User.Role == "STUDENT" {
			return identity.ErrForbidden
		}
		var row Session
		if e := tx.Where("id=?", id).Take(&row).Error; e != nil {
			return e
		}
		if _, e := authorizeRow(tx, a, row, false); e != nil {
			return e
		}
		audits := []Audit{}
		if e := tx.Where("session_id=?", id).Order("revision DESC").Find(&audits).Error; e != nil {
			return e
		}
		type Click struct {
			UserID        uuid.UUID `json:"userId"`
			FullName      string    `json:"fullName"`
			Clicks        int       `json:"clicks"`
			LastClickedAt time.Time `json:"lastClickedAt"`
		}
		clicks := []Click{}
		if e := tx.Table("online_session_join_events j").Select("j.user_id,u.full_name,count(*) AS clicks,max(j.created_at) AS last_clicked_at").Joins("JOIN users u ON u.id=j.user_id").Where("j.session_id=?", id).Group("j.user_id,u.full_name").Scan(&clicks).Error; e != nil {
			return e
		}
		out = map[string]any{"audits": audits, "joinClicks": clicks}
		return nil
	})
	return out, e
}
