package gradebook

import (
	"context"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"math"
	"time"
)

var purposes = []string{"REGULAR", "PRACTICE", "MOCK_MIDTERM", "MOCK_FINAL", "LEGACY_REVIEW"}

func summaries(items []Item, grades []Grade, student uuid.UUID, mode string) []map[string]any {
	out := []map[string]any{}
	for _, purpose := range purposes {
		pub, count, pass, fail := 0, 0, 0, 0
		sum := 0.0
		for _, i := range items {
			if i.ResultChannel == "OFFICIAL" {
				continue
			}
			p := i.AssessmentPurpose
			if !validPurpose(p) {
				p = "LEGACY_REVIEW"
			}
			if p != purpose {
				continue
			}
			for _, g := range grades {
				if g.StudentID != student || g.GradeItemID != i.ID || g.PublishedAt == nil {
					continue
				}
				pub++
				if g.PublishedEvaluationStatus != nil && *g.PublishedEvaluationStatus == "GRADED" {
					if g.PublishedRawScore != nil && ValidScore(*g.PublishedRawScore, g.MaxScoreSnapshot) {
						sum += *g.PublishedRawScore / g.MaxScoreSnapshot * 10
						count++
					}
					if g.PublishedAssessmentValue != nil {
						if *g.PublishedAssessmentValue == "PASS" {
							pass++
						} else {
							fail++
						}
					}
				}
			}
		}
		avg := publishedAverage(sum, count)
		out = append(out, map[string]any{"purpose": purpose, "publishedCount": pub, "scoredCount": count, "average": avg, "passCount": pass, "failCount": fail})
	}
	return out
}

type ReportQuery struct {
	AcademicYearID, ClassID, SubjectID, TermID uuid.UUID
	Page, PageSize                             int
	all                                        bool
}

func (s *Service) StudentReport(ctx context.Context, t tenancy.Tenant, p identity.Principal, student uuid.UUID, query ReportQuery, internal bool) (map[string]any, error) {
	var out map[string]any
	e := s.within(ctx, t, p, "learning.read children.read student_reports.read", func(tx *gorm.DB, p identity.Principal) error {
		h, e := academic.StudentGradeHistoryTx(tx, p, student)
		if e != nil {
			return e
		}
		if internal {
			out, e = s.internalTx(tx, h, student, query)
			return e
		}
		out, e = s.officialTx(tx, h, student)
		return e
	})
	return out, e
}
func (s *Service) officialTx(tx *gorm.DB, h academic.StudentHistory, student uuid.UUID) (map[string]any, error) {
	results := []map[string]any{}
	for _, c := range h.Classes {
		subIDs := map[uuid.UUID]bool{}
		var books []Book
		if e := tx.Where("class_id=? AND (course_offering_id IS NULL OR EXISTS(SELECT 1 FROM course_enrollments e WHERE e.course_offering_id=gradebooks.course_offering_id AND e.student_id=?))", c.ID, student).Order("created_at,id").Find(&books).Error; e != nil {
			return nil, e
		}
		for _, b := range books {
			if h.Allows(c.ID, b.SubjectID) {
				subIDs[b.SubjectID] = true
			}
		}
		for _, a := range h.Assignments {
			if a.ClassID == c.ID && h.Allows(c.ID, a.SubjectID) {
				subIDs[a.SubjectID] = true
			}
		}
		subjects := []map[string]any{}
		annuals := []Outcome{}
		termOutcomes := map[uuid.UUID][]Outcome{}
		for _, subject := range h.Subjects {
			if !subIDs[subject.ID] {
				continue
			}
			semesters := []map[string]any{}
			first, second := Outcome{}, Outcome{}
			mode1, mode2 := "", ""
			for _, term := range h.Terms {
				if term.AcademicYearID != c.AcademicYearID {
					continue
				}
				var b *Book
				for i := range books {
					if books[i].SubjectID == subject.ID && books[i].TermID == term.ID {
						b = &books[i]
					}
				}
				var marks *Marks
				var policy *Policy
				comment := ""
				var updated *time.Time
				itemViews := []map[string]any{}
				o := Outcome{}
				if b != nil {
					policy = &b.Policy
					items, maps, grades, comments, e := readBookParts(tx, b.ID)
					if e != nil {
						return nil, e
					}
					if len(maps) > 0 {
						v := project(*b, items, maps, grades, student)
						marks = &v
					}
					for _, co := range comments {
						if co.StudentID == student {
							if co.PublishedComment != nil {
								comment = *co.PublishedComment
								updated = co.PublishedAt
							}
						}
					}
					for _, i := range items {
						mapped := false
						for _, mapping := range maps {
							mapped = mapped || mapping.GradeItemID == i.ID
						}
						if !mapped {
							continue
						}
						for _, g := range grades {
							if g.StudentID != student || g.GradeItemID != i.ID || g.PublishedAt == nil {
								continue
							}
							slot := ""
							for _, m := range maps {
								if m.GradeItemID == i.ID {
									slot = m.SlotKey
								}
							}
							v := map[string]any{"id": i.ID, "title": i.Title, "sourceType": i.SourceType, "sourceId": i.SourceID, "maxScore": i.MaxScore, "status": i.Status, "officialSlot": nil, "evaluationStatus": g.PublishedEvaluationStatus, "publicationStatus": "PUBLISHED", "score": g.PublishedRawScore, "assessment": g.PublishedAssessmentValue, "sourceAttemptId": g.PublishedSourceAttemptID, "publishedAt": g.PublishedAt}
							if slot != "" {
								v["officialSlot"] = slot
							}
							if i.SourceID == uuid.Nil {
								v["sourceId"] = nil
							}
							itemViews = append(itemViews, v)
						}
					}
					o = Semester(b.Policy, marks)
					if term.DisplayOrder == 1 {
						mode1 = b.AssessmentMode
					} else if term.DisplayOrder == 2 {
						mode2 = b.AssessmentMode
					}
				}
				if term.DisplayOrder == 1 {
					first = o
				} else if term.DisplayOrder == 2 {
					second = o
				}
				termOutcomes[term.ID] = append(termOutcomes[term.ID], o)
				semesters = append(semesters, map[string]any{"termId": term.ID, "displayOrder": term.DisplayOrder, "policy": policy, "marks": marks, "comment": comment, "updatedAt": updated, "items": itemViews, "outcome": o})
			}
			annual := Outcome{}
			if mode2 == "COMMENT" || mode1 != "" && mode1 == mode2 {
				annual = Annual(mode2, first, second)
			}
			annuals = append(annuals, annual)
			subjects = append(subjects, map[string]any{"subjectId": subject.ID, "subjectName": subjectName(subject), "subjectCode": subject.Code, "semesters": semesters, "annual": annual})
		}
		levels := []map[string]any{}
		for _, term := range h.Terms {
			if term.AcademicYearID == c.AcademicYearID {
				v := jsonMap(LearningLevel(termOutcomes[term.ID]))
				v["termId"] = term.ID
				levels = append(levels, v)
			}
		}
		results = append(results, map[string]any{"classId": c.ID, "academicYearId": c.AcademicYearID, "subjects": subjects, "annualLevel": LearningLevel(annuals), "semesterLevels": levels})
	}
	return map[string]any{"years": h.Years, "terms": h.Terms, "classes": h.Classes, "results": results}, nil
}
func subjectName(s academic.Subject) string {
	if s.VietnameseName != "" {
		return s.VietnameseName
	}
	return s.Name
}
func (s *Service) internalTx(tx *gorm.DB, h academic.StudentHistory, student uuid.UUID, q ReportQuery) (map[string]any, error) {
	if q.Page == 0 {
		q.Page = 1
	}
	if q.PageSize == 0 {
		q.PageSize = 20
	}
	if q.Page < 1 || q.PageSize < 1 || q.PageSize > 100 && !q.all {
		return nil, invalid("Phân trang không hợp lệ")
	}
	valid := func(id uuid.UUID, rows []uuid.UUID) bool {
		if id == uuid.Nil {
			return true
		}
		for _, v := range rows {
			if id == v {
				return true
			}
		}
		return false
	}
	yearIDs, classIDs, termIDs, subjectIDs := []uuid.UUID{}, []uuid.UUID{}, []uuid.UUID{}, []uuid.UUID{}
	for _, v := range h.Years {
		yearIDs = append(yearIDs, v.ID)
	}
	for _, v := range h.Classes {
		if q.AcademicYearID == uuid.Nil || v.AcademicYearID == q.AcademicYearID {
			classIDs = append(classIDs, v.ID)
		}
	}
	for _, v := range h.Terms {
		if q.AcademicYearID != uuid.Nil && v.AcademicYearID != q.AcademicYearID {
			continue
		}
		if q.ClassID != uuid.Nil {
			ok := false
			for _, c := range h.Classes {
				ok = ok || c.ID == q.ClassID && c.AcademicYearID == v.AcademicYearID
			}
			if !ok {
				continue
			}
		}
		termIDs = append(termIDs, v.ID)
	}
	allItems := []Item{}
	if len(classIDs) > 0 {
		if e := tx.Where("class_id IN ?", classIDs).Order("created_at DESC,id DESC").Find(&allItems).Error; e != nil {
			return nil, e
		}
	}
	scopedItems := []Item{}
	subSeen := map[uuid.UUID]bool{}
	for _, i := range allItems {
		if i.ResultChannel == "OFFICIAL" {
			continue
		}
		if !h.Allows(i.ClassID, i.SubjectID) {
			continue
		}
		scopedItems = append(scopedItems, i)
		subSeen[i.SubjectID] = true
	}
	for _, a := range h.Assignments {
		if h.Allows(a.ClassID, a.SubjectID) {
			subSeen[a.SubjectID] = true
		}
	}
	subjects := []map[string]any{}
	for _, sub := range h.Subjects {
		if subSeen[sub.ID] {
			subjectIDs = append(subjectIDs, sub.ID)
			subjects = append(subjects, map[string]any{"id": sub.ID, "name": subjectName(sub)})
		}
	}
	if !valid(q.AcademicYearID, yearIDs) || !valid(q.ClassID, classIDs) || !valid(q.TermID, termIDs) || !valid(q.SubjectID, subjectIDs) {
		return nil, invalid("Bộ lọc ngoài phạm vi lịch sử học sinh")
	}
	activities := []map[string]any{}
	unclassified := 0
	for _, i := range scopedItems {
		if q.AcademicYearID != uuid.Nil && i.AcademicYearID != q.AcademicYearID || q.ClassID != uuid.Nil && i.ClassID != q.ClassID || q.TermID != uuid.Nil && i.TermID != q.TermID || q.SubjectID != uuid.Nil && i.SubjectID != q.SubjectID {
			continue
		}
		var g Grade
		e := tx.Where("grade_item_id=? AND student_id=? AND published_at IS NOT NULL", i.ID, student).Take(&g).Error
		if e != nil && e != gorm.ErrRecordNotFound {
			return nil, e
		}
		obs := Observation{Applied: g.ID != uuid.Nil, Completed: g.PublishedEvaluationStatus != nil && *g.PublishedEvaluationStatus == "GRADED", Excused: g.PublishedEvaluationStatus != nil && *g.PublishedEvaluationStatus == "EXCUSED"}
		if s.Observe != nil && i.SourceID != uuid.Nil {
			v, e := s.Observe(tx, i, student, time.Now().UTC())
			if e != nil {
				return nil, e
			}
			obs = v
			obs.Applied = obs.Applied || g.ID != uuid.Nil
		}
		if !obs.Applied {
			continue
		}
		mode := "NUMERIC"
		if g.PublishedAssessmentValue != nil {
			mode = "COMMENT"
		}
		ev := "NOT_GRADED"
		if obs.Missing {
			ev = "MISSING"
		}
		if obs.Excused {
			ev = "EXCUSED"
		}
		if g.PublishedEvaluationStatus != nil {
			ev = *g.PublishedEvaluationStatus
		}
		var normalized any
		if g.PublishedRawScore != nil && g.PublishedAt != nil && ev == "GRADED" && ValidScore(*g.PublishedRawScore, g.MaxScoreSnapshot) {
			normalized = *g.PublishedRawScore / g.MaxScoreSnapshot * 10
		}
		purpose := i.AssessmentPurpose
		if !validPurpose(purpose) {
			purpose = "LEGACY_REVIEW"
			unclassified++
		}
		pub := "UNPUBLISHED"
		if g.PublishedAt != nil {
			pub = "PUBLISHED"
		}
		feedback := ""
		if g.PublishedFeedback != nil {
			feedback = *g.PublishedFeedback
		}
		max := i.MaxScore
		if g.MaxScoreSnapshot > 0 {
			max = g.MaxScoreSnapshot
		}
		activities = append(activities, map[string]any{"id": i.ID, "classId": i.ClassID, "subjectId": i.SubjectID, "termId": i.TermID, "academicYearId": i.AcademicYearID, "title": i.Title, "sourceType": i.SourceType, "sourceId": i.SourceID, "assessmentPurpose": purpose, "archived": i.Status == "ARCHIVED", "completed": obs.Completed && !obs.Excused, "excused": obs.Excused, "evaluationStatus": ev, "score": g.PublishedRawScore, "maxScore": max, "assessment": g.PublishedAssessmentValue, "publishedAt": g.PublishedAt, "publicationStatus": pub, "feedback": feedback, "sourceAttemptId": g.PublishedSourceAttemptID, "assessmentMode": mode, "normalizedScore": normalized})
	}
	rows := []map[string]any{}
	for _, c := range h.Classes {
		if q.ClassID != uuid.Nil && q.ClassID != c.ID || q.AcademicYearID != uuid.Nil && q.AcademicYearID != c.AcademicYearID {
			continue
		}
		for _, term := range h.Terms {
			if term.AcademicYearID != c.AcademicYearID || q.TermID != uuid.Nil && q.TermID != term.ID {
				continue
			}
			for _, sub := range h.Subjects {
				if !subSeen[sub.ID] || !h.Allows(c.ID, sub.ID) || q.SubjectID != uuid.Nil && q.SubjectID != sub.ID {
					continue
				}
				exists := false
				for _, i := range scopedItems {
					exists = exists || i.ClassID == c.ID && i.TermID == term.ID && i.SubjectID == sub.ID
				}
				for _, a := range h.Assignments {
					exists = exists || a.ClassID == c.ID && a.SubjectID == sub.ID
				}
				if !exists {
					continue
				}
				assigned, completed, excused := 0, 0, 0
				groupItems := []Item{}
				groupGrades := []Grade{}
				for _, a := range activities {
					if a["classId"] != c.ID || a["subjectId"] != sub.ID || a["termId"] != term.ID {
						continue
					}
					if a["excused"] == true {
						excused++
					} else {
						assigned++
						if a["completed"] == true {
							completed++
						}
					}
					for _, i := range scopedItems {
						if i.ID == a["id"] {
							groupItems = append(groupItems, i)
						}
					}
					g := Grade{GradeItemID: a["id"].(uuid.UUID), StudentID: student, PublishedRawScore: a["score"].(*float64), MaxScoreSnapshot: a["maxScore"].(float64), PublishedAt: a["publishedAt"].(*time.Time), PublishedAssessmentValue: a["assessment"].(*string), PublishedEvaluationStatus: ptr(a["evaluationStatus"].(string))}
					if a["assessmentMode"] == "COMMENT" {
						g.PublishedRawScore = nil
					}
					groupGrades = append(groupGrades, g)
				}
				var percent any
				if assigned > 0 {
					percent = math.Round(float64(completed) * 100 / float64(assigned))
				}
				rows = append(rows, map[string]any{"classId": c.ID, "subjectId": sub.ID, "termId": term.ID, "academicYearId": c.AcademicYearID, "subjectName": subjectName(sub), "assignedCount": assigned, "completedCount": completed, "excusedCount": excused, "completionPercentage": percent, "groups": summaries(groupItems, groupGrades, student, "")})
			}
		}
	}
	total := len(activities)
	start := total
	if q.Page-1 <= total/q.PageSize {
		start = min((q.Page-1)*q.PageSize, total)
	}
	end := min(start+q.PageSize, total)
	return map[string]any{"years": h.Years, "terms": h.Terms, "classes": h.Classes, "subjects": subjects, "rows": rows, "items": activities[start:end], "pagination": map[string]any{"page": q.Page, "pageSize": q.PageSize, "total": total}, "unclassifiedCount": unclassified}, nil
}

// OverviewTx uses the exact published projection of the grade report, without
// applying the HTTP pagination limit to dashboard totals. Caller holds module gates.
func (s *Service) OverviewTx(tx *gorm.DB, p identity.Principal, student uuid.UUID) (academic.StudentHistory, map[string]any, error) {
	h, e := academic.StudentGradeHistoryTx(tx, p, student)
	if e != nil {
		return h, nil, e
	}
	v, e := s.internalTx(tx, h, student, ReportQuery{Page: 1, PageSize: int(^uint(0) >> 1), all: true})
	return h, v, e
}

// PublishedRegularAverage shares the gradebook rounding policy with aggregate
// portals: round once to one decimal on the ten-point scale, then convert.
func PublishedRegularAverage(items []map[string]any) (any, int) {
	sum := 0.
	n := 0
	for _, i := range items {
		if i["assessmentPurpose"] != "REGULAR" || i["evaluationStatus"] != "GRADED" || i["publicationStatus"] != "PUBLISHED" {
			continue
		}
		if score, ok := i["normalizedScore"].(float64); ok {
			sum += score
			n++
		}
	}
	v := publishedAverage(sum, n)
	if v == nil {
		return nil, 0
	}
	return v.(float64) * 10, n
}
func publishedAverage(sum float64, n int) any {
	if n == 0 {
		return nil
	}
	return math.Round(sum/float64(n)*10) / 10
}
