# Kiểm chứng nền Go SaaS — 15/10/2026

Kết quả hiện hành: [G08 đã nghiệm thu](g08/README.md), với 152 integration subtest (25 G08), 28 unit Go/race, 257 test frontend, 58 route Chrome, Next production/ESLint, Docker/container smoke và local upgrade/readiness. [Manifest G08](g08/evidence/results.json) kiểm hash source/log và 17 HTTP contract. Các phần bên dưới giữ snapshot lịch sử của nền/G02; không mô tả trạng thái triển khai hiện tại.

## Kết quả

| Kiểm tra | Kết quả | Phạm vi |
|---|---|---|
| `go vet ./...` | PASS | Toàn bộ package Go hiện có |
| `go test -race ./...` | PASS | 5 unit tests: cấu hình production, password, JWT, tenant identifier và hostname; integration không tự chạy khi thiếu opt-in |
| `go build ./cmd/...` | PASS | API, worker, dispatcher, operator CLI |
| `bash scripts/test-integration.sh` | PASS | 9 scenario groups trên PostgreSQL 17 và Redis thật, race detector bật; lần chạy cuối 5.400s ở cấp package |
| Docker image build | PASS | Bốn binary, image `estude-go:local`, runtime user 10001 |
| `bash scripts/smoke-container.sh` | PASS | Operator CLI → schema/role/admin; API readiness/login; dispatcher → Redis → worker → notification trên các container riêng |
| Compose config | PASS | Profile app, edge và observability parse được; không đồng nghĩa đã triển khai production |
| NestJS và frontend hiện có | Không sửa source | Giữ làm nguồn nghiệp vụ/giao diện; không chạy lại toàn bộ test cũ trong lượt chuyển nền này |

## Chín nhóm acceptance

1. **Database roles và pool:** login API chưa SET ROLE không đọc được tenant data; role tenant A không đọc tenant B hoặc tạo table; 16 transaction xen kẽ trên pool một connection giữ đúng dữ liệu; role/search_path trở về trạng thái gốc.
2. **Provisioning rollback:** chèn lỗi khi bootstrap; registry, PostgreSQL schema và role đều không còn sau rollback. Migration control và tenant chạy lại không ghi lại seed hay hỏng schema.
3. **Tenant-bound auth:** hai trường có account `admin` độc lập; login sai portal bị từ chối; JWT tenant A không dùng được ở B; refresh xoay token; reuse token cũ thu hồi session cả token vừa phát.
4. **HTTP và RBAC:** host chưa đăng ký, header tenant và forwarded host giả không chọn được tenant; Origin của tenant khác bị từ chối; gán quyền rỗng có hiệu lực ngay với access token còn hạn; session self-service vẫn dùng được.
5. **Cookie/JSON contract:** cookie refresh host-only, HttpOnly, SameSite Strict, đúng auth path; token/password hash không lộ trong JSON; từ chối field lạ và nhiều JSON object. Host có port local vẫn xác minh đúng Origin.
6. **Event idempotency/rollback:** giao một event hai lần chỉ có một notification; event của tenant khác không được xử lý; outbox insert rollback cùng business transaction.
7. **Consumer failure:** lỗi sau khi ghi notification rollback cả side effect và consumed marker để retry có thể làm lại.
8. **Tenant suspension:** API và job đều từ chối tenant suspended; resume khôi phục khả năng xử lý.
9. **Outbox/queue thật:** inject lỗi enqueue để xác minh event vẫn pending và có backoff; sau đó publish bằng Asynq/Redis thật, worker ghi notification vào đúng schema tenant B.

## Môi trường và dữ liệu

Hai script tạo Compose project tên riêng theo PID, database `estude_saas_test`, port host ngẫu nhiên và PostgreSQL tmpfs. Integration từ chối mutation nếu database name hoặc cờ isolation không đúng. Các container/network test được dọn sau khi xong. Không dùng MongoDB/.env của LMS cũ, không kết nối Atlas, S3 hay Gemini và không sửa các service Docker có sẵn.

Image local được giữ lại để chạy thử. Compose local và CI workflow là cấu hình được cung cấp trong source; chưa tạo deployment công khai, chưa chạy GitHub Actions trên repository từ xa.

## Giới hạn thực tế

- Đây là acceptance của phần nền, không phải acceptance toàn bộ 339 endpoint LMS cũ. Route Go có cùng path chưa chứng minh đầy đủ DTO, side effects và error parity.
- Chưa kiểm thử giao diện bốn portal trên backend Go, vì đa số module nghiệp vụ chưa port.
- Chưa port accounts/OTP, policy editor, content, assignments/exams/gradebook, attendance/calendar/chat, parents/reports, learning support hoặc Study Coach.
- Chưa kiểm thử storage/email/AI provider, billing/quota, custom-domain verification, Redis storage-loss reconciliation, tenant backup/restore, chaos failover hoặc tải production.
- Metrics endpoint và file cấu hình monitoring đã có; chưa nghiệm thu dashboard/alert của Prometheus/Grafana, chưa tích hợp Sentry.
- Runtime hiện không tin IP proxy. Khi đi qua Nginx, limiter nhìn thấy IP Nginx; cấu hình trusted proxy CIDR và kiểm thử IP spoofing phải hoàn thiện trước production để rate limit theo client thật.
- Strict refresh reuse detection có thể thu hồi phiên khi hai browser tab cùng xoay một refresh token. Cần kiểm chứng và chốt phối hợp refresh nhiều tab trước release; không giảm bảo vệ bằng cách bỏ kiểm tra reuse.

Xem [lộ trình tiếp theo](MIGRATION_PLAN.md). Nghiệm thu nền không cho phép gọi toàn bộ chuyển đổi Go là hoàn tất.

## G02 — Accounts, OTP và RBAC (15/10/2026)

G02.1–G02.4 và 35 endpoint đã ACCEPTED với [bằng chứng riêng](g02/evidence/results.json): 37 integration subtest, 7 unit test Go, 257 test frontend, production frontend build, Docker và smoke năm process. Chrome kiểm bốn portal, OTP/reset, phiên nhiều tab và 27 route identity. Import 10.000 tài khoản có đủ user/audit/outbox trong một transaction; tệp vượt giới hạn hoặc có lỗi không ghi một phần. Xem [phạm vi và giới hạn](g02/README.md); dashboard/học vụ/realtime và provider production tiếp tục ở phase sở hữu.
