package gradebook

import (
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type transferSource struct {
	book    Book
	subject academic.Subject
	term    academic.Term
	section string
	slots   map[string]Item
	grades  map[string]Grade
	comment *Comment
}

// TransferMarksTx implements academic.TransferMarks. It refuses the transfer
// while the student has unpublished academic marks in the old class, then
// copies published marks into the matching subject and term of the new class.
// Subjects that cannot be matched exactly are reported, never guessed. Records
// of the old class are not modified. Self-study results are not copied.
func (s *Service) TransferMarksTx(tx *gorm.DB, actor identity.Principal, from, to academic.Class, joined academic.Enrollment, result *academic.TransferResult) error {
	if err := content.GateTx(tx, true); err != nil {
		return err
	}
	sources, err := transferSourcesTx(tx, from.ID, joined.StudentID)
	if err != nil {
		return err
	}
	if err = requirePublished(sources, joined.StudentID); err != nil {
		return err
	}
	for _, source := range sources {
		entry := academic.TransferSubject{SubjectName: subjectName(source.subject), TermName: source.term.Name}
		for _, g := range source.grades {
			if g.PublishedAt != nil && g.PublishedEvaluationStatus != nil && *g.PublishedEvaluationStatus != "NOT_GRADED" {
				entry.Marks++
			}
		}
		hasComment := source.comment != nil && source.comment.PublishedComment != nil && *source.comment.PublishedComment != ""
		if entry.Marks == 0 && !hasComment {
			continue
		}
		target, reason, err := transferTargetTx(tx, source, to.ID)
		if err != nil {
			return err
		}
		if reason != "" {
			entry.Reason = reason
			result.Skipped = append(result.Skipped, entry)
			continue
		}
		if err = s.copyMarksTx(tx, actor, source, target, from, joined); err != nil {
			return err
		}
		result.Carried = append(result.Carried, entry)
	}
	return tx.Exec("SELECT set_config('estude.work_course','',true)").Error
}

// transferSourcesTx loads the official columns and comment of one student from
// every gradebook of the class, ordered by term and subject.
func transferSourcesTx(tx *gorm.DB, classID, student uuid.UUID) ([]transferSource, error) {
	var books []Book
	if err := tx.Where("class_id=?", classID).Order("created_at,id").Find(&books).Error; err != nil {
		return nil, err
	}
	out := []transferSource{}
	for _, b := range books {
		items, maps, grades, comments, err := readBookParts(tx, b.ID)
		if err != nil {
			return nil, err
		}
		source := transferSource{book: b, slots: map[string]Item{}, grades: map[string]Grade{}}
		for _, mapping := range maps {
			for _, item := range items {
				if item.ID != mapping.GradeItemID {
					continue
				}
				for _, g := range grades {
					if g.StudentID == student && g.GradeItemID == item.ID {
						source.slots[mapping.SlotKey], source.grades[mapping.SlotKey] = item, g
					}
				}
			}
		}
		for i := range comments {
			if comments[i].StudentID == student {
				source.comment = &comments[i]
			}
		}
		if len(source.grades) == 0 && source.comment == nil {
			continue
		}
		if err = tx.Where("id=?", b.SubjectID).Take(&source.subject).Error; err != nil {
			return nil, err
		}
		if err = tx.Where("id=?", b.TermID).Take(&source.term).Error; err != nil {
			return nil, err
		}
		if b.CourseOfferingID != nil {
			var course academic.Course
			if err = tx.Where("id=?", *b.CourseOfferingID).Take(&course).Error; err != nil {
				return nil, err
			}
			source.section = course.SectionKey
		}
		out = append(out, source)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].term.DisplayOrder != out[j].term.DisplayOrder {
			return out[i].term.DisplayOrder < out[j].term.DisplayOrder
		}
		return subjectName(out[i].subject) < subjectName(out[j].subject)
	})
	return out, nil
}

func requirePublished(sources []transferSource, student uuid.UUID) error {
	pending := []string{}
	for _, source := range sources {
		draft := false
		for _, g := range source.grades {
			// An untouched empty cell is not a pending mark.
			draft = draft || g.PublicationStatus == "DRAFT" && (g.EvaluationStatus != "NOT_GRADED" || g.PublishedAt != nil)
		}
		if co := source.comment; co != nil {
			published := ""
			if co.PublishedComment != nil {
				published = *co.PublishedComment
			}
			draft = draft || co.Comment != published
		}
		if draft {
			pending = append(pending, subjectName(source.subject)+" ("+source.term.Name+")")
		}
	}
	if len(pending) > 0 {
		return conflict("Chưa chuyển lớp. Còn điểm hoặc nhận xét chưa công bố: " + strings.Join(pending, ", ") + ". Hãy công bố rồi chuyển lại.")
	}
	return nil
}

type transferTarget struct {
	course academic.Course
	book   Book
}

// transferTargetTx finds the gradebook that can receive the marks, or explains
// in plain words why it cannot.
func transferTargetTx(tx *gorm.DB, source transferSource, classID uuid.UUID) (transferTarget, string, error) {
	var out transferTarget
	var courses []academic.Course
	if err := tx.Where("primary_class_id=? AND subject_id=? AND term_id=?", classID, source.book.SubjectID, source.book.TermID).Order("section_key,id").Find(&courses).Error; err != nil {
		return out, "", err
	}
	for _, c := range courses {
		if len(courses) == 1 || c.SectionKey == source.section {
			out.course = c
		}
	}
	switch {
	case len(courses) == 0:
		return out, "Lớp mới không có môn này trong học kỳ", nil
	case out.course.ID == uuid.Nil:
		return out, "Lớp mới có nhiều nhóm của môn này", nil
	case out.course.Status == "DRAFT":
		return out, "Môn ở lớp mới chưa bắt đầu giảng dạy", nil
	case out.course.Status == "ARCHIVED":
		return out, "Môn ở lớp mới đã lưu trữ", nil
	case source.term.Status != "ACTIVE" && source.term.Status != "COMPLETED":
		return out, "Học kỳ đã khóa hoặc chưa diễn ra", nil
	}
	err := tx.Where("course_offering_id=?", out.course.ID).Take(&out.book).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return out, "Môn ở lớp mới chưa có sổ điểm", nil
	}
	if err != nil {
		return out, "", err
	}
	if out.book.AssessmentMode != source.book.AssessmentMode || RegularCount(out.book.Policy) != RegularCount(source.book.Policy) {
		return out, "Sổ điểm lớp mới khác hình thức đánh giá hoặc số cột", nil
	}
	_, maps, _, _, err := readBookParts(tx, out.book.ID)
	if err != nil {
		return out, "", err
	}
	for _, mapping := range maps {
		if _, used := source.grades[mapping.SlotKey]; !used {
			continue
		}
		item, err := loadItem(tx, out.book.ID, mapping.GradeItemID)
		if err != nil {
			return out, "", err
		}
		if item.SourceType != "MANUAL" || item.ResultChannel != "OFFICIAL" {
			return out, "Sổ điểm lớp mới còn cột gắn nguồn cũ", nil
		}
	}
	return out, "", nil
}

func (s *Service) copyMarksTx(tx *gorm.DB, actor identity.Principal, source transferSource, target transferTarget, from academic.Class, joined academic.Enrollment) error {
	student, at := joined.StudentID, time.Now().UTC()
	// The new gradebook and report only list students enrolled in the course,
	// including courses that have already ended.
	var enrolled int64
	if err := tx.Model(&academic.CourseEnrollment{}).Where("course_offering_id=? AND student_id=? AND status='ACTIVE'", target.course.ID, student).Count(&enrolled).Error; err != nil {
		return err
	}
	if enrolled == 0 {
		row := academic.CourseEnrollment{ID: uuid.New(), CourseOfferingID: target.course.ID, StudentID: student, Status: "ACTIVE", EnrolledAt: joined.JoinedAt, EnrollmentSource: target.course.EnrollmentMode, SourceClassEnrollmentID: &joined.ID, AssignedByID: &actor.User.ID}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
	}
	b := target.book
	if err := touch(tx, b, actor); err != nil {
		return err
	}
	note := "Chuyển từ lớp " + from.Name
	slots := make([]string, 0, len(source.grades))
	for slot := range source.grades {
		slots = append(slots, slot)
	}
	sort.Strings(slots)
	for _, slot := range slots {
		g := source.grades[slot]
		if g.PublishedAt == nil || g.PublishedEvaluationStatus == nil || *g.PublishedEvaluationStatus == "NOT_GRADED" {
			continue
		}
		var mapping Mapping
		err := tx.Where("gradebook_id=? AND slot_key=?", b.ID, slot).Take(&mapping).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var item Item
		if mapping.ID != uuid.Nil {
			if item, err = loadItem(tx, b.ID, mapping.GradeItemID); err != nil {
				return err
			}
		} else {
			original := source.slots[slot]
			item = Item{ResultChannel: "OFFICIAL", CourseOfferingID: b.CourseOfferingID, Record: Record{ID: uuid.New()}, GradebookID: &b.ID, ClassID: b.ClassID, SubjectID: b.SubjectID, TermID: b.TermID, AcademicYearID: joined.AcademicYearID, SourceType: "MANUAL", SourceKey: "MANUAL:" + b.ID.String() + ":" + slot + ":" + uuid.NewString(), Title: slot, MaxScore: original.MaxScore, AssessmentPurpose: original.AssessmentPurpose, Status: "ACTIVE", AttemptPolicy: "HIGHEST_FINALIZED", PolicyVersion: 1, CreatedByID: actor.User.ID, PublishedAt: at, CreatedAt: at}
			if err = tx.Create(&item).Error; err != nil {
				return err
			}
			mapping = Mapping{ID: uuid.New(), GradebookID: b.ID, GradeItemID: item.ID, SlotKey: slot, MappedByID: actor.User.ID, CreatedAt: at}
			if err = tx.Create(&mapping).Error; err != nil {
				return err
			}
		}
		score := g.PublishedRawScore
		if score != nil && g.MaxScoreSnapshot != item.MaxScore {
			v, err := normalizeDecimal(*score, g.MaxScoreSnapshot, item.MaxScore, 10)
			if err != nil {
				return err
			}
			score = &v
		}
		feedback := ""
		if g.PublishedFeedback != nil {
			feedback = *g.PublishedFeedback
		}
		if !strings.Contains(feedback, note) {
			feedback = strings.TrimSpace(feedback + "\n" + note)
		}
		if _, err = SetSourceTx(tx, Change{Item: item, StudentID: student, Evaluation: *g.PublishedEvaluationStatus, Score: score, Assessment: g.PublishedAssessmentValue, Feedback: feedback, ActorID: actor.User.ID, Publish: true, At: at, GradedAt: g.GradedAt, Reason: note}); err != nil {
			return err
		}
	}
	if co := source.comment; co != nil && co.PublishedComment != nil && *co.PublishedComment != "" {
		var existing Comment
		err := tx.Where("gradebook_id=? AND student_id=?", b.ID, student).Take(&existing).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if existing.ID == uuid.Nil {
			existing = Comment{ID: uuid.New(), GradebookID: b.ID, StudentID: student}
		}
		existing.Comment, existing.PublishedComment, existing.PublishedAt = *co.PublishedComment, co.PublishedComment, &at
		existing.UpdatedByID, existing.UpdatedAt = actor.User.ID, at
		if err = tx.Save(&existing).Error; err != nil {
			return err
		}
	}
	return s.audit(tx, b, nil, actor, "TRANSFER_MARKS_COPIED", note, nil, map[string]any{"studentId": student, "sourceGradebookId": source.book.ID})
}
