# G12 — Dashboard, phụ huynh và quản trị SaaS

Nối 5 API legacy cuối cùng, 9 trang trường học và hoàn thiện thao tác job trong source `estude-saas-admin` riêng. Phạm vi gồm G12.1–G12.4, SC-065–067. [Vận hành và contract](#van-hanh).

Module `reporting` gọi transaction ports của Identity, Academic, Gradebook, Exams, Attendance, Progress và Notifications. Không lưu bản sao điểm hoặc PII, không query schema khác, không gọi backend cũ. Mỗi lần đọc xác thực lại account/session/permission, liên kết phụ huynh và phạm vi giáo viên. Tenant lifecycle → identity → academic → content là thứ tự khóa; mọi nguồn điểm qua cùng phép chiếu đã công bố của Gradebook.

Tổng quan trường/giáo viên dùng số liệu thực, có empty/error/retry. Tổng quan học sinh/phụ huynh phân biệt thiếu điểm với điểm 0, không cộng luyện tập/thi thử vào trung bình đánh giá thường xuyên. UI chỉ báo này không thay thế sổ điểm học kỳ/cả năm G08. Parent chỉ nhận PII tối thiểu, buổi điểm danh đã chốt hoặc trạng thái đang rà soát, lịch thi theo recipient snapshot/lịch riêng và thông báo trong liên kết hiện tại.

Cấu hình cảnh báo lưu theo tenant, kiểm revision và ghi audit; áp dụng ngay cho báo cáo. Branding lấy qua same-origin `/api/v1/tenant`, tên/màu dùng chung ở root provider và bốn portal. Không cần thêm biến môi trường frontend.

SaaS control API tiếp tục chạy bằng role riêng, không có quyền đọc bảng người dùng hoặc DDL của tenant. Các SECURITY DEFINER hẹp chỉ cung cấp metadata job và reset tác vụ lỗi chưa được acknowledgement, kiểm session độc lập, tenant ACTIVE và timestamp CAS. Kiểm Redis trước reset; cả audit tenant và operator cùng transaction. Worker vẫn kiểm nghiệp vụ/quota khi thực thi.

```bash
make test-g12                 # Go/race, API regression, hai Next apps, Chrome, Docker
ESTUDE_G12_API_ONLY=1 make test-g12
```

Test dùng PostgreSQL/Redis/S3rver/PDF/provider fixture cô lập, không gọi tài khoản hoặc provider thật. Không ghi log thô/test binary vào source. G13 tiếp tục nghiệm thu tải thực tế, disaster recovery và cutover deployment.

<a id="van-hanh"></a>

## Contract và vận hành G12

### API trường học

| Method | Route | Phạm vi |
|---|---|---|
| GET | `/api/v1/dashboard/overview` | ADMIN có `dashboard.read` + `dashboard.view_all`; TEACHER có `dashboard.read`, chỉ phân công hiện tại |
| GET | `/api/v1/users/me/student-overview` | STUDENT có `learning.read`, chính mình |
| GET | `/api/v1/users/:id/student-overview` | ADMIN có `student_reports.read` + `student_reports.view_all`; TEACHER có `student_reports.read`, còn phụ trách học sinh/môn |
| GET | `/api/v1/parent/overview` | PARENT có `children.read`, chỉ liên kết ACTIVE và học sinh ACTIVE |
| GET | `/api/v1/parent/children/:studentId/overview` | Như trên; ngoài liên kết trả 403 |
| GET / PUT | `/api/v1/reporting/policy` | ADMIN có `system_settings.read` / `system_settings.update`; PUT gửi revision |

`student-overview` giữ shape legacy: student, summary, enrollments, subjectResults, semesterResults, termSubjectResults, examResults, warnings. Thêm progress, attendanceSummary, generatedAt và policyRevision. Parent overview giữ children/attendance/upcomingExams/notifications/learningAlerts và thêm studentReports/progress. Không nhận student ID thay cho actor ở route `me`.

Trung bình = trung bình không trọng số các `REGULAR`, numeric, GRADED, có published snapshot; normalize thang 10, làm tròn trung bình một chữ số thập phân theo đúng Gradebook rồi chuyển thành phần trăm. Không tính COMMENT, PRACTICE, MOCK, EXCUSED, chưa chấm, MISSING hoặc draft. Điểm công bố cũ còn hiệu lực khi lưu regrade nháp. Không dùng điểm hiện tại của attempt làm lối vòng qua công bố. Class average trả null để bảo vệ nhóm học sinh khác. Tổng hợp không bị cắt ở pageSize 100 của API chi tiết. Trường `examCount` của summary theo môn giữ nghĩa legacy là số hoạt động REGULAR có điểm (có thể gồm manual/assignment); `completedExamCount` chỉ nguồn EXAM đã hoàn thành.

Enrollment/history lấy từ Academic; giáo viên bộ môn chỉ thấy môn được phân công hiện tại và học sinh còn thuộc lớp, chủ nhiệm hiện tại thấy phạm vi lớp. Admin/self có lịch sử hợp lệ; parent cần liên kết ACTIVE mỗi request. Metadata học kỳ/năm học và ngày theo source G03, không tự đổi khoảng ngày. Biểu đồ tăng trưởng nhóm tháng Asia/Ho_Chi_Minh; danh sách preview có giới hạn riêng, totals không lấy độ dài preview.

Attendance dùng projection G09: FINALIZED mới hiện mark/note; buổi mở lại hiện UNDER_REVIEW, không lộ draft note/status. Ngưỡng vắng tính ABSENT riêng từng lớp/môn/học kỳ, chỉ buổi chốt, không tính LEAVE/EXCUSED. Progress gọi cùng phép đánh giá G08, không tự ghi hoàn thành từ trang tổng quan và không trả nội dung/đáp án/file private.

Policy mặc định: absenceLimit=3, lowScore=5, atRiskScore=6.5. Giá trị thang 10, `0 <= lowScore <= atRiskScore <= 10`, số buổi 1–1000. Cần revision hiện tại; xung đột 409, sai dữ liệu 400. Mọi lần lưu thành công có `REPORT_POLICY_UPDATED` trong grade_record_audits. Ngưỡng này áp dụng chỉ báo tổng quan, không sửa risk policy dựa trên evidence của G11 hay tạo nhận xét AI. Cảnh báo cần giáo viên phối hợp gửi tiếp tục dùng luồng G11, có version và audit; không tự gửi hàng loạt khi tải dashboard.

Parent inbox lọc trước phân trang và kiểm lại khi mark-read: studentId/action URL của cảnh báo phải thuộc liên kết hiện tại; thông báo lớp theo lớp hiện tại; thông báo exam qua port recipient; thông báo SYSTEM chung của trường vẫn hợp lệ. Thu hồi liên kết ngăn cả overview, attendance, private notification/read của con vừa bị thu hồi. Cảnh báo một con không bị trộn sang anh/chị/em cùng lớp. Giới hạn UI: attendance 50, upcoming 12, notifications 25, learning alerts 20. Các API chi tiết G08/G09 giữ nguyên.

### API control plane

| Method | Route | Contract |
|---|---|---|
| GET | `/api/platform/v1/tenants/:tenantId/jobs?limit=20&offset=0` | 1–100/trang, offset 0–100000, tổng + items, chỉ metadata |
| POST | `/api/platform/v1/tenants/:tenantId/jobs/:eventId/replay` | `expectedDeadLetterAt` và `reason` 10–500 ký tự |

Chỉ operator session audience `estude-platform`, đúng PLATFORM_HOST. Cookie write yêu cầu Origin cùng host; tenant token bị 401. Chọn tenant từ registry UUID, schema được suy ra/cross-check từ UUID, không nhận tên schema ở trình duyệt. Các role trường không được EXECUTE các hàm console. Control không được SELECT/DDL schema tenant.

Metadata gồm id, eventType, consumer, thời gian, errorCode, state, 20 job audits gần nhất; không có payload, aggregate/child ID, token hay nội dung học tập. State: ACKNOWLEDGED / DEAD / WAITING / DISPATCHED. Chỉ DEAD chưa inbox ack được replay. Redis ACTIVE/PENDING/SCHEDULED/RETRY không bị xóa hoặc chạy song song; Redis không khả dụng rollback và giữ trạng thái lỗi. Mỗi replay thành công reset cùng event ID, ghi job_operation_audits(reason/operator) và platform.operator_audits(`JOB_REPLAY:<eventId>`). CAS đồng thời chỉ một lần thắng; gọi lại sau reset trả 409. Chỉ reset outbox, dispatcher/worker tiếp tục xử lý; không giả trạng thái hoàn tất hoặc bỏ qua quota.

Scope là outbox jobs LMS/adapters. Mail delivery AMBIGUOUS tiếp tục cần quy trình `mail-resolve` trong runbook G01, không biến replay thành xác nhận mail đã gửi. Payment gateway, tự mua gói, custom customer-owned domains và impersonation không thuộc G12.

### Upgrade và chạy

Migration mới: control **006_console_jobs**, tenant **015_portal_reports**. Giữ nguyên checksum control001–005 và tenant001–014. Các tiến trình cần cùng manifest migration; build trước rồi nâng platform, tenant và restart runtime. Host đã export MIGRATION_DATABASE_URL của owner:

```bash
make build
make migrate
```

Compose local đã có `.env.platform-local` và dữ liệu:

```bash
make docker-build
docker compose --env-file .env --env-file .env.platform-local --profile app --profile control run --rm --no-deps --entrypoint /app/estude provisioner migrate-control
docker compose --env-file .env --env-file .env.platform-local --profile app --profile control run --rm --no-deps --entrypoint /app/estude provisioner migrate-tenants
docker compose --env-file .env --env-file .env.platform-local --profile app --profile control up -d --build
```

Không xóa volume hoặc seed lại tenant. Sau upgrade kiểm `/readyz`, `/api/v1/tenant` đúng Host, protected API không token 401, sáu runtime cùng image và version006/015. FE trường giữ `npm run dev:saas`, UI SaaS riêng `cd ../estude-saas-admin && npm run dev`. Restart dev Next sau thay đổi root provider/Tailwind. CLI owner/provisioner tách khỏi control API.

Branding load bằng `/api/v1/tenant`, same-origin host-only, không cache chéo trường. Hex color chỉ nhận 6 chữ số, chuyển RGB channels cho Tailwind opacity, không đưa metadata thành CSS tự do. Root dataset tenant-id/slug và palette áp dụng cho mọi page/redirect; request lỗi hiển thị retry và không giữ giao diện trường cũ. Không lưu token/tenant metadata vào browser storage. Tên/màu cập nhật khi tải lại hoặc focus.
