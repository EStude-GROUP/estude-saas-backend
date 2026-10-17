# Contract G06

Base `/api/v1`, envelope/session/tenant host theo G02. Entity ID là UUID; option ID là chuỗi opaque. Tenant/schema/teacherId/imageObjectId/revision/createdAt không nhận từ body. Chỉ giáo viên có quyền hiện hành và sở hữu bản ghi; không cấp quyền xem ngân hàng giáo viên khác cho admin.

| Method/path | Input / data / success status |
|---|---|
| GET `/question-bank` | Array; search, subjectId, topicId, difficulty, type, page, limit; 200 |
| GET `/question-bank/:id` | Question; 200 |
| POST `/question-bank` | Definition; 201 |
| PATCH `/question-bank/:id` | Partial definition; 200 |
| DELETE `/question-bank/:id` | Xóa mềm; `{}`; 200 |
| GET `/question-bank/folders` | Array folder của owner; 200 |
| POST `/question-bank/folders` | `{name,parentId?}`; Folder; 201 |
| PATCH `/question-bank/folders/:id` | `{name}`; Folder; 200 |
| DELETE `/question-bank/folders/:id` | Chỉ trống, không thư mục con/câu hỏi sống; 200 |
| POST `/question-bank/move-folder` | `{questionIds,folderId:null\|uuid}`; `{movedCount,folderId}`; 201 |
| POST `/question-bank/move-topic` | `{questionIds,subjectId,topicId?,newTopicName?}`; `{topic,questions}` theo thứ tự input; 201 |
| POST `/question-bank/:id/image` | multipart duy nhất `file` PNG; Question; 201 |
| GET `/question-bank/:id/image` | `{url}` ký riêng tư 60 giây; 200 |
| DELETE `/question-bank/:id/image` | Gỡ tham chiếu hiện hành, giữ ảnh có snapshot; 200 |

Quyền: read cho list/detail/image GET, create cho tạo câu hỏi/thư mục, update cho sửa/đổi tên/move/ảnh, delete cho xóa. Service kiểm lại current principal/session/permission trong transaction, không dựa vào role để bỏ qua permission. Không có route snapshot public.

Definition: subjectId, content, type, difficulty, options `[{id,label,text}]`, correctOptionIds bắt buộc khi tạo; folderId/topicId nullable; explanation, defaultPoints (mặc định 1), disabled (mặc định false). subjectName/topicName được chấp nhận để tương thích UI nhưng server lấy lại tên từ học vụ/taxonomy. Tạo/sửa definition cần phân công môn hiện hành; chỉ đổi disabled vẫn được khi phân công đã kết thúc. List không lọc môn và own detail/history không bị xóa theo phân công. Theo bulk move nguồn, môn đích cần active nhưng không bắt buộc teacher assignment; full edit sau đó vẫn cần phân công. Topic phải active và thuộc môn đích. newTopicName tạo/tái sử dụng taxonomy qua content port trong cùng transaction; không nhận đồng thời topicId.

SINGLE_CHOICE/TRUE_FALSE có đúng một đáp án; MULTIPLE_CHOICE có ít nhất một, không trùng và thuộc options. Options có ID không trống/không trùng, text không trắng; 2–100 lựa chọn; TRUE_FALSE đúng 2. ESSAY lưu options/đáp án rỗng, explanation dùng hướng dẫn chấm. FILL_BLANK bị từ chối như nguồn vì thuộc Study Coach. Difficulty EASY/MEDIUM/HARD/VERY_HARD. Content/explanation tối đa 50.000 ký tự, points 0–1.000.000, PostgreSQL numeric 6 số thập phân. Ràng buộc bổ sung so với nguồn: chặn đáp án đúng trùng, TRUE_FALSE sai số lựa chọn, giới hạn payload/bulk để tránh lạm dụng. G07 quyết định điểm item của đề, không mặc định cho rằng bank points 0 là item hợp lệ.

Folder tối đa 3 cấp, tên 1–80 ký tự trim/NFC, key lowercase; unique theo owner/parent gồm root NULL. PATCH không nhận parentId: không có thao tác di chuyển cây gây chu trình. Move-folder di chuyển câu hỏi, không di chuyển thư mục. Bulk 1–500 UUID không trùng, xác thực toàn bộ rồi commit nguyên khối; không bỏ qua ID sai/khác owner. Khi xóa thư mục trống, câu hỏi đã xóa mềm được bỏ folder FK, snapshot giữ nguyên.

Search normalize dấu tiếng Việt, ổn định theo updatedAt DESC/ID. Page >=1, limit 1–100; không limit trả toàn bộ ngân hàng để giữ client folder/count/filter hiện tại. Cây và lọc nhánh vẫn thực hiện trên dữ liệu của owner tại FE. UUID/filter sai 400; thiếu phiên 401; quyền/role sai 403; owner/tenant/ID không khả dụng 404; tên trùng 409; storage chưa cấu hình 503.

Ảnh: PNG thực sự decode được, CRC hợp lệ, <=5 MiB và <=16 triệu pixel. MIME khai báo không thay thế byte verification. Không cho file thừa/field multipart tùy ý. Response không chứa object key hoặc object ID. URL đã cấp còn dùng đến expiry; kiểm quyền lại khi xin URL mới.
