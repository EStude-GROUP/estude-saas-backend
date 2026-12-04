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
	Cancelled          bool            `json:"cancelled" gorm:"-"`
}

func courseViewTx(tx *gorm.DB, row Course) (CourseView, error) {
	views, err := courseViewsTx(tx, []Course{row})
	if err != nil {
		return CourseView{}, err
	}
	return views[0], nil
}

// courseViewsTx hydrates many courses with a fixed number of queries; list
// pages must not issue one round trip per row.
func courseViewsTx(tx *gorm.DB, rows []Course) ([]CourseView, error) {
	out := make([]CourseView, 0, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	ids, yearIDs, termIDs, classIDs, subjectIDs := []uuid.UUID{}, []uuid.UUID{}, []uuid.UUID{}, []uuid.UUID{}, []uuid.UUID{}
	for _, row := range rows {
		ids, yearIDs, termIDs = append(ids, row.ID), append(yearIDs, row.AcademicYearID), append(termIDs, row.TermID)
		classIDs, subjectIDs = append(classIDs, row.PrimaryClassID), append(subjectIDs, row.SubjectID)
	}
	var years []Year
	var terms []Term
	var classes []Class
	var subjects []Subject
	var teachers []CourseTeacher
	var counts []struct {
		CourseOfferingID uuid.UUID
		Total            int64
	}
	var cancelled []uuid.UUID
	for _, load := range []func() error{
		func() error { return tx.Where("id IN ?", yearIDs).Find(&years).Error },
		func() error { return tx.Where("id IN ?", termIDs).Find(&terms).Error },
		func() error { return tx.Where("id IN ?", classIDs).Find(&classes).Error },
		func() error { return tx.Where("id IN ?", subjectIDs).Find(&subjects).Error },
		func() error {
			return tx.Where("course_offering_id IN ? AND effective_to IS NULL", ids).Order("effective_from,id").Find(&teachers).Error
		},
		func() error {
			return tx.Model(&CourseEnrollment{}).Select("course_offering_id,count(*) AS total").Where("course_offering_id IN ? AND status='ACTIVE'", ids).Group("course_offering_id").Scan(&counts).Error
		},
		func() error {
			return tx.Table("course_offering_audits").Distinct("course_offering_id").Where("course_offering_id IN ? AND action='DRAFT_CANCELLED'", ids).Pluck("course_offering_id", &cancelled).Error
		},
	} {
		if err := load(); err != nil {
			return nil, err
		}
	}
	yearByID, termByID, classByID, subjectByID := map[uuid.UUID]Year{}, map[uuid.UUID]Term{}, map[uuid.UUID]Class{}, map[uuid.UUID]Subject{}
	for _, v := range years {
		yearByID[v.ID] = v
	}
	for _, v := range terms {
		termByID[v.ID] = v
	}
	for _, v := range classes {
		classByID[v.ID] = v
	}
	for _, v := range subjects {
		subjectByID[v.ID] = v
	}
	teachersByCourse, countByCourse := map[uuid.UUID][]CourseTeacher{}, map[uuid.UUID]int64{}
	for _, v := range teachers {
		teachersByCourse[v.CourseOfferingID] = append(teachersByCourse[v.CourseOfferingID], v)
	}
	for _, v := range counts {
		countByCourse[v.CourseOfferingID] = v.Total
	}
	cancelledCourse := map[uuid.UUID]bool{}
	for _, id := range cancelled {
		cancelledCourse[id] = true
	}
	for _, row := range rows {
		year, okYear := yearByID[row.AcademicYearID]
		term, okTerm := termByID[row.TermID]
		class, okClass := classByID[row.PrimaryClassID]
		subject, okSubject := subjectByID[row.SubjectID]
		if !okYear || !okTerm || !okClass || !okSubject {
			return nil, gorm.ErrRecordNotFound
		}
		v := CourseView{Course: row, AcademicYear: year, Term: term, SchoolClass: class, Subject: subject, ReadyForOpen: true, ActiveTeachers: teachersByCourse[row.ID], ActiveStudentCount: countByCourse[row.ID], Cancelled: cancelledCourse[row.ID]}
		if v.ActiveTeachers == nil {
			v.ActiveTeachers = []CourseTeacher{}
		}
		name := subject.VietnameseName
		if name == "" {
			name = subject.Name
		}
		v.DisplayName = name + " - " + class.Name + " - " + term.Name
		if row.DisplayNameOverride != nil {
			v.DisplayName = *row.DisplayNameOverride
		}
		out = append(out, v)
	}
	return out, nil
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
			out = map[string]bool{"dbPrepared": true, "cutoverReady": true}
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
		if e := q.Order("created_at DESC,id").Find(&rows).Error; e != nil {
			return e
		}
		views, e := courseViewsTx(tx, rows)
		out = views
		return e
	})
	return out, e
}
