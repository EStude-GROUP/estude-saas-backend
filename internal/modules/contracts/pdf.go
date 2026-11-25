package contracts

import (
	"bytes"
	_ "embed"
	"fmt"
	"strings"

	"github.com/signintech/gopdf"
)

// The layout follows the Vietnamese administrative-document conventions (Nghị định
// 30/2020/NĐ-CP on document format): A4, Times-style serif at 13 pt, justified text,
// margins of 30 mm left and 20 mm elsewhere, national title and motto with a rule, and
// "Căn cứ" lines. Liberation Serif is metric-compatible with Times New Roman and
// carries the full Vietnamese character set (SIL Open Font License, see fonts/README.txt).
//
//go:embed fonts/LiberationSerif-Regular.ttf
var fontRegular []byte

//go:embed fonts/LiberationSerif-Bold.ttf
var fontBold []byte

//go:embed fonts/LiberationSerif-Italic.ttf
var fontItalic []byte

//go:embed fonts/LiberationSerif-BoldItalic.ttf
var fontBoldItalic []byte

const (
	pageWidth   = 595.28
	pageHeight  = 841.89
	mm          = 72.0 / 25.4
	marginLeft  = 30 * mm
	marginRight = 20 * mm
	marginTop   = 20 * mm
	marginBot   = 20 * mm
	bodySize    = 13.0
	lineFactor  = 1.3
	firstIndent = 10 * mm
)

type style struct {
	bold, italic bool
	size         float64
}

func (s style) family() string {
	switch {
	case s.bold && s.italic:
		return "serif-bi"
	case s.bold:
		return "serif-b"
	case s.italic:
		return "serif-i"
	}
	return "serif"
}

type writer struct {
	pdf *gopdf.GoPdf
	y   float64
	err error
}

func (w *writer) width() float64 { return pageWidth - marginLeft - marginRight }

func (w *writer) use(s style) {
	if err := w.pdf.SetFont(s.family(), "", s.size); err != nil && w.err == nil {
		w.err = err
	}
}

func (w *writer) measure(text string) float64 {
	measured, err := w.pdf.MeasureTextWidth(text)
	if err != nil && w.err == nil {
		w.err = err
	}
	return measured
}

func (w *writer) ensure(height float64) {
	if w.y+height > pageHeight-marginBot-4 {
		w.pdf.AddPage()
		w.y = marginTop
	}
}

func (w *writer) draw(x, y float64, text string) {
	w.pdf.SetXY(x, y)
	if err := w.pdf.Cell(nil, text); err != nil && w.err == nil {
		w.err = err
	}
}

// wrap breaks text into lines that fit the widths (first line may be indented).
func (w *writer) wrap(text string, first, rest float64) [][]string {
	space := w.measure(" ")
	var lines [][]string
	var line []string
	used, limit := 0.0, first
	for _, word := range strings.Fields(text) {
		wordWidth := w.measure(word)
		if len(line) > 0 && used+space+wordWidth > limit {
			lines = append(lines, line)
			line, used, limit = nil, 0, rest
		}
		if len(line) > 0 {
			used += space
		}
		line = append(line, word)
		used += wordWidth
	}
	if len(line) > 0 {
		lines = append(lines, line)
	}
	return lines
}

type para struct {
	text     string
	style    style
	align    string // J (justified), L, C, R
	first    float64
	left     float64
	after    float64
	keepNext int // lines that must stay with the next paragraph
}

func (w *writer) write(p para) {
	if w.err != nil || strings.TrimSpace(p.text) == "" {
		return
	}
	w.use(p.style)
	step := p.style.size * lineFactor
	avail := w.width() - p.left
	lines := w.wrap(p.text, avail-p.first, avail)
	w.ensure(step * float64(minInt(len(lines), 2+p.keepNext)))
	for i, words := range lines {
		w.ensure(step)
		w.use(p.style)
		x := marginLeft + p.left
		limit := avail
		if i == 0 {
			x += p.first
			limit -= p.first
		}
		text := strings.Join(words, " ")
		switch {
		case p.align == "J" && i < len(lines)-1 && len(words) > 1:
			total := 0.0
			for _, word := range words {
				total += w.measure(word)
			}
			gap := (limit - total) / float64(len(words)-1)
			cursor := x
			for _, word := range words {
				w.draw(cursor, w.y, word)
				cursor += w.measure(word) + gap
			}
		case p.align == "C":
			w.draw(marginLeft+(w.width()-w.measure(text))/2, w.y, text)
		case p.align == "R":
			w.draw(marginLeft+w.width()-w.measure(text), w.y, text)
		default:
			w.draw(x, w.y, text)
		}
		w.y += step
	}
	w.y += p.after
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func regular() style { return style{size: bodySize} }
func bold() style    { return style{bold: true, size: bodySize} }
func italic() style  { return style{italic: true, size: bodySize} }

func partyBlock(w *writer, label string, party Party, extra ...string) {
	w.write(para{text: fmt.Sprintf("%s: %s", label, strings.ToUpper(party.Name)), style: bold(), align: "L", after: 2, keepNext: 2})
	lines := append([]string{}, extra...)
	if party.Address != "" {
		lines = append(lines, "Địa chỉ trụ sở: "+party.Address)
	}
	if party.TaxCode != "" {
		lines = append(lines, "Mã số thuế: "+party.TaxCode)
	}
	contact := ""
	if party.Phone != "" {
		contact = "Điện thoại: " + party.Phone
	}
	if party.Email != "" {
		if contact != "" {
			contact += "; "
		}
		contact += "Email: " + party.Email
	}
	if contact != "" {
		lines = append(lines, contact)
	}
	if party.Representative != "" {
		rep := "Người đại diện: " + party.Representative
		if party.Title != "" {
			rep += "; Chức vụ: " + party.Title
		}
		lines = append(lines, rep)
	}
	if party.Bank != "" {
		lines = append(lines, "Tài khoản ngân hàng: "+party.Bank)
	}
	for _, line := range lines {
		w.write(para{text: line, style: regular(), align: "L", left: 14})
	}
	w.y += 4
}

func renderPass(c Content, totalPages int) ([]byte, int, error) {
	pdf := &gopdf.GoPdf{}
	pdf.Start(gopdf.Config{PageSize: *gopdf.PageSizeA4})
	pdf.SetInfo(gopdf.PdfInfo{Title: c.Title + " " + c.Number, Author: c.Provider.Name, Subject: "Hợp đồng dịch vụ số " + c.Number})
	for name, data := range map[string][]byte{"serif": fontRegular, "serif-b": fontBold, "serif-i": fontItalic, "serif-bi": fontBoldItalic} {
		if err := pdf.AddTTFFontByReader(name, bytes.NewReader(data)); err != nil {
			return nil, 0, err
		}
	}
	pdf.AddFooter(func() {
		_ = pdf.SetFont("serif-i", "", 10)
		pdf.SetTextColor(70, 70, 70)
		label := fmt.Sprintf("Hợp đồng số %s - Trang %d", c.Number, pdf.GetNumberOfPages())
		if totalPages > 0 {
			label += fmt.Sprintf("/%d", totalPages)
		}
		if measured, err := pdf.MeasureTextWidth(label); err == nil {
			pdf.SetXY(marginLeft+(pageWidth-marginLeft-marginRight-measured)/2, pageHeight-marginBot+6)
			_ = pdf.Cell(nil, label)
		}
		pdf.SetTextColor(0, 0, 0)
	})
	pdf.AddPage()
	w := &writer{pdf: pdf, y: marginTop}

	// Quốc hiệu and tiêu ngữ, with the rule under the motto.
	w.write(para{text: "CỘNG HÒA XÃ HỘI CHỦ NGHĨA VIỆT NAM", style: style{bold: true, size: 13}, align: "C"})
	motto := style{bold: true, size: 13.5}
	w.write(para{text: "Độc lập - Tự do - Hạnh phúc", style: motto, align: "C", after: 1})
	w.use(motto)
	mottoWidth := w.measure("Độc lập - Tự do - Hạnh phúc")
	centre := marginLeft + w.width()/2
	pdf.SetLineWidth(0.7)
	pdf.Line(centre-mottoWidth/2, w.y, centre+mottoWidth/2, w.y)
	w.y += 22

	w.write(para{text: c.Title, style: style{bold: true, size: 14}, align: "C", after: 3})
	w.write(para{text: "Số: " + c.Number, style: regular(), align: "C", after: 14})

	for _, line := range c.Basis {
		w.write(para{text: line, style: italic(), align: "J", first: firstIndent, after: 1})
	}
	w.y += 6
	signed := c.SignedAt.In(vietnamZone)
	intro := fmt.Sprintf("Hôm nay, ngày %02d tháng %02d năm %d", signed.Day(), int(signed.Month()), signed.Year())
	if c.Provider.City != "" {
		intro += ", tại " + c.Provider.City
	}
	w.write(para{text: intro + ", hai bên gồm:", style: regular(), align: "J", first: firstIndent, after: 6, keepNext: 3})

	partyBlock(w, "BÊN A (Bên cung cấp dịch vụ)", c.Provider)
	customerExtra := []string(nil)
	if c.SchoolName != "" {
		customerExtra = append(customerExtra, "Đơn vị/cơ sở giáo dục sử dụng dịch vụ: "+c.SchoolName)
	}
	partyBlock(w, "BÊN B (Khách hàng)", c.Customer, customerExtra...)
	w.write(para{text: "Hai bên cùng thỏa thuận và thống nhất ký kết hợp đồng với các điều khoản sau đây:", style: regular(), align: "J", first: firstIndent, after: 8})

	for _, section := range c.Sections {
		w.write(para{text: section.Heading, style: bold(), align: "L", after: 3, keepNext: 2})
		for _, text := range section.Paragraphs {
			if strings.HasPrefix(text, "- ") {
				w.write(para{text: "- " + strings.TrimPrefix(text, "- "), style: regular(), align: "J", left: firstIndent, after: 2})
				continue
			}
			w.write(para{text: text, style: regular(), align: "J", first: firstIndent, after: 3})
		}
		w.y += 5
	}

	// Signature block (kept together on one page).
	w.ensure(150)
	w.y += 6
	half := w.width() / 2
	column := func(x float64, lines []para) float64 {
		y := w.y
		for _, line := range lines {
			w.use(line.style)
			step := line.style.size * lineFactor
			for _, part := range w.wrap(line.text, half-12, half-12) {
				text := strings.Join(part, " ")
				w.draw(x+(half-w.measure(text))/2, y, text)
				y += step
			}
		}
		return y
	}
	acceptance := []para{{text: "ĐẠI DIỆN BÊN B", style: bold()}, {text: "(Đã chấp thuận điện tử)", style: italic()}, {text: c.Customer.Name, style: bold()}}
	acceptance = append(acceptance, para{text: "Thời điểm: " + signed.Format("15:04 02/01/2006"), style: style{size: 11.5}})
	if c.AcceptedIP != "" {
		acceptance = append(acceptance, para{text: "Địa chỉ IP: " + c.AcceptedIP, style: style{size: 11.5}})
	}
	endA := column(marginLeft, []para{{text: "ĐẠI DIỆN BÊN A", style: bold()}, {text: "(Đã xác nhận điện tử)", style: italic()}, {text: c.Provider.Name, style: bold()}, {text: c.Provider.Representative, style: regular()}})
	endB := column(marginLeft+half, acceptance)
	w.y = maxFloat(endA, endB) + 12
	w.write(para{text: "Hợp đồng được giao kết bằng phương tiện điện tử, lập thành bản điện tử có giá trị pháp lý như bản giấy, được lưu trữ trên hệ thống của Bên A và gửi tới địa chỉ email của Bên B.", style: style{italic: true, size: 11.5}, align: "J"})
	if w.err != nil {
		return nil, 0, w.err
	}
	data, err := pdf.GetBytesPdfReturnErr()
	return data, pdf.GetNumberOfPages(), err
}

func maxFloat(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

// RenderPDF draws the contract snapshot as an A4 PDF. The output is derived only
// from the stored snapshot, so a re-download or an e-mail resend is always identical.
// Two passes give every page its "Trang x/y" footer.
func RenderPDF(c Content) ([]byte, error) {
	_, pages, err := renderPass(c, 0)
	if err != nil {
		return nil, err
	}
	data, _, err := renderPass(c, pages)
	return data, err
}
