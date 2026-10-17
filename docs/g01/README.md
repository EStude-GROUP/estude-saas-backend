# G01 — Nền SaaS và adapter dùng chung

**Trạng thái: ACCEPTED ngày 15/10/2026**, đủ G01.1–G01.6, đã cập nhật ledger. Thực hiện trên nền Go đã có. Phạm vi gồm sáu work package G01.1–G01.6; Go vẫn chưa thay toàn bộ NestJS. G02 và các nghiệp vụ học tập giữ gate riêng. Các thay đổi chỉ được nghiệm thu sau khi bằng chứng dưới đây pass.

| Mục | Đã triển khai | Kiểm chứng |
|---|---|---|
| G01.1 Tenant/DB | Kiểm chính xác version/checksum control + tenant, transaction role/schema, lock/timeout, rollout độc lập có tổng hợp lỗi và audit; operator credentials/session/DB role riêng | Roles, isolation, rollback/panic, sai/future schema, upgrade, operator token và host |
| G01.2 HTTP/observability | Error envelope/code/requestId, 413, trusted proxy CIDR, readiness kiểm dependency/schema; metrics HTTP/module/outbox/queue, alerts, TLS template | Error/health/readiness, IP giả mạo, production config tests, container health |
| G01.3 Jobs | Payload/operation version, consumer ID, DLQ metadata, queue-loss reconcile, replay có audit/chặn inbox đã nhận, retention giữ task chưa ACK, scheduler tick nguyên tử, graceful shutdown | Redis thật, lost-task recovery, poison/DLQ, replay, concurrent scheduler, retention |
| G01.4 Storage | SDK S3-compatible, prefix tenant, signed staging upload, SHA256/size/MIME validation, sealed immutable object, owner authorization, short download URL và orphan cleanup | S3 protocol fixture: upload/confirm/download, retry, sửa staging sau confirm, sai checksum, chéo tenant, cleanup |
| G01.5 Email | SMTP/TLS adapter, template V1, encrypted variables, outbox chỉ giữ reference, delivery lease/retry/expiry, ambiguous state và operator resolve | SMTP fixture thật trên TCP: DATA accepted, QUIT disconnect, mất ACK, không gửi trùng, bắt buộc TLS, OTP không plaintext |
| G01.6 SaaS core | Plan/feature/limit, subscription state/renew/revision, branding, quota reserve/capture/release idempotent qua security-definer functions | 24 request tranh quota 3, settlement/retry/rollback, subscription expired/renew, role không sửa platform trực tiếp |

[API và interface](API.md), [vận hành](OPERATIONS.md), [bằng chứng](evidence/results.json). Bộ integration gồm 9 case foundation + 12 case G01; một case chứa nhiều assertion/race. Các case không thay thế load test hoặc production acceptance G13.

Go có thêm `cmd/control` và `cmd/scheduler`. Control process chỉ cần CONTROL_DATABASE_URL + PLATFORM_JWT_SECRET, không cần biết khóa JWT hoặc tài khoản quản trị của trường. Runtime control role không có membership vào tenant roles. API/worker chỉ sửa quota qua các function hẹp; tenant được suy từ SET LOCAL role, không từ tham số tenant ID do client truyền.

Một legacy endpoint của phase này là `GET /api/v1/health` đã có lại contract `{status:"ok",database:"up"}`. Đây là health vận hành public, không phụ thuộc hostname tenant; `/healthz` kiểm sống process, `/readyz` kiểm DB + Redis + control schema + storage khi được cấu hình. Các request nghiệp vụ vẫn phải resolve tenant và qua schema gate. Đây là ngoại lệ health được ghi rõ so với mô tả public-auth tenant scoped trong G00.

Frontend chỉ thêm helper `lib/saas-context.ts` để đọc same-origin `/api/v1/tenant`; không thay API_URL của auth-api hiện tại. Dữ liệu trả về có branding và portal từ registry, không có schema hoặc tenant header do client chọn. Bốn portal sẽ nối Go theo phase nghiệp vụ.

Giới hạn đã chốt: fixture S3 là S3rver local, SMTP là server fixture TCP; chưa dùng credential AWS/MinIO/SMTP thật hoặc triển khai production. Image MinIO từ hai registry không tải được trong môi trường này, nên fixture được pin riêng cho test; Node không nằm trong runtime image. Production cần bucket private, TLS/certificate, secret manager và kiểm provider ở staging/G13. G01 không triển khai thanh toán/cổng thu tiền, UI quản trị SaaS (G12), OTP/account flows (G02), các cron nghiệp vụ học tập hoặc pipeline AI (G10/G11).

G00 là snapshot lịch sử. Không tái tạo G00 sau khi source Go đã chuyển sang G01 rồi dùng log cũ làm bằng chứng; `scripts/g00/verify.cjs` sẽ báo source drift có chủ đích. G01 có source/evidence manifest riêng trong `evidence/results.json`.
