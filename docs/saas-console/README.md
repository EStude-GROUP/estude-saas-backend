# Giao diện quản trị SaaS

Phần quản trị SaaS được đưa lên trước theo yêu cầu, thuộc phạm vi G12.3. Các báo cáo/dashboard học tập, phụ huynh, realtime và toàn bộ G12 vẫn theo kế hoạch riêng; không đánh dấu cả G12 hoàn thành.

## Mở ở local

Backend PostgreSQL/Redis đã chạy và đã có migration G01–G03:

```bash
cd estude-backend-go
python3 scripts/setup-console-local.py
```

Helper chỉ dùng Compose local, giữ nguyên volume và tài khoản của trường. Nó tạo `.env.platform-local` mode 0600 với khóa JWT độc lập và tài khoản `saas.admin`; không ghi đè `.env` hoặc reset tài khoản đã có. File credential được ignore và loại khỏi Docker build. Control API dùng role `estude_control`, port 8092. Tiến trình provisioner riêng dùng owner DSN local để tạo role/schema; không truyền DSN đó cho control API hoặc frontend. Helper migrate-control và cập nhật tất cả image runtime vì kiểm tra schema so khớp toàn bộ manifest migration.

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

- Đăng nhập/đăng xuất SaaS độc lập; cookie HttpOnly, host-only, SameSite Strict, hết hạn 15 phút. Tải lại trang khôi phục qua `/me`; không lưu JWT trong localStorage/sessionStorage. API vẫn giữ Bearer contract cho công cụ vận hành. Ghi cookie yêu cầu Origin hợp lệ, không chấp nhận origin của trường.
- Tổng số trường, đang hoạt động, tạm khóa và yêu cầu chờ tạo. Danh sách tìm kiếm, lọc trạng thái, phân trang 20 trường; tổng lấy từ PostgreSQL.
- Tạo trường với slug và tài khoản admin ban đầu. Control API chỉ ghi yêu cầu vào PostgreSQL; worker provisioner xử lý bằng row lock/SKIP LOCKED. Schema, migration, permission groups, admin, domain, subscription dùng thử và audit commit nguyên tử. API hash mật khẩu trước khi lưu yêu cầu; không ghi plaintext. Role control không được SELECT hash; hash được xóa khi tác vụ kết thúc. Pending bền vững qua crash và chỉ tiếp tục khi provisioner hoạt động.
- Theo dõi 100 yêu cầu tạo trường gần nhất, tự cập nhật khi còn pending. Lỗi rollback toàn bộ provisioning, ghi FAILED với mã lỗi tổng quát, cho gửi lại yêu cầu mới; không tự retry mật khẩu đã xóa.
- Xem địa chỉ bốn portal, branding/màu trường, gán gói/trạng thái đăng ký và mức sử dụng thực tế. Thao tác có expectedRevision; xung đột yêu cầu tải dữ liệu mới.
- Tạm khóa/mở lại tenant qua hàm lifecycle hẹp, sử dụng cùng advisory locks với tenant transaction. Không cấp control quyền UPDATE tenants tùy ý hoặc DDL. Thao tác kiểm tra expectedStatus, ghi audit và có hiệu lực ở tenant resolver.
- Tạo gói nội bộ có storage/AI/email limits và AI entitlement; gói đã tạo không sửa trực tiếp qua UI để tránh thay đổi đồng loạt quota của các trường. Chọn gói khác khi quản lý trường. Gia hạn chỉ mở khi kỳ cũ đã hết và tiếp tục áp dụng quy tắc quota/period có sẵn.
- 100 lịch sử thao tác gần nhất, không chứa credential hoặc nội dung học tập.

Không tự thu tiền, không mở CourseOffering/StudyCoach, không tự đăng ký học sinh. Quản trị tài khoản trường sau khi tạo tiếp tục dùng chức năng phân quyền của trường. Tác vụ ở giao diện hiện là provisioning; replay các job LMS và mail vẫn dùng CLI vận hành hiện có.

## API

Base: `/api/platform/v1`, chỉ đúng `PLATFORM_HOST`.

| Method | Route | Mục đích |
| --- | --- | --- |
| POST | /login, /logout | Phiên quản trị |
| GET | /me | Khôi phục phiên |
| GET | /overview | Tổng hợp trạng thái |
| GET | /tenants?q=&status=&limit=20&offset=0 | Danh sách array, header X-Total-Count |
| POST | /tenants | 202 và yêu cầu tạo trường |
| GET | /provision-requests | Trạng thái 100 yêu cầu gần nhất |
| GET | /tenants/:id | Metadata/domain |
| PUT | /tenants/:id/status | status + expectedStatus |
| GET/POST | /plans | Gói, limits, features / tạo gói |
| GET/PUT | /tenants/:id/settings | Branding và revision |
| GET/PUT | /tenants/:id/subscription | Gói và revision |
| POST | /tenants/:id/subscription/renew | Gia hạn kỳ đã hết |
| GET | /tenants/:id/usage?current=true | Kỳ hiện tại và storage tích lũy |
| GET | /audits?tenantId= | Lịch sử quản trị |

POST /tenants nhận `slug`, `name`, `adminAccount`, `adminPassword`. Slug 3–50 ký tự, không dùng reserved slug. Password theo policy hiện tại (8–128 byte, hoa/thường/số/đặc biệt, không khoảng trắng). Không nhận schema, DB role, tenant ID hay password hash do trình duyệt gửi.

## Kiểm chứng

```bash
bash scripts/test-console.sh
```

Build project `estude-saas-admin` độc lập ở `.next-console-test`, chạy PostgreSQL/Redis/S3 fixture cô lập, Go integration với race detector và Chrome thật. Browser gọi chính transport Next admin, không có test proxy qua FE trường học. Không tạo trường thử trên database người dùng.

Kết quả ngày 15/10/2026: **PASS** — production build admin độc lập; 57 integration subtests (7 console, gồm Chrome); 7 kiểm thử transport/link của admin; 257 frontend unit tests và build FE trường học; lint/typecheck admin; Docker standalone build và smoke qua Go control. Container đã kiểm root/login redirect, trang quản trị 200, Go auth 401 khi chưa có phiên, từ chối host tenant 404, không có API của trường. Login/me/logout với tài khoản SaaS local cũng đã kiểm qua container mà không dùng FE trường học.

[Manifest và giới hạn nghiệm thu](evidence/results.json), [log build/integration](evidence/acceptance.txt), [ảnh desktop](evidence/desktop.png), [ảnh mobile](evidence/mobile.png). Backend API 8090 và control 8092 tiếp tục chạy; khởi động UI riêng bằng `npm run dev` trong `estude-saas-admin`.
