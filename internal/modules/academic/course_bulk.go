package academic

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	maxBulkCourses = 200
	maxCopyCourses = 1000
)

type CourseIssue struct {
	CourseID uuid.UUID `json:"courseId"`
	Name     string    `json:"name"`
	Message  string    `json:"message"`
}

type BulkCourseResult struct {
	ChangedCount int           `json:"changedCount"`
	SkippedCount int           `json:"skippedCount"`
	Errors       []CourseIssue `json:"errors"`
}

// businessMessage separates a rule the administrator can fix from an
// infrastructure failure, which must abort the whole batch.
func businessMessage(err error) (string, bool) {
	var business *Error
	if errors.As(err, &business) {
		return business.Message, true
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "Không tìm thấy dữ liệu liên quan", true
	}
	return "", false
}

// BulkCourseStatus opens or closes many courses with the same rules as the
// single transition. Each course runs in a savepoint so that one course which
// is not ready does not hold back the others. Courses not in the starting
// state are skipped, which makes repeating a request safe.
func (s *Service) BulkCourseStatus(ctx context.Context, t tenancy.Tenant, p identity.Principal, action string, courseIDs []uuid.UUID) (BulkCourseResult, error) {
	out := BulkCourseResult{Errors: []CourseIssue{}}
	from := map[string]string{"open": "DRAFT", "close": "OPEN"}[action]
	if from == "" {
		return out, invalid("Chỉ hỗ trợ mở hoặc đóng hàng loạt")
	}
	ids, seen := []uuid.UUID{}, map[uuid.UUID]bool{}
	for _, id := range courseIDs {
		if id != uuid.Nil && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return out, invalid("Chọn ít nhất một môn học")
	}
	if len(ids) > maxBulkCourses {
		return out, invalid("Tối đa " + strconv.Itoa(maxBulkCourses) + " môn học mỗi lần")
	}
	err := s.within(ctx, t, p, true, []string{"course_offerings.lifecycle"}, func(tx *gorm.DB, actor identity.Principal) error {
		if actor.User.Role != "ADMIN" {
			return identity.ErrForbidden
		}
		var rows []Course
		if err := tx.Where("id IN ?", ids).Order("created_at,id").Find(&rows).Error; err != nil {
			return err
		}
		if len(rows) != len(ids) {
			return invalid("Có môn học không còn tồn tại; hãy tải lại danh sách")
		}
		views, err := courseViewsTx(tx, rows)
		if err != nil {
			return err
		}
		for i, row := range rows {
			if row.Status != from {
				out.SkippedCount++
				continue
			}
			savepoint := "course_bulk_" + strconv.Itoa(i)
			if err := tx.SavePoint(savepoint).Error; err != nil {
				return err
			}
			at := nowUTC()
			err := s.transitionCourseTx(tx, actor, &row, action, "", at)
			if err == nil {
				row.Revision++
				row.UpdatedAt = at
				err = tx.Save(&row).Error
			}
			if err != nil {
				message, ok := businessMessage(err)
				if !ok {
					return err
				}
				if err := tx.RollbackTo(savepoint).Error; err != nil {
					return err
				}
				out.Errors = append(out.Errors, CourseIssue{row.ID, views[i].DisplayName, message})
				continue
			}
			out.ChangedCount++
		}
		return nil
	})
	return out, err
}

type CopyCoursesInput struct {
	SourceTermID uuid.UUID  `json:"sourceTermId"`
	TargetTermID uuid.UUID  `json:"targetTermId"`
	ClassID      *uuid.UUID `json:"classId,omitempty"`
	CopyTeachers bool       `json:"copyTeachers"`
}

type CopyCoursesResult struct {
	SourceCount  int           `json:"sourceCount"`
	CreatedCount int           `json:"createdCount"`
	SkippedCount int           `json:"skippedCount"`
	Errors       []CourseIssue `json:"errors"`
	Warnings     []CourseIssue `json:"warnings"`
}

// CopyCourses creates drafts in the target term from the courses of another
// term of the same academic year (classes belong to one year). Cancelled
// drafts are ignored and courses already present in the target are skipped.
// Content, work and grades are never copied; manual enrolments are not either.
func (s *Service) CopyCourses(ctx context.Context, t tenancy.Tenant, p identity.Principal, in CopyCoursesInput, setup func(*gorm.DB, identity.Principal, CourseView, Course) error) (CopyCoursesResult, error) {
	out := CopyCoursesResult{Errors: []CourseIssue{}, Warnings: []CourseIssue{}}
	if in.SourceTermID == uuid.Nil || in.TargetTermID == uuid.Nil || in.SourceTermID == in.TargetTermID {
		return out, invalid("Chọn học kỳ nguồn và học kỳ đích khác nhau")
	}
	permissions := []string{"course_offerings.create"}
	if in.CopyTeachers {
		permissions = append(permissions, "course_offerings.assign")
	}
	err := s.within(ctx, t, p, true, permissions, func(tx *gorm.DB, actor identity.Principal) error {
		if actor.User.Role != "ADMIN" {
			return identity.ErrForbidden
		}
		var terms []Term
		if err := tx.Where("id IN ? AND deleted_at IS NULL", []uuid.UUID{in.SourceTermID, in.TargetTermID}).Find(&terms).Error; err != nil {
			return err
		}
		if len(terms) != 2 {
			return invalid("Học kỳ không tồn tại")
		}
		source, target := terms[0], terms[1]
		if source.ID != in.SourceTermID {
			source, target = target, source
		}
		if source.AcademicYearID != target.AcademicYearID {
			return invalid("Chỉ sao chép giữa hai học kỳ trong cùng năm học")
		}
		if target.Status != "ACTIVE" && target.Status != "UPCOMING" {
			return conflict("Không tạo môn học trong học kỳ đã kết thúc hoặc khóa")
		}
		q := tx.Model(&Course{}).Where("term_id=?", source.ID).Where("NOT EXISTS(" + cancelledCourseSQL + ")")
		if in.ClassID != nil {
			q = q.Where("primary_class_id=?", *in.ClassID)
		}
		var rows []Course
		if err := q.Order("primary_class_id,subject_id,section_key").Limit(maxCopyCourses + 1).Find(&rows).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			return invalid("Học kỳ nguồn chưa có môn học để sao chép")
		}
		if len(rows) > maxCopyCourses {
			return invalid("Quá " + strconv.Itoa(maxCopyCourses) + " môn học; hãy sao chép theo từng lớp")
		}
		out.SourceCount = len(rows)
		views, err := courseViewsTx(tx, rows)
		if err != nil {
			return err
		}
		teacherIDs := []uuid.UUID{}
		for _, v := range views {
			for _, a := range v.ActiveTeachers {
				teacherIDs = append(teacherIDs, a.TeacherID)
			}
		}
		activeTeacher := map[uuid.UUID]bool{}
		if in.CopyTeachers && len(teacherIDs) > 0 {
			users, err := identity.DirectoryTx(tx, identity.DirectoryQuery{IDs: teacherIDs, Role: "TEACHER", Active: true})
			if err != nil {
				return err
			}
			for _, u := range users {
				activeTeacher[u.ID] = true
			}
		}
		for i, row := range rows {
			var existing int64
			if err := tx.Model(&Course{}).Where("term_id=? AND primary_class_id=? AND subject_id=? AND section_key=?", target.ID, row.PrimaryClassID, row.SubjectID, row.SectionKey).Count(&existing).Error; err != nil {
				return err
			}
			if existing > 0 {
				out.SkippedCount++
				continue
			}
			name := views[i].DisplayName
			next := CourseInput{TermID: target.ID, PrimaryClassID: row.PrimaryClassID, SubjectID: row.SubjectID, SectionKey: row.SectionKey, EnrollmentMode: row.EnrollmentMode}
			if row.DisplayNameOverride != nil {
				// A custom title naming the old term follows the new one.
				title := strings.ReplaceAll(*row.DisplayNameOverride, source.Name, target.Name)
				next.DisplayNameOverride = &title
			}
			missingTeacher := false
			if in.CopyTeachers {
				if len(views[i].ActiveTeachers) > 1 || (len(views[i].ActiveTeachers) == 1 && views[i].ActiveTeachers[0].Role != "PRIMARY_TEACHER") {
					out.Errors = append(out.Errors, CourseIssue{row.ID, name, "Phân công cũ cần rà soát. Hãy chọn một giáo viên phụ trách trước khi sao chép"})
					continue
				}
				for _, a := range views[i].ActiveTeachers {
					if !activeTeacher[a.TeacherID] {
						missingTeacher = true
						continue
					}
					next.Teachers = append(next.Teachers, CourseTeacherInput{TeacherID: a.TeacherID, Role: a.Role})
				}
			}
			savepoint := "course_copy_" + strconv.Itoa(i)
			if err := tx.SavePoint(savepoint).Error; err != nil {
				return err
			}
			var rowSetup func(*gorm.DB, identity.Principal, CourseView) error
			if setup != nil {
				from := row
				rowSetup = func(tx *gorm.DB, actor identity.Principal, view CourseView) error {
					return setup(tx, actor, view, from)
				}
			}
			if _, err := s.createCourseTx(tx, actor, next, rowSetup); err != nil {
				message, ok := businessMessage(err)
				if !ok {
					return err
				}
				if err := tx.RollbackTo(savepoint).Error; err != nil {
					return err
				}
				out.Errors = append(out.Errors, CourseIssue{row.ID, name, message})
				continue
			}
			out.CreatedCount++
			if missingTeacher {
				out.Warnings = append(out.Warnings, CourseIssue{row.ID, name, "Giáo viên không còn hoạt động nên không được phân công"})
			}
		}
		return nil
	})
	return out, err
}
