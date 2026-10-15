# Kế hoạch cập nhật năm học, học kỳ, điểm số và phụ huynh

Ngày lập: 13/10/2026.

Đây là bản kế hoạch dễ đọc để thống nhất cách hệ thống hoạt động trước khi lập trình.

Đã triển khai mã nguồn theo kế hoạch. Xem [kết quả triển khai và các việc cần xác nhận dữ liệu cũ](ket-qua-trien-khai-hoc-ky-diem-va-phu-huynh.md).

## Mục tiêu

Hệ thống cần trả lời được ba câu hỏi:

1. Học sinh đang học năm nào, học kỳ nào?
2. Trong học kỳ đó, học sinh đã làm những bài nào và kết quả ra sao?
3. Phụ huynh được xem những kết quả nào của con?

Điểm trong hệ thống là **kết quả học tập nội bộ LMS**. Phiên bản này tập trung vào điểm từng bài, tiến độ học tập và kết quả theo môn, học kỳ.

## Phần 1 — Quản lý năm học và học kỳ

### Cách hoạt động

- Quản trị viên tạo năm học, ví dụ 2026–2027.
- Khi tạo năm học, nhập thời gian của Học kỳ 1 và Học kỳ 2.
- Mỗi lớp thuộc một năm học cụ thể. Lớp 10A1 của hai năm học khác nhau có danh sách học sinh riêng.
- Mỗi bài được giao phải thuộc đúng lớp, môn và học kỳ.
- Mỗi thời điểm có tối đa một năm học và một học kỳ đang hoạt động.
- Học sinh lên lớp hoặc chuyển lớp vẫn xem được kết quả đã có ở lớp cũ.

### Bốn trạng thái học kỳ

| Trạng thái | Ý nghĩa |
| --- | --- |
| Sắp diễn ra | Chuẩn bị lớp, môn, bài học và lịch kiểm tra |
| Đang diễn ra | Giáo viên giao bài; học sinh làm bài; giáo viên chấm và trả kết quả |
| Đã kết thúc | Học sinh không bắt đầu bài mới; giáo viên vẫn chấm và trả kết quả những bài đã làm |
| Đã khóa | Kết quả đã chốt, mọi người chỉ được xem |

Ví dụ: HK1 kết thúc, HK2 bắt đầu. Giáo viên vẫn có thể chấm nốt bài HK1. Khi đã xử lý xong các bài và công bố kết quả, quản trị viên khóa HK1.

Trước khi kết thúc hoặc khóa học kỳ, hệ thống hiển thị những việc còn tồn: bài đang làm, lịch nhận bài chưa đóng, bài chưa chấm hoặc điểm sửa chưa công bố.

### Những điều cần giữ đúng

- Ngày của hai học kỳ nằm trong năm học và không chồng lên nhau.
- Bài thuộc HK1 thì vẫn thuộc HK1 dù được chấm vào thời gian HK2.
- Mở năm học mới không tự làm mất hoặc đóng kết quả năm cũ.
- Năm học chỉ kết thúc sau khi hai học kỳ đã khóa và các việc liên quan đã được xử lý.

## Phần 2 — Điểm số trong học kỳ

### Chia kết quả thành các nhóm

Khi giáo viên tạo bài, chọn mục đích sử dụng:

| Nhóm bài | Cách dùng kết quả |
| --- | --- |
| Bài đánh giá thường xuyên nội bộ | Tính điểm trung bình nội bộ theo môn và học kỳ |
| Bài luyện tập | Theo dõi luyện tập riêng |
| Thi thử giữa kỳ hoặc cuối kỳ | Theo dõi kết quả thi thử riêng |

Giáo viên có thể giao cả ba nhóm. Việc dùng AI tạo câu hỏi không quyết định bài thuộc nhóm nào.

### Cách tính điểm trung bình

Mỗi bài đánh giá đóng góp một điểm. Nếu bài dùng thang điểm khác 10, hệ thống quy đổi về thang 10 trước khi tính.

Ví dụ:

| Bài | Nhóm | Điểm | Tính vào trung bình nội bộ? |
| --- | --- | --- | --- |
| Kiểm tra Mệnh đề | Đánh giá thường xuyên | 8 | Có |
| Kiểm tra Hàm số | Đánh giá thường xuyên | 7 | Có |
| Kiểm tra Vectơ | Đánh giá thường xuyên | 6 | Có |
| Luyện tập Vectơ | Luyện tập | 9 | Không |
| Thi thử giữa kỳ | Thi thử | 8 | Không |

Điểm trung bình nội bộ là **(8 + 7 + 6) / 3 = 7,0**.

### Quy tắc làm bài và trả điểm

- Nếu một bài cho làm nhiều lần, đề xuất lấy điểm cao nhất trong các lần đã chấm xong. Bài đó vẫn chỉ được tính một lần.
- Điểm 0 là một kết quả hợp lệ.
- Chưa làm hoặc chưa chấm thì hiển thị đúng trạng thái, không tự đổi thành điểm 0.
- Học sinh được miễn bài thì bài đó không tính vào nghĩa vụ hoàn thành.
- Giáo viên lưu điểm nháp trước, sau đó công bố để học sinh và phụ huynh xem.
- Khi giáo viên sửa điểm, kết quả đã công bố vẫn giữ nguyên cho đến lần công bố tiếp theo.

Ví dụ: đã công bố 7 điểm → giáo viên sửa nháp thành 8 → phụ huynh vẫn thấy 7 → giáo viên công bố lại → phụ huynh thấy 8.

### Những gì cần hiển thị

Mỗi môn, mỗi học kỳ có:

- Điểm từng bài đã công bố.
- Điểm trung bình nội bộ.
- Số bài được giao, đã hoàn thành, chưa hoàn thành và đã công bố điểm.
- Kết quả luyện tập và thi thử ở các nhóm riêng.
- Nhận xét đã công bố của giáo viên.

Ví dụ: **Điểm trung bình: 7,0/10 · Hoàn thành: 4/5 bài · Đã công bố điểm: 3/5 bài**.

Màn tổng quan và màn chi tiết phải hiển thị cùng kết quả. Trong bản đầu, phần cả năm cho xem HK1 và HK2 riêng; chưa tính điểm tổng kết cả năm hoặc xếp loại học lực.

## Phần 3 — Phụ huynh xem kết quả

### Luồng sử dụng

**Chọn con → Chọn năm học → Chọn học kỳ → Chọn lớp/môn → Xem từng bài.**

Phụ huynh được xem:

- Điểm và nhận xét giáo viên đã công bố.
- Điểm trung bình nội bộ theo môn, học kỳ.
- Tiến độ hoàn thành bài được giao.
- Kết quả luyện tập, thi thử được phép công khai.
- Lịch sử các năm học và lớp cũ của con.

### Quyền xem

- Tài khoản phụ huynh phải có liên kết đang được chấp nhận với học sinh.
- Liên kết đang chờ duyệt, bị từ chối hoặc bị thu hồi không được xem điểm.
- Mỗi lần tải kết quả đều kiểm tra lại quyền xem, kể cả khi phụ huynh dùng đường dẫn đã lưu.
- Phụ huynh chỉ xem dữ liệu của con được chọn.
- Chuyển sang con khác phải bỏ dữ liệu của con trước, tránh hiển thị lẫn kết quả.
- Điểm nháp và nhận xét chưa công bố không xuất hiện trong dữ liệu gửi cho phụ huynh.

## Thứ tự thực hiện

| Bước | Cần làm | Khi nào được coi là hoàn thành? |
| --- | --- | --- |
| 1. Kiểm tra dữ liệu cũ | Xác định bài nào đã có học kỳ, mục đích và điểm rõ ràng; kiểm tra liên kết phụ huynh | Có danh sách dữ liệu dùng được và dữ liệu cần xác nhận thêm |
| 2. Cập nhật năm học, học kỳ | Sửa lịch và trạng thái; tách kết thúc học kỳ với khóa điểm | Chuyển học kỳ đúng, giáo viên chấm nốt được, lịch sử vẫn còn |
| 3. Cập nhật điểm nội bộ | Phân nhóm bài; tính trung bình; thống nhất điểm nháp và công bố | Điểm đúng, nhiều lượt không tính trùng, các màn hiển thị thống nhất |
| 4. Cập nhật giao diện và quyền xem | Sửa màn quản trị viên, giáo viên, học sinh và phụ huynh | Chọn đúng năm/kỳ/môn; phụ huynh chỉ xem kết quả công bố của đúng con |
| 5. Kiểm thử và chuyển dữ liệu | Thử các tình huống; chuyển dữ liệu cũ đã xác định rõ | Không mất lịch sử, không tính nhầm điểm, không lộ dữ liệu của học sinh khác |

## Các tình huống phải kiểm tra

1. HK1 kết thúc nhưng còn bài cần chấm.
2. HK2 bắt đầu trong khi giáo viên chấm nốt HK1.
3. Khóa kỳ rồi có người cố sửa điểm.
4. Bài có điểm 0, chưa làm, chưa chấm hoặc được miễn.
5. Một bài làm nhiều lần, có cả thi bù và chấm lại.
6. Giáo viên sửa điểm nhưng chưa công bố lại.
7. Học sinh chuyển lớp hoặc lên lớp trong năm học mới.
8. Phụ huynh có hai con cùng lớp và chuyển qua lại giữa hai con.
9. Liên kết phụ huynh bị thu hồi nhưng người dùng vẫn mở đường dẫn cũ.
10. Bài cũ thiếu học kỳ hoặc chưa rõ mục đích sử dụng.

## Phạm vi lần cập nhật này

Tập trung hoàn thành ba phần: **năm học/học kỳ, điểm nội bộ và phụ huynh xem kết quả**. Giữ lại kết quả cũ để đối chiếu; dữ liệu chưa rõ thì đưa vào danh sách cần xác nhận, không tự đoán hoặc tự công bố.

Các chức năng AI phân tích chủ đề yếu và lập lộ trình ôn tập chi tiết có thể thực hiện sau khi ba phần này hoạt động ổn định.
