# LMS Estude — Resource audit và triển khai

**Follow-up một nút tải tài liệu và nhãn học tập ngày 03/10/2026:** Teacher Web bỏ nút “Thêm tài liệu” trong bài học, giữ một nút “Tải tài liệu” ở khu vực tài liệu chung. Tài liệu được đưa vào bài đang chọn; khi chưa có bài thật hoặc đang dùng bài projection legacy, luồng tải vào chủ đề vẫn dùng API hiện hữu. Hộp thoại ghi rõ nơi nhận tài liệu, giữ lựa chọn file/thư viện/liên kết và khóa tải khi bài đang chọn đã lưu trữ. Nhãn thao tác đổi thành “Chỉnh sửa”, “Tải lên”, “Đóng bài tập”; bài từng đăng rồi đóng hiển thị “Đã đóng”. “Đóng bài tập” dùng chuyển trạng thái ẩn/DRAFT hiện hữu, không xóa bài nộp hay lịch sử; quyền, lịch mở/đóng và API không thay đổi. Content **29 tests** + Assignment **14 tests**, tổng **43/43 pass**; Web typecheck, scoped ESLint (không lỗi, một warning có sẵn trong test Assignment) và production build đạt. Chỉ sửa Web/test/báo cáo; không đổi backend, DB/S3, migration hay Course flags. Chưa kiểm thao tác trên browser/thiết bị thật.

**Chính sách truy cập chung ngày 03/10/2026:** [Rời lớp, ẩn nội dung, lượt đang làm và lịch sử](lms-access-withdrawal-and-history-policy.md). Lịch sử xem tài liệu không cấp lại quyền mở file đã ẩn; ngoại lệ hoàn tất activity phải dùng snapshot/guard riêng. Đây là đặc tả, không có thay đổi runtime/DB/S3 trong lượt chốt chính sách.

Audit bắt đầu 02/10/2026; xác minh cuối 03/10/2026. Phạm vi duy nhất: `ClassTopic → Lesson → LessonResource → LearningMaterial`. CourseOffering vẫn chưa cutover; không bật hai Course flags, không ghi/migrate Course data hoặc sửa các nguồn lịch sử đang quarantine. Bảng này là snapshot **BEFORE**, lập trước khi sửa Resource trong task này; phần AFTER và bằng chứng test được bổ sung sau.

**Cập nhật S3 ngày 03/10/2026:** blocker direct-S3 public access đã được xử lý và storage smoke file thật đạt; xem [báo cáo S3 riêng](lms-resource-s3-privacy-change.md). Các đánh giá BEFORE bên dưới vẫn là trạng thái lịch sử trước thay đổi. Hỗ trợ Resource end-to-end còn PARTIAL vì HTTP/browser/device chưa được kiểm chứng đầy đủ.

**Follow-up UI và dữ liệu chỉ đọc ngày 03/10/2026:** Teacher Web đã có khu vực “Tài nguyên môn học” ngay trong chủ đề và upload file trực tiếp vào bài mặc định của chủ đề; layout lớp được thu gọn. Backend loại chủ đề có Subject dangling khỏi truy vấn thư viện/danh sách thay vì làm hỏng toàn bộ kết quả. Kiểm tra DB chỉ đọc hiện thấy 7 Topic/3 Lesson/4 LessonResource/23 Material; `LessonResource.description` đọc được trên cả 4 row (3 null, 1 có giá trị), nên field nullable không cần `db push` chỉ để đọc. S3 audit chỉ đọc vẫn thấy 13 key Resource: 7 object tồn tại và không public, 6 key thiếu object, 0 public. Không có DB/S3 write trong follow-up này; số lượng Lesson/Resource tăng so với snapshot cũ do trạng thái bên ngoài thay đổi, không quy cho các kiểm tra chỉ đọc.

**Follow-up HTTP PDF/DOCX/PPTX rollback-only ngày 03/10/2026:** Sau khi được duyệt fixture tạm, HTTP smoke với auth/permission thật, Mongo transaction rollback và S3 thật **PASS** cho luồng Topic upload → signed PUT file → confirm bytes/READY → công bố Topic/Lesson/Resource → Student đúng lớp mở signed GET. PDF fixture có catalog/page/xref, DOCX/PPTX là gói OOXML tạo bằng JSZip; bytes tải lại khớp từng file. Student ngoài lớp bị từ chối; trước công bố Student nhận 404; invalid `.exe` không tạo default Lesson. Test cập nhật description của PDF trong transaction, đã xóa đúng cả ba S3 key có nonce và xác nhận User/RefreshSession/Material/Resource/Progress fixture không còn. Verifier sau test trở lại 7 Topic/3 Lesson/4 Resource/23 Material/0 Progress; S3 baseline 7 object hiện hữu private + 6 key thiếu, 0 public. Đây là bằng chứng cho **ba định dạng trên HTTP**, chưa phải browser/mobile acceptance hoặc mọi định dạng.

**Follow-up HTTP bảy định dạng ngày 03/10/2026:** Cùng bài test rollback-only đã mở rộng và **PASS 7/7 file PDF, DOCX, PPTX, XLSX, PNG, MP4, MP3**. Mỗi file đi qua HTTP upload intent, signed PUT, confirm READY, publish Resource, Student đúng lớp lấy signed GET và đối chiếu bytes; Student ngoài lớp bị từ chối. XLSX tạo bằng ExcelJS, PNG là asset repo, MP4/MP3 là file mẫu MDN tải tại lúc test. Test xác nhận xóa từng key S3 có nonce và không còn User/RefreshSession/Material/Resource/Progress fixture. Verifier chỉ đọc sau test giữ nguyên Course 0/0/0, Resource 7 Topic/3 Lesson/4 placement/23 Material/0 Progress; S3 7 object hiện hữu private + 6 key thiếu, 0 public. HTTP **không** chứng minh media phát được trên browser/mobile thật hoặc mọi biến thể định dạng được hỗ trợ.

**Follow-up đơn giản hóa Teacher Web ngày 03/10/2026:** Màn chủ đề dùng nhãn “Bài học và tài liệu”, “Tải tài liệu”, “Cho học sinh xem”; các thao tác sửa, xem thử, tạm ẩn, lưu trữ, xóa nằm trong menu “Thao tác khác” theo trạng thái. Hộp thoại thêm tài liệu tách lựa chọn file từ máy, thư viện và liên kết; chỉ tải thư viện khi giáo viên chọn mục này. Khi đang xem bài học, danh sách tài liệu tổng quan không lặp lại bên trên. Nhãn tài liệu không nói “Học sinh xem được” nếu chủ đề/bài học phía trên còn ẩn; file PENDING không có nút bật hiển thị khả dụng. Chỉ thay Web UI và test, không ghi DB/S3. Content component **19/19 tests**, Web typecheck, scoped lint và production build đạt; chưa kiểm thao tác browser/thiết bị thật.

**Follow-up bố cục/menu ngày 03/10/2026:** Menu ba chấm mở từ mép trái của chính nút, không tràn qua cột chủ đề; bấm bên ngoài hoặc Escape đóng menu (Escape trả focus về nút). Chủ đề có đúng một bài học mở thẳng chi tiết, bỏ thẻ chọn bài lặp tiêu đề; khi nhiều bài vẫn có danh sách chuyển bài. ID bài học tự mở cũng được dùng cho thêm liên kết/tài liệu và sắp xếp file, tránh gửi ID rỗng. Web Content **22/22 tests** đạt, gồm dismiss menu và auto-selected lesson; typecheck/lint/build cuối được ghi ở mục 22. Không đổi backend, DB hoặc S3.

**Follow-up rút gọn chia sẻ tài liệu ngày 03/10/2026:** Upload file trên Teacher Web mặc định có lựa chọn “Bật cho học sinh xem sau khi tải xong” (có thể bỏ chọn để giữ riêng tư). Khi file READY, Web gọi một API mới để bật đúng file và hai cấp chứa nó trong **một transaction**; nút “Cho học sinh xem” trên file cũng dùng API này. Backend kiểm tra phân công giáo viên, file READY, object S3 còn truy cập được và private, không tự khôi phục mục ARCHIVED và chặn nếu mở cấp cha sẽ vô tình làm hiện bài/file/bài tập/bài kiểm tra hoặc tài liệu legacy khác. Nếu bị chặn sau upload, file vẫn là bản nháp, giao diện báo rõ để giáo viên kiểm tra; lịch mở/đóng vẫn áp dụng. Student Web đổi danh sách file thành thẻ có loại tài liệu và hành động dễ hiểu (“Xem tài liệu”, “Xem video”, “Nghe bài”, “Mở liên kết”); một chủ đề/bài học duy nhất mở sẵn. Chỉ thay code và unit/component tests; **không ghi DB/S3, chưa kiểm browser/device thật hoặc HTTP cho API mới**.

## BEFORE — kiểm kê từ schema, service, Web và Mobile

| Hạng mục | Hiện trạng trước thay đổi | Rủi ro/giới hạn |
| --- | --- | --- |
| LearningMaterial | `topicId?`, `teacherId?`, `ownerId?`, `ownerRole?`, `purpose?`, `subjectId?`, `originalName`, unique `s3Key`, `mimeType`, `keyword?`, `size`, `status=PENDING/READY`, processing/hash/page/version AI, timestamps, `deletedAt?`, assignments/placements. | `contentVersion` phục vụ processing, không phải version file; không có replace history. |
| LessonResource | Lesson ID, optional material ID hoặc LINK URL, title/type/order, DRAFT/PUBLISHED/ARCHIVED, required flag, publish/window/creator/timestamps/deletedAt. | Placement có lifecycle độc lập và material reuse được; thiếu description. |
| Types | FILE, PDF, DOCUMENT, IMAGE, VIDEO, AUDIO, LINK. LINK dùng URL http/https; không có S3 object. | File type suy từ MIME client; `FILE` quá rộng. |
| Upload | Teacher library hoặc lesson gọi signed PUT 10 phút trực tiếp vào `teacher-materials/`; DB tạo material PENDING, Lesson tạo placement DRAFT; confirm HEAD chỉ so size rồi READY. | MIME/extension không đối chiếu, client MIME được tin; generic octet-stream và ZIP được chấp nhận; file thất bại để lại PENDING. |
| Allowlist/size | Regex nhận PDF, MS Word/Excel/PowerPoint + OOXML, ZIP, octet-stream, text/plain/csv, JPEG/PNG/WebP, MP4/WebM, MPEG/MP4/WAV/OGG; `1..50 MiB`. | Không kiểm tra extension hay magic-byte. `.exe` mang MIME PDF có thể vượt qua intent. |
| S3 | Signed GET 15 phút preview/60 phút download. Student Resource access xét visibility/topic/lesson/resource, active class enrollment và subject assignment; Teacher xét assignment. | Signed URL không bảo đảm bucket private; Resource prefix chưa có privacy probe. URL đã cấp không thu hồi tức thì. |
| Delete/archive | Xóa DRAFT placement là soft-delete; material delete kiểm tra reuse/history, không xóa S3 trong content flow. Archive ẩn active, progress row giữ. | Chưa có version/replace API; orphan PENDING cần cleanup riêng. |
| Progress | `StudentResourceProgress` upsert VIEWED sau backend cấp access URL, gồm LINK; không đo lượng nội dung đã đọc/nghe/xem. | Legacy material preview không tạo resource progress. |
| Teacher Web | Lesson editor upload file bất kỳ qua input không có accept; thư viện accept PDF/Office/text/ZIP/image; có LINK, required, lifecycle, order. | Không hiển thị upload progress/loại/size rõ; MIME generic được gửi lên. |
| Student Web | Một nút “Mở tài nguyên” mở URL mới; có MaterialPreview ở màn course legacy nhưng Lesson renderer chưa theo type. | Chưa có native video/audio/image renderer ngay trong Lesson. |
| Mobile | CourseContentScreen dùng protected access API rồi `Linking.openURL`; hỗ trợ fallback thiết bị cho mọi loại, không có player nội bộ. | Native playback/download tùy app ngoài và thiết bị, chưa test thực. |

### Trả lời nhanh 27 câu BEFORE

1–3: Field/model/type như bảng trên. 4: LINK có. 5–11: Intent MIME cho PDF, DOC/DOCX, PPT/PPTX, XLS/XLSX, JPEG/PNG/WebP, MP4/WebM và MP3/M4A/WAV được chấp nhận trong regex, nhưng chưa đủ bằng chứng gọi **FULL** vì xác minh bytes, private S3 và renderer còn thiếu. 12: 50 MiB mọi file. 13: MIME regex trong bảng; audio `audio/ogg` thêm, `image/gif` không có. 14: **không có extension allowlist backend**. 15: octet-stream **có**, không ràng buộc extension. 16: **có**, tin MIME client cho type và signed PUT. 17: Signed PUT lesson có check teacher assignment qua lesson; library chỉ kiểm tra role Teacher/Admin, không lesson. 18: Signed GET resource có object-level check; library GET check material ownership/assignment. 19: Chưa chứng minh `teacher-materials/` private. 20: Material reuse nhiều Lesson được. 21: Remove placement không xóa S3; material delete guard reuse. 22: Không có file replacement/version history. 23: Teacher Web file picker Lesson không lọc, thư viện lọc PDF/Office/text/ZIP/image; backend có media. 24: Student Lesson chỉ mở tab, MaterialPreview riêng ở legacy course. 25: Mobile dùng system browser/viewer. 26: VIEWED khi backend cấp access. 27: Archive ẩn active, giữ progress và asset; URL đã phát vẫn sống đến expiry.

## 1. Scope / CourseOffering Safety State

Chỉ sửa Resource/LearningMaterial/LessonResource và renderer liên quan. Không `db push`, không migration/backfill hoặc ghi tồn tại lâu dài trên DB chung; sau khi người dùng cho phép, HTTP smoke dùng fixture Mongo rollback-only và xóa chính xác S3 key tạm. Không bật `COURSE_OFFERING_DB_PREPARED` hoặc `COURSE_OFFERING_CUTOVER_READY`. Verifier ban đầu sau thay đổi: CourseOffering/TeacherAssignment/Enrollment **0/0/0**; Topic/Lesson/Resource/Material **7/2/3/23**, Progress Resource **0**. Trước HTTP smoke, trạng thái bên ngoài đã thành **7/3/4/23/0** và giữ nguyên sau test. Audit CourseOffering chỉ đọc lặp lại: 6 assignment thiếu Subject, 7 Topic không có Term chính danh, 3 Assigned Exam thiếu Term, 2 Exam thiếu Subject — không đổi. Đây không phải transactional snapshot.

## 2. Existing Resource Architecture

Vẫn dùng **một hệ thống**: LearningMaterial là asset S3 reusable, LessonResource là placement có title/description/order/required/lifecycle; LINK là placement không có material. Không đổi Course list hoặc Progress architecture. Material/placement cũ không bị xóa.

## 3. Supported Types Before

Trước task, enum FILE/PDF/DOCUMENT/IMAGE/VIDEO/AUDIO/LINK đã có. Backend chấp nhận MIME tài liệu/ảnh/media cùng ZIP và octet-stream chung; 50 MiB. Chấp nhận intent không phải chứng minh file thật có thể upload, private và xem được. Bảng BEFORE ở đầu báo cáo là chuẩn so sánh.

## 4. Missing Support Found

Thiếu đối chiếu extension–MIME, byte signature, private check cho Resource prefix, mô tả placement, progress UI khi upload và native media renderer trong Lesson. Office viewer ở Web từng chuyển signed URL private tới dịch vụ ngoài. Không có replace/version file. S3 audit trước đổi phát hiện **7/13 key Resource có anonymous GET 206**: `teacher-materials/` 6/10 và `class-materials/` 1/3. Audit bổ sung xác định 6 key trả 403 ẩn danh thực chất **không còn object theo signed HEAD**, không phải 6 file private. Bảy object còn tồn tại đều public trước khi sửa policy.

## 5. Resource Type Model

Giữ nguyên enum, không thêm Resource system thứ hai. PDF→PDF; Office→DOCUMENT; JPEG/PNG/WebP→IMAGE; MP4/WebM→VIDEO; MP3/M4A/WAV→AUDIO; HTTPS URL→LINK. FILE giữ để đọc placement legacy, không cấp intent upload file tùy ý mới. `LessonResource.description` thêm nullable/default rỗng; runtime Prisma đã đọc được row cũ null và row có giá trị trên MongoDB hiện tại. HTTP update đã PASS trong fixture rollback-only; không cần `db push` riêng cho optional field này.

## 6. MIME / Extension Policy

Intent mới yêu cầu cặp chính xác, không chấp nhận `application/octet-stream`, ZIP generic hoặc extension nguy hiểm. Danh sách:

| Extension | MIME |
| --- | --- |
| `.pdf` | `application/pdf` |
| `.doc`, `.docx` | `application/msword`, `application/vnd.openxmlformats-officedocument.wordprocessingml.document` |
| `.ppt`, `.pptx` | `application/vnd.ms-powerpoint`, `application/vnd.openxmlformats-officedocument.presentationml.presentation` |
| `.xls`, `.xlsx` | `application/vnd.ms-excel`, `application/vnd.openxmlformats-officedocument.spreadsheetml.sheet` |
| `.jpg/.jpeg`, `.png`, `.webp` | `image/jpeg`, `image/png`, `image/webp` |
| `.mp4`, `.webm` | `video/mp4`, `video/webm` |
| `.mp3`, `.m4a`, `.wav` | `audio/mpeg`, `audio/mp4`, `audio/wav` |

`.exe/.dll/.bat/.cmd/.sh/.js/.html/.svg/.zip` không được upload mới; GIF/OGG/text/CSV cũ vẫn giữ lịch sử nhưng không còn trong allowlist mới. Browser có thể báo MIME trống/octet-stream hoặc ZIP cho OOXML; Web chuyển sang MIME canonical từ extension, backend **không tin giá trị này** và kiểm tra bytes ở finalize. Chưa có ma trận thực nghiệm trên nhiều browser/device. Test signature hiện kiểm tra header/container và marker OOXML cơ bản, **không** chứng minh nội dung Office hợp lệ hoàn toàn, không quét malware và không loại được polyglot tinh vi.

## 7. Size Policy

Giữ **1 byte–50 MiB** cho mọi nhóm, kể cả video/audio; không nâng limit. Confirm so `ContentLength`, `ContentType`, số byte tải về với metadata/intention. Full-buffer verification tối đa 50 MiB có chi phí bộ nhớ/băng thông trên server; cần benchmark concurrency trước khi mở rộng media lớn.

## 8. Document Support

PDF/Word/PowerPoint/Excel có cặp MIME/đuôi và header/container test. PDF mở qua signed inline GET; Office mở/tải bằng trình đọc của thiết bị, không dùng Office viewer của bên thứ ba. PDF/DOCX/PPTX/XLSX đã đạt storage và HTTP smoke rollback-only. DOC/PPT/XLS và browser/device chưa kiểm chứng, nên không đánh dấu FULL.

## 9. Image Support

JPEG/PNG/WebP có signature và Web Lesson dùng ảnh inline từ protected URL. SVG/GIF không cho upload mới. Signed URL sống ngắn trong state UI, không lưu DB. PNG đã đạt storage và HTTP smoke; JPEG/WebP và browser/device chưa kiểm chứng.

## 10. Link Support

LINK giữ placement độc lập, không tạo S3 object. Link mới chỉ cho `https://`, từ chối `http:`, `javascript:`, `data:`, `file:` và URL có username/password. Link HTTP legacy không bị tự sửa/xóa nhưng không được tạo mới. Student chỉ nhận URL sau access endpoint kiểm tra visibility/context; VIEWED ghi lúc endpoint cấp URL, không phải đã đọc website ngoài.

## 11. Video Support

MP4/WebM dưới 50 MiB có intent/signature cơ bản. Web Lesson dùng `<video controls preload="metadata">` với signed GET. MP4 đã đạt storage và HTTP smoke; codec và browser/device chưa kiểm chứng. Không có HLS/transcode/DRM. Mobile fallback system viewer.

## 12. Audio Support

MP3/M4A/WAV dưới 50 MiB có intent/signature cơ bản. Web Lesson dùng `<audio controls>` với signed GET. MP3 đã đạt storage và HTTP smoke; codec và browser/device chưa kiểm chứng. Không có waveform/transcription. Mobile fallback system viewer.

## 13. Upload / Finalize Flow

Teacher request intent → backend validate file policy và probe privacy prefix → signed PUT trực tiếp S3 → Web hiện filename/MIME/size/giai đoạn/% upload bằng XHR → confirm HEAD kiểm tra size/MIME → GET bytes xác minh signature → READY. Material tạo PENDING, placement DRAFT; Student không nhìn thấy trước READY + publish ba cấp. Nếu PUT/confirm hỏng, PENDING còn lại để xử lý an toàn sau; **chưa có garbage collector tự động**. Không proxy upload qua NestJS. Signed PUT 10 phút.

## 14. S3 Privacy / Authorization

Resource access vẫn qua backend object-level checks; trước khi cấp signed GET, backend kiểm tra object tồn tại bằng signed HEAD và không anonymous-public. Signed preview 15 phút, download 60 phút ở storage helper; Content endpoint hiện dùng preview. New upload intent chạy privacy probe ở `teacher-materials/`, chỉ xóa probe key tự tạo. Task S3 tiếp nối đã backup và thêm policy Deny GET ngoài account trên đúng hai prefix Resource: **7/7 object hiện hữu anonymous 403, signed GET vẫn 206**; `avatars/` và `study-coach/` giữ nguyên. Sáu key DB không còn object bị fail-closed, không cấp URL hoặc ghi VIEWED sai. Không xóa object người dùng. Chi tiết thay đổi/rollback ở [báo cáo S3](lms-resource-s3-privacy-change.md); chưa tuyên bố toàn bộ Resource production-ready.

## 15. Material Reuse

Một Material vẫn gắn được vào nhiều LessonResource. Test remove một placement DRAFT chỉ soft-delete placement; không update LearningMaterial hoặc gọi S3 delete. Material delete vẫn chặn khi còn assignment/placement history.

## 16. Version / Replace

Không có replace/overwrite API hiện tại; key upload mới được tạo mới, không overwrite key cũ trong flow này. Chưa thêm `LearningMaterialVersion` hoặc restore/version UI vì chưa có DB apply và chưa có replacement flow cần cutover. Do đó version history là **deferred**, không được gọi là đã hoàn tất. `contentVersion` hiện tại không đại diện version binary.

## 17. Delete / Archive Safety

Delete DRAFT placement chỉ soft-delete. Archive làm active student listing/access từ chối request mới, không xóa Material, S3 object hay StudentResourceProgress. URL đã cấp trước đó vẫn hợp lệ đến expiry; không thể thu hồi tức thời bằng presigned URL hiện tại. PENDING orphan cleanup cần quy trình riêng, không xóa theo suy đoán.

## 18. Progress Integration

Không đổi `StudentResourceProgress`/denominator/revision. VIEWED vẫn chỉ là backend đã cấp quyền mở; media play/Office download không chứng minh đã xem hết. Student Resource endpoint gọi ghi progress sau khi access được tạo. Nếu S3 privacy fail, không cấp URL và không ghi VIEWED.

## 19. Legacy / CourseOffering Compatibility

Một boundary trong ContentService giữ các route content hiện tại theo Class+Subject và loại Topic có `courseOfferingId` khỏi list/access legacy; nếu direct ID trỏ Topic Course chưa cutover thì fail-closed, không dùng nhầm legacy teacher/enrollment. Resource không đòi hai Course flags cho legacy; test xác nhận upload intent không cần cờ. **Course-owned Resource path chưa được bật**, vì Progress/Content còn legacy và CourseOffering chưa có dữ liệu; sau cutover sẽ mở rộng boundary này sang CourseTeacherAssignment/CourseEnrollment, không tạo Resource system thứ hai.

## 20. Web

Teacher Lesson editor và Library picker chỉ gợi ý định dạng backend cho phép, client kiểm tra size/extension/MIME, hiện upload state/%. Follow-up đã đưa khu vực tài liệu và nút upload trực tiếp lên chủ đề; file mới vẫn DRAFT và cần bật quyền xem ở cả Topic/Lesson/Resource. Thao tác ít dùng nằm trong menu; hộp thoại chỉ hiện một nguồn tài liệu tại một thời điểm. Thư viện chỉ được tải khi giáo viên chọn mục này, lỗi thư viện không chặn upload mới. Bài học mặc định chỉ tồn tại dưới dạng projection legacy không gọi API bài tập trước khi có record thật. Resource title, description, required, status, order vẫn chỉnh ở placement. Student Lesson dùng protected access rồi PDF/Office mở ngoài, image/video/audio render native inline, LINK mở tab mới. Màn Library/Course legacy **không còn nhúng Office viewer bên thứ ba** với signed URL; Office fallback download. Chưa chạy browser thật/codec acceptance.

Cập nhật mới nhất: Giáo viên chỉ chọn file; mặc định Web tự bật quyền xem sau khi confirm READY, hoặc bỏ chọn để giữ bản nháp. Backend gộp ba cấp visibility trong một giao dịch có kiểm tra nội dung khác; nếu không thể mở an toàn thì file vẫn riêng tư. Học sinh thấy thẻ tài liệu với loại file, nút phù hợp từng loại và bài duy nhất mở sẵn. Không thay đổi cơ chế protected URL hay progress VIEWED.

## 21. Mobile

Types nhận description; screen hiện tại lấy URL qua protected endpoint rồi `Linking.openURL` cho document/image/link/video/audio, dùng viewer/browser hệ thống. Mobile typecheck đạt; native in-app player và kiểm thử thiết bị thật **deferred**. Không thêm media dependency lớn.

## 22. Tests

Ba dòng đầu là baseline trước follow-up HTTP; hai dòng cuối ghi kết quả HTTP theo thời điểm, trong đó dòng bảy định dạng là mới nhất và thay thế các giới hạn kiểm thử cũ.

- Backend Prisma validate/generate (client cục bộ), build và scoped lint đạt; sau S3 follow-up full unit **65 suites/714 tests pass**. File policy unit kiểm tra PDF, DOC/DOCX, PPT/PPTX, XLS/XLSX, JPEG/PNG/WebP, MP4/WebM, MP3/M4A/WAV; EXE/script/HTML/ZIP/octet-stream/oversize/mismatch reject. Content tests kiểm tra privacy fail-closed, object S3 thiếu, finalize mismatch, shared placement delete, unsafe LINK, Course flags off. CourseOffering unit regressions nằm trong full suite.
- Web Content component **12 tests pass**, gồm protected URL và native image/video/audio; Web build/typecheck/scoped lint đạt. Mobile `tsc --noEmit` đạt. Assignment/Exam unit regressions nằm trong full backend suite; không chạy HTTP/Mongo integration vì người dùng chọn không ghi shared DB.
- Read-only DB verifier sau S3 smoke: Course 0/0/0, Resource 7 Topic/2 Lesson/3 placement/23 Material/0 Progress. S3 audit cuối: 7 existing Resource object, 0 anonymous-public, 6 DB key thiếu object. Real-S3 storage smoke **7/7 file thật đạt** signed PUT/HEAD/byte-check/signed GET/hash/anonymous-deny/cleanup; ContentService read-only cho Teacher/Student hợp lệ 206 và ngoài audience bị từ chối. Chưa chạy application HTTP upload/confirm do DB chung không được ghi và chưa kiểm browser/device. Header buffers trong unit test không được gọi là file thật.
- Follow-up 03/10: backend **65 suites/718 unit tests pass**, trong đó ContentService **69 targeted tests pass** gồm Topic upload → default Lesson DRAFT → Material PENDING → kiểm bytes → READY và invalid intent không tạo Lesson; Web Content **15 tests pass**, backend/Web build và scoped lint đạt. HTTP real-S3 **PDF/DOCX/PPTX: 3/3 file trong 1/1 test pass** với auth thật, Mongo rollback-only và cleanup; `description` update được xác nhận trong fixture rồi rollback. Chạy lại bằng `npm run test:content:http-s3-smoke` chỉ trên DB dev/test đã cho phép fixture. Verifier chỉ đọc sau test: 7 Topic/3 Lesson/4 Resource/23 Material, `description` 3 null + 1 populated; S3 7 object private hiện hữu + 6 key thiếu. Chưa có browser/mobile acceptance.
- Follow-up mở rộng 03/10: cùng HTTP real-S3 test **7/7 file PDF/DOCX/PPTX/XLSX/PNG/MP4/MP3 trong 1/1 test pass**; typecheck e2e và lint hai file smoke đạt. Student đúng lớp xem và bytes khớp từng file; Student ngoài lớp bị 404 cho từng file. Transaction rollback, bảy S3 key nonce-owned được xóa và kiểm tra không tồn tại. Verifier chỉ đọc sau chạy: CourseOffering/TeacherAssignment/Enrollment 0/0/0; Topic/Lesson/Resource/Material/Progress 7/3/4/23/0; `description` 3 null + 1 populated; S3 13 key DB gồm 7 object private và 6 key thiếu, 0 public. Không kiểm browser/device thật.
- Follow-up bố cục/menu: Web Content **22/22 tests pass**, Web `tsc --noEmit`, scoped ESLint và Next production build đạt. Component tests dùng renderer/mocks để kiểm tra click ngoài/Escape và ID bài học tự mở; chưa thay thế kiểm thử thao tác thật trong browser.
- Follow-up chia sẻ nhanh: Backend **65 suites/727 tests pass** (ContentService 78 targeted tests), scoped ESLint và build đạt. Web Content **26/26 tests pass**, typecheck, scoped ESLint và Next production build đạt. Đã test tự bật sau upload, tùy chọn giữ riêng tư, lỗi chia sẻ vẫn giữ file nháp, giao dịch chặn nội dung khác, READY/S3 thiếu/ARCHIVED/idempotent và giao diện Student theo loại. Chưa chạy HTTP/DB/browser acceptance cho API mới; không ghi DB/S3 ở follow-up này.

## 23. Remaining Risks

1. **Đã giải quyết direct S3 blocker trong task tiếp nối:** 7 object còn tồn tại hiện anonymous 403; 7/7 fixture storage smoke và cleanup đạt. Policy hiện cũng chặn signed GET của AWS account khác trên hai prefix; tích hợp cross-account/CloudFront ngoài code cần rà soát nếu có. Sáu Material tham chiếu object thiếu cần xử lý dữ liệu riêng, không tự tạo/xóa.
2. `LessonResource.description` nullable **đã đọc được** trên DB chung và HTTP update được thử trong transaction rollback; không cần `db push` chỉ cho field này. Không có write tồn tại lâu dài hoặc migration ngầm.
3. Application HTTP upload/confirm/READY đã PASS với PDF, DOCX, PPTX, XLSX, PNG, MP4 và MP3. DOC/PPT/XLS, JPEG/WebP, WebM, M4A/WAV chưa có HTTP smoke từng biến thể; chưa mở/phát trên browser/mobile thực. Định dạng có thể cần MIME/codec tuning sau test.
4. Byte signature chỉ là lớp lọc cơ bản; không có malware scanning, parse Office sâu, content sanitization hoặc chống polyglot. Full-buffer confirm có chi phí tối đa 50 MiB/request.
5. Không có version replacement, orphan PENDING janitor, revoke URL tức thời hoặc media transcoding. Future Course permission chưa cutover.
6. API bật tài liệu một thao tác mới chỉ qua unit/component và build; cần HTTP rollback-only và browser acceptance trước khi coi luồng tự chia sẻ sau upload là đã kiểm chứng end-to-end. Khi phụ huynh/giáo viên đặt thời gian mở trong tương lai, trạng thái đã bật không có nghĩa học sinh xem được ngay.

## 24. Final Conclusion

Resource architecture dùng chung đã được gia cố ở mức code và unit/Web component. **Direct-S3 privacy, real-file storage smoke, nullable description read và HTTP 7 định dạng rollback-only nay PASS**, nhưng **chưa đủ điều kiện gọi Resource LMS production-ready** vì 6 Material thiếu object, các biến thể định dạng khác và browser/mobile playback chưa được kiểm chứng. LINK HTTPS và lifecycle có luồng hiện hữu; acceptance trên thiết bị/trình duyệt thật chưa lặp lại. Dừng tại Resource, không tiến sang Course migration/Calendar/Notification/Analytics/AI.

### Final support table

`Before` đánh giá luồng trước task; `After` là trạng thái sau S3 follow-up. PASS ở storage không đồng nghĩa FULL LMS end-to-end.

| Resource | Before | After | Web | Mobile | Real S3 tested |
|---|---|---|---|---|---|
| PDF | PARTIAL | PARTIAL | PDF mở ngoài/inline theo route; chưa browser thật | System viewer; chưa thiết bị thật | PASS storage + HTTP PDF rollback-only |
| DOC/DOCX | PARTIAL | PARTIAL | Mở/tải; không gửi Office viewer ngoài | System viewer; chưa thiết bị thật | PASS storage + HTTP DOCX; DOC chưa test |
| PPT/PPTX | PARTIAL | PARTIAL | Mở/tải; không gửi Office viewer ngoài | System viewer; chưa thiết bị thật | PASS storage + HTTP PPTX; PPT chưa test |
| XLS/XLSX | PARTIAL | PARTIAL | Mở/tải; không gửi Office viewer ngoài | System viewer; chưa thiết bị thật | PASS storage + HTTP XLSX; XLS chưa test |
| Image | PARTIAL | PARTIAL | Native inline ảnh sau protected access | System viewer; chưa thiết bị thật | PASS storage + HTTP PNG; JPEG/WebP chưa test |
| Link | PARTIAL | PARTIAL | HTTPS mở qua protected access | System browser | N/A (không S3) |
| Video | PARTIAL | PARTIAL | Native video player; codec chưa kiểm | System viewer; chưa thiết bị thật | PASS storage + HTTP MP4; WebM chưa test |
| Audio | PARTIAL | PARTIAL | Native audio player; codec chưa kiểm | System viewer; chưa thiết bị thật | PASS storage + HTTP MP3; M4A/WAV chưa test |

### Final questions — 24 câu

1–8. PDF, DOCX, PPTX, XLSX, PNG, MP4, MP3 có **storage và application HTTP upload/confirm/READY/publish/Student access rollback-only PASS**; DOC/PPT/XLS/JPEG/WebP/WebM/M4A/WAV chưa smoke thật từng biến thể. Browser/device chưa test. LINK HTTPS có code path và test, không có S3. 9. Mọi file 50 MiB. 10. MIME/extension chính xác ở §6. 11. Octet-stream bị từ chối trên backend; Web chuẩn hóa browser generic theo extension trước khi backend kiểm bytes. 12. Backend xác minh size/MIME metadata và signature/container cơ bản, không malware-safe. 13. **Có đối với direct S3 hiện hữu:** 7/7 object Resource còn tồn tại anonymous 403; 6 key DB khác thiếu object. 14. Signed GET có object-level permission, HEAD tồn tại và privacy check; Student đúng lớp/ngoài lớp đã thử qua HTTP fixture. 15. Shared Material không bị xóa khi remove placement. 16. Replace/version chưa có. 17. Archive giữ Progress/history, chặn URL mới, không thu hồi URL đã cấp. 18. Web có upload state, content editor và native image/video/audio; Office download; chưa browser thật. 19. Mobile fallback system viewer, chưa device test. 20. Partial/deferred ở §23. 21. Không đổi Course DB/data. 22. Hai flags không được bật. 23. Không sửa Subject/Topic/Exam legacy. 24. **Direct S3 và HTTP bảy định dạng đã đạt, nhưng Resource LMS end-to-end vẫn PARTIAL** cho đến khi các biến thể còn thiếu và browser/device acceptance đạt; nullable description không còn là lý do phải `db push`.
