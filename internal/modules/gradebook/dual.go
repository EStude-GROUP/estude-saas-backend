package gradebook

import (
	"context"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"strings"
	"time"
)

type PublishRecordsInput struct {
	Revision   int64       `json:"revision"`
	StudentIDs []uuid.UUID `json:"studentIds"`
}
type AdoptInput struct {
	Revision    int64     `json:"revision"`
	GradeItemID uuid.UUID `json:"gradeItemId"`
	SlotKey     string    `json:"slotKey"`
	Reason      string    `json:"reason"`
}

func (s *Service) PublishRecords(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, in PublishRecordsInput) (map[string]any, error) {
	out := map[string]any{}
	e := s.within(ctx, t, p, "teaching.update academic.update", func(tx *gorm.DB, p identity.Principal) error {
		b, e := bookTx(tx, id)
		if e != nil {
			return e
		}
		if b.Revision != in.Revision {
			return conflict("Sổ điểm vừa thay đổi")
		}
		if len(in.StudentIDs) < 1 || len(in.StudentIDs) > 500 {
			return invalid("Chọn 1–500 học sinh để công bố")
		}
		if e = touch(tx, b, p); e != nil {
			return e
		}
		items, maps, grades, comments, e := readBookParts(tx, id)
		if e != nil {
			return e
		}
		mappedItems := map[uuid.UUID]Item{}
		for _, m := range maps {
			for _, item := range items {
				if item.ID == m.GradeItemID {
					if item.SourceType != "MANUAL" || item.ResultChannel != "OFFICIAL" {
						return conflict("Cần chuyển nguồn cũ sang cột độc lập trước khi công bố")
					}
					mappedItems[item.ID] = item
				}
			}
		}
		byStudent := map[uuid.UUID][]Grade{}
		for _, g := range grades {
			if _, ok := mappedItems[g.GradeItemID]; ok {
				byStudent[g.StudentID] = append(byStudent[g.StudentID], g)
			}
		}
		seen := map[uuid.UUID]bool{}
		count := 0
		for _, student := range in.StudentIDs {
			if student == uuid.Nil || seen[student] {
				return invalid("Học sinh không hợp lệ hoặc trùng")
			}
			seen[student] = true
			if e = academic.GradebookEnrollmentTx(tx, b.ClassID, student, true); e != nil {
				return e
			}
			for _, g := range byStudent[student] {
				if g.PublicationStatus != "DRAFT" {
					continue
				}
				item := mappedItems[g.GradeItemID]
				if _, e = SetSourceTx(tx, Change{Item: item, StudentID: student, Evaluation: g.EvaluationStatus, Score: g.RawScore, Assessment: g.AssessmentValue, Feedback: g.Feedback, ActorID: p.User.ID, Publish: true, At: time.Now().UTC(), GradedAt: g.GradedAt, Reason: "ACADEMIC_RECORD_PUBLISHED"}); e != nil {
					return e
				}
				count++
			}
			for _, co := range comments {
				if co.StudentID == student {
					if e = tx.Model(&Comment{}).Where("id=?", co.ID).Updates(map[string]any{"published_comment": co.Comment, "published_at": time.Now().UTC()}).Error; e != nil {
						return e
					}
				}
			}
		}
		if e = s.audit(tx, b, nil, p, "ACADEMIC_RECORDS_PUBLISHED", "", nil, in.StudentIDs); e != nil {
			return e
		}
		out = map[string]any{"count": count, "revision": b.Revision + 1}
		return nil
	})
	return out, e
}

// Adopt takes a snapshot of published self-study grades. Source corrections do
// not silently change academic marks; this command only creates drafts.
func (s *Service) Adopt(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, in AdoptInput) (map[string]any, error) {
	out := map[string]any{}
	e := s.within(ctx, t, p, "teaching.update academic.update", func(tx *gorm.DB, p identity.Principal) error {
		b, e := bookTx(tx, id)
		if e != nil {
			return e
		}
		if b.Revision != in.Revision {
			return conflict("Sổ điểm vừa thay đổi")
		}
		if strings.TrimSpace(in.Reason) == "" || len([]rune(in.Reason)) > 500 {
			return invalid("Cần lý do lấy điểm tự học")
		}
		valid := false
		for _, key := range Slots(b.Policy) {
			valid = valid || key == in.SlotKey && strings.HasPrefix(key, "TX")
		}
		if !valid {
			return invalid("Chỉ lấy điểm tự học vào một cột thường kỳ hợp lệ")
		}
		source, e := loadItem(tx, id, in.GradeItemID)
		if e != nil {
			return e
		}
		if source.ResultChannel == "OFFICIAL" || source.Status != "ACTIVE" {
			return invalid("Chọn hoạt động tự học đang hiệu lực")
		}
		if e = touch(tx, b, p); e != nil {
			return e
		}
		var mapping Mapping
		e = tx.Where("gradebook_id=? AND slot_key=?", id, in.SlotKey).Take(&mapping).Error
		if e != nil && e != gorm.ErrRecordNotFound {
			return e
		}
		var item Item
		if mapping.ID != uuid.Nil {
			item, e = loadItem(tx, id, mapping.GradeItemID)
			if e != nil {
				return e
			}
			if item.SourceType != "MANUAL" || item.ResultChannel != "OFFICIAL" {
				return conflict("Cột đang gắn nguồn trực tiếp cũ")
			}
		}
		grades := []Grade{}
		if e = tx.Where("grade_item_id=? AND published_at IS NOT NULL AND published_evaluation_status='GRADED'", source.ID).Find(&grades).Error; e != nil {
			return e
		}
		roster, users, e := academic.GradebookRosterTx(tx, b.ClassID)
		if e != nil {
			return e
		}
		available := map[uuid.UUID]bool{}
		for _, u := range users {
			if u.Status == "ACTIVE" && u.DeletedAt == nil {
				available[u.ID] = true
			}
		}
		active := map[uuid.UUID]bool{}
		for _, r := range roster {
			if r.IsActive && r.LeftAt == nil && available[r.StudentID] {
				active[r.StudentID] = true
			}
		}
		eligible := []Grade{}
		for _, g := range grades {
			if !active[g.StudentID] {
				continue
			}
			if b.AssessmentMode == "NUMERIC" && g.PublishedRawScore == nil || b.AssessmentMode == "COMMENT" && g.PublishedAssessmentValue == nil {
				continue
			}
			e = academic.GradebookEnrollmentTx(tx, b.ClassID, g.StudentID, true)
			if e == gorm.ErrRecordNotFound {
				continue
			}
			if e != nil {
				return e
			}
			eligible = append(eligible, g)
		}
		if len(eligible) == 0 {
			return conflict("Chưa có điểm tự học đã công bố phù hợp để lấy")
		}
		if item.ID == uuid.Nil {
			var c academic.AssignmentContext
			c, e = academic.GradebookContextTx(tx, p, b.ClassID, b.SubjectID, b.TermID, "GRADE")
			if e != nil {
				return e
			}
			item = Item{ResultChannel: "OFFICIAL", CourseOfferingID: b.CourseOfferingID, Record: Record{ID: uuid.New()}, GradebookID: &b.ID, ClassID: b.ClassID, SubjectID: b.SubjectID, TermID: b.TermID, AcademicYearID: c.Year.ID, SourceType: "MANUAL", SourceKey: "MANUAL:" + id.String() + ":" + in.SlotKey + ":" + uuid.NewString(), Title: in.SlotKey, MaxScore: 10, AssessmentPurpose: "REGULAR", Status: "ACTIVE", AttemptPolicy: "HIGHEST_FINALIZED", PolicyVersion: 1, CreatedByID: p.User.ID, PublishedAt: time.Now().UTC(), CreatedAt: time.Now().UTC()}
			if e = tx.Create(&item).Error; e != nil {
				return e
			}
			mapping = Mapping{ID: uuid.New(), GradebookID: id, GradeItemID: item.ID, SlotKey: in.SlotKey, MappedByID: p.User.ID, CreatedAt: time.Now().UTC()}
			if e = tx.Create(&mapping).Error; e != nil {
				return e
			}
		}
		for _, g := range eligible {
			var score *float64
			if g.PublishedRawScore != nil {
				v, err := normalizeDecimal(*g.PublishedRawScore, g.MaxScoreSnapshot, item.MaxScore, 10)
				if err != nil {
					return err
				}
				score = &v
			}
			if _, e = SetSourceTx(tx, Change{Item: item, StudentID: g.StudentID, Evaluation: "GRADED", Score: score, Assessment: g.PublishedAssessmentValue, ActorID: p.User.ID, At: time.Now().UTC(), GradedAt: ptr(time.Now().UTC()), Reason: in.Reason}); e != nil {
				return e
			}
		}
		if e = s.audit(tx, b, &item, p, "SELF_STUDY_ADOPTED", in.Reason, nil, map[string]any{"sourceItemId": source.ID, "slotKey": in.SlotKey, "count": len(eligible)}); e != nil {
			return e
		}
		out = map[string]any{"count": len(eligible), "revision": b.Revision + 1}
		return nil
	})
	return out, e
}
