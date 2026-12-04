package academic

import (
	"context"
	"errors"
	"strings"

	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// TransferSubject describes one subject and term handled by a transfer.
type TransferSubject struct {
	SubjectName string `json:"subjectName"`
	TermName    string `json:"termName"`
	Marks       int    `json:"marks"`
	Reason      string `json:"reason,omitempty"`
}

type TransferResult struct {
	DryRun  bool              `json:"dryRun"`
	Carried []TransferSubject `json:"carried"`
	Skipped []TransferSubject `json:"skipped"`
}

// TransferMarks is supplied by the gradebook owner. It runs in the transfer
// transaction and may refuse the whole transfer.
type TransferMarks func(tx *gorm.DB, actor identity.Principal, from, to Class, joined Enrollment, result *TransferResult) error

type ClassTransferInput struct {
	TargetClassID uuid.UUID `json:"targetClassId"`
	Reason        string    `json:"reason"`
	// DryRun performs every check and reports the outcome, then rolls back.
	DryRun bool `json:"dryRun"`
}

var errTransferDryRun = errors.New("transfer dry run")

// TransferClassStudent moves a student to another class of the same academic
// year in one transaction, so the student is never left without a class. The
// old interval is closed (not rewritten) and course rosters follow. Work and
// old records stay as history; carry copies published marks to the new class.
func (s *Service) TransferClassStudent(ctx context.Context, t tenancy.Tenant, p identity.Principal, fromID, studentID uuid.UUID, in ClassTransferInput, carry TransferMarks) (TransferResult, error) {
	result := TransferResult{DryRun: in.DryRun, Carried: []TransferSubject{}, Skipped: []TransferSubject{}}
	var out Enrollment
	toID := in.TargetClassID
	reason := strings.TrimSpace(in.Reason)
	if len([]rune(reason)) > 500 {
		return result, invalid("Lý do tối đa 500 ký tự")
	}
	if toID == uuid.Nil || toID == fromID {
		return result, invalid("Chọn lớp chuyển đến khác lớp hiện tại")
	}
	permissions := []string{"classes.assign"}
	if carry != nil {
		permissions = append(permissions, "academic.update")
	}
	err := s.within(ctx, t, p, true, permissions, func(tx *gorm.DB, actor identity.Principal) error {
		if actor.User.Role != "ADMIN" {
			return identity.ErrForbidden
		}
		from, err := requireClass(tx, fromID)
		if err != nil {
			return err
		}
		to, err := requireClass(tx, toID)
		if err != nil {
			return err
		}
		if to.AcademicYearID != from.AcademicYearID {
			return invalid("Chỉ chuyển giữa các lớp trong cùng năm học")
		}
		if !to.IsActive {
			return conflict("Lớp chuyển đến không hoạt động")
		}
		year, err := requireYear(tx, from.AcademicYearID)
		if err != nil {
			return err
		}
		if year.Status == "COMPLETED" {
			return conflict("Năm học đã kết thúc")
		}
		if _, err = requireUser(tx, studentID, "STUDENT", true); err != nil {
			return err
		}
		var old Enrollment
		if err = tx.Where("class_id=? AND student_id=? AND left_at IS NULL", from.ID, studentID).Take(&old).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return conflict("Học sinh không còn trong lớp này; hãy tải lại danh sách")
			}
			return err
		}
		at := nowUTC()
		old.IsActive, old.LeftAt, old.UpdatedAt = false, &at, at
		if err = tx.Save(&old).Error; err != nil {
			return err
		}
		out = Enrollment{Record: nowRecord(), ClassID: to.ID, AcademicYearID: to.AcademicYearID, StudentID: studentID, JoinedAt: at, IsActive: true}
		if err = tx.Create(&out).Error; err != nil {
			return err
		}
		for _, row := range []Enrollment{old, out} {
			if err = syncCourseRosterTx(tx, actor, row); err != nil {
				return err
			}
			revision := 1
			if row.LeftAt != nil {
				revision = 2
			}
			if err = auditEvent(tx, actor, row.ID, "class.enrollment.transferred", EnrollmentChanged, EnrollmentChangedPayload{AggregateID: row.ID, ClassID: row.ClassID, AcademicYearID: row.AcademicYearID, StudentID: row.StudentID, Revision: revision, JoinedAt: row.JoinedAt, LeftAt: row.LeftAt}); err != nil {
				return err
			}
		}
		if err = tx.Exec(`INSERT INTO class_student_transfers(id,student_id,from_enrollment_id,to_enrollment_id,reason,actor_id) VALUES(?,?,?,?,?,?)`, uuid.New(), studentID, old.ID, out.ID, reason, actor.User.ID).Error; err != nil {
			return err
		}
		if carry != nil {
			if err = carry(tx, actor, from, to, out, &result); err != nil {
				return err
			}
		}
		if in.DryRun {
			return errTransferDryRun
		}
		return nil
	})
	if errors.Is(err, errTransferDryRun) {
		err = nil
	}
	return result, err
}
