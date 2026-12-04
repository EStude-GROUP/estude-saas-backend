# API G08

Tất cả route dưới `/api/v1`, xác thực tenant từ Host và session/permission hiện hành trong transaction. UUID thay ObjectId; response envelope giữ contract G00.

| Method | Route |
|---|---|
| GET | `/api/v1/terms/:id/closure-checklist` |
| GET | `/api/v1/gradebooks` |
| POST | `/api/v1/gradebooks/configure` |
| GET | `/api/v1/gradebooks/:id/import-template` |
| POST | `/api/v1/gradebooks/:id/import-preview` |
| POST | `/api/v1/gradebooks/:id/records/bulk` |
| POST | `/api/v1/gradebooks/:id/records` |
| POST | `/api/v1/gradebooks/:id/records/publish` |
| POST | `/api/v1/gradebooks/:id/adopt-self-study` |
| POST | `/api/v1/gradebooks/:id/items/manual` |
| POST | `/api/v1/gradebooks/:id/items/:itemId/grades` |
| POST | `/api/v1/gradebooks/:id/items/:itemId/purpose-review` |
| POST | `/api/v1/gradebooks/:id/items/:itemId/slot` |
| GET | `/api/v1/gradebooks/students/:id/internal-results` |
| GET | `/api/v1/gradebooks/students/:id` |
| GET | `/api/v1/student/courses/:classId/:subjectId/progress` |
| GET | `/api/v1/teacher/assigned-classes/:classId/subjects/:subjectId/progress` |
| POST | `/api/v1/student/lessons/:id/complete` |
| GET | `/api/v1/student/lessons/:id/progress/history` |

Configure và purpose review yêu cầu ADMIN. Sổ điểm/tiến độ lớp yêu cầu giáo viên hiện tại đúng lớp/môn hoặc quản trị. Student report yêu cầu chủ dữ liệu, phụ huynh liên kết ACTIVE, giáo viên hiện tại trong scope hoặc admin.

POST trả 201 theo contract; GET trả 200. Import template trả binary XLSX. Import preview nhận multipart `file`; metadata ràng buộc book/context/revision. Bulk và configure dùng revision CAS; mapping không tự ghi đè nguồn đã có.

`GET /terms/:id/closure-checklist?target=LOCKED` trả `termId`, `targetStatus`, `canProceed`, `issues[{code,message,count,sources}]`. Target mặc định COMPLETED. Các issue nguồn Assignment/Exam và gradebook đi qua port của module sở hữu.

## Điểm học kỳ và kết quả tự học (migration 020)

`POST /gradebooks/configure` nhận thêm `regularColumns` (1–20), `regularWeight`, `midtermWeight`, `finalWeight` (>0, ≤100). `resultMode` chuẩn hóa thành `DUAL`; `INTERNAL`/`LEGACY` cũ được nhận để tương thích. Hệ thống không quản lý số tiết: số cột thường kỳ được nhập trực tiếp (bỏ trống là 2); `annualPeriods` từ client cũ được nhận nhưng bỏ qua, và không còn trả về. Số cột và hình thức đánh giá không đổi sau khi có điểm học kỳ; hoạt động tự học không khóa cấu hình học kỳ. Hệ số có thể đổi và tính lại trung bình.

`POST /gradebooks/:id/records` và `/records/bulk`: `publish:false` lưu nháp; đây là mặc định của sổ DUAL. `publish:true` cho phép lưu và công bố trong một transaction. Báo cáo giáo viên trả điểm nháp, `hasDraft` và `hasPublished` theo học sinh. Báo cáo học sinh/phụ huynh chỉ trả snapshot công bố, gồm cả nhận xét.

`POST /gradebooks/:id/records/publish` trả 200, body `{revision, studentIds:[uuid]}` (1–500 học sinh đang học). Công bố các cột nháp và nhận xét cho học sinh được chọn. Tất cả thao tác chung transaction, kiểm tra quyền/lớp/môn/học kỳ và revision.

`POST /gradebooks/:id/adopt-self-study` trả 200, body `{revision, gradeItemId, slotKey:"TX1", reason}`. Chỉ TX1…TX{regularColumns}, lý do bắt buộc ≤500 ký tự. Nguồn phải thuộc sổ, đang hoạt động, kênh INTERNAL. Sao chép **snapshot đã công bố** của học sinh đang học có kết quả phù hợp; điểm số quy đổi về 10, làm tròn một chữ số. Ghi bản nháp kênh OFFICIAL; không sửa nguồn hay snapshot học kỳ đã công bố. Không có kết quả hợp lệ trả 409. Revision cũ trả 409, toàn bộ rollback.

`grade_items.resultChannel`: `INTERNAL` cho hoạt động tự học, `OFFICIAL` cho cột học kỳ. Báo cáo `/internal-results` loại OFFICIAL; báo cáo học kỳ chỉ dùng các cột được ánh xạ. Endpoint `/items/:id/slot` không cho ánh xạ trực tiếp nguồn trong sổ DUAL.
