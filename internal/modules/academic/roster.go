package academic

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type UserSummary struct {
	ID          uuid.UUID `json:"id"`
	FullName    string    `json:"fullName"`
	AccountName string    `json:"accountName"`
	Keyword     string    `json:"keyword"`
	Role        string    `json:"role"`
	Status      string    `json:"status"`
	AvatarURL   *string   `json:"avatarUrl"`
}

func summary(u identity.User) UserSummary {
	return UserSummary{u.ID, u.FullName, u.AccountName, u.Keyword, u.Role, u.Status, u.AvatarURL}
}

type Member struct {
	UserSummary
	AssignmentID *uuid.UUID `json:"assignmentId,omitempty"`
	EnrollmentID *uuid.UUID `json:"enrollmentId,omitempty"`
	AssignedAt   *time.Time `json:"assignedAt,omitempty"`
	JoinedAt     *time.Time `json:"joinedAt,omitempty"`
}
type Roster struct {
	ClassID  uuid.UUID `json:"classId"`
	Teachers []Member  `json:"teachers"`
	Students []Member  `json:"students"`
}

func rosterTx(tx *gorm.DB, classID uuid.UUID, at time.Time) (Roster, error) {
	out := Roster{ClassID: classID, Teachers: []Member{}, Students: []Member{}}
	var teachers []Homeroom
	var students []Enrollment
	if e := tx.Where("class_id=? AND assigned_at<=? AND (ended_at IS NULL OR ended_at>?)", classID, at, at).Order("assigned_at,id").Find(&teachers).Error; e != nil {
		return out, e
	}
	if e := tx.Where("class_id=? AND joined_at<=? AND (left_at IS NULL OR left_at>?)", classID, at, at).Order("joined_at,id").Find(&students).Error; e != nil {
		return out, e
	}
	ids := []uuid.UUID{}
	for _, r := range teachers {
		ids = append(ids, r.TeacherID)
	}
	for _, r := range students {
		ids = append(ids, r.StudentID)
	}
	users, e := identity.DirectoryTx(tx, identity.DirectoryQuery{IDs: ids})
	if e != nil {
		return out, e
	}
	by := map[uuid.UUID]identity.User{}
	for _, u := range users {
		by[u.ID] = u
	}
	for _, r := range teachers {
		if u, ok := by[r.TeacherID]; ok && u.Role == "TEACHER" {
			id, a := r.ID, r.AssignedAt
			out.Teachers = append(out.Teachers, Member{UserSummary: summary(u), AssignmentID: &id, AssignedAt: &a})
		}
	}
	for _, r := range students {
		if u, ok := by[r.StudentID]; ok && u.Role == "STUDENT" {
			id, a := r.ID, r.JoinedAt
			out.Students = append(out.Students, Member{UserSummary: summary(u), EnrollmentID: &id, JoinedAt: &a})
		}
	}
	return out, nil
}
func (s *Service) Roster(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, teacher bool) (Roster, error) {
	var out Roster
	perm := "classes.read"
	if teacher {
		perm = "teaching.read"
	}
	e := s.within(ctx, t, p, false, []string{perm}, func(tx *gorm.DB, actor identity.Principal) error {
		class, e := requireClass(tx, id)
		if e != nil {
			return e
		}
		if teacher {
			if actor.User.Role != "TEACHER" || !class.IsActive {
				return gorm.ErrRecordNotFound
			}
			if e = RequireTeacherTx(tx, actor.User.ID, id, uuid.Nil, nowUTC()); e != nil {
				return e
			}
			classes, e := teacherClassesTx(tx, actor.User.ID)
			if e != nil {
				return e
			}
			found := false
			for _, v := range classes {
				found = found || v.ID == id
			}
			if !found {
				return gorm.ErrRecordNotFound
			}
		}
		out, e = rosterTx(tx, id, nowUTC())
		if e == nil && teacher {
			courseID := tenancy.CourseID(ctx)
			var broad int64
			if e = tx.Raw(`SELECT (SELECT count(*) FROM class_teacher_assignments WHERE class_id=? AND teacher_id=? AND ended_at IS NULL)+(SELECT count(*) FROM subject_teacher_assignments WHERE class_id=? AND teacher_id=? AND effective_to IS NULL)`, id, actor.User.ID, id, actor.User.ID).Scan(&broad).Error; e != nil {
				return e
			}
			if courseID != uuid.Nil || broad == 0 {
				q := tx.Model(&CourseEnrollment{}).Joins("JOIN course_offerings c ON c.id=course_enrollments.course_offering_id").Where("c.primary_class_id=? AND course_enrollments.status='ACTIVE'", id)
				if courseID != uuid.Nil {
					if e = CourseSourceTx(tx, actor, &courseID, "READ"); e != nil {
						return e
					}
					q = q.Where("course_offering_id=?", courseID)
				} else {
					q = q.Where("EXISTS(SELECT 1 FROM course_teacher_assignments a WHERE a.course_offering_id=c.id AND a.teacher_id=? AND a.effective_to IS NULL)", actor.User.ID)
				}
				var ids []uuid.UUID
				if e = q.Pluck("student_id", &ids).Error; e != nil {
					return e
				}
				allowed := map[uuid.UUID]bool{}
				for _, student := range ids {
					allowed[student] = true
				}
				students := []Member{}
				for _, m := range out.Students {
					if allowed[m.ID] {
						students = append(students, m)
					}
				}
				out.Students = students
			}
		}
		return e
	})
	return out, e
}

type AvailablePage struct {
	Items   []Member `json:"items"`
	Total   int      `json:"total"`
	Offset  int      `json:"offset"`
	Limit   int      `json:"limit"`
	HasMore bool     `json:"hasMore"`
}

func (s *Service) Available(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, f Filter) (AvailablePage, error) {
	out := AvailablePage{Items: []Member{}, Offset: f.Offset, Limit: f.Limit}
	if out.Limit == 0 {
		out.Limit = 20
	}
	e := s.within(ctx, t, p, false, []string{"classes.assign"}, func(tx *gorm.DB, _ identity.Principal) error {
		class, e := requireClass(tx, id)
		if e != nil {
			return e
		}
		var occupied []uuid.UUID
		if e = tx.Model(&Enrollment{}).Where("academic_year_id=? AND left_at IS NULL", class.AcademicYearID).Pluck("student_id", &occupied).Error; e != nil {
			return e
		}
		users, e := identity.DirectoryTx(tx, identity.DirectoryQuery{Role: "STUDENT", Active: true, Search: f.Search, Exclude: occupied})
		if e != nil {
			return e
		}
		out.Total = len(users)
		end := min(len(users), out.Offset+out.Limit)
		for i := out.Offset; i < end; i++ {
			out.Items = append(out.Items, Member{UserSummary: summary(users[i])})
		}
		out.HasMore = end < out.Total
		return nil
	})
	return out, e
}
func (s *Service) ClassMember(ctx context.Context, t tenancy.Tenant, p identity.Principal, classID, userID uuid.UUID, teacher, remove bool) (any, error) {
	var out any
	e := s.within(ctx, t, p, true, []string{"classes.assign"}, func(tx *gorm.DB, actor identity.Principal) error {
		if actor.User.Role != "ADMIN" {
			return identity.ErrForbidden
		}
		class, e := requireClass(tx, classID)
		if e != nil {
			return e
		}
		role := "STUDENT"
		if teacher {
			role = "TEACHER"
		}
		if !remove {
			if !class.IsActive {
				return conflict("Lớp không hoạt động")
			}
			if _, e = requireUser(tx, userID, role, true); e != nil {
				return e
			}
		}
		at := nowUTC()
		if teacher {
			var current Homeroom
			e = tx.Where("class_id=? AND ended_at IS NULL", classID).Take(&current).Error
			if e != nil && !errors.Is(e, gorm.ErrRecordNotFound) {
				return e
			}
			if remove {
				if e != nil || current.TeacherID != userID {
					return gorm.ErrRecordNotFound
				}
				current.IsActive = false
				current.EndedAt = &at
				current.UpdatedAt = at
				if e = tx.Save(&current).Error; e != nil {
					return e
				}
				out = current
			} else {
				if e == nil && current.TeacherID == userID {
					out = current
					return nil
				}
				if e == nil {
					if e = tx.Model(&Homeroom{}).Where("id=?", current.ID).Updates(map[string]any{"ended_at": at, "is_active": false, "updated_at": at}).Error; e != nil {
						return e
					}
				}
				row := Homeroom{Record: nowRecord(), ClassID: classID, TeacherID: userID, AssignedAt: at, IsActive: true}
				if e = tx.Create(&row).Error; e != nil {
					return e
				}
				out = row
			}
		} else {
			var current Enrollment
			e = tx.Where("academic_year_id=? AND student_id=? AND left_at IS NULL", class.AcademicYearID, userID).Take(&current).Error
			if e != nil && !errors.Is(e, gorm.ErrRecordNotFound) {
				return e
			}
			if remove {
				if e != nil || current.ClassID != classID {
					return gorm.ErrRecordNotFound
				}
				current.IsActive = false
				current.LeftAt = &at
				current.UpdatedAt = at
				if e = tx.Save(&current).Error; e != nil {
					return e
				}
				out = current
			} else {
				if e == nil {
					if current.ClassID != classID {
						return conflict("Học sinh đã thuộc lớp khác trong cùng năm học")
					}
					out = current
					return nil
				}
				row := Enrollment{Record: nowRecord(), ClassID: classID, AcademicYearID: class.AcademicYearID, StudentID: userID, JoinedAt: at, IsActive: true}
				if e = tx.Create(&row).Error; e != nil {
					return e
				}
				out = row
			}
		}
		if teacher {
			return audit(tx, actor, classID, "class.member.changed")
		}
		row := out.(Enrollment)
		if e := syncCourseRosterTx(tx, actor, row); e != nil {
			return e
		}
		revision := 1
		if row.LeftAt != nil {
			revision = 2
		}
		return auditEvent(tx, actor, row.ID, "class.enrollment.changed", EnrollmentChanged, EnrollmentChangedPayload{AggregateID: row.ID, ClassID: row.ClassID, AcademicYearID: row.AcademicYearID, StudentID: row.StudentID, Revision: revision, JoinedAt: row.JoinedAt, LeftAt: row.LeftAt})
	})
	return out, e
}

type AssignmentInput struct {
	ClassID   *uuid.UUID `json:"classId"`
	SubjectID *uuid.UUID `json:"subjectId"`
	TeacherID *uuid.UUID `json:"teacherId"`
	IsActive  *bool      `json:"isActive"`
}
type AssignmentView struct {
	Assignment
	CourseOfferingID *uuid.UUID  `json:"courseOfferingId,omitempty" gorm:"-"`
	Term             *Term       `json:"term,omitempty" gorm:"-"`
	CourseStatus     string      `json:"courseStatus,omitempty" gorm:"-"`
	SectionKey       string      `json:"sectionKey,omitempty" gorm:"-"`
	DisplayName      string      `json:"displayName,omitempty" gorm:"-"`
	Teacher          UserSummary `json:"teacher" gorm:"-"`
	Subject          Subject     `json:"subject" gorm:"-"`
	SchoolClass      Class       `json:"schoolClass" gorm:"-"`
}

func assignmentViewTx(tx *gorm.DB, row Assignment) (AssignmentView, error) {
	out := AssignmentView{Assignment: row}
	u, e := requireUser(tx, row.TeacherID, "TEACHER", false)
	if e != nil {
		return out, e
	}
	out.Teacher = summary(u)
	out.Subject, e = requireSubject(tx, row.SubjectID)
	if e != nil {
		return out, e
	}
	out.SchoolClass, e = requireClass(tx, row.ClassID)
	return out, e
}
func (s *Service) Assignments(ctx context.Context, t tenancy.Tenant, p identity.Principal, f Filter) ([]AssignmentView, error) {
	out := []AssignmentView{}
	e := s.within(ctx, t, p, false, []string{"assignments.read"}, func(tx *gorm.DB, _ identity.Principal) error {
		q := tx.Where("effective_to IS NULL")
		if f.ClassID != nil {
			q = q.Where("class_id=?", *f.ClassID)
		}
		if f.SubjectID != nil {
			q = q.Where("subject_id=?", *f.SubjectID)
		}
		if f.TeacherID != nil {
			q = q.Where("teacher_id=?", *f.TeacherID)
		}
		var rows []Assignment
		if e := q.Order("created_at DESC,id").Find(&rows).Error; e != nil {
			return e
		}
		for _, row := range rows {
			v, e := assignmentViewTx(tx, row)
			if errors.Is(e, gorm.ErrRecordNotFound) {
				continue
			}
			if e != nil {
				return e
			}
			v.Keyword = keyword(v.SchoolClass.Code, v.SchoolClass.Name, v.Subject.Code, v.Subject.Name, v.Subject.VietnameseName, v.Teacher.FullName, v.Teacher.AccountName)
			if f.Search == "" || contains(v.Keyword, keyword(f.Search)) {
				out = append(out, v)
			}
		}
		return nil
	})
	return out, e
}
func (s *Service) SaveAssignment(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, in AssignmentInput, remove bool) (Assignment, error) {
	var out Assignment
	perm := "assignments.update"
	if id == uuid.Nil {
		perm = "assignments.create"
	}
	if remove {
		perm = "assignments.delete"
	}
	e := s.within(ctx, t, p, true, []string{perm}, func(tx *gorm.DB, actor identity.Principal) error {
		create := id == uuid.Nil
		if !create {
			if e := tx.Where("id=?", id).Take(&out).Error; e != nil {
				return e
			}
		} else {
			out = Assignment{Record: nowRecord(), IsActive: true}
		}
		old := out
		if in.ClassID != nil {
			out.ClassID = *in.ClassID
		}
		if in.SubjectID != nil {
			out.SubjectID = *in.SubjectID
		}
		if in.TeacherID != nil {
			out.TeacherID = *in.TeacherID
		}
		if in.IsActive != nil {
			out.IsActive = *in.IsActive
		}
		if remove {
			out.IsActive = false
		}
		at := nowUTC()
		if !out.IsActive {
			if create {
				return invalid("Phân công mới phải hoạt động")
			}
			if old.EffectiveTo != nil {
				return conflict("Phân công đã kết thúc")
			}
			old.IsActive = false
			old.EffectiveTo = &at
			old.UpdatedAt = at
			out = old
			if e := tx.Save(&out).Error; e != nil {
				return e
			}
			return audit(tx, actor, out.ID, "assignment.ended")
		}
		class, e := requireClass(tx, out.ClassID)
		if e != nil {
			return e
		}
		subject, e := requireSubject(tx, out.SubjectID)
		if e != nil {
			return e
		}
		if !class.IsActive || !subject.IsActive {
			return conflict("Lớp và môn phải đang hoạt động")
		}
		if _, e = requireUser(tx, out.TeacherID, "TEACHER", true); e != nil {
			return e
		}
		var current Assignment
		e = tx.Where("class_id=? AND subject_id=? AND effective_to IS NULL", out.ClassID, out.SubjectID).Take(&current).Error
		if e != nil && !errors.Is(e, gorm.ErrRecordNotFound) {
			return e
		}
		if e == nil {
			if !create && current.ID != old.ID {
				return conflict("Lớp và môn đã được phân công")
			}
			if current.TeacherID == out.TeacherID {
				out = current
				return nil
			}
			if e = tx.Model(&Assignment{}).Where("id=?", current.ID).Updates(map[string]any{"effective_to": at, "is_active": false, "updated_at": at}).Error; e != nil {
				return e
			}
		}
		if !create && old.EffectiveTo == nil && old.ID != current.ID {
			if e = tx.Model(&Assignment{}).Where("id=?", old.ID).Updates(map[string]any{"effective_to": at, "is_active": false, "updated_at": at}).Error; e != nil {
				return e
			}
		}
		out.Record = nowRecord()
		out.EffectiveFrom = at
		out.EffectiveTo = nil
		out.Keyword = keyword(class.Code, class.Name, subject.Code, subject.Name)
		if e = tx.Create(&out).Error; e != nil {
			return e
		}
		return audit(tx, actor, out.ID, "assignment.started")
	})
	return out, e
}
func contains(v, s string) bool {
	for i := 0; i+len(s) <= len(v); i++ {
		if v[i:i+len(s)] == s {
			return true
		}
	}
	return false
}

// RequireTeacherTx grants a precise subject scope. Homeroom grants class roster
// access (subject=nil), never authority to teach every subject.
func RequireTeacherTx(tx *gorm.DB, teacherID, classID, subjectID uuid.UUID, at time.Time) error {
	if e := GateTx(tx, false); e != nil {
		return e
	}
	var n int64
	q := tx.Model(&Assignment{}).Where("teacher_id=? AND class_id=? AND effective_from<=? AND (effective_to IS NULL OR effective_to>?)", teacherID, classID, at, at)
	if subjectID != uuid.Nil {
		q = q.Where("subject_id=?", subjectID)
	}
	if e := q.Count(&n).Error; e != nil {
		return e
	}
	if n > 0 {
		return nil
	}
	native := tx.Model(&CourseTeacher{}).Joins("JOIN course_offerings c ON c.id=course_teacher_assignments.course_offering_id").Where("teacher_id=? AND c.primary_class_id=? AND effective_from<=? AND (effective_to IS NULL OR effective_to>?)", teacherID, classID, at, at)
	if subjectID != uuid.Nil {
		native = native.Where("c.subject_id=?", subjectID)
	}
	if e := native.Count(&n).Error; e != nil {
		return e
	}
	if n > 0 {
		return nil
	}
	if subjectID == uuid.Nil {
		if e := tx.Model(&Homeroom{}).Where("teacher_id=? AND class_id=? AND assigned_at<=? AND (ended_at IS NULL OR ended_at>?)", teacherID, classID, at, at).Count(&n).Error; e != nil {
			return e
		}
		if n > 0 {
			return nil
		}
	}
	return gorm.ErrRecordNotFound
}
func RequireStudentTx(tx *gorm.DB, studentID, classID uuid.UUID, at time.Time) error {
	if e := GateTx(tx, false); e != nil {
		return e
	}
	var n int64
	if e := tx.Model(&Enrollment{}).Where("student_id=? AND class_id=? AND joined_at<=? AND (left_at IS NULL OR left_at>?)", studentID, classID, at, at).Count(&n).Error; e != nil {
		return e
	}
	if n == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// Current guards are the access checks for new content. Historical interval
// helpers above are for immutable source context/evidence, not new grants.
func RequireCurrentStudentTx(tx *gorm.DB, studentID, classID uuid.UUID) error {
	if e := GateTx(tx, false); e != nil {
		return e
	}
	if _, e := requireUser(tx, studentID, "STUDENT", true); e != nil {
		return gorm.ErrRecordNotFound
	}
	c, e := requireClass(tx, classID)
	if e != nil {
		return e
	}
	if !c.IsActive {
		return gorm.ErrRecordNotFound
	}
	return RequireStudentTx(tx, studentID, classID, nowUTC())
}
func RequireCurrentTeacherTx(tx *gorm.DB, teacherID, classID, subjectID uuid.UUID) error {
	if e := GateTx(tx, false); e != nil {
		return e
	}
	if _, e := requireUser(tx, teacherID, "TEACHER", true); e != nil {
		return gorm.ErrRecordNotFound
	}
	c, e := requireClass(tx, classID)
	if e != nil {
		return e
	}
	if !c.IsActive {
		return gorm.ErrRecordNotFound
	}
	if subjectID != uuid.Nil {
		s, e := requireSubject(tx, subjectID)
		if e != nil {
			return e
		}
		if !s.IsActive {
			return gorm.ErrRecordNotFound
		}
	} else {
		rows, e := teacherClassesTx(tx, teacherID)
		if e != nil {
			return e
		}
		found := false
		for _, row := range rows {
			found = found || row.ID == classID
		}
		if !found {
			return gorm.ErrRecordNotFound
		}
	}
	return RequireTeacherTx(tx, teacherID, classID, subjectID, nowUTC())
}

type TeacherClass struct {
	Class
	CourseOfferingID  *uuid.UUID `json:"courseOfferingId,omitempty"`
	CourseTermID      *uuid.UUID `json:"courseTermId,omitempty"`
	IsHomeroomTeacher bool       `json:"isHomeroomTeacher"`
	Subjects          []Subject  `json:"subjects"`
	StudentCount      int64      `json:"studentCount"`
}

func teacherClassesTx(tx *gorm.DB, teacherID uuid.UUID) ([]TeacherClass, error) {
	out := []TeacherClass{}
	var classes []Class
	if e := tx.Where(`is_active AND deleted_at IS NULL AND (EXISTS(SELECT 1 FROM class_teacher_assignments a WHERE a.class_id=school_classes.id AND a.teacher_id=? AND a.ended_at IS NULL) OR EXISTS(SELECT 1 FROM subject_teacher_assignments a JOIN subjects s ON s.id=a.subject_id AND s.is_active AND s.deleted_at IS NULL WHERE a.class_id=school_classes.id AND a.teacher_id=? AND a.effective_to IS NULL) OR EXISTS(SELECT 1 FROM course_teacher_assignments a JOIN course_offerings c ON c.id=a.course_offering_id WHERE c.primary_class_id=school_classes.id AND c.status<>'ARCHIVED' AND a.teacher_id=? AND a.effective_to IS NULL))`, teacherID, teacherID, teacherID).Order("code,id").Find(&classes).Error; e != nil {
		return out, e
	}
	for _, c := range classes {
		v := TeacherClass{Class: c, Subjects: []Subject{}}
		var n int64
		if e := tx.Model(&Homeroom{}).Where("class_id=? AND teacher_id=? AND ended_at IS NULL", c.ID, teacherID).Count(&n).Error; e != nil {
			return out, e
		}
		v.IsHomeroomTeacher = n > 0
		if e := tx.Model(&Enrollment{}).Where("class_id=? AND left_at IS NULL", c.ID).Count(&v.StudentCount).Error; e != nil {
			return out, e
		}
		if e := tx.Where(`is_active AND deleted_at IS NULL AND EXISTS(SELECT 1 FROM subject_teacher_assignments a WHERE a.subject_id=subjects.id AND a.class_id=? AND a.teacher_id=? AND a.effective_to IS NULL) OR is_active AND deleted_at IS NULL AND EXISTS(SELECT 1 FROM course_teacher_assignments a JOIN course_offerings c ON c.id=a.course_offering_id WHERE c.subject_id=subjects.id AND c.primary_class_id=? AND c.status<>'ARCHIVED' AND a.teacher_id=? AND a.effective_to IS NULL)`, c.ID, teacherID, c.ID, teacherID).Order("name,id").Find(&v.Subjects).Error; e != nil {
			return out, e
		}
		out = append(out, v)
	}
	return out, nil
}
func (s *Service) TeacherClasses(ctx context.Context, t tenancy.Tenant, p identity.Principal, id *uuid.UUID) (any, error) {
	var out any
	e := s.within(ctx, t, p, false, []string{"teaching.read"}, func(tx *gorm.DB, actor identity.Principal) error {
		if actor.User.Role != "TEACHER" {
			return identity.ErrForbidden
		}
		rows, e := teacherClassesTx(tx, actor.User.ID)
		if e != nil {
			return e
		}
		if courseID := tenancy.CourseID(ctx); courseID != uuid.Nil {
			if e = CourseSourceTx(tx, actor, &courseID, "READ"); e != nil {
				return e
			}
			var c Course
			if e = tx.Where("id=?", courseID).Take(&c).Error; e != nil {
				return e
			}
			scoped := []TeacherClass{}
			for _, row := range rows {
				if row.ID != c.PrimaryClassID {
					continue
				}
				row.CourseOfferingID = &c.ID
				row.CourseTermID = &c.TermID
				subjects := []Subject{}
				for _, sub := range row.Subjects {
					if sub.ID == c.SubjectID {
						subjects = append(subjects, sub)
					}
				}
				row.Subjects = subjects
				if e = tx.Model(&CourseEnrollment{}).Where("course_offering_id=? AND status='ACTIVE'", courseID).Count(&row.StudentCount).Error; e != nil {
					return e
				}
				scoped = append(scoped, row)
			}
			rows = scoped
		}
		out = rows
		if id != nil {
			for _, r := range rows {
				if r.ID == *id {
					out = r
					return nil
				}
			}
			return gorm.ErrRecordNotFound
		}
		return nil
	})
	return out, e
}

type TeacherStudent struct {
	UserSummary
	Email   *string `json:"email"`
	Classes []Class `json:"classes"`
}

func (s *Service) TeacherStudents(ctx context.Context, t tenancy.Tenant, p identity.Principal) ([]TeacherStudent, error) {
	out := []TeacherStudent{}
	e := s.within(ctx, t, p, false, []string{"teaching.read"}, func(tx *gorm.DB, actor identity.Principal) error {
		if actor.User.Role != "TEACHER" {
			return identity.ErrForbidden
		}
		classes, e := teacherClassesTx(tx, actor.User.ID)
		if e != nil {
			return e
		}
		by := map[uuid.UUID][]Class{}
		for _, c := range classes {
			var ids []uuid.UUID
			if e = tx.Model(&Enrollment{}).Where("class_id=? AND left_at IS NULL", c.ID).Pluck("student_id", &ids).Error; e != nil {
				return e
			}
			for _, id := range ids {
				by[id] = append(by[id], c.Class)
			}
		}
		ids := []uuid.UUID{}
		for id := range by {
			ids = append(ids, id)
		}
		users, e := identity.DirectoryTx(tx, identity.DirectoryQuery{IDs: ids, Role: "STUDENT"})
		if e != nil {
			return e
		}
		for _, u := range users {
			parts := []string{u.Keyword, u.FullName, u.AccountName}
			if u.Email != nil {
				parts = append(parts, *u.Email)
			}
			for _, class := range by[u.ID] {
				parts = append(parts, class.Code, class.Name)
			}
			u.Keyword = keyword(parts...)
			out = append(out, TeacherStudent{summary(u), u.Email, by[u.ID]})
		}
		return nil
	})
	return out, e
}

// ClassProjection is injected into identity; identity never imports this module.
func ClassProjection(tx *gorm.DB, users ...*identity.User) error {
	if e := GateTx(tx, false); e != nil {
		return e
	}
	for _, u := range users {
		u.AssignedClass = nil
		u.AssignedClasses = []any{}
		var classes []Class
		switch u.Role {
		case "TEACHER":
			if e := tx.Where(`is_active AND deleted_at IS NULL AND EXISTS(SELECT 1 FROM subject_teacher_assignments a WHERE a.class_id=school_classes.id AND a.teacher_id=? AND a.effective_to IS NULL)`, u.ID).Order("code,id").Find(&classes).Error; e != nil {
				return e
			}
			for _, c := range classes {
				u.AssignedClasses = append(u.AssignedClasses, classSummary(c))
			}
		case "STUDENT":
			if e := tx.Raw(`SELECT c.* FROM school_classes c JOIN class_student_enrollments e ON e.class_id=c.id WHERE c.is_active AND c.deleted_at IS NULL AND e.student_id=? AND e.left_at IS NULL ORDER BY e.joined_at DESC,c.id LIMIT 1`, u.ID).Scan(&classes).Error; e != nil {
				return e
			}
			if len(classes) > 0 {
				u.AssignedClass = classSummary(classes[0])
			}
		}
	}
	return nil
}
func classSummary(c Class) map[string]any {
	return map[string]any{"id": c.ID, "code": c.Code, "name": c.Name, "academicYearId": c.AcademicYearID, "keyword": c.Keyword}
}

type ScopeSnapshot struct {
	At          time.Time    `json:"at"`
	Enrollments []Enrollment `json:"enrollments"`
	Assignments []Assignment `json:"assignments"`
	Homeroom    []Homeroom   `json:"homeroom"`
}

// ScopeAtTx is historical evidence only. New content access must ALSO check the
// current scope and its own immutable recipient snapshot; clients cannot choose at.
func ScopeAtTx(tx *gorm.DB, actor uuid.UUID, at time.Time) (ScopeSnapshot, error) {
	out := ScopeSnapshot{At: at, Enrollments: []Enrollment{}, Assignments: []Assignment{}, Homeroom: []Homeroom{}}
	if e := GateTx(tx, false); e != nil {
		return out, e
	}
	if e := tx.Where("student_id=? AND joined_at<=? AND (left_at IS NULL OR left_at>?)", actor, at, at).Find(&out.Enrollments).Error; e != nil {
		return out, e
	}
	if e := tx.Where("teacher_id=? AND effective_from<=? AND (effective_to IS NULL OR effective_to>?)", actor, at, at).Find(&out.Assignments).Error; e != nil {
		return out, e
	}
	e := tx.Where("teacher_id=? AND assigned_at<=? AND (ended_at IS NULL OR ended_at>?)", actor, at, at).Find(&out.Homeroom).Error
	return out, e
}
func SnapshotRecipientsTx(tx *gorm.DB, classID uuid.UUID, at time.Time) ([]uuid.UUID, error) {
	ids := []uuid.UUID{}
	if e := GateTx(tx, false); e != nil {
		return ids, e
	}
	e := tx.Model(&Enrollment{}).Where("class_id=? AND joined_at<=? AND (left_at IS NULL OR left_at>?)", classID, at, at).Pluck("student_id", &ids).Error
	sort.Slice(ids, func(i, j int) bool { return ids[i].String() < ids[j].String() })
	return ids, e
}
