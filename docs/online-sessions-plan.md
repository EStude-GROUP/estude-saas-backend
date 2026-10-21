# Kế hoạch: Buổi học online

Trạng thái: bản đầu đã được triển khai trong source; xem [hướng dẫn API/vận hành](online-sessions/README.md). Chưa triển khai production.

## 1. Phạm vi bản đầu

Giáo viên tổ chức buổi học bổ trợ/rèn luyện trong môn học theo lớp đang được phân công. Giáo viên tạo phòng ở Zoom hoặc Google Meet, sau đó nhập đường dẫn vào EStude.

- Không cần quản trị viên duyệt từng buổi trong phạm vi được phân công.
- Mỗi buổi gắn với một `courseOfferingId`, xác định đúng lớp, môn và học kỳ.
- Mời cả lớp môn học hoặc một nhóm học sinh thuộc lớp môn học đó.
- Có lịch học, thông báo công bố/thay đổi/hủy và nhắc trước giờ học.
- Học sinh xem chi tiết và bấm “Vào học” để mở Zoom/Meet.
- Quản trị viên xem toàn trường, sửa hoặc hủy buổi khi được cấp quyền quản lý.

Chưa làm trong bản đầu: tạo phòng qua API Zoom/Google, OAuth, nhúng video, lịch lặp, buổi liên lớp, thu phí, lấy bản ghi, đồng bộ người tham dự/thời lượng, tự động ghi điểm danh và quy trình xin duyệt.

## 2. Luồng giao diện

### Giáo viên

Thêm tab **Buổi học online** trong không gian lớp môn học hiện tại, cạnh chủ đề môn học, bài kiểm tra, điểm số và trao đổi lớp.

Danh sách hiển thị tên buổi, nền tảng, lịch, người tổ chức, đối tượng tham gia và trạng thái. Có tìm kiếm, lọc trạng thái và nút “Tạo buổi học”.

Form tạo/sửa dùng popup với các trường:

| Trường | Quy tắc |
|---|---|
| Lớp môn học | Lấy từ ngữ cảnh hiện tại, hiển thị rõ lớp/môn/học kỳ |
| Tên buổi học | Bắt buộc |
| Nội dung/mục tiêu rèn luyện | Không bắt buộc |
| Nền tảng | Zoom hoặc Google Meet |
| Đường dẫn tham gia | Bắt buộc khi công bố; HTTPS và đúng nền tảng |
| Bắt đầu/kết thúc | Ngày giờ Việt Nam; kết thúc sau bắt đầu |
| Đối tượng | Cả lớp môn học hoặc chọn học sinh |
| Danh sách học sinh | Chỉ hiện khi chọn nhóm; có tìm kiếm, chọn nhiều |
| Trạng thái | Bản nháp hoặc Đã lên lịch |

Footer chỉ có **Hủy** và **Xác nhận**. Hủy đóng form mà không ghi dữ liệu. Xác nhận lưu toàn bộ trường trong một giao dịch; không có các nút “thêm”, “lưu tên”, “bắt đầu” độc lập bên trong form.

Trạng thái mặc định khi tạo là “Đã lên lịch”; có thể chọn “Bản nháp” để chuẩn bị trước. Sửa buổi đã công bố vẫn giữ công bố, trừ khi hủy buổi. Hủy buổi dùng popup nhập lý do với hai nút Xác nhận/Hủy.

### Học sinh

- Buổi đã công bố xuất hiện trong lớp môn học và lịch học hiện tại.
- Chi tiết gồm mục tiêu, giáo viên, giờ học, nền tảng và tình trạng buổi học.
- Nút “Vào học” mở từ 15 phút trước giờ bắt đầu đến giờ kết thúc.
- Chưa tới giờ: hiển thị thời điểm được vào. Quá giờ hoặc đã hủy: không cấp đường dẫn tham gia.
- Không thuộc đối tượng được mời thì không thấy buổi hoặc lấy được đường dẫn qua API.

### Quản trị viên

Có danh sách quản lý toàn trường với bộ lọc lớp/môn/học kỳ/giáo viên/trạng thái. Xem lịch sử chỉnh sửa, điều chỉnh và hủy buổi theo quyền. Không có hàng đợi duyệt trong bản đầu.

## 3. Quy tắc nghiệp vụ

### Trạng thái và thời gian

- Lưu trạng thái nghiệp vụ: `DRAFT`, `SCHEDULED`, `CANCELLED`.
- Với `SCHEDULED`, suy ra “Sắp diễn ra”, “Đang diễn ra”, “Đã kết thúc” theo giờ máy chủ. Không cần giáo viên bấm bắt đầu/kết thúc.
- Có thể chuẩn bị bản nháp theo quyền lập kế hoạch của lớp môn học. Công bố yêu cầu lớp môn học đang mở và học kỳ cho phép; lịch phải nằm trong học kỳ tương ứng.
- Không công bố một buổi đã qua giờ bắt đầu. Buổi đã kết thúc chỉ xem lịch sử.
- Không sửa/xóa lịch sử buổi đã công bố bằng hard delete. Chỉ xóa bản nháp; buổi đã công bố được hủy và lưu lý do.
- Lưu giờ UTC; hiển thị `Asia/Ho_Chi_Minh`, dùng `serverNow` cho trạng thái và điều kiện vào học.

### Đối tượng tham gia

- **Cả lớp:** danh sách được phép tham gia là học sinh đang có ghi danh hiệu lực trong lớp môn học tại thời điểm truy cập. Học sinh mới vào lớp được thấy buổi sắp tới.
- **Chọn nhóm:** lưu các học sinh được chọn; khi truy cập vẫn phải kiểm tra ghi danh còn hiệu lực.
- Rời lớp, bị khóa tài khoản hoặc bị bỏ khỏi danh sách mời thì không được lấy link ở yêu cầu tiếp theo.
- Không tạo thêm lớp môn học hoặc thay đổi ghi danh chỉ để tổ chức buổi bổ trợ.
- Giáo viên hết phân công không được tiếp tục sửa buổi đã tạo. Quản trị viên xử lý các buổi tương lai bị ảnh hưởng, bao gồm chọn lại người tổ chức còn được phân công.

### Quyền và đường dẫn

- Kiểm tra tenant, quyền thao tác, phân công môn/lớp hiện tại và quyền đối với buổi ở backend.
- Giáo viên được phân công xem buổi trong lớp môn học; người tổ chức được sửa/hủy buổi của mình khi vẫn còn phân công. Quản trị viên có quyền quản lý được xử lý toàn trường.
- Học sinh chỉ xem buổi công bố mình được mời. Phụ huynh không có quyền vào học trong bản đầu.
- Cấp đường dẫn qua endpoint tham gia sau khi kiểm tra lại quyền, trạng thái và thời gian. Không đưa link Zoom/Meet trực tiếp vào lịch hoặc nội dung thông báo.
- Xác thực hostname theo danh sách nền tảng được phép, không dùng kiểm tra chuỗi gần giống. Không truy cập URL từ backend để kiểm tra phòng.
- Ghi nhận “đã bấm Vào học” để tra cứu; thao tác này không chứng minh đã tham dự và không tự ghi vào sổ điểm danh.
- Hủy buổi trên EStude không tự đóng phòng bên Zoom/Meet. Quản lý người vào phòng thực tế thuộc nền tảng họp.

## 4. Thiết kế backend

Thêm module `internal/modules/onlinesessions`, tái sử dụng tenancy, identity, academic course scope, notifications và jobs hiện tại.

### Dữ liệu

Migration tenant mới bổ sung:

- `online_sessions`: lớp môn học, người tổ chức, người tạo, tên/mô tả, nền tảng, đường dẫn, giờ bắt đầu/kết thúc, chế độ đối tượng, trạng thái, revision, lý do/người/thời điểm hủy, timestamps.
- `online_session_recipients`: danh sách học sinh cho chế độ chọn nhóm, unique theo buổi/học sinh.
- `online_session_audits`: người thao tác, hành động, revision và thay đổi nghiệp vụ; không ghi mật khẩu phòng hoặc raw meeting URL vào log/audit phổ thông.
- `online_session_join_events`: lịch sử cấp đường dẫn cho người dùng, phục vụ tra cứu lượt bấm; không dùng làm bằng chứng điểm danh.

Thêm khóa ngoại, ràng buộc thời gian/trạng thái, index theo lớp môn học và thời gian; áp dụng tenant isolation và giới hạn quyền runtime theo cấu trúc repo hiện tại.

Quyền mới dự kiến: `online_sessions.read/create/update/cancel/manage`. Học sinh chỉ đọc/tham gia theo scope của mình; `manage` dành cho nhân sự quản lý. Bổ sung quyền vào catalog và nhóm mặc định bằng migration, giữ nguyên các nhóm tùy chỉnh đã được trường phân quyền riêng.

### API dự kiến

| API | Mục đích |
|---|---|
| `GET/POST /teacher/course-offerings/:id/online-sessions` | Danh sách/tạo trong lớp môn học |
| `GET/PATCH /teacher/online-sessions/:id` | Xem/sửa, PATCH có revision |
| `POST /teacher/online-sessions/:id/cancel` | Hủy với lý do và revision |
| `DELETE /teacher/online-sessions/:id` | Chỉ xóa bản nháp |
| `POST /teacher/online-sessions/:id/join` | Giáo viên lấy link đã được kiểm quyền |
| `GET /student/course-offerings/:id/online-sessions` | Buổi công bố học sinh được tham gia |
| `GET /student/online-sessions/:id` | Chi tiết đã lọc theo người học |
| `POST /student/online-sessions/:id/join` | Kiểm tra lại quyền/giờ, cấp link, ghi lượt bấm |
| `GET /online-sessions` | Danh sách toàn trường, yêu cầu quyền quản lý |
| `GET/PATCH /online-sessions/:id` | Quản trị xem/sửa theo quyền quản lý |
| `POST /online-sessions/:id/cancel` | Quản trị hủy buổi |

Tạo/sửa lưu đối tượng tham gia, audit và sự kiện thông báo trong cùng transaction. Dùng khóa/revision để tránh ghi đè khi hai người cùng sửa; chống tạo trùng và gửi thông báo trùng khi retry theo cơ chế idempotency của hệ thống.

## 5. Lịch và thông báo

- Bổ sung nguồn `ONLINE_SESSION` vào `internal/modules/calendar/service.go`, đăng ký cùng các nguồn đang có ở `internal/transport/httpapi/server.go`.
- Mở rộng `types/calendar.ts` và giao diện lịch học sinh; sự kiện dẫn tới trang chi tiết trong EStude.
- Khoảng truy vấn lịch lấy các buổi có thời gian giao với khoảng xem, bao gồm buổi qua nửa đêm.
- Cập nhật revision lịch theo cơ chế hiện tại khi công bố, đổi lịch, thay đối tượng hoặc hủy.
- Gửi thông báo trong ứng dụng khi công bố, đổi giờ/link, thay đối tượng và hủy. Nếu bỏ học sinh khỏi nhóm, thông báo cũ không tiếp tục cấp quyền truy cập.
- Nhắc trước 15 phút bằng job hiện tại. Job phải kiểm tra revision mới nhất, trạng thái và người nhận còn hợp lệ; thay lịch/hủy không được làm job cũ gửi nhầm hoặc gửi lặp.
- Không bắt buộc email, OTP hoặc cài đặt email để nhận thông báo và vào học. Chưa gửi thông báo phụ huynh trong bản đầu.

## 6. Các bước triển khai

1. **Backend và phân quyền:** migration, model/service, API, scope lớp môn học, lifecycle, revision, audit và kiểm tra URL. Hoàn thành integration test trước khi nối giao diện.
2. **Giao diện giáo viên:** tab mới, danh sách, popup tạo/sửa, chọn học sinh, hủy buổi và mở phòng. Toàn bộ form lưu bằng một lần xác nhận.
3. **Giao diện học sinh và lịch:** danh sách/chi tiết, nút Vào học có điều kiện, nguồn sự kiện lịch và trạng thái theo giờ máy chủ.
4. **Thông báo và quản trị:** công bố/đổi lịch/hủy, job nhắc trước giờ và trang quản lý toàn trường.
5. **Kiểm thử và triển khai:** chạy kiểm tra, kiểm tra UI, triển khai migration/backend rồi frontend. Buổi online không làm thay đổi điểm hoặc sổ điểm danh hiện có.

## 7. Điều kiện nghiệm thu

- Giáo viên được phân công tạo được buổi cho cả lớp hoặc nhóm; không cần duyệt. Giáo viên ngoài phạm vi bị từ chối kể cả gọi API trực tiếp.
- Hủy popup không ghi dữ liệu; xác nhận lưu đầy đủ, retry không tạo buổi/thông báo trùng.
- Học sinh ngoài nhóm, rời lớp, khác tenant, buổi nháp/hủy hoặc ngoài giờ tham gia không lấy được link.
- Phân biệt đúng hai lớp môn học cùng lớp/môn nhưng khác học kỳ hoặc nhóm.
- Đổi giờ/hủy cập nhật lịch và thông báo; job cũ không nhắc sai lịch.
- Trạng thái đúng ở mốc trước 15 phút, đúng giờ bắt đầu/kết thúc và khi qua ngày.
- Quản trị xem/hủy theo quyền, người tổ chức hết phân công mất quyền sửa; audit được giữ lại.
- Lượt bấm không tự ghi nhận có mặt, điểm số hay tiến độ hoàn thành bài học.
- Có integration test trên PostgreSQL cô lập cho tenant/scope/revision/lifecycle/notifications; frontend test cho form, đối tượng tham gia và nút vào học. Kiểm tra UI trên desktop và điện thoại.

## 8. Giai đoạn sau

Sau khi bản đầu ổn định mới cân nhắc: lịch lặp, điểm danh có xác nhận của giáo viên, đồng bộ tham dự/bản ghi qua API, nhắc lịch phụ huynh, nhóm bổ trợ có sẵn và yêu cầu duyệt theo cấu hình trường. Buổi liên lớp cần thiết kế phạm vi và phê duyệt riêng; không mở quyền này chỉ bằng cách bỏ qua kiểm tra phân công.
