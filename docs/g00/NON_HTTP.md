# Luồng ngoài HTTP và trạng thái chức năng — G00

`source-inventory.json` chứa source hash, 31 file domain/validator, 23 hook/timer/cron entries và 6 khai báo event realtime (ba inbound, ba điểm emit). Hook có thể là cơ chế retry/heartbeat của một workflow, không phải 23 nghiệp vụ độc lập. Sáu luồng nền đã có owner/phase trong `MIGRATION_SCOPE.json.backgroundJobs`:

| Workflow | Trigger nguồn | Owner đích / phase | Contract đích |
|---|---|---|---|
| identity.session-cleanup | onModuleInit + interval, mặc định 3.600.000ms | identity / G02 | Sweep session, retired token, OTP theo batch; không xóa active session sai expiry |
| assessment.attempt-expiration | startup, sweep mỗi 30s, bounded batch | exams / G07 | Request tự kiểm deadline; timer catch-up gọi cùng finalize service và academic gate |
| assessment.class-analysis | startup + poll mỗi 3s | studycoach / G10 | Lease/inputVersion/quota/cancel; không ghi kết quả input cũ |
| learning.subject-support-cache | startup + refresh mỗi 60s | learning / G11 | Cache version và lease, invalidation theo nguồn; stale không overwrite fresh |
| learning.review-reminder | Cron `0 0 18 * * *`, Asia/Ho_Chi_Minh | learning + engagement / G11 | Dedupe tenant/student/local date, quyền và trạng thái học tập kiểm lại |
| study-coach.material-processing | standalone worker, poll/heartbeat/retry | studycoach / G10 | Fingerprint/content hash/model/schema version, atomic bundle và lease fencing |

Các source path chi tiết ở ledger, các lời gọi xuyên service/exception/semantic check ở `call-graph.json`. `afterInit/handleConnection/handleDisconnect` của gateway cần port cùng realtime; không phải job queue. Socket expiry timer kết thúc kết nối theo token và session, không được vô hiệu hóa khi đổi transport.

Outbound side effects còn có: gửi mail OTP/reset/onboarding; upload/confirm/download/orphan cleanup S3; AI generation/provider call; invalidate cache; broadcast chat. G01 cung cấp adapter/delivery/retention, phase nghiệp vụ sở hữu authorization/idempotency. Không gọi provider thật để “kiểm baseline”.

| Chức năng nguồn | Trạng thái đã khóa | Quyết định port |
|---|---|---|
| Auth self-register student | DISABLED | Tiếp tục 403; trường cấp tài khoản, không mở public signup |
| CourseOffering | PAUSED_WITH_READINESS_GATES, 15 API/4 model | Giữ pause và fail-closed, không tự cutover LMS |
| Study Coach insights | FEATURE_FLAG, mặc định false, 3 API | Giữ cờ, DB readiness/version; test off/on riêng |
| Các operation còn lại | ACTIVE_SOURCE (source tồn tại) | Cần test/use case ở phase, không đồng nghĩa production đang bật |
| `/student/calendar` | Page + component có thật, route permission thiếu | G09 sửa mapping; không tái tạo lỗi deny-all |
| Trang public/about/help/login và redirect | UI/content hoặc routing | G12/G13; không tự tạo backend nghiệp vụ vì có page |

104 page có phase owner trong ledger. 288 call site frontend ở lib/context được trích AST, 105 operation không có caller khớp tĩnh; nguyên nhân gồm endpoint không dùng ở UI và URL tạo động. Không được suy “không có caller = xóa endpoint”. Các page/component khác được fingerprint trong source snapshot; source hiện không có marker ComingSoon/đang-phát-triển đủ rõ để phân loại thêm một chức năng như đã triển khai. Static examples/demo không được tính là nghiệp vụ backend đã hoàn thành.

G09 chuyển protocol realtime cùng client theo API_CONTRACT; source Socket.IO events/ACK/error được giữ về ngữ nghĩa và bổ sung tenant, correlation, version, dedupe. HTTP contract OpenAPI không bao phủ WebSocket; bộ acceptance có kiểm riêng join/send/revoke/broadcast/reconnect.
