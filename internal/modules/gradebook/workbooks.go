package gradebook

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
	"strconv"
	"strings"
)

func columns(b Book) []string {
	a := []string{"Tài khoản", "Họ và tên"}
	for i := 0; i < RegularCount(b.Policy); i++ {
		name := fmt.Sprintf("TX %d", i+1)
		if b.Specialized && i == RegularCount(b.Policy)-1 {
			name = "Chuyên đề"
		}
		a = append(a, name)
	}
	return append(a, "Giữa kỳ", "Cuối kỳ", "Nhận xét")
}
func metadata(b Book) []string {
	return []string{"ESTUDE_GRADEBOOK_V1", b.ID.String(), strconv.FormatInt(b.Revision, 10), b.ClassID.String(), b.SubjectID.String(), b.TermID.String()}
}
func (s *Service) Template(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) ([]byte, error) {
	var out []byte
	e := s.within(ctx, t, p, "teaching.read academic.read", func(tx *gorm.DB, p identity.Principal) error {
		b, e := bookTx(tx, id)
		if e != nil {
			return e
		}
		if _, e = academic.GradebookContextTx(tx, p, b.ClassID, b.SubjectID, b.TermID, "READ"); e != nil {
			return e
		}
		if b.ResultMode == "INTERNAL" {
			return invalid("Bảng nội bộ không dùng mẫu TX/GK/CK")
		}
		view, e := s.viewTx(tx, p, b.Scope)
		if e != nil {
			return e
		}
		f := excelize.NewFile()
		defer f.Close()
		f.SetSheetName("Sheet1", "Bảng điểm")
		cols := columns(b)
		for i, v := range cols {
			cell, _ := excelize.CoordinatesToCellName(i+1, 1)
			if e = f.SetCellStr("Bảng điểm", cell, v); e != nil {
				return e
			}
		}
		items, maps, grades, comments, e := readBookParts(tx, id)
		if e != nil {
			return e
		}
		students := []map[string]any{}
		for _, u := range view["students"].([]map[string]any) {
			if u["isActive"] == true {
				students = append(students, u)
			}
		}
		for row, u := range students {
			student := u["id"].(uuid.UUID)
			m := project(b, items, maps, grades, student)
			vals := []any{u["accountName"], u["fullName"]}
			vals = append(vals, values(m)...)
			comment := ""
			for _, c := range comments {
				if c.StudentID == student {
					comment = c.Comment
				}
			}
			vals = append(vals, comment)
			for col, v := range vals {
				if v == nil {
					continue
				}
				cell, _ := excelize.CoordinatesToCellName(col+1, row+2)
				if str, ok := v.(string); ok {
					if str == "PASS" {
						str = "Đạt"
					} else if str == "FAIL" {
						str = "Chưa đạt"
					}
					e = f.SetCellStr("Bảng điểm", cell, str)
				} else {
					e = f.SetCellValue("Bảng điểm", cell, v)
				}
				if e != nil {
					return e
				}
			}
		}
		if _, e = f.NewSheet("Thông tin sổ điểm"); e != nil {
			return e
		}
		for i, v := range metadata(b) {
			if e = f.SetCellStr("Thông tin sổ điểm", fmt.Sprintf("A%d", i+1), v); e != nil {
				return e
			}
		}
		if e = f.SetSheetVisible("Thông tin sổ điểm", false); e != nil {
			return e
		}
		style, e := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true, Color: "FFFFFF"}, Fill: excelize.Fill{Type: "pattern", Color: []string{"2269EF"}, Pattern: 1}})
		if e != nil {
			return e
		}
		last, _ := excelize.CoordinatesToCellName(len(cols), 1)
		if e = f.SetCellStyle("Bảng điểm", "A1", last, style); e != nil {
			return e
		}
		_ = f.SetColWidth("Bảng điểm", "A", "B", 25)
		_ = f.SetPanes("Bảng điểm", &excelize.Panes{Freeze: true, XSplit: 2, YSplit: 1, TopLeftCell: "C2", ActivePane: "bottomRight"})
		buf, e := f.WriteToBuffer()
		if e == nil {
			out = buf.Bytes()
		}
		return e
	})
	return out, e
}
func (s *Service) Preview(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, name string, data []byte) (map[string]any, error) {
	var out map[string]any
	if !strings.HasSuffix(strings.ToLower(name), ".xlsx") || len(data) == 0 || len(data) > 5<<20 {
		return out, invalid("Cần tệp .xlsx không quá 5 MiB")
	}
	e := s.within(ctx, t, p, "teaching.update academic.update", func(tx *gorm.DB, p identity.Principal) error {
		b, e := bookTx(tx, id)
		if e != nil {
			return e
		}
		if _, e = academic.GradebookContextTx(tx, p, b.ClassID, b.SubjectID, b.TermID, "READ"); e != nil {
			return e
		}
		if b.ResultMode == "INTERNAL" {
			return invalid("Bảng nội bộ không dùng TX/GK/CK")
		}
		if _, e = academic.GradebookContextTx(tx, p, b.ClassID, b.SubjectID, b.TermID, "GRADE"); e != nil {
			return e
		}
		f, e := excelize.OpenReader(bytes.NewReader(data), excelize.Options{UnzipSizeLimit: 32 << 20, UnzipXMLSizeLimit: 8 << 20})
		if e != nil {
			return invalid("Không thể đọc tệp Excel")
		}
		defer f.Close()
		cellText := func(sheet string, row, col int) (string, error) {
			cell, _ := excelize.CoordinatesToCellName(col, row)
			formula, e := f.GetCellFormula(sheet, cell)
			if e != nil || formula != "" {
				return "", invalid("Không nhận công thức Excel")
			}
			typ, e := f.GetCellType(sheet, cell)
			if e != nil || typ == excelize.CellTypeError || typ == excelize.CellTypeBool {
				return "", invalid("Ô Excel không hợp lệ")
			}
			v, e := f.GetCellValue(sheet, cell, excelize.Options{RawCellValue: true})
			return strings.TrimSpace(v), e
		}
		for i, want := range metadata(b) {
			got, e := cellText("Thông tin sổ điểm", i+1, 1)
			if e != nil || got != want {
				return conflict("Tệp không khớp sổ điểm/revision; tải lại mẫu")
			}
		}
		for col, want := range columns(b) {
			got, e := cellText("Bảng điểm", 1, col+1)
			if e != nil || got != want {
				return invalid("Các cột Excel không đúng mẫu")
			}
		}
		all, e := f.GetRows("Bảng điểm")
		if e != nil {
			return invalid("Thiếu bảng điểm")
		}
		if len(all) > 501 {
			return invalid("Tối đa 500 học sinh")
		}
		view, e := s.viewTx(tx, p, b.Scope)
		if e != nil {
			return e
		}
		byAccount := map[string]map[string]any{}
		for _, u := range view["students"].([]map[string]any) {
			if u["isActive"] == true {
				byAccount[u["accountName"].(string)] = u
			}
		}
		seen := map[string]bool{}
		rows := []map[string]any{}
		errors := []map[string]any{}
		for r := 2; r <= len(all); r++ {
			func() {
				fail := func(message string) { errors = append(errors, map[string]any{"row": r, "message": message}) }
				account, e := cellText("Bảng điểm", r, 1)
				if e != nil {
					fail(e.Error())
					return
				}
				if account == "" {
					for col := 2; col <= len(columns(b)); col++ {
						v, e := cellText("Bảng điểm", r, col)
						if e != nil || v != "" {
							fail("Thiếu tài khoản học sinh")
							return
						}
					}
					return
				}
				if seen[account] {
					fail("Tài khoản lặp")
					return
				}
				seen[account] = true
				u, ok := byAccount[account]
				if !ok {
					fail("Học sinh không thuộc lớp đang học")
					return
				}
				name, e := cellText("Bảng điểm", r, 2)
				if e != nil || name != u["fullName"] {
					fail("Tên không khớp tài khoản")
					return
				}
				marks := EmptyMarks(b.Policy)
				vals := []any{}
				for col := 3; col < 3+RegularCount(b.Policy)+2; col++ {
					v, e := cellText("Bảng điểm", r, col)
					if e != nil {
						fail(e.Error())
						return
					}
					var value any
					if v != "" {
						if b.AssessmentMode == "COMMENT" {
							switch v {
							case "Đạt", "Dat", "PASS":
								value = "PASS"
							case "Chưa đạt", "Chua dat", "FAIL":
								value = "FAIL"
							default:
								fail("Chỉ nhận Đạt/Chưa đạt")
								return
							}
						} else {
							n, e := strconv.ParseFloat(strings.ReplaceAll(v, ",", "."), 64)
							if e != nil {
								fail("Điểm không hợp lệ")
								return
							}
							value = n
						}
					}
					vals = append(vals, value)
				}
				copy(marks.Regular, vals)
				marks.Midterm = vals[len(vals)-2]
				marks.Final = vals[len(vals)-1]
				if e = ValidateMarks(b.Policy, marks); e != nil {
					fail(e.Error())
					return
				}
				comment, e := cellText("Bảng điểm", r, len(columns(b)))
				if e != nil || len([]rune(comment)) > 2000 {
					fail("Nhận xét không hợp lệ")
					return
				}
				changed := true
				if u["record"] != nil {
					old, _ := json.Marshal(u["record"].(map[string]any)["marks"])
					next, _ := json.Marshal(marks)
					changed = string(old) != string(next) || u["record"].(map[string]any)["comment"] != comment
				} else {
					nonempty := comment != ""
					for _, v := range values(marks) {
						nonempty = nonempty || v != nil
					}
					changed = nonempty
				}
				if changed {
					rows = append(rows, map[string]any{"row": r, "studentId": u["id"], "fullName": u["fullName"], "accountName": account, "marks": marks, "comment": comment})
				}
			}()
		}
		out = map[string]any{"revision": b.Revision, "totalRows": len(seen), "changedRows": len(rows), "rows": rows, "errors": errors}
		return nil
	})
	return out, e
}
