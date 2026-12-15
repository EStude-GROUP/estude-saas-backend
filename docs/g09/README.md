# G09 — Điểm danh, lịch, thông báo và chat

**ACCEPTED 16/10/2026.** G09 chuyển 18 API, 9 model nghiệp vụ và 3 work package sang Go; nối 6 trang và chat trong lớp của giáo viên/học sinh. Xem [API](#api), [vận hành](#van-hanh).

Điểm danh chốt danh sách học sinh khi tạo buổi, kiểm tra phiên bản từng lần lưu/chốt/mở lại và giữ nhật ký. Học sinh/phụ huynh chỉ đọc kết quả đã chốt; buổi mở lại hiển thị đang rà soát. Không thể hoàn thành/khóa học kỳ khi còn buổi chưa chốt.

Thông báo giữ riêng trạng thái đọc của từng người nhận. Hạn riêng, cửa sổ thi, mốc mở bài học đã được chia sẻ và điểm danh được tổng hợp theo ngày Việt Nam. Chat Go dùng JSON WebSocket; client Next, proxy local và cấu hình Nginx được cập nhật cùng giao thức. Lịch sử tin nhắn là nguồn bền vững để đồng bộ lại khi mất kết nối.

Chat tải 40 tin gần nhất qua HTTP song song với kết nối WebSocket, không chờ join để hiển thị. Client giữ tối đa 40 tin của 8 phòng trong RAM trong 2 phút, tách theo trường/tài khoản/lớp và xóa khi đăng xuất; không lưu nội dung vào localStorage. Luôn kiểm tra quyền lại qua HTTP; mất quyền xóa lịch sử đang hiển thị. Cuộn gần đầu danh sách mới tải thêm 40 tin cũ bằng cursor `(createdAt,id)`, giữ vị trí đọc khi thêm tin phía trên. Sau khi join/reconnect, tải các tin mới bị lỡ theo cursor, gộp theo ID để không trùng; gửi tin chỉ mở khi phòng đã đồng bộ. Backend đọc tệp đính kèm theo cả trang trong một truy vấn.

<a id="api"></a>

## Hợp đồng G09

Giữ 18 method/path/status thành công của [matrix G00](../g00/api-contract-matrix.json). Mọi route HTTP yêu cầu token, phiên hoạt động, đúng tenant/portal và quyền hiện hành.

| Nhóm | Route dưới `/api/v1` | Quyền |
|---|---|---|
| Điểm danh | `GET/POST /attendance/classes/:classId/sessions` | attendance.read/update |
| Chi tiết, nhật ký | `GET /attendance/sessions/:id`, `GET .../:id/audit` | attendance.read |
| Vòng đời | `POST .../:id/open`, `PUT .../:id/records`, `POST .../:id/finalize`, `POST .../:id/reopen` | attendance.update |
| Lịch sử | `GET /attendance/me`, `GET /attendance/children/:studentId` | attendance.read + chủ thể/liên kết ACTIVE |
| Thông báo | `POST /notifications/class`, `POST /notifications/system` | notifications.send/broadcast + vai trò/phân công |
| Hộp thư | `GET /notifications/me`, `PATCH /notifications/:id/read` | notifications.read + người nhận |
| Calendar học sinh | `GET /student/calendar?from=YYYY-MM-DD&to=YYYY-MM-DD` | learning.read + STUDENT |
| Lịch giảng dạy | `GET /teacher/calendar?from=YYYY-MM-DD&to=YYYY-MM-DD` | teaching.read + TEACHER |
| Chat HTTP | `GET /classes/:classId/chat/messages` | class_chat.read + thành viên hiện tại |
| Tệp chat | `POST /classes/:classId/chat/attachments/upload-url` | class_chat.read + class_chat.send + thành viên |
| URL tệp | `GET /classes/chat/attachments/:attachmentId/url?preview=true` | class_chat.read + thành viên |

POST thành công trả 201, GET/PUT/PATCH trả 200. Điểm danh ghi bắt buộc `expectedUpdatedAt`, `expectedReopenedCount`; tab cũ trả 409. Buổi OPEN sửa sau mở lại và lệnh reopen cần lý do ít nhất 3 ký tự. Khóa học kỳ trả 409 theo hợp đồng học vụ Go. Lịch sử buổi UNDER_REVIEW không trả dấu/note đang sửa. Danh sách tối đa 100; marks tối đa 200. Ngày tạo và slot chuẩn hóa có unique constraint.

Calendar nhận 1–62 ngày, bao gồm ngày `to` theo Asia/Ho_Chi_Minh, chuyển thành khoảng UTC có mốc kết thúc exclusive. Kiểu cũ ASSIGNMENT_DEADLINE/EXAM giữ nguyên; bổ sung LESSON_AVAILABLE (mốc mở bài học đang được chia sẻ) và ATTENDANCE. Ngày khả dụng không được suy diễn thành thời khóa biểu lên lớp. Mỗi nguồn tự chiếu trạng thái/quyền/override qua module port; không trả câu hỏi/đáp án. `academicRevision` là revision học vụ, không phải revision mọi nguồn.

Lịch giáo viên trả buổi online đã lên lịch/đã hủy và bài kiểm tra đã công bố trong phạm vi phân công hiện hành; mỗi nguồn còn yêu cầu quyền đọc tương ứng (`online_sessions.read`, `exams.read`). Bản nháp, phòng họp trực tiếp, câu hỏi và đáp án không nằm trong projection lịch. `sourceUrl` dẫn tới chi tiết trên portal giáo viên. Giao diện đánh dấu ngày mở/đóng bài kiểm tra, dùng múi giờ Việt Nam, lọc theo môn/loại và tải lại khi đổi tháng hoặc quay về tab.

`GET /teacher/online-sessions` không có course ID trả tất cả buổi thuộc các môn học theo lớp giáo viên đang được phân công, gồm bản nháp; vẫn kiểm tra từng course trước khi trả dữ liệu. Bộ lọc course là tùy chọn. Tạo buổi vẫn bắt buộc course ID và quyền `online_sessions.create`; giáo viên chỉ tạo với chính mình là người tổ chức.

### Giao thức WebSocket Go

`GET /api/v1/class-chat/ws`, Origin phải đúng host/portal. Trong 5 giây đầu gửi `{"event":"auth","token":"<access token>"}`. Không đặt JWT trong URL, query hoặc localStorage. Server trả `{event:"connect",payload:{ok:true}}`; token hết hạn/phiên bị thu hồi phát `chat:error` rồi đóng. Client refresh token và kết nối lại.

Lệnh có `{id,event,payload}`. `event` là `class:join`, `class:leave`, `class:message` hoặc `ping`; join/leave có `{classId}`. Message có `{classId,clientMessageId,content,attachments}`; UUID client giữ nguyên khi gửi lại. Server ACK `{event:"ack",id,payload:{ok:true,message?}}` hoặc `{ok:false,code,message}`. Tin mới phát `class:message`. Tối đa 60 lệnh/phút/kết nối, 8 phòng, frame 64 KiB, nội dung 2.000 ký tự, 5 tệp, mỗi tệp 10 MiB.

Client join trước rồi lấy REST history, hợp nhất theo ID. Cursor `(createdAt,id)` hỗ trợ before/beforeId hoặc after/afterId, mặc định 40, tối đa 100. Phải join trước khi gửi. Server kiểm tra lại từng peer trước khi lấy dữ liệu phát, mọi lần gửi/lấy lịch sử/mở tệp và mỗi giây khi đang kết nối. Room được cô lập bởi tenant context và class ID; không có bộ nhớ room dùng chung giữa tenant.

Tệp upload trả `s3Key` opaque UUID của reservation, không phải khóa object tùy ý. Gửi tin xác minh chủ sở hữu/lớp/kích thước, seal byte trước khi bind trong transaction. Tệp dùng purpose CHAT, generic confirm/download không truy cập được. Raster PNG/JPEG/GIF/WebP được kiểm byte/giới hạn pixel trước preview; AVIF và loại còn lại tải xuống. Signed URL sống 60 giây; URL đã cấp còn hiệu lực tới hết TTL.

<a id="van-hanh"></a>

## Vận hành G09

Tenant migration `010_engagement.sql` bổ sung calendar revision, điểm danh, lịch sử thông báo và chat. Control 001–004/tenant 001–009 không đổi checksum. Cập nhật API, worker, dispatcher, scheduler, control và provisioner cùng phiên bản sau khi migrate bằng owner. Không xóa volume hoặc sửa migration đã áp dụng.

```bash
make build
make migrate
make up
make control-up
make test-g09
```

FE vẫn chạy `npm run dev:saas`, `NEXT_PUBLIC_API_URL=/api/v1`. Khởi động lại lệnh này để nạp proxy có WebSocket. Giáo viên dùng `/teacher/attendance`, `/teacher/notifications`, tab Trao đổi lớp; học sinh dùng `/student/activity`, `/student/calendar`, tab Trao đổi lớp. Hai trang admin `/admin/settings/attendance` và `/admin/settings/notifications` hiển thị chính sách điểm danh và gửi thông báo hệ thống; không giả vờ lưu cấu hình GPS/QR chỉ có ở UI cũ. SaaS admin độc lập không thay đổi.

Tệp chat cần S3-compatible đã cấu hình. Upload PUT phải hoàn tất trước khi gửi; máy chủ seal phiên bản riêng và giữ quota. Thay staging sau đó không thay nội dung tin. Cấu hình edge local và mẫu production đã chuyển tiếp Upgrade/Connection; timeout đọc 90 giây, client heartbeat mỗi 25 giây.

Delivery chat đọc phần tăng thêm của PostgreSQL mỗi giây trên từng kết nối đã xác thực. Advisory lock theo lớp tạo thứ tự commit/cursor bền vững; vì vậy nhiều API instance không phụ thuộc một hub trong RAM hay Redis pub/sub dễ mất tin. Phải kiểm tải/query budget và cân nhắc cơ chế đánh thức theo outbox ở G13 trước production lớn. Không giữ DB connection trong lúc chờ frame hoặc ghi socket. Không có tác vụ nền legacy mới ở G09; outbox/inbox hiện có tiếp tục bảo đảm retry thông báo.

AcademicCalendarState được giữ trong `academic_calendar_state`: revision tăng cùng transaction học vụ dưới gate độc quyền. Notification/NotificationRecipient được biểu diễn bằng hàng recipient trong `notifications`, có `notification_id` chung và unique `(notification_id,recipient_id)`; trạng thái đọc không dùng chung. Cách biểu diễn này giữ tương thích welcome và thông báo tự động từ G02–G08.

`ESTUDE_G09_API_ONLY=1 make test-g09` chạy mọi API regression; mặc định thêm Chrome sau một process fixture riêng. `ESTUDE_G09_SKIP_BUILD=1` chỉ dùng nếu FE Go đã build từ đúng source. G10–G13 tiếp tục theo kế hoạch.

Frontend hiện chỉ kết nối Go; đã bỏ selector `NEXT_PUBLIC_BACKEND` và dependency Socket.IO. `npm run dev` mặc định chạy SaaS, API `/api/v1`. Các phần AI/Study Coach/hỗ trợ học tập chưa nghiệm thu được kiểm soát bằng `estude-frontend/lib/features.ts`, không dựa vào ngôn ngữ backend.

Chạy `make test-g09` để kiểm hành vi hiện tại. Output local ở `/tmp/estude-g09-evidence`; có thể đổi bằng `ESTUDE_G09_EVIDENCE_DIR`.
