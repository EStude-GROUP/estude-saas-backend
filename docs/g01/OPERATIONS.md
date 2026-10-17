# Vận hành G01

Không có bước nào tự chạy migration trên database hiện tại khi API khởi động. Operator dùng migration-owner credentials; runtime dùng restricted roles. Migration `001` giữ nguyên, thêm `control/002_saas_core.sql` và `tenant/002_platform_adapters.sql`. Với database mới: init roles → migrate-control → tenant-create. Với nền đã provision: migrate-control → migrate-tenants. Các schema upgrade commit độc lập, tổng hợp lỗi và tiếp tục tenant khác; retry không chạy lại migration đã đúng checksum. Sai checksum phải được điều tra, không sửa record để bỏ qua.

```bash
go run ./cmd/estude migrate-control
go run ./cmd/estude migrate-tenants
# Operator bootstrap: password nhận qua BOOTSTRAP_OPERATOR_PASSWORD, không qua flag.
go run ./cmd/estude operator-create --account platform-admin
```

`estude_control` được tạo NOLOGIN nếu chưa có; môi trường thật phải cấp LOGIN/password riêng bằng secret manager. Script init Docker chỉ có password development. School role không có quyền DML vào platform tables; chỉ USAGE và EXECUTE các quota/entitlement/branding function. Schema migrations chỉ SELECT trong tenant role; job operation audit không cho UPDATE/DELETE. Không cấp estude_control tenant role membership hoặc DDL.

Các process: API `estude_api`, worker/scheduler `estude_worker`, dispatcher `estude_dispatcher`, control API `estude_control`; mỗi process có DATABASE_URL riêng (control dùng CONTROL_DATABASE_URL). Control chỉ nhận PLATFORM_JWT_SECRET, không cần school JWT key. Compose `--profile app` thêm scheduler; `--profile control` bật control API cổng local 8092. Các adapter tùy chọn ở development sẽ fail 503 nếu API cần chúng nhưng chưa cấu hình; production yêu cầu SMTP/storage/key đầy đủ.

## TLS, proxy và metrics

APP_ENV=production yêu cầu COOKIE_SECURE=true, tenant header tắt, PostgreSQL DSN `sslmode=verify-full`, HTTPS CORS/storage endpoints, SMTP TLS và METRICS_TOKEN tối thiểu 24 bytes. Dùng certificate/root CA thật; các DSN owner/worker/control cũng phải verify-full. `deploy/nginx/production.conf.example` cần thay domain và mount certificates trước dùng, không tự deploy. API không tin forwarded host; Nginx giữ Host và ghi lại X-Forwarded-For từ remote address. TRUSTED_PROXY_CIDRS chỉ chứa CIDR edge thực tế; không chấp nhận /0. Trực tiếp local giữ rỗng.

API metrics `/metrics`; worker/dispatcher dùng METRICS_ADDR trong mạng private. Prometheus local có targets/rules. Khi bật METRICS_TOKEN, cấu hình `authorization.credentials_file` cho từng scrape job và mount file secret tương ứng; không đưa token vào URL/repository. Metrics có HTTP route/module/status, enqueue/consume outcome, outbox pending/dead-letter và archived queue. Không có label user ID, email, raw path hoặc payload. Alerts là baseline, SLO/load thresholds chốt ở G13.

## Queue recovery

Dispatcher publish outbox batch bounded, backoff khi Redis down. Mỗi phút reconcile record đã publish >60 giây nhưng chưa ACK đúng consumer: task còn pending/active/retry giữ nguyên; Redis thiếu task thì requeue; archived chuyển DLQ cần operator; completed thiếu inbox được xử lý lại qua idempotent handler. TaskID gắn tenant+event, inbox gắn consumer+event. Resume tenant cho phép các task retry tiếp; suspend không thể thu hồi side effect đã được provider nhận trước đó.

```bash
go run ./cmd/estude job-list --slug demo-school
# Chọn eventId/aggregateId từ metadata, không cần xem OTP/payload.
go run ./cmd/estude job-replay --slug demo-school --event-id '<uuid>' \
  --operator '<operator-account>' --reason 'Handler fixed and reviewed before replay'
```

CLI cần MIGRATION_DATABASE_URL và REDIS_URL, không đọc/ghi inbox để ép gửi lại. Replay từ chối task đang active/pending hoặc đã ACK; xóa task state cũ, reset outbox rồi audit. Retention 30 ngày chỉ xóa event đã ACK và không còn scheduler/audit reference; event chưa ACK hoặc DLQ được giữ. Retired refresh tokens giữ thêm một ngày sau expiry, batch tối đa 500. Consumer errors chỉ ghi mã an toàn, không payload.

## Email và private storage

Cấu hình SMTP_ADDRESS/HOST/FROM, TLS, account nếu provider cần và MAIL_ENCRYPTION_KEY (base64 32 random bytes) riêng. AES-GCM key rotation cần drain/resolve pending deliveries trước thay key trong G01; không đổi key rồi retry ciphertext cũ. Provider có idempotency key nên dùng delivery UUID/Message-ID; SMTP Message-ID một mình không bảo đảm dedupe.

Khi mất ACK sau DATA hoặc worker mất lease SENDING, delivery chuyển AMBIGUOUS và giữ quota reservation. Operator kiểm provider trước:

```bash
go run ./cmd/estude mail-resolve --slug demo-school --delivery-id '<uuid>' \
  --delivered=true --operator '<operator-account>' --reason 'Provider confirmed DATA acceptance'
# Chỉ dùng --delivered=false sau khi xác nhận chưa gửi; đây là quyết định cho phép retry.
# Nếu outbox task đã archived, tiếp tục job-replay cho event tương ứng.
```

Secret của delivery SENT/FAILED/CANCELLED được xóa; maintenance xóa encrypted variables sau expiry, kể cả AMBIGUOUS. G02 mới nối vào challenge/reset/account flows; không đưa OTP vào queue dashboard.

Bucket phải private, block public access và có CORS phù hợp portal browser PUT; signing endpoint phải là host mà browser thực sự dùng. API/worker dùng S3 key riêng; Secret access key không được trả về; URL ký có access-key identifier và signature ngắn hạn theo S3 protocol. Staging URL không trở thành quyền truy cập sealed object. Confirm dùng buffer tối đa 20 MiB, tối đa bốn confirm/process; object version theo lease để worker cũ không ghi đè version mới. Cleanup retry xóa staging/sealed orphan, không xóa READY data; sau upload URL hết hạn thêm 5 phút mới quét staging READY. Production nên có bucket lifecycle bổ sung cho staging như lớp recovery, đồng bộ chính sách với retention ứng dụng.

## Kiểm chứng

```bash
npm ci --prefix scripts/g01/tooling --ignore-scripts --no-audit --no-fund
bash scripts/test-g01.sh
go vet ./...
go test -race -count=1 ./...
go build ./cmd/...
docker build -t estude-go:local .
bash scripts/smoke-container.sh
```

Test-G01 tạo PostgreSQL/Redis bằng Compose project ngẫu nhiên, port ngẫu nhiên và tmpfs; S3rver dùng thư mục tạm loopback, strict signatures; SMTP fixture TCP nằm trong Go test. Các script từ chối DB ngoài `estude_saas_test`/isolated flag, cleanup containers/network/temp data. CI cài Node chỉ cho fixture, runtime image vẫn chỉ có sáu Go binary, non-root UID 10001. Không có live AWS/MinIO/SMTP, thanh toán, MongoDB import hay deployment trong lượt này.

Tenant deletion policy G01: suspend trước, giữ schema/history; không có API/CLI tự DROP schema. Hard deletion, backup retention và khôi phục là quy trình vận hành cần nghiệm thu ở G13. Không dùng reset migration hoặc xóa schema để xử lý một tenant lỗi.
