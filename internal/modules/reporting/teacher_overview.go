package reporting

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/exams"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	closingSoonWindow = 72 * time.Hour
	overviewListLimit = 5
	recentExamPoints  = 6
	defaultPassRatio  = 0.5

	// A student is flagged when the last three results fall steadily by at least this many points.
	decliningDrop = 1.5
	// ...or when this many ended exams were never handed in.
	missedExams = 2
	// Question statistics need enough students to mean something.
	questionMinSample   = 10
	questionListLimit   = 5
	hardAccuracy        = 0.5
	veryHardAccuracy    = 0.3
	easyAccuracy        = 0.9
	attentionListLimit  = 8
	defaultAbsenceLimit = 3
)

// The Vietnamese grading bands on a 10-point scale.
const (
	excellentFrom = 8.0
	goodFrom      = 6.5
	averageFrom   = 5.0
)

type GradeItem struct {
	ExamID      uuid.UUID `json:"examId"`
	Title       string    `json:"title"`
	ClassName   string    `json:"className"`
	SubjectName string    `json:"subjectName"`
	Pending     int       `json:"pending"`
	OldestAt    time.Time `json:"oldestAt"`
}

type ClosingItem struct {
	ExamID      uuid.UUID `json:"examId"`
	Title       string    `json:"title"`
	ClassName   string    `json:"className"`
	SubjectName string    `json:"subjectName"`
	EndsAt      time.Time `json:"endsAt"`
	Recipients  int       `json:"recipients"`
	Submitted   int       `json:"submitted"`
	NotDone     int       `json:"notDone"`
}

type Distribution struct {
	Excellent int `json:"excellent"`
	Good      int `json:"good"`
	Average   int `json:"average"`
	Weak      int `json:"weak"`
}

type ExamPoint struct {
	ExamID     uuid.UUID `json:"examId"`
	Title      string    `json:"title"`
	EndsAt     time.Time `json:"endsAt"`
	Average    *float64  `json:"average"`
	PassRate   *float64  `json:"passRate"`
	Graded     int       `json:"graded"`
	Recipients int       `json:"recipients"`
}

type GroupStat struct {
	ClassID      uuid.UUID    `json:"classId"`
	SubjectID    uuid.UUID    `json:"subjectId"`
	ClassName    string       `json:"className"`
	SubjectName  string       `json:"subjectName"`
	Students     int          `json:"students"`
	Exams        int          `json:"exams"`
	Graded       int          `json:"graded"`
	Average      *float64     `json:"average"`
	PassRate     *float64     `json:"passRate"`
	Distribution Distribution `json:"distribution"`
	Recent       []ExamPoint  `json:"recent"`
}

// AlertReason is one reason a student needs attention; Kind is DECLINING, MISSED or ABSENT.
type AlertReason struct {
	Kind   string `json:"kind"`
	Detail string `json:"detail"`
}

type StudentAlert struct {
	StudentID uuid.UUID     `json:"studentId"`
	Name      string        `json:"name"`
	Code      string        `json:"code"`
	ClassName string        `json:"className"`
	Reasons   []AlertReason `json:"reasons"`
}

type WrongChoice struct {
	Label string  `json:"label"`
	Share float64 `json:"share"`
}

// QuestionInsight describes a bank question the class finds too hard or too easy.
type QuestionInsight struct {
	QuestionID  uuid.UUID    `json:"questionId"`
	Content     string       `json:"content"`
	Type        string       `json:"type"`
	Answered    int          `json:"answered"`
	Accuracy    float64      `json:"accuracy"`
	Exams       int          `json:"exams"`
	Flag        string       `json:"flag"`
	WrongChoice *WrongChoice `json:"wrongChoice"`
}

// TeacherOverview is the teacher home page: what needs doing now, and how each class is doing.
type TeacherOverview struct {
	GeneratedAt    time.Time         `json:"generatedAt"`
	ToGradeTotal   int               `json:"toGradeTotal"`
	ToGrade        []GradeItem       `json:"toGrade"`
	ClosingSoon    []ClosingItem     `json:"closingSoon"`
	OpenSupport    int               `json:"openSupport"`
	Groups         []GroupStat       `json:"groups"`
	AttentionTotal int               `json:"attentionTotal"`
	Attention      []StudentAlert    `json:"attention"`
	HardQuestions  []QuestionInsight `json:"hardQuestions"`
	EasyQuestions  []QuestionInsight `json:"easyQuestions"`
	PassMarkNotice string            `json:"passMarkNotice"`
}

type overviewExam struct {
	ID          uuid.UUID
	Title       string
	ClassID     uuid.UUID
	SubjectID   uuid.UUID
	ClassName   string
	SubjectName string
	TotalPoints float64
	PassingMark *float64
	EndsAt      time.Time
}

type overviewAttempt struct {
	ExamID        uuid.UUID
	StudentID     uuid.UUID
	Status        string
	GradingStatus string
	SubmittedAt   *time.Time
	Score         *float64
	MaxScore      float64
}

type overviewRecipient struct {
	ExamID      uuid.UUID
	StudentID   uuid.UUID
	StudentName string
	StudentCode string
}

// overviewAbsence is how many finalized sessions a student was marked ABSENT in.
type overviewAbsence struct {
	StudentID uuid.UUID
	Name      string
	Count     int
}

// overviewInputs is everything the summary is built from; building is pure so it can be tested.
type overviewInputs struct {
	Exams        []overviewExam
	Attempts     []overviewAttempt
	Recipients   []overviewRecipient
	Absences     []overviewAbsence
	AbsenceLimit int
	Outcomes     []exams.QuestionOutcome
	OpenSupport  int
}

func rounded2(v float64) float64 { return math.Round(v*100) / 100 }

func ptr(v float64) *float64 { v = rounded2(v); return &v }

// passRatio is the share of the maximum score that counts as a pass for an exam.
func (e overviewExam) passRatio() float64 {
	if e.PassingMark != nil && e.TotalPoints > 0 {
		return *e.PassingMark / e.TotalPoints
	}
	return defaultPassRatio
}

// bestRatios is each student's best finalized result on one exam (score / max score).
func bestRatios(attempts []overviewAttempt) map[uuid.UUID]float64 {
	best := map[uuid.UUID]float64{}
	for _, a := range attempts {
		if a.Status != "SUBMITTED" || a.GradingStatus != "FINALIZED" || a.Score == nil || a.MaxScore <= 0 || *a.Score < 0 || *a.Score > a.MaxScore {
			continue
		}
		ratio := *a.Score / a.MaxScore
		if cur, ok := best[a.StudentID]; !ok || ratio > cur {
			best[a.StudentID] = ratio
		}
	}
	return best
}

func addToBand(d *Distribution, scoreOutOfTen float64) {
	switch {
	case scoreOutOfTen >= excellentFrom:
		d.Excellent++
	case scoreOutOfTen >= goodFrom:
		d.Good++
	case scoreOutOfTen >= averageFrom:
		d.Average++
	default:
		d.Weak++
	}
}

// buildTeacherOverview is pure so it can be tested without a database.
func buildTeacherOverview(now time.Time, in overviewInputs) TeacherOverview {
	examList, attempts, recipients, openSupport := in.Exams, in.Attempts, in.Recipients, in.OpenSupport
	out := TeacherOverview{GeneratedAt: now, ToGrade: []GradeItem{}, ClosingSoon: []ClosingItem{}, Groups: []GroupStat{}, Attention: []StudentAlert{}, HardQuestions: []QuestionInsight{}, EasyQuestions: []QuestionInsight{}, OpenSupport: openSupport,
		PassMarkNotice: "Đạt: từ điểm đạt của bài kiểm tra, mặc định 5/10 nếu chưa đặt."}
	byExam := map[uuid.UUID][]overviewAttempt{}
	for _, a := range attempts {
		byExam[a.ExamID] = append(byExam[a.ExamID], a)
	}
	recipientsOf := map[uuid.UUID]map[uuid.UUID]bool{}
	for _, r := range recipients {
		if recipientsOf[r.ExamID] == nil {
			recipientsOf[r.ExamID] = map[uuid.UUID]bool{}
		}
		recipientsOf[r.ExamID][r.StudentID] = true
	}

	type groupKey struct{ class, subject uuid.UUID }
	groups := map[groupKey]*GroupStat{}
	groupStudents := map[groupKey]map[uuid.UUID]bool{}
	groupSum := map[groupKey]float64{}
	groupPassed := map[groupKey]int{}
	var order []groupKey

	for _, ex := range examList {
		own := byExam[ex.ID]
		// 1. Submitted work still waiting for a manual grade.
		pending, oldest := 0, time.Time{}
		submittedBy := map[uuid.UUID]bool{}
		for _, a := range own {
			if a.Status != "SUBMITTED" {
				continue
			}
			submittedBy[a.StudentID] = true
			if a.GradingStatus != "FINALIZED" {
				pending++
				if a.SubmittedAt != nil && (oldest.IsZero() || a.SubmittedAt.Before(oldest)) {
					oldest = *a.SubmittedAt
				}
			}
		}
		if pending > 0 {
			out.ToGradeTotal += pending
			out.ToGrade = append(out.ToGrade, GradeItem{ExamID: ex.ID, Title: ex.Title, ClassName: ex.ClassName, SubjectName: ex.SubjectName, Pending: pending, OldestAt: oldest})
		}
		// 2. Closing soon with students who have not handed in.
		total := len(recipientsOf[ex.ID])
		if ex.EndsAt.After(now) && ex.EndsAt.Sub(now) <= closingSoonWindow {
			done := 0
			for student := range recipientsOf[ex.ID] {
				if submittedBy[student] {
					done++
				}
			}
			if total-done > 0 {
				out.ClosingSoon = append(out.ClosingSoon, ClosingItem{ExamID: ex.ID, Title: ex.Title, ClassName: ex.ClassName, SubjectName: ex.SubjectName, EndsAt: ex.EndsAt, Recipients: total, Submitted: done, NotDone: total - done})
			}
		}
		// 3. Results per class and subject.
		key := groupKey{ex.ClassID, ex.SubjectID}
		g := groups[key]
		if g == nil {
			g = &GroupStat{ClassID: ex.ClassID, SubjectID: ex.SubjectID, ClassName: ex.ClassName, SubjectName: ex.SubjectName, Recent: []ExamPoint{}}
			groups[key] = g
			groupStudents[key] = map[uuid.UUID]bool{}
			order = append(order, key)
		}
		g.Exams++
		for student := range recipientsOf[ex.ID] {
			groupStudents[key][student] = true
		}
		results := bestRatios(own)
		if len(results) == 0 {
			continue
		}
		sum, passed := 0.0, 0
		for _, ratio := range results {
			score := ratio * 10
			sum += score
			groupSum[key] += score
			g.Graded++
			addToBand(&g.Distribution, score)
			if ratio+1e-9 >= ex.passRatio() {
				passed++
				groupPassed[key]++
			}
		}
		g.Recent = append(g.Recent, ExamPoint{ExamID: ex.ID, Title: ex.Title, EndsAt: ex.EndsAt, Average: ptr(sum / float64(len(results))), PassRate: ptr(float64(passed) / float64(len(results))), Graded: len(results), Recipients: total})
	}

	sort.Slice(out.ToGrade, func(i, j int) bool { return out.ToGrade[i].OldestAt.Before(out.ToGrade[j].OldestAt) })
	if len(out.ToGrade) > overviewListLimit {
		out.ToGrade = out.ToGrade[:overviewListLimit]
	}
	sort.Slice(out.ClosingSoon, func(i, j int) bool { return out.ClosingSoon[i].EndsAt.Before(out.ClosingSoon[j].EndsAt) })
	if len(out.ClosingSoon) > overviewListLimit {
		out.ClosingSoon = out.ClosingSoon[:overviewListLimit]
	}
	for _, key := range order {
		g := groups[key]
		g.Students = len(groupStudents[key])
		if g.Graded > 0 {
			g.Average = ptr(groupSum[key] / float64(g.Graded))
			g.PassRate = ptr(float64(groupPassed[key]) / float64(g.Graded))
		}
		sort.Slice(g.Recent, func(i, j int) bool { return g.Recent[i].EndsAt.Before(g.Recent[j].EndsAt) })
		if len(g.Recent) > recentExamPoints {
			g.Recent = g.Recent[len(g.Recent)-recentExamPoints:]
		}
		out.Groups = append(out.Groups, *g)
	}
	sort.Slice(out.Groups, func(i, j int) bool {
		if out.Groups[i].ClassName != out.Groups[j].ClassName {
			return out.Groups[i].ClassName < out.Groups[j].ClassName
		}
		return out.Groups[i].SubjectName < out.Groups[j].SubjectName
	})
	alerts := studentAlerts(now, in)
	out.AttentionTotal = len(alerts)
	out.Attention = alerts
	if len(out.Attention) > attentionListLimit {
		out.Attention = out.Attention[:attentionListLimit]
	}
	out.HardQuestions, out.EasyQuestions = questionInsights(in.Outcomes, questionListLimit)
	return out
}

func fmtScore(v float64) string {
	return strings.Replace(strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", v), "0"), "."), ".", ",", 1)
}

// studentAlerts flags students whose scores keep falling, who skipped ended exams, or who
// were marked absent too often. Students with several reasons come first.
func studentAlerts(now time.Time, in overviewInputs) []StudentAlert {
	type result struct {
		endsAt time.Time
		score  float64
	}
	examByID := map[uuid.UUID]overviewExam{}
	for _, ex := range in.Exams {
		examByID[ex.ID] = ex
	}
	attemptsOf := map[uuid.UUID][]overviewAttempt{}
	submitted := map[[2]uuid.UUID]bool{}
	for _, a := range in.Attempts {
		attemptsOf[a.ExamID] = append(attemptsOf[a.ExamID], a)
		if a.Status == "SUBMITTED" {
			submitted[[2]uuid.UUID{a.ExamID, a.StudentID}] = true
		}
	}
	results := map[uuid.UUID][]result{}
	for _, ex := range in.Exams {
		for student, ratio := range bestRatios(attemptsOf[ex.ID]) {
			results[student] = append(results[student], result{ex.EndsAt, ratio * 10})
		}
	}
	type profile struct {
		name, code, className string
		last                  time.Time
		ended, missed         int
	}
	profiles := map[uuid.UUID]*profile{}
	for _, r := range in.Recipients {
		ex, ok := examByID[r.ExamID]
		if !ok {
			continue
		}
		p := profiles[r.StudentID]
		if p == nil {
			p = &profile{name: r.StudentName, code: r.StudentCode}
			profiles[r.StudentID] = p
		}
		if ex.EndsAt.After(p.last) {
			p.last, p.className = ex.EndsAt, ex.ClassName
		}
		if !ex.EndsAt.After(now) {
			p.ended++
			if !submitted[[2]uuid.UUID{r.ExamID, r.StudentID}] {
				p.missed++
			}
		}
	}
	reasons := map[uuid.UUID][]AlertReason{}
	for student, list := range results {
		sort.Slice(list, func(i, j int) bool { return list[i].endsAt.Before(list[j].endsAt) })
		if len(list) < 3 {
			continue
		}
		a, b, c := list[len(list)-3].score, list[len(list)-2].score, list[len(list)-1].score
		if a > b && b > c && a-c >= decliningDrop {
			reasons[student] = append(reasons[student], AlertReason{"DECLINING", fmt.Sprintf("Điểm giảm liên tiếp: %s → %s → %s", fmtScore(a), fmtScore(b), fmtScore(c))})
		}
	}
	for student, p := range profiles {
		if p.missed >= missedExams {
			reasons[student] = append(reasons[student], AlertReason{"MISSED", fmt.Sprintf("Chưa nộp %d/%d bài đã kết thúc", p.missed, p.ended)})
		}
	}
	limit := in.AbsenceLimit
	if limit < 1 {
		limit = defaultAbsenceLimit
	}
	for _, ab := range in.Absences {
		if ab.Count >= limit {
			reasons[ab.StudentID] = append(reasons[ab.StudentID], AlertReason{"ABSENT", fmt.Sprintf("Vắng %d buổi (ngưỡng cảnh báo %d)", ab.Count, limit)})
			if profiles[ab.StudentID] == nil {
				profiles[ab.StudentID] = &profile{name: ab.Name}
			}
		}
	}
	alerts := make([]StudentAlert, 0, len(reasons))
	for student, rs := range reasons {
		p := profiles[student]
		if p == nil {
			continue
		}
		sort.Slice(rs, func(i, j int) bool { return rs[i].Kind < rs[j].Kind })
		alerts = append(alerts, StudentAlert{StudentID: student, Name: p.name, Code: p.code, ClassName: p.className, Reasons: rs})
	}
	sort.Slice(alerts, func(i, j int) bool {
		if len(alerts[i].Reasons) != len(alerts[j].Reasons) {
			return len(alerts[i].Reasons) > len(alerts[j].Reasons)
		}
		if alerts[i].Name != alerts[j].Name {
			return alerts[i].Name < alerts[j].Name
		}
		return alerts[i].StudentID.String() < alerts[j].StudentID.String()
	})
	return alerts
}

// questionInsights picks the questions most students got wrong and those nearly everyone got right.
func questionInsights(outcomes []exams.QuestionOutcome, limit int) (hard, easy []QuestionInsight) {
	hard, easy = []QuestionInsight{}, []QuestionInsight{}
	for _, o := range outcomes {
		if o.Opportunities < questionMinSample {
			continue
		}
		accuracy := float64(o.Correct) / float64(o.Opportunities)
		content := []rune(o.Content)
		if len(content) > 160 {
			content = append(content[:160], '…')
		}
		item := QuestionInsight{QuestionID: o.QuestionID, Content: string(content), Type: o.Type, Answered: o.Opportunities, Accuracy: math.Round(accuracy*1000) / 1000, Exams: o.Exams}
		if o.WrongOptionLabel != "" && o.WrongOptionCount > 0 {
			item.WrongChoice = &WrongChoice{Label: o.WrongOptionLabel, Share: math.Round(float64(o.WrongOptionCount)/float64(o.Opportunities)*1000) / 1000}
		}
		switch {
		case accuracy < veryHardAccuracy:
			item.Flag = "TOO_DIFFICULT"
			hard = append(hard, item)
		case accuracy < hardAccuracy:
			item.Flag = "OFTEN_WRONG"
			hard = append(hard, item)
		case accuracy > easyAccuracy:
			item.Flag = "TOO_EASY"
			easy = append(easy, item)
		}
	}
	sort.Slice(hard, func(i, j int) bool {
		if hard[i].Accuracy != hard[j].Accuracy {
			return hard[i].Accuracy < hard[j].Accuracy
		}
		return hard[i].Answered > hard[j].Answered
	})
	sort.Slice(easy, func(i, j int) bool {
		if easy[i].Accuracy != easy[j].Accuracy {
			return easy[i].Accuracy > easy[j].Accuracy
		}
		return easy[i].Answered > easy[j].Answered
	})
	if len(hard) > limit {
		hard = hard[:limit]
	}
	if len(easy) > limit {
		easy = easy[:limit]
	}
	return hard, easy
}

// loadTeacherInputs gathers what the teacher overview and its export are built from.
func loadTeacherInputs(tx *gorm.DB, p identity.Principal) (overviewInputs, error) {
	var in overviewInputs
	var rows []exams.Exam
	if e := tx.Where("teacher_id=? AND published AND deleted_at IS NULL AND archived_at IS NULL", p.User.ID).Order("created_at DESC").Limit(300).Find(&rows).Error; e != nil {
		return in, e
	}
	ids := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		in.Exams = append(in.Exams, overviewExam{ID: r.ID, Title: r.Title, ClassID: r.ClassID, SubjectID: r.SubjectID, ClassName: r.ClassName, SubjectName: r.SubjectName, TotalPoints: r.TotalPoints, PassingMark: r.Settings.PassingScore, EndsAt: r.Settings.EndsAt})
		ids = append(ids, r.ID)
	}
	if len(ids) > 0 {
		if e := tx.Table("exam_attempts").Select("exam_id,student_id,status,grading_status,submitted_at,score,max_score").Where("exam_id IN ?", ids).Scan(&in.Attempts).Error; e != nil {
			return in, e
		}
		if e := tx.Table("exam_recipients").Select("exam_id,student_id,student_name,student_code").Where("exam_id IN ?", ids).Scan(&in.Recipients).Error; e != nil {
			return in, e
		}
		// Question statistics read the most recent exams only: snapshots are large.
		recent := append([]overviewExam(nil), in.Exams...)
		sort.Slice(recent, func(i, j int) bool { return recent[i].EndsAt.After(recent[j].EndsAt) })
		if len(recent) > 20 {
			recent = recent[:20]
		}
		recentIDs := make([]uuid.UUID, 0, len(recent))
		for _, ex := range recent {
			recentIDs = append(recentIDs, ex.ID)
		}
		outcomes, e := exams.QuestionOutcomesTx(tx, recentIDs)
		if e != nil {
			return in, e
		}
		in.Outcomes = outcomes
	}
	var support int64
	if e := tx.Table("learning_support_requests").Where("teacher_id=? AND status='OPEN'", p.User.ID).Count(&support).Error; e != nil {
		return in, e
	}
	in.OpenSupport = int(support)
	if e := tx.Raw("SELECT absence_limit FROM report_policies WHERE id='current'").Scan(&in.AbsenceLimit).Error; e != nil {
		return in, e
	}
	if e := tx.Table("attendance_records r").Select("r.student_id AS student_id,max(rc.student_name) AS name,count(*) AS count").
		Joins("JOIN attendance_sessions s ON s.id=r.session_id").
		Joins("JOIN attendance_session_recipients rc ON rc.session_id=r.session_id AND rc.student_id=r.student_id").
		Where("r.teacher_id=? AND r.status='ABSENT' AND s.status='FINALIZED'", p.User.ID).Group("r.student_id").Scan(&in.Absences).Error; e != nil {
		return in, e
	}
	return in, nil
}

// TeacherOverview summarizes the teacher's published exams, attempts, absences and open
// support requests.
func (s *Service) TeacherOverview(ctx context.Context, t tenancy.Tenant, p identity.Principal) (TeacherOverview, error) {
	var out TeacherOverview
	e := s.within(ctx, t, p, "dashboard.read", func(tx *gorm.DB, p identity.Principal) error {
		if p.User.Role != "TEACHER" {
			return identity.ErrForbidden
		}
		in, e := loadTeacherInputs(tx, p)
		if e != nil {
			return e
		}
		out = buildTeacherOverview(time.Now().UTC(), in)
		return nil
	})
	return out, e
}
