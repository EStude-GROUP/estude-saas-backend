package academic

import (
	"bytes"
	"context"
	"sort"
	"strings"

	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
)

type ImportError struct {
	Row     int    `json:"row"`
	Code    string `json:"code,omitempty"`
	Message string `json:"message"`
}
type ImportResult struct {
	TotalRows    int           `json:"totalRows"`
	CreatedCount int           `json:"createdCount"`
	FailedCount  int           `json:"failedCount"`
	Errors       []ImportError `json:"errors"`
}

func SubjectTemplate() ([]byte, error) {
	book := excelize.NewFile()
	defer book.Close()
	sheet := book.GetSheetName(0)
	for row, values := range [][]string{{"SUBJECT_CODE", "SUBJECT_NAME", "VIETNAMESE_NAME", "DESCRIPTION", "STATUS"}, {"TOAN", "Mathematics", "Toán học", "Môn Toán học", "ACTIVE"}} {
		for col, v := range values {
			cell, _ := excelize.CoordinatesToCellName(col+1, row+1)
			if e := book.SetCellStr(sheet, cell, v); e != nil {
				return nil, e
			}
		}
	}
	if e := book.SetColWidth(sheet, "A", "E", 25); e != nil {
		return nil, e
	}
	if e := book.SetPanes(sheet, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"}); e != nil {
		return nil, e
	}
	b, e := book.WriteToBuffer()
	if e != nil {
		return nil, e
	}
	return b.Bytes(), nil
}
func (s *Service) ImportSubjects(ctx context.Context, t tenancy.Tenant, p identity.Principal, data []byte) (ImportResult, error) {
	out := ImportResult{Errors: []ImportError{}}
	if len(data) == 0 || len(data) > 10<<20 {
		return out, invalid("Tệp Excel tối đa 10 MiB")
	}
	book, e := excelize.OpenReader(bytes.NewReader(data), excelize.Options{UnzipSizeLimit: 64 << 20, UnzipXMLSizeLimit: 16 << 20, RawCellValue: true})
	if e != nil {
		return out, invalid("Không đọc được tệp .xlsx")
	}
	defer book.Close()
	sheet := book.GetSheetName(0)
	rows, e := book.Rows(sheet)
	if e != nil {
		return out, invalid("Thiếu bảng môn học")
	}
	defer rows.Close()
	if !rows.Next() {
		return out, invalid("Thiếu tiêu đề")
	}
	headers, e := rows.Columns()
	if e != nil || len(headers) > 100 {
		return out, invalid("Tiêu đề không hợp lệ")
	}
	aliases := map[string][]string{"code": {"subjectcode", "mamonhoc", "mamon", "code"}, "name": {"subjectname", "tenmonhoc", "tenmon", "name"}, "vi": {"vietnamesename", "subjectnamevi", "tenmonhoctiengviet", "tenmonhocvi", "tentiengviet"}, "description": {"description", "mota"}, "status": {"status", "trangthai"}}
	cols := map[string]int{}
	for i, h := range headers {
		h = strings.ReplaceAll(keyword(h), " ", "")
		for field, keys := range aliases {
			for _, key := range keys {
				if key == h {
					if _, ok := cols[field]; ok {
						return out, invalid("Tiêu đề bị trùng")
					}
					cols[field] = i
				}
			}
		}
	}
	if _, ok := cols["code"]; !ok {
		return out, invalid("Thiếu SUBJECT_CODE")
	}
	if _, ok := cols["name"]; !ok {
		return out, invalid("Thiếu SUBJECT_NAME")
	}
	type candidate struct {
		row     int
		subject Subject
	}
	candidates := []candidate{}
	seen := map[string]bool{}
	physical := 1
	for rows.Next() {
		physical++
		if physical > 2001 {
			return out, invalid("Quá nhiều dòng vật lý")
		}
		cells, e := rows.Columns(excelize.Options{RawCellValue: true})
		if e != nil || len(cells) > 100 {
			return out, invalid("Dòng Excel không hợp lệ")
		}
		formula := false
		for col := range cells {
			axis, _ := excelize.CoordinatesToCellName(col+1, physical)
			f, e := book.GetCellFormula(sheet, axis)
			if e != nil {
				return out, invalid("Ô Excel không hợp lệ")
			}
			formula = formula || f != ""
		}
		get := func(field string) string {
			i, ok := cols[field]
			if !ok || i >= len(cells) {
				return ""
			}
			return strings.TrimSpace(cells[i])
		}
		code, name, vi, desc, status := get("code"), get("name"), get("vi"), get("description"), get("status")
		if code+name+vi+desc+status == "" && !formula {
			continue
		}
		out.TotalRows++
		if out.TotalRows > 1000 {
			return out, invalid("Tối đa 1000 môn học mỗi lần")
		}
		if _, ok := cols["vi"]; !ok {
			vi = name
		}
		message := ""
		active := true
		n := strings.ReplaceAll(keyword(status), " ", "")
		switch n {
		case "", "active", "danghoatdong", "true", "1", "co":
		case "inactive", "ngunghoatdong", "false", "0", "khong":
			active = false
		default:
			message = "Trạng thái chỉ nhận ACTIVE hoặc INACTIVE"
		}
		if !textOK(code, 2) || !textOK(name, 2) || !textOK(vi, 2) {
			message = "Mã và tên môn học tối thiểu 2 ký tự"
		}
		if seen[strings.ToLower(code)] {
			message = "Mã môn bị trùng trong tệp"
		}
		if formula {
			message = "Không chấp nhận công thức Excel"
		}
		if message != "" {
			out.Errors = append(out.Errors, ImportError{physical, code, message})
			continue
		}
		seen[strings.ToLower(code)] = true
		candidates = append(candidates, candidate{physical, Subject{Record: nowRecord(), Live: Live{IsActive: active}, Code: code, Name: name, VietnameseName: vi, Description: desc, Keyword: keyword(code, name, vi, desc)}})
	}
	if e = rows.Error(); e != nil {
		return out, invalid("Không đọc đủ tệp Excel")
	}
	if out.TotalRows == 0 {
		return out, invalid("Tệp không có dữ liệu")
	}
	e = s.within(ctx, t, p, true, []string{"subjects.import"}, func(tx *gorm.DB, actor identity.Principal) error {
		var codes []string
		if e := tx.Model(&Subject{}).Pluck("code", &codes).Error; e != nil {
			return e
		}
		existing := map[string]bool{}
		for _, code := range codes {
			existing[strings.ToLower(code)] = true
		}
		for _, c := range candidates {
			if existing[strings.ToLower(c.subject.Code)] {
				out.Errors = append(out.Errors, ImportError{c.row, c.subject.Code, "Mã môn học đã tồn tại"})
				continue
			}
			c.subject.CreatedByID = &actor.User.ID
			if e := tx.Create(&c.subject).Error; e != nil {
				return e
			}
			if e := audit(tx, actor, c.subject.ID, "subject.imported"); e != nil {
				return e
			}
			existing[strings.ToLower(c.subject.Code)] = true
			out.CreatedCount++
		}
		return nil
	})
	sort.Slice(out.Errors, func(i, j int) bool { return out.Errors[i].Row < out.Errors[j].Row })
	out.FailedCount = len(out.Errors)
	return out, e
}
