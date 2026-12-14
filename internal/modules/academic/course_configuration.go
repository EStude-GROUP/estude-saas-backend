package academic

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Omitted fields are unchanged; an explicit empty list removes all assignments.
type CourseConfiguration struct {
	Revision            int64                 `json:"revision"`
	DisplayNameOverride *string               `json:"displayNameOverride,omitempty"`
	Status              *string               `json:"status,omitempty"`
	Teachers            *[]CourseTeacherInput `json:"teachers,omitempty"`
	StudentIDs          *[]uuid.UUID          `json:"studentIds,omitempty"`
}

// The form commits once, including gradebook setup, under the academic gate.
// Stale edits or any failed validation roll back memberships, audit and outbox.
func (s *Service) ConfigureCourse(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, in CourseConfiguration, setup func(*gorm.DB, identity.Principal, CourseView) error) (CourseView, error) {
	var out CourseView
	err := s.within(ctx, t, p, true, []string{"course_offerings.update"}, func(tx *gorm.DB, actor identity.Principal) error {
		if actor.User.Role != "ADMIN" {
			return identity.ErrForbidden
		}
		var row Course
		if err := tx.Where("id=?", id).Take(&row).Error; err != nil {
			return err
		}
		if row.Status == "ARCHIVED" {
			return conflict("Môn học đã lưu trữ, chỉ được xem")
		}
		if in.Revision < 1 || row.Revision != in.Revision {
			return conflict("Môn học vừa thay đổi. Hãy mở lại để cập nhật dữ liệu mới nhất")
		}
		before := row
		at := nowUTC()
		if in.DisplayNameOverride != nil {
			if row.Status != "DRAFT" {
				return conflict("Chỉ sửa tên môn học khi còn bản nháp")
			}
			title := strings.TrimSpace(*in.DisplayNameOverride)
			if len([]rune(title)) > 120 {
				return invalid("Tên môn học tối đa 120 ký tự")
			}
			row.DisplayNameOverride = nil
			if title != "" {
				row.DisplayNameOverride = &title
			}
		}
		if in.Teachers != nil {
			if !actor.Can("course_offerings.assign") {
				return identity.ErrForbidden
			}
			if err := replaceCourseTeachersTx(tx, actor, row, *in.Teachers, at); err != nil {
				return err
			}
		}
		if in.StudentIDs != nil {
			if !actor.Can("course_offerings.enroll") {
				return identity.ErrForbidden
			}
			if err := replaceCourseStudentsTx(tx, actor, row, *in.StudentIDs, at); err != nil {
				return err
			}
		}
		if setup != nil {
			view, err := courseViewTx(tx, row)
			if err != nil {
				return err
			}
			if err = setup(tx, actor, view); err != nil {
				return err
			}
		}
		if in.Status != nil && *in.Status != row.Status {
			if !actor.Can("course_offerings.lifecycle") {
				return identity.ErrForbidden
			}
			action := map[string]string{"OPEN": "open", "CLOSED": "close", "ARCHIVED": "archive"}[*in.Status]
			if action == "" {
				return invalid("Trạng thái môn học không hợp lệ")
			}
			if err := s.transitionCourseTx(tx, actor, &row, action, "", at); err != nil {
				return err
			}
		}
		if row.Status == "OPEN" {
			if err := requireSingleCourseTeacherTx(tx, row.ID); err != nil {
				return err
			}
		}
		row.Revision++
		row.UpdatedAt = at
		if err := tx.Save(&row).Error; err != nil {
			return err
		}
		if err := courseAuditTx(tx, actor, id, "CONFIGURED", "", before, row); err != nil {
			return err
		}
		var err error
		out, err = courseViewTx(tx, row)
		return err
	})
	return out, err
}

func replaceCourseTeachersTx(tx *gorm.DB, actor identity.Principal, course Course, teachers []CourseTeacherInput, at time.Time) error {
	if err := validateCourseTeachers(teachers); err != nil {
		return err
	}
	desired := make(map[uuid.UUID]string, len(teachers))
	for _, teacher := range teachers {
		desired[teacher.TeacherID] = teacher.Role
	}
	var current []CourseTeacher
	if err := tx.Where("course_offering_id=? AND effective_to IS NULL", course.ID).Find(&current).Error; err != nil {
		return err
	}
	for _, teacher := range teachers {
		unchanged := false
		for _, old := range current {
			if old.TeacherID == teacher.TeacherID && old.Role == teacher.Role {
				unchanged = true
				break
			}
		}
		if !unchanged {
			if err := assignableSubjectTx(tx, course.SubjectID); err != nil {
				return err
			}
			break
		}
	}
	// End changed roles before inserting replacements to preserve unique indexes.
	for _, old := range current {
		if desired[old.TeacherID] == old.Role {
			delete(desired, old.TeacherID)
			continue
		}
		if err := endCourseTeacherTx(tx, old, actor.User.ID, at); err != nil {
			return err
		}
		if err := courseAuditTx(tx, actor, course.ID, "TEACHER_ENDED", "", old, nil); err != nil {
			return err
		}
	}
	for _, teacher := range teachers {
		if desired[teacher.TeacherID] == "" {
			continue
		}
		if _, err := requireUser(tx, teacher.TeacherID, "TEACHER", true); err != nil {
			return err
		}
		next := CourseTeacher{Record: nowRecord(), CourseOfferingID: course.ID, TeacherID: teacher.TeacherID, Role: teacher.Role, EffectiveFrom: at, AssignedByID: actor.User.ID}
		if err := tx.Create(&next).Error; err != nil {
			return err
		}
		if err := courseAuditTx(tx, actor, course.ID, "TEACHER_ASSIGNED", "", nil, next); err != nil {
			return err
		}
	}
	return nil
}

func replaceCourseStudentsTx(tx *gorm.DB, actor identity.Principal, course Course, ids []uuid.UUID, at time.Time) error {
	if course.EnrollmentMode != "MANUAL" || (course.Status != "DRAFT" && course.Status != "OPEN") {
		return conflict("Chỉ thay đổi học sinh được chọn riêng khi môn học chưa kết thúc")
	}
	desired := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		if id == uuid.Nil || desired[id] {
			return invalid("Danh sách học sinh không hợp lệ hoặc bị trùng")
		}
		desired[id] = true
	}
	var current []CourseEnrollment
	if err := tx.Where("course_offering_id=? AND status='ACTIVE'", course.ID).Find(&current).Error; err != nil {
		return err
	}
	for _, old := range current {
		if desired[old.StudentID] {
			delete(desired, old.StudentID)
			continue
		}
		if err := withdrawCourseStudentTx(tx, old, actor.User.ID, at); err != nil {
			return err
		}
		if err := courseAuditTx(tx, actor, course.ID, "STUDENT_WITHDRAWN", "", old, nil); err != nil {
			return err
		}
	}
	for _, id := range ids {
		if !desired[id] {
			continue
		}
		if _, err := requireUser(tx, id, "STUDENT", true); err != nil {
			return err
		}
		var source Enrollment
		if err := tx.Where("class_id=? AND student_id=? AND is_active AND left_at IS NULL", course.PrimaryClassID, id).Take(&source).Error; err != nil {
			return invalid("Học sinh phải đang thuộc lớp của môn học")
		}
		next := CourseEnrollment{ID: uuid.New(), CourseOfferingID: course.ID, StudentID: id, Status: "ACTIVE", EnrolledAt: at, EnrollmentSource: "MANUAL", SourceClassEnrollmentID: &source.ID, AssignedByID: &actor.User.ID}
		if err := tx.Create(&next).Error; err != nil {
			return err
		}
		if err := courseAuditTx(tx, actor, course.ID, "STUDENT_ENROLLED", "", nil, next); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) transitionCourseTx(tx *gorm.DB, actor identity.Principal, row *Course, action, reason string, at time.Time) error {
	expected := map[string]string{"open": "DRAFT", "close": "OPEN", "archive": "CLOSED"}[action]
	if expected == "" || row.Status != expected {
		return conflict("Chuyển trạng thái môn học theo lớp không hợp lệ")
	}
	if len([]rune(strings.TrimSpace(reason))) > 500 {
		return invalid("Lý do tối đa 500 ký tự")
	}
	if action == "open" {
		term, _, _, _, err := courseContextTx(tx, row.TermID, row.PrimaryClassID, row.SubjectID)
		if err != nil {
			return err
		}
		if term.Status != "ACTIVE" {
			return conflict("Chỉ bắt đầu giảng dạy môn học khi học kỳ đang diễn ra")
		}
		if err = requireSingleCourseTeacherTx(tx, row.ID); err != nil {
			return err
		}
		var primary CourseTeacher
		if err = tx.Where("course_offering_id=? AND effective_to IS NULL", row.ID).Take(&primary).Error; err != nil {
			return err
		}
		if _, err = requireUser(tx, primary.TeacherID, "TEACHER", true); err != nil {
			return err
		}
		if row.EnrollmentMode == "CLASS_ROSTER" {
			if err = snapshotCourseRosterTx(tx, *row, actor, at); err != nil {
				return err
			}
		}
		row.Status = "OPEN"
		row.OpenedAt = &at
	} else if action == "close" {
		// A missing book must be configured while planning is still allowed.
		// Grading and attendance may otherwise be completed while CLOSED.
		issues := []ClosureIssue{}
		for _, check := range s.CourseArchiveValidators {
			if err := check(tx, row.TermID, row.ID); err != nil {
				var blocked *ClosureBlockers
				if !errors.As(err, &blocked) {
					return err
				}
				for _, issue := range blocked.Issues {
					if issue.Code == "GRADEBOOK_CONFIGURATION" {
						issues = append(issues, issue)
					}
				}
			}
		}
		if err := ClosureResult(issues); err != nil {
			return err
		}
		row.Status = "CLOSED"
		row.ClosedAt = &at
	} else {
		issues := []ClosureIssue{}
		for _, check := range s.CourseArchiveValidators {
			if err := check(tx, row.TermID, row.ID); err != nil {
				var blocked *ClosureBlockers
				if !errors.As(err, &blocked) {
					return err
				}
				issues = append(issues, blocked.Issues...)
			}
		}
		if err := ClosureResult(issues); err != nil {
			return err
		}
		row.Status = "ARCHIVED"
		row.ArchivedAt = &at
	}
	return courseAuditTx(tx, actor, row.ID, "STATUS_"+row.Status, reason, map[string]string{"status": expected}, map[string]string{"status": row.Status})
}

// All course assignment writes run under the exclusive academic gate. Historical
// co-teachers remain readable; only an explicit configuration closes them.
func validateCourseTeachers(teachers []CourseTeacherInput) error {
	if len(teachers) > 1 {
		return invalid("Mỗi môn của lớp chỉ phân công một giáo viên")
	}
	for _, teacher := range teachers {
		if teacher.TeacherID == uuid.Nil || teacher.Role != "PRIMARY_TEACHER" {
			return invalid("Cần chọn một giáo viên phụ trách, không hỗ trợ đồng giảng")
		}
	}
	return nil
}

func requireSingleCourseTeacherTx(tx *gorm.DB, courseID uuid.UUID) error {
	var teachers []CourseTeacher
	if err := tx.Where("course_offering_id=? AND effective_to IS NULL", courseID).Find(&teachers).Error; err != nil {
		return err
	}
	if len(teachers) != 1 || teachers[0].Role != "PRIMARY_TEACHER" {
		return conflict("Mỗi môn đang giảng dạy phải có đúng một giáo viên phụ trách. Hãy kiểm tra phân công của môn học")
	}
	return nil
}
