package gradebook

import (
	"context"
	"encoding/json"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"strings"
	"time"
)

type ManualInput struct {
	Title             string  `json:"title"`
	MaxScore          float64 `json:"maxScore"`
	AssessmentPurpose string  `json:"assessmentPurpose"`
}
type ManualGradeInput struct {
	StudentID        uuid.UUID `json:"studentId"`
	EvaluationStatus string    `json:"evaluationStatus"`
	Score            *float64  `json:"score"`
	Assessment       *string   `json:"assessment"`
	Publish          bool      `json:"publish"`
	Feedback         string    `json:"feedback"`
	Reason           string    `json:"reason"`
}
type RowInput struct {
	StudentID uuid.UUID `json:"studentId"`
	Marks     Marks     `json:"marks"`
	Comment   string    `json:"comment"`
}
type RecordsInput struct {
	Publish  *bool      `json:"publish"`
	Revision int64      `json:"revision"`
	Records  []RowInput `json:"records"`
}
type RecordInput struct {
	Publish *bool `json:"publish"`
	RowInput
	Revision int64 `json:"revision"`
}
type SlotInput struct {
	SlotKey *string `json:"slotKey"`
	Reason  string  `json:"reason"`
}
type PurposeInput struct {
	AssessmentPurpose string `json:"assessmentPurpose"`
	Revision          int64  `json:"revision"`
	Reason            string `json:"reason"`
}

func loadItem(tx *gorm.DB, b, id uuid.UUID) (Item, error) {
	var i Item
	e := tx.Where("id=? AND gradebook_id=?", id, b).Take(&i).Error
	return i, e
}
func (s *Service) CreateManual(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, in ManualInput) (Item, error) {
	var out Item
	e := s.within(ctx, t, p, "teaching.update academic.update", func(tx *gorm.DB, p identity.Principal) error {
		b, e := bookTx(tx, id)
		if e != nil {
			return e
		}
		if _, e = academic.GradebookContextTx(tx, p, b.ClassID, b.SubjectID, b.TermID, "READ"); e != nil {
			return e
		}
		c, e := academic.GradebookContextTx(tx, p, b.ClassID, b.SubjectID, b.TermID, "PLAN")
		if e != nil {
			return e
		}
		in.Title = strings.TrimSpace(in.Title)
		if len([]rune(in.Title)) < 2 || len([]rune(in.Title)) > 160 || !ValidScore(in.MaxScore, 1000) || in.MaxScore < .01 {
			return invalid("Tên hoặc thang điểm không hợp lệ")
		}
		if in.AssessmentPurpose == "" {
			in.AssessmentPurpose = "REGULAR"
		}
		if !validPurpose(in.AssessmentPurpose) {
			return invalid("Mục đích không hợp lệ")
		}
		out = Item{CourseOfferingID: b.CourseOfferingID, Record: Record{ID: uuid.New()}, GradebookID: &b.ID, ClassID: b.ClassID, SubjectID: b.SubjectID, TermID: b.TermID, AcademicYearID: c.Year.ID, SourceType: "MANUAL", SourceKey: "MANUAL:" + uuid.NewString(), Title: in.Title, MaxScore: Quantize(in.MaxScore), AssessmentPurpose: in.AssessmentPurpose, Status: "ACTIVE", AttemptPolicy: "HIGHEST_FINALIZED", PolicyVersion: 1, CreatedByID: p.User.ID, PublishedAt: time.Now().UTC(), CreatedAt: time.Now().UTC()}
		if e = tx.Create(&out).Error; e != nil {
			return e
		}
		if e = tx.Model(&Book{}).Where("id=?", id).UpdateColumn("revision", gorm.Expr("revision+1")).Error; e != nil {
			return e
		}
		return s.audit(tx, b, &out, p, "MANUAL_ITEM_CREATED", "", nil, out)
	})
	return out, e
}
func (s *Service) SaveManual(ctx context.Context, t tenancy.Tenant, p identity.Principal, id, item uuid.UUID, in ManualGradeInput) (Grade, error) {
	var out Grade
	e := s.within(ctx, t, p, "teaching.update academic.update", func(tx *gorm.DB, p identity.Principal) error {
		b, e := bookTx(tx, id)
		if e != nil {
			return e
		}
		if _, e = academic.GradebookContextTx(tx, p, b.ClassID, b.SubjectID, b.TermID, "READ"); e != nil {
			return e
		}
		i, e := loadItem(tx, id, item)
		if e != nil {
			return e
		}
		if i.SourceType != "MANUAL" || i.ResultChannel == "OFFICIAL" {
			return identity.ErrForbidden
		}
		if i.Status == "ARCHIVED" {
			return conflict("Hoạt động đã lưu trữ")
		}
		if strings.TrimSpace(in.Reason) == "" || len([]rune(in.Reason)) > 500 || len([]rune(in.Feedback)) > 10000 {
			return invalid("Cần lý do hợp lệ")
		}
		if in.EvaluationStatus == "GRADED" && (in.Score == nil) == (in.Assessment == nil) {
			return invalid("Giá trị không khớp hình thức đánh giá")
		}
		if e = academic.GradebookEnrollmentTx(tx, b.ClassID, in.StudentID, false); e != nil {
			return e
		}
		if e = touch(tx, b, p); e != nil {
			return e
		}
		out, e = SetSourceTx(tx, Change{Item: i, StudentID: in.StudentID, Evaluation: in.EvaluationStatus, Score: in.Score, Assessment: in.Assessment, Feedback: in.Feedback, ActorID: p.User.ID, Publish: in.Publish, At: time.Now().UTC(), GradedAt: ptr(time.Now().UTC()), Reason: strings.TrimSpace(in.Reason)})
		if e != nil {
			return e
		}
		if s.BeforeCommit != nil {
			return s.BeforeCommit(tx, "MANUAL_GRADE_SAVED")
		}
		return nil
	})
	return out, e
}
func ptr[T any](v T) *T { return &v }
func (s *Service) Map(ctx context.Context, t tenancy.Tenant, p identity.Principal, id, item uuid.UUID, in SlotInput) (*Mapping, error) {
	var out *Mapping
	e := s.within(ctx, t, p, "teaching.update academic.update", func(tx *gorm.DB, p identity.Principal) error {
		b, e := bookTx(tx, id)
		if e != nil {
			return e
		}
		if _, e = academic.GradebookContextTx(tx, p, b.ClassID, b.SubjectID, b.TermID, "READ"); e != nil {
			return e
		}
		i, e := loadItem(tx, id, item)
		if e != nil {
			return e
		}
		if b.ResultMode == "DUAL" {
			return invalid("Dùng chức năng lấy điểm tự học để sao chép vào cột thường kỳ")
		}
		slot := ""
		if in.SlotKey != nil {
			slot = strings.TrimSpace(*in.SlotKey)
		}
		if strings.TrimSpace(in.Reason) == "" || len([]rune(in.Reason)) > 500 {
			return invalid("Cần lý do thay đổi")
		}
		if slot != "" {
			valid := false
			for _, v := range Slots(b.Policy) {
				valid = valid || slot == v
			}
			if !valid || b.AssessmentMode == "COMMENT" && i.SourceType != "MANUAL" {
				return invalid("Cột điểm hoặc hình thức không hợp lệ")
			}
		}
		if e = touch(tx, b, p); e != nil {
			return e
		}
		var old Mapping
		e = tx.Where("grade_item_id=?", item).Take(&old).Error
		if e != nil && e != gorm.ErrRecordNotFound {
			return e
		}
		if old.ID != uuid.Nil && old.SlotKey == slot {
			out = &old
			return nil
		}
		if slot != "" {
			var n int64
			if e = tx.Model(&Mapping{}).Where("gradebook_id=? AND slot_key=? AND grade_item_id<>?", id, slot, item).Count(&n).Error; e != nil {
				return e
			}
			if n > 0 {
				return conflict("Cột điểm đã có nguồn khác")
			}
		}
		if old.ID != uuid.Nil {
			if e = tx.Delete(&old).Error; e != nil {
				return e
			}
		}
		if slot != "" {
			out = &Mapping{ID: uuid.New(), GradebookID: id, GradeItemID: item, SlotKey: slot, MappedByID: p.User.ID, CreatedAt: time.Now().UTC()}
			if e = tx.Create(out).Error; e != nil {
				return e
			}
		}
		return s.audit(tx, b, &i, p, "OFFICIAL_SLOT_CHANGED", in.Reason, old, out)
	})
	return out, e
}
func (s *Service) Review(ctx context.Context, t tenancy.Tenant, p identity.Principal, id, item uuid.UUID, in PurposeInput) (Item, error) {
	var out Item
	e := s.within(ctx, t, p, "academic.update", func(tx *gorm.DB, p identity.Principal) error {
		if p.User.Role != "ADMIN" {
			return identity.ErrForbidden
		}
		b, e := bookTx(tx, id)
		if e != nil {
			return e
		}
		if _, e = academic.GradebookContextTx(tx, p, b.ClassID, b.SubjectID, b.TermID, "READ"); e != nil {
			return e
		}
		out, e = loadItem(tx, id, item)
		if e != nil {
			return e
		}
		if out.Revision != in.Revision {
			return conflict("Hoạt động vừa đổi")
		}
		if out.AssessmentPurpose != "LEGACY_REVIEW" || out.SourceType == "LEGACY" {
			return conflict("Hoạt động không đủ điều kiện xác nhận dữ liệu cũ")
		}
		if !validPurpose(in.AssessmentPurpose) || len(strings.TrimSpace(in.Reason)) < 3 || len([]rune(in.Reason)) > 500 {
			return invalid("Mục đích hoặc lý do không hợp lệ")
		}
		if e = touch(tx, b, p); e != nil {
			return e
		}
		before := out
		if out.SourceType != "MANUAL" {
			if s.ReviewSource == nil {
				return conflict("Nguồn chưa hỗ trợ xác nhận")
			}
			if e = s.ReviewSource(tx, out, in.AssessmentPurpose); e != nil {
				return e
			}
		}
		out.AssessmentPurpose = in.AssessmentPurpose
		out.Revision++
		if e = tx.Model(&out).Updates(map[string]any{"assessment_purpose": out.AssessmentPurpose, "revision": out.Revision}).Error; e != nil {
			return e
		}
		return s.audit(tx, b, &out, p, "LEGACY_PURPOSE_REVIEWED", in.Reason, before, out)
	})
	return out, e
}
func (s *Service) SaveRecords(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, in RecordsInput, single bool) (map[string]any, error) {
	out := map[string]any{}
	e := s.within(ctx, t, p, "teaching.update academic.update", func(tx *gorm.DB, p identity.Principal) error {
		b, e := bookTx(tx, id)
		if e != nil {
			return e
		}
		if _, e = academic.GradebookContextTx(tx, p, b.ClassID, b.SubjectID, b.TermID, "READ"); e != nil {
			return e
		}

		publish := b.ResultMode == "LEGACY"
		if in.Publish != nil {
			publish = *in.Publish
		}
		if in.Revision != b.Revision {
			return conflict("Sổ điểm vừa thay đổi")
		}
		if len(in.Records) < 1 || len(in.Records) > 500 {
			return invalid("Mỗi lần nhập 1–500 học sinh")
		}
		seen := map[uuid.UUID]bool{}
		for _, r := range in.Records {
			if seen[r.StudentID] || r.StudentID == uuid.Nil || len([]rune(r.Comment)) > 2000 {
				return invalid("Học sinh trùng hoặc nhận xét quá dài")
			}
			seen[r.StudentID] = true
			if e = ValidateMarks(b.Policy, r.Marks); e != nil {
				return e
			}
			if e = academic.GradebookEnrollmentTx(tx, b.ClassID, r.StudentID, true); e != nil {
				return e
			}
		}
		if e = touch(tx, b, p); e != nil {
			return e
		}
		items, maps, _, _, e := readBookParts(tx, b.ID)
		if e != nil {
			return e
		}
		bySlot := map[string]Item{}
		for _, m := range maps {
			for _, i := range items {
				if i.ID == m.GradeItemID {
					if i.SourceType != "MANUAL" {
						return conflict("Điểm có nguồn phải sửa tại Assignment/Exam")
					}
					bySlot[m.SlotKey] = i
				}
			}
		}
		for index, key := range Slots(b.Policy) {
			if _, ok := bySlot[key]; ok {
				continue
			}
			needed := false
			for _, r := range in.Records {
				needed = needed || values(r.Marks)[index] != nil
			}
			if !needed {
				continue
			}
			c, e := academic.GradebookContextTx(tx, p, b.ClassID, b.SubjectID, b.TermID, "GRADE")
			if e != nil {
				return e
			}
			i := Item{ResultChannel: "OFFICIAL", CourseOfferingID: b.CourseOfferingID, Record: Record{ID: uuid.New()}, GradebookID: &b.ID, ClassID: b.ClassID, SubjectID: b.SubjectID, TermID: b.TermID, AcademicYearID: c.Year.ID, SourceType: "MANUAL", SourceKey: "MANUAL:" + id.String() + ":" + key + ":" + uuid.NewString(), Title: key, MaxScore: 10, AssessmentPurpose: "REGULAR", Status: "ACTIVE", AttemptPolicy: "HIGHEST_FINALIZED", PolicyVersion: 1, CreatedByID: p.User.ID, PublishedAt: time.Now().UTC(), CreatedAt: time.Now().UTC()}
			if e = tx.Create(&i).Error; e != nil {
				return e
			}
			m := Mapping{ID: uuid.New(), GradebookID: id, GradeItemID: i.ID, SlotKey: key, MappedByID: p.User.ID, CreatedAt: time.Now().UTC()}
			if e = tx.Create(&m).Error; e != nil {
				return e
			}
			bySlot[key] = i
			if e = s.audit(tx, b, &i, p, "MANUAL_SLOT_CREATED", "", nil, m); e != nil {
				return e
			}
		}
		for _, r := range in.Records {
			for index, key := range Slots(b.Policy) {
				i, ok := bySlot[key]
				if !ok {
					continue
				}
				v := values(r.Marks)[index]
				ev := "GRADED"
				var score *float64
				var assessment *string
				if v == nil {
					ev = "NOT_GRADED"
				} else if n, ok := v.(float64); ok {
					score = &n
				} else {
					assessment = ptr(v.(string))
				}
				if _, e = SetSourceTx(tx, Change{Item: i, StudentID: r.StudentID, Evaluation: ev, Score: score, Assessment: assessment, ActorID: p.User.ID, Publish: publish, At: time.Now().UTC(), Reason: "ACADEMIC_RECORD_INPUT"}); e != nil {
					return e
				}
			}
			var comment Comment
			e = tx.Where("gradebook_id=? AND student_id=?", id, r.StudentID).Take(&comment).Error
			if e != nil && e != gorm.ErrRecordNotFound {
				return e
			}
			before := comment
			if comment.ID == uuid.Nil {
				comment.ID = uuid.New()
			}
			comment.GradebookID = id
			comment.StudentID = r.StudentID
			comment.Comment = strings.TrimSpace(r.Comment)
			comment.UpdatedByID = p.User.ID
			comment.UpdatedAt = time.Now().UTC()
			if publish {
				comment.PublishedComment = ptr(comment.Comment)
				comment.PublishedAt = &comment.UpdatedAt
			}
			if e = tx.Save(&comment).Error; e != nil {
				return e
			}
			if e = s.audit(tx, b, nil, p, "GRADEBOOK_COMMENT_CHANGED", "", before, comment); e != nil {
				return e
			}
			marksJSON, err := json.Marshal(r.Marks)
			if err != nil {
				return err
			}
			if err = tx.Exec("INSERT INTO student_grade_records(id,gradebook_id,student_id,marks,comment,updated_at) VALUES(?,?,?,?,?,?) ON CONFLICT(gradebook_id,student_id) DO UPDATE SET marks=excluded.marks,comment=excluded.comment,updated_at=excluded.updated_at", uuid.New(), id, r.StudentID, string(marksJSON), comment.Comment, comment.UpdatedAt).Error; err != nil {
				return err
			}
			if single {
				out["record"] = map[string]any{"marks": r.Marks, "comment": comment.Comment, "updatedAt": comment.UpdatedAt}
				out["outcome"] = Semester(b.Policy, &r.Marks)
			}
		}
		out["revision"] = b.Revision + 1
		if !single {
			out["count"] = len(in.Records)
		}
		return nil
	})
	return out, e
}
