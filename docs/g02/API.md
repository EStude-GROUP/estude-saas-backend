# Contract G02

Giữ 35 method/path trong ledger G02, prefix `/api/v1`, envelope và tên field đã chốt G00. ID đích là UUID, không kiểm ObjectId 24 ký tự. Các response thành công dùng `data`; lỗi có `success=false`, `statusCode`, `message`, `errors`, `path`, `requestId`, `code`, `timestamp`. XLSX và avatar trả binary. POST group/account/import/avatar trả 201; login/refresh/reset/first-login/logout trả 200 như HTTP contract nguồn.

## Auth và session

- `POST /auth/:portal/login`, `/refresh-token`, `/logout`, `/logout-all`; `GET /auth/me`, `/auth/sessions`; `DELETE /auth/:portal/sessions/:sessionId`.
- `POST /auth/:portal/password-reset/request` nhận `{accountName}`, trả `{challengeId,expiresIn:600,retryAfter:60}` cả với tài khoản không đủ điều kiện. Không gửi mail cho tài khoản không tồn tại, sai portal, bị khóa hoặc không có email. Cả nhánh thật và giả đi qua cùng kiểm quota; nhánh giả release reservation ngay.
- `POST /auth/:portal/password-reset/confirm` nhận `{challengeId,code,newPassword,confirmNewPassword}`. TTL 10 phút, resend tối thiểu 60 giây, tối đa 5 send/15 phút/scope và 5 lần thử/challenge. Các request concurrent serialize; nhập sai commit counter. Đổi email/mật khẩu giữa request và confirm làm challenge cũ không còn hợp lệ. Reset không tự kích hoạt PENDING và không bỏ qua first-login của học sinh.
- Đăng nhập lần đầu không bắt buộc email/OTP. Mặc định giáo viên, học sinh và phụ huynh sử dụng ngay tài khoản được cấp. Nhà trường có thể bật yêu cầu đổi mật khẩu lần đầu riêng cho giáo viên/học sinh. Phụ huynh luôn được miễn bước bắt buộc này, kể cả khi còn cờ thiết lập cũ.
- `POST /auth/:portal/first-login/complete` nhận `{newPassword,confirmNewPassword}` từ phiên giáo viên/học sinh ACTIVE đang cần đổi mật khẩu. Kiểm tra mật khẩu mới hợp lệ và khác mật khẩu hiện tại, đánh dấu hoàn tất và thu hồi mọi phiên trong cùng transaction; không cần SMTP, không ghi hay xác thực email. Đăng nhập lại sau khi hoàn tất.
- `first-login/request-otp` và payload `/complete` có challenge vẫn hỗ trợ ứng dụng cũ trong giai đoạn triển khai; không được dùng để ép phụ huynh thiết lập tài khoản.
- Trước setup chỉ dùng me, sessions, logout/logout-all, revoke session và hai endpoint setup. Các business/self-profile/storage/permission API đều bị chặn 403. `POST /auth/student/register` tiếp tục trả 403 và không ghi tài khoản.
- `PATCH /auth/:portal/change-password` nhận `{currentPassword,newPassword,confirmNewPassword}`, xác minh mật khẩu hiện tại, cấm dùng lại, thu hồi tất cả phiên. Mật khẩu 8–128 bytes, có chữ hoa/thường/số/ký tự đặc biệt và không khoảng trắng; chỉ lưu Argon2id. Session/role/status được kiểm DB ở mỗi request.
- Refresh cookie host-only, HttpOnly, SameSite=Strict, Secure ở production, gắn portal và tenant. Rotation lưu hash token retired; reuse thật thu hồi session. Frontend Go yêu cầu Web Locks (HTTPS hoặc localhost); mỗi fetch refresh nằm bên trong khóa dùng chung giữa tab. BroadcastChannel chỉ gửi tín hiệu logout, không gửi token. Không coi hai request dùng lại cùng một cookie cũ là hợp lệ.

## Profile và avatar

`PATCH /auth/profile` chỉ nhận email/phoneNumber; omitted giữ nguyên, null/blank xóa. Email được chuẩn hóa, thay email làm mất trạng thái verified. `POST /auth/profile/avatar` nhận multipart `file` tối đa 2 MiB, PNG/JPEG/WebP; kiểm cả bytes, decode config và giới hạn kích thước ảnh. `DELETE /auth/profile/avatar` xóa liên kết. Public `GET /auth/avatars/:userId` chỉ trả ảnh avatar đã được facade identity gắn với user ở tenant của Host; không dùng nó đọc private object tùy ý. Giữ public avatar theo nguồn để `<img>` hoạt động, không công khai bucket hoặc các file khác.

Ảnh dùng staged upload → SHA256/size/MIME validation → immutable sealed object của G01. Thay/xóa ảnh retire object trong transaction; janitor xóa bytes trước khi reclaim storage quota, có retry/idempotency. Upload chết giữa chừng không gắn user được thu gom. URL same-origin `/api/v1/auth/avatars/<uuid>?v=<object-uuid>`; bỏ cache immutable một năm của nguồn, giữ `no-store` để xóa/thay ảnh có hiệu lực.

## Accounts và XLSX

`GET/PATCH /users/default-password-settings` dùng `password_settings.read/update`. PATCH nhận ba chuỗi mật khẩu `teacherDefaultPassword`, `studentDefaultPassword`, `parentDefaultPassword` và hai boolean `teacherRequirePasswordChange`, `studentRequirePasswordChange` (mặc định false). GET trả trạng thái đã cấu hình, hai boolean và `updatedAt`, không trả mật khẩu/hash. Có thể lưu riêng lựa chọn đổi mật khẩu mà không nhập mật khẩu mặc định mới. Thay mật khẩu mặc định không sửa mật khẩu tài khoản đã có; thay yêu cầu lần đầu áp dụng ngay cho tài khoản cùng vai trò chưa hoàn tất đổi mật khẩu. HTTP, import và CLI cùng tuân thủ cấu hình. Mật khẩu được cấp được phép đơn giản; mật khẩu người dùng tự đổi vẫn theo quy tắc độ mạnh hiện tại.

`POST /users` nhận `fullName,accountName,role,status?`, role TEACHER/STUDENT/PARENT, lấy hash từ cấu hình đã đặt; chưa cấu hình trả 400. Không nhận password/hash từ client. `GET /users` trả `{items,meta:{page,limit,total,totalPages}}`, mặc định 1/20, limit tối đa 100; filter search, role, excludeRole, status, createdFrom/createdTo. Search literal đã escape wildcard SQL, hỗ trợ tên tiếng Việt không dấu qua keyword được cập nhật khi đổi tên/account. Actor fullName/avatar được hydrate cho hồ sơ/danh sách. `GET /users/:id`, `PATCH /users/:id` giữ các field hồ sơ nguồn; `PATCH /users/:id/status` và `/role` thu hồi mọi phiên ngay trong transaction. Không có DELETE user trong 35 endpoint G02.

Account editor thiếu `authorization.manage` không được sửa/khóa manager hoặc tạo loại tài khoản mà default group có quyền quản lý. Actor không tự khóa/vô hiệu hóa hoặc tự làm mất quyền quản trị. Role change không dựa vào tên ADMIN để bypass RBAC. Audit account/policy là append-only với runtime DB role.

`PATCH /users/:id` nhận thêm `provinceCity` (chuỗi tối đa 500 ký tự sau khi trim, hoặc null), cùng giới hạn với import XLSX. Bỏ qua field giữ nguyên giá trị; null/chuỗi trống xóa tỉnh/thành phố. Trường này dùng quyền `accounts.update`, không mở thêm quyền sửa địa chỉ qua `PATCH /auth/profile`. Response hồ sơ/danh sách tiếp tục trả `provinceCity`; không cần migration.

`GET /users/import-template?role=` trả header TEACHER_CODE/TEACHER_NAME, STUDENT_CODE/STUDENT_NAME hoặc PARENT_CODE/PARENT_NAME cùng field hồ sơ tương ứng. Giữ alias header tiếng Việt/Anh. `POST /users/import` nhận multipart file+role, tối đa 10 MiB và 10.000 dòng dữ liệu, ZIP giải nén tối đa 64 MiB; không nhận công thức. Mọi dòng được kiểm trước khi ghi account, audit và outbox trong cùng transaction. Nếu có lỗi: `{totalRows,createdCount:0,failedCount:totalRows,errors:[{row,accountName?,message}]}`; UI Go yêu cầu sửa lỗi và nạp lại toàn tệp. Đây là thay đổi từ import từng dòng ở source để đáp ứng gate không ghi nửa chừng.

`GET /users/export` dùng cùng filter nhưng xuất toàn bộ kết quả, không giới hạn theo page; giới hạn an toàn 100.000 bản ghi/request. Trả 20 cột tiếng Việt gồm hồ sơ, loại/trạng thái và actor audit; không xuất hash/password. Ghi cell dạng string, không để giá trị bắt đầu bằng `=` thành công thức.

## Quyền động

`GET /permissions/me` trả permissions/groupIds/revision, không cần business grant; `/catalog` và `/policy` cần `authorization.read`, `/users?search=` cần `authorization.manage`. Policy trả groups/assignments/history; lịch sử gần nhất 100 lần thay đổi, audit đầy đủ nằm trong bảng append-only. Catalog giữ feature/action nguồn.

`POST /permissions/groups` nhận revision bắt buộc, id? UUID, name, category, permissions (unique, tối đa 200). Group tối đa 200, tên unique không phân biệt hoa thường; quyền phải có trong catalog, write thêm read khi feature có read. `DELETE /permissions/groups/:id` nhận `{revision}`; cấm xóa nhóm mặc định/đang được gán. `PATCH /permissions/users/:id` nhận `{revision,groupIds?}`: null/omitted phục hồi mặc định, [] gán không quyền, các nhóm còn lại hợp quyền duy nhất. Không tự cấp lại quyền mặc định trên GET.

Mỗi mutation dùng revision CAS, stale trả 409; kiểm lại phiên và quyền actor dưới tenant lock, bảo vệ actor không mất `authorization.manage`. Policy, audit, revision và notification tới tài khoản ACTIVE bị ảnh hưởng cùng commit; `automaticNotification.delivered=true` nghĩa đã ghi notification trong DB, chưa có realtime G09. Không gán quyền quản lý chỉ vì role ADMIN.

## Native student SaaS authentication

- `GET /api/v1/public/schools` runs on the ordinary school API host before tenant resolution and needs no auth. It accepts `q` (up to 100 characters, Vietnamese accent-insensitive name/slug search), `limit` (1–50, default 20), `offset` (0–100000) and `baseDomain` (default configured base domain). It returns `{items:[{id,slug,name,portalUrl,logoUrl}],hasMore,nextOffset}` inside the usual envelope. Only ACTIVE tenants with a registered current `student-<slug>.<baseDomain>` portal are listed. No control-plane settings or account data are exposed. Rate limit: 60 requests/minute/IP; no new DB migration. Clients must verify `/tenant` matches the chosen ID before login; listing alone does not guarantee DNS/HTTPS readiness.
- `POST /auth/student/mobile/login` accepts the same `{accountName,password}` as student web login.
- `POST /auth/student/mobile/refresh-token` accepts `{refreshToken}`.
- Both return `{accessToken,refreshToken,refreshExpiresAt,user}` in the existing success envelope, set `Cache-Control: no-store`, and do not issue cookies. These routes only support STUDENT; tenant/portal resolve before authentication exactly as other school routes.
- Native clients keep rotating refresh credentials in device secure storage scoped to the verified tenant. The same identity service enforces absolute session expiry, replay revocation, account status and tenant isolation. Existing web endpoints continue using HttpOnly cookies and never return refresh credentials in JSON.
- Logout, session/device revocation and first-login completion retain existing endpoints. Mandatory setup can submit `{newPassword,confirmNewPassword}` without an OTP or email. No new DB migration is needed for native transport.

### Địa chỉ hai cấp

`PATCH /users/:id` nhận thêm `wardCommune` (tên phường/xã/đặc khu) và `specificAddress` (số nhà, đường, thôn/ấp), cùng `provinceCity`. Cả ba là chuỗi tùy chọn tối đa 500 ký tự Unicode, trim trước khi lưu; omitted giữ nguyên, null/blank xóa, kiểu khác hoặc quá dài trả 400 nguyên tử. Quyền `accounts.update` và audit như các field hồ sơ khác; self-profile vẫn chỉ email/phoneNumber. API giữ khả năng lưu tên địa chỉ cũ, không tự suy đoán ánh xạ địa giới hay thay đổi địa chỉ đã lưu.

Migration tenant `031_user_ward_commune` chỉ thêm cột nullable `ward_commune`; không sửa province_city/specific_address cũ. Response user trả thêm `wardCommune`. Admin dùng danh mục hai cấp đóng gói theo phiên bản; mobile đọc thêm field để hiển thị địa chỉ đầy đủ. Import/export XLSX hiện hữu vẫn giữ các cột nguồn provinceCity/specificAddress.
