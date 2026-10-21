# Buổi học online

Giáo viên tổ chức buổi học bổ trợ trong lớp môn học được phân công bằng link Google Meet/Zoom tự tạo. Không cần quản trị viên duyệt. Chức năng không tạo phòng qua API nền tảng, không đồng bộ người tham dự và không tự ghi điểm danh/điểm số.

## Cách sử dụng

- Giáo viên: menu **Buổi học online** → chọn lớp môn học → **Tạo buổi học**; hoặc mở môn học được phân công → tab **Buổi học online**. Nhập lịch theo giờ Việt Nam, link tham gia và chọn cả lớp hoặc một nhóm. Popup lưu toàn bộ bằng Xác nhận; Hủy không ghi dữ liệu.
- Học sinh: tab Buổi học online trong môn học, hoặc Lịch học tập/thông báo → chi tiết buổi học. Có thể mở phòng từ 15 phút trước giờ bắt đầu đến trước giờ kết thúc.
- Quản trị: menu Buổi học online. Lọc lớp/môn/học kỳ/giáo viên/trạng thái; xem lịch sử, thay người tổ chức đang được phân công, chỉnh sửa hoặc hủy buổi còn hiệu lực. Chọn một lớp môn học để tạo buổi mới.
- “Lượt bấm Vào học” chỉ ghi nhận cấp link mở phòng; không xác nhận tham dự. Hủy ở EStude không tự đóng phòng Zoom/Meet đã tạo.

## API

Prefix `/api/v1`; authentication và tenant/portal như các module hiện tại. API giáo viên dùng `/teacher`, học sinh dùng `/student`, quản trị không có prefix vai trò.

| Method/path | Quy tắc |
|---|---|
| GET `/teacher/course-offerings/:id/online-sessions` | Giáo viên được phân công xem các buổi thuộc lớp môn học |
| POST cùng path | Tạo buổi, `requestKey` UUID chống lặp; mặc định frontend công bố `SCHEDULED` |
| GET `/teacher/course-offerings/:id/online-session-roster` | Học sinh ghi danh còn hiệu lực và giáo viên được phân công |
| GET/PATCH `/teacher/online-sessions/:id` | Xem/sửa; chỉ người tổ chức hiện còn phân công được sửa, PATCH bắt buộc revision |
| POST `/teacher/online-sessions/:id/cancel` | `{revision,reason}`; chỉ hủy buổi đã công bố chưa kết thúc |
| DELETE `/teacher/online-sessions/:id` | `{revision}`; soft delete bản nháp |
| GET `/teacher/online-sessions/:id/history` | Audit và tổng lượt bấm mở phòng theo người dùng |
| POST `/teacher/online-sessions/:id/join` | Cấp `{url,meetingPasscode}` theo khung giờ; kiểm tra quyền và lịch hiện tại |
| GET `/student/course-offerings/:id/online-sessions` | Chỉ buổi đã công bố/hủy học sinh được mời và còn ghi danh |
| GET `/student/online-sessions/:id` | Không trả meetingUrl, meetingPasscode hoặc danh sách học sinh khác |
| POST `/student/online-sessions/:id/join` | Kiểm tra lại tài khoản, ghi danh, lời mời, học kỳ, người tổ chức và khung giờ |
| GET `/online-sessions` | Quản trị xem tối đa 1000 buổi gần nhất, không gồm bản nháp đã xóa |
| GET/POST `/course-offerings/:id/online-sessions` | Quản trị xem/tạo theo lớp môn học |
| GET `/course-offerings/:id/online-session-roster` | Quản trị chọn người tổ chức/học sinh |
| GET/PATCH `/online-sessions/:id` | Quản trị xem/sửa; có thể thay giáo viên tổ chức |
| POST `/online-sessions/:id/cancel`, DELETE `/online-sessions/:id` | Quản trị hủy/xóa bản nháp theo các quy tắc tương ứng |
| GET `/online-sessions/:id/history`, POST `/online-sessions/:id/join` | Quản trị xem lịch sử/lấy link theo quyền |

Tạo và PATCH nhận toàn bộ form: `requestKey`, `revision`, `organizerId`, `title`, `description`, `platform` (`MEET`/`ZOOM`), `meetingUrl`, `meetingPasscode` (Zoom, tùy chọn), `startsAt`, `endsAt`, `audience` (`ALL`/`SELECTED`), `status` (`DRAFT`/`SCHEDULED`), `studentIds`. Giáo viên chỉ chọn chính mình làm người tổ chức. Khi sửa, courseOfferingId và danh tính yêu cầu tạo không được đổi. Dữ liệu và thông báo/audit/reminder được lưu cùng transaction; lỗi làm rollback toàn bộ.

`ALL` dùng ghi danh hiện tại khi đọc/nhắc/vào học; `SELECTED` thêm điều kiện thuộc danh sách đã chọn. Rời lớp, bị khóa hoặc mất lời mời thì yêu cầu tiếp theo bị chặn. Trạng thái `UPCOMING`/`LIVE`/`ENDED` suy ra theo serverNow; không cần bấm bắt đầu/kết thúc. Buổi hủy giữ lại lịch sử/lý do. Không chuyển buổi đã công bố về nháp.

Link chỉ chấp nhận HTTPS, không chứa thông tin đăng nhập hay fragment, port mặc định/443. Meet dùng hostname chính xác `meet.google.com`, Zoom dùng `zoom.us`/`zoom.com` hoặc subdomain của hai domain và path `/j/...`. Backend không truy cập URL để kiểm tra phòng. Link không xuất hiện trong lịch, thông báo hay outbox; audit chỉ lưu fingerprint.

## Phân quyền và jobs

Quyền `online_sessions.read/create/update/cancel/manage`; nhóm mặc định giáo viên có read/create/update/cancel, học sinh read, quản trị đủ năm quyền. Nhóm tùy chỉnh giữ nguyên, trường chủ động bổ sung quyền. Chỉ ADMIN có manage mới dùng API quản trị. Phụ huynh không vào học trong bản đầu.

Nguồn lịch `ONLINE_SESSION` dùng quyền, ghi danh và đối tượng giống endpoint chi tiết. Thời gian giao với khoảng lịch được tính cả buổi qua nửa đêm. Lịch chỉ chứa URL nội bộ dẫn tới trang chi tiết.

Khi công bố/đổi lịch, transaction tạo outbox `online-session.reminder.v1`, consumer `online-sessions.v1`, available_at ở 15 phút trước giờ bắt đầu. Worker hiện tại đăng ký handler; không cần cron/dịch vụ riêng. Handler bỏ qua revision cũ, buổi hủy, buổi đã bắt đầu, người tổ chức mất quyền/phân công. Consumer inbox và notification ID ổn định chống gửi lặp. Gửi thông báo trong ứng dụng khi công bố, cập nhật, thay đối tượng hoặc hủy; không bắt buộc email/OTP.

## Triển khai và kiểm thử

Chạy migration tenant `019_online_sessions.sql` qua migration CLI chuẩn, rồi đưa API và worker tương ứng lên cùng đợt, sau đó frontend. Migration mới bổ sung bốn bảng, RLS, index, quyền nhóm mặc định. Runtime không được sửa/xóa audit và join evidence; session dùng soft delete. Schema checksum fencing hiện tại yêu cầu lên phiên bản đồng bộ với migration.

Kiểm tra:

```sh
go test ./internal/modules/onlinesessions ./internal/transport/httpapi ./internal/platform/tenancy
go vet ./internal/modules/onlinesessions ./internal/transport/httpapi ./cmd/worker
ESTUDE_TEST_RUN='TestOnlineSessions|TestCourseWorkspace|TestG03|TestG09' bash scripts/test-g01.sh
# Từ frontend: build bản production cô lập trước khi chạy browser production.
# NEXT_DIST_DIR=.next-online-production NEXT_PUBLIC_API_URL=/api/v1 NEXT_PUBLIC_AUTH_PORTAL= ESTUDE_APP_ROLE= npm run build
ESTUDE_TEST_RUN='TestOnlineSessions' ESTUDE_ONLINE_BROWSER=1 ESTUDE_ONLINE_PRODUCTION=1 bash scripts/test-g01.sh
```

Frontend: `node --test tests/online-sessions.test.cjs tests/teacher-courses.test.cjs tests/role-navigation.test.cjs`, TypeScript và ESLint các file thay đổi. Browser opt-in dùng Chrome/Next thật, PostgreSQL/Redis tạm, không dùng provider thật; điều hướng Meet được chặn bằng fixture. Ảnh kiểm tra lưu dưới `/tmp/estude-online-*.png`.

Kết quả kiểm tra bản đầu: toàn bộ `go test ./...`, kiểm tra module bằng `go vet`, các integration CourseWorkspace/G03/G09 và OnlineSessions, 11 frontend tests liên quan, TypeScript/ESLint và browser production đều qua. Browser xác minh tạo buổi nhóm, hủy chỉnh sửa không ghi dữ liệu, bố cục điện thoại, mở phòng, quản trị hủy và học sinh không thể vào tiếp sau hủy. Các ca integration bao gồm RLS/khác tenant, scope học kỳ, idempotency, revision đồng thời, chặn học sinh bị khóa/rời lớp, đổi người tổ chức, reminder revision cũ và gửi lặp.

## Mật khẩu phòng Zoom (migration 021)

Form hiện ô **Mật khẩu tham gia (không bắt buộc)** khi chọn Zoom. Đây là mật khẩu giáo viên đã đặt trên Zoom; hệ thống lưu để chia sẻ cho người được phép vào học. Đường dẫn mời có mật khẩu nhúng được giữ nguyên. Chọn Google Meet sẽ bỏ mật khẩu Zoom khỏi form và dữ liệu lưu.

`meetingPasscode` là chuỗi tối đa 128 ký tự, không chứa ký tự điều khiển, giữ nguyên số 0 đầu/case. PATCH bỏ trường này giữ mật khẩu cũ; truyền chuỗi rỗng để xóa. Chuyển platform sang MEET tự xóa mật khẩu. API list/detail học sinh không trả URL hay mật khẩu; `/join` cấp `{url,meetingPasscode}` sau khi kiểm tra lại quyền, ghi danh, lời mời và khung giờ. Giao diện hiển thị mật khẩu và nút sao chép sau khi vào học thành công; không lưu trong local/session storage. Mật khẩu không đi vào audit, lịch, thông báo hay outbox.

Chạy migration tenant `021_online_session_passcodes.sql`, cập nhật backend/worker cùng phiên bản rồi frontend. Buổi học cũ mặc định không có mật khẩu riêng. Không ghép mật khẩu dạng rõ vào tham số `pwd` của link Zoom; dùng nguyên link mời do Zoom cung cấp.
