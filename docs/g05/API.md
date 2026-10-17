# Contract G05

Giữ 20 method/path `/api/v1` theo nguồn; UUID thay ObjectId, envelope/lỗi/phiên theo G02. [Manifest](evidence/results.json) lưu route/status thành công và lỗi đã kiểm. Không nhận tenant/schema, thời điểm nộp, creator, grade publication hoặc raw object key từ client.

| Endpoint | Lệnh/response chính |
|---|---|
| GET/POST `/teacher/lessons/:id/assignments` | `{assignments,terms,serverNow}` / tạo DRAFT, 201 |
| GET `/teacher/assignments/:id` | `{assignment,term,classId,summary,recipients,serverNow}`; filter ALL/SUBMITTED/LATE/NOT_SUBMITTED/UNGRADED/GRADED/EXCUSED |
| GET `/teacher/assignments/:id/preview` | Cùng detail, không thay publication |
| PATCH `/teacher/assignments/:id` | revision bắt buộc; trường nội dung/lịch/chính sách được phép |
| PATCH `/teacher/assignments/:id/lifecycle` | `{revision,status:DRAFT|PUBLISHED|ARCHIVED}` |
| DELETE `/teacher/assignments/:id` | Chỉ nháp chưa công bố/chưa nộp, xóa mềm |
| PATCH `/teacher/assignments/:id/recipients/:studentId/excuse` | `{revision,excused,reason}` dùng revision recipient |
| POST `/teacher/assignments/:id/recipients/:studentId/exception` | `{revision,dueAt,cutoffAt,reason}` dùng revision assignment; 201 |
| GET `/teacher/assignment-submissions/:id` | `{assignment,attempt,audit}`; lịch sử GRADE_SAVED/GRADE_RETURNED |
| PATCH `/teacher/assignment-submissions/:id/grade` | `{revision,score,feedback?,reason?}`, lưu nháp |
| POST `/teacher/assignment-submissions/:id/return` | `{revision,reason?}`, trả điểm đã lưu, 200 |
| GET `/student/assignments` | `{assignments,serverNow}`, `lessonId?` |
| GET `/student/assignments/history` | Lịch sử cá nhân với projection hạn chế |
| GET `/student/assignments/:id` | assignment/state/attempts/canSubmit/window/recipient/serverNow |
| GET `/student/assignments/:id/history` | Lịch sử, không cho nộp mới |
| POST `/student/assignments/:id/submissions` | `{idempotencyKey,textContent?,fileIds?}`, 201 |
| POST `/student/assignments/:id/files/upload-url` | `{fileName,contentType,fileSize,sha256?}` → `{file,uploadUrl,method:'PUT',expiresIn:600}`, 201 |
| POST `/student/assignment-files/:id/confirm` | File READY, 201; retry cùng file |
| GET `/assignment-files/:id/access` | `{url,expiresIn:60}`; own attached history hoặc giáo viên hiện tại |

Teacher read/create/update/delete dùng ANY `teaching.* / academic.*` tương ứng, cộng role và current subject scope. Học sinh dùng `learning.read/submit/download`. Teacher file access cần teaching.read hoặc academic.read, file phải đã nộp; phụ huynh không có quyền mặc định vào bài nộp. Backend reauthorize current session/permission trong transaction; principal cũ không giữ grant đã thu hồi.

Tạo bài nhận title (2–160), termId, description ≤2.000, instructions ≤50.000, assessmentPurpose REGULAR/PRACTICE/MOCK_MIDTERM/MOCK_FINAL; maxScore 0.01–10.000; completionRule SUBMITTED/GRADED/PASSED, passingScore cần cho PASSED; requiredForCompletion; submissionType TEXT/FILE/TEXT_AND_FILE; allowLateSubmission, allowResubmit; maxAttempts 1–1.000 hoặc null unlimited; availableFrom/dueAt/cutoffAt có timezone hoặc null. Default maxScore 10, TEXT_AND_FILE, một lần, không late/resubmit. Trường thời gian thiếu giữ nguyên; null xóa. Không được đổi term/maxScore/submissionType/resubmit limits/assessment purpose sau từng công bố. publishedAt/snapshot đầu giữ nguyên khi đóng/mở lại.

availableFrom inclusive; đúng dueAt vẫn ON_TIME, sau dueAt là LATE nếu cho phép; cutoffAt exclusive. Không cutoff không có hard close; không due không tự đánh dấu late. Mỗi cặp thời gian phải đúng thứ tự. Upload/confirm không phải nộp và không backdate. Submit lấy giờ sau khi kiểm file và giữ source gate. Quyền nộp cần recipient thuộc đúng enrollment interval; gia hạn có lý do, không rút ngắn lịch chung/lịch cá nhân trước, nằm trong term và hạn mở nội dung cha. Người vào sau được thêm recipient rõ ràng, không mở rộng tự động khi republish.

Idempotency key 16–100 ký tự `[A-Za-z0-9_-]`; trim text và sort file IDs trước fingerprint. Cùng key/cùng payload trả cùng attempt kể cả sau deadline/khóa; cùng key/khác payload 409. Key khác tạo attempt mới theo giới hạn. File READY đúng student/assignment, chưa dùng, chưa retired; tối đa 5, mỗi file 10 MiB/tổng 25 MiB. Loại file PDF/Office/JPEG/PNG/WebP/TXT/CSV/ZIP, kiểm signature hoặc text UTF-8, không cho HTML/binary giả text. Các giới hạn/quota/sealed và recheck ở settlement bổ sung chặt hơn nguồn.

Student attempt chỉ trả điểm/feedback đã RETURNED, không lộ nháp mới; history dùng first-publication và own attempt snapshots. Nếu không còn access và chưa có attempt, projection không chứa instructions/description. Giữ số đếm bài đã nộp kể cả được miễn; expected/missing loại exemptions và người không còn scope theo interval. History không tạo quyền làm bài mới.

PLAN cho term UPCOMING/ACTIVE; LEARN chỉ ACTIVE và trong khoảng term/year; GRADE cho ACTIVE/COMPLETED trong năm ACTIVE, không LOCKED. Content theo lịch riêng vẫn phải thỏa parent visibility. Archive không xóa recipient/attempt/grade/file; yêu cầu trả hết bài và draft grade trước. Source maxScore snapshot không đổi. PostgreSQL numeric(16,6), server chuẩn hóa score decimal và làm tròn nửa cent lên khi đổi thang công bố; điểm nguồn không được ép vào official thang 10 khi chưa có mapping.
