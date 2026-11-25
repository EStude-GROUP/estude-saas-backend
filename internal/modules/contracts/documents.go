package contracts

import "fmt"

// Section is a heading with its paragraphs. Paragraphs starting with "- " are bullets.
type Section struct {
	Heading    string   `json:"heading"`
	Paragraphs []string `json:"paragraphs"`
}

// Document is a public legal text.
type Document struct {
	Slug      string    `json:"slug"`
	Title     string    `json:"title"`
	Version   string    `json:"version"`
	UpdatedAt string    `json:"updatedAt"`
	Summary   string    `json:"summary"`
	Sections  []Section `json:"sections"`
}

const updatedAt = "25/11/2026"

// Documents lists the public legal texts for the configured provider. The wording is a
// working draft prepared for the product; it must be reviewed by counsel before it is
// relied on commercially.
func Documents(p Party) []Document {
	return []Document{termsOfService(p), privacyPolicy(p), paymentRefundPolicy(p)}
}

// DocumentBySlug returns one document or false.
func DocumentBySlug(p Party, slug string) (Document, bool) {
	for _, doc := range Documents(p) {
		if doc.Slug == slug {
			return doc, true
		}
	}
	return Document{}, false
}

func termsOfService(p Party) Document {
	return Document{
		Slug: "terms", Title: "Điều khoản sử dụng dịch vụ", Version: Version, UpdatedAt: updatedAt,
		Summary: "Quy định việc sử dụng nền tảng quản lý học tập EStude giữa nhà cung cấp và nhà trường hoặc tổ chức đăng ký.",
		Sections: []Section{
			{"1. Phạm vi và việc chấp nhận", []string{
				fmt.Sprintf("Điều khoản này áp dụng cho việc đăng ký và sử dụng nền tảng EStude (sau đây gọi là \"Dịch vụ\") do %s (\"Nhà cung cấp\") vận hành.", p.Name),
				"Khi tích chọn đồng ý khi đăng ký, thanh toán đơn hàng hoặc tiếp tục sử dụng Dịch vụ, người đăng ký (\"Khách hàng\") xác nhận đã đọc, hiểu và chấp nhận toàn bộ Điều khoản này, Chính sách bảo mật và Chính sách thanh toán, hoàn tiền.",
				"Người đăng ký đại diện cho nhà trường hoặc tổ chức phải có thẩm quyền ràng buộc tổ chức đó. Cá nhân đăng ký phải từ đủ 18 tuổi và có năng lực hành vi dân sự đầy đủ.",
			}},
			{"2. Dịch vụ và gói dịch vụ", []string{
				"Dịch vụ cung cấp không gian làm việc riêng cho từng trường gồm quản lý lớp học, học liệu, bài tập, thi và kiểm tra, sổ điểm, trao đổi giữa giáo viên, học sinh, phụ huynh và các tính năng hỗ trợ học tập bằng trí tuệ nhân tạo.",
				"Tính năng, hạn mức (số lượt dùng AI, email, dung lượng lưu trữ) và giá của từng gói được công bố tại trang bảng giá tại thời điểm đăng ký và được ghi trong hợp đồng của đơn hàng.",
				"Nhà cung cấp có thể cải tiến Dịch vụ, bổ sung hoặc điều chỉnh tính năng. Các thay đổi làm giảm đáng kể quyền lợi của gói đang sử dụng chỉ áp dụng từ kỳ thanh toán tiếp theo và được thông báo trước ít nhất 15 ngày.",
			}},
			{"3. Tài khoản và bảo mật", []string{
				"Khách hàng chịu trách nhiệm về thông tin đăng ký chính xác, đầy đủ và về mọi hoạt động diễn ra dưới các tài khoản của trường mình, kể cả tài khoản quản trị, giáo viên, học sinh và phụ huynh do trường cấp.",
				"Khách hàng phải giữ bí mật thông tin đăng nhập, sử dụng mật khẩu đủ mạnh, phân quyền hợp lý và thông báo ngay cho Nhà cung cấp khi phát hiện truy cập trái phép.",
			}},
			{"4. Hành vi bị cấm", []string{
				"Khách hàng và người dùng của Khách hàng không được:",
				"- Sử dụng Dịch vụ vào mục đích vi phạm pháp luật, xâm phạm quyền và lợi ích hợp pháp của người khác, đăng tải nội dung độc hại, kích động, đồi trụy hoặc vi phạm thuần phong mỹ tục.",
				"- Tìm cách truy cập trái phép, dò quét lỗ hổng, can thiệp, làm quá tải hoặc làm gián đoạn hệ thống, hoặc vượt qua các giới hạn hạn mức.",
				"- Sao chép, bán lại, cho thuê lại Dịch vụ hoặc dịch ngược mã nguồn, trừ khi pháp luật cho phép.",
				"- Dùng Dịch vụ để thu thập hoặc xử lý dữ liệu cá nhân của người khác khi không có căn cứ hợp pháp.",
			}},
			{"5. Dữ liệu của Khách hàng", []string{
				"Toàn bộ dữ liệu do Khách hàng và người dùng của Khách hàng tạo ra hoặc tải lên (\"Dữ liệu của Khách hàng\") thuộc quyền sở hữu của Khách hàng. Nhà cung cấp chỉ xử lý dữ liệu này để cung cấp, bảo mật và hỗ trợ Dịch vụ theo hợp đồng và theo hướng dẫn của Khách hàng.",
				"Khách hàng bảo đảm có căn cứ hợp pháp, gồm cả sự đồng ý của học sinh, phụ huynh hoặc người giám hộ khi pháp luật yêu cầu, để đưa dữ liệu cá nhân lên Dịch vụ. Chi tiết xem Chính sách bảo mật.",
				"Khách hàng có thể xuất dữ liệu của mình trong thời gian hợp đồng và trong 30 ngày sau khi hợp đồng chấm dứt. Sau thời hạn này, Nhà cung cấp xóa dữ liệu theo quy trình bảo mật, trừ dữ liệu phải lưu giữ theo quy định pháp luật.",
			}},
			{"6. Sở hữu trí tuệ", []string{
				"Nhà cung cấp và các bên cấp phép giữ mọi quyền sở hữu trí tuệ đối với phần mềm, giao diện, tài liệu và thương hiệu EStude. Khách hàng được cấp quyền sử dụng không độc quyền, không chuyển nhượng trong thời hạn hợp đồng.",
				"Khách hàng giữ quyền đối với học liệu, câu hỏi, bài giảng và nội dung do mình tạo ra, đồng thời cấp cho Nhà cung cấp quyền lưu trữ và hiển thị nội dung đó trong phạm vi cần thiết để vận hành Dịch vụ.",
			}},
			{"7. Phí, thanh toán và gia hạn", []string{
				"Việc thanh toán, gia hạn, nâng cấp và hoàn tiền thực hiện theo Chính sách thanh toán và hoàn tiền. Dịch vụ không tự động trừ tiền; Khách hàng chủ động gia hạn trước khi hết hạn.",
				"Khi gói hết hạn mà chưa gia hạn, Nhà cung cấp có thể giới hạn hoặc tạm ngưng truy cập, đồng thời vẫn bảo toàn dữ liệu trong thời gian lưu giữ nêu tại mục 5.",
			}},
			{"8. Tạm ngưng và chấm dứt", []string{
				"Nhà cung cấp có quyền tạm ngưng ngay một phần hoặc toàn bộ Dịch vụ khi có dấu hiệu vi phạm nghiêm trọng, đe dọa an toàn hệ thống hoặc theo yêu cầu của cơ quan nhà nước có thẩm quyền.",
				"Mỗi bên có thể chấm dứt hợp đồng khi bên kia vi phạm nghĩa vụ quan trọng và không khắc phục trong 15 ngày kể từ khi nhận được thông báo bằng văn bản hoặc email.",
			}},
			{"9. Cam kết dịch vụ và giới hạn trách nhiệm", []string{
				"Nhà cung cấp nỗ lực duy trì Dịch vụ hoạt động ổn định với mục tiêu khả dụng 99,5% mỗi tháng, không tính thời gian bảo trì có thông báo trước và các sự kiện bất khả kháng. Đây là mục tiêu vận hành, không phải cam kết bồi thường tự động.",
				"Trong phạm vi pháp luật cho phép, Nhà cung cấp không chịu trách nhiệm đối với thiệt hại gián tiếp, mất lợi nhuận hoặc mất cơ hội. Tổng trách nhiệm bồi thường của Nhà cung cấp không vượt quá tổng phí Khách hàng đã thanh toán cho kỳ dịch vụ phát sinh sự việc. Giới hạn này không áp dụng với hành vi cố ý hoặc những trường hợp pháp luật không cho phép giới hạn.",
				"Kết quả do trí tuệ nhân tạo tạo ra mang tính tham khảo; giáo viên và nhà trường chịu trách nhiệm rà soát trước khi sử dụng để đánh giá học sinh.",
			}},
			{"10. Thay đổi Điều khoản", []string{
				"Nhà cung cấp có thể cập nhật Điều khoản này. Bản cập nhật được công bố tại trang này kèm ngày hiệu lực và phiên bản; thay đổi quan trọng được thông báo qua email trước ít nhất 15 ngày. Hợp đồng đã ký tiếp tục theo phiên bản đã ghi trong hợp đồng cho đến hết kỳ hiện tại.",
			}},
			{"11. Luật áp dụng và giải quyết tranh chấp", []string{
				"Điều khoản này được điều chỉnh bởi pháp luật Việt Nam. Tranh chấp được ưu tiên giải quyết bằng thương lượng; nếu không thành, đưa ra Tòa án có thẩm quyền theo quy định của pháp luật.",
			}},
			{"12. Liên hệ", []string{
				fmt.Sprintf("%s, địa chỉ: %s. Mã số thuế: %s. Email: %s. Điện thoại: %s.", p.Name, p.Address, p.TaxCode, p.Email, p.Phone),
			}},
		},
	}
}

func privacyPolicy(p Party) Document {
	return Document{
		Slug: "privacy", Title: "Chính sách bảo mật và xử lý dữ liệu cá nhân", Version: Version, UpdatedAt: updatedAt,
		Summary: "Cách EStude thu thập, sử dụng, lưu trữ và bảo vệ dữ liệu cá nhân của người đăng ký và người dùng cuối.",
		Sections: []Section{
			{"1. Vai trò của các bên", []string{
				fmt.Sprintf("Với thông tin đăng ký và thanh toán của người mua, %s là bên kiểm soát và xử lý dữ liệu.", p.Name),
				"Với dữ liệu của giáo viên, học sinh và phụ huynh được nhà trường đưa vào Dịch vụ, nhà trường là bên kiểm soát dữ liệu; Nhà cung cấp là bên xử lý dữ liệu theo hợp đồng và hướng dẫn của nhà trường.",
			}},
			{"2. Dữ liệu chúng tôi xử lý", []string{
				"- Thông tin đăng ký và liên hệ: họ tên, email, số điện thoại, tên trường, tên tài khoản quản trị.",
				"- Thông tin thanh toán: mã đơn, số tiền, trạng thái giao dịch và mã tham chiếu do cổng thanh toán PayOS cung cấp. Chúng tôi không lưu số thẻ hay thông tin tài khoản ngân hàng của bạn.",
				"- Dữ liệu học tập do nhà trường tạo ra: hồ sơ giáo viên, học sinh, phụ huynh, lớp học, bài làm, điểm số, nhận xét, tin nhắn và tệp tải lên.",
				"- Dữ liệu kỹ thuật: địa chỉ IP, thiết bị và trình duyệt, nhật ký truy cập, cookie phiên đăng nhập cần thiết để vận hành và bảo mật.",
			}},
			{"3. Mục đích xử lý", []string{
				"- Cung cấp, vận hành, hỗ trợ và cải thiện chất lượng Dịch vụ; tạo và gửi hợp đồng, hóa đơn, thông báo liên quan đến đơn hàng.",
				"- Xác thực, phòng chống gian lận, bảo đảm an ninh hệ thống và tuân thủ nghĩa vụ pháp lý.",
				"- Gửi thông báo dịch vụ quan trọng. Chúng tôi chỉ gửi thông tin tiếp thị khi bạn đồng ý riêng.",
			}},
			{"4. Căn cứ xử lý và sự đồng ý", []string{
				"Chúng tôi xử lý dữ liệu dựa trên sự đồng ý của bạn khi đăng ký, nhu cầu thực hiện hợp đồng, nghĩa vụ pháp lý và lợi ích hợp pháp về an ninh hệ thống.",
				"Dữ liệu của học sinh dưới 16 tuổi được xử lý dựa trên sự đồng ý của cha mẹ hoặc người giám hộ do nhà trường thu thập. Nhà trường chịu trách nhiệm thu thập và lưu giữ sự đồng ý này.",
			}},
			{"5. Chia sẻ dữ liệu", []string{
				"Chúng tôi không bán dữ liệu cá nhân. Dữ liệu chỉ được chia sẻ trong phạm vi cần thiết với:",
				"- Cổng thanh toán PayOS để xử lý giao dịch.",
				"- Nhà cung cấp hạ tầng đám mây, lưu trữ tệp, gửi email và dịch vụ trí tuệ nhân tạo, theo thỏa thuận bảo mật và chỉ để cung cấp Dịch vụ.",
				"- Cơ quan nhà nước có thẩm quyền khi có yêu cầu hợp pháp.",
			}},
			{"6. Lưu trữ và thời hạn", []string{
				"Dữ liệu được lưu trên hạ tầng có kiểm soát truy cập, tách biệt theo từng trường. Dữ liệu đăng ký và giao dịch được lưu trong thời hạn hợp đồng và tối thiểu theo thời hạn lưu trữ chứng từ kế toán theo pháp luật.",
				"Dữ liệu học tập được lưu trong thời hạn hợp đồng và được xóa trong vòng 30 ngày sau khi hợp đồng chấm dứt hoặc theo yêu cầu hợp lệ của nhà trường, trừ dữ liệu pháp luật yêu cầu giữ lại.",
			}},
			{"7. Biện pháp bảo vệ", []string{
				"Chúng tôi áp dụng mã hóa khi truyền tải, băm mật khẩu một chiều, phân quyền theo vai trò, tách dữ liệu theo từng trường, nhật ký truy cập, sao lưu định kỳ và kiểm soát truy cập nội bộ theo nguyên tắc tối thiểu.",
				"Khi xảy ra sự cố an toàn dữ liệu ảnh hưởng đến bạn, chúng tôi thông báo cho bên kiểm soát dữ liệu và cơ quan có thẩm quyền theo thời hạn pháp luật quy định.",
			}},
			{"8. Quyền của chủ thể dữ liệu", []string{
				"Bạn có quyền được biết, đồng ý hoặc rút lại đồng ý, truy cập, chỉnh sửa, yêu cầu cung cấp bản sao, xóa, hạn chế hoặc phản đối việc xử lý dữ liệu, và khiếu nại theo quy định của pháp luật.",
				fmt.Sprintf("Để thực hiện quyền, vui lòng gửi yêu cầu tới %s. Với dữ liệu học tập, yêu cầu có thể được chuyển tới nhà trường là bên kiểm soát dữ liệu. Chúng tôi phản hồi trong thời hạn pháp luật quy định.", p.Email),
			}},
			{"9. Cookie", []string{
				"Chúng tôi chỉ dùng cookie cần thiết để duy trì phiên đăng nhập và bảo mật. Chúng tôi không dùng cookie quảng cáo của bên thứ ba trong khu vực đã đăng nhập.",
			}},
			{"10. Thay đổi chính sách và liên hệ", []string{
				"Chính sách có thể được cập nhật; phiên bản và ngày hiệu lực được ghi ở đầu trang. Thay đổi quan trọng được thông báo qua email.",
				fmt.Sprintf("Liên hệ: %s, địa chỉ %s, email %s, điện thoại %s.", p.Name, p.Address, p.Email, p.Phone),
			}},
		},
	}
}

func paymentRefundPolicy(p Party) Document {
	return Document{
		Slug: "payment-refund", Title: "Chính sách thanh toán và hoàn tiền", Version: Version, UpdatedAt: updatedAt,
		Summary: "Cách thanh toán, gia hạn, nâng cấp gói và điều kiện hoàn tiền.",
		Sections: []Section{
			{"1. Giá và phương thức thanh toán", []string{
				"Giá dịch vụ tính bằng đồng Việt Nam theo bảng giá công bố tại thời điểm đặt đơn và đã bao gồm thuế giá trị gia tăng (nếu có).",
				"Thanh toán trực tuyến qua cổng PayOS bằng chuyển khoản quét mã QR. Đơn hàng chỉ được xác nhận khi cổng thanh toán báo giao dịch thành công và đúng số tiền.",
			}},
			{"2. Đơn hàng và thời hạn thanh toán", []string{
				"Liên kết thanh toán có hiệu lực trong thời gian hiển thị trên trang thanh toán. Đơn hết hạn hoặc bị hủy khi chưa thanh toán sẽ không phát sinh nghĩa vụ; bạn có thể tạo đơn mới.",
				"Sau khi thanh toán thành công, hợp đồng điện tử được lập và gửi tới email đăng ký, đồng thời bạn thiết lập thông tin trường để hệ thống kích hoạt.",
			}},
			{"3. Chu kỳ, gia hạn và nâng cấp", []string{
				"Gói được bán theo chu kỳ tháng hoặc năm. Dịch vụ không tự động trừ tiền; quản trị trường chủ động gia hạn trước khi hết hạn để không gián đoạn.",
				"Khi nâng cấp gói trong thời hạn, phần giá trị chưa sử dụng của gói hiện tại được khấu trừ vào giá gói mới; số tiền phải trả được hiển thị trước khi thanh toán. Hạ gói được thực hiện sau khi gói hiện tại hết hạn hoặc qua hỗ trợ.",
			}},
			{"4. Hoàn tiền", []string{
				"Khách hàng được hoàn 100% phí của lần thanh toán đầu tiên nếu yêu cầu hoàn tiền trong vòng 7 ngày kể từ ngày thanh toán và chưa sử dụng đáng kể Dịch vụ cho học sinh thật.",
				"Ngoài trường hợp trên, phí của kỳ đã bắt đầu không được hoàn, trừ khi Nhà cung cấp không cung cấp được Dịch vụ theo hợp đồng hoặc pháp luật có quy định khác. Trường hợp này, số tiền hoàn tương ứng với thời gian Dịch vụ không khả dụng.",
				"Giao dịch bị trừ tiền nhưng đơn không được kích hoạt, trừ tiền trùng hoặc sai số tiền sẽ được hoàn đủ sau khi đối soát.",
			}},
			{"5. Quy trình và thời gian hoàn tiền", []string{
				fmt.Sprintf("Gửi yêu cầu tới %s kèm mã đơn hàng và lý do. Chúng tôi phản hồi trong 3 ngày làm việc và hoàn tiền về nguồn thanh toán ban đầu trong 7 đến 14 ngày làm việc sau khi chấp thuận, tùy thời gian xử lý của ngân hàng.", p.Email),
			}},
			{"6. Hóa đơn", []string{
				"Hóa đơn điện tử được xuất theo quy định của pháp luật khi Khách hàng cung cấp đầy đủ thông tin xuất hóa đơn (tên đơn vị, mã số thuế, địa chỉ) trong thời hạn quy định sau khi thanh toán.",
			}},
			{"7. Khiếu nại", []string{
				fmt.Sprintf("Mọi thắc mắc hoặc khiếu nại về thanh toán gửi %s hoặc điện thoại %s. Nếu không đạt được thỏa thuận, hai bên giải quyết theo mục Luật áp dụng và giải quyết tranh chấp của Điều khoản sử dụng.", p.Email, p.Phone),
			}},
		},
	}
}
