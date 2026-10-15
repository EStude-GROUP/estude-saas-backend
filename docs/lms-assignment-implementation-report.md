# LMS Estude — Assignment / Deadline / Submission / Grading

Ngày kiểm tra: 29/09/2026. Phạm vi: backend, Web giáo viên/học sinh, nền tảng API/types Mobile. Audit và quyết định nghiệp vụ được ghi trong `lms-assignment-design.md` trước implementation. Không thay thế cấu trúc content; không triển khai Progress, Report mới hay AI.

Trạng thái cuối: core backend/Web và file private trên S3 thật đã IMPLEMENTED/VERIFIED. Audit phát hiện bucket S3 dùng chung ban đầu cho phép anonymous `s3:GetObject` trên mọi object. Sau khi người dùng cho phép, đã sao lưu policy gốc và thêm đúng một Deny rule cho principal ngoài AWS account của backend trên `assignment-uploads/*` và `assignment-files/*`. Các statement/prefix cũ và bốn public-access-block flags không đổi. Probe và S3 smoke xác nhận anonymous GET bị chặn, signed PUT/GET vẫn hoạt động. Guard fail-closed vẫn giữ trong code nếu policy bị mở lại hoặc không thể xác minh.

## 1. Existing System Analysis

Đã kiểm tra Lesson/Resource, Gradebook/StudentGradeRecord, Teacher Assignment, Enrollment, Notification, S3, Permission, Academic Year/Term/Class/Subject. Các câu trả lời audit:

1. Gradebook được cấu hình theo class + subject + term, có transaction, revision và khóa học kỳ. Giáo viên được kiểm tra theo phân công hiện tại; dữ liệu học sinh cũ được giữ trong báo cáo.
2. StudentGradeRecord lưu `marks.regular[]`, `midterm`, `final`, comment và người sửa. Điểm NUMERIC dùng thang 0–10; COMMENT dùng PASS/FAIL. Thiếu điểm là null, không phải 0.
3. Chưa có GradeItem hoặc assessment source; không có ánh xạ an toàn từ một Assignment sang cột điểm cụ thể.
4. Reuse S3StorageService: signed PUT/GET, HEAD, đọc/ghi object. Không reuse LearningMaterial như bài nộp vì ownership và permission khác nhau. Storage hiện có API signing nhưng bucket thực tế chưa private; kiểm tra anonymous GET đã chứng minh rủi ro này.
5. Reuse ContentService cho phân công giáo viên hiện tại và chuỗi visibility/enrollment học sinh. Endpoint còn chịu JWT và permission guard.
6. Lesson → ClassTopic → class/subject; term của Assignment phải thuộc năm học của lớp. Không lưu thêm classId/subjectId trùng lặp trong Assignment.
7. Reuse Notification/NotificationRecipient và feed hiện có. Publish ghi thông báo trong cùng transaction với audience đã đóng băng; không dùng notifier lấy sĩ số hiện tại để xác định audience lịch sử.
8. SubjectTeacherAssignment và LearningMaterialAssignment không phải bài tập. Chưa có entity homework phù hợp.
9. Exam sử dụng server time nhưng deadline/expiry của Exam không thay thế được due/cutoff của homework; chỉ reuse nguyên tắc server time.
10. Reuse GradeRecordAudit cho actor, before/after, timestamp; mở rộng source/action/reason và liên kết Assignment/Submission. Không tạo hệ audit điểm thứ hai.

## 2. Architecture Decision

Giữ `Class + Subject → Topic → Lesson`, bổ sung hai nhánh độc lập: `LessonResource` và `Assignment`. Không thêm Activity superclass.

Assignment có audience riêng; mỗi người nhận có nhiều Submission bất biến về nội dung đã nộp. Draft grade và returned grade tách biệt. Mọi quyền viết dựa vào phân công/enrollment hiện tại, còn quyền đọc lịch sử bài nộp dựa vào người nhận và ownership.

## 3. Data Model

| Entity | Quan hệ và dữ liệu chính |
| --- | --- |
| Assignment | lessonId, termId, nội dung, lifecycle, thang điểm, loại bài nộp, thời gian/policy, creator, first-publish snapshot, revision |
| AssignmentRecipient | assignment + student unique; enrollmentId, tên/tài khoản lúc giao, assignedAt, lastAttemptNumber, exemption, revision |
| Submission | assignment + student + attemptNumber unique; idempotencyKey unique theo assignment/student, payload hash, server time, late, text, snapshot yêu cầu/thang điểm, điểm nháp và đã trả |
| SubmissionFile | student/assignment owner, optional submissionId, metadata, staging key, sealed key, SHA-256, PENDING/READY |
| GradeRecordAudit | Ledger cũ mở rộng optional assignmentId/submissionId/sourceType/action/reason; gradebookId và studentId optional cho audit cấu hình toàn bài |

Các liên kết mới dùng NoAction, không thêm cascade xóa lịch sử. Những field nullable mới không đòi rewrite Gradebook/audit cũ.

## 4. Assignment Lifecycle

Tạo mới luôn DRAFT. Preview chỉ đọc, không Publish. First Publish đóng băng audience và gửi thông báo. Unpublish/republish không reset audience hoặc nhân đôi thông báo Publish.

ARCHIVED bị loại khỏi active list và chặn bài nộp mới; giữ attempts, điểm, feedback, recipients và files. Chỉ soft-delete draft chưa từng Publish và chưa có bài nộp. Topic/Lesson cũng bị chặn xóa nếu chứa Assignment đã Publish/có lịch sử.

## 5. Deadline Rules

Nguồn quyết định duy nhất là clock backend; client không được truyền submittedAt để quyết định late.

| Mốc | Rule |
| --- | --- |
| availableFrom | Inclusive; đúng mốc được nộp. Null = mở ngay khi các điều kiện visibility khác cho phép |
| dueAt | Inclusive cho đúng hạn; sau 1 ms là late. Null = không phân loại late |
| cutoffAt | Exclusive; đúng mốc hoặc sau mốc đều chặn attempt mới. Null = không có cutoff cứng |
| allowLateSubmission=false | Đóng sau dueAt, kể cả khi cutoffAt muộn hơn |

Validate tất cả cặp thời gian có giá trị, kể cả availableFrom/cutoffAt khi dueAt null. Cho phép mốc bằng nhau nhưng cutoff luôn ưu tiên đóng: cấu hình dueAt=cutoffAt không nhận bài tại đúng cutoff.

submittedAt được lấy tại bước validate/ghi bài nộp cuối trong transaction, sau upload confirmation và các write locks; không lấy thời điểm bắt đầu upload, không backdate. Upload trước due nhưng Submit sau due là late; sau cutoff bị reject.

Topic/Lesson có cửa sổ riêng: hết cửa sổ cha vẫn chặn nộp, kể cả Assignment chưa cutoff. Không triển khai extension/override từng học sinh trong task này.

## 6. Submission Rules

Hỗ trợ TEXT, FILE và TEXT_AND_FILE. TEXT_AND_FILE cho phép text, file hoặc cả hai nhưng không được rỗng; TEXT-only và FILE-only được enforce ở backend. Tối đa 5 file, 10 MB/file, 25 MB tổng mỗi attempt.

Mỗi lần nộp có attemptNumber tăng; không overwrite lần cũ. allowResubmit=false chỉ cho một lần; maxAttempts có thể là số hoặc null = unlimited khi resubmit được bật. Teacher biết latest/current và mở được mọi attempt.

Double-click/retry cùng key và payload trả về cùng attempt; cùng key đổi payload trả 409. Unique indexes, transaction, recipient revision/counter và retry conflict bảo vệ request đồng thời. Retry một bài đã ghi thành công vẫn trả lại bài đó sau khi đóng/Archive, không tạo attempt mới. Web giữ key/fingerprint qua refresh mà không lưu plaintext bài làm vào localStorage; người dùng vẫn phải cung cấp lại cùng payload để retry.

Receipt phân biệt SUBMITTED/SUBMITTED_LATE; trạng thái chấm là WAITING_FOR_GRADING/GRADED_DRAFT/RETURNED. NOT_SUBMITTED, MISSING và EXCUSED derive từ recipient/policy/server time. MISSING phát sinh khi không có bài và cửa sổ nhận bài đã đóng, trừ người được miễn. Không tự ghi 0 cho thiếu bài hoặc chưa chấm.

## 7. Grading Rules

Score phải finite, nằm trong [0, maxScore của attempt]. Điểm 0 là hợp lệ và khác null.

WAITING_FOR_GRADING → lưu GRADED_DRAFT → Return → RETURNED. Student chỉ nhận điểm/feedback đã trả, không nhận draft score/feedback/actor. Khi sửa điểm đã trả, kết quả cũ vẫn hiển thị đến lần Return tiếp theo.

Lưu/sửa/trả điểm dùng revision, shared audit và permission hiện tại. Audit giữ old/new score, feedback, actor, server timestamp và reason khi có. Web chặn Return nếu score/feedback vừa sửa chưa được lưu. Return tạo thông báo cho chính học sinh.

Feedback text đã implement; feedback attachment deferred. Học kỳ khóa/năm học hoàn tất chặn thao tác ghi nhưng không xóa kết quả.

## 8. Permission Rules

- Teacher: phân công class + subject hiện tại, không phụ thuộc createdBy. Teacher thay thế tiếp quản được bài/lịch sử; teacher cũ mất quyền khi bị bỏ phân công.
- Student active: phải thuộc audience và đang enrollment hợp lệ, đúng scope, Topic/Lesson/Assignment Published, cửa sổ visibility cho phép. Draft/future/khác lớp không mở được bằng API trực tiếp.
- Student history: chỉ bài nộp của chính mình theo frozen recipient. Khi không còn eligible, phải có attempt thật; history không phải lối bypass bài tương lai hoặc draft parent chưa từng làm.
- Admin: phải có permission tương ứng; không coi mọi caller ADMIN là bỏ qua endpoint permission.
- Files: owner Student hoặc Teacher được phân công/Admin phù hợp; Teacher chỉ lấy file đã gắn Submission. Student khác không lấy được URL.

Reuse storage private; confirm tạo object sealed ngẫu nhiên chỉ server có quyền ghi. Signed PUT của staging không thể đổi bytes sealed đã gắn attempt. Signed GET attachment hạn 15 phút; URL đã phát không thể thu hồi tức thì khi quyền thay đổi.

Policy thật hiện deny anonymous/foreign-account GET ở hai namespace Submission. Guard tạo/xóa probe không nhạy cảm trong đúng namespace trước khi cấp PUT; confirm kiểm tra lại và download kiểm tra object hiện có. Nếu policy bị mở hoặc không xác minh được, trả 503. Guard không tác động upload Resource hiện có. Các IAM principal thuộc AWS account backend vẫn có thể truy cập S3 nếu họ có quyền hạ tầng; đây là trust boundary vận hành khác với quyền Student/Teacher/Admin qua API.

## 9. Historical Data Strategy

First Publish tạo AssignmentRecipient từ roster hợp lệ tại thời điểm giao. Report không dùng sĩ số hiện tại thay cho audience này. Mỗi attempt giữ maxScore và cấu hình/yêu cầu tại thời điểm nộp; audit cấu hình lưu các thay đổi deadline/lifecycle. createdBy không đổi khi thay giáo viên.

Chuyển lớp chặn bài nộp mới nhưng giữ ownership lịch sử, grade/feedback đã trả và file. Archive Topic/Lesson/Assignment không xóa attempt; Teacher hiện được phân công/Admin vẫn đọc lịch sử phù hợp. Enrollment hiện tại chưa có đầy đủ lịch sử nhiều giai đoạn; recipient snapshot bảo vệ Assignment nhưng không thay thế enrollment event log toàn trường.

Summary tính người duy nhất theo latest attempt: assigned/submitted/onTime/late/notSubmitted/missing/excused/graded/returned và tổng attempt. Người đã nộp/chấm rồi mới được miễn vẫn được tính vào submitted/graded thực tế; `expected`/`expectedSubmitted` loại exemption riêng cho denominator tương lai. Không suy ra điểm 0 từ trạng thái.

Late đã lưu không bị tính lại theo deadline mới. Report as-of tương lai phải sử dụng snapshot/audit phù hợp; report hiện tại dùng policy hiện tại cho người chưa nộp. Không dùng tổng attempts như tổng students submitted.

## 10. Gradebook Integration

**DEFERRED TO NEXT TASK.** Gradebook chưa có GradeItem/source mapping, chỉ có mảng điểm thường xuyên và cột giữa/cuối kỳ; Assignment dùng maxScore riêng trong khi Gradebook NUMERIC có thang 0–10 và COMMENT có PASS/FAIL.

Tự động ghi vào regular[] sẽ không có source identity, normalization hay quy tắc overwrite/audit đủ an toàn. Vì vậy không copy điểm Assignment vào StudentGradeRecord, không tạo hai bản cùng một điểm cần đồng bộ.

Nền tảng đã có lesson/context/term, stable assignmentId/submissionId, thang điểm, returned snapshot, revision và shared audit. Bước sau cần thiết kế `Assignment Grade → GradeItem → Gradebook`, quy tắc chọn attempt/current result, normalization/COMMENT mapping và đồng bộ atomic/idempotent với term locks. Kiến trúc sẵn sàng mở rộng, chưa đồng nghĩa đã tích hợp.

## 11. Changes Implemented

Backend: schema, module Assignment, 19 endpoints, DTO/rules, frozen audience, publish/return notifications, transaction/idempotency, upload sealing/private access guards, grading/audit, exemption, historical reads, academic locks và parent delete guards. Reuse auth/permission/content/storage; không thêm storage service thứ hai. Thêm `prisma/audit-assignment-storage.ts`: default read-only, `--probe` chỉ tạo/xóa object kiểm tra riêng. Thêm `prisma/secure-assignment-storage.ts` dùng STS xác định AWS account, backup policy với exclusive file, kiểm tra policy không đổi ngoài ý muốn, thêm đúng một rule có scope và hỗ trợ rollback có điều kiện.

Web Teacher: panel trong Lesson; create/configure/preview/publish/unpublish/archive/delete draft; counts, frozen roster và filters All/Submitted/Late/Not Submitted/Ungraded/Graded/Excused; attempts, file access, grade draft/return/audit và miễn bài.

Web Student: Assignment trong Lesson, trang `/student/assignments` và detail; active/history, thời gian/yêu cầu/maxScore, text/files, Submit chống double-click, trạng thái on-time/late, attempt history, returned score/feedback và private download. Không redesign LMS.

Mobile: API/types **IMPLEMENTED** cho list/history/detail/submit/upload/confirm/private access; native xem/nộp bài và grading UI **DEFERRED**. Mapping đã ghi trong `estude-mo/docs/FEATURE_MAPPING.md`. Không coi typecheck là đã có UI native.

Files chính: `prisma/schema.prisma`, `prisma/prepare-assignments.ts`, `src/modules/assignments/`, shared ContentService/permission catalog/S3 service; Web `components/assignments/`, `lib/assignment-api.ts`, `types/assignment.ts`, student routes; Mobile `src/features/learning/api/assignment-api.ts`, `src/types/assignment.ts`.

## 12. Migration

Additive schema và 13 indexes trên bốn collection mới/GradeRecordAudit; không chạy broad `prisma db push`, không sửa/xóa dữ liệu content hoặc điểm cũ. Script default read-only, apply yêu cầu database name khớp, môi trường không production và backup path chưa tồn tại; kiểm tra duplicate trước unique indexes.

Đã apply lên development database `estude`: applied=13, documentChanges=0. Backup index inventory: `D:/Estude/assignment-index-backup-20260929.ejson`; đây không phải full database backup. Chạy apply lại: applied=0, alreadyPrepared=true, backup không bị ghi đè.

Bucket policy S3 được cập nhật sau phê duyệt; backup policy gốc: `D:/Estude/assignment-s3-policy-backup-20260929.json`. Chỉ thêm `DenyExternalAssignmentObjectReads20260929` cho hai prefix Submission đối với principal ngoài account backend. Statement Allow cũ vẫn giữ nguyên; không thay public access của Material/Avatar prefix, không bật block-public-access trên toàn bucket. Rollback script chỉ khôi phục nếu policy hiện tại đúng bằng bản backup cộng rule mới; tránh ghi đè thay đổi của người khác.

Sau cleanup, audit read-only trả 0 cho Assignment/Recipient/Submission/File/audit fixture và plannedIndexes=0. HTTP test chỉ dọn các ID/nonce riêng đã kiểm tra ownership; Content/S3 database fixtures rollback. S3 chỉ xóa các object staging/sealed/probe do test tạo, không xóa file người dùng. File test đã xóa chỉ có thể phục hồi nếu bucket có versioning; không dùng chúng làm artifact lưu trữ.

Không apply production, không tự commit/push. Khi deploy production phải backup DB, kiểm tra replica-set/transaction, private bucket/CORS và chạy quy trình migration được duyệt. Rollback không nên drop collections/indexes hoặc xóa lịch sử mới; các collection/index thêm có thể giữ nguyên khi rollback code.

## 13. Test Results

| Kiểm tra | Kết quả |
| --- | --- |
| Backend full unit | PASS 646/646, 59 suites |
| Assignment HTTP integration | PASS 1 scenario, 76 HTTP checks; real JWT/guards và Mongo transactions độc lập |
| Real S3 smoke | PASS signed upload/confirm, sealed bytes, anonymous GET denied, signed GET attachment, late/grade/history |
| Real S3 fail-closed probe | PASS trước policy: BLOCKED; sau policy: ENABLED; unit guards fail-closed PASS |
| Content HTTP regression | PASS Draft/preview/publish/order/permission/replacement/archive bằng Mongo rollback fixture |
| Web Assignment | PASS 13/13 component/API-helper tests |
| Web Content | PASS 9/9 |
| Web toàn bộ | PASS 115/115 tests, gồm Gradebook 10/10 |
| Backend/Web production builds | PASS |
| Backend full ESLint; Web ESLint phạm vi thay đổi | PASS |
| Prisma validate; Mobile typecheck | PASS |
| Git diff whitespace check, cả ba repo | PASS |
| Browser/device acceptance | CHƯA THỰC HIỆN |

5 test Gradebook cũ thất bại vì khẳng định nhãn/bố cục UI không còn hiện tại (bộ lọc popup, Import Excel, header/banner) và thiếu `document` mock khi mở popup. Chỉ cập nhật `tests/gradebook.test.cjs` theo hành vi UI hiện hữu; không sửa implementation hoặc business rule Gradebook. Sau cập nhật, Gradebook 10/10 và Web toàn bộ 115/115 PASS.

HTTP test dùng DB thật và clock backend được kiểm soát để kiểm tra sát mốc, không dùng thời gian client; S3 smoke dùng object thật. HTTP file storage được mock riêng; tính đúng của object/S3 được kiểm tra bằng suite smoke, không gọi mock là S3 thật. Web tests dùng component interactions/API doubles, không phải browser E2E.

### Coverage các test bắt buộc

| Yêu cầu | Bằng chứng PASS |
| --- | --- |
| 1–8: Draft/Publish/khác lớp/khác teacher/replacement/archive | Assignment HTTP + service + Web tests |
| 9–16: available/due/cutoff và client time | Rules boundary tests đến millisecond; service server clock; HTTP trước mở/đúng mở/late/đúng cutoff/client timestamp |
| 17–19: TEXT/FILE/TEXT+FILE | Service tests TEXT-only/FILE-only và reject sai loại; HTTP/S3 text+file |
| 20–23: double-click/retry/resubmit/max attempts | HTTP hai request thực đồng thời cùng key chỉ một attempt; payload conflict/retry; A resubmit và maxAttempts; Web double-click/network retry/key qua refresh |
| 24–26: private file | HTTP ownership/current-teacher/Admin checks + real S3 signed GET/anonymous denial/attachment PASS |
| 27–32: score validation/draft/return/edit audit | HTTP valid/negative/above scale, zero draft/return, replacement, old returned snapshot và audit; Web save/return/revision/unsaved Return guard |
| 33–35: unsubmitted/ungraded/Excused không thành 0 | Rules/service/HTTP states; Web null và returned 0 |
| 36–40: transfer/replacement/Assignment/Lesson/Topic Archive | HTTP history/ref counts và private access sau transfer/archive; Content regression; parent-delete unit guards |

### Fixture thực tế, maxScore=10

| Student | Kết quả |
| --- | --- |
| A | Đúng hạn, hai attempts giữ nguyên; Teacher B trả 8; chuyển lớp vẫn đọc được kết quả/lịch sử |
| B | Upload bắt đầu trước due, Submit sau due: LATE; file private |
| C | Không có Submission: MISSING sau cutoff, không có score |
| D | Nộp đúng hạn, được chấm và Return score=0 thật |
| E | EXCUSED; không MISSING, không 0 |

Summary: assigned=5, submitted=3, onTime=2, late=1, notSubmitted=1, missing=1, excused=1, graded=2, ungraded=1, attempts=4. Audience không tăng khi có student mới vào lớp hoặc republish. C và D khác nhau rõ ràng.

## 14. Remaining Issues

1. Chưa browser E2E/manual acceptance trên trình duyệt và thiết bị; cần kiểm tra layout, accessibility, upload/download với CORS và UX popup thực tế trước production.
2. GradeItem/Gradebook sync và Mobile native UI deferred, không có Progress/Report mới.
3. Chưa có explicit audience bổ sung cho học sinh vào lớp sau first Publish; không tự gán bài cũ cho người mới. Enrollment nhiều giai đoạn vẫn là giới hạn của hệ thống cũ.
4. Chưa có extension từng student, deadline reminders, feedback attachments.
5. Chưa antivirus/content-signature scanning/quota/GC upload bỏ dở. MIME/size validation không chứng minh file an toàn. Confirm xung đột/network failure có thể để lại object chưa tham chiếu; cần GC an toàn, không xóa object đang gắn lịch sử.
6. Signed URL đã cấp còn dùng được tối đa thời gian hết hạn; cần download proxy nếu muốn revocation tức thì.
7. List/detail hiện chưa pagination cho audience/attempts lớn; cần đo tải thực tế. Không tuyên bố production-ready chỉ từ build/test.
8. Các query Report tương lai phải dùng frozen audience, phân biệt null/0/EXCUSED, latest students/total attempts, lưu ý exemption sau submission và deadline sửa. Đọc current roster/current deadline một cách máy móc sẽ cho kết quả sai.
9. Shared bucket vẫn public ở các prefix ngoài Assignment như trước. AWS principals trong account backend có thể đọc vùng Assignment theo quyền hạ tầng; cần quản trị IAM riêng và kiểm tra định kỳ policy/probe.
10. Sau khi cài AWS STS SDK, npm báo 13 cảnh báo dependency trong cây đầy đủ (1 low, 3 moderate, 9 high) và engine warning vì Node 23 không nằm trong dải hỗ trợ của một số gói lint. Chưa chạy `npm audit fix` hàng loạt vì có thể kéo thay đổi ngoài scope; cần triage dependency trước production.

## 15. Final Flow

Teacher chọn lớp + môn → Topic/Lesson → tạo DRAFT → cấu hình/Preview → Publish/freeze audience/notification → Student thấy bài hợp lệ → upload/confirm nếu cần → Submit → server xác định on-time/late và append attempt → Teacher mở roster/attempt → lưu score/feedback nháp → Return/notification → Student xem kết quả đã trả.

Transfer/replacement/archive không xóa các bản ghi trong flow này; đóng quyền nộp mới và giữ quyền đọc lịch sử theo rule đã nêu.

Text flow và file branch đều chạy được. HTTP integration dùng storage double; S3 smoke riêng đã chứng minh upload/download thật và anonymous denial.

## 16. Final Conclusion

- Assignment core đủ nghiệp vụ cơ bản trên backend/Web; flow HTTP/Mongo, component và S3 thật đều PASS. Chưa đồng nghĩa đã nghiệm thu browser/device hoặc production-ready.
- Deadline có rule rõ, backend enforce, đã test boundary và upload qua deadline; không quyết định theo clock student.
- Submission history, grade/feedback và file references giữ được qua resubmit, transfer, teacher replacement và Archive. Không có hard-delete/cascade trong flow đã implement. File flow thật đã mở sau khi private policy được sửa/kiểm chứng.
- Model đủ trả lời các counts lịch sử yêu cầu; Report tương lai vẫn có thể sai nếu bỏ qua frozen audience/snapshots/exemptions hoặc nhầm null thành 0. Chưa xây Report để tuyên bố toàn bộ báo cáo đã đúng.
- Không có dữ liệu cũ bị rewrite/delete trong migration; dữ liệu test riêng đã dọn. Không thể cam kết không mất dữ liệu tuyệt đối nếu storage bị xóa ngoài ứng dụng hoặc thiếu backup/retention vận hành.
- Gradebook có nền tảng liên kết nguồn nhưng chưa nối; cần task GradeItem/source mapping và sync có transaction trước khi đưa điểm Assignment vào bảng điểm.
- Bước tiếp theo theo quyết định người dùng: nghiệm thu browser/device, vận hành storage/GC/quota, rồi thiết kế GradeItem/Mobile native ở task riêng. Không tự động triển khai các scope deferred.

Dừng tại scope hiện tại và báo cáo; không tự chuyển sang task tiếp theo.
