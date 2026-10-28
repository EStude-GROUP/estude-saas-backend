package gradebook

import (
	"context"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"strings"
	"time"
)

type Scope struct {
	ClassID   uuid.UUID `json:"classId"`
	SubjectID uuid.UUID `json:"subjectId"`
	TermID    uuid.UUID `json:"termId"`
}
type Book struct {
	CourseOfferingID *uuid.UUID `json:"courseOfferingId,omitempty"`
	Record
	Scope
	Policy
	PolicyVersion int        `json:"policyVersion"`
	UpdatedByID   *uuid.UUID `json:"updatedById"`
	CreatedAt     time.Time  `json:"createdAt"`
	UpdatedAt     time.Time  `json:"updatedAt"`
}

func (Book) TableName() string { return "gradebooks" }

type Mapping struct {
	ID          uuid.UUID `json:"id"`
	GradebookID uuid.UUID `json:"gradebookId"`
	GradeItemID uuid.UUID `json:"gradeItemId"`
	SlotKey     string    `json:"slotKey"`
	MappedByID  uuid.UUID `json:"mappedById"`
	CreatedAt   time.Time `json:"createdAt"`
}

func (Mapping) TableName() string { return "grade_slot_mappings" }

type Comment struct {
	ID               uuid.UUID  `json:"id"`
	GradebookID      uuid.UUID  `json:"gradebookId"`
	StudentID        uuid.UUID  `json:"studentId"`
	Comment          string     `json:"comment"`
	PublishedComment *string    `json:"publishedComment"`
	PublishedAt      *time.Time `json:"publishedAt"`
	UpdatedByID      uuid.UUID  `json:"updatedById"`
	UpdatedAt        time.Time  `json:"updatedAt"`
}

func (Comment) TableName() string { return "gradebook_student_comments" }

type ConfigureInput struct {
	CourseOfferingID *uuid.UUID `json:"courseOfferingId,omitempty"`
	Scope
	Policy
	Revision int64 `json:"revision"`
}
type Service struct {
	Store        *tenancy.Store
	BeforeCommit func(*gorm.DB, string) error
	Observe      func(*gorm.DB, Item, uuid.UUID, time.Time) (Observation, error)
	ReviewSource func(*gorm.DB, Item, string) error
}
type Observation struct {
	Applied, Completed, Excused, Missing bool
	CompletedAt                          *time.Time
}

func (s *Service) within(ctx context.Context, t tenancy.Tenant, p identity.Principal, permission string, fn func(*gorm.DB, identity.Principal) error) error {
	return s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		a, e := identity.AuthorizeTx(tx, p, strings.Fields(permission)...)
		if e != nil {
			return e
		}
		if e = academic.GateTx(tx, false); e != nil {
			return e
		}
		if e = content.GateTx(tx, true); e != nil {
			return e
		}
		return fn(tx, a)
	})
}
func bookTx(tx *gorm.DB, id uuid.UUID) (Book, error) {
	var b Book
	e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", id).Take(&b).Error
	if e == nil && b.CourseOfferingID != nil {
		e = tx.Exec("SELECT set_config('estude.work_course',?,true)", b.CourseOfferingID.String()).Error
	}
	return b, e
}
func (s *Service) audit(tx *gorm.DB, b Book, item *Item, p identity.Principal, action, reason string, before, after any) error {
	a := Audit{GradebookID: &b.ID, ActorID: p.User.ID, Action: action, Reason: reason}
	if item != nil {
		a.GradeItemID = &item.ID
		a.SourceType = item.SourceType
	}
	if e := LogTx(tx, a, before, after); e != nil {
		return e
	}
	if s.BeforeCommit != nil {
		return s.BeforeCommit(tx, action)
	}
	return nil
}
func touch(tx *gorm.DB, b Book, p identity.Principal) error {
	if e := academic.CourseSourceTx(tx, p, b.CourseOfferingID, "GRADE"); e != nil {
		return e
	}
	if _, e := academic.GradebookContextTx(tx, p, b.ClassID, b.SubjectID, b.TermID, "GRADE"); e != nil {
		return e
	}
	if e := tx.Model(&academic.Term{}).Where("id=?", b.TermID).UpdateColumn("grade_revision", gorm.Expr("grade_revision+1")).Error; e != nil {
		return e
	}
	return tx.Model(&Book{}).Where("id=?", b.ID).Updates(map[string]any{"revision": gorm.Expr("revision+1"), "updated_by_id": p.User.ID, "updated_at": time.Now().UTC()}).Error
}
func validPurpose(v string) bool {
	return v == "REGULAR" || v == "PRACTICE" || v == "MOCK_MIDTERM" || v == "MOCK_FINAL"
}
func (s *Service) Configure(ctx context.Context, t tenancy.Tenant, p identity.Principal, in ConfigureInput) (Book, error) {
	var out Book
	err := s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		var err error
		out, err = s.ConfigureTx(tx, p, in)
		return err
	})
	return out, err
}

// ConfigureTx allows course creation and its gradebook to commit atomically.
// It keeps the same authorization, locks, validation and audits as Configure.
func (s *Service) ConfigureTx(tx *gorm.DB, p identity.Principal, in ConfigureInput) (Book, error) {
	var out Book
	actor, err := identity.AuthorizeTx(tx, p, "academic.update")
	if err != nil {
		return out, err
	}
	if err = academic.GateTx(tx, false); err != nil {
		return out, err
	}
	if err = content.GateTx(tx, true); err != nil {
		return out, err
	}
	p = actor
	err = func() error {

		if p.User.Role != "ADMIN" {
			return identity.ErrForbidden
		}
		if in.ResultMode != "" && in.ResultMode != "INTERNAL" && in.ResultMode != "LEGACY" && in.ResultMode != "DUAL" {
			return invalid("Loại sổ điểm không hợp lệ")
		}
		if in.RegularColumns < 0 {
			return invalid("Số cột thường kỳ không hợp lệ")
		}
		in.Policy = NormalizePolicy(in.Policy)
		if in.RegularColumns < 1 || in.RegularColumns > 20 || !ValidScore(in.RegularWeight, 100) || in.RegularWeight == 0 || !ValidScore(in.MidtermWeight, 100) || in.MidtermWeight == 0 || !ValidScore(in.FinalWeight, 100) || in.FinalWeight == 0 {
			return invalid("Cần 1–20 cột thường kỳ và hệ số lớn hơn 0, tối đa 100")
		}
		if in.AssessmentMode != "NUMERIC" && in.AssessmentMode != "COMMENT" || in.Revision < 0 {
			return invalid("Cấu hình sổ điểm không hợp lệ")
		}
		if in.AnnualPeriods == 0 {
			in.AnnualPeriods = 35
		}
		if in.AnnualPeriods < 35 || in.AnnualPeriods > 1000 || in.AssessmentMode == "COMMENT" && in.Specialized {
			return invalid("Số tiết hoặc hình thức đánh giá không hợp lệ")
		}
		bound, bindErr := academic.BindCourseTx(tx, p, in.ClassID, in.SubjectID, in.TermID, in.CourseOfferingID, "READ")
		if bindErr != nil {
			return bindErr
		}
		if _, e := academic.GradebookContextTx(tx, p, in.ClassID, in.SubjectID, in.TermID, "READ"); e != nil {
			return e
		}
		err := academic.CourseRows(tx, "course_offering_id").Where("class_id=? AND subject_id=? AND term_id=?", in.ClassID, in.SubjectID, in.TermID).Take(&out).Error
		if err != nil && err != gorm.ErrRecordNotFound {
			return err
		}
		if out.Revision != in.Revision {
			return conflict("Sổ điểm vừa thay đổi")
		}
		if out.ID != uuid.Nil && out.Policy == in.Policy {
			return nil
		}
		if _, e := academic.GradebookContextTx(tx, p, in.ClassID, in.SubjectID, in.TermID, "PLAN"); e != nil {
			return e
		}
		before := out
		if out.ID != uuid.Nil {
			// Self-study activities do not lock the independent academic plan.
			var n int64
			if e := tx.Table("grade_slot_mappings m").Joins("JOIN student_grades g ON g.grade_item_id=m.grade_item_id").Where("m.gradebook_id=? AND (g.evaluation_status<>'NOT_GRADED' OR g.published_at IS NOT NULL)", out.ID).Count(&n).Error; e != nil {
				return e
			}
			if n > 0 && (out.AssessmentMode != in.AssessmentMode || RegularCount(out.Policy) != in.RegularColumns) {
				return conflict("Đã có điểm học kỳ; không đổi hình thức đánh giá hoặc số cột")
			}
			if RegularCount(out.Policy) > in.RegularColumns {
				if e := tx.Exec("DELETE FROM grade_slot_mappings WHERE gradebook_id=? AND slot_key LIKE 'TX%' AND substring(slot_key from 3)::int>?", out.ID, in.RegularColumns).Error; e != nil {
					return e
				}
			}
			out.Revision++
		} else {
			out.Record = Record{ID: uuid.New()}
			out.CreatedAt = time.Now().UTC()
		}
		out.CourseOfferingID = bound
		out.Scope = in.Scope
		out.Policy = in.Policy
		out.PolicyVersion = 1
		out.UpdatedByID = &p.User.ID
		out.UpdatedAt = time.Now().UTC()
		if e := tx.Save(&out).Error; e != nil {
			return e
		}
		if _, e := ReconcileConfiguredBookTx(tx, out.ID, p.User.ID); e != nil {
			return e
		}
		return s.audit(tx, out, nil, p, "GRADEBOOK_CONFIGURED", "", before, out)
	}()
	return out, err
}
func project(b Book, items []Item, mappings []Mapping, grades []Grade, student uuid.UUID) Marks {
	return projectVersion(b, items, mappings, grades, student, true)
}
func projectDraft(b Book, items []Item, mappings []Mapping, grades []Grade, student uuid.UUID) Marks {
	return projectVersion(b, items, mappings, grades, student, false)
}
func projectVersion(b Book, items []Item, mappings []Mapping, grades []Grade, student uuid.UUID, published bool) Marks {
	if !published {
		copyGrades := append([]Grade{}, grades...)
		for i := range copyGrades {
			g := &copyGrades[i]
			g.PublishedRawScore = g.RawScore
			g.PublishedAssessmentValue = g.AssessmentValue
			g.PublishedEvaluationStatus = &g.EvaluationStatus
			at := time.Now().UTC()
			g.PublishedAt = &at
		}
		grades = copyGrades
	}

	m := EmptyMarks(b.Policy)
	for _, mapping := range mappings {
		if mapping.GradebookID != b.ID {
			continue
		}
		var item *Item
		for i := range items {
			if items[i].ID == mapping.GradeItemID && items[i].GradebookID != nil && *items[i].GradebookID == b.ID {
				item = &items[i]
			}
		}
		if item == nil {
			continue
		}
		var value any
		for _, g := range grades {
			if g.StudentID != student || g.GradeItemID != item.ID || g.PublishedAt == nil || g.PublishedEvaluationStatus == nil || *g.PublishedEvaluationStatus != "GRADED" {
				continue
			}
			if b.AssessmentMode == "COMMENT" {
				if g.PublishedAssessmentValue != nil {
					value = *g.PublishedAssessmentValue
				}
			} else if g.PublishedRawScore != nil && g.MaxScoreSnapshot == item.MaxScore && ValidScore(*g.PublishedRawScore, g.MaxScoreSnapshot) {
				value, _ = normalizeDecimal(*g.PublishedRawScore, g.MaxScoreSnapshot, 10, 10)
			}
		}
		for i, key := range Slots(b.Policy) {
			if key == mapping.SlotKey {
				if i < len(m.Regular) {
					m.Regular[i] = value
				} else if key == "GK" {
					m.Midterm = value
				} else {
					m.Final = value
				}
			}
		}
	}
	return m
}
func readBookParts(tx *gorm.DB, id uuid.UUID) ([]Item, []Mapping, []Grade, []Comment, error) {
	items := []Item{}
	maps := []Mapping{}
	grades := []Grade{}
	comments := []Comment{}
	if e := tx.Where("gradebook_id=?", id).Order("created_at,id").Find(&items).Error; e != nil {
		return nil, nil, nil, nil, e
	}
	if e := tx.Where("gradebook_id=?", id).Order("slot_key").Find(&maps).Error; e != nil {
		return nil, nil, nil, nil, e
	}
	if e := tx.Joins("JOIN grade_items i ON i.id=student_grades.grade_item_id").Where("i.gradebook_id=?", id).Find(&grades).Error; e != nil {
		return nil, nil, nil, nil, e
	}
	e := tx.Where("gradebook_id=?", id).Find(&comments).Error
	return items, maps, grades, comments, e
}
func (s *Service) Get(ctx context.Context, t tenancy.Tenant, p identity.Principal, scope Scope) (map[string]any, error) {
	var out map[string]any
	e := s.within(ctx, t, p, "teaching.read academic.read", func(tx *gorm.DB, p identity.Principal) error { var e error; out, e = s.viewTx(tx, p, scope); return e })
	return out, e
}
func (s *Service) viewTx(tx *gorm.DB, p identity.Principal, scope Scope) (map[string]any, error) {
	if _, e := academic.BindCourseTx(tx, p, scope.ClassID, scope.SubjectID, scope.TermID, nil, "READ"); e != nil {
		return nil, e
	}
	c, e := academic.GradebookContextTx(tx, p, scope.ClassID, scope.SubjectID, scope.TermID, "READ")
	if e != nil {
		return nil, e
	}
	var b Book
	e = academic.CourseRows(tx, "course_offering_id").Where("class_id=? AND subject_id=? AND term_id=?", scope.ClassID, scope.SubjectID, scope.TermID).Take(&b).Error
	if e != nil && e != gorm.ErrRecordNotFound {
		return nil, e
	}
	var pending int64
	if e = academic.CourseRows(tx, "course_offering_id").Model(&Item{}).Where("class_id=? AND subject_id=? AND term_id=? AND gradebook_id IS NULL AND status='PENDING_GRADEBOOK_CONFIGURATION'", scope.ClassID, scope.SubjectID, scope.TermID).Count(&pending).Error; e != nil {
		return nil, e
	}
	rows, us, e := academic.GradebookRosterTx(tx, scope.ClassID)
	if e != nil {
		return nil, e
	}
	items, maps, grades, comments, e := readBookParts(tx, b.ID)
	if e != nil {
		return nil, e
	}
	itemViews := []map[string]any{}
	for _, item := range items {
		v := jsonMap(item)
		v["officialSlot"] = nil
		if item.SourceID == uuid.Nil {
			v["sourceId"] = nil
		}
		for _, m := range maps {
			if m.GradeItemID == item.ID {
				v["officialSlot"] = m.SlotKey
			}
		}
		itemViews = append(itemViews, v)
	}
	students := []map[string]any{}
	for _, u := range us {
		m := projectDraft(b, items, maps, grades, u.ID)
		var record any
		comment := ""
		var updated *time.Time
		for _, co := range comments {
			if co.StudentID == u.ID {
				comment = co.Comment
				updated = &co.UpdatedAt
			}
		}
		if len(maps) > 0 || updated != nil {
			record = map[string]any{"marks": m, "comment": comment, "updatedAt": updated}
		}
		own := []Grade{}
		for _, g := range grades {
			if g.StudentID == u.ID {
				own = append(own, g)
			}
		}
		active := false
		for _, r := range rows {
			active = active || r.StudentID == u.ID && r.IsActive
		}
		dirty := false
		published := false
		for _, g := range own {
			for _, mapping := range maps {
				if mapping.GradeItemID == g.GradeItemID {
					dirty = dirty || g.PublicationStatus == "DRAFT"
					published = published || g.PublishedAt != nil
				}
			}
		}
		for _, co := range comments {
			if co.StudentID == u.ID {
				dirty = dirty || co.PublishedComment == nil || *co.PublishedComment != co.Comment
				published = published || co.PublishedAt != nil
			}
		}
		student := map[string]any{"hasDraft": dirty, "hasPublished": published, "id": u.ID, "fullName": u.FullName, "accountName": u.AccountName, "isActive": active, "record": record, "itemGrades": own, "outcome": nil, "internalGroups": summaries(items, grades, u.ID, b.AssessmentMode)}
		if b.ID != uuid.Nil {
			student["outcome"] = Semester(b.Policy, &m)
		}
		students = append(students, student)
	}
	var book any
	var count any
	if b.ID != uuid.Nil {
		book = b
		count = RegularCount(b.Policy)
	}
	return map[string]any{"schoolClass": c.Class, "subject": c.Subject, "term": c.Term, "year": c.Year, "book": book, "pendingGradeItemCount": pending, "requiredRegular": count, "items": itemViews, "students": students}, nil
}
func ClosureValidator(tx *gorm.DB, term uuid.UUID, target string) error {
	return closureValidator(tx, term, target, nil)
}

// Run under the exclusive academic gate; unrelated courses do not block archive.
func CourseArchiveValidator(tx *gorm.DB, term, course uuid.UUID) error {
	return closureValidator(tx, term, "LOCKED", &course)
}
func closureValidator(tx *gorm.DB, term uuid.UUID, target string, course *uuid.UUID) error {
	var items []Item
	if e := tx.Where("(?::uuid IS NULL OR course_offering_id=?)", course, course).Where("term_id=? AND EXISTS(SELECT 1 FROM student_grades g WHERE g.grade_item_id=grade_items.id AND g.publication_status='DRAFT')", term).Order("id").Find(&items).Error; e != nil {
		return e
	}
	issues := []academic.ClosureIssue{}
	sources := []any{}
	for _, i := range items {
		sources = append(sources, map[string]any{"id": i.ID, "title": i.Title, "type": "GRADE"})
	}
	academic.AddClosureIssue(&issues, "GRADE_DRAFTS", "Điểm hoặc điều chỉnh điểm chưa công bố", sources)
	var draftComments []Comment
	if e := tx.Joins("JOIN gradebooks b ON b.id=gradebook_student_comments.gradebook_id").Where("(?::uuid IS NULL OR b.course_offering_id=?)", course, course).Where("b.term_id=? AND (published_comment IS NULL OR published_comment<>comment)", term).Find(&draftComments).Error; e != nil {
		return e
	}
	sources = []any{}
	for _, co := range draftComments {
		sources = append(sources, map[string]any{"id": co.GradebookID, "studentId": co.StudentID, "title": "Nhận xét học kỳ chưa công bố", "type": "GRADE_COMMENT"})
	}
	academic.AddClosureIssue(&issues, "GRADE_COMMENT_DRAFTS", "Nhận xét học kỳ chưa công bố", sources)

	if target == "LOCKED" {
		items = nil
		sources = []any{}
		if e := tx.Where("(?::uuid IS NULL OR course_offering_id=?)", course, course).Where("term_id=? AND gradebook_id IS NULL AND status='PENDING_GRADEBOOK_CONFIGURATION'", term).Order("id").Find(&items).Error; e != nil {
			return e
		}
		for _, i := range items {
			sources = append(sources, map[string]any{"id": i.ID, "title": i.Title, "type": i.SourceType})
		}
		academic.AddClosureIssue(&issues, "GRADEBOOK_CONFIGURATION", "Nguồn điểm chưa được gắn vào sổ điểm đã cấu hình", sources)
	}
	return academic.ClosureResult(issues)
}
