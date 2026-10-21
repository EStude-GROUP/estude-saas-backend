package gradebook

import (
	"encoding/json"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"math"
	"math/big"
	"strconv"
	"time"
)

type Record struct {
	ID       uuid.UUID `json:"id"`
	Revision int64     `json:"revision"`
}
type Item struct {
	ResultChannel    string     `json:"resultChannel" gorm:"default:INTERNAL"`
	CourseOfferingID *uuid.UUID `json:"courseOfferingId,omitempty"`
	Record
	GradebookID       *uuid.UUID `json:"gradebookId"`
	ClassID           uuid.UUID  `json:"classId"`
	SubjectID         uuid.UUID  `json:"subjectId"`
	AcademicYearID    uuid.UUID  `json:"academicYearId"`
	TermID            uuid.UUID  `json:"termId"`
	SourceType        string     `json:"sourceType"`
	SourceID          uuid.UUID  `json:"sourceId" gorm:"default:null"`
	SourceKey         string     `json:"sourceKey"`
	Title             string     `json:"title"`
	MaxScore          float64    `json:"maxScore"`
	AssessmentPurpose string     `json:"assessmentPurpose"`
	Status            string     `json:"status"`
	AttemptPolicy     string     `json:"attemptPolicy"`
	PolicyVersion     int        `json:"policyVersion"`
	CreatedByID       uuid.UUID  `json:"createdById"`
	PublishedAt       time.Time  `json:"publishedAt"`
	CreatedAt         time.Time  `json:"createdAt" gorm:"default:now()"`
}

func (Item) TableName() string { return "grade_items" }

type Grade struct {
	Record
	GradeItemID               uuid.UUID  `json:"gradeItemId"`
	StudentID                 uuid.UUID  `json:"studentId"`
	AssessmentValue           *string    `json:"assessmentValue"`
	PublishedAssessmentValue  *string    `json:"publishedAssessmentValue"`
	EvaluationStatus          string     `json:"evaluationStatus"`
	PublicationStatus         string     `json:"publicationStatus"`
	RawScore                  *float64   `json:"rawScore"`
	MaxScoreSnapshot          float64    `json:"maxScoreSnapshot"`
	SourceAttemptID           *uuid.UUID `json:"sourceAttemptId"`
	Feedback                  string     `json:"feedback"`
	GradedByID                *uuid.UUID `json:"gradedById"`
	GradedAt                  *time.Time `json:"gradedAt"`
	PublishedRawScore         *float64   `json:"publishedRawScore"`
	PublishedEvaluationStatus *string    `json:"publishedEvaluationStatus"`
	PublishedSourceAttemptID  *uuid.UUID `json:"publishedSourceAttemptId"`
	PublishedFeedback         *string    `json:"publishedFeedback"`
	PublishedByID             *uuid.UUID `json:"publishedById"`
	PublishedAt               *time.Time `json:"publishedAt"`
}

func (Grade) TableName() string { return "student_grades" }

type Audit struct {
	ID             uuid.UUID       `json:"id"`
	GradebookID    *uuid.UUID      `json:"gradebookId"`
	GradeItemID    *uuid.UUID      `json:"gradeItemId"`
	StudentGradeID *uuid.UUID      `json:"studentGradeId"`
	AssignmentID   *uuid.UUID      `json:"assignmentId"`
	SubmissionID   *uuid.UUID      `json:"submissionId"`
	StudentID      *uuid.UUID      `json:"studentId"`
	ActorID        uuid.UUID       `json:"actorId" gorm:"default:null"`
	ActorKind      string          `json:"actorKind"`
	ExamID         *uuid.UUID      `json:"examId"`
	ExamAttemptID  *uuid.UUID      `json:"examAttemptId"`
	SourceType     string          `json:"sourceType"`
	Action         string          `json:"action"`
	Before         json.RawMessage `json:"before" gorm:"type:jsonb"`
	After          json.RawMessage `json:"after" gorm:"type:jsonb"`
	Reason         string          `json:"reason"`
	CreatedAt      time.Time       `json:"createdAt"`
}

func (Audit) TableName() string { return "grade_record_audits" }
func LogTx(tx *gorm.DB, a Audit, before, after any) error {
	a.ID = uuid.New()
	a.ActorKind = "USER"
	if a.ActorID == uuid.Nil {
		a.ActorKind = "SYSTEM"
	}
	a.CreatedAt = time.Now().UTC().Truncate(time.Microsecond)
	var e error
	a.Before, e = json.Marshal(before)
	if e != nil {
		return e
	}
	a.After, e = json.Marshal(after)
	if e != nil {
		return e
	}
	return tx.Create(&a).Error
}
func invalid(message string) error  { return &academic.Error{Status: 400, Message: message} }
func conflict(message string) error { return &academic.Error{Status: 409, Message: message} }
func Quantize(v float64) float64    { return math.Round(v*1e6) / 1e6 }
func ValidScore(v, max float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && max > 0 && v >= 0 && v <= max
}

// Normalize uses rational decimal arithmetic, rounding positive half cents up.
func Normalize(score, max, target float64) (float64, error) {
	return normalizeDecimal(score, max, target, 100)
}
func normalizeDecimal(score, max, target float64, factor int64) (float64, error) {
	if !ValidScore(score, max) || !ValidScore(target, target) {
		return 0, invalid("Thang điểm không hợp lệ")
	}
	rat := func(v float64) *big.Rat {
		r, _ := new(big.Rat).SetString(strconv.FormatFloat(v, 'f', -1, 64))
		return r
	}
	r := new(big.Rat).Quo(rat(score), rat(max))
	r.Mul(r, rat(target))
	r.Mul(r, big.NewRat(factor, 1))
	r.Add(r, big.NewRat(1, 2))
	n := new(big.Int).Quo(r.Num(), r.Denom())
	return float64(n.Int64()) / float64(factor), nil
}

// EnsureSourceTx is a transaction port, never an HTTP DTO. The owning module
// supplies authoritative scope from its loaded source and enforces academic gate.
func EnsureSourceTx(tx *gorm.DB, in Item, actor uuid.UUID) (Item, error) {
	if in.SourceID == uuid.Nil || in.SourceType != "ASSIGNMENT" && in.SourceType != "EXAM" || !ValidScore(in.MaxScore, in.MaxScore) || in.MaxScore == 0 {
		return Item{}, invalid("Nguồn điểm không hợp lệ")
	}
	in.SourceKey = in.SourceType + ":" + in.SourceID.String()
	var old Item
	e := tx.Where("source_key=?", in.SourceKey).Take(&old).Error
	if e != nil && e != gorm.ErrRecordNotFound {
		return old, e
	}
	var book struct{ ID uuid.UUID }
	if e = tx.Table("gradebooks").Where("course_offering_id IS NOT DISTINCT FROM ?", in.CourseOfferingID).Where("class_id=? AND subject_id=? AND term_id=?", in.ClassID, in.SubjectID, in.TermID).Take(&book).Error; e != nil && e != gorm.ErrRecordNotFound {
		return old, e
	}
	in.GradebookID = nil
	status := "PENDING_GRADEBOOK_CONFIGURATION"
	if book.ID != uuid.Nil {
		in.GradebookID = &book.ID
		status = "ACTIVE"
	}
	if in.Status == "ARCHIVED" {
		status = "ARCHIVED"
	}
	if old.ID != uuid.Nil {
		if old.ClassID != in.ClassID || old.SubjectID != in.SubjectID || old.TermID != in.TermID || old.AcademicYearID != in.AcademicYearID || old.MaxScore != in.MaxScore || old.AssessmentPurpose != in.AssessmentPurpose {
			return old, conflict("Context nguồn điểm không được thay đổi")
		}
		if old.Title == in.Title && old.Status == status && sameID(old.GradebookID, in.GradebookID) {
			return old, nil
		}
		before := old
		old.Title = in.Title
		old.Status = status
		old.GradebookID = in.GradebookID
		old.Revision++
		if e = tx.Save(&old).Error; e != nil {
			return old, e
		}
		return old, LogTx(tx, Audit{GradeItemID: &old.ID, ActorID: actor, SourceType: old.SourceType, Action: "GRADE_ITEM_SYNC"}, before, old)
	}
	in.ID = uuid.New()
	in.Status = status
	in.AttemptPolicy = "HIGHEST_FINALIZED"
	in.PolicyVersion = 1
	if e = tx.Create(&in).Error; e != nil {
		return in, e
	}
	return in, LogTx(tx, Audit{GradeItemID: &in.ID, ActorID: actor, SourceType: in.SourceType, Action: "GRADE_ITEM_CREATED"}, map[string]any{}, in)
}
func sameID(a, b *uuid.UUID) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

type Change struct {
	Assessment *string
	Item       Item
	StudentID  uuid.UUID
	Evaluation string
	Score      *float64
	AttemptID  *uuid.UUID
	ActorID    uuid.UUID
	Feedback   string
	GradedAt   *time.Time
	Publish    bool
	At         time.Time
	Reason     string
}

func SetSourceTx(tx *gorm.DB, c Change) (Grade, error) {
	var out Grade
	if c.Evaluation == "GRADED" {
		if (c.Score == nil && c.Assessment == nil) || (c.Score != nil && (!ValidScore(*c.Score, c.Item.MaxScore) || c.Assessment != nil)) || (c.Assessment != nil && *c.Assessment != "PASS" && *c.Assessment != "FAIL") || (c.Item.SourceType != "MANUAL" && c.Item.SourceType != "LEGACY" && c.AttemptID == nil) {
			return out, invalid("Điểm nguồn không hợp lệ")
		}
	} else if c.Evaluation != "EXCUSED" && c.Evaluation != "NOT_GRADED" && c.Evaluation != "MISSING" || c.Score != nil || c.Assessment != nil {
		return out, invalid("Điểm chưa chấm hoặc miễn phải là null")
	}
	e := tx.Where("grade_item_id=? AND student_id=?", c.Item.ID, c.StudentID).Take(&out).Error
	if e != nil && e != gorm.ErrRecordNotFound {
		return out, e
	}
	before := out
	if out.ID == uuid.Nil {
		out.Record = Record{ID: uuid.New()}
		out.GradeItemID = c.Item.ID
		out.StudentID = c.StudentID
	}
	out.EvaluationStatus = c.Evaluation
	out.PublicationStatus = "DRAFT"
	out.RawScore = c.Score
	out.AssessmentValue = c.Assessment
	out.MaxScoreSnapshot = c.Item.MaxScore
	out.SourceAttemptID = c.AttemptID
	out.Feedback = c.Feedback
	out.GradedByID = nil
	out.GradedAt = nil
	if c.Evaluation == "GRADED" {
		if c.ActorID != uuid.Nil {
			out.GradedByID = &c.ActorID
		}
		out.GradedAt = c.GradedAt
	}
	if c.Publish {
		out.PublicationStatus = "PUBLISHED"
		out.PublishedRawScore = c.Score
		out.PublishedAssessmentValue = c.Assessment
		out.PublishedEvaluationStatus = &c.Evaluation
		out.PublishedSourceAttemptID = c.AttemptID
		out.PublishedFeedback = &c.Feedback
		out.PublishedAt = &c.At
		out.PublishedByID = &c.ActorID
	}
	a, _ := json.Marshal(before)
	b, _ := json.Marshal(out)
	if string(a) == string(b) {
		return out, nil
	}
	out.Revision++
	if e = tx.Save(&out).Error; e != nil {
		return out, e
	}
	action := "GRADE_DRAFT_SAVED"
	if c.Publish {
		action = "GRADE_PUBLISHED"
	}
	audit := Audit{GradebookID: c.Item.GradebookID, GradeItemID: &c.Item.ID, StudentGradeID: &out.ID, StudentID: &c.StudentID, ActorID: c.ActorID, SourceType: c.Item.SourceType, Action: action, Reason: c.Reason}
	if c.Item.SourceType == "ASSIGNMENT" {
		audit.AssignmentID = &c.Item.SourceID
		audit.SubmissionID = c.AttemptID
	}
	if c.Item.SourceType == "EXAM" {
		audit.ExamID = &c.Item.SourceID
		audit.ExamAttemptID = c.AttemptID
	}
	return out, LogTx(tx, audit, before, out)
}

func RequireSourcesSettledTx(tx *gorm.DB, kind string, ids []uuid.UUID) error {
	var n int64
	if e := tx.Table("student_grades g").Joins("JOIN grade_items i ON i.id=g.grade_item_id").Where("i.source_type=? AND i.source_id IN ? AND g.publication_status<>'PUBLISHED'", kind, ids).Count(&n).Error; e != nil {
		return e
	}
	if n > 0 {
		return conflict("Còn điểm điều chỉnh chưa công bố")
	}
	return nil
}

// G08 calls this from the authorized configuration transaction. It links existing
// pending source items without creating an official slot or changing any score.
func ReconcileConfiguredBookTx(tx *gorm.DB, bookID, actor uuid.UUID) (int, error) {
	var b struct {
		ID, ClassID, SubjectID, TermID uuid.UUID
		CourseOfferingID               *uuid.UUID
	}
	if e := tx.Table("gradebooks").Where("id=?", bookID).Take(&b).Error; e != nil {
		return 0, e
	}
	if _, e := academic.AssignmentContextTx(tx, b.ClassID, b.SubjectID, b.TermID, "PLAN", time.Now().UTC()); e != nil {
		return 0, e
	}
	var items []Item
	if e := tx.Where("course_offering_id IS NOT DISTINCT FROM ? AND class_id=? AND subject_id=? AND term_id=? AND gradebook_id IS NULL", b.CourseOfferingID, b.ClassID, b.SubjectID, b.TermID).Order("id").Find(&items).Error; e != nil {
		return 0, e
	}
	for _, v := range items {
		before := v
		v.GradebookID = &b.ID
		if v.Status != "ARCHIVED" {
			v.Status = "ACTIVE"
		}
		v.Revision++
		if e := tx.Save(&v).Error; e != nil {
			return 0, e
		}
		if e := LogTx(tx, Audit{GradeItemID: &v.ID, ActorID: actor, SourceType: v.SourceType, Action: "GRADE_ITEM_CONFIGURED"}, before, v); e != nil {
			return 0, e
		}
	}
	return len(items), nil
}

// ReviewFeedbackTx changes commentary without publishing a score or replacing
// the last published feedback when a teacher saves a draft.
func ReviewFeedbackTx(tx *gorm.DB, exam, student, actor uuid.UUID, comment string, publish bool) error {
	var item Item
	e := tx.Where("source_type='EXAM' AND source_id=?", exam).Take(&item).Error
	if e == gorm.ErrRecordNotFound {
		return nil
	}
	if e != nil {
		return e
	}
	var grade Grade
	e = tx.Where("grade_item_id=? AND student_id=?", item.ID, student).Take(&grade).Error
	if e == gorm.ErrRecordNotFound {
		return nil
	}
	if e != nil {
		return e
	}
	before := grade
	grade.Feedback = comment
	if publish {
		grade.PublishedFeedback = &comment
	}
	grade.Revision++
	if e = tx.Save(&grade).Error; e != nil {
		return e
	}
	return LogTx(tx, Audit{GradebookID: item.GradebookID, GradeItemID: &item.ID, StudentGradeID: &grade.ID, StudentID: &student, ActorID: actor, SourceType: "EXAM", ExamID: &exam, Action: "TEACHER_REVIEW_UPDATED"}, before, grade)
}
