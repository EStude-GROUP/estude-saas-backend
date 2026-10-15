# LMS — khép cổng học kỳ và tách quyền học/lịch sử

Follow-up 03/10/2026: đã sửa Exam vượt deadline khi chờ khóa, Attendance version từ tab cũ và mapper xung đột transaction. Xem [báo cáo kiểm chứng đồng thời](lms-exam-attendance-concurrency-verification.md): 74 suites/931 backend tests và 57 Web tests đạt; Mongo/HTTP/browser concurrency chưa chạy.

Ngày 03/10/2026. Triển khai theo [chính sách đã chốt](lms-access-withdrawal-and-history-policy.md), trên các luồng Class + Subject hiện hành. Không sửa schema, `.env`, DB/S3, migration/backfill hoặc bật hai CourseOffering flags. Không suy mapping legacy và không gọi đây là CourseOffering đã cutover.

## 1. Cổng đóng học kỳ/năm học

`AcademicDataService` dùng `assertAcademicWorkSettled` trong khóa/kết thúc Term, xóa Term, kết thúc Year và tự kết thúc năm cũ khi kích hoạt năm mới. Kiểm tra nằm trong transaction sau ghi khóa chung trên Term/Year, không chỉ count ngoài transaction.

| Nguồn | Điều kiện từ chối đóng |
| --- | --- |
| Exam | Lượt IN_PROGRESS; bài đã nộp chưa FINALIZED; kết quả chưa trả; nhận xét DRAFT; lịch chung/lịch thi riêng chưa kết thúc hoặc chưa có hạn rõ ràng |
| Assignment | Bài nộp chưa RETURNED, kể cả nguồn đã ẩn/lưu trữ/xóa; recipient còn quyền, còn lượt và cửa sổ nhận bài/lịch riêng chưa kết thúc; cho nộp trễ nhưng không có cutoff hữu hạn |
| Attendance | Buổi DRAFT/OPEN hoặc đã mở lại nhưng chưa FINALIZED |
| GradeItem/StudentGrade | Điểm/kết quả chưa công khai, snapshot công khai thiếu hoặc điều chỉnh đang chờ trả; kể cả GradeItem lưu trữ |

Không bắt người đã rời lớp, được miễn hoặc hết số lượt phải làm hoạt động mới để đóng học kỳ. Tuy nhiên, bài đã nộp vẫn phải được chấm/trả. Khóa cả năm kiểm thêm nguồn theo lớp/năm, không tự gán Term cho legacy thiếu context. Các lịch Exam vẫn được kiểm bảo thủ: cần đóng lịch rõ ràng, không coi việc ẩn nguồn là hủy lịch.

Các ghi Exam Start/save/submit/timeout, chấm/trả điểm nguồn, nhận xét và Attendance create/open/save/finalize/reopen cạnh tranh trên Term; boundary ghi học vụ dùng cả Year/Term. Assignment đã có khóa Term/Year và giữ cơ chế này. `P2034` ở boundary trả xung đột có thể tải lại, không tự mở khóa. Không dùng ngoại lệ hoàn tất để ghi qua Term LOCKED/COMPLETED hay Year COMPLETED.

## 2. Ba quyền khác nhau

| Tình huống | Học mới | Tiếp tục Exam | Lịch sử |
| --- | --- | --- | --- |
| Còn enrollment/phân công/context, nguồn và cấp cha đang mở | Theo lịch và số lượt | Lượt hiện hành còn hạn | Bằng chứng cá nhân |
| Đã rời lớp hoặc nguồn/cấp cha tạm ẩn | Không | Chỉ đúng attempt có hạn server, `autoSubmitEligible` và snapshot chấm hợp lệ; không kéo dài hạn | Không phụ thuộc nguồn còn published; không lấy câu hỏi/hướng dẫn hiện tại thay snapshot |
| Ghi danh lại | Không tự phục hồi audience snapshot cũ | Không reset lượt cũ | Giữ evidence; giao bổ sung có audit mới phục hồi quyền mới |
| Term/Year khóa; source Exam lưu trữ/xóa | Không ghi | Không ghi; lượt legacy kẹt cần rà soát | Vẫn đọc owned evidence; không autoscore xuyên khóa |

`currentExamLearning` được dùng trong list/detail/Start và Calendar, xét active enrollment, audience/grant, phân công, visibility của Lesson/Topic và học vụ. Start kiểm lại trong transaction và ghi cùng enrollment/phân công/cấp cha để cạnh tranh với rời lớp/ẩn. Recipient chỉ chứng minh được giao, không thay active membership.

Save/submit dùng quyền theo attempt đã cấp, không gọi Start hay yêu cầu mở lại cây Lesson. Kiểm lại Term/Year trong transaction; CAS theo revision hoặc timestamp của chính phiên bản đã chấm, tránh chốt điểm từ câu trả lời cũ sau autosave đồng thời. Payload đáp án đến sau hạn không được nhận. Lượt legacy thiếu snapshot/expiry không được tự cấp quyền sau withdrawal; nếu vẫn có quyền học hiện tại thì giữ đường xử lý legacy hiện hữu.

Đọc lịch sử không lấy current question bank khi mất quyền học; điểm nháp không được mở bằng quyền history. Điểm/nhận xét/đáp án vẫn theo chính sách công khai tương ứng. Lượt quá hạn nhưng đã nằm trong phạm vi khóa/lưu trữ được trả về ở trạng thái `reviewRequired`, không sửa dữ liệu để làm cho GET thành công.

## 3. Assignment, Attendance và UI

- Assignment chưa có server draft/WIP: mở trang hoặc upload chưa phải bài đã bắt đầu. Sau rời lớp/ẩn không nộp mới/nộp lại; bài đã nộp, file đã niêm phong và kết quả đã trả vẫn có đường own-history.
- History recipient chưa nộp chỉ hiện metadata, không mở hướng dẫn hiện tại. Nhãn `NO_CURRENT_ACCESS` không suy thành thiếu bài/điểm 0. Teacher giữ audience snapshot, nhưng tách recipient không còn quyền khỏi nghĩa vụ mới. Nếu enrollment cũ còn mốc `deletedAt` chứng minh bài đã đóng trước withdrawal thì giữ MISSING lịch sử; không suy thời điểm từ `updatedAt`. Legacy rejoin ghi đè interval đã mất không được tái dựng theo phỏng đoán; grade/submission/audit có thật không bị xóa.
- Giao bổ sung Assignment/Exam cập nhật enrollment của grant; so `joinedAt` với thời điểm giao/grant để chặn việc tái sử dụng ID enrollment làm sống lại audience cũ. Không reset attempt count.
- Archive Exam/Assignment/Topic/Lesson kiểm công việc chấm/trả còn tồn tại, không chỉ status của thẻ nội dung. Tạm ẩn không bị đổi thành hủy lượt.
- Attendance tiếp tục dùng snapshot recipient và Session CAS; thêm Year/Term/phân công write boundary. Buổi mở lại xuất hiện “Đang rà soát” trong own-history nhưng không lấy mark/note chưa chốt. Không thêm giá trị UNDER_REVIEW vào enum ghi dấu điểm danh; đây chỉ là projection đọc.
- Calendar bỏ deadline chưa bắt đầu sau mất quyền; lượt Exam có bằng chứng tiếp tục dùng hạn đã cấp và link trực tiếp attempt. Không cấp `canStart` chỉ từ recipient hoặc ngày mở. Web cũng dựa `canStart`/`canResume`, khóa input khi chỉ còn history/review.
- Giáo viên hiện được trả nhận xét cho bài làm có thật sau học sinh rời lớp, khi còn phân công và Term/Year cho ghi. Không yêu cầu tái ghi danh để trả kết quả.

## 4. Kiểm chứng

- Backend full unit: **72 suites / 905 tests PASS** (baseline trước lượt này 70/839). Hai suite mới kiểm closure toàn phân hệ và quyền học/continuation; regression bổ sung cho Term/Year closure, kết quả/nhận xét sau rời lớp, CAS chốt Exam, history trong Term khóa, Attendance mở lại và Calendar.
- Web **51 component/navigation tests PASS**: 5 test mới cho quyền Start/resume/history, 14 Assignment, 29 Content và 3 parent navigation. Có warning deprecation của `react-test-renderer`, không có test fail.
- Backend build; Web typecheck và Next production build; scoped ESLint các file code/test thay đổi: PASS. Unit/component không thay thế HTTP/Mongo transaction concurrency hoặc browser/device acceptance.
- Không chạy fixture, truy vấn DB/S3 hay ghi shared DB trong lượt này; các kiểm thử đều dùng mocks/local build. Không kiểm chứng số liệu production hiện tại.

## 5. Giới hạn phải giữ rõ

1. CourseOffering chưa cutover: không nối dữ liệu hoặc đổi quyền Course ID trong lượt này; Course-owned legacy paths tiếp tục fail-closed. Close/archive toàn chuỗi theo Course cần mapping và migration riêng đã duyệt.
2. Chưa có Mongo/HTTP race acceptance cho closure–submit–finalize–return, teacher revocation hay parent archive. Shared-document writes và CAS đã có code/unit coverage, không được gọi là đã chứng minh bằng DB thật.
3. ClassEnrollment legacy chỉ có một row cho mỗi cặp lớp–học sinh; rejoin ghi đè interval cũ. Không thể xác minh mọi nghĩa vụ lịch sử thiếu timestamp/audit. Future Attendance roster sau withdrawal chưa có workflow miễn/hủy riêng.
4. Quyền được siết ở API; Mobile/browser thật chưa được nghiệm thu cho thay đổi này. Signed URL đã phát vẫn sống đến expiry, không thu hồi ngay khi ẩn/rời lớp.
5. Các danh sách Exam/Calendar có thêm context checks theo từng nguồn; cần đo tải/pagination trên dữ liệu lớn. Không tự thêm index vào DB để tối ưu.
