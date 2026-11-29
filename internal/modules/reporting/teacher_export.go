package reporting

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
)

// resultRow is one student on one exam, the line of the exported grade sheet.
type resultRow struct {
	Student, Code, Class, Subject, Exam string
	EndsAt                              time.Time
	Score                               *float64 // out of 10
	Status                              string
}

func buildResultRows(now time.Time, in overviewInputs) []resultRow {
	examByID := map[uuid.UUID]overviewExam{}
	attemptsOf := map[uuid.UUID][]overviewAttempt{}
	for _, ex := range in.Exams {
		examByID[ex.ID] = ex
	}
	for _, a := range in.Attempts {
		attemptsOf[a.ExamID] = append(attemptsOf[a.ExamID], a)
	}
	best := map[uuid.UUID]map[uuid.UUID]float64{}
	for id := range examByID {
		best[id] = bestRatios(attemptsOf[id])
	}
	waiting, handedIn := map[[2]uuid.UUID]bool{}, map[[2]uuid.UUID]bool{}
	for _, a := range in.Attempts {
		if a.Status == "SUBMITTED" {
			handedIn[[2]uuid.UUID{a.ExamID, a.StudentID}] = true
			if a.GradingStatus != "FINALIZED" {
				waiting[[2]uuid.UUID{a.ExamID, a.StudentID}] = true
			}
		}
	}
	rows := make([]resultRow, 0, len(in.Recipients))
	for _, r := range in.Recipients {
		ex, ok := examByID[r.ExamID]
		if !ok {
			continue
		}
		row := resultRow{Student: r.StudentName, Code: r.StudentCode, Class: ex.ClassName, Subject: ex.SubjectName, Exam: ex.Title, EndsAt: ex.EndsAt}
		key := [2]uuid.UUID{r.ExamID, r.StudentID}
		if ratio, ok := best[r.ExamID][r.StudentID]; ok {
			score := rounded2(ratio * 10)
			row.Score = &score
			row.Status = "Chưa đạt"
			if ratio+1e-9 >= ex.passRatio() {
				row.Status = "Đạt"
			}
		} else if waiting[key] {
			row.Status = "Chờ chấm"
		} else if !handedIn[key] && !ex.EndsAt.After(now) {
			row.Status = "Chưa nộp"
		} else {
			row.Status = "Chưa đến hạn"
		}
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		switch {
		case a.Class != b.Class:
			return a.Class < b.Class
		case a.Subject != b.Subject:
			return a.Subject < b.Subject
		case !a.EndsAt.Equal(b.EndsAt):
			return a.EndsAt.Before(b.EndsAt)
		case a.Exam != b.Exam:
			return a.Exam < b.Exam
		}
		return a.Student < b.Student
	})
	return rows
}

var questionAdvice = map[string]string{
	"TOO_DIFFICULT": "Quá khó: dưới 30% học sinh làm đúng. Kiểm tra đáp án và cách diễn đạt, hoặc chuyển sang mức khó hơn.",
	"OFTEN_WRONG":   "Nhiều học sinh làm sai: nên ôn lại nội dung này trên lớp và xem lại đáp án trong ngân hàng câu hỏi.",
	"TOO_EASY":      "Quá dễ: trên 90% học sinh làm đúng. Có thể chuyển sang mức dễ hơn hoặc thay bằng câu phân hóa tốt hơn.",
}

func sheetWriter(book *excelize.File, sheet string, headers []string, widths []float64) (func(values ...any), error) {
	if _, e := book.NewSheet(sheet); e != nil {
		return nil, e
	}
	bold, e := book.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}, Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"#DCEBFF"}}})
	if e != nil {
		return nil, e
	}
	for i, h := range headers {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		if e := book.SetCellStr(sheet, cell, h); e != nil {
			return nil, e
		}
		if e := book.SetCellStyle(sheet, cell, cell, bold); e != nil {
			return nil, e
		}
		col, _ := excelize.ColumnNumberToName(i + 1)
		if i < len(widths) {
			if e := book.SetColWidth(sheet, col, col, widths[i]); e != nil {
				return nil, e
			}
		}
	}
	row := 1
	return func(values ...any) {
		row++
		for i, v := range values {
			cell, _ := excelize.CoordinatesToCellName(i+1, row)
			switch x := v.(type) {
			case float64:
				_ = book.SetCellFloat(sheet, cell, x, -1, 64)
			case int:
				_ = book.SetCellInt(sheet, cell, int64(x))
			case *float64:
				if x != nil {
					_ = book.SetCellFloat(sheet, cell, *x, -1, 64)
				}
			default:
				// Always a string cell: a name or title such as "=1+1" must never become a formula.
				_ = book.SetCellStr(sheet, cell, fmt.Sprint(v))
			}
		}
	}, nil
}

func buildTeacherWorkbook(now time.Time, teacher string, in overviewInputs) ([]byte, error) {
	book := excelize.NewFile()
	defer book.Close()
	overview := buildTeacherOverview(now, in)
	first := book.GetSheetName(0)

	add, e := sheetWriter(book, "Tổng quan", []string{"Môn", "Lớp", "Số học sinh", "Số bài kiểm tra", "Lượt có điểm", "Điểm trung bình (/10)", "Tỉ lệ đạt (%)", "Giỏi (từ 8)", "Khá (6,5 đến dưới 8)", "Trung bình (5 đến dưới 6,5)", "Yếu (dưới 5)"}, []float64{22, 14, 12, 14, 14, 20, 14, 12, 20, 26, 14})
	if e != nil {
		return nil, e
	}
	for _, g := range overview.Groups {
		var pass *float64
		if g.PassRate != nil {
			v := rounded2(*g.PassRate * 100)
			pass = &v
		}
		add(g.SubjectName, g.ClassName, g.Students, g.Exams, g.Graded, g.Average, pass, g.Distribution.Excellent, g.Distribution.Good, g.Distribution.Average, g.Distribution.Weak)
	}

	add, e = sheetWriter(book, "Bảng điểm", []string{"Mã học sinh", "Học sinh", "Lớp", "Môn", "Bài kiểm tra", "Hạn nộp", "Điểm (/10)", "Kết quả"}, []float64{16, 26, 14, 20, 32, 18, 12, 16})
	if e != nil {
		return nil, e
	}
	loc := time.FixedZone("ICT", 7*3600)
	for _, r := range buildResultRows(now, in) {
		add(r.Code, r.Student, r.Class, r.Subject, r.Exam, r.EndsAt.In(loc).Format("02/01/2006 15:04"), r.Score, r.Status)
	}

	add, e = sheetWriter(book, "Học sinh cần chú ý", []string{"Học sinh", "Mã học sinh", "Lớp", "Lý do"}, []float64{26, 16, 14, 80})
	if e != nil {
		return nil, e
	}
	for _, a := range studentAlerts(now, in) {
		parts := make([]string, 0, len(a.Reasons))
		for _, r := range a.Reasons {
			parts = append(parts, r.Detail)
		}
		add(a.Name, a.Code, a.ClassName, strings.Join(parts, "; "))
	}

	add, e = sheetWriter(book, "Phân tích câu hỏi", []string{"Nhóm", "Nội dung câu hỏi", "Số lượt trả lời", "Tỉ lệ đúng (%)", "Đáp án sai hay chọn nhất", "Gợi ý"}, []float64{18, 70, 16, 16, 28, 80})
	if e != nil {
		return nil, e
	}
	hard, easy := questionInsights(in.Outcomes, 100)
	for _, group := range []struct {
		name  string
		items []QuestionInsight
	}{{"Hay làm sai", hard}, {"Quá dễ", easy}} {
		for _, q := range group.items {
			wrong := ""
			if q.WrongChoice != nil {
				wrong = fmt.Sprintf("%s (%d%% học sinh chọn)", q.WrongChoice.Label, int(q.WrongChoice.Share*100+0.5))
			}
			add(group.name, q.Content, q.Answered, rounded2(q.Accuracy*100), wrong, questionAdvice[q.Flag])
		}
	}

	add, e = sheetWriter(book, "Thông tin", []string{"Mục", "Giá trị"}, []float64{24, 60})
	if e != nil {
		return nil, e
	}
	add("Giảng viên", teacher)
	add("Xuất lúc", now.In(loc).Format("02/01/2006 15:04"))
	add("Cách tính điểm", "Lần làm tốt nhất đã chấm xong của mỗi học sinh, thang 10")
	add("Mốc đạt", overview.PassMarkNotice)
	add("Thống kê câu hỏi", fmt.Sprintf("Chỉ gồm câu có ít nhất %d lượt trả lời trong 20 bài gần nhất", questionMinSample))
	if e := book.DeleteSheet(first); e != nil {
		return nil, e
	}
	book.SetActiveSheet(0)
	buf, e := book.WriteToBuffer()
	if e != nil {
		return nil, e
	}
	return buf.Bytes(), nil
}

// ExportTeacherReport is the teacher overview as an Excel workbook: class summaries, the full
// grade sheet, students needing attention and question analysis.
func (s *Service) ExportTeacherReport(ctx context.Context, t tenancy.Tenant, p identity.Principal) ([]byte, error) {
	var data []byte
	e := s.within(ctx, t, p, "dashboard.read", func(tx *gorm.DB, p identity.Principal) error {
		if p.User.Role != "TEACHER" {
			return identity.ErrForbidden
		}
		in, e := loadTeacherInputs(tx, p)
		if e != nil {
			return e
		}
		data, e = buildTeacherWorkbook(time.Now().UTC(), p.User.FullName, in)
		return e
	})
	return data, e
}
