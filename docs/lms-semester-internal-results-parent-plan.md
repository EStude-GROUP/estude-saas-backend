# Kế hoạch cập nhật năm học, học kỳ, kết quả nội bộ LMS và phụ huynh

Ngày: 13/10/2026. Trạng thái: phân tích và đề xuất, chưa triển khai.

Người dùng đã chọn **bảng kết quả nội bộ LMS** trong trao đổi hiện tại. Kế hoạch này dựa trên mã nguồn backend/frontend tại workspace, không phải kiểm toán dữ liệu đang chạy. Chỉ chạy unit test cục bộ; chưa đọc hoặc ghi DB, chạy migration, thay đổi runtime flags hay triển khai ứng dụng.

## 1. Kết quả rà soát

| Phần | Đã có | Vấn đề cần cập nhật |
| --- | --- | --- |
| Năm học | AcademicYear, trạng thái UPCOMING/ACTIVE/COMPLETED, lớp theo năm | Tạo năm tự chia đôi thời gian để sinh HK1/HK2; kích hoạt năm mới có thể tự kết thúc năm đang ACTIVE |
| Học kỳ | Term, thứ tự 1/2, kiểm tra ngày nằm trong năm và không chồng lấn, COMPLETED/LOCKED | `isActive` đang đúng cho cả UPCOMING; truy vấn dashboard dùng `isActive` nên có thể chọn kỳ chưa bắt đầu hoặc sai năm; chưa phân biệt rõ kết thúc dạy học và khóa điểm |
| Điểm | GradeItem, StudentGrade, snapshot công bố, lịch sử sửa, nguồn EXAM/ASSIGNMENT/MANUAL/LEGACY | Báo cáo vẫn dựa vào TX/GK/CK, số cột theo số tiết, hệ số 1/2/3, cả năm và xếp loại; thiếu mục đích đánh giá nội bộ |
| Báo cáo | GradebookService đọc bản điểm đã công bố | StudentOverviewService tự chọn lượt có raw score cao nhất, dùng `Exam.totalPoints` hiện tại và suy kỳ từ ngày, khác cách sổ điểm đọc snapshot |
| Phụ huynh | Trang riêng từng con, liên kết có trạng thái, năm/lớp/kỳ trong sổ điểm | UI dùng OfficialGradeReport và mô tả như sổ điểm theo quy định; gradebook chấp nhận link thiếu trạng thái còn parent overview yêu cầu ACTIVE |
| Lịch sử | Giữ enrollment cũ, bản điểm công bố và audit | Cần kiểm tra đồng nhất giữa lịch sử enrollment, báo cáo, hoạt động bị archive và chuyển lớp |

Các file trọng tâm:

- `prisma/schema.prisma`: AcademicYear, Term, Gradebook, GradeItem, StudentGrade, ParentStudentLink.
- `src/modules/academic-data/application/services/academic-data.service.ts`.
- `src/modules/academic-data/domain/grade-calculation.ts`, `unified-grade-projection.ts`.
- `src/modules/academic-data/application/services/gradebook.service.ts`, `unified-gradebook.service.ts`.
- `src/modules/users/application/services/student-overview.service.ts`.
- `src/modules/engagement/application/services/engagement.service.ts`.
- Frontend: `components/admin/academic-data-panel.tsx`, `class-gradebook-config.tsx`, `components/teacher/gradebook-panel.tsx`, `unified-grade-items.tsx`, `components/assessment/official-grade-report.tsx`, `components/parent/parent-dashboard.tsx`, `types/gradebook.ts`, `lib/gradebook-api.ts`.

CourseOffering đang được bảo lưu/tạm ngừng theo tài liệu hiện có. Phạm vi đợt này dùng **Lớp + Môn + Học kỳ** và giữ nguyên boundary cho nguồn Course-owned. Không cần tiếp tục CourseOffering để làm các thay đổi này.

## 2. Năm học và học kỳ đích

### 2.1. Cấu trúc và ngày tháng

- Năm học có HK1/HK2, thứ tự cố định 1/2. Lớp thuộc đúng một năm học.
- Admin nhập ngày HK1/HK2 ngay khi tạo năm; có thể dùng gợi ý nhưng phải xác nhận. Không chia đôi thời gian năm học thành lịch chính thức mặc định.
- Hai kỳ nằm trong năm, không chồng lấn, HK1 đứng trước HK2. Cho phép khoảng nghỉ giữa hai kỳ.
- Nhập ngày theo Asia/Ho_Chi_Minh. Backend chuẩn hóa khoảng thời gian với mốc kết thúc loại trừ để không mất dữ liệu trong ngày cuối kỳ. Chuyển đổi trường endsAt cũ phải dựa vào quy ước đã dùng trong dữ liệu, không tự cộng một ngày cho tất cả.
- Unique logic: một kỳ thứ tự 1 và một kỳ thứ tự 2 trong mỗi năm, kể cả khi tên hiển thị đổi. Cần xử lý soft-delete khi thiết kế index.
- Có tối đa một năm ACTIVE và tối đa một học kỳ ACTIVE trong năm đó. Thay đổi trạng thái có transaction/concurrency guard; chỉ kiểm tra trước khi ghi là chưa đủ.
- Năm/học kỳ mặc định của dashboard lấy theo status ACTIVE và liên kết cha–con đúng năm; không lấy bản ghi `isActive: true` bất kỳ. Không có kỳ ACTIVE thì trả rõ trạng thái, không suy kỳ hiện tại từ một kỳ UPCOMING.

### 2.2. Vòng đời đề xuất

| Trạng thái học kỳ | Cấu hình/lập kế hoạch | Học sinh mở lượt mới | Giáo viên chấm/công bố | Người học/phụ huynh xem lịch sử |
| --- | --- | --- | --- | --- |
| UPCOMING | Có | Không | Không ghi điểm thật | Có thể xem ngữ cảnh đã công khai |
| ACTIVE | Có trong giới hạn dữ liệu đã phát sinh | Có theo lịch và quyền | Có | Có |
| COMPLETED | Không tạo nghĩa vụ học mới | Không | Có, chỉ xử lý bài/lượt đã phát sinh | Có |
| LOCKED | Không | Không | Không | Có |

COMPLETED nghĩa là kết thúc hoạt động học; LOCKED nghĩa là chốt kết quả. Đây là thay đổi so với code hiện tại đang chặn ghi ở cả hai trạng thái. Phải tách guard mở bài/lượt làm khỏi guard chấm/công bố, đồng thời cập nhật Assignment, Exam, Gradebook, Calendar và ngoại lệ lịch cá nhân.

- Chuyển ACTIVE sang COMPLETED yêu cầu kết thúc/đóng các lịch nhận bài, lượt đang làm và ngoại lệ thi bù; không bắt buộc đã trả tất cả điểm.
- Chuyển COMPLETED sang LOCKED yêu cầu hết bài cần chấm, điểm sửa nháp, nhận xét chưa công bố và các nghĩa vụ chưa xử lý. Bài không nộp được ghi trạng thái thiếu bài/miễn hợp lệ, không tự sinh điểm 0.
- Màn kiểm tra trước khi kết thúc/khóa trả danh sách việc còn lại và liên kết xử lý, không chỉ thông báo lỗi chung.
- HK2 có thể ACTIVE khi HK1 COMPLETED nhưng đang chấm nốt; chỉ một kỳ ACTIVE.
- Kích hoạt năm mới không tự kết thúc năm cũ. Admin thực hiện đóng/khóa năm cũ trước; hành động kích hoạt trả lý do nếu chưa đủ điều kiện.
- Năm chỉ COMPLETED khi hai kỳ LOCKED và công việc liên quan đã được xử lý. Không tự đóng Course OPEN bảo lưu.
- Bản đầu chưa mở khóa hoặc mở lại kỳ đã kết thúc. Nếu cần sửa sau khóa, bổ sung quy trình admin riêng có lý do và audit, không dùng sửa status tùy ý.
- Không chuyển năm của lớp/kỳ hoặc chuyển kỳ của hoạt động đã phát sinh kết quả. Sửa lịch sau khi có hoạt động phải kiểm tra các lịch liên quan; lịch thay đổi không tự chuyển điểm sang kỳ khác.

## 3. Điểm nội bộ theo học kỳ

### 3.1. Tách nguồn điểm và mục đích

Giữ `sourceType` hiện có để biết điểm đến từ bài kiểm tra, bài tập hay nhập thủ công. Thêm `assessmentPurpose` cho ngữ cảnh giao bài/GradeItem:

- `REGULAR`: đánh giá nội bộ tính vào trung bình bài đánh giá.
- `PRACTICE`: luyện tập, thống kê riêng.
- `MOCK_MIDTERM`, `MOCK_FINAL`: thi thử, thống kê riêng.
- `LEGACY_REVIEW`: dữ liệu cũ chưa xác định mục đích, không tự tính vào trung bình mới.

AI hay giáo viên tạo câu hỏi không quyết định mục đích bài. Giáo viên có thể giao cả luyện tập lẫn thi thử. Bài tự luyện cá nhân/Study Coach vẫn ở luồng riêng, không biến thành GradeItem tính điểm lớp.

- Mục đích, chính sách chọn lượt và việc tính trung bình được xác định trước khi công bố/giao bài, có snapshot trên GradeItem. Sau khi phát sinh bài làm không cho sửa âm thầm.
- Với hoạt động hiện hữu, ngữ cảnh lớp/môn/kỳ đã ở Exam hoặc Assignment nên bổ sung tại đó. Chưa cần tạo lớp trừu tượng mới để chia một đề cho nhiều lớp trong đợt này.
- Tạo GradeItem một lần cho mỗi nguồn; retry đồng bộ không tạo cột hoặc audit trùng. Thi bù giữ liên kết vào cột của bài gốc theo cơ chế hiện có.
- Bảng kết quả lớp–môn–kỳ được tạo/cấu hình nhẹ, không bắt khai số tiết, số cột TX/GK/CK để xem điểm hoạt động mới.
- Bảng legacy không tự đổi ý nghĩa. Có thể giữ cấu hình cũ cho lịch sử; bảng mới có mode/policyVersion đánh giá nội bộ và không gọi công thức legacy.

### 3.2. Chính sách nhiều lượt làm

Đề xuất mặc định `HIGHEST_FINALIZED` để phù hợp luồng exam hiện có; thêm FIRST_FINALIZED/LATEST_FINALIZED khi thực hiện cả backend lẫn UI và các nguồn liên quan. Lượt chưa chấm hoàn tất không được chọn.

- So sánh tỷ lệ điểm trên thang snapshot của từng lượt, không so raw score giữa hai thang khác nhau.
- Một học sinh, một hoạt động, một điểm đại diện trong trung bình; số lượt làm không tăng trọng số hoạt động đó.
- Lưu sourceAttemptId, chính sách và phiên bản. Chấm lại/thi bù tính lại lựa chọn nhưng chỉ đổi bản phụ huynh thấy khi giáo viên công bố lại.
- Thống nhất chính sách cho Exam và Assignment; không để một nguồn lấy lượt cuối còn nguồn kia lấy lượt cao nhất ngoài cấu hình.

### 3.3. Công thức và trạng thái

Đối với nhóm REGULAR, mỗi hoạt động có trọng số 1:

`điểm chuẩn hóa = publishedRawScore / maxScoreSnapshot × 10`

`trung bình nội bộ = tổng điểm chuẩn hóa hợp lệ / số hoạt động có điểm hợp lệ`

- Chỉ dùng điểm đã công bố, chấm hoàn tất, đúng lớp/môn/kỳ và thuộc tập hoạt động tính kết quả.
- Điểm 0 là hợp lệ. Null/NOT_GRADED/MISSING/EXCUSED không bị đổi thành 0.
- Môn nhận xét hiển thị từng Đạt/Chưa đạt và thống kê số lượng; không quy đổi thành điểm số hoặc tự xếp loại.
- Giữ độ chính xác khi chuẩn hóa và cộng; làm tròn một chữ số ở kết quả hiển thị cuối. Không làm tròn từng bước rồi cộng.
- Không có điểm hợp lệ: average null, UI hiển thị chưa có kết quả được công bố.
- Hiển thị trung bình kèm độ phủ, ví dụ: 7,0/10, đã công bố 3/5 bài. Không gọi là điểm tổng kết học kỳ.
- Ví dụ: REGULAR 8, 7, 6 tạo average 7,0; hai thi thử 7,5 và 8 không tham gia. Thêm một REGULAR chưa làm thì average vẫn 7,0, còn hoàn thành thay đổi.
- Năm học là phạm vi lọc/tổng hợp lịch sử; bản đầu hiển thị HK1/HK2 riêng, không lấy hệ số HK2 = 2 và không xếp loại học lực.

### 3.4. Hoàn thành và hoạt động bị ẩn

- Tỷ lệ hoàn thành dựa trên snapshot người được giao bài, ngoại lệ miễn và quy tắc hoàn thành của hoạt động hiện có. Trắc nghiệm có thể cần FINALIZED; bài tập dùng completionRule đã cấu hình. Tách hoàn thành/nộp khỏi công bố điểm.
- Mẫu số chỉ gồm hoạt động áp dụng cho học sinh; học sinh vào lớp sau không tự mang mọi nghĩa vụ cũ.
- Không có hoạt động áp dụng thì tỷ lệ null, không mặc định 0% hoặc 100%.
- Chuyển lớp giữ lịch sử từng lớp. Bản đầu tổng hợp theo lớp/môn/kỳ và cho chọn lớp; không tự gộp điểm hai lớp thành một sổ.
- Archive nội dung không xóa lịch sử điểm hoặc tự đổi average. Nếu loại một hoạt động khỏi tính kết quả cần trạng thái loại riêng, lý do, audit và công bố thay đổi phù hợp.

### 3.5. Một nguồn kết quả cho các màn hình

Tạo service/domain tính kết quả nội bộ dùng chung cho report, tổng quan học sinh, phụ huynh và giáo viên. Học sinh/phụ huynh dùng snapshot đã công bố; giáo viên có thể xem draft trong màn chấm riêng và thấy rõ chế độ.

Điểm cần sửa cụ thể trong StudentOverviewService:

- Dùng termId nguồn đã xác nhận; không suy từ ngày làm hoặc lịch thi.
- Dùng snapshot điểm/thang điểm và chính sách chọn lượt đã công bố.
- Không sử dụng điểm PARTIAL, điểm nháp hoặc showScoreImmediately làm điều kiện duy nhất cho kết quả học kỳ.
- Loại bỏ phép lấy raw score cao nhất và dùng totalPoints hiện tại để tính lại lịch sử.
- Dữ liệu cũ thiếu ngữ cảnh trả về nhóm chưa phân loại/ngoại lệ, không tự gán kỳ hiện tại.

## 4. Phụ huynh xem kết quả

Luồng UI: **Chọn con → Năm học → Học kỳ → Lớp/môn → Chi tiết từng hoạt động**.

Một môn hiển thị trung bình REGULAR, số bài áp dụng/đã hoàn thành/đã công bố, danh sách điểm và nhận xét công bố; nhóm luyện tập/thi thử xuất hiện riêng khi có dữ liệu phù hợp. Giao diện ghi rõ đây là kết quả nội bộ LMS.

Quyền và công bố:

- Mỗi API kiểm tra quan hệ parent–student đang ACTIVE; không dựa vào danh sách con đã cache trên frontend.
- PENDING/REJECTED/REVOKED từ chối. Link thiếu status là dữ liệu legacy cần rà soát, không tự diễn giải thành ACTIVE trong đường đọc mới.
- DTO chỉ gửi snapshot công bố và nhận xét công bố. Không trả raw draft, đáp án chưa công khai hoặc thông tin học sinh khác để frontend tự ẩn.
- Sửa điểm thành draft vẫn giữ snapshot công bố cũ cho phụ huynh. Công bố lại mới thay điểm và average; thông báo phát ra sau commit.
- Nếu cần nhận xét tổng môn, bổ sung draft/published snapshot; GradebookStudentComment hiện không có vòng công bố riêng. Không đưa nhận xét nội bộ chưa duyệt vào report.
- Liên kết đang ACTIVE cho phép xem lịch sử đã công bố của con qua các năm/lớp. Rời lớp không làm mất quyền lịch sử; thu hồi liên kết chặn lần đọc tiếp theo và các đường tải file/thông báo tương ứng.
- Chuyển con reset dữ liệu và bộ lọc, hủy/bỏ qua request cũ; không hiển thị tạm điểm của con trước.
- Không có năm/kỳ ACTIVE trong dữ liệu con thì chọn kỳ gần nhất có kết quả và ghi rõ lịch sử; không mượn năm/kỳ hiện tại của nhà trường nếu con không thuộc đó.
- Đổi năm phải reset lớp/kỳ/môn theo tập lựa chọn hợp lệ. API xác thực tất cả bộ lọc, không chỉ studentId.

Có thể mở rộng endpoint hiện có với query `academicYearId`, `termId`, `classId`, `subjectId` và DTO internal-results mới. Không đưa toàn bộ lịch sử vào mọi request; phân trang danh sách hoạt động và trả metadata bộ lọc riêng.

Thống kê luyện tập AI theo chủ đề và lộ trình ôn tập chi tiết là giai đoạn sau, không phải điều kiện nghiệm thu ba nghiệp vụ người dùng đang yêu cầu.

## 5. Kế hoạch triển khai

| Bước | Công việc | Đầu ra / điều kiện hoàn thành |
| --- | --- | --- |
| 1. Đặc tả và audit | Chốt vòng đời, policy, DTO; kiểm tra index và dữ liệu legacy bằng audit chỉ đọc khi triển khai | Danh sách invariant, mapping có bằng chứng, ngoại lệ; không đoán mục đích hoặc trạng thái link |
| 2. Calendar | Ngày HK1/HK2, chuẩn hóa status/current context; tách kết thúc hoạt động/khóa điểm; cập nhật guards trên nguồn liên quan | Không thể mở lượt mới ở UPCOMING/COMPLETED/LOCKED; COMPLETED chấm bài cũ; LOCKED không sửa; chuyển năm không tự đóng dữ liệu |
| 3. Điểm nội bộ | Thêm purpose/policy version/snapshot; refactor phép tính dùng chung; đồng bộ Exam/Assignment/Manual; làm nhẹ cấu hình bảng mới | Điểm/tổng quan cùng một kết quả; tính một đại diện mỗi hoạt động; không dùng TX/GK/CK/xếp loại ở mode mới |
| 4. Phụ huynh và UI | Bộ lọc con/năm/kỳ/lớp/môn, DTO công bố, guard link chung, nhận xét và thông báo, cập nhật Teacher/Admin/Student liên quan | Phụ huynh chỉ thấy điểm đã công bố của đúng con; điểm vẫn xem được sau chuyển lớp/đổi năm |
| 5. Chuyển dữ liệu và nghiệm thu | Script audit/dry-run/apply/verify idempotent; kiểm thử fixture riêng; nghiệm thu nhiều vai trò | Không mất điểm nguồn; mapping sai/thiếu được giữ ngoại lệ; rollback có thể khôi phục; các luồng chính đạt |

Làm lần lượt bước 1 → 2 → 3 → 4 → 5. Có thể chuẩn bị UI theo DTO trong bước 3 nhưng chỉ nghiệm thu khi API dùng đúng nguồn công bố. Chưa đưa ước lượng ngày vì khối lượng migration phụ thuộc audit dữ liệu thực tế.

### Chuyển dữ liệu

- MongoDB/Prisma: chuẩn bị script có dry-run, checkpoint, backup và kiểm tra index; không coi `db push` là migration nghiệp vụ.
- Kiểm tra năm/kỳ/status/isActive, điểm thiếu term/maxScore snapshot, purpose chưa rõ, liên kết thiếu status, Gradebook/GradeItem chưa khớp ngữ cảnh và dữ liệu legacy chưa công bố.
- Không tự gán mọi EXAM là REGULAR; không suy mục đích từ tên đề. Slot mapping cũ chỉ là bằng chứng cần review, không tự đổi ý nghĩa chính thức thành nội bộ.
- Không tự công bố điểm cũ, tạo snapshot maxScore từ thang điểm hiện tại, hoặc duyệt link legacy thiếu bằng chứng.
- Bảo toàn StudentGradeRecord/GradeSlotMapping và nguồn ExamAttempt/Submission để đối chiếu lịch sử; code mới sử dụng mode rõ ràng, không fallback legacy rồi tính nhầm vào average mới.
- Script chạy lại không tạo dòng/điểm/audit trùng. Kiểm tra nguồn trước/sau, orphan, duplicate, context, phạm vi công bố và average trên bộ dữ liệu mẫu đối chiếu.

## 6. Kiểm thử cần bổ sung khi triển khai

1. Một năm và một kỳ ACTIVE; hai yêu cầu kích hoạt đồng thời không tạo hai current context.
2. Ngày đầu/cuối kỳ theo múi giờ, khoảng nghỉ, ngày chồng lấn và kỳ ngoài năm.
3. UPCOMING chỉ chuẩn bị; COMPLETED không mở lượt mới nhưng chấm bài cũ; LOCKED chặn ghi kể cả request đang chạy khi khóa.
4. Khóa kỳ báo đúng các việc tồn; đổi năm không tự kết thúc năm chưa đủ điều kiện.
5. Điểm 0 khác null; partial/draft/missing/excused không tham gia average; độ phủ vẫn đúng.
6. Ba REGULAR 8/7/6 → 7,0; luyện tập và thi thử không làm đổi average.
7. Một bài nhiều lượt với thang khác nhau vẫn chọn đúng; thi bù/chấm lại không tạo thêm trọng số.
8. Nháp 7 → công bố 7 → sửa nháp 8 vẫn thấy 7 → công bố lại thấy 8 ở mọi màn.
9. termId xác nhận ưu tiên hơn ngày thi; đổi lịch không chuyển điểm; nguồn thiếu term không tự gán.
10. Parent ACTIVE đọc đúng con; PENDING/REJECTED/REVOKED/null từ chối; đổi URL/studentId hoặc tải file không vượt quyền.
11. Hai con cùng lớp, request trả khác thứ tự, đổi bộ lọc nhanh không lẫn điểm/nhận xét/thông báo.
12. Chuyển lớp, năm mới và archive nội dung vẫn giữ lịch sử; loại khỏi average cần thao tác riêng có audit.
13. Legacy vẫn xem được theo ý nghĩa cũ, không trộn vào trung bình nội bộ; script migration idempotent.
14. DTO parent/student không có draft ngay trong payload; không chỉ kiểm tra chữ trên UI.

Kiểm thử baseline trước triển khai ngày 13/10/2026: **5 suites, 67 tests đạt**, gồm grade-calculation, unified-grade-projection, academic-calendar, gradebook.service và unified-gradebook.service.

Sau triển khai: **101 suites, 1.127 tests backend đạt**, kiểm thử tích hợp HTTP/MongoDB đạt, **33 tests frontend liên quan đạt**, build backend/frontend đạt. Chưa nghiệm thu đăng nhập JWT và thao tác trình duyệt thật với đủ các vai trò. Xem [báo cáo triển khai](ket-qua-trien-khai-hoc-ky-diem-va-phu-huynh.md) để biết kết quả audit, phạm vi kiểm thử và dữ liệu cần quản trị viên xác nhận.
