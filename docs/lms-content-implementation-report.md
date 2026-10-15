# Báo cáo triển khai cấu trúc nội dung LMS Estude

Ngày: 29/09/2026. Phạm vi: Class/Subject Context, Topic, Lesson, Resource, lifecycle, Web, Mobile và migration development.

## 1. Current Structure

Trước thay đổi: SchoolClass + Subject + SubjectTeacherAssignment → ClassTopic → LearningMaterial. Tài liệu có thể được dùng chung bằng LearningMaterialAssignment; LearningMaterial.topicId là liên kết cũ. Question Bank có model Topic riêng, không phải ClassTopic. Exam, Attendance, Gradebook, Dashboard, Report, Notification tiếp tục sử dụng classId + subjectId.

Các phần đã đọc/đối chiếu:

| Nhóm | Thành phần |
| --- | --- |
| Models | SchoolClass, Subject, SubjectTeacherAssignment, ClassStudentEnrollment, ClassTopic, LearningMaterial, LearningMaterialAssignment, Question/Exam, các model Study Coach |
| Backend | AcademicDataService/Controller/Module, S3StorageService, StudyAnalysisService, MaterialRagService, permission catalog/guard, authentication/session |
| Web | assessment-api, assessment types, TeacherClassLearningSpace, MaterialLibraryPanel, StudentCourseDetailPage, UI Button/Modal/ConfirmationDialog, permissions context |
| Hooks/state | usePermissions, useActionNotification, useCallback/useEffect và local state của các màn nội dung; Mobile useAsyncData/useAuth |
| Mobile | learning-api, learning types, CoursesScreen, navigation và FEATURE_MAPPING |
| Tests | Backend service/permission/Study Coach suites, frontend chat/report/Study Coach; bổ sung content unit/component/HTTP/S3 tests |

## 2. Problems Found

- Không có bài học, nội dung và tài nguyên chưa có trạng thái công bố riêng.
- Quyền Topic gắn với giáo viên tạo, làm giáo viên thay thế mất khả năng tiếp quản.
- Student nhận toàn bộ Topic và file READY; URL trực tiếp chỉ xét enrollment/topic, chưa xét lifecycle đầy đủ.
- Delete Topic gỡ các liên kết; delete Material xóa object S3, có thể phá lịch sử dùng chung.
- sortOrder có thể trùng; chưa có reorder nhất quán nhiều item.
- Web hiển thị Topic → file; Mobile mới có card môn, chưa mở được cấu trúc bài học.
- StudyAnalysis lấy PDF theo teacherId cũ và có thể đưa nội dung chưa công bố vào nguồn tham khảo.

## 3. Architecture Decision

Không tạo Course entity. Class + Subject + Teacher Assignment đã là course offering phù hợp với yêu cầu hiện tại. Chưa có requirement enrollment độc lập, template/reuse course hoặc co-teaching; tạo Course sẽ lặp lại classId/subjectId và kéo theo thay đổi các module đánh giá/điểm danh/điểm.

Mở rộng ClassTopic; thêm Lesson và LessonResource. LearningMaterial tiếp tục là file nguồn có thể dùng chung. Lifecycle đặt ở LessonResource để mỗi lớp/bài quyết định thời điểm công bố riêng mà không ảnh hưởng nơi khác sử dụng cùng file.

## 4. New LMS Structure

Class + Subject → ClassTopic → Lesson → LessonResource → LearningMaterial (file), hoặc LINK.

- Một class/subject có nhiều Topic.
- Một Topic có nhiều Lesson.
- Một Lesson có nhiều LessonResource.
- Một LearningMaterial có thể được nhiều LessonResource tham chiếu.
- Lesson có description và content riêng; không chỉ là container file.
- Resource types: FILE, PDF, DOCUMENT, IMAGE, VIDEO, AUDIO, LINK.

## 5. Business Rules

| Rule | Hành vi |
| --- | --- |
| Create | Topic/Lesson/Resource mới luôn DRAFT |
| Upload | PENDING → READY chỉ xác nhận file, không công bố |
| Publish | Từng cấp công bố độc lập; Topic published có thể chứa Lesson draft |
| Unpublish | Đặt về DRAFT, giữ publishedAt để không quên lịch sử đã công bố |
| Archive | Ẩn khỏi nội dung active và từ chối truy cập mới; giữ IDs, children, placements, file |
| Restore | Khôi phục bản nháp hoặc công bố lại bằng hành động rõ ràng của giáo viên |
| Delete | Chỉ soft delete bản nháp chưa từng công bố và không có descendant đã sử dụng; nội dung đã công bố phải archive |
| Visibility | Enrollment/class/subject/assignment active AND Topic published AND Lesson published AND Resource published/READY AND các cửa sổ thời gian hợp lệ |
| Window | Implemented trên cả ba cấp: availableFrom bao gồm thời điểm bắt đầu, availableUntil không bao gồm thời điểm đóng; null xóa giới hạn |
| Teacher | Dựa vào Current SubjectTeacherAssignment; homeroom không tự có quyền sửa nội dung môn khác |
| Admin | Content API chấp nhận Admin có permission phù hợp; không cần assignment giáo viên |
| Creator | ClassTopic.teacherId giữ người tạo ban đầu và được expose thành createdBy; Lesson/Resource.createdBy bất biến |
| Ordering | sortOrder rõ ràng; insert/move/reorder normalize trong transaction; batch phải gửi đúng toàn bộ sibling IDs, không được trùng/thiếu |
| Concurrent writes | Ghi parent/context revision để MongoDB phát hiện xung đột; trả 409 cho conflict thay vì để kết quả reorder dở dang |

Sau unpublish/archive, Student không có API lịch sử nội dung riêng để mở lại file. Các tham chiếu vẫn được giữ để xây lịch sử/Progress sau này. Signed URL đã cấp vẫn có thể dùng đến hạn: preview 15 phút, download 1 giờ; yêu cầu URL mới phải kiểm tra quyền lại.

## 6. Changes Implemented

Backend:

- Prisma enums ContentStatus/LessonResourceType; mở rộng ClassTopic; thêm Lesson/LessonResource và indexes.
- ContentService chịu trách nhiệm cấu trúc, lifecycle, preview, ordering và access checks.
- AcademicDataService delegating các content API cũ sang cùng service; giữ response url/expiresIn và topic.materials.
- ContentController thêm API lesson CRUD/lifecycle/reorder, resource create/link/upload/edit/lifecycle/reorder/access và topic preview/lifecycle/reorder.
- Khai báo toàn bộ endpoint trong permission catalog theo các permission hiện có.
- Chặn cross-context lesson target, URL không hợp lệ, loại file không phù hợp và publication trước upload hoàn tất.
- File library delete chỉ soft delete file chưa có lịch sử sử dụng; không xóa S3 trong workflow nội dung.
- PDF candidates của StudyAnalysis dùng nội dung Student thật sự có quyền nhìn thấy. Không thêm chức năng AI.
- Upload thêm video mp4/webm và audio mpeg/mp4/wav/ogg trong giới hạn 50MB/file hiện có.

Web:

- CourseContentPanel trong tab nội dung lớp: chọn môn → Topic → Lesson → Resource.
- Create/edit, trạng thái, publish/unpublish/archive/restore, cửa sổ thời gian, reorder, preview và xóa draft có xác nhận.
- Upload file, gắn file thư viện, thêm link; công bố tài nguyên riêng.
- Student LearningContentView mở Topic/Lesson/Resource, không có teacher controls.
- Thư viện chọn bài học đích; thông báo delete mô tả đúng việc giữ file/lịch sử.
- Không thay đổi các tab exam/grades/chat.

Mobile:

- Cập nhật typing/API; card môn mở CourseContentScreen với Topic/Lesson/Resource.
- Resource được mở qua endpoint kiểm tra quyền bằng trình xem của thiết bị.
- Có làm mới và tương thích response cũ thiếu lessons.
- Teacher authoring trên Mobile chưa triển khai; Web là màn soạn nội dung hiện tại.

## 7. Data Migration

Đã audit và áp dụng trên database development `estude`, không chạy production.

| Dữ liệu | Trước | Sau |
| --- | ---: | ---: |
| ClassTopic | 5 | 5 |
| LearningMaterial | 23 | 23 |
| Lesson | 0 | 2 |
| LessonResource | 0 | 3 |
| Legacy assignments | 0 | 0 |
| Orphan references | 0 | 0 |

Chỉ 2 Topic có file trực tiếp nên tạo 2 bài mặc định “Nội dung”. Topic không có file không được tạo bài rỗng. Giữ nguyên material ID, topic ID, S3 key và liên kết cũ. Topic cũ được đánh PUBLISHED để giữ hành vi truy cập vốn có. Chuẩn hóa thứ tự của 3 Topic cũ.

Backup trước thay đổi:

- D:/Estude/content-migration-backup-20260929.ejson
- D:/Estude/content-order-backup-20260929.ejson

Script `prisma/migrate-content-structure.ts` mặc định read-only audit. Apply yêu cầu database đúng tên, backup path và môi trường không phải production. Chạy lại sau migration báo `changes: 0`, `applied: 0`, không trùng dữ liệu và không ghi đè backup.

Rollback có kiểm tra nội dung phải còn khớp snapshot sau migration; từ chối ghi đè nếu có chỉnh sửa sau đó. Nếu cần rollback cả hai bước, dùng backup order trước, rồi backup content. Rollback không tự chạy trong task này. Giữ backup để phục hồi thủ công khi đã có chỉnh sửa mới.

Compatibility tạm thời: API cũ được giữ; topic.materials là projection các file hợp lệ trong Lesson. Dữ liệu chưa migrate được chiếu vào Lesson ổn định; khi explicit placement tồn tại, liên kết legacy không thể bypass DRAFT/ARCHIVED. Chỉ bỏ legacy sau khi tất cả client migrate và kiểm kê không còn tham chiếu cũ.

## 8. Test Results

| Kiểm tra | PASS | FAIL |
| --- | ---: | ---: |
| Backend unit toàn bộ, 56 suites | 569 | 0 |
| Trong đó content tests mới | 54 | 0 |
| HTTP integration: real auth/guards + MongoDB transaction rollback | 1 | 0 |
| S3 smoke: upload/confirm/access/archive với S3 thật | 1 | 0 |
| Frontend content + chat + course-material Study Coach + report/support regression | 48 | 0 |
| Trong đó content component tests mới | 9 | 0 |
| Backend build/typecheck và scoped lint | PASS | 0 |
| Web production build, typecheck và scoped lint | PASS | 0 |
| Mobile typecheck | PASS | 0 |
| Migration rerun | NO-OP | 0 |

HTTP integration dùng login thật, validation và permission guard thật; default policy được cố định trong test, không sửa policy database. S3 được double trong HTTP test để kiểm tra luồng quyền độc lập. Smoke test riêng sử dụng S3 thật, lấy lại bytes và xác minh archive không xóa file. Fixture DB rollback; chỉ object S3 tạm của smoke test được dọn sau khi kiểm tra, không thể phục hồi trừ khi bucket có versioning.

Mapping 26 test bắt buộc:

| Trường hợp | Bằng chứng |
| --- | --- |
| 1–7 Topic draft/publish/unpublish/archive/teacher khác | Unit + HTTP |
| 8–14 Lesson create/draft/publish/reorder/archive | Unit + HTTP + Web component |
| 15–18 Resource draft parents/correct student/other class/direct access | Unit + HTTP + real S3 |
| 19–23 Teacher replacement và original creator | Unit + HTTP |
| 24–26 Archive giữ children/material; legacy migration không mất file | Unit + HTTP legacy fixture + migration audit/backup + real S3 |

Đã kiểm tra thêm cửa sổ thời gian tại mỗi cấp, pending upload, chèn Lesson giữa hai bài và chuẩn hóa vị trí trùng, di chuyển Lesson không lặp sibling, duplicate/missing reorder IDs, xóa parent draft có descendant đã công bố và cross-context assignment.

Chưa chạy browser automation/visual review trên trình duyệt hoặc thiết bị Mobile thật. Kết quả flow được xác minh bằng HTTP runtime, real storage và render/component interaction tests; không chỉ bằng compile. Không chạy lại suite frontend Gradebook ngoài phạm vi này.

## 9. Remaining Issues

- Chưa có content version history/diff hay lịch sử nội dung riêng cho Student; đang bảo toàn IDs, createdBy, publishedAt và tham chiếu.
- Chưa có file antivirus/magic-byte scan; giữ mô hình signed URL hiện tại.
- Signed URL không bị thu hồi tức thì khi archive; để thu hồi tức thì cần backend streaming/proxy hoặc mô hình token khác.
- Teacher authoring Mobile và kiểm thử thiết bị thật còn deferred.
- Resource/file replacement với versioning và garbage collection file chưa sử dụng còn deferred.
- Các vấn đề LMS khác từ audit (Assignment, grading integration, report snapshots, parent-link security...) nằm ngoài task này.

## 10. Future Compatibility

| Năng lực | Khả năng mở rộng |
| --- | --- |
| Assignment/Submission | Entity mới tham chiếu lessonId, không cần đổi class/subject context |
| Quiz Activity | Gắn examId/lessonId qua Activity riêng; Question Bank global Topic giữ nguyên |
| Progress/Completion | Lesson ID/resource placement ID ổn định làm khóa tham chiếu; archive không phá history |
| Calendar | Sử dụng availableFrom/Until; calendar event có thể tham chiếu Lesson/Activity |
| Duplicate/copy | FUTURE; tạo Topic/Lesson/placements mới, có thể dùng lại file nguồn; không triển khai trong task |

## 11. Final Flow

Teacher login → chọn lớp/môn → Create Topic (DRAFT) → Create Lesson (DRAFT) → upload/gắn file/thêm link (DRAFT) → Preview → Student chưa thấy → Publish Topic → Publish Lesson → Publish Resource → Student refresh → mở Topic → mở Lesson → truy cập Resource → Teacher Archive → Student không còn thấy nội dung active, dữ liệu/file còn nguyên.

Teacher B được phân công thay A có thể quản lý Topic/Lesson/Resource của A; A bị từ chối ở request mới; createdBy vẫn là A.

## 12. Final Conclusion

Cấu trúc nội dung LMS đã được triển khai theo Class/Subject → Topic → Lesson → Resource với lifecycle và quyền backend nhất quán. Luồng cốt lõi pass các kiểm thử đã nêu. Migration development giữ toàn bộ file/dữ liệu nguồn và có backup; không thể cam kết không có rủi ro cho dữ liệu production chưa audit, nên script chặn production.

Bước tiếp theo phù hợp là browser/device acceptance của giáo viên/học sinh và bổ sung version/history trước khi mở rộng Activity/Progress. Task dừng tại cấu trúc nội dung; không tự chuyển sang Assignment/Submission hoặc AI.
