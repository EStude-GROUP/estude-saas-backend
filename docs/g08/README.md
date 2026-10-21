# G08 — Sổ điểm và tiến độ học tập

**ACCEPTED 16/10/2026.** G08 chuyển 17 API, 5 model và 4 work package sang Go, mở trang `/student/grades` và các phần sổ điểm/tiến độ trong giao diện lớp. [API](API.md), [nghiệm thu](ACCEPTANCE.md), [vận hành](OPERATIONS.md), [bằng chứng](evidence/results.json).

Quản trị viên cấu hình sổ điểm theo môn, lớp và học kỳ. Từ migration `020_dual_gradebooks.sql`, mỗi sổ dùng chế độ `DUAL` với hai tab độc lập:

- **Điểm học kỳ:** 1–20 cột thường kỳ, một giữa kỳ và một cuối kỳ. Admin chỉnh số cột và hệ số từng nhóm (mặc định 1/2/3). Trung bình là `(hệ số TK × tổng TK + hệ số GK × GK + hệ số CK × CK) / (số cột TK × hệ số TK + hệ số GK + hệ số CK)`, làm tròn một chữ số khi đủ điểm. Ô trống chưa đánh giá, điểm 0 vẫn là kết quả hợp lệ. Môn nhận xét dùng Đạt/Chưa đạt.
- **Kết quả tự học:** bài tập, ôn luyện, kiểm tra, thi thử và hoạt động thủ công; mỗi hoạt động có điểm/nhận xét và trạng thái công bố riêng. Các cột học kỳ không tham gia tổng hợp tự học.

Giáo viên nhập tay hoặc import Excel vào bản nháp điểm học kỳ, rồi chọn **Công bố điểm học kỳ**. Học sinh và phụ huynh đang liên kết chỉ thấy điểm/nhận xét đã công bố gần nhất. Sửa nháp không làm lộ thay đổi. Số cột/hình thức đánh giá được giữ khi đã có điểm học kỳ; hệ số vẫn có thể điều chỉnh và tính lại trung bình.

**Lấy điểm tự học vào thường kỳ** sao chép một hoạt động đã công bố vào cột TK được giáo viên chọn, quy đổi về thang 10 và lưu nháp. Chỉ lấy học sinh hiện còn trong lớp/môn và có kết quả phù hợp. Điểm nguồn, điểm học kỳ đã công bố và học sinh chưa có kết quả phù hợp giữ nguyên. Giáo viên cần kiểm tra/công bố bản nháp; thay đổi nguồn sau này không tự sửa cột học kỳ. Có audit ghi nguồn, cột và lý do lấy điểm. Không ánh xạ trực tiếp nguồn tự học vào GK/CK.

Nhập Excel gồm mẫu theo định danh/revision, preview không ghi dữ liệu, rồi lưu bulk với CAS trong một transaction. Báo cáo học kỳ lấy snapshot đã công bố qua mapping, không dùng bảng snapshot nhập tương thích làm nguồn thứ hai. Migration giữ điểm cũ, tách những nguồn Assignment/Exam từng được ánh xạ thành bản sao học kỳ độc lập từ điểm đã công bố.

Tiến độ dùng tài nguyên đã truy cập thành công, bài tập đúng completion rule, bài thi FINALIZED hoặc đạt ngưỡng, và miễn bài hợp lệ. Mở trang không phải bằng chứng hoàn thành. Bài không có hoạt động bắt buộc cần thao tác hoàn thành rõ ràng. Completion chụp revision/yêu cầu, lưu append-only và giữ lịch sử sau rút lớp. Khi thêm yêu cầu, completion cũ vẫn được bảo vệ và giao diện chỉ rõ revision cũ; hoạt động mới vẫn hiện chưa hoàn thành.

G08 không bổ sung một queue riêng: nguồn nghiệp vụ, grade, completion và audit cùng transaction; worker hết giờ bài thi gọi cùng progress port. Gate học vụ giữ tới commit để đóng học kỳ không chạy xuyên qua giao dịch đang ghi. G09 nối thêm điểm danh và các luồng lịch/thông báo/chat; G10–G13 tiếp tục theo kế hoạch.
