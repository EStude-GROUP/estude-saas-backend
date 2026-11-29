package reporting

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/exams"
	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
)

func f(v float64) *float64 { return &v }

func TestTeacherOverviewSummarizesWorkAndResults(t *testing.T) {
	now := time.Date(2026, 11, 27, 8, 0, 0, 0, time.UTC)
	class, subject := uuid.New(), uuid.New()
	closing := overviewExam{ID: uuid.New(), Title: "Kiểm tra 15 phút", ClassID: class, SubjectID: subject, ClassName: "12A1", SubjectName: "Toán", TotalPoints: 10, EndsAt: now.Add(24 * time.Hour)}
	done := overviewExam{ID: uuid.New(), Title: "Giữa kỳ", ClassID: class, SubjectID: subject, ClassName: "12A1", SubjectName: "Toán", TotalPoints: 10, PassingMark: f(6), EndsAt: now.Add(-48 * time.Hour)}
	far := overviewExam{ID: uuid.New(), Title: "Cuối kỳ", ClassID: class, SubjectID: subject, ClassName: "12A1", SubjectName: "Toán", TotalPoints: 10, EndsAt: now.Add(30 * 24 * time.Hour)}
	s := make([]uuid.UUID, 6)
	for i := range s {
		s[i] = uuid.New()
	}
	earlier, later := now.Add(-5*time.Hour), now.Add(-1*time.Hour)
	attempts := []overviewAttempt{
		// "Giữa kỳ": scores 9, 7, 5.5, 3 and one essay still ungraded.
		{ExamID: done.ID, StudentID: s[0], Status: "SUBMITTED", GradingStatus: "FINALIZED", Score: f(9), MaxScore: 10},
		{ExamID: done.ID, StudentID: s[1], Status: "SUBMITTED", GradingStatus: "FINALIZED", Score: f(7), MaxScore: 10},
		{ExamID: done.ID, StudentID: s[2], Status: "SUBMITTED", GradingStatus: "FINALIZED", Score: f(5.5), MaxScore: 10},
		{ExamID: done.ID, StudentID: s[3], Status: "SUBMITTED", GradingStatus: "FINALIZED", Score: f(3), MaxScore: 10},
		// A second, better attempt by student 3 counts instead of the first.
		{ExamID: done.ID, StudentID: s[3], Status: "SUBMITTED", GradingStatus: "FINALIZED", Score: f(6.5), MaxScore: 10},
		{ExamID: done.ID, StudentID: s[4], Status: "SUBMITTED", GradingStatus: "PARTIAL", SubmittedAt: &earlier, MaxScore: 10},
		{ExamID: closing.ID, StudentID: s[0], Status: "SUBMITTED", GradingStatus: "PARTIAL", SubmittedAt: &later, MaxScore: 10},
		{ExamID: closing.ID, StudentID: s[1], Status: "IN_PROGRESS", GradingStatus: "PARTIAL", MaxScore: 10},
	}
	var recipients []overviewRecipient
	for _, id := range []uuid.UUID{closing.ID, done.ID, far.ID} {
		for _, st := range s[:5] {
			recipients = append(recipients, overviewRecipient{ExamID: id, StudentID: st})
		}
	}
	got := buildTeacherOverview(now, overviewInputs{Exams: []overviewExam{closing, done, far}, Attempts: attempts, Recipients: recipients, OpenSupport: 3})

	if got.ToGradeTotal != 2 || len(got.ToGrade) != 2 || got.ToGrade[0].ExamID != done.ID || got.ToGrade[0].Pending != 1 {
		t.Fatalf("to grade = %+v (total %d); the longest-waiting submission comes first", got.ToGrade, got.ToGradeTotal)
	}
	if len(got.ClosingSoon) != 1 || got.ClosingSoon[0].ExamID != closing.ID || got.ClosingSoon[0].Submitted != 1 || got.ClosingSoon[0].NotDone != 4 {
		t.Fatalf("closing soon = %+v: only the exam ending within 72 hours, 1 of 5 handed in", got.ClosingSoon)
	}
	if got.OpenSupport != 3 {
		t.Fatalf("open support = %d", got.OpenSupport)
	}
	if len(got.Groups) != 1 {
		t.Fatalf("groups = %+v", got.Groups)
	}
	g := got.Groups[0]
	if g.Exams != 3 || g.Students != 5 || g.Graded != 4 {
		t.Fatalf("group counts %+v: 3 exams, 5 students, 4 graded results", g)
	}
	// (9 + 7 + 5.5 + 6.5) / 4 = 7.0
	if g.Average == nil || *g.Average != 7 {
		t.Fatalf("average = %v, want 7", g.Average)
	}
	// Pass mark 6/10: 9, 7, 6.5 pass; 5.5 does not.
	if g.PassRate == nil || *g.PassRate != 0.75 {
		t.Fatalf("pass rate = %v, want 0.75", g.PassRate)
	}
	if g.Distribution != (Distribution{Excellent: 1, Good: 2, Average: 1, Weak: 0}) {
		t.Fatalf("distribution = %+v", g.Distribution)
	}
	if len(g.Recent) != 1 || g.Recent[0].Title != "Giữa kỳ" || g.Recent[0].Graded != 4 {
		t.Fatalf("recent = %+v: only exams with results are charted", g.Recent)
	}
}

func TestTeacherOverviewDefaultsPassMarkAndHandlesNoData(t *testing.T) {
	now := time.Now().UTC()
	empty := buildTeacherOverview(now, overviewInputs{})
	if len(empty.Groups) != 0 || empty.ToGradeTotal != 0 || empty.ToGrade == nil || empty.ClosingSoon == nil || empty.Attention == nil || empty.HardQuestions == nil || empty.EasyQuestions == nil {
		t.Fatalf("empty overview must have empty lists, not nil: %+v", empty)
	}
	class, subject, student := uuid.New(), uuid.New(), uuid.New()
	exam := overviewExam{ID: uuid.New(), ClassID: class, SubjectID: subject, TotalPoints: 10, EndsAt: now.Add(-time.Hour)}
	got := buildTeacherOverview(now, overviewInputs{Exams: []overviewExam{exam},
		Attempts:   []overviewAttempt{{ExamID: exam.ID, StudentID: student, Status: "SUBMITTED", GradingStatus: "FINALIZED", Score: f(5), MaxScore: 10}},
		Recipients: []overviewRecipient{{ExamID: exam.ID, StudentID: student}}})
	if got.Groups[0].PassRate == nil || *got.Groups[0].PassRate != 1 {
		t.Fatalf("5/10 must pass when no pass mark is set: %+v", got.Groups[0])
	}
	// A score above the maximum is corrupt data and must not skew the average.
	bad := buildTeacherOverview(now, overviewInputs{Exams: []overviewExam{exam},
		Attempts: []overviewAttempt{{ExamID: exam.ID, StudentID: student, Status: "SUBMITTED", GradingStatus: "FINALIZED", Score: f(11), MaxScore: 10}}})
	if bad.Groups[0].Average != nil || bad.Groups[0].Graded != 0 {
		t.Fatalf("invalid score counted: %+v", bad.Groups[0])
	}
}

func TestStudentsNeedingAttention(t *testing.T) {
	now := time.Date(2026, 11, 27, 8, 0, 0, 0, time.UTC)
	class, subject := uuid.New(), uuid.New()
	var examList []overviewExam
	for i := 0; i < 4; i++ {
		examList = append(examList, overviewExam{ID: uuid.New(), Title: "Bài", ClassID: class, SubjectID: subject, ClassName: "12A1", SubjectName: "Toán", TotalPoints: 10, EndsAt: now.Add(time.Duration(-(4-i)*24) * time.Hour)})
	}
	falling, skipper, steady, absent, slight := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	var recipients []overviewRecipient
	for _, st := range []struct {
		id   uuid.UUID
		name string
	}{{falling, "An"}, {skipper, "Bình"}, {steady, "Cường"}, {absent, "Dung"}, {slight, "Em"}} {
		for _, ex := range examList {
			recipients = append(recipients, overviewRecipient{ExamID: ex.ID, StudentID: st.id, StudentName: st.name, StudentCode: "HS-" + st.name})
		}
	}
	score := func(ex overviewExam, st uuid.UUID, v float64) overviewAttempt {
		return overviewAttempt{ExamID: ex.ID, StudentID: st, Status: "SUBMITTED", GradingStatus: "FINALIZED", Score: f(v), MaxScore: 10}
	}
	var attempts []overviewAttempt
	// An: 9, 8, 7, 5 falls steadily. Em: 8, 7.5, 7.2 falls but by less than 1.5. Cường is steady.
	for i, v := range []float64{9, 8, 7, 5} {
		attempts = append(attempts, score(examList[i], falling, v))
	}
	for i, v := range []float64{8, 7.5, 7.2} {
		attempts = append(attempts, score(examList[i+1], slight, v))
	}
	for i := 0; i < 4; i++ {
		attempts = append(attempts, score(examList[i], steady, 7), score(examList[i], absent, 8))
	}
	// Bình handed in only the first of four ended exams.
	attempts = append(attempts, score(examList[0], skipper, 6))
	got := studentAlerts(now, overviewInputs{Exams: examList, Attempts: attempts, Recipients: recipients, AbsenceLimit: 3,
		Absences: []overviewAbsence{{StudentID: absent, Name: "Dung", Count: 4}, {StudentID: steady, Name: "Cường", Count: 2}, {StudentID: falling, Name: "An", Count: 5}}})
	if len(got) != 3 {
		t.Fatalf("alerts = %+v, want An, Bình and Dung only", got)
	}
	if got[0].Name != "An" || len(got[0].Reasons) != 2 || got[0].Reasons[0].Kind != "ABSENT" || got[0].Reasons[1].Kind != "DECLINING" {
		t.Fatalf("An has two reasons and comes first: %+v", got[0])
	}
	if got[0].Reasons[1].Detail != "Điểm giảm liên tiếp: 8 → 7 → 5" {
		t.Fatalf("decline detail = %q (the last three results)", got[0].Reasons[1].Detail)
	}
	if got[1].Name != "Bình" || got[1].Reasons[0].Kind != "MISSED" || got[1].Reasons[0].Detail != "Chưa nộp 3/4 bài đã kết thúc" {
		t.Fatalf("Bình = %+v", got[1])
	}
	if got[2].Name != "Dung" || got[2].Reasons[0].Kind != "ABSENT" || got[2].ClassName != "12A1" {
		t.Fatalf("Dung = %+v", got[2])
	}
}

func TestQuestionInsightsNeedEnoughStudents(t *testing.T) {
	q := func(correct, total int, wrong string, count int) exams.QuestionOutcome {
		return exams.QuestionOutcome{QuestionID: uuid.New(), Content: "Nội dung", Type: "SINGLE_CHOICE", Opportunities: total, Correct: correct, Exams: 2, WrongOptionLabel: wrong, WrongOptionCount: count}
	}
	hard, easy := questionInsights([]exams.QuestionOutcome{
		q(2, 20, "C", 12), // 10 %: too difficult
		q(8, 20, "B", 6),  // 40 %: often wrong
		q(19, 20, "", 0),  // 95 %: too easy
		q(1, 5, "A", 3),   // too few students to say anything
		q(14, 20, "D", 3), // 70 %: normal
		q(18, 20, "B", 1), // exactly 90 %: not "too easy" yet
	}, questionListLimit)
	if len(hard) != 2 || hard[0].Flag != "TOO_DIFFICULT" || hard[1].Flag != "OFTEN_WRONG" {
		t.Fatalf("hard = %+v: hardest first, normal and small samples left out", hard)
	}
	if hard[0].WrongChoice == nil || hard[0].WrongChoice.Label != "C" || hard[0].WrongChoice.Share != 0.6 {
		t.Fatalf("most chosen wrong answer = %+v, want C picked by 60%%", hard[0].WrongChoice)
	}
	if len(easy) != 1 || easy[0].Flag != "TOO_EASY" || easy[0].Accuracy != 0.95 || easy[0].WrongChoice != nil {
		t.Fatalf("easy = %+v", easy)
	}
}

func TestExportedWorkbookHasTheFourReports(t *testing.T) {
	now := time.Date(2026, 11, 27, 8, 0, 0, 0, time.UTC)
	class, subject, student, quiet := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	ex := overviewExam{ID: uuid.New(), Title: "=HYPERLINK(\"http://x\")", ClassID: class, SubjectID: subject, ClassName: "12A1", SubjectName: "Toán", TotalPoints: 10, EndsAt: now.Add(-24 * time.Hour)}
	in := overviewInputs{Exams: []overviewExam{ex},
		Attempts:   []overviewAttempt{{ExamID: ex.ID, StudentID: student, Status: "SUBMITTED", GradingStatus: "FINALIZED", Score: f(8.5), MaxScore: 10}},
		Recipients: []overviewRecipient{{ExamID: ex.ID, StudentID: student, StudentName: "=1+1", StudentCode: "HS1"}, {ExamID: ex.ID, StudentID: quiet, StudentName: "Bình", StudentCode: "HS2"}},
		Outcomes:   []exams.QuestionOutcome{{QuestionID: uuid.New(), Content: "Câu khó", Type: "SINGLE_CHOICE", Opportunities: 12, Correct: 2, Exams: 1, WrongOptionLabel: "B", WrongOptionCount: 6}}}
	data, e := buildTeacherWorkbook(now, "Cô Trang", in)
	if e != nil {
		t.Fatal(e)
	}
	book, e := excelize.OpenReader(bytes.NewReader(data))
	if e != nil {
		t.Fatal(e)
	}
	defer book.Close()
	want := []string{"Tổng quan", "Bảng điểm", "Học sinh cần chú ý", "Phân tích câu hỏi", "Thông tin"}
	if got := book.GetSheetList(); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("sheets = %v, want %v", got, want)
	}
	rows, _ := book.GetRows("Bảng điểm")
	if len(rows) != 3 || rows[1][1] != "=1+1" || rows[1][6] != "8.5" || rows[1][7] != "Đạt" || rows[2][7] != "Chưa nộp" {
		t.Fatalf("grade sheet = %v", rows)
	}
	for _, name := range []string{"Bảng điểm"} {
		for _, cell := range []string{"B2", "E2"} {
			if formula, _ := book.GetCellFormula(name, cell); formula != "" {
				t.Fatalf("%s!%s became a formula %q", name, cell, formula)
			}
		}
	}
	questions, _ := book.GetRows("Phân tích câu hỏi")
	if len(questions) != 2 || questions[1][0] != "Hay làm sai" || !strings.Contains(questions[1][4], "B") || !strings.Contains(questions[1][5], "Quá khó") {
		t.Fatalf("question sheet = %v", questions)
	}
	summary, _ := book.GetRows("Tổng quan")
	if len(summary) != 2 || summary[1][0] != "Toán" || summary[1][5] != "8.5" {
		t.Fatalf("summary sheet = %v", summary)
	}
}
