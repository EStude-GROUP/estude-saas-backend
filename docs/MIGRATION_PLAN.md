# Kế hoạch chuyển toàn bộ nghiệp vụ EStude sang Go SaaS

Ngày lập: **15/10/2026**. Phiên bản kế hoạch: **2**; thay thế bảng 10 giai đoạn trước đây bằng 14 giai đoạn G00–G13 có phụ thuộc và điều kiện bàn giao rõ ràng.

## 1. Mục tiêu và phạm vi đã chốt

- Mỗi trường/trung tâm là một tenant. Một PostgreSQL database chứa schema `platform` và schema riêng `tenant_<uuid>` cho mỗi tenant.
- Backend đích: Go + Gin, GORM + SQL; modular monolith. API, dispatcher, scheduler và worker thuộc cùng codebase, có thể chạy thành process riêng.
- Redis dùng cho cache/rate limit và Asynq background jobs; PostgreSQL transactional outbox là nguồn phát event bền vững.
- Giữ Next.js/TypeScript/Tailwind và nghiệp vụ của bốn portal. Có thể sửa API client, tenant routing, giao thức realtime và vị trí logic để nối Go đúng cách.
- **Khởi tạo dữ liệu mới**, không export/import/backfill MongoDB. Dữ liệu cũ không bị sửa hoặc xóa trong các bước port.
- Toàn bộ quy tắc nghiệp vụ có thẩm quyền phải ở Go: phân quyền, phạm vi dữ liệu, deadline, điều kiện hoàn thành, chấm điểm, công bố kết quả, quota và audit. Frontend giữ logic trình bày và trạng thái giao diện.
- Giữ tên/path `/api/v1` khi phù hợp; các thay đổi UUID, lỗi, pagination, job status hoặc realtime phải được ghi thành contract và cập nhật client cùng giai đoạn.

**Phạm vi source:** 339 HTTP endpoint, 92 Prisma model, 104 page Next.js, gateway Socket.IO và ít nhất 6 luồng nền đã xác định. Thêm phần quản trị SaaS, plan/quota, tenant onboarding và vận hành mới. Các helper/domain rule, side effect và process startup được rà soát trong G00; số endpoint không thay thế kiểm kê nghiệp vụ.

[Sổ theo dõi](MIGRATION_SCOPE.json) đã gán từng endpoint/model/page/job vào giai đoạn; [bảng độ bao phủ](MIGRATION_COVERAGE.md) tổng hợp phạm vi. Không bắt buộc tạo đúng 92 table PostgreSQL: một model cũ có thể tách, hợp nhất hoặc trở thành read model nếu giữ đủ ngữ nghĩa và contract.

## 2. Trạng thái xuất phát

Nền Go hiện có: tenant schema/role, CLI provisioning và lifecycle cơ bản, JWT/session/refresh, đọc quyền, outbox/Asynq, consumer thông báo chào mừng, migration, image Docker và kiểm thử hai tenant. Xem [báo cáo kiểm chứng nền](VALIDATION.md).

**G00–G10 đã nghiệm thu; bước tiếp theo là G11.** Hiện có 272/339 endpoint legacy đạt gate, gồm 43 API AI/RAG/Study Coach G10. Xem [hồ sơ G10](g10/README.md). Route/page có mặt không thay thế bằng chứng nghiệp vụ; phân tích học tập/can thiệp và dashboard liên module tiếp tục theo phase sở hữu.

Mỗi giai đoạn có trạng thái `PLANNED → IN_PROGRESS → VERIFYING → ACCEPTED`. Sổ theo dõi chi tiết có thể dùng `FOUNDATION_ONLY`, `NOT_STARTED`, `REVIEW_REQUIRED`, `ACCEPTED`; chỉ `ACCEPTED` kèm bằng chứng mới được tính là hoàn thành. Cột số lượng trong kế hoạch là phạm vi, không phải tiến độ phần trăm.

## 3. Tổng quan các giai đoạn

| Mã | Phạm vi bàn giao | Phụ thuộc chính | Điều kiện ra khỏi giai đoạn |
|---|---|---|---|
| G00 | Chốt inventory, contract và thiết kế quan hệ | Source hiện tại | Không bỏ sót luồng; mỗi mục có nơi triển khai và tiêu chí kiểm chứng |
| G01 | Hoàn thiện nền SaaS, storage/email, job operations, quota core | G00 | Có hạ tầng dùng chung đã kiểm chứng; tách quyền platform và tenant |
| G02 | Accounts, OTP, phiên, profile, import/export, RBAC động | G01 | Quản trị tài khoản và đăng nhập bốn vai trò chạy trên Go |
| G03 | Năm học/học kỳ, môn/lớp, phân công, roster, parent links | G02 | Scope và lịch sử học vụ đúng; CourseOffering giữ trạng thái dừng |
| G04 | Topic/lesson/resource, tài liệu và không gian học tập | G03 | Giáo viên xuất bản và học sinh truy cập nội dung đúng tenant/ownership |
| G05 | Nền sổ điểm và toàn bộ bài tập/nộp bài | G04 | Giao–nộp–chấm–trả bài, file và ngoại lệ hoạt động xuyên suốt |
| G06 | Ngân hàng câu hỏi thủ công, folders và hình ảnh | G03, G04 | CRUD/cây thư mục/ownership/validation đúng; sẵn sàng cấp đề thi |
| G07 | Bài thi, lượt làm bài, chấm thi, thi bù và chấm lại | G05, G06 | Đúng deadline/snapshot/concurrency, điểm nguồn có audit |
| G08 | Sổ điểm hoàn chỉnh, kết quả học kỳ, progress và khóa học vụ | G05, G07 | Điểm công bố/chính thức và tiến độ khớp nguồn, khóa học kỳ được thực thi |
| G09 | Điểm danh, calendar, thông báo và chat | G03–G08 | Tương tác, lịch và quyền realtime đúng ở hai tenant |
| G10 | AI question generation, RAG và Study Coach | G01, G04, G06–G09 | Pipeline AI, quiz/flashcard/mastery chạy có quota, lease và provenance |
| G11 | Evidence, phân tích học tập, learning plan và hỗ trợ | G08–G10 | Vòng đánh giá–hỗ trợ–luyện tập–tái đánh giá giữ đủ lịch sử |
| G12 | Báo cáo, dashboard, phụ huynh và giao diện quản trị SaaS | G02, G03, G08–G11 | Bốn portal và control plane phản ánh dữ liệu Go đầy đủ |
| G13 | Nghiệm thu tổng thể, hiệu năng, vận hành và chuyển môi trường | G12 và các gate trước | Toàn bộ nghiệp vụ được kiểm chứng, frontend chỉ dùng Go |

Trục triển khai chính: **G00 → G01 → G02 → G03 → G04 → G05/G06 → G07 → G08 → G09 → G10 → G11 → G12 → G13**. G05 và G06 có thể thực hiện độc lập khi đủ nguồn lực, nhưng G07 cần cả hai. Đây là quan hệ công việc, không giả định đã có thêm nhân sự.

Không gán ngày kết thúc cố định khi chưa có năng lực thực hiện và kết quả G00/G01. Tiến độ được đo theo work package và gate nghiệm thu; các khối G07, G10, G11 cần chia nhiều lượt triển khai, không coi là một thay đổi lớn duy nhất.

## 4. Nội dung và đầu ra từng giai đoạn

### G00 — Khóa phạm vi, contract và thiết kế dữ liệu

**Work packages:**

- **G00.1:** Chốt inventory từng controller/handler, 92 model, frontend caller, domain rule, HTTP/Socket.IO event, startup hook, timer và cron. Ghi rõ chức năng đang bật, bị vô hiệu hóa, tạm dừng hoặc chỉ là giao diện placeholder.
- **G00.2:** Lập contract matrix cho request/response/error, UUID, pagination/search/sort, date/time, file access, permission và job status. Bổ sung OpenAPI đích và fixture theo use case, không chỉ theo table.
- **G00.3:** Chốt module sở hữu từng aggregate/table, FK/unique/index, numeric score, JSONB snapshot có version, null semantics, soft delete và lịch sử. Xác định application interface giữa Content/Assignment/Exam/Gradebook/Progress.
- **G00.4:** Lập bộ tình huống chuẩn: hai tenant có account name giống nhau; học kỳ khóa; học sinh rời lớp; bài đang làm; điểm 0/NULL; retry/race; parent unlink; câu hỏi lỗi/thi bù; AI bị hủy.

**Đầu ra đã hoàn thiện ngày 15/10/2026:** [hồ sơ G00](g00/README.md), contract/OpenAPI đủ 339 operation, ánh xạ 92 model/1.167 field, module boundaries, 70 kịch bản fixture và ghi nhận khác biệt. DDL đích đã kiểm trên PostgreSQL tạm; [quyết định migration](g00/API_CONTRACT.md#migration-decisions) ghi các khác biệt có chủ đích. G00 hoàn tất đặc tả; các kịch bản đích chưa chạy trên nghiệp vụ Go và không được tính là API/model đã port.

**Gate:** toàn bộ mục source có owner; không còn đường nghiệp vụ bị bỏ qua do nằm trong timer, export file hoặc WebSocket; baseline test được chạy và lỗi tồn tại từ trước được ghi riêng. Không tự coi bug cũ là yêu cầu phải tái tạo.

### G01 — Hoàn thiện nền SaaS và adapters dùng chung

**Đã hoàn thiện và kiểm chứng ngày 15/10/2026.** [Hồ sơ G01](g01/README.md), [contract mới](g01/API.md), [vận hành](g01/OPERATIONS.md). Provider kiểm bằng fixture cô lập; cấu hình/provider thật và production release tiếp tục ở G13.

- **G01.1 — Tenant/DB:** củng cố resolver, transaction role/schema, fail-closed khi schema/version thiếu, migration rollout nhiều tenant, advisory lock, pool/timeout, lifecycle và audit. Tách credentials/permissions/session của quản trị SaaS khỏi admin của trường.
- **G01.2 — HTTP/observability:** thống nhất error/request ID, readiness, cấu hình secrets/TLS, trusted proxy CIDR và kiểm thử giả mạo IP; bổ sung metrics queue/outbox và lỗi theo module.
- **G01.3 — Jobs:** hoàn thiện retry/DLQ, replay có kiểm soát, reconcile event đã publish nhưng chưa consume, retention, graceful shutdown và scheduler ownership. Mọi task có tenant/operation ID, phiên bản payload, idempotency và giới hạn nguồn lực.
- **G01.4 — Storage:** adapter S3-compatible/MinIO, object key prefix tenant, signed upload/confirm/download, kiểm tra ownership/type/size, orphan cleanup và fixture storage riêng.
- **G01.5 — Email:** SMTP adapter, template/version, retry và cơ chế dedupe phù hợp provider; OTP token không ghi log hoặc đưa thẳng vào payload có thể xem trên dashboard queue.
- **G01.6 — SaaS core:** tenant settings/branding, plan/subscription state, entitlement, quota/usage; reserve/capture/release nguyên tử và idempotent cho tác vụ tốn phí. Platform sở hữu metadata này; không cấp tenant role quyền sửa tùy ý các bảng `platform`.

**Frontend:** chuẩn bị cấu hình same-origin API và tenant context dùng cho các phase sau; chưa đổi API mặc định của toàn ứng dụng. Quản trị SaaS có công cụ vận hành trước, UI hoàn thiện ở G12.

**Gate:** hai tenant thật; fail/retry/migration/cancel không lẫn tenant; replay không tạo tác dụng DB trùng; storage chéo tenant bị chặn; giới hạn quota không vượt khi concurrent. Provider side effects cần chính sách idempotency/state riêng, không hứa exactly-once chỉ nhờ inbox.

### G02 — Accounts, authentication và phân quyền hoàn chỉnh

**Đã nghiệm thu ngày 15/10/2026 trong phạm vi G02.** [Hồ sơ](g02/README.md), [contract/quyết định](g02/API.md), [đối chiếu gate G00](g02/README.md). 37 integration subtest, 257 test frontend, 7 unit test Go, frontend production build và container smoke pass. Kiểm 27 route UI chỉ bao gồm điều hướng/identity; dashboard/học vụ/realtime trên các trang nhiều module tiếp tục ở phase sở hữu.

- **G02.1:** Port toàn bộ auth còn thiếu: trường cấp tài khoản, đổi mật khẩu mặc định, first-login OTP/email verification, quên/reset mật khẩu, đổi mật khẩu, profile/avatar và session cleanup.
- **G02.2:** Port Users: tạo/cập nhật/khóa/đổi loại tài khoản, tìm kiếm/phân trang, default-password settings, template/import/export và actor audit. Giữ self-registration học sinh đang bị vô hiệu hóa.
- **G02.3:** Port policy/group/assignment CRUD, revision conflict, default vs gán rỗng, hợp quyền, chống tự mất quyền quản trị và bảo vệ tài khoản có quyền quản lý phân quyền.
- **G02.4:** Hoàn thiện refresh nhiều browser tab, rotation/reuse detection, logout-all, revoke thiết bị, status/role change và hiệu lực thu hồi quyền. Thống nhất với realtime khi làm G09.

**Frontend:** login/forgot password/first-login/profile/sessions/accounts/permissions/default passwords của bốn portal; sửa giả định ObjectId. Chỉ đổi API cho luồng đã đạt gate trong bản staging Go.

**Gate:** không thể sử dụng nghiệp vụ trước khi hoàn tất first login; OTP có expiry/rate limit/attempt limit/consume-once; đổi mật khẩu/khóa tài khoản thu hồi đúng phiên; explicit-empty permissions giữ đúng nghĩa; import lỗi không ghi dữ liệu nửa chừng hoặc lộ mật khẩu.

### G03 — Học vụ, phân công, roster và liên kết phụ huynh

**Đã nghiệm thu ngày 15/10/2026 trong phạm vi G03.** [Hồ sơ](g03/README.md), [contract](g03/API.md). Đủ 63 API, 15 model, 10 trang và 4 work package; 57 integration subtest (14 G03), 9 unit test Go, 257 test frontend, production build, Docker và Chrome pass. CourseOffering giữ pause; checklist khóa kỳ đầy đủ và các phần đa module tiếp tục tại gate sở hữu.

- **G03.1:** Năm học/học kỳ, trạng thái/ngày học vụ, môn học, grade-component definitions và import môn học. Định nghĩa interface kiểm tra đóng/khóa học kỳ cho các module hoạt động.
- **G03.2:** Lớp, phân công giáo viên chủ nhiệm/bộ môn, ghi danh/rút học sinh, lịch sử interval, roster và phạm vi danh sách giáo viên/học sinh.
- **G03.3:** Liên kết phụ huynh: tạo/yêu cầu/duyệt/từ chối/thu hồi/reactivate, cấu hình, quan hệ giám hộ và audit. Báo cáo tổng hợp cho phụ huynh ở G12.
- **G03.4:** Theo dõi đầy đủ 15 endpoint và 4 model CourseOffering. Bảo toàn contract trạng thái dừng, readiness/gates và từ chối thao tác khi chưa được bật; chưa đổi LMS sang Course ID hoặc tự mở Course mới.

**Frontend:** học vụ, danh mục môn, lớp, phân công, user linkage và danh sách lớp/môn được phân công. Những trang dùng thêm content/grade/report được kiểm chứng lại ở phase sở hữu phần đó.

**Gate:** scope dựa trên phân công/ghi danh đúng thời điểm, không suy diễn lịch sử từ roster hiện tại; parent không tự liên kết tùy ý; FK/unique và concurrent enrollment không tạo trùng. Khóa học kỳ được nối và chạy acceptance đầy đủ ở G08/G09.

### G04 — Content, tài liệu và không gian học tập

- **G04.1:** Port topic/class topic, lesson, resource, thư viện tài liệu và liên kết tài liệu; thứ tự, draft/publish/archive/show-to-students, preview và soft delete.
- **G04.2:** Tích hợp private storage cho lesson/material; confirm upload, preview/download, nội dung bị ẩn, tài liệu dùng chung và quyền owner/teacher/student. Không trả key hay public URL thay cho quyền truy cập.
- **G04.3:** Port teacher class learning space và student course/lesson views; xây cấu trúc ghi nhận truy cập học liệu. Table tracking có thể xuất hiện từ đây; tổng hợp progress được nghiệm thu ở G08.

**Frontend:** thư viện giáo viên, nội dung theo lớp/môn, lesson/resource của học sinh; trạng thái loading/empty/error và lịch sử truy cập.

**Gate:** giáo viên chỉ quản lý nội dung thuộc scope của mình; học sinh chỉ thấy nội dung hợp lệ; rời lớp/ẩn nội dung không xóa lịch sử; signed URL và file access chéo tenant bị từ chối. Kiểm tra lại với assignment/exam sau G05/G07.

### G05 — Nền sổ điểm và Assignment

- **G05.1 — Gradebook core:** tạo persistence/interface cho source identity, GradeItem, StudentGrade, score/maxScore snapshot, draft/published và audit. Thiết kế trước các transaction mà assignment và exam sẽ gọi. Thiếu cấu hình sổ điểm phải giữ trạng thái pending hợp lệ, không tự tạo điểm chính thức.
- **G05.2 — Assignment:** tạo/giao/sửa/ẩn/lưu trữ bài, recipient snapshot, miễn bài, deadline/ngoại lệ, completion rules và lịch sử sau rời lớp.
- **G05.3 — Submission:** nhập nội dung/file, signed upload/confirm/access, nộp lại, teacher review/chấm/trả bài, concurrency và duplicate submit; cập nhật điểm nguồn cùng transaction.

**Frontend:** quản lý bài tập trong không gian lớp, bài tập học sinh, nộp file, xem lịch sử và chấm bài. Giao diện sổ điểm đầy đủ ở G08.

**Gate:** toàn bộ 20 endpoint Assignment chạy trên Go; không chấm/nộp sau mốc bị khóa hoặc ngoài scope; submit/grade retry không tạo bản ghi điểm trùng; rollback không để lại source grade nửa chừng.

### G06 — Ngân hàng câu hỏi thủ công

- **G06.1:** Câu hỏi/options/đáp án/explanation/difficulty/topic, validation theo loại, ownership, danh sách/tìm kiếm và xóa mềm.
- **G06.2:** Folder tree, move/bulk move, ảnh câu hỏi và private file access.
- **G06.3:** Chốt interface snapshot câu hỏi để G07 tạo đề độc lập với bản câu hỏi đang sửa; AI generation/approval được nối thêm ở G10.

**Frontend:** ngân hàng câu hỏi, tạo/sửa câu hỏi, picker thư mục và ảnh.

**Gate:** không sửa tài nguyên người khác; cây không tạo chu kỳ; câu hỏi không hợp lệ không vào đề. Sau G07 phải kiểm tra sửa/xóa câu hỏi không thay đổi đề/lượt làm bài đã snapshot.

### G07 — Bài thi, attempt, grading và recovery

**ACCEPTED 16/10/2026:** [nghiệm thu và giới hạn](g07/README.md); 23 API, 4 models, 11 trang, 4 work package và expiration job. SC-033 kiểm lại từ G06; SC-039 tiếp tục kiểm official slot/report ở G08.

Chia nội bộ thành các lượt bàn giao, không triển khai toàn bộ trong một thay đổi:

- **G07.1:** Teacher settings, tạo/sửa/publish/archive đề, audience/recipient snapshot, access code, thời gian, version/shuffle và kiểm tra học kỳ/lớp/môn.
- **G07.2:** Start/resume/get attempt, autosave, submit, deadline/exception, chống start/save/submit đồng thời và autosubmit sau khi hết giờ. Request vẫn kiểm tra deadline có thẩm quyền; scheduler chỉ đảm bảo catch-up khi không có request.
- **G07.3:** Chấm tự động, tự luận, finalize, công bố kết quả, thống kê deterministic của lớp và cập nhật Gradebook core nguyên tử.
- **G07.4:** Thi bù, chấm lại đáp án, xử lý câu lỗi/full credit/exclude, lịch sử gia đình đề thi, audit và giới hạn giáo viên/học kỳ.

**Frontend:** wizard đề, danh sách đề/bài nộp, màn làm bài, result và teacher grading/recovery. Analysis AI ở G10/G11.

**Jobs:** scheduled expiration/finalize với key tenant+attempt+version và catch-up sweep; worker gọi cùng application service với HTTP, dùng row lock/idempotency.

**Gate:** bài làm giữ snapshot; client sửa đồng hồ/điểm/đáp án đúng không có tác dụng; race submit vs timer/regrade không ghi hai kết quả; lỗi giữa transaction không để lệch attempt, điểm nguồn và audit.

### G08 — Sổ điểm hoàn chỉnh, kết quả nội bộ và Progress

**ACCEPTED 16/10/2026:** [nghiệm thu](g08/README.md), 17 API, 5 model, 1 page và 4 work package; SC-039–045 đã kiểm trong phạm vi module đã chuyển. Attendance nối gate ở G09.

- **G08.1:** Sổ điểm cấu hình, manual item, slot mapping, nhận xét, score rules, draft/publish/official report, template/import preview/bulk save; phân biệt điểm 0 với chưa có điểm.
- **G08.2:** Port internal/semester results và mục đích đánh giá; liên kết điểm từ assignment/exam/makeup/regrade đúng source/version. Study Coach không tự đi vào điểm chính thức.
- **G08.3:** Progress resources/lessons/course, completion rules của bài tập/thi và lịch sử. Không đánh dấu hoàn thành chỉ vì client đã mở trang.
- **G08.4:** Nối đầy đủ closure checklist và chặn ghi khi năm học/học kỳ hoàn thành/khóa; kiểm chứng lại Academic/Assignment/Exam theo dữ liệu thật của các module đã port.

**Frontend:** cấu hình sổ điểm, chấm/import, internal/official reports, điểm học sinh và progress giáo viên/học sinh.

**Gate:** báo cáo khớp source snapshot và official mapping; regrade/makeup không tính hai lần; khóa học kỳ chặn đúng mọi đường ghi; tiến độ phản ánh đúng ngoại lệ/miễn bài/rời lớp.

### G09 — Engagement, Calendar và realtime

- **G09.1:** Notification send/broadcast/recipient/read, template và lịch sử; Attendance session/recipient/record/audit, open/save/finalize/reopen, parent child scope và roster/date concurrency.
- **G09.2:** Calendar tổng hợp từ lesson/assignment/exam/attendance/exception, timezone Việt Nam, end-exclusive và giới hạn query. Sửa thiếu ánh xạ quyền `/student/calendar` đã thấy trong frontend.
- **G09.3:** Port chat HTTP, attachment và realtime. Khóa giao thức trước khi viết: hướng mặc định là Go WebSocket cùng client Next cập nhật trong cùng lượt; giữ ngữ nghĩa join/leave/message/ACK/error, reconnect và lịch sử. Không giả định WebSocket thuần tương thích client Socket.IO.

**Frontend:** attendance, notifications/activity, lịch học sinh và class chat; cập nhật realtime client/giao thức khi cần.

**Gate:** room có tenant identity; reconnect/đổi token/revoke phiên/rút lớp gỡ quyền nhận và gửi; broadcast không lộ tenant khác; lịch không bỏ deadline/ngoại lệ; notification retry không gửi bản sao không kiểm soát. Gate khóa học kỳ của Attendance nối lại vào G08.

**ACCEPTED 16/10/2026:** [nghiệm thu](g09/README.md), 18 API, 9 model, 6 page và 3 work package; SC-046–050 đã kiểm cùng hồi quy. Giao thức Go JSON WebSocket và client/proxy được cập nhật cùng lượt.

### G10 — AI, RAG và Study Coach

- **G10.1 — Provider/RAG:** Go adapter Gemini, PDF extraction có giới hạn, normalization/chunking/hash, embedding, pgvector tenant scope, retrieval/citation và version model/dimension/index.
- **G10.2 — AI questions:** draft workspace, generate/regenerate, JSON/schema/semantic validation, edit/reject/approve/bulk approve, difficulty settings và chống approve trùng. Câu đã duyệt đi qua interface Question Bank.
- **G10.3 — Material pipeline:** upload/confirm/process/cancel/job status; source fingerprint, lease/fencing, retry classification và atomic bundle knowledge map/topics/concepts/relations/flashcards/questions/quiz.
- **G10.4 — Study activity:** flashcard reviews/due/session completion, quiz start/answers/submit/result/history/export, LearningEvent, mastery/review schedule và recommendations.
- **G10.5 — Insights:** AI class analysis, material/student insights, cache/input version, provenance và UI giải thích mức độ chắc chắn của bằng chứng.
- **G10.6 — Quota/operations:** reserve/capture/release đúng tenant/operation, timeout/cancellation, bounded concurrency/tokens/file size và provider cost telemetry. Không giữ transaction DB xuyên cuộc gọi AI dài.

**Frontend:** AI question generator/settings/approval; Study Coach material/knowledge map/flashcards/quizzes/mastery/insights; trang AI analysis của giáo viên.

**Gate:** ảnh/PDF/embedding/query không lẫn tenant; job cũ mất lease không commit bundle; timeout/retry/cancel không charge quota hay tạo artifact trùng; provider output không hợp lệ không được publish. Dùng synthetic input nhỏ, tách fixture khỏi dữ liệu người dùng.

**ACCEPTED 16/10/2026:** [nghiệm thu](g10/README.md), 43 API, 15 model, 15 page, 2 background jobs và 6 work package; SC-051–057 đạt với PDF/AI synthetic, 79 route Chrome hồi quy và local pgvector/schema upgrade. Live Gemini/S3 quality, load và cutover tiếp tục G13.

### G11 — Learning analysis, evidence và can thiệp

- **G11.1:** StudyAnalysis/StudyPracticeSet/attempt/material view và tracking open/ping/close; hints, retry, feedback và activity review.
- **G11.2:** Evidence/baseline selection/history, teacher AI review, chủ đề cần hỗ trợ, subject-support reports/cache/alerts; không coi dữ liệu ít hoặc thiếu là bằng chứng học sinh yếu.
- **G11.3:** Learning objectives, plans/cohorts/tasks/progress, draft/publish/cancel, reassessment/review và lịch sử thay đổi.
- **G11.4:** Support inbox/request/message/status/read, improvement profiles, teacher/student comparison và daily review reminders.

**Frontend:** teacher learning support/report/cohort/plan/inbox; student learning plans, practice workspace/history và study activity/evidence. Hai route practice dưới Study Coach nhưng dùng exam-study workflow được gán G11, không bỏ sót vì tên đường dẫn.

**Jobs:** cache invalidation/refresh theo input version, AI reviews, reminders 18:00 Asia/Ho_Chi_Minh với dedupe theo tenant+student+local date. Chỉ chạy sau khi kiểm tra lại tenant, quyền, enrollment và trạng thái dữ liệu.

**Gate:** truy ngược được bằng chứng, baseline và version; sửa/chấm lại bài gốc không âm thầm viết lại lịch sử nhận xét; reassessment và review giữ đúng quyền; plan/hỗ trợ sau rời lớp áp dụng đúng chính sách lịch sử.

**ACCEPTED 16/10/2026:** [nghiệm thu G11](g11/README.md), 62 API, 22 model, 13 page, 2 jobs, 4 work package; SC-058–064. Tổng 334/339 API legacy; runtime Go/tenant 014 và 92 route Chrome hồi quy. Live provider/load/cutover tiếp tục G13.

### G12 — Báo cáo, phụ huynh và portal SaaS

- **G12.1:** Dashboard theo vai trò/phạm vi, student overview, parent overview/child detail, kết quả học kỳ, progress/attendance/learning alerts; chỉ dùng dữ liệu đã công bố khi nghiệp vụ yêu cầu.
- **G12.2:** Kiểm chứng lại toàn bộ luồng liên kết phụ huynh, unlink/revoke và giới hạn PII. Parent không xem học sinh ngoài liên kết hoặc dữ liệu nháp không được phép.
- **G12.3:** Hoàn thiện giao diện quản trị SaaS: tenant onboarding, gán tenant admin, trạng thái tenant, domain/branding, plan/subscription/usage/quota và thao tác job được audit. Không dùng tenant admin token để gọi control plane.

  [SaaS Console](saas-console/README.md) ở project riêng `estude-saas-admin` (local `platform.localhost:3005/platform`), gồm onboarding/admin ban đầu, lifecycle, domain read, branding, plan/quota/provisioning audit và thao tác replay job LMS đã được nghiệm thu G12. Control token/role tách khỏi tài khoản của trường; không đưa payload/PII vào màn job.
- **G12.4:** Hoàn thiện menu/role gate/help/settings và các trang dashboard dùng nhiều module; kiểm chứng branding/tenant trên toàn bộ 104 page routes.

**Scope SaaS bắt buộc:** quản lý plan/subscription nội bộ và hạn mức có hiệu lực. Payment gateway tự động, tự đăng ký/mua gói và custom domain do khách sở hữu là các mở rộng cần đặc tả riêng; không giả lập đã thanh toán hoặc thêm dịch vụ có phí vào điều kiện port nghiệp vụ cũ.

**Gate:** mọi số liệu có source và quy tắc scope; API tổng hợp không quét nhầm schema; suspend/quota có hiệu lực qua HTTP, worker, storage và realtime; bốn portal cùng control plane hoạt động trong staging Go.

**ACCEPTED 17/10/2026:** [nghiệm thu G12](g12/README.md), 5 API legacy cuối, 9 page trường, 4 work package; SC-065–067. Tổng **339/339 API legacy**. 243 API integration subtest, 26 nhóm G12, 42 unit Go/race, 272 test frontend và hai fixture Chrome; 101 route identity/nghiệp vụ và 104 tenant shells, hai tenant. Local control 006/tenant 015 và sáu runtime Go đã cập nhật, giữ registry/users/volume. G13 tiếp tục nghiệm thu production và cutover.

### G13 — Nghiệm thu và chuyển môi trường chạy

- **G13.1:** Đối soát 339 endpoint và 104 page routes, các WebSocket event, 6 luồng nền và 92 model mappings; mọi mục có contract/strategy/test evidence. Các endpoint đổi đường hoặc tiếp tục bị vô hiệu hóa phải có mapping/chính sách rõ ràng.
- **G13.2:** Full browser acceptance theo vai trò và hai tenant; race/concurrency, fault injection, provider failure, queue replay, workload thực tế, pool/CPU/memory/AI quota và mục tiêu tải được chốt trước khi đo.
- **G13.3:** Migration rollout nhiều schema có lỗi giữa chừng, backward compatibility, backup/restore một tenant và toàn DB, Redis loss/reconciliation, TLS/secrets/IAM, dashboards/alerts/Sentry và runbook.
- **G13.4:** Tạo môi trường dữ liệu mới, cấu hình frontend same-origin Go, seed/provision tenant đã xác định và chạy smoke. Deployment đích không chứa NestJS API/worker hoặc Prisma/MongoDB dependency cho nghiệp vụ.

**Rollback:** quay về Go image và schema version tương thích. Vì dữ liệu PostgreSQL mới độc lập, không đổi traffic của tenant mới về MongoDB/NestJS cũ để giả làm rollback; dữ liệu đã sinh ở Go không tồn tại trong MongoDB. Giữ source cũ làm tài liệu cho tới khi đối soát xong, không đưa vào đường xử lý nghiệp vụ production mới.

**Gate cuối:** không còn nghiệp vụ cần runtime Node/NestJS; frontend không fallback sang backend cũ; mọi mục còn thiếu được xử lý trước khi gọi chuyển đổi hoàn tất. Không đánh dấu ACCEPTED chỉ vì có route, build pass hoặc mock test pass.

## 5. Nguyên tắc thực hiện xuyên suốt

### Frontend được nối theo module

Mỗi giai đoạn gồm SQL migration → domain/application/repository → API/job → frontend caller → integration/browser acceptance. Dùng bản staging Go và dữ liệu fixture mới; không trộn request giữa MongoDB cũ và PostgreSQL mới trong cùng phiên.

Những trang gọi nhiều module chỉ bàn giao đầy đủ khi các dependency có mặt. Trường `verifyAgainAt` trong ledger ghi các phase phải chạy lại kiểm chứng; `firstNeededAt` giúp đưa schema/contract nền vào sớm hơn giai đoạn nghiệm thu model. Đặc biệt phải chạy lại học vụ/term lock khi thêm assignment, exam, gradebook và attendance.

### Không biến mọi thao tác thành background job

| Giữ trong transaction có thẩm quyền | Có thể thực hiện sau commit bằng job |
|---|---|
| Kiểm tra tenant/quyền/ownership/ghi danh/học kỳ | Gửi email, fan-out thông báo theo snapshot recipient |
| Nhận/nộp/finalize attempt và cập nhật điểm nguồn | AI generation/analysis, embedding, PDF processing |
| Chấm/công bố điểm, official snapshot và audit | Làm mới report cache/search index/read projection |
| Ghi bài tập, recipient và submission nhất quán | Export lớn khi có contract job, dọn tài nguyên hết hạn |
| Reserve/capture/release quota theo operation | Reminder, reconcile/replay, scheduler catch-up |

Autosubmit là job khi cần, nhưng worker gọi cùng transaction finalize với HTTP và kiểm tra lại trạng thái/deadline. Không chỉ enqueue rồi trả cho học sinh kết quả đã chấm khi transaction chấm điểm chưa xảy ra.

### Definition of Done cho mỗi work package

1. Contract và scope rõ; quyền tenant/user/object đều kiểm tra ở Go.
2. Có SQL migration versioned, constraints/index và ứng xử khi upgrade/rollback; không AutoMigrate production.
3. Domain rules, side effects, audit và failure recovery tương đương nghiệp vụ đã chốt.
4. Có test meaningful cho happy path, invalid input, quyền, tenant isolation và race/retry phù hợp mức rủi ro; không đếm source-regex test là acceptance HTTP/browser.
5. Frontend của luồng tương ứng chạy trên Go, hoặc đánh dấu dependency chưa bàn giao rõ ràng.
6. Có bằng chứng command/result/browser scenario và cập nhật ledger; không lấy số dòng code hoặc số route làm bằng chứng hoàn thành.

### Quy tắc dữ liệu và sở hữu module

- ID mới là UUID; foreign key nghiệp vụ ở cùng tenant schema. Không đưa schema name từ client/JWT vào SQL.
- Điểm chính thức dùng numeric hoặc fixed-point; thời điểm dùng timestamptz, ngày học vụ dùng date; lịch giữ timezone Việt Nam.
- Snapshot/config/AI evidence có thể dùng JSONB versioned; không thay 92 model bằng một kho generic JSON CRUD.
- Không module nào tự sửa bảng do module khác sở hữu. Invariant đồng bộ đi qua application interface dùng cùng transaction; công việc sau commit đi qua event.
- Storage/cache/job/rate-limit/lease/idempotency key đều có tenant identity. Platform data có quyền riêng, không nằm mặc định trong tenant search_path.

## 6. Quyết định giữ nguyên và những việc không tự mở rộng

- CourseOffering giữ trạng thái paused theo [quyết định hiện hành](../../estude-backend/docs/lms-course-offering-implementation-progress.md). Kế hoạch có mục bảo toàn phạm vi, không tự kích hoạt Course hoặc chuyển toàn bộ quan hệ sang Course ID. Việc mở mô hình đó cần một quyết định sản phẩm riêng.
- Luồng student tự đăng ký tiếp tục trả từ chối theo source hiện có; không biến chuyển SaaS thành mở đăng ký học sinh tự do.
- Giữ đúng [chính sách rời lớp và lịch sử](../../estude-backend/docs/lms-access-withdrawal-and-history-policy.md), [quy tắc phân quyền](../../estude-backend/docs/dynamic-permissions.md), unified gradebook và evidence. Khi tài liệu và code khác nhau, ghi chênh lệch và chốt contract bằng use case; không port bug âm thầm.
- Không nhập dữ liệu cũ, không thay UI framework sang một thư viện mới chỉ để đồng bộ tech-stack đề xuất, không chia hệ thống thành microservices trong lần chuyển này.

## 7. Bắt đầu thực hiện

Thứ tự tiếp theo là **G11 → G12 → G13**. G10 đã nối AI/RAG/Study Coach và phân tích lớp có quota/lease/provenance. G09 đã hoàn thiện điểm danh, lịch, thông báo và chat trên nền sổ điểm/tiến độ G08. Mốc G02 đã đạt: provision tenant, cấp tài khoản, đăng nhập/OTP và quản lý quyền trong môi trường Go cô lập. G03 đã nghiệm thu học vụ, phân công/roster và liên kết phụ huynh; sau G08 có mốc LMS cốt lõi học vụ → nội dung → bài tập/thi → điểm/tiến độ. Dự án tiếp tục qua G11–G13 để chuyển đủ nghiệp vụ và triển khai production.

Khi triển khai một work package, cập nhật `status`, `evidence`, `notes` trong [MIGRATION_SCOPE.json](MIGRATION_SCOPE.json); giữ bằng chứng theo pha. Tái tạo [bảng coverage](MIGRATION_COVERAGE.md) bằng script sau khi source hoặc mapping thay đổi. Không cần tạo lại nền hoặc suy đoán phạm vi ở mỗi lượt tiếp theo.
