package identity

import (
	"bytes"
	"context"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
	"golang.org/x/text/unicode/norm"
	"gorm.io/gorm"
)

var templateHeaders = map[string][]string{
	"TEACHER": {"TEACHER_CODE", "TEACHER_NAME", "PHONE_NUMBER", "EMAIL", "GENDER", "BIRTHDAY", "PROVINCE_CITY", "SPECIFIC_ADDRESS", "CCCD", "DEGREE", "ISSUE_DATE", "JOIN_DATE"},
	"STUDENT": {"STUDENT_CODE", "STUDENT_NAME", "BIRTHDAY", "GENDER", "PROVINCE_CITY", "SPECIFIC_ADDRESS", "CCCD", "EMAIL", "PHONE_NUMBER", "COURSE", "GRADE"},
	"PARENT":  {"PARENT_CODE", "PARENT_NAME", "PHONE_NUMBER", "EMAIL", "GENDER", "BIRTHDAY"},
}

func writeStrings(book *excelize.File, sheet string, row int, values []string) error {
	for col, v := range values {
		cell, _ := excelize.CoordinatesToCellName(col+1, row)
		if err := book.SetCellStr(sheet, cell, v); err != nil {
			return err
		}
	}
	return nil
}
func workbookBytes(book *excelize.File) ([]byte, error) {
	b, err := book.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
func ImportTemplate(role string) ([]byte, error) {
	headers, ok := templateHeaders[role]
	if !ok {
		return nil, ErrInvalid
	}
	book := excelize.NewFile()
	defer book.Close()
	sheet := book.GetSheetName(0)
	if err := writeStrings(book, sheet, 1, headers); err != nil {
		return nil, err
	}
	style, err := book.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true, Color: "FFFFFF"}, Fill: excelize.Fill{Type: "pattern", Color: []string{"2269EF"}, Pattern: 1}})
	if err != nil {
		return nil, err
	}
	end, _ := excelize.CoordinatesToCellName(len(headers), 1)
	if err := book.SetCellStyle(sheet, "A1", end, style); err != nil {
		return nil, err
	}
	text, err := book.NewStyle(&excelize.Style{NumFmt: 49})
	if err != nil {
		return nil, err
	}
	last, _ := excelize.ColumnNumberToName(len(headers))
	if err := book.SetColStyle(sheet, "A:"+last, text); err != nil {
		return nil, err
	}
	if err := book.SetColWidth(sheet, "A", last, 24); err != nil {
		return nil, err
	}
	if err := book.SetPanes(sheet, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"}); err != nil {
		return nil, err
	}
	return workbookBytes(book)
}
func (s *Service) ExportUsers(ctx context.Context, t tenancy.Tenant, f UserFilter) ([]byte, error) {
	if !f.Valid() {
		return nil, ErrInvalid
	}
	var users []User
	err := s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		return filtered(tx, f).Order("created_at DESC,id").Limit(100001).Find(&users).Error
	})
	if err != nil {
		return nil, err
	}
	if len(users) > 100000 {
		return nil, ErrInvalid
	}
	book := excelize.NewFile()
	defer book.Close()
	sheet := book.GetSheetName(0)
	headers := []string{"Tên đăng nhập", "Họ và tên", "Số điện thoại", "Email", "Giới tính", "Ngày sinh", "Tỉnh/thành phố", "Địa chỉ cụ thể", "CCCD", "Bằng cấp", "Ngày cấp CCCD", "Ngày vào làm", "Niên khóa", "Khối/lớp", "Vai trò", "Trạng thái", "Ngày tạo", "Cập nhật bởi", "Cập nhật lúc", "Lần đăng nhập cuối"}
	if err := writeStrings(book, sheet, 1, headers); err != nil {
		return nil, err
	}
	str := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	date := func(p *time.Time) string {
		if p == nil {
			return ""
		}
		return p.UTC().Format(time.RFC3339)
	}
	for i, u := range users {
		values := []string{u.AccountName, u.FullName, str(u.PhoneNumber), str(u.Email), str(u.Gender), date(u.Birthday), str(u.ProvinceCity), str(u.SpecificAddress), str(u.Cccd), str(u.Degree), date(u.IssueDate), date(u.JoinDate), str(u.Course), str(u.Grade), u.Role, u.Status, u.CreatedAt.Format(time.RFC3339), str(u.UpdatedByAccountName), date(u.UpdatedByAt), date(u.LastLoginAt)}
		if err := writeStrings(book, sheet, i+2, values); err != nil {
			return nil, err
		}
	}
	return workbookBytes(book)
}
func normalizeHeader(v string) string {
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		r = unicode.ToLower(r)
		if r == 'đ' {
			return 'd'
		}
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, norm.NFD.String(v))
}

var headerAliases = map[string][]string{
	"accountName": {"teachercode", "studentcode", "parentcode", "magiaovien", "masinhvien", "ma", "code", "accountname", "tendangnhap"},
	"fullName":    {"teachername", "studentname", "parentname", "hovaten", "hoten", "fullname", "tengiaovien", "tensinhvien"},
	"phoneNumber": {"phonenumber", "sodienthoai", "dienthoai", "phone"}, "email": {"email"}, "gender": {"gender", "gioitinh"}, "birthday": {"birthday", "dateofbirth", "ngaysinh"},
	"provinceCity": {"provincecity", "tinhthanhpho", "tinh", "thanhpho"}, "specificAddress": {"specificaddress", "diachicuthe", "diachi", "address"}, "cccd": {"cccd", "cancuoccongdan", "citizenid"}, "degree": {"degree", "bangcap", "hocvi"}, "issueDate": {"issuedate", "ngaycap"}, "joinDate": {"joindate", "ngayvaolam", "ngaythamgia"}, "course": {"course", "nienkhoa", "khoahoc"}, "grade": {"grade", "khoi", "lop"},
}

type ImportError struct {
	Row         int    `json:"row"`
	AccountName string `json:"accountName,omitempty"`
	Message     string `json:"message"`
}
type ImportResult struct {
	TotalRows    int           `json:"totalRows"`
	CreatedCount int           `json:"createdCount"`
	FailedCount  int           `json:"failedCount"`
	Errors       []ImportError `json:"errors"`
}

var digits = regexp.MustCompile(`^[0-9]{9,20}$`)

func importDate(v string) (*time.Time, error) {
	if v == "" {
		return nil, nil
	}
	if d, err := parseDate(v); err == nil {
		return &d, nil
	}
	n, err := strconv.ParseFloat(v, 64)
	if err != nil || n < 1 || n > 2958465 {
		return nil, ErrInvalid
	}
	d, err := excelize.ExcelDateToTime(n, false)
	if err != nil {
		return nil, ErrInvalid
	}
	return &d, nil
}
func importCandidate(values map[string]string, role string) (User, error) {
	u, err := preparedUser(CreateInput{FullName: values["fullName"], AccountName: values["accountName"], Role: role}, "")
	if err != nil {
		return u, err
	}
	pointer := func(k string) *string {
		v := strings.TrimSpace(values[k])
		if v == "" {
			return nil
		}
		return &v
	}
	u.PhoneNumber = pointer("phoneNumber")
	u.Email = pointer("email")
	u.Cccd = pointer("cccd")
	u.ProvinceCity = pointer("provinceCity")
	u.SpecificAddress = pointer("specificAddress")
	u.Degree = pointer("degree")
	u.Course = pointer("course")
	u.Grade = pointer("grade")
	if u.PhoneNumber != nil && !phonePattern.MatchString(*u.PhoneNumber) || u.Cccd != nil && !digits.MatchString(*u.Cccd) {
		return u, ErrInvalid
	}
	if u.Email != nil {
		v, ok := normalizedEmail(*u.Email)
		if !ok {
			return u, ErrInvalid
		}
		u.Email = &v
	}
	if g := normalizeHeader(values["gender"]); g != "" {
		switch g {
		case "m", "male", "nam":
			v := "M"
			u.Gender = &v
		case "f", "female", "nu":
			v := "F"
			u.Gender = &v
		default:
			return u, ErrInvalid
		}
	}
	if u.Birthday, err = importDate(values["birthday"]); err != nil {
		return u, err
	}
	if u.IssueDate, err = importDate(values["issueDate"]); err != nil {
		return u, err
	}
	if u.JoinDate, err = importDate(values["joinDate"]); err != nil {
		return u, err
	}
	for _, p := range []*string{u.ProvinceCity, u.SpecificAddress, u.Degree, u.Course, u.Grade} {
		if p != nil && len([]rune(*p)) > 500 {
			return u, ErrInvalid
		}
	}
	return u, nil
}
func (s *Service) ImportUsers(ctx context.Context, t tenancy.Tenant, p Principal, role string, data []byte) (ImportResult, error) {
	out := ImportResult{Errors: []ImportError{}}
	if !createRole(role) || len(data) < 1 || len(data) > 10<<20 {
		return out, ErrInvalid
	}
	book, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{UnzipSizeLimit: 64 << 20, UnzipXMLSizeLimit: 16 << 20, RawCellValue: true})
	if err != nil {
		return out, ErrInvalid
	}
	defer book.Close()
	sheet := book.GetSheetName(0)
	rows, err := book.Rows(sheet)
	if err != nil {
		return out, ErrInvalid
	}
	defer rows.Close()
	if !rows.Next() {
		return out, ErrInvalid
	}
	headers, err := rows.Columns()
	if err != nil || len(headers) > 100 {
		return out, ErrInvalid
	}
	columns := map[string]int{}
	for i, h := range headers {
		n := normalizeHeader(h)
		for field, aliases := range headerAliases {
			if contains(aliases, n) {
				if _, exists := columns[field]; exists {
					return out, ErrInvalid
				}
				columns[field] = i
			}
		}
	}
	if _, ok := columns["accountName"]; !ok {
		return out, ErrInvalid
	}
	if _, ok := columns["fullName"]; !ok {
		return out, ErrInvalid
	}
	var users []User
	var rowNumbers []int
	seen := map[string]bool{}
	physicalRow := 1
	for rows.Next() {
		physicalRow++
		if physicalRow > 20001 {
			return out, ErrInvalid
		}
		cells, err := rows.Columns(excelize.Options{RawCellValue: true})
		if err != nil || len(cells) > 100 {
			return out, ErrInvalid
		}
		values := map[string]string{}
		hasData := false
		valid := true
		for field, col := range columns {
			if col < len(cells) {
				values[field] = strings.TrimSpace(cells[col])
				hasData = hasData || values[field] != ""
				axis, _ := excelize.CoordinatesToCellName(col+1, physicalRow)
				formula, e := book.GetCellFormula(sheet, axis)
				if e != nil || formula != "" {
					valid = false
				}
			}
		}
		if !hasData {
			continue
		}
		out.TotalRows++
		if out.TotalRows > 10000 {
			return out, ErrInvalid
		}
		u, e := importCandidate(values, role)
		if !valid || e != nil || seen[u.AccountName] {
			out.Errors = append(out.Errors, ImportError{Row: physicalRow, AccountName: values["accountName"], Message: "Dữ liệu không hợp lệ, công thức hoặc mã tài khoản bị trùng"})
			continue
		}
		seen[u.AccountName] = true
		users = append(users, u)
		rowNumbers = append(rowNumbers, physicalRow)
	}
	if err := rows.Error(); err != nil {
		return out, ErrInvalid
	}
	if out.TotalRows == 0 {
		return out, ErrInvalid
	}
	err = s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		if err := identityLock(tx); err != nil {
			return err
		}
		actor, err := liveActor(tx, p, "accounts.import")
		if err != nil {
			return err
		}
		if err := protectRole(tx, actor, role); err != nil {
			return err
		}
		hash, err := defaultHash(tx, role)
		if err != nil {
			return err
		}
		accounts := make([]string, 0, len(users))
		for _, u := range users {
			accounts = append(accounts, u.AccountName)
		}
		var existing []string
		if len(accounts) > 0 {
			if err := tx.Model(&User{}).Where("account_name IN ?", accounts).Pluck("account_name", &existing).Error; err != nil {
				return err
			}
		}
		exists := map[string]bool{}
		for _, name := range existing {
			exists[name] = true
		}
		for i, u := range users {
			if exists[u.AccountName] {
				out.Errors = append(out.Errors, ImportError{Row: rowNumbers[i], AccountName: u.AccountName, Message: "Tên tài khoản đã tồn tại"})
			}
		}
		// Validate the complete file before any account/outbox/audit insert.
		if len(out.Errors) > 0 {
			out.FailedCount = out.TotalRows
			return nil
		}
		now := time.Now().UTC()
		cfg, err := settings(tx)
		if err != nil {
			return err
		}
		for i := range users {
			users[i].MustChangePassword = cfg.requiresPasswordChange(role)
			users[i].RequiresFirstLoginSetup = users[i].MustChangePassword
			users[i].PasswordHash = hash
			users[i].UpdatedByID = &actor.User.ID
			users[i].UpdatedByAccountName = &actor.User.AccountName
			users[i].UpdatedByAt = &now
		}
		if err := tx.CreateInBatches(&users, 250).Error; err != nil {
			return err
		}
		type accountAudit struct {
			ID, ActorID, TargetID uuid.UUID
			Action                string
			CreatedAt             time.Time
		}
		audits := make([]accountAudit, 0, len(users))
		events := make([]jobs.Event, 0, len(users))
		for _, u := range users {
			audits = append(audits, accountAudit{ID: uuid.New(), ActorID: actor.User.ID, TargetID: u.ID, Action: "ACCOUNT_CREATED", CreatedAt: now})
			payload, err := json.Marshal(UserCreatedPayload{UserID: u.ID})
			if err != nil {
				return err
			}
			events = append(events, jobs.Event{ID: uuid.New(), EventType: UserCreated, AggregateID: u.ID, Payload: payload, OccurredAt: now, Consumer: "notifications.v1", PayloadVersion: 1, OperationID: uuid.New()})
		}
		if err := tx.Table("identity_audits").CreateInBatches(&audits, 250).Error; err != nil {
			return err
		}
		if err := tx.CreateInBatches(&events, 250).Error; err != nil {
			return err
		}
		out.CreatedCount = len(users)
		return nil
	})
	return out, err
}
