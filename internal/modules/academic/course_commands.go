package academic

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Inputs retain the old CourseService contract; academic year is derived from
// the class and term, never accepted as a second authority from the client.
type CourseInput struct {
	TermID              uuid.UUID            `json:"termId"`
	PrimaryClassID      uuid.UUID            `json:"primaryClassId"`
	SubjectID           uuid.UUID            `json:"subjectId"`
	EnrollmentMode      string               `json:"enrollmentMode"`
	SectionKey          string               `json:"sectionKey"`
	DisplayNameOverride *string              `json:"displayNameOverride"`
	Teachers            []CourseTeacherInput `json:"teachers,omitempty"`
}

type CourseTeacherInput struct {
	TeacherID uuid.UUID `json:"teacherId"`
	Role      string    `json:"role"`
}

type CourseChange struct {
	DisplayNameOverride *string   `json:"displayNameOverride"`
	TeacherID           uuid.UUID `json:"teacherId"`
	StudentID           uuid.UUID `json:"studentId"`
	Role                string    `json:"role"`
	Reason              string    `json:"reason"`
}

func courseContextTx(tx *gorm.DB, termID, classID, subjectID uuid.UUID) (Term, Class, Subject, Year, error) {
	var term Term
	err := tx.Where("id=? AND deleted_at IS NULL", termID).Take(&term).Error
	if err != nil {
		return term, Class{}, Subject{}, Year{}, err
	}
	c, err := requireClass(tx, classID)
	if err != nil {
		return term, c, Subject{}, Year{}, err
	}
	sub, err := requireSubject(tx, subjectID)
	if err != nil {
		return term, c, sub, Year{}, err
	}
	year, err := requireYear(tx, c.AcademicYearID)
	if err == nil && (term.AcademicYearID != c.AcademicYearID || !c.IsActive || !sub.IsActive || year.Status == "COMPLETED") {
		err = invalid("Lớp, môn và học kỳ phải hoạt động và thuộc cùng năm học chưa kết thúc")
	}
	return term, c, sub, year, err
}

func courseAuditTx(tx *gorm.DB, actor identity.Principal, id uuid.UUID, action, reason string, before, after any) error {
	b, err := json.Marshal(before)
	if err != nil {
		return err
	}
	a, err := json.Marshal(after)
	if err != nil {
		return err
	}
	if err = tx.Exec(`INSERT INTO course_offering_audits(id,course_offering_id,actor_id,action,reason,before,after) VALUES(?,?,?,?,?,?,?)`, uuid.New(), id, actor.User.ID, action, strings.TrimSpace(reason), string(b), string(a)).Error; err != nil {
		return err
	}
	return audit(tx, actor, id, "course."+strings.ToLower(action))
}

func (s *Service) CreateCourse(ctx context.Context, t tenancy.Tenant, p identity.Principal, in CourseInput) (CourseView, error) {
	return s.CreateCourseWithSetup(ctx, t, p, in, nil)
}

// Setup runs within the course transaction. Related modules must authorize their
// own writes; a failed setup rolls back the course, teachers, audits and outbox.
func (s *Service) CreateCourseWithSetup(ctx context.Context, t tenancy.Tenant, p identity.Principal, in CourseInput, setup func(*gorm.DB, identity.Principal, CourseView) error) (CourseView, error) {
	var out CourseView
	permissions := []string{"course_offerings.create"}
	if len(in.Teachers) > 0 {
		permissions = append(permissions, "course_offerings.assign")
	}
	err := s.within(ctx, t, p, true, permissions, func(tx *gorm.DB, actor identity.Principal) error {
		if actor.User.Role != "ADMIN" {
			return identity.ErrForbidden
		}
		seen := make(map[uuid.UUID]bool)
		primaryCount := 0
		for _, teacher := range in.Teachers {
			if teacher.TeacherID == uuid.Nil || seen[teacher.TeacherID] || (teacher.Role != "PRIMARY_TEACHER" && teacher.Role != "CO_TEACHER") {
				return invalid("Giáo viên, vai trò không hợp lệ hoặc giáo viên bị trùng")
			}
			seen[teacher.TeacherID] = true
			if teacher.Role == "PRIMARY_TEACHER" {
				primaryCount++
			}
			if _, err := requireUser(tx, teacher.TeacherID, "TEACHER", true); err != nil {
				return err
			}
		}
		if primaryCount > 1 {
			return invalid("Mỗi môn của lớp chỉ có một giáo viên chính")
		}
		in.SectionKey = strings.ToUpper(strings.TrimSpace(in.SectionKey))
		if in.SectionKey == "" {
			in.SectionKey = "MAIN"
		}
		if !regexp.MustCompile(`^[A-Z0-9_-]{1,24}$`).MatchString(in.SectionKey) || in.EnrollmentMode != "CLASS_ROSTER" && in.EnrollmentMode != "MANUAL" {
			return invalid("Mã nhóm hoặc chế độ ghi danh không hợp lệ")
		}
		if in.DisplayNameOverride != nil {
			v := strings.TrimSpace(*in.DisplayNameOverride)
			if len([]rune(v)) > 120 {
				return invalid("Tên lớp môn học tối đa 120 ký tự")
			}
			in.DisplayNameOverride = nil
			if v != "" {
				in.DisplayNameOverride = &v
			}
		}
		term, c, _, _, err := courseContextTx(tx, in.TermID, in.PrimaryClassID, in.SubjectID)
		if err != nil {
			return err
		}
		if term.Status != "ACTIVE" && term.Status != "UPCOMING" {
			return conflict("Không tạo lớp môn học trong học kỳ đã kết thúc hoặc khóa")
		}
		var count int64
		if err = tx.Model(&Course{}).Where("term_id=? AND primary_class_id=? AND subject_id=? AND section_key=?", term.ID, c.ID, in.SubjectID, in.SectionKey).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return conflict("Lớp môn học/nhóm này đã tồn tại trong học kỳ")
		}
		row := Course{Record: nowRecord(), AcademicYearID: c.AcademicYearID, TermID: term.ID, PrimaryClassID: c.ID, SubjectID: in.SubjectID, SectionKey: in.SectionKey, EnrollmentMode: in.EnrollmentMode, DisplayNameOverride: in.DisplayNameOverride, Status: "DRAFT", Revision: 1, CreatedByID: actor.User.ID}
		if err = tx.Create(&row).Error; err != nil {
			return err
		}
		if err = courseAuditTx(tx, actor, row.ID, "CREATED", "", nil, row); err != nil {
			return err
		}
		for _, teacher := range in.Teachers {
			assignment := CourseTeacher{Record: nowRecord(), CourseOfferingID: row.ID, TeacherID: teacher.TeacherID, Role: teacher.Role, EffectiveFrom: nowUTC(), AssignedByID: actor.User.ID}
			if err = tx.Create(&assignment).Error; err != nil {
				return err
			}
			if err = courseAuditTx(tx, actor, row.ID, "TEACHER_ASSIGNED", "", nil, assignment); err != nil {
				return err
			}
		}
		out, err = courseViewTx(tx, row)
		if err == nil && setup != nil {
			err = setup(tx, actor, out)
		}
		return err
	})
	return out, err
}

func (s *Service) ChangeCourse(ctx context.Context, t tenancy.Tenant, p identity.Principal, id, member uuid.UUID, action string, in CourseChange) (any, error) {
	var out any
	permission := map[string]string{"update": "course_offerings.update", "teacher": "course_offerings.assign", "primary": "course_offerings.assign", "endTeacher": "course_offerings.assign", "enroll": "course_offerings.enroll", "withdraw": "course_offerings.enroll", "open": "course_offerings.lifecycle", "close": "course_offerings.lifecycle", "archive": "course_offerings.lifecycle"}[action]
	if permission == "" {
		return nil, identity.ErrInvalid
	}
	err := s.within(ctx, t, p, true, []string{permission}, func(tx *gorm.DB, actor identity.Principal) error {
		if actor.User.Role != "ADMIN" {
			return identity.ErrForbidden
		}
		var row Course
		if err := tx.Where("id=?", id).Take(&row).Error; err != nil {
			return err
		}
		if row.Status == "ARCHIVED" {
			return conflict("Lớp môn học đã lưu trữ, chỉ được xem")
		}
		at := nowUTC()
		var err error
		switch action {
		case "update":
			if row.Status != "DRAFT" {
				return conflict("Chỉ sửa tên lớp môn học khi còn bản nháp")
			}
			var title *string
			if in.DisplayNameOverride != nil {
				v := strings.TrimSpace(*in.DisplayNameOverride)
				if len([]rune(v)) > 120 {
					return invalid("Tên lớp môn học tối đa 120 ký tự")
				}
				if v != "" {
					title = &v
				}
			}
			before := row.DisplayNameOverride
			row.DisplayNameOverride = title
			err = courseAuditTx(tx, actor, id, "UPDATED", "", map[string]any{"displayNameOverride": before}, map[string]any{"displayNameOverride": title})
		case "teacher", "primary", "endTeacher":
			teacher := in.TeacherID
			if action == "endTeacher" {
				teacher = member
			}
			if teacher == uuid.Nil {
				return invalid("Cần chọn giáo viên")
			}
			var rows []CourseTeacher
			if err = tx.Where("course_offering_id=? AND effective_to IS NULL", id).Find(&rows).Error; err != nil {
				return err
			}
			var current, primary *CourseTeacher
			for i := range rows {
				if rows[i].TeacherID == teacher {
					current = &rows[i]
				}
				if rows[i].Role == "PRIMARY_TEACHER" {
					primary = &rows[i]
				}
			}
			if action == "endTeacher" {
				if current == nil {
					return gorm.ErrRecordNotFound
				}
				if row.Status == "OPEN" && current.Role == "PRIMARY_TEACHER" {
					return conflict("Phải thay giáo viên chính trước khi kết thúc phân công")
				}
				if err = endCourseTeacherTx(tx, *current, actor.User.ID, at); err != nil {
					return err
				}
				before := *current
				current.EffectiveTo = &at
				current.EndedByID = &actor.User.ID
				current.UpdatedAt = at
				out = current
				err = courseAuditTx(tx, actor, id, "TEACHER_ENDED", "", before, current)
			} else {
				if _, err = requireUser(tx, teacher, "TEACHER", true); err != nil {
					return err
				}
				role := in.Role
				if action == "primary" {
					role = "PRIMARY_TEACHER"
				}
				if role != "PRIMARY_TEACHER" && role != "CO_TEACHER" {
					return invalid("Vai trò giáo viên không hợp lệ")
				}
				if action == "teacher" {
					if current != nil {
						return conflict("Giáo viên đã được phân công vào lớp môn học")
					}
					if role == "PRIMARY_TEACHER" && primary != nil {
						return conflict("Đã có giáo viên chính; hãy dùng thao tác thay thế")
					}
				} else {
					if primary != nil && primary.TeacherID == teacher {
						out = *primary
						return nil
					}
					for _, old := range []*CourseTeacher{primary, current} {
						if old != nil {
							if err = endCourseTeacherTx(tx, *old, actor.User.ID, at); err != nil {
								return err
							}
						}
					}
				}
				next := CourseTeacher{Record: nowRecord(), CourseOfferingID: id, TeacherID: teacher, Role: role, EffectiveFrom: at, AssignedByID: actor.User.ID}
				if err = tx.Create(&next).Error; err != nil {
					return err
				}
				out = next
				verb := "TEACHER_ASSIGNED"
				if action == "primary" {
					verb = "PRIMARY_REPLACED"
				}
				err = courseAuditTx(tx, actor, id, verb, "", primary, next)
			}
		case "enroll", "withdraw":
			student := in.StudentID
			if action == "withdraw" {
				student = member
			}
			if student == uuid.Nil {
				return invalid("Cần chọn học sinh")
			}
			if row.Status != "DRAFT" && row.Status != "OPEN" {
				return conflict("Lớp môn học đã đóng, không thay đổi ghi danh")
			}
			if row.EnrollmentMode != "MANUAL" {
				return conflict("Danh sách cả lớp được đồng bộ từ lớp học")
			}
			var current CourseEnrollment
			err = tx.Where("course_offering_id=? AND student_id=? AND status='ACTIVE'", id, student).Take(&current).Error
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			if action == "withdraw" {
				if err != nil {
					return err
				}
				if err = withdrawCourseStudentTx(tx, current, actor.User.ID, at); err != nil {
					return err
				}
				before := current
				current.Status = "WITHDRAWN"
				current.WithdrawnAt = &at
				current.WithdrawnByID = &actor.User.ID
				out = current
				err = courseAuditTx(tx, actor, id, "STUDENT_WITHDRAWN", "", before, current)
			} else {
				if _, err = requireUser(tx, student, "STUDENT", true); err != nil {
					return err
				}
				var source Enrollment
				if err = tx.Where("class_id=? AND student_id=? AND is_active AND left_at IS NULL", row.PrimaryClassID, student).Take(&source).Error; err != nil {
					return invalid("Học sinh phải đang thuộc lớp của lớp môn học")
				}
				if current.ID != uuid.Nil {
					out = current
					return nil
				}
				next := CourseEnrollment{ID: uuid.New(), CourseOfferingID: id, StudentID: student, Status: "ACTIVE", EnrolledAt: at, EnrollmentSource: "MANUAL", SourceClassEnrollmentID: &source.ID, AssignedByID: &actor.User.ID}
				if err = tx.Create(&next).Error; err != nil {
					return err
				}
				out = next
				err = courseAuditTx(tx, actor, id, "STUDENT_ENROLLED", "", nil, next)
			}
		case "open", "close", "archive":
			expected := map[string]string{"open": "DRAFT", "close": "OPEN", "archive": "CLOSED"}[action]
			if row.Status != expected {
				return conflict("Chuyển trạng thái lớp môn học không hợp lệ")
			}
			if len([]rune(strings.TrimSpace(in.Reason))) > 500 {
				return invalid("Lý do tối đa 500 ký tự")
			}
			if action == "open" {
				term, _, _, _, e := courseContextTx(tx, row.TermID, row.PrimaryClassID, row.SubjectID)
				if e != nil {
					return e
				}
				if term.Status != "ACTIVE" {
					return conflict("Chỉ mở lớp môn học khi học kỳ đang diễn ra")
				}
				var primary CourseTeacher
				if e = tx.Where("course_offering_id=? AND role='PRIMARY_TEACHER' AND effective_to IS NULL", id).Take(&primary).Error; e != nil {
					return conflict("Cần phân công giáo viên chính trước khi mở lớp môn học")
				}
				if _, e = requireUser(tx, primary.TeacherID, "TEACHER", true); e != nil {
					return e
				}
				if row.EnrollmentMode == "CLASS_ROSTER" {
					if e = snapshotCourseRosterTx(tx, row, actor, at); e != nil {
						return e
					}
				}
				row.Status = "OPEN"
				row.OpenedAt = &at
			} else if action == "close" {
				row.Status = "CLOSED"
				row.ClosedAt = &at
			} else {
				row.Status = "ARCHIVED"
				row.ArchivedAt = &at
			}
			err = courseAuditTx(tx, actor, id, "STATUS_"+row.Status, in.Reason, map[string]string{"status": expected}, map[string]string{"status": row.Status})
		}
		if err != nil {
			return err
		}
		row.Revision++
		row.UpdatedAt = at
		if err = tx.Save(&row).Error; err != nil {
			return err
		}
		if action == "update" || action == "open" || action == "close" || action == "archive" {
			out, err = courseViewTx(tx, row)
		}
		return err
	})
	return out, err
}

func endCourseTeacherTx(tx *gorm.DB, row CourseTeacher, actor uuid.UUID, at time.Time) error {
	return tx.Model(&CourseTeacher{}).Where("id=? AND effective_to IS NULL", row.ID).Updates(map[string]any{"effective_to": at, "ended_by_id": actor, "updated_at": at}).Error
}
func withdrawCourseStudentTx(tx *gorm.DB, row CourseEnrollment, actor uuid.UUID, at time.Time) error {
	return tx.Model(&CourseEnrollment{}).Where("id=? AND status='ACTIVE'", row.ID).Updates(map[string]any{"status": "WITHDRAWN", "withdrawn_at": at, "withdrawn_by_id": actor}).Error
}
func snapshotCourseRosterTx(tx *gorm.DB, c Course, actor identity.Principal, at time.Time) error {
	var sources []Enrollment
	if err := tx.Where("class_id=? AND is_active AND left_at IS NULL", c.PrimaryClassID).Find(&sources).Error; err != nil {
		return err
	}
	for _, source := range sources {
		if _, err := requireUser(tx, source.StudentID, "STUDENT", true); err != nil {
			if errors.Is(err, identity.ErrInvalid) {
				continue
			}
			var invalidUser *Error
			if errors.As(err, &invalidUser) && invalidUser.Status == 400 {
				continue
			}
			return err
		}
		var n int64
		if err := tx.Model(&CourseEnrollment{}).Where("course_offering_id=? AND student_id=? AND status='ACTIVE'", c.ID, source.StudentID).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			continue
		}
		row := CourseEnrollment{ID: uuid.New(), CourseOfferingID: c.ID, StudentID: source.StudentID, Status: "ACTIVE", EnrolledAt: at, EnrollmentSource: "CLASS_ROSTER", SourceClassEnrollmentID: &source.ID, AssignedByID: &actor.User.ID}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
	}
	return nil
}

// Called under the same exclusive academic gate as class joins/removals and
// OPEN, so a roster snapshot can never miss a concurrent join or transfer.
func syncCourseRosterTx(tx *gorm.DB, actor identity.Principal, source Enrollment) error {
	var courses []Course
	if err := tx.Where("primary_class_id=? AND status IN('DRAFT','OPEN')", source.ClassID).Find(&courses).Error; err != nil {
		return err
	}
	for _, c := range courses {
		if source.LeftAt == nil {
			if c.EnrollmentMode != "CLASS_ROSTER" || c.Status != "OPEN" {
				continue
			}
			if err := snapshotCourseRosterTx(tx, c, actor, source.JoinedAt); err != nil {
				return err
			}
		} else {
			var rows []CourseEnrollment
			if err := tx.Where("course_offering_id=? AND student_id=? AND status='ACTIVE'", c.ID, source.StudentID).Find(&rows).Error; err != nil {
				return err
			}
			for _, row := range rows {
				if err := withdrawCourseStudentTx(tx, row, actor.User.ID, *source.LeftAt); err != nil {
					return err
				}
			}
		}
		if err := courseAuditTx(tx, actor, c.ID, "CLASS_ROSTER_CHANGED", "", nil, source); err != nil {
			return err
		}
		if err := tx.Model(&Course{}).Where("id=?", c.ID).Updates(map[string]any{"revision": gorm.Expr("revision+1"), "updated_at": nowUTC()}).Error; err != nil {
			return err
		}
	}
	return nil
}
