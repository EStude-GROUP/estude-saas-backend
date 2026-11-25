package contracts

import (
	"fmt"
	"strings"
	"time"
)

var vietnamZone = func() *time.Location {
	if zone, err := time.LoadLocation("Asia/Ho_Chi_Minh"); err == nil {
		return zone
	}
	return time.FixedZone("ICT", 7*3600)
}()

// Content is the immutable snapshot stored with a contract and rendered to PDF.
type Content struct {
	Number     string     `json:"number"`
	Title      string     `json:"title"`
	Version    string     `json:"version"`
	SignedAt   time.Time  `json:"signedAt"`
	Provider   Party      `json:"provider"`
	Customer   Party      `json:"customer"`
	SchoolName string     `json:"schoolName,omitempty"`
	Kind       string     `json:"kind"`
	PlanName   string     `json:"planName"`
	Cycle      string     `json:"cycle"`
	ListAmount int64      `json:"listAmount"`
	Credit     int64      `json:"creditAmount"`
	Amount     int64      `json:"amount"`
	Limits     []Limit    `json:"limits"`
	PeriodFrom *time.Time `json:"periodFrom,omitempty"`
	PeriodTo   *time.Time `json:"periodTo,omitempty"`
	OrderCode  int64      `json:"orderCode"`
	AcceptedIP string     `json:"acceptedIp,omitempty"`
	Basis      []string   `json:"basis,omitempty"`
	Sections   []Section  `json:"sections"`
}

// Limit is one quota included in the plan at purchase time (value already formatted).
type Limit struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

func dateVN(t time.Time) string { return t.In(vietnamZone).Format("02/01/2006") }

// Money formats an amount as "1.234.567 đồng".
func Money(value int64) string {
	text := fmt.Sprintf("%d", value)
	var out []byte
	for i, digit := range []byte(text) {
		if i > 0 && (len(text)-i)%3 == 0 {
			out = append(out, '.')
		}
		out = append(out, digit)
	}
	return string(out) + " đồng"
}

var digitWords = []string{"không", "một", "hai", "ba", "bốn", "năm", "sáu", "bảy", "tám", "chín"}

func readTriple(n int, full bool) string {
	hundreds, tens, units := n/100, (n/10)%10, n%10
	var parts []string
	if full || hundreds > 0 {
		parts = append(parts, digitWords[hundreds]+" trăm")
	}
	switch {
	case tens == 0 && units != 0 && (full || hundreds > 0):
		parts = append(parts, "lẻ")
	case tens == 1:
		parts = append(parts, "mười")
	case tens > 1:
		parts = append(parts, digitWords[tens]+" mươi")
	}
	if units != 0 {
		word := digitWords[units]
		switch {
		case units == 1 && tens > 1:
			word = "mốt"
		case units == 5 && tens > 0:
			word = "lăm"
		case units == 4 && tens > 1:
			word = "tư"
		}
		parts = append(parts, word)
	}
	return strings.Join(parts, " ")
}

// MoneyWords spells an amount in Vietnamese, e.g. "mười lăm nghìn đồng".
func MoneyWords(value int64) string {
	if value <= 0 {
		return "không đồng"
	}
	units := []string{"", " nghìn", " triệu", " tỷ"}
	var groups []int
	for v := value; v > 0; v /= 1000 {
		groups = append(groups, int(v%1000))
	}
	var parts []string
	for i := len(groups) - 1; i >= 0; i-- {
		if groups[i] == 0 {
			continue
		}
		unit := ""
		if i < len(units) {
			unit = units[i]
		}
		parts = append(parts, readTriple(groups[i], i < len(groups)-1)+unit)
	}
	text := strings.Join(parts, " ")
	return strings.ToUpper(text[:1]) + text[1:] + " đồng"
}

func cycleName(cycle string) string {
	if cycle == "YEAR" {
		return "12 tháng"
	}
	return "01 tháng"
}

func kindName(kind string) string {
	switch kind {
	case "RENEW":
		return "gia hạn"
	case "UPGRADE":
		return "nâng cấp"
	}
	return "đăng ký mới"
}

func titleFor(kind string) string {
	if kind == "NEW" {
		return "HỢP ĐỒNG CUNG CẤP VÀ SỬ DỤNG DỊCH VỤ NỀN TẢNG ESTUDE"
	}
	return "HỢP ĐỒNG CUNG CẤP VÀ SỬ DỤNG DỊCH VỤ NỀN TẢNG ESTUDE (" + strings.ToUpper(kindName(kind)) + ")"
}

// Build fills in the contract wording for one order. The result is stored verbatim.
func Build(c Content) Content {
	c.Title = titleFor(c.Kind)
	c.Version = Version
	c.Basis = contractBasis()
	c.Sections = numberClauses(contractSections(c))
	return c
}

// contractBasis lists the legal grounds ("Căn cứ ...") that open a Vietnamese contract.
func contractBasis() []string {
	return []string{
		"Căn cứ Bộ luật Dân sự số 91/2015/QH13 ngày 24 tháng 11 năm 2015;",
		"Căn cứ Luật Thương mại số 36/2005/QH11 ngày 14 tháng 6 năm 2005;",
		"Căn cứ Luật Giao dịch điện tử số 20/2023/QH15 ngày 22 tháng 6 năm 2023;",
		"Căn cứ các quy định của pháp luật về bảo vệ dữ liệu cá nhân và bảo vệ quyền lợi người tiêu dùng (nếu áp dụng);",
		"Căn cứ nhu cầu và khả năng của hai bên.",
	}
}

// numberClauses prefixes the plain paragraphs of an article "N.k." when it has several,
// the way contract clauses are conventionally cited; bullet items stay unnumbered.
func numberClauses(sections []Section) []Section {
	for i := range sections {
		plain := 0
		for _, paragraph := range sections[i].Paragraphs {
			if !strings.HasPrefix(paragraph, "- ") {
				plain++
			}
		}
		if plain < 2 {
			continue
		}
		article := strings.TrimSuffix(strings.Fields(strings.TrimPrefix(sections[i].Heading, "Điều "))[0], ".")
		count := 0
		for j, paragraph := range sections[i].Paragraphs {
			if strings.HasPrefix(paragraph, "- ") {
				continue
			}
			count++
			sections[i].Paragraphs[j] = fmt.Sprintf("%s.%d. %s", article, count, paragraph)
		}
	}
	return sections
}

func termText(c Content) string {
	if c.PeriodFrom != nil && c.PeriodTo != nil {
		return fmt.Sprintf("%s, từ ngày %s đến hết ngày %s", cycleName(c.Cycle), dateVN(*c.PeriodFrom), dateVN(c.PeriodTo.Add(-time.Second)))
	}
	return fmt.Sprintf("%s kể từ thời điểm Dịch vụ được kích hoạt cho Bên B (ngày kích hoạt được ghi nhận trên hệ thống và thông báo qua email)", cycleName(c.Cycle))
}

func contractSections(c Content) []Section {
	feeLines := []string{
		fmt.Sprintf("Giá niêm yết của gói %s (%s): %s.", c.PlanName, cycleName(c.Cycle), Money(c.ListAmount)),
	}
	if c.Credit > 0 {
		feeLines = append(feeLines, fmt.Sprintf("Khấu trừ giá trị chưa sử dụng của gói hiện tại: %s.", Money(c.Credit)))
	}
	feeLines = append(feeLines,
		fmt.Sprintf("Số tiền Bên B đã thanh toán: %s (Bằng chữ: %s). Giá đã bao gồm thuế giá trị gia tăng (nếu có).", Money(c.Amount), MoneyWords(c.Amount)),
		fmt.Sprintf("Thanh toán qua cổng PayOS, mã đơn hàng %d. Hợp đồng có hiệu lực khi giao dịch được xác nhận thành công.", c.OrderCode),
	)
	service := []string{
		fmt.Sprintf("Bên A cung cấp cho Bên B quyền sử dụng nền tảng EStude theo gói \"%s\" (%s) cho đơn vị: %s.", c.PlanName, kindName(c.Kind), firstNonEmpty(c.SchoolName, c.Customer.Name)),
		"Dịch vụ gồm không gian làm việc riêng cho nhà trường với quản lý lớp học, học liệu, bài tập, thi và kiểm tra, sổ điểm, trao đổi giữa giáo viên, học sinh, phụ huynh và các tính năng hỗ trợ học tập bằng trí tuệ nhân tạo theo đúng gói đã chọn.",
	}
	if len(c.Limits) > 0 {
		service = append(service, "Hạn mức của gói tại thời điểm giao kết:")
		for _, limit := range c.Limits {
			service = append(service, fmt.Sprintf("- %s: %s", limit.Label, limit.Value))
		}
	}
	return []Section{
		{"Điều 1. Tài liệu hợp đồng", []string{
			fmt.Sprintf("Hợp đồng này gồm các tài liệu sau, đều phiên bản %s: (i) nội dung hợp đồng này; (ii) Điều khoản sử dụng dịch vụ; (iii) Chính sách bảo mật và xử lý dữ liệu cá nhân; (iv) Chính sách thanh toán và hoàn tiền, công bố tại trang pháp lý của EStude. Khi có mâu thuẫn, nội dung hợp đồng này được ưu tiên áp dụng.", c.Version),
		}},
		{"Điều 2. Nội dung dịch vụ", service},
		{"Điều 3. Thời hạn hợp đồng và gia hạn", []string{
			"Thời hạn dịch vụ: " + termText(c) + ".",
			"Hợp đồng không tự động gia hạn và không tự động trừ tiền. Để tiếp tục sử dụng, Bên B thanh toán đơn gia hạn trước khi hết hạn; mỗi lần gia hạn hoặc nâng cấp phát sinh một hợp đồng bổ sung theo mẫu này.",
		}},
		{"Điều 4. Giá dịch vụ và thanh toán", feeLines},
		{"Điều 5. Quyền và nghĩa vụ của Bên A", []string{
			"- Cung cấp Dịch vụ đúng gói, bảo đảm vận hành ổn định theo mục tiêu khả dụng 99,5% mỗi tháng, không tính bảo trì có thông báo trước và sự kiện bất khả kháng.",
			"- Hỗ trợ kỹ thuật qua email và điện thoại trong giờ hành chính các ngày làm việc; xử lý sự cố nghiêm trọng ưu tiên.",
			"- Thông báo trước cho Bên B về bảo trì dự kiến và các thay đổi ảnh hưởng đến quyền lợi.",
			"- Bảo mật dữ liệu của Bên B, sao lưu định kỳ và áp dụng các biện pháp kỹ thuật, tổ chức phù hợp để bảo vệ dữ liệu.",
			"- Xuất hóa đơn theo quy định khi Bên B cung cấp đủ thông tin; có quyền tạm ngưng Dịch vụ khi Bên B vi phạm theo Điều 11.",
		}},
		{"Điều 6. Quyền và nghĩa vụ của Bên B", []string{
			"- Cung cấp thông tin chính xác, đầy đủ và cập nhật khi có thay đổi; thanh toán đúng và đủ.",
			"- Quản lý tài khoản, phân quyền và bảo mật thông tin đăng nhập; chịu trách nhiệm về hoạt động trên các tài khoản của trường.",
			"- Sử dụng Dịch vụ đúng mục đích, không thực hiện các hành vi bị cấm nêu tại Điều khoản sử dụng.",
			"- Bảo đảm có căn cứ hợp pháp, gồm sự đồng ý của người học, cha mẹ hoặc người giám hộ khi pháp luật yêu cầu, để xử lý dữ liệu cá nhân trên Dịch vụ.",
			"- Có quyền yêu cầu hỗ trợ, xuất dữ liệu của mình và được hoàn tiền theo Chính sách thanh toán và hoàn tiền.",
		}},
		{"Điều 7. Dữ liệu và bảo vệ dữ liệu cá nhân", []string{
			"Dữ liệu do Bên B và người dùng của Bên B tạo ra thuộc quyền sở hữu của Bên B. Bên B là bên kiểm soát dữ liệu học tập; Bên A là bên xử lý dữ liệu, chỉ xử lý để cung cấp, bảo mật và hỗ trợ Dịch vụ theo hợp đồng và hướng dẫn của Bên B.",
			"Bên A áp dụng biện pháp bảo vệ phù hợp, không bán hoặc chia sẻ dữ liệu cho bên thứ ba ngoài các nhà cung cấp hạ tầng cần thiết để vận hành Dịch vụ và bị ràng buộc nghĩa vụ bảo mật; thông báo cho Bên B không chậm trễ khi phát hiện sự cố ảnh hưởng đến dữ liệu.",
			"Trong thời hạn hợp đồng và 30 ngày sau khi chấm dứt, Bên B có thể xuất dữ liệu. Sau thời hạn này, Bên A xóa dữ liệu, trừ dữ liệu phải lưu giữ theo quy định pháp luật.",
		}},
		{"Điều 8. Bảo mật thông tin", []string{
			"Mỗi bên giữ bí mật thông tin không công khai của bên kia biết được khi thực hiện hợp đồng và chỉ sử dụng cho mục đích thực hiện hợp đồng, trừ trường hợp phải cung cấp theo yêu cầu của cơ quan nhà nước có thẩm quyền. Nghĩa vụ này kéo dài 02 năm sau khi hợp đồng chấm dứt.",
		}},
		{"Điều 9. Sở hữu trí tuệ", []string{
			"Bên A giữ mọi quyền sở hữu trí tuệ đối với phần mềm, giao diện, tài liệu và thương hiệu EStude; Bên B được cấp quyền sử dụng không độc quyền, không chuyển nhượng trong thời hạn hợp đồng. Bên B giữ quyền đối với học liệu và nội dung do mình tạo ra.",
		}},
		{"Điều 10. Hoàn tiền", []string{
			"Việc hoàn tiền thực hiện theo Chính sách thanh toán và hoàn tiền: hoàn 100% nếu Bên B yêu cầu trong vòng 07 ngày kể từ ngày thanh toán lần đầu và chưa sử dụng đáng kể Dịch vụ; các trường hợp khác theo chính sách đó và quy định pháp luật.",
		}},
		{"Điều 11. Tạm ngưng và chấm dứt hợp đồng", []string{
			"Bên A có quyền tạm ngưng Dịch vụ khi Bên B vi phạm nghiêm trọng, đe dọa an toàn hệ thống hoặc theo yêu cầu của cơ quan có thẩm quyền.",
			"Mỗi bên có quyền chấm dứt hợp đồng nếu bên kia vi phạm nghĩa vụ quan trọng mà không khắc phục trong 15 ngày kể từ khi nhận thông báo bằng văn bản hoặc email. Hợp đồng chấm dứt khi hết thời hạn dịch vụ nếu không gia hạn.",
			"Việc chấm dứt không ảnh hưởng đến quyền, nghĩa vụ đã phát sinh, nghĩa vụ bảo mật và việc xử lý dữ liệu theo Điều 7.",
		}},
		{"Điều 12. Giới hạn trách nhiệm", []string{
			"Trong phạm vi pháp luật cho phép, Bên A không chịu trách nhiệm đối với thiệt hại gián tiếp, mất lợi nhuận hoặc mất cơ hội; tổng trách nhiệm bồi thường không vượt quá phí Bên B đã thanh toán cho kỳ dịch vụ phát sinh sự việc, trừ trường hợp cố ý vi phạm hoặc trường hợp pháp luật không cho phép giới hạn. Kết quả do trí tuệ nhân tạo tạo ra mang tính tham khảo và cần được giáo viên, nhà trường rà soát.",
		}},
		{"Điều 13. Bất khả kháng", []string{
			"Bên không thực hiện được nghĩa vụ do sự kiện bất khả kháng (thiên tai, dịch bệnh, chiến tranh, sự cố hạ tầng công cộng, quyết định của cơ quan nhà nước...) không phải chịu trách nhiệm nếu đã thông báo kịp thời và nỗ lực khắc phục. Thời hạn thực hiện được kéo dài tương ứng thời gian xảy ra sự kiện.",
		}},
		{"Điều 14. Luật áp dụng và giải quyết tranh chấp", []string{
			"Hợp đồng chịu sự điều chỉnh của pháp luật Việt Nam. Tranh chấp được giải quyết bằng thương lượng trong 30 ngày; nếu không thành, đưa ra Tòa án có thẩm quyền theo quy định của pháp luật.",
		}},
		{"Điều 15. Hình thức giao kết và hiệu lực", []string{
			fmt.Sprintf("Hợp đồng được giao kết bằng phương tiện điện tử theo Luật Giao dịch điện tử. Bên B xác nhận đã đọc, hiểu và đồng ý với các tài liệu hợp đồng phiên bản %s bằng thao tác tích chọn đồng ý trước khi đặt đơn; hệ thống ghi nhận thời điểm, địa chỉ IP và phiên bản đã chấp thuận.", c.Version),
			"Hợp đồng có hiệu lực từ thời điểm giao dịch thanh toán được xác nhận thành công, được gửi tới email Bên B đăng ký và lưu trữ trên hệ thống. Bản điện tử có giá trị pháp lý như bản giấy; Bên B có thể yêu cầu cấp lại bất kỳ lúc nào qua email hỗ trợ của Bên A.",
		}},
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
