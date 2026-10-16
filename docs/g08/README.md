# G08 — Sổ điểm và tiến độ học tập

**ACCEPTED 16/10/2026.** G08 chuyển 17 API, 5 model và 4 work package sang Go, mở trang `/student/grades` và các phần sổ điểm/tiến độ trong giao diện lớp. [API](API.md), [nghiệm thu](ACCEPTANCE.md), [vận hành](OPERATIONS.md), [bằng chứng](evidence/results.json).

Quản trị viên cấu hình sổ điểm theo lớp, môn, học kỳ. Chế độ INTERNAL tổng hợp từng hoạt động theo mục đích; LEGACY giữ kết quả học kỳ TX/GK/CK của nghiệp vụ cũ. Các nguồn Assignment/Exam đang chờ được gắn vào sổ khi cấu hình; hệ thống không tự chọn cột chính thức. Mỗi cột có tối đa một nguồn, mỗi nguồn được ánh xạ một lần. Thi bù dùng nguồn của đề gốc.

Điểm thủ công có lý do, lưu nháp hoặc công bố. Báo cáo học sinh/phụ huynh dùng snapshot đã công bố, kể cả lúc đang chấm lại. Điểm 0 vẫn có điểm; ô trống không được tính như 0. Điểm nguồn được quy đổi theo thang điểm snapshot trước khi làm tròn chính thức một chữ số. Môn nhận xét dùng Đạt/Chưa đạt. Kết quả học kỳ/cả năm và xếp loại giữ quy tắc trong source đã khóa ở G00.

Nhập Excel gồm tải mẫu có định danh/revision, preview không ghi dữ liệu, rồi lưu bulk với CAS trong một transaction. Không ghi đè điểm Assignment/Exam từ bảng nhập tương thích. StudentGradeRecord lưu snapshot của lần nhập tương thích; báo cáo chính thức lấy điểm đã công bố qua mapping, không dùng snapshot nhập làm nguồn thứ hai.

Tiến độ dùng tài nguyên đã truy cập thành công, bài tập đúng completion rule, bài thi FINALIZED hoặc đạt ngưỡng, và miễn bài hợp lệ. Mở trang không phải bằng chứng hoàn thành. Bài không có hoạt động bắt buộc cần thao tác hoàn thành rõ ràng. Completion chụp revision/yêu cầu, lưu append-only và giữ lịch sử sau rút lớp. Khi thêm yêu cầu, completion cũ vẫn được bảo vệ và giao diện chỉ rõ revision cũ; hoạt động mới vẫn hiện chưa hoàn thành.

G08 không bổ sung một queue riêng: nguồn nghiệp vụ, grade, completion và audit cùng transaction; worker hết giờ bài thi gọi cùng progress port. Gate học vụ giữ tới commit để đóng học kỳ không chạy xuyên qua giao dịch đang ghi. G09 nối thêm điểm danh và các luồng lịch/thông báo/chat; G10–G13 tiếp tục theo kế hoạch.
