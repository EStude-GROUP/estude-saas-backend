# Phân quyền động EStude

## Phạm vi rà soát

Đã đối chiếu toàn bộ controller nghiệp vụ NestJS (users, academic-data, assessment,
dashboard), service kiểm tra dữ liệu, các route Next.js và bốn shell web. Kiểm thử
`permissions.spec.ts` duyệt mọi controller nghiệp vụ và báo lỗi nếu có HTTP handler
chưa được khai báo trong ma trận. Auth tự phục vụ và health public được tách riêng.

Các module có API thật: tài khoản/import/export, quan hệ phụ huynh–học sinh,
năm học/học kỳ/thành phần điểm, môn học/chủ đề, lớp học, phân công bộ môn,
lớp được phân công, tài liệu/S3, ngân hàng câu hỏi, AI, bài kiểm tra/xuất bản,
bài làm/nộp bài, ôn tập, hồ sơ học tập, dashboard, mật khẩu mặc định và cấu hình AI.

Những phần cũ cần phân biệt với tính năng đã lưu thực tế:

- Một số mục cấu hình điểm danh/thông báo/cảnh báo trên web chỉ có state và toast,
  chưa có API lưu. Quyền `system_settings` chỉ kiểm soát giao diện hiện có.
- Luồng quên mật khẩu web hiện mô phỏng việc gửi mã; không phải API xác thực thật.
- `estude-mo` hiện là scaffold mobile, còn gọi `/auth/login` và `/auth/logout`
  trong khi backend dùng endpoint theo portal. Mobile chưa có các màn hình quản trị
  để gắn ma trận. Không thay đổi luồng mobile trong đợt triển khai web này; mọi API
  nghiệp vụ của backend đều chịu cùng kiểm tra quyền, bất kể client.

## Mô hình

`User.role` là **loại tài khoản** để xác định portal đăng nhập, đối tượng có thể được
phân công và hồ sơ nghiệp vụ. Nó không còn là điều kiện cấp quyền tại controller.
`RolesGuard` và các decorator `@Roles` đã được thay bằng `PermissionsGuard`.

Danh mục chức năng/thao tác nằm trong `permission-catalog.ts`. Các nhóm quyền,
quyền được chọn, gán nhóm cho tài khoản và 100 bản ghi lịch sử gần nhất được lưu
trong collection MongoDB `permission_configuration`. Một document với `_id` cố
định và `revision` cho phép cập nhật nguyên tử toàn bộ chính sách, tránh mất thay
đổi khi nhiều quản trị viên cùng thao tác. Không cần thay schema User hay cấp lại JWT.

- Khi chưa có cấu hình: dùng bốn nhóm mặc định tương thích nghiệp vụ hiện tại.
- Tài khoản chưa gán riêng: nhận nhóm mặc định theo loại tài khoản.
- Gán riêng: các nhóm đã chọn **thay thế** nhóm mặc định; quyền là hợp các nhóm.
- Gán `[]`: không còn quyền chức năng; vẫn dùng được hồ sơ, mật khẩu và đăng xuất.
- Gán `null`: trở về nhóm mặc định.
- Nhóm mặc định có thể sửa; không xóa để tránh mất điểm gán mặc định.
- Nhóm tùy chỉnh không được xóa nếu đang có tài khoản sử dụng.
- Quyền thêm/sửa/xóa tự bao gồm quyền truy cập của module tương ứng. Bỏ truy cập
  trên ma trận sẽ bỏ các thao tác còn lại của module đó.

`authorization.manage` là quyền nhạy cảm để sửa/gán nhóm và đổi loại tài khoản.
Không được tự gỡ quyền quản lý quyền của phiên đang thay đổi cấu hình. Việc sửa,
khóa tài khoản có quyền này cũng đòi hỏi cùng quyền. Tạo/import tài khoản có nhóm
mặc định chứa quyền quản lý quyền cũng cần `authorization.manage`.

## Quyền chức năng và phạm vi dữ liệu

| Chức năng | Giới hạn dữ liệu sau khi được cấp quyền |
|---|---|
| `reference.read` | Danh mục dùng cho ô chọn; không cho xem danh sách học sinh của mọi lớp |
| Quản lý lớp/học vụ/tài khoản | Quyền quản trị module; dữ liệu toàn hệ thống của module đó |
| `teaching.*` | Lớp/môn được phân công cho đúng tài khoản |
| `materials.*`, `questions.*`, `exams.*` | Tài liệu/câu hỏi/bài thi thuộc chủ sở hữu; giữ kiểm tra lớp/môn |
| `exams.submissions` | Chỉ bài nộp của bài thi thuộc tài khoản; không bỏ kiểm tra ownership |
| `learning.*` | Lớp đang theo học, bài thi đã xuất bản và bài làm của chính tài khoản |
| `study.*` | Bài làm và bộ ôn tập của chính tài khoản |
| `children.read` | Học sinh có liên kết với phụ huynh hiện tại |
| `student_reports.read` | Học sinh được phân công; chỉ mở toàn hệ thống khi thêm `view_all` |
| `dashboard.read` | Tổng quan cá nhân; thêm `dashboard.view_all` mới có số liệu toàn hệ thống |

Cấp quyền giảng dạy cho tài khoản chưa được phân công không tự tạo phân công.
Các form cần danh mục dùng `reference.read`; quản lý lớp cần thêm `academic.read`
để thao tác năm học, hoặc `reference.read` để chỉ lấy danh mục. Chức năng liên kết
phụ huynh nằm trong popup quản lý tài khoản, cần quyền truy cập/sửa tài khoản và
quyền liên kết phù hợp. Không suy diễn quyền cấp dữ liệu từ HTTP verb.

## API

- `GET /permissions/me`: quyền hiệu lực của phiên đăng nhập, đọc lại từ MongoDB.
- `GET /permissions/catalog`: module/thao tác để dựng ma trận.
- `GET /permissions/policy`: nhóm, gán nhóm, revision, lịch sử.
- `GET /permissions/users?search=...`: tối đa 50 tài khoản, chỉ thông tin cần gán nhóm.
- `POST /permissions/groups`: tạo/sửa nhóm (`id` khi sửa), `name`, `category`, `permissions`, `revision`.
- `DELETE /permissions/groups/:id`: body `{revision}`.
- `PATCH /permissions/users/:id`: body `{groupIds: string[] | null, revision}`.

Backend trả 403 khi thiếu quyền, kể cả khi gọi API trực tiếp. Endpoint nghiệp vụ
mới không khai báo bị từ chối mặc định. Thay đổi quyền có hiệu lực từ request tiếp
theo. Web tải lại quyền khi focus, sau khi lưu và mỗi 30 giây; web chỉ là lớp UX.
HTTP 409 khi revision cũ: tải lại cấu hình, kiểm tra rồi lưu lại.

## Sử dụng và triển khai

1. Chạy `npm run prisma:generate`, build và khởi động lại backend.
2. Mở **Cấu hình hệ thống → Phân quyền động** (`/admin/settings/permissions`).
3. Nhân bản nhóm gần với nhu cầu, đặt tên/phân loại, chọn module/thao tác, lưu.
4. Tab **Gán cho tài khoản**: tìm tài khoản, chọn nhóm và lưu.
5. Tài khoản được ủy quyền mở chức năng từ menu hoặc nút lưới **Chức năng được cấp quyền**.

Chưa cần ghi cấu hình khởi tạo vào database bằng seed: lần lưu đầu tạo document.
Model MongoDB chỉ có `_id`, không thêm index phụ; không chạy migration/index push
trên dữ liệu hiện hữu trong thay đổi này. Không đổi mật khẩu hay tài khoản thực.

Đăng nhập vẫn đúng portal loại tài khoản; sau đăng nhập có thể mở module đã được
cấp quyền trên cùng host. Đây là ủy quyền chức năng, không đổi danh tính tài khoản.

## Kiểm chứng

Chạy `npm test -- --runInBand`, `npm run build`, `npm run lint` ở backend;
`npm run build` và `npm run lint` ở frontend. Các test bổ sung kiểm tra phủ endpoint,
gán rỗng/thay thế/hợp nhóm, thu hồi quyền trong phiên, sửa đồng thời, chống tự mất
quyền quản trị, từ chối quyền không tồn tại và ngăn đọc bài nộp của người khác.
