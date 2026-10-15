# Kết quả triển khai năm học, học kỳ, điểm và phụ huynh

Ngày cập nhật: 13/10/2026.

Đã triển khai trong mã nguồn backend và frontend theo kế hoạch **bảng kết quả nội bộ LMS**. Dữ liệu của môi trường phát triển đã được chuẩn bị và kiểm tra lại. Chưa triển khai lên máy chủ production.

## 1. Năm học và học kỳ

- Tạo năm học cần nhập ngày bắt đầu, ngày kết thúc cho cả HK1 và HK2. Hai kỳ phải nằm trong năm học, đúng thứ tự và không chồng lấn.
- Ngày nhập trên giao diện được xử lý theo giờ Việt Nam. Ngày kết thúc bao gồm hết ngày đã chọn.
- Học kỳ đi lần lượt qua bốn trạng thái: **Sắp diễn ra → Đang diễn ra → Đã kết thúc → Đã khóa**.
- Khi kỳ đã kết thúc, học sinh không bắt đầu bài mới; giáo viên vẫn chấm và công bố kết quả bài cũ. Khi kỳ đã khóa, kết quả chỉ được xem.
- Trước khi kết thúc hoặc khóa kỳ, quản trị viên xem danh sách việc còn tồn để xử lý. Việc khóa kỳ yêu cầu xử lý xong bài cần chấm và thay đổi chưa công bố.
- Chỉ có một năm học đang hoạt động và một kỳ đang hoạt động trong năm đó. Mở năm mới cần đóng năm cũ rõ ràng; hệ thống không tự đóng năm cũ.
- Năm học chỉ kết thúc khi hai kỳ đã khóa. Phiên bản này chưa có thao tác mở lại kỳ đã kết thúc hoặc đã khóa.

## 2. Điểm nội bộ

Mỗi hoạt động có mục đích riêng: **Đánh giá thường xuyên, Luyện tập, Thi thử giữa kỳ, Thi thử cuối kỳ**, hoặc **Dữ liệu cũ cần xác nhận**.

- Trung bình nội bộ chỉ dùng bài đánh giá thường xuyên đã công bố. Mỗi bài có trọng số bằng nhau; điểm được quy đổi về thang 10 và làm tròn ở kết quả cuối.
- Điểm 0 được tính đúng. Chưa làm, chưa chấm, thiếu bài và được miễn không tự chuyển thành điểm 0.
- Một bài có nhiều lượt làm chỉ đóng góp một điểm đại diện: lượt đã chấm hoàn tất có tỷ lệ điểm cao nhất. Thi bù vẫn gắn với hoạt động gốc.
- Điểm và nhận xét có bản nháp, bản công bố riêng. Giáo viên sửa nháp thì học sinh/phụ huynh vẫn thấy bản đã công bố trước đó; công bố lại mới thay đổi kết quả được xem.
- Môn nhận xét hiển thị Đạt/Chưa đạt, không tự quy đổi thành trung bình số.
- Tiến độ hoàn thành được tính riêng với công bố điểm. Luyện tập và thi thử có nhóm thống kê riêng.
- Bảng mới có cấu hình nhẹ theo lớp, môn và kỳ. Bảng cũ được giữ lại để xem lịch sử; không tự trộn công thức có hệ số vào kết quả nội bộ.

## 3. Phụ huynh và các màn hình

- Học sinh, phụ huynh, giáo viên và quản trị viên đã có màn kết quả nội bộ dùng cùng quy tắc tính.
- Có bộ lọc năm học, học kỳ, lớp, môn; danh sách hoạt động có phân trang.
- Phụ huynh chỉ xem được con có liên kết **đã xác minh, đang hoạt động**. Mỗi lần gọi API đều kiểm tra lại liên kết.
- Liên kết chờ duyệt, bị từ chối, bị thu hồi hoặc thiếu trạng thái không được đọc điểm. Liên kết cũ thiếu trạng thái xuất hiện trong danh sách chờ quản trị viên xác minh.
- Dữ liệu gửi cho học sinh/phụ huynh chỉ có điểm và nhận xét công bố. Đổi con sẽ đặt lại bộ lọc và bỏ qua phản hồi cũ để tránh lẫn kết quả.
- Chuyển lớp và lưu trữ hoạt động vẫn giữ lịch sử kết quả đã công bố.

## 4. Dữ liệu cũ đã được kiểm tra

Kết quả audit sau chuẩn bị dữ liệu ở môi trường phát triển:

| Nội dung | Kết quả |
| --- | --- |
| Năm học / học kỳ | 1 năm, 2 kỳ |
| Bảng kết quả / hoạt động điểm | 1 bảng, 17 hoạt động |
| Xung đột lịch hoặc sai ngữ cảnh lớp–năm–kỳ | 0 |
| Cờ hoạt động cần chuẩn hóa | 0 |
| Bảng cũ còn thiếu dấu nhận diện | 0 |
| Hoạt động cần xác nhận mục đích | **17** |
| Liên kết phụ huynh cần xác minh | **1** |

Đã chuẩn hóa cờ hoạt động theo trạng thái và đánh dấu bảng cũ/hoạt động chưa rõ mục đích. Script không sửa điểm nguồn, ngày lịch sử, bản điểm công bố hoặc tự duyệt liên kết phụ huynh.

Bản sao lưu metadata trước cập nhật được lưu tại `backups/internal-results/calendar-metadata-2026-10-13T08-20-27-911Z.json` trong backend. Đây là bản sao lưu metadata phục vụ đối chiếu, không phải bản sao lưu toàn bộ cơ sở dữ liệu. Thư mục này được loại khỏi Git.

### Hai việc cần quản trị viên xác nhận

1. Mở cấu hình bảng kết quả của lớp/môn/kỳ, vào **Xác nhận mục đích hoạt động cũ**. Đối chiếu từng bài gốc, chọn mục đích, nhập lý do và xác nhận. Hệ thống ghi lịch sử thao tác; điểm công bố được thống kê theo nhóm vừa xác nhận. Hoạt động tổng hợp kiểu legacy không hỗ trợ phân loại trực tiếp ở thao tác này.
2. Mở danh sách liên kết phụ huynh chờ duyệt, kiểm tra thông tin và duyệt hoặc từ chối liên kết còn thiếu trạng thái. Chỉ liên kết đã được duyệt mới xem được kết quả của con.

Hai nhóm dữ liệu này chưa được tự xác nhận vì cần thông tin nghiệp vụ thực tế. Chúng không ngăn sử dụng hoạt động mới có mục đích rõ ràng và liên kết phụ huynh đã xác minh.

## 5. Kiểm tra đã thực hiện

- Backend: **101 bộ kiểm thử, 1.127 kiểm thử đạt**; build đạt.
- Kiểm thử tích hợp HTTP với MongoDB: đạt. Đã kiểm tra hai con, quyền đọc, bộ lọc, điểm nháp/điểm công bố, lưu trữ và thu hồi liên kết. Dữ liệu thử được rollback sau khi chạy.
- Frontend: **33 kiểm thử liên quan đạt** cho kết quả nội bộ, phụ huynh, bảng điểm và bài tập; build đạt.
- Kiểm tra lint trên các file TypeScript/JavaScript đã thay đổi và kiểm tra lỗi khoảng trắng trong diff đạt.
- Audit sau cập nhật đạt, không có xung đột lịch/ngữ cảnh.

Kiểm thử tích hợp dùng tài khoản giả lập ở tầng kiểm thử để kiểm tra API và dữ liệu; chưa nghiệm thu đăng nhập JWT hoặc thao tác qua trình duyệt thật với đủ bốn vai trò.

## 6. Khi đưa lên môi trường khác

1. Sao lưu cơ sở dữ liệu của môi trường đích và đưa mã nguồn backend/frontend đã kiểm tra lên môi trường đó.
2. Trong backend, chạy `npm run prisma:generate` và `npm run internal-results:db:audit`.
3. Xử lý xung đột được audit báo ra trước. Khi audit không còn xung đột lịch/ngữ cảnh, chạy `npm run internal-results:db:prepare`, rồi chạy lại audit để đối chiếu.
4. Build và khởi động lại backend/frontend theo quy trình của môi trường đích.
5. Đăng nhập từng vai trò để nghiệm thu: chuyển kỳ, chấm nốt kỳ cũ, công bố lại điểm, đổi con và thu hồi liên kết. Quản trị viên xác nhận riêng dữ liệu cũ chưa rõ.

AI phân tích chủ đề, khóa học CourseOffering và quy trình mở lại kỳ đã khóa nằm ngoài đợt cập nhật này.
