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
