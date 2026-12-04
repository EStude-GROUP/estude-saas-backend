# Giao diện quản trị SaaS

Phần quản trị SaaS được đưa lên trước theo yêu cầu, thuộc phạm vi G12.3. G12 đã nghiệm thu dashboard/phụ huynh và phần job operations; xem [hồ sơ G12](../g12/README.md).

## Mở ở local

Local đã có tài khoản SaaS, `.env.platform-local` và migration hiện hành:

```bash
cd estude-backend-go
make start
```

Script khởi tạo local một lần đã được xóa. Giữ `.env.platform-local` mode 0600 với khóa JWT độc lập và thông tin tài khoản `saas.admin`; file này được ignore và loại khỏi Docker build. `make start` nạp cấu hình hiện có, không tạo lại tài khoản hoặc chạy migration. Control API dùng role `estude_control`, port 8092. Tiến trình provisioner riêng dùng owner DSN local để tạo role/schema; không truyền DSN đó cho control API hoặc frontend.

Trên máy local mới, chuẩn bị `.env` backend và tạo `.env.platform-local` với ba biến `PLATFORM_JWT_SECRET` (khóa riêng ngẫu nhiên ít nhất 32 byte, có thể tạo bằng `openssl rand -hex 32`), `PLATFORM_ADMIN_ACCOUNT=saas.admin`, `BOOTSTRAP_OPERATOR_PASSWORD` (mật khẩu mạnh do bạn chọn). Đặt giá trị mật khẩu trong dấu nháy đơn để có thể nạp bằng shell. Sau đó chạy:

```bash
chmod 600 .env.platform-local
make infra-up
docker compose --env-file .env --env-file .env.platform-local --profile control build provisioner
docker compose --env-file .env --env-file .env.platform-local --profile control run --rm --no-deps provisioner /app/estude migrate-control
set -a
. ./.env.platform-local
set +a
# Chỉ tạo nếu tài khoản saas.admin chưa tồn tại.
docker compose --env-file .env --env-file .env.platform-local --profile control run --rm --no-deps -e BOOTSTRAP_OPERATOR_PASSWORD provisioner /app/estude operator-create --account saas.admin
unset BOOTSTRAP_OPERATOR_PASSWORD PLATFORM_JWT_SECRET PLATFORM_ADMIN_ACCOUNT
make start
```

Khi bổ sung migration vào một local đã có dữ liệu, chạy migration bằng provisioner và cập nhật tất cả image runtime vì kiểm tra schema so khớp toàn bộ manifest; không tạo lại tài khoản. Luồng refresh SaaS cần migration control `009_operator_refresh`. Phiên 15 phút tạo trước khi cập nhật vẫn giữ hạn cũ; đăng nhập lại một lần để nhận refresh cookie và phiên 7 ngày.

Source admin nằm ở [estude-saas-admin](../../../estude-saas-admin/README.md), có package/lockfile/build/config/Dockerfile riêng. Giao diện SaaS và API client đã được gỡ khỏi `estude-frontend`. Chạy độc lập:

```bash
cd ../estude-saas-admin
npm ci
npm run dev
```

Mở **http://platform.localhost:3005/platform**. Xem mật khẩu local trong `.env.platform-local` ở backend, biến `BOOTSTRAP_OPERATOR_PASSWORD`. Tài khoản admin của trường không đăng nhập được vào khu vực này.

Next của admin chuyển same-origin `/api/platform/v1` tới `CONTROL_API_URL` (server-only, mặc định `http://127.0.0.1:8092`), giữ Host/Origin/cookie và để Go quyết định mọi nghiệp vụ. Không cần chạy FE trường học. Khi mở portal trường từ trang chi tiết, liên kết dùng FE trường ở port 8091; không dùng port của admin.

Lần bật dịch vụ sau, giữ nguyên secret đã tạo:

```bash
docker compose --env-file .env --env-file .env.platform-local --profile app --profile control up -d
```

FE trường học và proxy local riêng vẫn dùng port 8091. Nginx edge tùy chọn trỏ UI quản trị tới Next admin ở port 3005. Production cần ingress/DNS/TLS cho admin, `PLATFORM_HOST` khớp backend, cookie Secure và owner DSN riêng cho provisioner; helper local không phải deployment production.

## Chức năng

- Đăng nhập/đăng xuất SaaS độc lập; hai cookie HttpOnly, host-only, SameSite Strict: access token 15 phút và refresh token có hạn tuyệt đối 7 ngày từ lúc đăng nhập. Khi API trả 401, frontend tự gọi `/refresh-token` rồi thử lại yêu cầu một lần; tải lại trang cũng khôi phục phiên theo luồng này qua `/me`. Refresh token xoay vòng mỗi lần dùng, DB chỉ lưu hash; tái sử dụng token cũ thu hồi cả phiên. Web Locks tuần tự hóa refresh/login/logout giữa các tab. Lỗi mạng/5xx khi refresh không tự xóa phiên. Đăng xuất thu hồi session và xóa cả hai cookie; không lưu JWT trong localStorage/sessionStorage. API vẫn giữ Bearer contract cho công cụ vận hành. Ghi cookie yêu cầu Origin hợp lệ, không chấp nhận origin của trường.
- Tổng số trường, đang hoạt động, tạm khóa và yêu cầu chờ tạo. Danh sách tìm kiếm, lọc trạng thái, phân trang 20 trường; tổng lấy từ PostgreSQL.
- Tạo trường với slug và tài khoản admin ban đầu. Control API chỉ ghi yêu cầu vào PostgreSQL; worker provisioner xử lý bằng row lock/SKIP LOCKED. Schema, migration, permission groups, admin, domain, subscription dùng thử và audit commit nguyên tử. API hash mật khẩu trước khi lưu yêu cầu; không ghi plaintext. Role control không được SELECT hash; hash được xóa khi tác vụ kết thúc. Pending bền vững qua crash và chỉ tiếp tục khi provisioner hoạt động.
- Theo dõi 100 yêu cầu tạo trường gần nhất, tự cập nhật khi còn pending. Lỗi rollback toàn bộ provisioning, ghi FAILED với mã lỗi tổng quát, cho gửi lại yêu cầu mới; không tự retry mật khẩu đã xóa.
- Xem địa chỉ bốn portal, branding/màu trường, gán gói/trạng thái đăng ký và mức sử dụng thực tế. Thao tác có expectedRevision; xung đột yêu cầu tải dữ liệu mới.
- Tạm khóa/mở lại tenant qua hàm lifecycle hẹp, sử dụng cùng advisory locks với tenant transaction. Không cấp control quyền UPDATE tenants tùy ý hoặc DDL. Thao tác kiểm tra expectedStatus, ghi audit và có hiệu lực ở tenant resolver.
- Tạo gói nội bộ có storage/AI/email limits và AI entitlement; gói đã tạo không sửa trực tiếp qua UI để tránh thay đổi đồng loạt quota của các trường. Chọn gói khác khi quản lý trường. Gia hạn chỉ mở khi kỳ cũ đã hết và tiếp tục áp dụng quy tắc quota/period có sẵn.
- 100 lịch sử thao tác gần nhất, không chứa credential hoặc nội dung học tập.

Không tự thu tiền, không mở CourseOffering/StudyCoach, không tự đăng ký học sinh. Quản trị tài khoản trường sau khi tạo tiếp tục dùng chức năng phân quyền của trường. Giao diện chi tiết trường đã có metadata/replay job LMS (G12). Mail delivery AMBIGUOUS vẫn cần quy trình CLI mail-resolve; replay không tự xác nhận mail đã gửi.

## API

Base: `/api/platform/v1`, chỉ đúng `PLATFORM_HOST`.

| Method | Route | Mục đích |
| --- | --- | --- |
| POST | /login, /logout | Tạo/thu hồi phiên quản trị |
| POST | /refresh-token | Xoay vòng refresh cookie, cấp access token mới; bắt buộc Origin cùng host |
| GET | /me | Khôi phục phiên |
| GET | /overview | Tổng hợp trạng thái |
| GET | /backups | Trạng thái sao lưu S3 Object Lock, chỉ xem (xem [BACKUP.md](../../deploy/ec2/BACKUP.md#5-tab-sao-lưu-trong-saas-admin)) |
| GET | /tenants?q=&status=&limit=20&offset=0 | Danh sách array, header X-Total-Count |
| POST | /tenants | 202 và yêu cầu tạo trường |
| GET | /provision-requests | Trạng thái 100 yêu cầu gần nhất |
| GET | /tenants/:id | Metadata/domain |
| PUT | /tenants/:id | Lưu nguyên tử profile/settings/subscription/status/renewal/quota cùng expectedRevision của từng phần |
| GET | /tenants/:id/admin-accounts | Tài khoản ADMIN chưa xóa của trường; không trả hash |
| POST | /tenants/:id/admin-accounts/:userId/password | Đổi mật khẩu admin trường, thu hồi mọi phiên cũ |
| PUT | /tenants/:id/status | status + expectedStatus |
| GET/POST | /plans | Gói, limits, features / tạo gói |
| GET/PUT | /tenants/:id/settings | Branding và revision |
| GET/PUT | /tenants/:id/subscription | Gói và revision |
| POST | /tenants/:id/subscription/renew | Gia hạn kỳ đã hết |
| GET | /tenants/:id/usage?current=true | Kỳ hiện tại và storage tích lũy |
| GET | /tenants/:id/quota | Phần bổ sung riêng, hạn mức hiệu lực và revision |
| GET | /audits?tenantId= | Lịch sử quản trị |
| GET | /tenants/:id/jobs?limit=20&offset=0 | Metadata job, không payload/PII |
| POST | /tenants/:id/jobs/:eventId/replay | expectedDeadLetterAt + reason 10–500 ký tự, chỉ DEAD chưa ack |

POST /tenants nhận `slug`, `name`, `adminAccount`, `adminPassword`. Slug 3–50 ký tự, không dùng reserved slug. Password theo policy hiện tại (8–128 byte, hoa/thường/số/đặc biệt, không khoảng trắng). Không nhận schema, DB role, tenant ID hay password hash do trình duyệt gửi.

Đặt lại mật khẩu quản trị trường tại cửa sổ quản lý trường, mục **Tài khoản quản trị trường**. Body gồm `newPassword` và `confirmNewPassword`, không cần mật khẩu cũ. Chỉ phiên SaaS operator đang hoạt động được phép đặt lại; API kiểm tra user thuộc đúng trường, có role ADMIN và chưa xóa. Tài khoản/trường đang khóa vẫn đặt lại được mật khẩu, trạng thái khóa được giữ nguyên. Admin trường tự đổi mật khẩu tại **Cài đặt → Bảo mật & phiên đăng nhập**, bắt buộc mật khẩu hiện tại qua `PATCH /api/v1/auth/admin/change-password`. OTP reset của ADMIN trường trả 403 và hướng dẫn liên hệ SaaS; giáo viên, học sinh, phụ huynh giữ luồng hiện tại.

Cần migration control `010_tenant_admin_password` trước khi chạy bản backend mới. Hàm SECURITY DEFINER chỉ cấp cho `estude_control`, không mở quyền đọc/ghi trực tiếp bảng users. Hash Argon2id được tạo trong backend; đổi mật khẩu, thu hồi access/refresh session, hủy OTP cũ và ghi audit (operator, trường, user) cùng một transaction. Không lưu mật khẩu hoặc hash vào audit.

## Hạn mức bổ sung cho từng trường

SaaS operator nhập phần **Bổ sung** trong mục **Mức sử dụng** cho AI tokens, email và dung lượng, rồi bấm **Lưu thay đổi**. Cột **Hạn mức sau lưu** hiển thị hạn mức của gói đang chọn cộng phần bổ sung. Dung lượng nhập theo MiB (1 MiB = 1.048.576 byte); API lưu byte nguyên. Các giá trị là tổng phần bổ sung của trường, không cộng lặp lại sau mỗi lần lưu. Nhập 0 để trở về hạn mức gói.

Phần bổ sung áp dụng riêng cho trường, được giữ khi đổi gói/gia hạn và không sửa gói chung. AI/email tiếp tục tính theo các bucket tháng hiện có; dung lượng tích lũy. Bổ sung không cấp quyền AI hay tài nguyên mà gói không có. Backend áp dụng hạn mức hiệu lực cho mọi reservation, đổi gói và billing; trang thanh toán trường cũng hiển thị tổng hạn mức hiệu lực.

`PUT /tenants/:id` nhận thêm `quota: {additional: {ai_tokens, email_messages, storage_bytes}, expectedRevision}`; phải đủ ba tài nguyên, mỗi giá trị nguyên trong khoảng 0–1.000.000.000.000. Khi cùng đổi subscription, kiểm tra trên gói và phần bổ sung sau lưu trong cùng transaction. Không được hạ hạn mức dưới tổng đã dùng + đang giữ (422); revision cũ trả 409. Trình duyệt giữ bản nháp để người dùng chỉnh lại hạn mức hoặc tải lại dữ liệu, không gửi lại một thay đổi đã lưu nếu chỉ lỗi refresh.

Cần migration control **017_tenant_quota_additions.sql**, sau đó cập nhật các backend/worker dùng manifest mới và `estude-saas-admin`. Migration khởi tạo phần bổ sung 0 cho trường cũ và mới. Chỉ hàm console xác thực phiên operator được ghi; role runtime không có quyền ghi trực tiếp bảng bổ sung. Mỗi thay đổi ghi lịch sử trước/sau theo revision và audit `QUOTA_UPDATE`; lỗi ở phần khác của popup rollback cả quota và lịch sử.

## Logo nhận diện trường

Trong chi tiết trường, mục **Nhận diện trường → Logo trường** cho chọn PNG/JPG/WebP tối đa 512 KB, xem trước và gỡ logo. Ảnh chỉ lưu cùng các thay đổi khác khi bấm **Lưu thay đổi**; hủy popup không ghi logo. Backend kiểm tra nội dung ảnh, giới hạn kích thước, chuẩn hóa thành PNG tối đa 512 px và lưu trong metadata control. Logo không dùng bucket tài liệu riêng tư.

`settings.logoDataUrl` tùy chọn: bỏ trường để giữ logo, chuỗi rỗng để gỡ, data URL để thay. GET settings trả ảnh xem trước cho SaaS operator. CAS và transaction của popup bao gồm cả logo. Tenant runtime chỉ có hàm đọc logo của chính tenant, không có quyền sửa metadata control.

API công khai `/api/v1/tenant` trả `branding.logoUrl` có revision; `/api/v1/tenant/logo` trả PNG theo Host đã xác định. Logo áp dụng trên đăng nhập, thanh điều hướng và favicon của cả bốn cổng trường. Chưa có logo, gỡ logo hoặc ảnh giao diện lỗi thì dùng nhận diện EStude dự phòng. SaaS Admin giữ nhận diện EStude của nền tảng.

Cần chạy migration control **011_tenant_logos.sql**, cập nhật backend/worker rồi hai frontend `estude-saas-admin` và `estude-saas-frontend`. Control migration cấp cổng đọc logo cho các tenant role hiện có; tenant mới được cấp qua provisioner.

## Kiểm chứng

```bash
bash scripts/test-console.sh
```

Chạy unit tests, typecheck, lint và build project `estude-saas-admin` độc lập ở `.next-console-test`, sau đó kiểm tra API SaaS Console bằng Go integration với race detector trên PostgreSQL/Redis/S3 fixture cô lập. Các script kiểm thử trình duyệt SaaS Admin đã được bỏ; bộ kiểm tra này không còn tự động thao tác giao diện trên Chrome. Không tạo trường thử trên database người dùng.

## G12 — Tác vụ LMS

Mục **Tác vụ LMS** đã được bỏ khỏi giao diện chi tiết trường; frontend không gọi API liệt kê hoặc chạy lại tác vụ LMS. Worker, scheduler và API vận hành backend vẫn giữ nguyên. Chỉ tác vụ DEAD chưa được xác nhận hoàn tất mới được replay qua API có xác thực, yêu cầu lý do và CAS; không cấp control quyền SELECT bảng người dùng hoặc DDL tenant. Hai tab **Tác vụ tạo trường** và **Lịch sử thao tác** đã được bỏ khỏi giao diện; frontend không tải hai danh sách này. Tạo trường vẫn chạy nền; danh sách trường tự cập nhật khi còn yêu cầu đang chờ. Backend vẫn ghi nhật ký quản trị và giữ các API vận hành. [Contract API G12](../g12/README.md#van-hanh).
