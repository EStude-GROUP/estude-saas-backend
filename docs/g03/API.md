> Contract CourseOffering hiện hành từ 20/10/2026: [Lớp môn học](../course-workspaces.md). Các mô tả readiness=false bên dưới là contract G03 ban đầu, đã được thay thế.

# Contract G03

Giữ `/api/v1`, envelope G02, UUID và host tenant từ registry. Permission nhiều khóa là **ANY** theo source; không có role ADMIN bypass permission. Service kiểm lại account/session/quyền trong cùng transaction với mutation. Module không nhận schema hoặc tenant ID từ body.

| Nhóm | API legacy | Quyền và giới hạn |
|---|---:|---|
| Năm học/học kỳ | 8 | Đọc `academic.read` hoặc `reference.read`; ghi `academic.create/update/delete`. Một năm ACTIVE; một kỳ ACTIVE/năm; đúng hai thứ tự học kỳ và không chồng lấn |
| Môn và XLSX | 6 | Đọc `subjects.read/reference.read/study.create`; ghi `subjects.create/update/delete/import`. File 10 MiB, ZIP 64 MiB, XML 16 MiB, 1.000 dòng dữ liệu, 2.000 dòng vật lý, 100 cột; không nhận công thức |
| Thành phần điểm | 5 | Đọc `academic.read/reference.read`, ghi theo `academic.*`; validate dùng update. Đủ TX/GK/CK; hệ số tổng 6, không phải phần trăm |
| Lớp, roster, giáo viên chủ nhiệm, ghi danh | 10 | `classes.*`; phân công thành viên thêm điều kiện role ADMIN như nguồn. Một lớp hiện hành/học sinh/năm; một giáo viên chủ nhiệm hiện hành/lớp |
| Phân công môn | 4 | `assignments.read/create/update/delete`; một giáo viên hiện hành/lớp/môn; thay người đóng interval cũ và tạo ID mới |
| Phạm vi giáo viên | 4 | `teaching.read` và role TEACHER; union chủ nhiệm + phân công môn. Không có phạm vi trả 404, không trả roster tùy ý |
| Liên kết phụ huynh | 11 | `children.read`, `parent_links.*`, settings `system_settings.*`. Chỉ ACTIVE được dùng làm phạm vi phụ huynh |
| CourseOffering | 15 | `course_offerings.*`, kiểm role/scope khi đọc; ghi cần ADMIN và luôn 409 trong G03 |

63 method/path cụ thể giữ trong [ledger](../MIGRATION_SCOPE.json); route Go ở [academic.go](../../internal/transport/httpapi/academic.go). Gin dùng tên wildcard `/users/:id/children/:studentId`; URL tương đương `:parentId` của NestJS, inventory chuẩn hóa tên parameter khi đối chiếu.

Ngày `YYYY-MM-DD` là ngày tại UTC+07. End date dạng ngày được đổi thành đầu ngày kế tiếp; timestamp có offset được giữ là instant, không cộng ngày. Trả `dateBoundaryMode=EXCLUSIVE`. ACTIVE không tự bật theo đồng hồ. Năm COMPLETED và kỳ LOCKED chỉ đọc. Kỳ đi UPCOMING → ACTIVE → COMPLETED → LOCKED; không reopen. Hoàn tất năm yêu cầu hai kỳ LOCKED. Year/term CRUD, audit và outbox cùng commit/rollback.

Danh mục và lớp soft-delete, không cascade xóa lịch sử. Mã môn unique không phân biệt hoa thường; mã lớp unique theo năm. Chặn xóa năm còn lớp, xóa kỳ có Course, xóa/ngừng lớp đã có Course. Danh mục môn không được xóa; quy tắc bật/tắt ở phần dưới. Ràng buộc sổ điểm/nội dung được owner bổ sung khi port các module đó.

Tệp môn phải có đuôi `.xlsx` và nội dung workbook hợp lệ như source. XLSX môn giữ kết quả `{totalRows,createdCount,failedCount,errors}` và lỗi theo dòng của source. Dòng không hợp lệ/trùng bị bỏ qua, các dòng hợp lệ và audit/outbox commit chung một transaction; lỗi hạ tầng rollback toàn bộ lô hợp lệ. Đây khác import tài khoản G02 vốn yêu cầu toàn tệp hợp lệ. Template ghi string, không diễn giải dữ liệu thành công thức.

Roster trả `{classId,teachers,students}` với user summary và `assignmentId/assignedAt` hoặc `enrollmentId/joinedAt`. Available students phân trang offset/limit, mặc định 20, tối đa 100, loại học sinh đã có lớp trong cùng năm. Danh sách classes/subjects nhận search bỏ dấu và limit 1–100 khi có; mặc định giữ array như UI nguồn. Teacher students chỉ gồm lớp hiện hành trong scope của chính giáo viên.

Parent settings mặc định `requireApproval=false` như source; bật duyệt chỉ ảnh hưởng lệnh tạo/tái kích hoạt sau đó. Tạo trùng ACTIVE/PENDING idempotent; REJECTED/REVOKED tái kích hoạt quay về trạng thái theo settings hiện hành. Approve/reject chỉ từ PENDING; revoke từ ACTIVE/PENDING. Metadata không tự kích hoạt. Mỗi thay đổi có revision và audit lưu trạng thái/quan hệ/ghi chú tại thời điểm đó. Student DTO trong children và link list loại contact, CCCD, ngày sinh và actor metadata theo source. Teacher student list giữ email theo contract riêng của endpoint nguồn.

Danh sách liên kết xếp các bản ghi REVOKED sau tất cả trạng thái khác trước khi phân trang; trong mỗi nhóm giữ thứ tự `created_at DESC, id`. Frontend mặc định lọc ACTIVE; người quản trị chọn REVOKED hoặc tất cả trạng thái để xem liên kết đã hủy. Form tạo kiểm tra trước các liên kết của đúng cặp phụ huynh–học sinh, khóa lựa chọn ACTIVE/PENDING và thông báo khi tái sử dụng liên kết cũ. Kiểm tra trùng tại lệnh POST vẫn là nguồn quyết định khi có thao tác đồng thời.

Course read có dữ liệu thực khi operator chuẩn bị fixture: admin đọc tất cả, teacher chỉ Course được phân công, student chỉ Course OPEN có enrollment ACTIVE. History chỉ student; không lặp Course đang OPEN và đang học. Members chỉ admin/teacher được phân công. `readyForOpen`, `dbPrepared`, `cutoverReady` luôn false. Không có API bypass để ghi Course.

`GET /terms/:id/closure-checklist` là foundation cho G08, chưa nghiệm thu settlement liên module. G03 kiểm academic dependencies và validator được đăng ký trong cùng transaction; G08/G09 phải bổ sung kiểm tra nguồn trước khi cho các module mới ghi.

## Lưu giữ nhật ký thao tác

Migration tenant `036_activity_log_retention.sql` tách bản ghi hiển thị của
`GET /activity-log` vào `activity_log_entries`, khởi tạo từ nhật ký hiện có.
Trigger ghi thêm bản ghi trong cùng transaction với thao tác nghiệp vụ. Các
bảng audit nguồn vẫn giữ lịch sử dùng cho điểm số, vòng đời môn học và phân quyền.
`actor_id` có thể trống đối với thao tác của hệ thống hoặc quản trị SaaS, giống
audit nguồn; cả dữ liệu khởi tạo và trigger đều giữ nguyên giá trị này.

Worker maintenance kiểm tra lịch dọn riêng của từng trường mỗi 5 phút. Lần đầu
đến hạn sau 30 ngày kể từ migration; khi đến hạn, chỉ xóa bản ghi có thời gian
nhỏ hơn mốc hiện tại trừ 30 ngày. Bản ghi đúng mốc 30 ngày vẫn được giữ.
Mỗi transaction xóa tối đa 1.000 bản ghi; đợt lớn tiếp tục qua các lượt maintenance
cho đến khi hoàn tất. Lịch tiếp theo là 30 ngày sau lúc hoàn tất, được lưu trong
database và khóa theo trường để nhiều worker hoặc restart không làm chạy trùng.
Không xóa dữ liệu học tập hay audit nghiệp vụ nguồn.

## Vòng đời danh mục môn học

Không cho xóa môn học, kể cả môn chưa được sử dụng. `DELETE /subjects/:id` giữ route tương thích nhưng trả 409 sau kiểm tra quyền/ID; không soft-delete môn hoặc thành phần điểm. Bật/tắt dùng `PATCH /subjects/:id` với `isActive` và quyền `subjects.update`. Chỉ tắt khi tất cả học kỳ liên quan qua course_offerings đều COMPLETED hoặc LOCKED. Chỉ đóng lớp môn học trong một học kỳ ACTIVE chưa đủ; một học kỳ UPCOMING khác cũng chặn tắt. Phân công legacy chưa có Course dùng lịch học của lớp làm điều kiện dự phòng. Môn chưa liên quan học kỳ nào có thể tắt/bật. Trạng thái học kỳ là nguồn quyết định, không tự suy đoán từ ngày kết thúc.

`GET /subjects?includeInactive=true` giữ môn không hoạt động trong danh mục, loại bản ghi đã xóa từ trước; trả thêm `canDeactivate` và `deactivationBlockedReason` để giao diện khóa công tắc và giải thích. Danh sách dùng cho tạo mới vẫn chỉ gồm môn hoạt động. Server kiểm tra lại điều kiện dưới academic gate cùng transaction với thao tác tắt; stale UI không bỏ qua được kiểm tra.

Môn không hoạt động không được tạo lớp môn học mới hoặc phân công/thay vai trò giáo viên qua endpoint riêng, cấu hình nguyên tử hay phân công legacy. Cấu hình gửi lại đúng các giáo viên/role đang có vẫn idempotent; không kết thúc/tạo lại lịch sử. Có thể kết thúc phân công và hoàn tất lưu trữ theo quy tắc cũ. Tra cứu danh sách/chi tiết môn theo lớp và lịch sử vẫn trả môn cùng `isActive=false`; client hiển thị nhãn **Không hoạt động**. Không xóa course, học kỳ, thành phần điểm, phân công hoặc nguồn học tập khi tắt môn. Bật lại cho phép chọn/phân công mới theo các ràng buộc học kỳ và trạng thái lớp hiện hữu.
