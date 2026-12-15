# EStude SaaS — Go backend

Backend chạy bằng Go; source NestJS được giữ để đối chiếu nghiệp vụ trong quá trình chuyển đổi. **G00–G12 đã nghiệm thu: nền SaaS, tài khoản, học vụ, nội dung, bài tập, ngân hàng câu hỏi, bài thi, sổ điểm/tiến độ, điểm danh, lịch, thông báo, chat, AI/RAG, Study Coach, phân tích cá nhân, kế hoạch và hỗ trợ học tập, dashboard, phụ huynh và SaaS job operations.** Source cũ có 92 models và 339 HTTP endpoints; **339/339 endpoint** đã đạt gate. Xem [G12](docs/g12/README.md), [inventory](docs/LEGACY_INVENTORY.md) và [lộ trình](docs/MIGRATION_PLAN.md).

Module Go là `github.com/EStude-IUH/estude-backend`; Git remote của source SaaS là `https://github.com/SaaS-Estude/estude-backend.git`. Module path hiện được giữ để ổn định import, độc lập với remote triển khai. Tên thư mục checkout có thể giữ `estude-backend-go`.

Nhật ký thao tác có tác vụ dọn mỗi 30 ngày, chỉ xóa các mục cũ hơn 30 ngày trong
nhật ký quản trị. Cần migrate tenant `036_activity_log_retention` và triển khai
API/worker mới; scheduler/worker phải đang chạy. Lịch sử nghiệp vụ được giữ riêng.
Xem [cơ chế lưu giữ nhật ký](docs/g03/API.md#lưu-giữ-nhật-ký-thao-tác).

Kế hoạch thực hiện hiện hành gồm **14 giai đoạn G00–G13**, với phạm vi từng API/model/page/job tại [MIGRATION_SCOPE.json](docs/MIGRATION_SCOPE.json) và bảng tổng hợp [MIGRATION_COVERAGE.md](docs/MIGRATION_COVERAGE.md). Frontend được nối và nghiệm thu theo từng module.

**G00 đã hoàn thiện đặc tả và kiểm chứng baseline:** xem [hồ sơ G00](docs/g00/README.md), [contract API](docs/g00/API_CONTRACT.md), [thiết kế dữ liệu](docs/g00/DATA_MODEL.md) và [70 tình huống nghiệm thu](docs/g00/ACCEPTANCE.md). [G01 hoàn thiện nền và adapter](docs/g01/README.md); [G02 hoàn thiện tài khoản/OTP/RBAC](docs/g02/README.md). [G03 hoàn thiện học vụ, phân công, roster và liên kết phụ huynh](docs/g03/README.md). [G04 hoàn thiện nội dung, tài liệu và không gian học tập](docs/g04/README.md). [G05 hoàn thiện bài tập/nộp bài và nền sổ điểm](docs/g05/README.md). [G06 hoàn thiện ngân hàng câu hỏi thủ công, folders, ảnh riêng tư và snapshot port](docs/g06/README.md). [G07 hoàn thiện bài thi, attempt, grading, công bố kết quả và thi bù](docs/g07/README.md). [G08 hoàn thiện sổ điểm, báo cáo học kỳ/cả năm và tiến độ](docs/g08/README.md). [G09 hoàn thiện điểm danh, lịch, thông báo và chat](docs/g09/README.md). [G10 hoàn thiện AI/RAG, Study Coach và phân tích lớp](docs/g10/README.md). [G11 hoàn thiện phân tích cá nhân, evidence/baseline, kế hoạch, đánh giá lại và hỗ trợ học tập](docs/g11/README.md). [G12 hoàn thiện dashboard, báo cáo/phụ huynh, branding và SaaS job operations](docs/g12/README.md). Bước tiếp theo là G13 — nghiệm thu production và cutover.

Quyết định đã chốt với chủ project:

- Mỗi trường/trung tâm là một tenant.
- Khởi tạo dữ liệu PostgreSQL mới; giữ nghiệp vụ và giao diện, không nhập dữ liệu MongoDB cũ.
- Giữ Next.js/TypeScript/Tailwind. Chuyển nghiệp vụ backend sang Go + Gin, GORM + SQL.
- Modular monolith; API, control API, scheduler, outbox dispatcher và Asynq worker là các process cùng codebase.
- Một PostgreSQL database, schema `platform` dùng chung và schema `tenant_<uuid>` riêng cho từng tenant.

Tự động thiết lập DNS Cloudflare (proxy cam), gắn domain Vercel và sửa proxy đăng nhập: xem [hướng dẫn domain](docs/domains/README.md). Cần migration control `015_domain_automation` và `PORTAL_PROXY_SECRET` dùng chung giữa backend với hai frontend.

## Đã triển khai

- Tenant provisioning nguyên tử: tạo registry, schema, role, chạy migration, seed nhóm quyền, tạo admin, tạo domain và event trong một transaction.
- CLI tạo/list/suspend/resume tenant và nâng phiên bản schema có checksum/advisory lock.
- API/worker dùng login `NOINHERIT`; chỉ vào tenant role bằng `SET LOCAL ROLE` trong transaction. Connection trả pool không giữ role/search_path của tenant trước.
- Resolve tenant bằng hostname đã đăng ký. JWT và refresh cookie gắn tenant; không lấy schema từ header hoặc JWT.
- Đăng nhập đúng portal, Argon2id, JWT HS256 có issuer/audience/expiration; refresh token opaque lưu SHA-256, xoay vòng và thu hồi phiên khi phát hiện token đã dùng lại.
- Thu hồi phiên hiện tại, mọi phiên, hoặc một thiết bị; kiểm tra user/session/quyền từ DB trên mỗi request.
- Quyền động: policy/group/assignment, revision CAS, nhóm mặc định vs gán rỗng, chống tự mất quyền quản trị và bảo vệ tài khoản quản lý quyền; UI ma trận quyền dùng Go trong bản staging.
- Transactional outbox → Redis/Asynq → consumer; inbox chống tác dụng DB bị lặp. Consumer thông báo chào mừng là luồng chứng minh xuyên suốt.
- Rate limit Redis theo tenant/IP; health/readiness, request ID, structured log, Prometheus metrics.
- Docker Compose local, cấu hình Nginx/Grafana/Prometheus và workflow CI/CD.
- G01: operator credentials/audience/session/DB role riêng; plan/subscription/branding và quota nguyên tử.
- G01: signed private storage upload/confirm/download, SMTP delivery state có mã hóa/reconcile; scheduler, DLQ/replay/retention và queue-loss recovery.
- G02: cấp tài khoản, default password hashes, OTP/first login/reset, profile/avatar, import/export XLSX nguyên tử tối đa 10.000 dòng, actor audit và phiên nhiều tab.
- G04: nội dung nháp/công bố/lưu trữ, bài học/tài nguyên có lịch mở, thư viện và file riêng tư tối đa 50 MiB, signed preview/download, raw access revision history; `make test-g04` / Pipeline RAG đã nối ở G10 và completion ở G08.
- G03: năm học/học kỳ, môn học/thành phần điểm, XLSX môn tối đa 1.000 dòng, lớp/phân công/ghi danh có lịch sử interval, scope giáo viên và liên kết phụ huynh; audit/outbox/inbox nguyên tử. CourseOffering giữ đủ 15 route ở trạng thái pause.

Bán gói SaaS qua PayOS (trang giá/mua công khai, webhook, gia hạn tháng/năm, nâng cấp có khấu trừ, tạo trường tự động sau thanh toán): xem [docs/billing](docs/billing/README.md); cần migration control `012_billing` và giá mẫu phải được thay trước khi bán.

Sổ điểm và kết quả học sinh/phụ huynh đã có ở G08; dashboard phụ huynh và AI tiếp tục theo các gate sau. Frontend chỉ dùng Go qua same-origin `/api/v1`; không còn biến chọn backend. Những module chưa chuyển xong được kiểm soát theo trạng thái trong `lib/features.ts`. Adapter S3-compatible và SMTP đã có; credential/provider thật chưa được kiểm trên production. [Giao diện quản trị SaaS](docs/saas-console/README.md) đã được bổ sung sớm theo yêu cầu; payment provider, Sentry và các dashboard liên module tiếp tục theo lộ trình. Không có fallback gọi backend NestJS cho route chưa port.

## Triển khai EC2

Xem [triển khai SaaS trên EC2 và kết nối Vercel](deploy/ec2/README.md). Cấu hình production dùng Compose project, database, volumes, mật khẩu và Nginx vhost riêng để chạy cùng instance với backend EStude cũ.

Push `main` chạy CI, publish image SaaS lên GHCR rồi deploy EC2, sao lưu và migrate
database trước khi khởi động phiên bản mới. Pull request/nhánh khác chỉ chạy CI.
Cần cấu hình [GitHub Secrets cho CD](deploy/ec2/README.md#cicd-github-actions) trước lần push đầu tiên.

Sao lưu dữ liệu tất cả các trường ra ngoài EC2: lệnh `cmd/backup` mã hóa dump
PostgreSQL và lưu vào bucket S3 riêng có **Object Lock** (không xóa/ghi đè được
trong thời gian giữ), chạy mỗi ngày 02:15 bằng systemd timer. Xem
[thiết lập AWS, IAM, timer và khôi phục](deploy/ec2/BACKUP.md).

## Chạy local

Các lệnh thường dùng qua Makefile:

```bash
make help                 # Xem các target
make build                # Build 8 binary vào bin/
make build-api            # Chỉ build API
make build-control        # Chỉ build control API
make check                # Format check + vet + race tests
make docker-build         # Build image estude-go:local
make start                # Build/chạy toàn bộ backend nghiệp vụ và quản trị SaaS
make up                   # Build/chạy các process nghiệp vụ bằng Compose
make control-up           # Build/chạy control API và provisioner
make ps                   # Xem trạng thái
make logs SERVICES="api control"
```

`make build` tạo `api`, `worker`, `dispatcher`, `scheduler`, `control`, `provisioner`, `estude`, `backup` trong `bin/`. Có thể build song song bằng `make -j2 build`, đổi thư mục bằng `BIN_DIR=...` hoặc đổi image bằng `make docker-build IMAGE=estude-go:dev`. Build mặc định dùng `CGO_ENABLED=0`, `-trimpath`, `-ldflags="-s -w"` như Dockerfile; không cần database hoặc `.env` để build.

Compose targets tự dùng `.env` và thêm `.env.platform-local` khi file tồn tại, để giữ khóa quản trị SaaS riêng. `make infra-up` chỉ bật PostgreSQL/Redis. Sau khi đã migrate và tạo tenant, dùng `make start` để build và chạy cả backend nghiệp vụ lẫn control API/provisioner trong một lệnh; lệnh này không tự chạy migration hoặc frontend. Có thể chạy riêng bằng `make up` và `make control-up`. Thiết lập control local lần đầu theo [hướng dẫn SaaS Console](docs/saas-console/README.md). `make down` giữ volume dữ liệu.

SaaS admin hỗ trợ sửa tên trường, subdomain và tên miền gốc tại **Quản lý → Thông tin trường** qua `GET/PUT /api/platform/v1/tenants/:tenantId/profile`. Cần migration control `008_tenant_profiles`; sau khi migrate, chạy các service Go cùng phiên bản. Thay đổi có revision, audit trước/sau và cập nhật bốn địa chỉ portal trong một transaction, giữ nguyên UUID/schema và dữ liệu học tập. Địa chỉ cũ ngừng truy cập sau khi lưu; DNS/HTTPS và domain frontend được tự thiết lập khi bật kết nối Cloudflare/Vercel; xem hướng dẫn domain ở trên.

SaaS Admin tự refresh access token 15 phút trong phiên 7 ngày. Cần migration control `009_operator_refresh` và cập nhật backend/frontend admin; phiên cũ cần đăng nhập lại một lần để nhận refresh cookie. Xem [luồng phiên quản trị](docs/saas-console/README.md).

Popup quản lý trường dùng một nút **Lưu thay đổi** ở chân popup. Frontend gửi các nhóm đã sửa qua `PUT /api/platform/v1/tenants/:tenantId` (`profile`, `settings`, `subscription`, `status`, `renewal` tùy chọn). Backend kiểm tra phiên và revision, áp dụng các quy tắc quota/lifecycle/gia hạn hiện có và commit mọi nhóm cùng audit trong một transaction; lỗi ở bất kỳ nhóm nào rollback toàn bộ. Endpoint này dùng migration hiện có, không cần migration mới.

Các target chạy trực tiếp trên host (`make run-api`, `make run-worker`, `make run-control`, ...) và migration (`make migrate`) cần export các biến môi trường như hướng dẫn dưới. Makefile không tự nạp secret vào biến Make. Kết nối PostgreSQL dùng các trường riêng:

```dotenv
DATABASE_HOST=localhost
DATABASE_PORT=55431
DATABASE_NAME=estude_saas
DATABASE_SSLMODE=disable
DATABASE_ROLE_MODE=single
DATABASE_USER=estude_owner
DATABASE_PASSWORD=local_owner_password
```

Local dùng `DATABASE_ROLE_MODE=single`: API, worker, dispatcher, scheduler, CLI và provisioner cùng đọc `DATABASE_USER/PASSWORD`. Không cần khai báo `MIGRATION_DATABASE_USER/PASSWORD`, `WORKER_DATABASE_USER/PASSWORD` hoặc `DISPATCHER_DATABASE_USER/PASSWORD`; các trường và URL riêng của ba nhóm này được bỏ qua trong chế độ single. Tài khoản chung cần quyền tạo/sửa schema để chạy migration. Các transaction tenant vẫn chuyển sang role tenant với `SET LOCAL ROLE`. Control tiếp tục dùng `CONTROL_DATABASE_USER/PASSWORD` riêng.

Production dùng `DATABASE_ROLE_MODE=separate`; single chỉ được bật khi `APP_ENV=development`. Trong separate, API dùng `DATABASE_USER/PASSWORD`, worker/scheduler dùng `WORKER_DATABASE_USER/PASSWORD`, dispatcher dùng `DISPATCHER_DATABASE_USER/PASSWORD`, CLI/provisioner dùng `MIGRATION_DATABASE_USER/PASSWORD`. Worker và dispatcher có thể dùng chung `DATABASE_PASSWORD` nếu không đặt mật khẩu riêng, nhưng user vẫn phải là role hạn chế quyền tương ứng. Có thể ghi đè host/port/name/SSL theo tiền tố, ví dụ `CONTROL_DATABASE_HOST`. Backend tự ghép và escape mật khẩu có ký tự đặc biệt; production yêu cầu `DATABASE_SSLMODE=verify-full`.

Trong separate, các biến `DATABASE_URL`, `WORKER_DATABASE_URL`, `DISPATCHER_DATABASE_URL`, `CONTROL_DATABASE_URL`, `MIGRATION_DATABASE_URL` cũ vẫn được hỗ trợ và có ưu tiên cao hơn các trường tách của cùng nhóm; bỏ biến URL cũ khi chuyển sang cấu hình tách. `make migrate` luôn chạy platform trước tenant, kể cả khi dùng `-j`. Integration đầy đủ dùng `make integration`; kiểm tra unit/lint/build SaaS admin và API quản trị dùng `make test-console`.

Cần Docker Compose v2 và Go 1.25 (toolchain được khai báo trong `go.mod`). Chạy từ thư mục này:

```bash
[ -f .env ] || cp .env.example .env
# Thay JWT_ACCESS_SECRET bằng giá trị riêng trước khi chạy.
set -a
source .env
set +a
docker compose up -d --wait postgres redis
go run ./cmd/estude migrate-control
go run ./cmd/estude migrate-tenants
```

Tạo tenant mới. CLI nhận mật khẩu qua môi trường, không qua argument:

```bash
read -rs -p 'Mật khẩu admin tenant: ' BOOTSTRAP_ADMIN_PASSWORD
export BOOTSTRAP_ADMIN_PASSWORD
go run ./cmd/estude tenant-create \
  --slug demo-school --name 'Trường Demo' --base-domain localhost \
  --account admin --operator local-owner
unset BOOTSTRAP_ADMIN_PASSWORD
go run ./cmd/estude tenant-list
```

Khởi động API/dispatcher/worker/scheduler trong bốn terminal đã nạp `.env`:

```bash
go run ./cmd/api
# Terminal khác:
go run ./cmd/dispatcher
# Terminal khác:
go run ./cmd/worker
# Terminal khác:
go run ./cmd/scheduler
```

Hoặc sau migration và tạo tenant, chạy bốn process bằng Docker:

```bash
docker compose --profile app up -d --build
```

Nếu chỉ chạy bằng Docker, CLI trong image có thể dùng mạng Compose để migration vào đúng PostgreSQL qua service provisioner:

```bash
docker compose --profile control run --build --rm --no-deps provisioner /app/estude migrate-control
docker compose --profile control run --rm --no-deps provisioner /app/estude migrate-tenants
```

Lệnh host `go run` dùng `localhost:55431` trong `.env`; CLI bên trong container dùng `postgres:5432` (ghi đè bằng `COMPOSE_DATABASE_HOST/PORT` khi cần). Compose truyền đúng user/password cho từng tiến trình. Khi khởi tạo volume mới, PostgreSQL lấy mật khẩu owner từ `MIGRATION_DATABASE_PASSWORD` hoặc `DATABASE_PASSWORD` nếu không đặt riêng; các role hạn chế quyền và control cũng được khởi tạo cho chế độ separate. Với volume đã có dữ liệu, đổi `.env` không tự đổi mật khẩu PostgreSQL: cần cập nhật role tương ứng trong database; đổi mật khẩu chung thì cập nhật cả ba role runtime. Không xóa volume để đổi mật khẩu. Go không tự nạp `.env`, cần `source` như bước trên. Container PostgreSQL healthy chỉ xác nhận database chạy, không xác nhận đã migration hoặc có tenant.

Nếu `/readyz` trả 503 và log dispatcher báo `database schema is unavailable or incompatible`, kiểm migration trước. Nếu readiness 200 nhưng `/tenant` trả 404, kiểm `tenant-list` và hostname đã đăng ký, rồi tạo tenant khi chưa có. Không xóa volume để sửa lỗi thiếu migration.

Kiểm tra tenant bằng host đã đăng ký:

```bash
curl -H 'Host: admin.demo-school.localhost' http://127.0.0.1:8090/api/v1/tenant
curl http://127.0.0.1:8090/readyz
```

Hostname của bốn portal: `admin.demo-school.localhost`, `teacher.demo-school.localhost`, `student.demo-school.localhost`, `parent.demo-school.localhost`. Production dùng dạng `admin.<tenant>.estude.io.vn`; DNS/TLS wildcard phù hợp phải được cấu hình riêng.

Ở local có thể bật `ALLOW_TENANT_HEADER=true` rồi gửi `X-Tenant-Slug: demo-school` tới API trực tiếp. Production từ chối khởi động khi bật cờ này. Không dùng tenant header làm cơ chế routing production.

## Frontend

Frontend staging Go dùng cùng origin với API:

```env
NEXT_PUBLIC_API_URL=/api/v1
```

Local development dùng proxy Node trên máy host để tránh kết nối từ container tới Next.js bị firewall chặn. Nếu đã bật Nginx Docker, dừng riêng dịch vụ đó để giải phóng port 8091:

```bash
docker compose --profile app --profile edge stop nginx
```

Giữ Go API chạy tại 8090; dừng Next dev server cũ trước khi chạy frontend:

```bash
cd ../estude-frontend
npm run dev:saas
```

Lệnh `dev:saas` chạy Next ở 3000 và proxy local ở 8091, tự đặt hai biến trên và để trống biến ép portal để hostname chọn đúng vai trò. Mở `http://admin.demo-school.localhost:8091/login` hoặc hostname teacher/student/parent tương ứng. Proxy giữ Host gốc, chuyển `/api/v1` tới Go port 8090 và các đường dẫn giao diện/HMR tới Next port 3000. Backend phụ thuộc hostname để xác định tenant; không dùng một URL cố định `localhost:8090` cho mọi tenant. Sau khi đổi biến `NEXT_PUBLIC_*`, restart dev server hoặc build lại frontend.

`deploy/nginx/default.conf` vẫn là cấu hình edge riêng, chỉ bật Nginx ở port 8091 khi đã dừng proxy Node và bảo đảm container kết nối được `host.docker.internal:3000`. Proxy Node chỉ phục vụ local development.

Frontend mặc định vẫn dùng backend cũ nếu chưa opt-in. Chỉ các module đã đạt gate được bàn giao trong bản staging Go; phần lớn nghiệp vụ LMS tiếp tục theo lộ trình, không fallback sang NestJS khi route chưa port.

## Giao diện quản trị SaaS

Source riêng: [estude-saas-admin](../estude-saas-admin/README.md). Local đã thiết lập tài khoản và migration thì chạy `make start`, sau đó chạy `npm ci` và `npm run dev` tại thư mục `estude-saas-admin`, mở **http://platform.localhost:3005/platform**. Không cần chạy FE trường học để quản trị SaaS. Credential `saas.admin` nằm trong `.env.platform-local` (0600). Các lần chạy Compose sau cần `--env-file .env --env-file .env.platform-local --profile app --profile control` để giữ khóa phiên độc lập. Xem [thiết lập lần đầu, API và kiểm chứng console](docs/saas-console/README.md).

## Vận hành tenant

```bash
go run ./cmd/estude tenant-status --slug demo-school --status SUSPENDED --operator local-owner
go run ./cmd/estude tenant-status --slug demo-school --status ACTIVE --operator local-owner
go run ./cmd/estude migrate-tenants
```

Migration là thao tác operator riêng. API, dispatcher và worker không cần owner credential và không tự chạy DDL/AutoMigrate. Compose hiện là môi trường local với credential mẫu, chưa phải cấu hình production. Runtime credentials, Redis authentication/TLS, TLS ở edge và giám sát queue cần cấu hình cho môi trường thật; backup ngoài server theo [BACKUP.md](deploy/ec2/BACKUP.md).

`user-create` là công cụ bootstrap có mật khẩu chỉ định qua `BOOTSTRAP_USER_PASSWORD`, chưa thay thế luồng tài khoản nhà trường cấp, default password và first-login OTP của LMS cũ.

## Kiểm chứng

```bash
go test -race ./...
go vet ./...
go build ./cmd/...
bash scripts/test-integration.sh
docker build -t estude-go:local .
bash scripts/smoke-container.sh
```

Integration script tạo PostgreSQL/Redis **riêng**, port ngẫu nhiên, database `estude_saas_test`, rồi dọn đúng Compose project vừa tạo. Test từ chối chạy mutation nếu thiếu opt-in và tên database test. Không dùng `.env` MongoDB hoặc service dev của các project khác.

Các tình huống được kiểm chứng: hai tenant cùng account name; DB ACL và connection pool; rollback provisioning; JWT/refresh khác tenant; token reuse; giả mạo host/header; thu hồi quyền trong phiên; suspension; duplicate event; rollback outbox; Redis → worker → notification thật. Xem [hướng dẫn kiểm thử](docs/VALIDATION.md).

Tái tạo inventory từ source NestJS, không truy cập database:

```bash
node scripts/inventory-legacy.cjs
```

G05: `make test-g05` kiểm API, private S3, Chrome và hồi quy G02–G04. GradeItem thiếu cấu hình giữ pending; completion/official mapping/sổ điểm đầy đủ thuộc G08.

G06: `make test-g06` kiểm ngân hàng câu hỏi/folders/private PNG/snapshot port và hồi quy G02–G05. Đề công bố, active attempt và student exam projection đã kiểm lại ở G07; AI generation/approval G10.

G07: `make test-g07` kiểm 23 API, 11 trang và expiration job. Highest finalized family, chấm tự luận, công bố/regrade giữ snapshot, thi bù và lịch riêng đã nối FE Go. Xem [vận hành G07](docs/g07/OPERATIONS.md); official mapping/report và aggregate completion đã kiểm lại ở G08.

G08: `make test-g08` kiểm 17 API, sổ điểm/nhập Excel/báo cáo, progress và hồi quy API/Chrome. Tổng **211/339 endpoint** đã nghiệm thu. Tenant migration 009 và sáu runtime local đã cập nhật, giữ volume và credentials. Xem [vận hành G08](docs/g08/OPERATIONS.md).

G09: `make test-g09` kiểm 18 API, điểm danh/closure, calendar, notification và WebSocket, cùng hồi quy API/Chrome. Tổng **229/339 endpoint** đã nghiệm thu. Migration tenant 010 và sáu runtime local đã cập nhật, giữ volume/credentials. FE vẫn `npm run dev:saas`; khởi động lại proxy để nhận WebSocket. Xem [vận hành G09](docs/g09/README.md#van-hanh).


### G10: AI, RAG và Study Coach

Xem [cấu hình và nâng cấp](docs/g10/README.md#van-hanh), [hợp đồng 43 API](docs/g10/README.md#api) và [phạm vi G10](docs/g10/README.md). Cần pgvector (image `deploy/postgres`) và Poppler (`poppler-utils` khi chạy Go trên host). Khóa `GEMINI_API_KEY` chỉ ở backend; Next.js tiếp tục gọi `/api/v1`. `STUDY_COACH_INSIGHTS_ENABLED` mặc định false. Thiếu provider/storage trả capability/lỗi 503 rõ ràng.

`make test-g10` chạy fixture riêng với PDF/AI synthetic, PostgreSQL pgvector/Redis/S3 và Chrome; không dùng dữ liệu trường hiện tại. Log test chỉ giữ local dưới `/tmp`. Generation/class analysis/Study Coach chạy ngoài transaction khi gọi provider, rồi recheck quyền/source/lease trước khi commit.

### G11: Evidence, kế hoạch và hỗ trợ học tập

G11 bổ sung 62 API, 22 model, 13 page, 2 jobs và 4 work package; tổng **334/339 endpoint**. Bao gồm phân tích có trích dẫn, practice/hints/retry/history, baseline/version, review AI, plans/cohorts/tasks, AFTER/RETENTION và inbox hỗ trợ. Xem [hướng dẫn G11](docs/g11/README.md#van-hanh).

`make test-g11` kiểm Go/race, toàn bộ API, Next production và Chrome. Frontend giữ `npm run dev:saas`, API `/api/v1`. Local đã nâng tenant 014 và chạy sáu process Go; giữ PostgreSQL volume/tenant registry. Nhắc ôn tập 18:00 Asia/Ho_Chi_Minh dùng outbox/Asynq và chống trùng theo tenant, học sinh, ngày.

Bằng chứng luyện có gợi ý không dùng thay đánh giá tự làm; xác nhận đọc tài liệu không khẳng định đã hiểu. So sánh cải thiện chỉ khi đủ câu mới, đúng mục tiêu/quy tắc và giáo viên xác nhận tương đương. Live provider quality/cost và production load/cutover tiếp tục G13.

### G12: Dashboard, phụ huynh và SaaS job operations

G12 hoàn thiện 5 API legacy cuối, 9 trang trường học, ngưỡng cảnh báo có revision/audit và branding theo tenant ở cả bốn portal. Source SaaS admin riêng bổ sung metadata/dead-job replay có lý do, CAS, Redis/inbox guard và hai audit. Tổng **339/339 endpoint legacy** đã nghiệm thu nghiệp vụ; G13 còn kiểm tải, disaster recovery, live provider và deployment cuối.

`make test-g12` chạy Go/race, toàn bộ API, hai Next production apps, Chrome và Docker. Local đã nâng control006/tenant015 và sáu process Go, giữ registry/tài khoản/volume. FE vẫn `npm run dev:saas`, API `/api/v1`; SaaS admin `npm run dev` tại project riêng. Xem [contract và vận hành G12](docs/g12/README.md#van-hanh).

Báo cáo nghiệm thu từng giai đoạn không lưu trong Git. README, contract, kiến trúc, kế hoạch và source kiểm thử được giữ; xem [các lệnh kiểm tra](docs/VALIDATION.md) để kiểm source hiện tại.

## Lớp môn học

Luồng tạo nhóm theo lớp/môn/học kỳ, phân công, ghi danh và mở/đóng lớp đã nối với nội dung, bài tập, đề thi, sổ điểm, tiến độ và điểm danh. Cần migration tenant `017_course_workspaces.sql` và frontend cùng phiên bản. Xem [logic đối chiếu source cũ, chuyển dữ liệu và kiểm chứng](docs/course-workspaces.md).
