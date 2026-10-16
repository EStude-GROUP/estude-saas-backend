package academic

import (
	"context"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Course struct {
	Record
	AcademicYearID      uuid.UUID  `json:"academicYearId"`
	TermID              uuid.UUID  `json:"termId"`
	PrimaryClassID      uuid.UUID  `json:"primaryClassId"`
	SubjectID           uuid.UUID  `json:"subjectId"`
	SectionKey          string     `json:"sectionKey"`
	DisplayNameOverride *string    `json:"displayNameOverride"`
	EnrollmentMode      string     `json:"enrollmentMode"`
	Status              string     `json:"status"`
	Revision            int64      `json:"revision"`
	CreatedByID         uuid.UUID  `json:"createdById"`
	OpenedAt            *time.Time `json:"openedAt"`
	ClosedAt            *time.Time `json:"closedAt"`
	ArchivedAt          *time.Time `json:"archivedAt"`
}

func (Course) TableName() string { return "course_offerings" }

type CourseTeacher struct {
	Record
	CourseOfferingID uuid.UUID  `json:"courseOfferingId"`
	TeacherID        uuid.UUID  `json:"teacherId"`
	Role             string     `json:"role"`
	EffectiveFrom    time.Time  `json:"effectiveFrom"`
	EffectiveTo      *time.Time `json:"effectiveTo"`
	AssignedByID     uuid.UUID  `json:"assignedById"`
	EndedByID        *uuid.UUID `json:"endedById"`
}

func (CourseTeacher) TableName() string { return "course_teacher_assignments" }

type CourseEnrollment struct {
	ID                      uuid.UUID  `json:"id"`
	CourseOfferingID        uuid.UUID  `json:"courseOfferingId"`
	StudentID               uuid.UUID  `json:"studentId"`
	Status                  string     `json:"status"`
	EnrolledAt              time.Time  `json:"enrolledAt"`
	WithdrawnAt             *time.Time `json:"withdrawnAt"`
	EnrollmentSource        string     `json:"enrollmentSource"`
	SourceClassEnrollmentID *uuid.UUID `json:"sourceClassEnrollmentId"`
	AssignedByID            *uuid.UUID `json:"assignedById"`
	WithdrawnByID           *uuid.UUID `json:"withdrawnById"`
}

func (CourseEnrollment) TableName() string { return "course_enrollments" }

type CourseView struct {
	Course
	AcademicYear       Year            `json:"academicYear" gorm:"-"`
	Term               Term            `json:"term" gorm:"-"`
	SchoolClass        Class           `json:"schoolClass" gorm:"-"`
	Subject            Subject         `json:"subject" gorm:"-"`
	DisplayName        string          `json:"displayName" gorm:"-"`
	ReadyForOpen       bool            `json:"readyForOpen" gorm:"-"`
	ActiveTeachers     []CourseTeacher `json:"activeTeachers" gorm:"-"`
	ActiveStudentCount int64           `json:"activeStudentCount" gorm:"-"`
}

func courseViewTx(tx *gorm.DB, row Course) (CourseView, error) {
	out := CourseView{Course: row, ActiveTeachers: []CourseTeacher{}}
	for _, item := range []struct {
		id     uuid.UUID
		target any
	}{{row.AcademicYearID, &out.AcademicYear}, {row.TermID, &out.Term}, {row.PrimaryClassID, &out.SchoolClass}, {row.SubjectID, &out.Subject}} {
		if e := tx.Where("id=?", item.id).Take(item.target).Error; e != nil {
			return out, e
		}
	}
	out.DisplayName = out.Subject.VietnameseName + " - " + out.SchoolClass.Name + " - " + out.Term.Name
	if row.DisplayNameOverride != nil {
		out.DisplayName = *row.DisplayNameOverride
	}
	if e := tx.Where("course_offering_id=? AND effective_to IS NULL", row.ID).Find(&out.ActiveTeachers).Error; e != nil {
		return out, e
	}
	e := tx.Model(&CourseEnrollment{}).Where("course_offering_id=? AND status='ACTIVE'", row.ID).Count(&out.ActiveStudentCount).Error
	return out, e
}
func viewerTx(tx *gorm.DB, p identity.Principal, id uuid.UUID) error {
	if p.User.Role == "ADMIN" {
		return nil
	}
	var n int64
	if p.User.Role == "TEACHER" {
		if e := tx.Model(&CourseTeacher{}).Where("course_offering_id=? AND teacher_id=? AND effective_to IS NULL", id, p.User.ID).Count(&n).Error; e != nil {
			return e
		}
	} else if p.User.Role == "STUDENT" {
		if e := tx.Model(&CourseEnrollment{}).Where("course_offering_id=? AND student_id=? AND status='ACTIVE' AND EXISTS(SELECT 1 FROM course_offerings c WHERE c.id=course_offering_id AND c.status='OPEN')", id, p.User.ID).Count(&n).Error; e != nil {
			return e
		}
	}
	if n == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}
func (s *Service) Courses(ctx context.Context, t tenancy.Tenant, p identity.Principal, mode string, id uuid.UUID) (any, error) {
	var out any
	e := s.within(ctx, t, p, false, []string{"course_offerings.read"}, func(tx *gorm.DB, actor identity.Principal) error {
		if mode == "readiness" {
			out = map[string]bool{"dbPrepared": false, "cutoverReady": false}
			return nil
		}
		if mode == "get" || mode == "members" {
			var row Course
			if e := tx.Where("id=?", id).Take(&row).Error; e != nil {
				return e
			}
			if mode == "members" && actor.User.Role != "ADMIN" && actor.User.Role != "TEACHER" {
				return identity.ErrForbidden
			}
			if e := viewerTx(tx, actor, id); e != nil {
				return e
			}
			if mode == "get" {
				v, e := courseViewTx(tx, row)
				out = v
				return e
			}
			teachers := []CourseTeacher{}
			enrollments := []CourseEnrollment{}
			if e := tx.Where("course_offering_id=?", id).Order("effective_from DESC,id").Find(&teachers).Error; e != nil {
				return e
			}
			if e := tx.Where("course_offering_id=?", id).Order("enrolled_at DESC,id").Find(&enrollments).Error; e != nil {
				return e
			}
			teacherViews := []map[string]any{}
			studentViews := []map[string]any{}
			for _, a := range teachers {
				users, e := identity.DirectoryTx(tx, identity.DirectoryQuery{IDs: []uuid.UUID{a.TeacherID}})
				if e != nil {
					return e
				}
				var user any
				if len(users) > 0 {
					user = summary(users[0])
				}
				teacherViews = append(teacherViews, map[string]any{"id": a.ID, "courseOfferingId": id, "teacherId": a.TeacherID, "role": a.Role, "effectiveFrom": a.EffectiveFrom, "effectiveTo": a.EffectiveTo, "assignedById": a.AssignedByID, "endedById": a.EndedByID, "createdAt": a.CreatedAt, "user": user})
			}
			for _, a := range enrollments {
				users, e := identity.DirectoryTx(tx, identity.DirectoryQuery{IDs: []uuid.UUID{a.StudentID}})
				if e != nil {
					return e
				}
				var user any
				if len(users) > 0 {
					user = summary(users[0])
				}
				studentViews = append(studentViews, map[string]any{"id": a.ID, "courseOfferingId": id, "studentId": a.StudentID, "status": a.Status, "enrolledAt": a.EnrolledAt, "withdrawnAt": a.WithdrawnAt, "enrollmentSource": a.EnrollmentSource, "sourceClassEnrollmentId": a.SourceClassEnrollmentID, "assignedById": a.AssignedByID, "withdrawnById": a.WithdrawnByID, "user": user})
			}
			out = map[string]any{"teachers": teacherViews, "enrollments": studentViews}
			return nil
		}
		q := tx.Model(&Course{})
		if mode == "history" {
			if actor.User.Role != "STUDENT" {
				return identity.ErrForbidden
			}
			q = q.Where(`status IN('OPEN','CLOSED','ARCHIVED') AND EXISTS(SELECT 1 FROM course_enrollments e WHERE e.course_offering_id=course_offerings.id AND e.student_id=?) AND (status<>'OPEN' OR NOT EXISTS(SELECT 1 FROM course_enrollments e WHERE e.course_offering_id=course_offerings.id AND e.student_id=? AND e.status='ACTIVE'))`, actor.User.ID, actor.User.ID)
		} else {
			switch actor.User.Role {
			case "ADMIN":
			case "TEACHER":
				q = q.Where(`status<>'ARCHIVED' AND EXISTS(SELECT 1 FROM course_teacher_assignments a WHERE a.course_offering_id=course_offerings.id AND a.teacher_id=? AND a.effective_to IS NULL)`, actor.User.ID)
			case "STUDENT":
				q = q.Where(`status='OPEN' AND EXISTS(SELECT 1 FROM course_enrollments e WHERE e.course_offering_id=course_offerings.id AND e.student_id=? AND e.status='ACTIVE')`, actor.User.ID)
			default:
				return identity.ErrForbidden
			}
		}
		var rows []Course
		if e := q.Order("created_at DESC,id").Limit(200).Find(&rows).Error; e != nil {
			return e
		}
		views := []CourseView{}
		for _, row := range rows {
			v, e := courseViewTx(tx, row)
			if e != nil {
				return e
			}
			views = append(views, v)
		}
		out = views
		return nil
	})
	return out, e
}
func (s *Service) PausedCourseWrite(ctx context.Context, t tenancy.Tenant, p identity.Principal, permission string) error {
	return s.within(ctx, t, p, true, []string{permission}, func(_ *gorm.DB, actor identity.Principal) error {
		if actor.User.Role != "ADMIN" {
			return identity.ErrForbidden
		}
		return conflict("Course chưa được chuẩn bị trên DB; không cho phép ghi")
	})
}
