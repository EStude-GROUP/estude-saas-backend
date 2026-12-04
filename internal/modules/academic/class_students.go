package academic

import (
	"context"
	"strconv"
	"strings"

	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type ClassStudentsResult struct {
	AddedCount          int `json:"addedCount"`
	AlreadyInClassCount int `json:"alreadyInClassCount"`
}

const maxClassStudentsPerRequest = 500

// AssignClassStudents enrols many students in one transaction. It is all or
// nothing: if any student cannot join, nobody is added and the message names
// the blocked students, so the roster is never left half updated.
func (s *Service) AssignClassStudents(ctx context.Context, t tenancy.Tenant, p identity.Principal, classID uuid.UUID, studentIDs []uuid.UUID) (ClassStudentsResult, error) {
	out := ClassStudentsResult{}
	ids, seen := []uuid.UUID{}, map[uuid.UUID]bool{}
	for _, id := range studentIDs {
		if id != uuid.Nil && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return out, invalid("Chọn ít nhất một học sinh")
	}
	if len(ids) > maxClassStudentsPerRequest {
		return out, invalid("Tối đa " + strconv.Itoa(maxClassStudentsPerRequest) + " học sinh mỗi lần")
	}
	err := s.within(ctx, t, p, true, []string{"classes.assign"}, func(tx *gorm.DB, actor identity.Principal) error {
		if actor.User.Role != "ADMIN" {
			return identity.ErrForbidden
		}
		class, err := requireClass(tx, classID)
		if err != nil {
			return err
		}
		if !class.IsActive {
			return conflict("Lớp không hoạt động")
		}
		users, err := identity.DirectoryTx(tx, identity.DirectoryQuery{IDs: ids, Role: "STUDENT", Active: true})
		if err != nil {
			return err
		}
		valid := map[uuid.UUID]identity.User{}
		for _, u := range users {
			valid[u.ID] = u
		}
		var current []Enrollment
		if err = tx.Where("academic_year_id=? AND student_id IN ? AND left_at IS NULL", class.AcademicYearID, ids).Find(&current).Error; err != nil {
			return err
		}
		enrolled, otherClassIDs := map[uuid.UUID]Enrollment{}, []uuid.UUID{}
		for _, row := range current {
			enrolled[row.StudentID] = row
			if row.ClassID != classID {
				otherClassIDs = append(otherClassIDs, row.ClassID)
			}
		}
		var others []Class
		if len(otherClassIDs) > 0 {
			if err = tx.Where("id IN ?", otherClassIDs).Find(&others).Error; err != nil {
				return err
			}
		}
		otherName := map[uuid.UUID]string{}
		for _, c := range others {
			otherName[c.ID] = c.Name
		}
		problems, invalidCount := []string{}, 0
		for _, id := range ids {
			user, ok := valid[id]
			if !ok {
				invalidCount++
				continue
			}
			if row, ok := enrolled[id]; ok && row.ClassID != classID {
				problems = append(problems, user.FullName+" ("+user.AccountName+") đã thuộc lớp "+otherName[row.ClassID])
			}
		}
		if invalidCount > 0 {
			problems = append(problems, strconv.Itoa(invalidCount)+" tài khoản không còn là học sinh đang hoạt động")
		}
		if len(problems) > 0 {
			shown := problems
			if len(shown) > 10 {
				shown = append(shown[:10:10], "và "+strconv.Itoa(len(problems)-10)+" học sinh khác")
			}
			return conflict("Chưa thêm học sinh nào. Không thể thêm: " + strings.Join(shown, "; "))
		}
		at := nowUTC()
		for _, id := range ids {
			if _, ok := enrolled[id]; ok {
				out.AlreadyInClassCount++
				continue
			}
			row := Enrollment{Record: nowRecord(), ClassID: classID, AcademicYearID: class.AcademicYearID, StudentID: id, JoinedAt: at, IsActive: true}
			if err = tx.Create(&row).Error; err != nil {
				return err
			}
			if err = syncCourseRosterTx(tx, actor, row); err != nil {
				return err
			}
			if err = auditEvent(tx, actor, row.ID, "class.enrollment.changed", EnrollmentChanged, EnrollmentChangedPayload{AggregateID: row.ID, ClassID: row.ClassID, AcademicYearID: row.AcademicYearID, StudentID: row.StudentID, Revision: 1, JoinedAt: row.JoinedAt}); err != nil {
				return err
			}
			out.AddedCount++
		}
		return nil
	})
	return out, err
}
