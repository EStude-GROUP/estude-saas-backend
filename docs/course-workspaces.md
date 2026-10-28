# Lớp môn học — cập nhật 21/10/2026

Lớp môn học được định danh theo học kỳ, lớp, môn và mã nhóm. Giao diện quản trị tại `/admin/course-offerings`; giáo viên mở từng nhóm từ Môn học được phân công. Bài học, bài tập, đề thi, sổ điểm, tiến độ và điểm danh sử dụng `courseOfferingId` thay vì gộp các nhóm theo lớp/môn.

Giao diện trường dùng tên **Môn học theo lớp**, nút **Thêm môn cho lớp**. Theo cấu hình vận hành hiện tại, không chia nhóm: API client cố định `MAIN` + `CLASS_ROSTER`, áp dụng cho cả lớp và chặn thêm trùng cùng lớp/môn/học kỳ. Mã nhóm không hiển thị trên bảng, thẻ môn học hoặc bộ chọn môn. Các trường và hợp đồng nhóm cũ trong backend vẫn phục vụ tính tương thích của dữ liệu.

Popup thêm gồm năm học, học kỳ, lớp, môn, tên hiển thị tùy chọn, giáo viên chính/đồng giảng và chính sách sổ điểm. `POST /course-offerings` nhận thêm `teachers` và `gradebook` (policy, không nhận scope hoặc revision từ client). Môn học, phân công, sổ điểm, audit và outbox cùng transaction; giáo viên không hợp lệ, thiếu quyền hoặc lỗi sổ điểm làm rollback toàn bộ. Quyền `course_offerings.assign` được kiểm tra khi có giáo viên; `academic.update` được kiểm tra khi tạo sổ điểm. API cũ không truyền hai trường này vẫn tạo bản nháp như trước. Form mới tạo sổ điểm mặc định kết quả nội bộ; môn học vẫn là bản nháp cho đến thao tác bắt đầu giảng dạy.

## Chỉnh sửa và phân công thống nhất

Menu **Phân công giáo viên môn học** được gộp vào **Môn học theo lớp**;
`/admin/subject-assignments` chuyển về `/admin/course-offerings`. Bảng môn học
hiển thị giáo viên chính/đồng giảng, tìm theo giáo viên và lọc theo lớp.
Từ trang Lớp học, lối vào sổ điểm mở danh sách môn của lớp qua `?classId=...`.

Popup chỉnh sửa có các trường dữ liệu, chọn giáo viên chính, danh sách chọn
đồng giảng, cấu hình sổ điểm và chọn trạng thái. Chỉ **Xác nhận** gửi dữ liệu;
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
| Một giáo viên chính; đồng giảng; thay chính nguyên tử | Giữ interval phân công cũ, tạo interval mới; không xóa lịch sử |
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
