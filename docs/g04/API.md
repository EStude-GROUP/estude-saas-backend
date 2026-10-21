# Contract G04

38 method/path nguồn được giữ dưới `/api/v1`. UUID thay ObjectId; envelope, lỗi và xác thực theo G02. [Manifest](evidence/results.json) ghi từng route, status quan sát được và log. JSON lệnh chỉ chấp nhận trường được khai báo cho chính thao tác đó; không nhận tenant/schema, creator, object key, status file hoặc revision từ client.

## Chủ đề, bài học và tài nguyên

- `/topics`: GET với `subjectId?`, quyền ANY `subjects.read/reference.read`; POST `subjectId,name,description?`, quyền `subjects.create`. Đây là taxonomy dùng lại cho ngân hàng câu hỏi G06.
- `/teacher/assigned-classes/:id/topics`: GET và POST; GET có thể lọc `subjectId`. POST nhận `subjectId,name,description?,sortOrder?,availableFrom?,availableUntil?`.
- `/teacher/class-topics/:id`: PATCH nội dung/tên/lịch/thứ tự, DELETE nháp chưa dùng. GET `/preview`, GET/POST `/lessons`, PATCH `/lifecycle`, POST `/lessons/reorder`.
- `/teacher/lessons/:id`: PATCH `title,description,content,requiredForCompletion,sortOrder,availableFrom,availableUntil`; DELETE; PATCH `/lifecycle`; POST `/resources`, `/resources/reorder`, `/materials/upload-url`.
- `/teacher/lesson-resources/:id`: PATCH tên/mô tả/yêu cầu/lịch; DELETE; PATCH `/lifecycle`; POST `/show-to-students`; GET `/access`.
- POST `/teacher/assigned-classes/:id/subjects/:subjectId/topics/reorder`.
- Học sinh: GET `/student/courses`, `/student/courses/:classId/:subjectId`, `/student/lessons/:id`, `/student/lesson-resources/:id/access`.

Nội dung mới DRAFT. Lifecycle nhận `status: DRAFT|PUBLISHED|ARCHIVED` và hai thời điểm tùy chọn; thiếu trường giữ giá trị, `null` xóa lịch. `publishedAt` giữ lần công bố đầu. Chỉ xóa DRAFT chưa từng công bố và không có hậu duệ/activity đã sử dụng; trả 409 nếu cần lưu trữ. Reorder nhận `{ids:[UUID,...]}`, phải đúng toàn bộ sibling chưa xóa, không trùng/khác parent; insert/move chuẩn hóa thứ tự trong cùng transaction. Tên chủ đề đã xóa vẫn được dành để bảo toàn lịch sử.

Resource LINK cần URL HTTPS có host, không user/password và không materialId; không fetch URL từ server. Resource file cần materialId READY trong phạm vi; type FILE hoặc loại tương ứng MIME. Cấm cùng material đặt hai lần trong một lesson còn sống. Sửa resource không đổi material/type/URL/parent; sắp xếp qua lệnh riêng.

`show-to-students` chỉ công bố resource được chọn cùng hai container nếu không làm hiện sibling đã công bố hoặc phần text/description của bài học chưa kiểm. Không tự khôi phục ARCHIVED, không xóa lịch mở, không tự bật assignment/exam. Source owner phải đăng ký guard để kiểm activity ở G05/G07.

## Tài liệu và thư viện

- POST `/teacher/class-topics/:id/materials/upload-url`, `/teacher/lessons/:id/materials/upload-url`, `/teacher/material-library/upload-url`: `{fileName,contentType,fileSize,sha256?}` → `{material,resource?,uploadUrl,method:'PUT',expiresIn:600}`. Upload vào topic tạo bài mặc định DRAFT có UUID ổn định.
- POST `/teacher/materials/:id/confirm`: 201, retry file READY trả cùng material. Invalid size/bytes/checksum trả 400; lease/expiry trả 409. Claim và settlement đều kiểm quyền mới nhất.
- GET `/teacher/material-library`: file READY của người tải hoặc thuộc phạm vi hiện tại; assignments là projection chủ đề/lớp/môn. GET `/teacher/materials/:id/preview-url`, `/download-url`; DELETE `/teacher/materials/:id` chỉ uploader/admin và file chưa có lịch sử placement.
- POST `/teacher/material-library/assign`: `{materialIds:[...],targets:[{classId,subjectId,topicId?|topicName?|lessonId?}]}` → `{assignedCount,skippedCount,materialCount,topicCount}`. Tối đa 100 file/50 đích; kiểm tất cả trong transaction, một đích sai rollback toàn bộ; gán lại cùng placement được skip. Placement mới DRAFT.
- DELETE `/teacher/class-topics/:id/materials/:materialId` lưu trữ placements tương ứng, giữ nguồn/history.
- Học sinh: GET `/student/materials/:id/preview-url`, `/download-url` phải tìm được một placement còn nhìn thấy trong lớp/môn hiện tại; quyền sở hữu file không thay thế visibility.

Thư viện dùng vocabulary `materials.read/create/delete/assign/download`; nội dung dùng `teaching.read/create/update/delete`. Resource create/delete dùng `materials.create/delete`. Preview/access dùng `materials.read` hoặc `learning.read`; download dùng `materials.download` hoặc `learning.download`. Quyền và role/scope là các kiểm tra đồng thời, không có bypass role ADMIN thiếu permission.

Response access `{url,kind:'FILE'|'LINK',expiresIn}`; LINK có expiry 0, FILE có expiry 60, inline cho preview và attachment cho download. URL đã cấp vẫn có hiệu lực đến expiry dù sau đó ẩn nội dung. Không trả `s3Key`, sealed/staging key, checksum nội bộ hay credential trong metadata. Như giao thức S3, URL ký chứa access-key identifier và signature ngắn hạn.

Các thay đổi chủ đích: TTL đọc ngắn hơn nguồn, bản sealed bất biến, giới hạn quota và recheck ở settlement. Chữ ký file theo policy nguồn; SHA client tùy chọn vì FE cũ không gửi, SHA server luôn được lưu. Không chuyển RAG/AI thành side effect giả của confirm.

## Thư viện tài liệu theo học kỳ/nhóm

`GET /teacher/material-library` xác định các lượt phân phối bằng nguồn thực tế của chủ đề, kể cả chủ đề cũ dùng chung nhiều học kỳ. Mỗi phần tử `assignments` có thể trả thêm `courseOfferingId` và `term`; một chủ đề dùng chung có một lượt theo mỗi lớp môn học được phép xem. `GET /teacher/assigned-classes/:id/topics` nhận selector lớp môn học hiện có để lọc đúng nhóm; không chọn selector thì danh sách tổng hợp vẫn kiểm quyền trên từng chủ đề.

`POST /teacher/material-library/assign` cho phép mỗi phần tử `targets` có `courseOfferingId` riêng để gán nhiều học kỳ/nhóm trong cùng transaction. `courseOfferingId` cấp request tiếp tục hỗ trợ client cũ; nếu cùng gửi thì mã ở đích phải khớp. Backend kiểm tra quyền từng nhóm và chủ đề/bài học phải thuộc đích đã chọn; một đích lỗi sẽ rollback toàn bộ lượt gán.
