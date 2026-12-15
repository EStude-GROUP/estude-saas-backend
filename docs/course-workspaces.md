# Lớp môn học — cập nhật 14/12/2026

Lớp môn học được định danh theo học kỳ, lớp, môn và mã nhóm. Giao diện quản trị tại `/admin/course-offerings`; giáo viên mở từng nhóm từ Môn học được phân công. Bài học, bài tập, đề thi, sổ điểm, tiến độ và điểm danh sử dụng `courseOfferingId` thay vì gộp các nhóm theo lớp/môn.

Giao diện trường dùng tên **Môn học theo lớp**, nút **Thêm môn cho lớp**. Theo cấu hình vận hành hiện tại, không chia nhóm: API client cố định `MAIN` + `CLASS_ROSTER`, áp dụng cho cả lớp và chặn thêm trùng cùng lớp/môn/học kỳ. Mã nhóm không hiển thị trên bảng, thẻ môn học hoặc bộ chọn môn. Các trường và hợp đồng nhóm cũ trong backend vẫn phục vụ tính tương thích của dữ liệu.

Popup thêm gồm năm học, học kỳ, lớp, môn, tên hiển thị tùy chọn, một giáo viên phụ trách và chính sách sổ điểm. `POST /course-offerings` nhận thêm `teachers` và `gradebook` (policy, không nhận scope hoặc revision từ client). Môn học, phân công, sổ điểm, audit và outbox cùng transaction; giáo viên không hợp lệ, thiếu quyền hoặc lỗi sổ điểm làm rollback toàn bộ. Quyền `course_offerings.assign` được kiểm tra khi có giáo viên; `academic.update` được kiểm tra khi tạo sổ điểm. API cũ không truyền hai trường này vẫn tạo bản nháp như trước. Form mới tạo sổ điểm mặc định kết quả nội bộ; môn học vẫn là bản nháp cho đến thao tác bắt đầu giảng dạy.

## Chỉnh sửa và phân công thống nhất

Menu **Phân công giáo viên môn học** được gộp vào **Môn học theo lớp**;
`/admin/subject-assignments` chuyển về `/admin/course-offerings`. Bảng môn học
hiển thị giáo viên phụ trách, tìm theo giáo viên và lọc theo lớp. Phân công cũ có nhiều giáo viên được đánh dấu cần rà soát.
Từ trang Lớp học, lối vào sổ điểm mở danh sách môn của lớp qua `?classId=...`.

Popup chỉnh sửa có các trường dữ liệu, chọn một giáo viên phụ trách,
cấu hình sổ điểm và chọn trạng thái. Chỉ **Xác nhận** gửi dữ liệu;
**Hủy**, Escape hoặc đóng popup bỏ thay đổi. Không còn các thao tác ghi riêng
Lưu tên, Phân công, Tạo sổ điểm và Bắt đầu giảng dạy trong popup.

`PATCH /course-offerings/:id/configuration` nhận `revision` của môn học và
các trường thay đổi: `displayNameOverride`, `teachers`, `studentIds` (MANUAL),
`status`, `gradebook` (policy và revision sổ điểm). Các trường bị bỏ qua được
giữ nguyên; danh sách rỗng kết thúc toàn bộ phân công/ghi danh tương ứng.
Danh tính lớp, môn và học kỳ không đổi. API kiểm tra quyền riêng cho phân công,
ghi danh, vòng đời và sổ điểm. Tất cả thay đổi, lịch sử, audit và outbox nằm
trong một transaction; lỗi hoặc revision cũ rollback toàn bộ.

Trạng thái vẫn theo DRAFT → OPEN → CLOSED → ARCHIVED; mở cần học kỳ ACTIVE
và giáo viên chính. CLASS_ROSTER chốt học sinh cùng lần xác nhận mở môn học.
Thay vai trò giáo viên kết thúc interval cũ rồi tạo interval mới, giữ lịch sử.
Sổ điểm đã có hoạt động/điểm hoặc thuộc kỳ kết thúc/khóa chỉ được xem.

## Đối chiếu backend cũ

Từ 21/10/2026, cấu hình mới chỉ dùng `resultMode=INTERNAL`. Bỏ trường
`resultMode` cũng mặc định INTERNAL, kể cả khi chỉnh sổ điểm lịch sử.
API cấu hình từ chối LEGACY; các API ghi `/grade-components` và kiểm tra hệ số
trả lỗi đã ngừng sử dụng. Giao diện không còn cấu hình TX/GK/CK hoặc lối vào
bảng hệ số cũ ở trang dữ liệu học vụ, sổ điểm giáo viên và báo cáo học sinh.
Các bản ghi, điểm và snapshot lịch sử được giữ nguyên; không tự đổi cách tính
của sổ đã có hoạt động/điểm. Môn chưa có điểm có thể lưu lại bằng cấu hình nội bộ.

Nguồn đối chiếu: `estude-backend/src/modules/courses/course.service.ts`, `course.service.spec.ts`, `course-class-enrollment.spec.ts` và phần đồng bộ trong `academic-data.service.ts`.

| Quy tắc cũ | Xử lý trên Go |
| --- | --- |
| Chỉ admin có quyền cấu hình | Kiểm tra permission và vai trò đang hoạt động trong transaction |
| Tạo bản nháp; học kỳ/lớp cùng năm; môn/lớp hoạt động | `CreateCourse`; unique học kỳ/lớp/môn/nhóm; năm học lấy từ dữ liệu nguồn |
| Chỉ sửa tên khi còn nháp | `ChangeCourse(update)`; không đổi danh tính nguồn |
| Mỗi lớp–môn có một giáo viên phụ trách; thay giáo viên nguyên tử | Không tạo đồng giảng mới; giữ interval cũ khi thay thế, không xóa lịch sử |
| MANUAL chỉ chọn học sinh thuộc lớp | Kiểm tra tài khoản, ghi danh lớp hiện hành; ghi danh lặp idempotent |
| CLASS_ROSTER chụp danh sách khi mở, đồng bộ vào/rời lớp | Cùng academic gate với thao tác lớp; rời lớp cũng thu hồi ghi danh thủ công đang hoạt động |
| DRAFT → OPEN → CLOSED → ARCHIVED | Không mở lại; mở cần học kỳ ACTIVE và giáo viên chính hoạt động |
| Cờ prepared/cutover chặn ghi trong source cũ | Đã thay bằng triển khai đầy đủ; schema manifest bắt buộc migration 017; không cần biến môi trường bypass |
| Audit cùng transaction | `course_offering_audits`, academic audit và outbox cùng commit/rollback |

## Nguồn và quyền truy cập

Migration `017_course_workspaces.sql` thêm liên kết vào `class_topics`, `lms_assignments`, `exams`, `gradebooks`, `grade_items`, `attendance_sessions`. Các bản ghi giữ nguyên ID, snapshot đã công bố, lượt nộp, điểm và lịch sử lớp. Chủ đề cũ dùng chung nhiều học kỳ được liên kết qua `course_topic_scopes`, không nhân bản bài học hay ghi đè snapshot.

Nguồn cũ được nối vào nhóm MAIN theo lớp/môn/học kỳ; giáo viên và các interval ghi danh lấy từ dữ liệu học vụ. Học kỳ đang hoạt động tạo lớp OPEN, sắp diễn ra tạo DRAFT, đã kết thúc tạo CLOSED, đã khóa tạo ARCHIVED. Nguồn mới nhận nhóm được chọn trong giao diện. Endpoint lớp/môn cũ vẫn được hỗ trợ khi xác định được duy nhất nhóm; nếu có nhiều nhóm, trả lỗi yêu cầu chọn đúng lớp môn học.

Client gửi `X-Course-Offering-ID` hoặc query `courseOfferingId`; server không coi giá trị này là quyền truy cập. Mỗi transaction kiểm tra actor và membership từ DB. PostgreSQL RLS lọc cả truy vấn nguồn, join, endpoint dùng trực tiếp ID và dữ liệu con. Trigger kiểm tra lớp/môn/học kỳ khớp nguồn và không cho chuyển nguồn đã tạo sang nhóm khác. Proxy Next chuyển tiếp header này; không thay đổi cách nhận diện tenant bằng hostname.

Danh sách học sinh phát bài tập, đề thi, điểm danh và tiến độ được lọc theo nhóm. Hai nhóm cùng lớp/môn/học kỳ có sổ điểm và buổi điểm danh riêng. Học sinh đã rút không được đọc nội dung hiện hành; lịch sử bài làm và điểm vẫn theo các quyền lịch sử hiện có. Đóng lớp ngừng quyền học hiện hành; khóa/lưu trữ và khóa học kỳ tiếp tục áp dụng các kiểm tra chốt dữ liệu.

## Cập nhật local

Sao lưu PostgreSQL trước khi cập nhật. Build image mới trước, chạy migration bằng provisioner, rồi khởi động toàn bộ runtime cùng phiên bản:

```bash
docker compose --env-file .env --env-file .env.platform-local --profile app --profile control build api worker dispatcher scheduler control provisioner
docker compose --env-file .env --env-file .env.platform-local --profile control run --rm --no-deps provisioner /app/estude migrate-tenants
docker compose --env-file .env --env-file .env.platform-local --profile app --profile control up -d api worker dispatcher scheduler control provisioner
```

Không sửa checksum các migration đã áp dụng. Cần cập nhật frontend cùng backend để gửi mã nhóm qua các màn nội dung, đề thi, điểm danh và sổ điểm. Nút tạo cũng yêu cầu có năm học, học kỳ, lớp và môn hoạt động.

## Kiểm chứng

```bash
ESTUDE_TEST_RUN='TestCourseWorkspace|TestG0[3-9]|TestG12' bash scripts/test-g01.sh
```

`TestCourseWorkspace` dùng PostgreSQL/Redis fixture cô lập với runtime role hạn chế, kiểm tra API quản lý, hai nhóm song song, dữ liệu nguồn và việc nâng cấp từ schema 016. Có kiểm tra giữ nguyên snapshot bài tập, cấp/rút quyền, giáo viên thay thế, tenant khác, sổ điểm riêng, recipients phát bài/đề/điểm danh và tiến độ. Bộ G03–G09/G12 đối soát hồi quy nghiệp vụ cũ. Không tạo dữ liệu kiểm thử trong database người dùng.


## Kiểm tra trước khi lưu trữ (28/10/2026)

Cả endpoint `/course-offerings/:id/archive` và lưu cấu hình với trạng thái ARCHIVED đều kiểm tra nguồn dữ liệu trong transaction giữ khóa học vụ. Chỉ kiểm môn đang thao tác: điểm danh chưa chốt, bài tập còn nhận bài/chưa trả kết quả, lượt thi/lịch thi/chấm thi/công bố, điểm/nhận xét nháp và nguồn điểm thiếu sổ cấu hình đều chặn lưu trữ. HTTP 409 có code `ACADEMIC_CLOSURE_BLOCKED`, `issues` chứa nguồn cụ thể và `errors` chứa mô tả hiển thị trong popup.

Giữ CLOSED khi giáo viên còn hoàn tất chấm, trả điểm hoặc chốt điểm danh; ARCHIVED chỉ đọc. Nguồn thiếu cấu hình sổ điểm phải xử lý trước khi đóng môn, khi quyền cấu hình vẫn còn hiệu lực. Kiểm tra cùng khóa với writer học vụ để archive không chạy xuyên qua một lần ghi đang thực hiện. Học kỳ khóa vẫn giữ các quy tắc khóa hiện tại.

Bộ chọn giáo viên và bộ chọn học sinh trong popup phụ huynh tải đủ các trang API tài khoản (100 người/trang, tối đa 4 request song song). Tìm kiếm hiện tại vì vậy dùng đầy đủ danh sách được cấp quyền, không bỏ người thứ 101. Lỗi tải trang bất kỳ không nhận tập dữ liệu một phần là danh sách đầy đủ.

## Danh sách quản trị, hủy bản nháp và import Excel (04/12/2026)

- `GET /course-offerings/page` (chỉ ADMIN, quyền `course_offerings.read`): lọc và phân trang ở server theo `academicYearId`, `termId`, `classId`, `subjectId`, `teacherId`, `status`, `cancelled=true`, `noPrimaryTeacher=true`, `search` (môn, lớp, tên giáo viên, tên hiển thị), `offset`, `limit` (tối đa 500). Trả `{items,total,offset,limit}`, sắp theo năm học mới nhất → học kỳ → lớp → môn.
- `GET /course-offerings` không còn cắt ở 200 dòng; dữ liệu đi kèm (năm, kỳ, lớp, môn, giáo viên, sĩ số) được nạp theo lô thay vì mỗi dòng một lượt truy vấn.
- `POST /course-offerings/:id/cancel` (`course_offerings.lifecycle`, body `{reason?}`): hủy môn đang là bản nháp tạo nhầm. Bảng audit chỉ được ghi thêm nên không xóa dòng; môn chuyển sang `ARCHIVED`, ghi audit `DRAFT_CANCELLED` và trả `cancelled: true`. Từ chối khi đã có chủ đề, bài tập, bài kiểm tra, cột điểm, điểm danh, buổi học online hoặc điểm. Bộ ba học kỳ/lớp/môn vẫn giữ ràng buộc duy nhất, nên không tạo lại đúng bộ ba đó sau khi hủy.
- `GET /course-offerings/import-template` và `POST /course-offerings/import` (multipart `file`, `termId`, `gradebook` JSON tùy chọn; quyền `course_offerings.create`, thêm `course_offerings.assign` khi tệp có cột giáo viên): mỗi dòng `CLASS_CODE`, `SUBJECT_CODE`, `PRIMARY_TEACHER`, `DISPLAY_NAME`, `REGULAR_COLUMNS` tạo một bản nháp kèm phân công và sổ điểm. Mỗi dòng chạy trong savepoint: lỗi nghiệp vụ chỉ bỏ dòng đó và được báo lại, lỗi hạ tầng hủy cả lần import. Tối đa 1.000 dòng, 10 MiB.
- Kiểm chứng: `ESTUDE_TEST_RUN=TestCourseAdministration bash scripts/test-g01.sh`.

`POST /classes/:id/students/bulk` (`classes.assign`, body `{studentIds}`, tối đa 500): thêm nhiều học sinh vào lớp trong một transaction, tất cả hoặc không ai. Học sinh đã thuộc lớp khác trong năm học làm cả lô bị từ chối (409, kèm tên); học sinh đã ở đúng lớp được tính vào `alreadyInClassCount`. API cần deploy trước hoặc cùng lúc với frontend.

## Thao tác hàng loạt và sao chép học kỳ

- `POST /course-offerings/bulk-status` `{action: "open"|"close", courseIds}` (quyền `course_offerings.lifecycle`, tối đa 200 môn). Dùng cùng quy tắc với mở/đóng từng môn; mỗi môn xử lý trong savepoint riêng. Trả `changedCount`, `skippedCount` (không ở trạng thái xuất phát) và `errors`.
- `POST /course-offerings/copy` `{sourceTermId, targetTermId, classId?, copyTeachers}` (quyền `course_offerings.create`, thêm `course_offerings.assign` khi chép giáo viên, tối đa 1000 môn). Hai học kỳ phải cùng năm học; đích đang hoặc sắp diễn ra. Tạo bản nháp, chép cấu hình sổ điểm; bỏ qua môn đã có và bản nháp đã hủy. Không chép nội dung, bài tập, điểm, ghi danh thủ công.
- API cần deploy trước hoặc cùng lúc với frontend.

## Khối lớp

Danh mục khối nằm ở bảng `grade_levels` của từng trường (migration tenant `032`), có sẵn Khối 10, 11, 12; quản trị trường thêm, sửa, xóa mềm. `GET/POST /grade-levels`, `PATCH/DELETE /grade-levels/:id` (quyền theo `classes.*`; không xóa khối đang có lớp). `school_classes.grade_level_id` để trống cho lớp có sẵn. `POST/PATCH /classes` nhận `gradeLevelId` (bỏ qua thì giữ nguyên, UUID rỗng thì xóa); `GET /course-offerings/page` lọc theo `gradeLevelId`. Cần chạy migration và deploy API trước frontend.

## Chuyển lớp giữa năm

`POST /classes/:id/students/:studentId/transfer` `{targetClassId, reason?}` (quyền `classes.assign`, ADMIN). Cùng năm học chưa kết thúc, một transaction: đóng ghi danh lớp cũ, mở ghi danh lớp mới, đồng bộ danh sách môn và ghi `class_student_transfers` (chỉ thêm, migration tenant `033`). Bị từ chối (409) nếu còn điểm học kỳ hoặc nhận xét chưa công bố ở lớp cũ. Điểm và nhận xét đã công bố được chép sang môn cùng môn, cùng học kỳ, cùng hình thức đánh giá và số cột (kể cả môn đã kết thúc; không chép vào môn nháp, lưu trữ hoặc học kỳ khóa); phần không khớp trả trong `skipped`. `dryRun: true` kiểm tra và báo kết quả rồi hoàn tác. Bản ở lớp cũ giữ nguyên; kết quả tự học, bài làm không chuyển; bài đã giao ở lớp mới không tự giao thêm. API cần deploy trước frontend.


## Lên lớp theo lịch hẹn

Quyền: ADMIN có `academic.create`, `classes.create`, `classes.assign`. Mỗi năm học nguồn chỉ lên lớp một lần (migration tenant `034`, bảng `year_promotions`).

- `POST /year-promotions/preview` `{sourceYearId, name?, startsAt?, endsAt?, terms?}`: chạy đúng các bước thật rồi hoàn tác. Trường bỏ trống lấy theo năm nguồn cộng một năm; kế hoạch đã điền trả trong `plan`.
- `POST /year-promotions` cùng các trường trên và `runAt` (RFC3339, từ hiện tại trở đi). Đặt lại sẽ thay lịch đang chờ.
- `GET /year-promotions`, `DELETE /year-promotions/:id` (chỉ lịch đang chờ).

Tiến trình `scheduler` kiểm tra mỗi 30 giây và chạy lịch đến hạn trong một transaction: tạo năm học (trạng thái sắp diễn ra) và hai học kỳ, hoặc dùng năm cùng tên đã chuẩn bị sẵn; tạo lớp ở khối kế tiếp theo thứ tự trong danh mục (`10A1` → `11A1`); xếp mọi học sinh đang hoạt động vào lớp mới. Không xét điểm, không có lưu ban. Khối cuối không được xếp lớp; lớp chưa gán khối hoặc ngừng hoạt động bị bỏ qua và được báo lại. Dữ liệu năm cũ giữ nguyên. Không tự tạo môn học, không phân công chủ nhiệm, không kích hoạt năm mới, không tạo lớp đầu cấp. Lỗi nghiệp vụ đánh dấu lịch `FAILED` kèm lý do; lỗi hạ tầng giữ lịch để chạy lại. Deploy backend gồm cả `scheduler` trước frontend.

## Công cụ quản trị: hàng loạt, Excel, nhật ký, thống kê phân công, khôi phục

Chỉ tài khoản ADMIN. Không cần migration mới.

- `POST /users/bulk`: `{ids, action: "status"|"password", status?, newPassword?, confirmNewPassword?}`, tối đa 100 tài khoản. Từng tài khoản được xử lý và ghi nhật ký như thao tác đơn lẻ; tài khoản bị từ chối trả về trong `errors`.
- `GET /classes/import-template`, `POST /classes/import` (`file`, `academicYearId`): trang `LOP` và `HOC_SINH`. Lớp đã có được giữ nguyên (chỉ gán chủ nhiệm nếu chưa có); import lại cùng tệp không tạo trùng.
- `GET /course-offerings/teacher-import-template`, `POST /course-offerings/import-teachers` (`file`, `termId`): trang `PHAN_CONG`, chỉ cho môn đã tạo; mỗi dòng áp dụng trọn vẹn hoặc không.
- `GET /classes/export` (`academicYearId`, `gradeLevelId`), `GET /course-offerings/export` (cùng bộ lọc với `/course-offerings/page`).
- `GET /activity-log` (`source`, `search`, `from`, `to`, `offset`, `limit`≤200): gộp các bảng audit, quyền `system_settings.read`.
- `GET /teacher-loads?termId`: `assignments` là số phân công lớp–môn khác nhau; `classes`, `subjects` là số lớp và môn khác nhau; `reviewCourses` đếm các phân công cũ có nhiều giáo viên hoặc vai trò khác PRIMARY_TEACHER. Giữ `primaryCourses`/`coCourses` cho client cũ. Hệ thống không quản lý số tiết.
- `GET /academic-trash`, `POST /academic-years|terms|classes/:id/restore`: năm học và học kỳ trở lại trạng thái sắp diễn ra; khôi phục năm kèm các học kỳ bị xóa cùng lúc.

## Một lớp–môn, một giáo viên (14/12/2026)

Quy tắc áp dụng trong một học kỳ cho Môn học theo lớp. Không có vai trò đồng giảng
trong form tạo/sửa. `teachers` khi gửi API chỉ gồm tối đa một phần tử với
`role=PRIMARY_TEACHER`; bản nháp được phép chưa phân công. Môn bắt đầu hoặc đang
ở trạng thái OPEN phải có đúng một giáo viên phụ trách. Các thao tác chạy dưới
academic write gate nên các request đồng thời không thể gán thêm giáo viên.

- Tạo, chỉnh cấu hình và endpoint gán giáo viên từ chối CO_TEACHER hoặc danh sách
  nhiều giáo viên. Thay giáo viên vẫn kết thúc interval cũ và tạo interval mới.
- Không tự sửa dữ liệu lịch sử. Form sửa có cảnh báo và yêu cầu chọn rõ một người
  khi phát hiện phân công cũ; chỉ Xác nhận mới kết thúc các phân công còn lại.
  Endpoint thay giáo viên đơn và Excel import báo lỗi khi gặp nhiều phân công cũ,
  hướng dẫn mở form sửa. Không suy đoán giáo viên cần giữ.
- Template Excel mới chỉ có PRIMARY_TEACHER. Template cũ có CO_TEACHERS vẫn đọc
  được nếu để trống; dòng có dữ liệu ở cột này bị từ chối nguyên tử và báo lỗi.
- File xuất môn học theo lớp dùng một cột **Giáo viên phụ trách**, không còn cột
  Đồng giảng. Phân công cũ nhiều người hoặc chỉ có vai trò đồng giảng hiển thị
  **Cần rà soát phân công**; xuất file không tự sửa hoặc chọn giáo viên thay thế.
- Sao chép kèm giáo viên từ nguồn có phân công cũ nhiều người/đồng giảng báo lỗi
  cho môn đó, không tự chọn một người. Sao chép không kèm giáo viên vẫn tạo nháp.
- Không thay schema, migration hoặc quyền đọc lịch sử; interval và RLS giữ nguyên.

Màn `/admin/teacher-loads` có ba bộ lọc qua số liệu tổng: tổng giáo viên, đã phân
công, chưa phân công; cảnh báo và bộ lọc riêng cho dữ liệu cần rà soát. Tìm kiếm,
sắp xếp và phân trang thực hiện trên toàn bộ dữ liệu kỳ được API trả về. Desktop
hiển thị bảng, mobile hiển thị thẻ có số phân công/lớp/môn và trạng thái bằng chữ.
Nút Xem tải danh sách môn thật qua bộ lọc teacherId/termId; Điều chỉnh phân công
mở màn quản lý với cùng bộ lọc. Giao diện mới tương thích tạm với API cũ qua
primaryCourses + coCourses; để phát hiện đầy đủ người phụ trách chính có đồng
giảng cũ, triển khai backend mới trước frontend.

Xác minh local: `make check`, `go build ./cmd/...`, integration PostgreSQL/Redis
fixture riêng cho CourseAdministration, CourseWorkspace, SubjectLifecycle và
OnlineSessions; không tạo/chỉnh dữ liệu production. Frontend: typecheck, lint,
build, test toàn bộ và Chrome với fixture component/CSS thật ở 1440/390/320px.
Ảnh kiểm tra ở `../output/teacher-assignment-ux/` của workspace chung. Các ảnh
là dữ liệu mẫu, không phải tài khoản học sinh/giáo viên thật.
