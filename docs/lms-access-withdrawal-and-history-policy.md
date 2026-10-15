# LMS — chính sách chung về rời lớp, ẩn nội dung và lịch sử

**Follow-up triển khai 03/10/2026:** cổng học kỳ, quyền Exam/Assignment/Calendar và lịch sử điểm danh đã có thay đổi code/test; xem [báo cáo triển khai và giới hạn](lms-academic-closure-and-learning-access-implementation.md). Các đối chiếu “code hiện tại” phía dưới là snapshot tại lúc chốt chính sách, không thay thế báo cáo mới; CourseOffering vẫn chưa cutover.

Ngày 03/10/2026. **Quyết định thiết kế cho các bước triển khai tiếp theo**, theo yêu cầu chốt chính sách. Lượt này chỉ đọc code và cập nhật tài liệu; không sửa app/API/schema, chạy fixture, ghi DB/S3, bật Course flags hoặc backfill lịch sử. Quy tắc dưới đây không phải tuyên bố hệ thống đã triển khai đầy đủ.

## 1. Quyết định chung

**Ngừng quyền học mới ngay khi mất tư cách tham gia; cho hoàn tất đúng lượt đã bắt đầu hợp lệ trên server, trong hạn đã cấp; giữ lịch sử cá nhân nhưng không mở lại toàn bộ nội dung lớp cũ.**

Tách ba quyền độc lập:

- **Học hiện tại:** xem cây nội dung, mở/tải tài liệu, nhận hoạt động và bắt đầu lượt mới. Cần enrollment active, nguồn đang cho xem, lịch hợp lệ và context học vụ hợp lệ.
- **Hoàn tất lượt đang làm:** ngoại lệ hẹp theo student + activity + attempt cụ thể, có bằng chứng server đã cho bắt đầu trước sự kiện thu hồi. Không phải quyền vào lại Course.
- **Đọc lịch sử:** chỉ bằng chứng thuộc chính người học, kết quả đã trả và snapshot được phép xem. Không cấp quyền ghi, không lấy current roster làm bằng chứng lịch sử.

Recipient snapshot chứng minh **đã được giao**, không chứng minh còn enrollment active hoặc đã bắt đầu làm. Creator, URL cũ và việc từng mở tài liệu cũng không thay thế các quyền trên.

## 2. Ma trận hành vi đã chốt

| Sự kiện | Quyền học mới | Lượt đã bắt đầu hợp lệ | Lịch sử cá nhân |
| --- | --- | --- | --- |
| Rời lớp/rút Course có hiệu lực | Dừng ngay; không bắt đầu/nộp lại lượt mới | Hoàn tất đúng lượt cũ trong hạn ban đầu; không tự gia hạn | Giữ bài làm, kết quả đã trả, điểm danh đã chốt và bằng chứng tiến độ |
| Topic/Lesson/tài liệu tạm ẩn hoặc hết cửa sổ xem | Không mở lại nội dung hoặc bắt đầu hoạt động qua nguồn bị ẩn | Được hoàn tất lượt cũ qua đường truy cập riêng, không duyệt cây nội dung cha | Giữ evidence; không cấp lại URL tài liệu chỉ vì từng xem |
| Assignment/Exam tạm ngừng cho làm mới | Không bắt đầu/nộp lại lượt mới | Tiếp tục lượt cũ, trừ khi có quyết định hủy rõ ràng | Giữ lịch sử; đáp án/điểm vẫn theo chính sách trả kết quả |
| Lưu trữ activity hoặc cấp cha có activity bên dưới | Không hoạt động mới | **Chặn lưu trữ nếu còn lượt đang làm**; phải hoàn tất/hủy có kiểm soát trước | Chỉ đọc lịch sử; không xóa descendants, file hay kết quả |
| Course CLOSED | Không học/khởi tạo hoạt động mới | **Chặn đóng khi còn lượt đang làm**; không cắt ngang bằng việc đổi status | Cho đọc lịch sử; giáo viên còn phân công được xử lý chấm/trả cũ khi Term còn cho ghi |
| Course ARCHIVED | Không học mới | Chỉ lưu trữ sau CLOSED và đã giải quyết công việc chấm/trả cần thiết | Giữ lịch sử; không cấp quyền mở lại toàn bộ Course |
| Term LOCKED/COMPLETED hoặc Year COMPLETED | Không activity/grade/attendance write mới | Phải giải quyết lượt và công việc chưa xong trước khóa; không dùng ngoại lệ hoàn tất để ghi xuyên khóa | Vẫn đọc dữ liệu đã được trả/chốt; không tự mở khóa |
| Tài khoản bị đình chỉ hoặc hủy lượt vì an toàn/gian lận | Dừng mọi quyền tương tác của người bị đình chỉ | **Không hưởng ngoại lệ tiếp tục**; giữ dữ liệu đã lưu, xử lý theo quyết định có audit | Chỉ truy cập khi tài khoản và quyền được khôi phục; Admin có quyền kiểm tra hồ sơ |

“Tạm ẩn” không phải “hủy”. UI/API cần nói rõ phạm vi bị ngừng và số lượt còn đang làm. Chặn archive ở cấp cha phải xét cả descendants, không chỉ status của chính Topic/Lesson. Không dùng soft-delete để lách các cổng trên.

## 3. Rời lớp và ghi danh lại

- Ghi thời điểm hiệu lực bằng thời gian server cùng actor/reason; đóng enrollment interval, không xóa recipient, submission, attempt, grade, progress hoặc attendance.
- Trong giai đoạn MANUAL class-bound, rời primaryClass cũng kết thúc tư cách tham gia mọi Course gắn lớp đó, không chỉ CLASS_ROSTER. Chuyển lớp là kết thúc context cũ rồi ghi danh context mới, không di chuyển kết quả cũ sang lớp mới.
- Ghi danh lại tạo interval mới. Không tự đưa vào audience activity cũ, khôi phục lượt đã hủy, reset số lượt đã dùng hoặc gia hạn deadline. Giao bổ sung/cho làm lại là quyết định riêng có audit và guard học kỳ.
- Hoạt động chưa bắt đầu không còn nghĩa vụ mới sau withdrawal. Hiển thị “Đã rời lớp — không còn cần thực hiện”, không tự đánh MISSING, ABSENT hoặc score 0 vì mất enrollment. Nghĩa vụ đã quá hạn trước thời điểm rời lớp không bị xóa hay chuyển thành hoàn thành.
- “Không còn cần thực hiện do rời lớp” là trạng thái tham gia, **không đồng nghĩa EXCUSED vì học thuật**, không sinh điểm hoặc evidence hoàn thành. Khi triển khai cần biểu diễn riêng thay vì suy từ current roster.
- Attendance của buổi đã diễn ra giữ recipient snapshot và ghi nhận thực tế dù chốt sau khi em chuyển đi. Buổi tương lai đã snapshot em nhưng nay không còn thuộc lớp cần giáo viên/Admin xác nhận miễn điểm danh có lý do và audit; không tự ghi vắng/có mặt, không âm thầm xóa recipient.

## 4. Lượt đang làm: bằng chứng và giới hạn

### Exam

- Bằng chứng: attempt IN_PROGRESS được server tạo khi đủ enrollment + recipient + lịch + context, `startedAt` trước thời điểm mất quyền. Không dùng request Start sau withdrawal để tạo bằng chứng hồi tố.
- Resume, autosave và submit dùng đúng attempt ID/owner và snapshot đề của lượt đó; không cho thêm lượt mới dù ExamRecipient còn tồn tại. Đọc snapshot phải che đáp án đúng và nội dung không thuộc lượt.
- Giữ hạn đã cấp `min(startedAt + duration, endsAt)`; rời lớp/tạm ẩn không kéo dài hoặc rút ngắn tùy tiện lượt đang làm. Điều chỉnh đặc biệt phải là thao tác rõ ràng, có lý do/audit, không đổi âm thầm current settings cho mọi attempt.
- Hết hạn: chỉ kết thúc trên câu trả lời đã được server chấp nhận trước hạn, không nhận payload câu trả lời mới đến muộn. Finalize/autosubmit phải idempotent, không mất/ghi đè câu trả lời đã lưu.
- File/ảnh cần thiết cho lượt chỉ truy cập bằng guard riêng theo snapshot attempt; không mở lại toàn bộ Lesson hoặc cấp quyền vào Material Library.
- Hủy do sự cố/gian lận là quyết định riêng có actor/reason/time. Giữ câu trả lời và provenance; trạng thái hủy không mặc định là SUBMITTED, hoàn thành, điểm 0 hay gian lận đã được chứng minh. Cần quy trình quyết định chấm/miễn/cho làm lại riêng.

### Assignment

- Hiện schema Submission chỉ có WAITING_FOR_GRADING/GRADED_DRAFT/RETURNED, **chưa có server-side work-in-progress/draft**. Gõ nội dung trong trình duyệt, chọn file hoặc tạo SubmissionFile PENDING/READY **không** được tính là lượt đã bắt đầu.
- Với mô hình hiện có, sau withdrawal hoặc nguồn bị ẩn, không tạo submission mới/nộp lại; bài đã nộp vẫn được chấm/trả và xem lịch sử theo quyền. Idempotent replay của bài đã nộp chỉ trả lại bài cũ, không phải lượt mới.
- Muốn hưởng cùng ngoại lệ hoàn tất như Exam phải bổ sung bước server “bắt đầu/lưu bản nháp bài làm” cùng snapshot điều kiện, số lượt và cutoff. Đây là phần còn thiếu, không giả định đã có.
- Khi có draft hợp lệ, chỉ được nộp đúng draft cũ trước cutoff đã cấp; không tự bật allowLateSubmission hoặc tăng maxAttempts. Nếu chưa có cutoff hữu hạn cho ngoại lệ thì không cấp quyền tiếp tục vô thời hạn; phải chốt hạn trước khi cấp lượt.

### Tài liệu và Progress

Mở PDF/video/audio không tạo một lượt đánh giá được gia hạn. Sau mất quyền không cấp signed URL mới và không ghi thêm VIEWED/Mark Complete qua lịch sử. Evidence cũ và completion revision giữ nguyên; loại nội dung khỏi denominator hiện tại không viết lại completion lịch sử. URL đã cấp và file đã tải có thể còn dùng đến expiry/ngoài thiết bị; không hứa thu hồi tức thì. Giữ giới hạn preview/download hiện hữu cho tới task thu hồi URL riêng.

## 5. Quyền xem lịch sử

**Học sinh:** chỉ của chính mình. Theo recipient/enrollment interval/evidence nguồn, không yêu cầu còn học lớp cũ. Có bài làm thì xem bài của mình và snapshot nội dung được cấp khi làm; chỉ có recipient thì xem metadata tối thiểu của hoạt động đã giao và trạng thái tham gia, không xem đề/câu hỏi/tài liệu ẩn chưa từng được cấp. Không suy snapshot từ nội dung đang sửa hiện tại.

**Điểm và nhận xét:** chỉ giá trị đã trả cho học sinh, không lộ bản chấm nháp. Nếu chấm lại, giữ phiên bản đã trả cho đến khi trả bản mới và báo đang rà soát; không thay điểm nháp vào lịch sử. Đáp án đúng/giải thích theo answer-release policy, không tự mở vì chuyển lớp, archive hoặc hết học kỳ.

**Attendance:** chỉ kết quả buổi FINALIZED. Khi reopen sửa, không trình bày marks đang chỉnh là kết quả đã chốt; báo “Đang rà soát” và không xóa lịch sử audit. Nếu chưa có published snapshot điểm danh thì không dựng lại phiên bản cũ theo suy đoán.

**Progress/Resource:** cho xem metadata evidence đã có, completion revision và thời điểm ghi nhận. Lịch sử VIEWED không cấp quyền mở lại file. Chưa có evidence thì không backdate hoặc giả nhận đã hoàn thành.

**Phụ huynh:** cần ParentStudentLink ACTIVE với đúng học sinh tại lúc đọc. Mặc định chỉ kết quả học tập đã trả, điểm danh đã chốt và tổng hợp tiến độ được phép; không tự cấp quyền vào đề, ngân hàng câu hỏi hoặc bài nộp riêng tư của con. Thu hồi link dừng quyền đọc mới, không xóa hồ sơ học sinh.

**Giáo viên:** phân công hiện tại trong đúng scope + permission thao tác được xem cả người đã rời lớp có recipient/bài làm tại scope đó để hoàn tất công việc cũ. Roster hiện tại và roster lịch sử phải tách rõ. Giáo viên hết phân công **không mặc định được đọc hay sửa**, kể cả là creator/người chấm cũ; cấp quyền điều tra/đọc riêng nếu có phải giới hạn scope, hạn dùng, actor/reason và audit, không tạo bypass creator.

**Admin:** theo permission và scope quản trị để xử lý/kiểm tra lịch sử; không tự đổi điểm, mở khóa Term hoặc hủy lượt chỉ vì có quyền đọc. Không hard-delete nguồn có lịch sử; thời hạn lưu/xóa dữ liệu theo chính sách riêng của nhà trường, không quyết định trong task này.

## 6. Calendar, deadline và trạng thái UI

- Calendar “Cần thực hiện” chỉ chứa hoạt động thực sự có thể bắt đầu/nộp mới, cộng **đúng lượt đang làm còn quyền hoàn tất**. Khi rời lớp, deadline chưa bắt đầu của lớp cũ rời khỏi danh sách cần làm.
- Lượt Exam đang làm vẫn có đường “Tiếp tục lượt đang làm”, hạn server đã cấp và nhãn “Lớp cũ”; link đến attempt, không gọi Start để tạo lượt mới.
- Lịch sử đã nộp/đã trả/đã chốt nằm ở khu vực lịch sử hoặc bộ lọc rõ ràng; không xuất hiện như nghĩa vụ chưa làm, không nhân đôi event nguồn.
- `canStart`, `canResume`, `canSubmit`, `canViewHistory` dùng chung quyết định quyền ở server; Calendar/UI không tự suy quyền chỉ từ schedule, recipient hoặc status. API mutation vẫn kiểm lại khi thực thi.
- Nhãn thống nhất: “Đang học”, “Đã rời lớp”, “Tiếp tục lượt đang làm”, “Tạm ngừng cho làm mới”, “Đã lưu trữ”, “Xem bài đã nộp”, “Kết quả chưa được trả”, “Đang rà soát”. Không nói “Học sinh xem được” khi lịch/nguồn/quyền thực tế chưa cho phép.

## 7. Đồng thời và ưu tiên xử lý

Quyết định bắt đầu mới/withdraw/ẩn/đóng phạm vi phải được kiểm tra lại trong transaction và cạnh tranh trên boundary chung (enrollment/context/activity revision), không chỉ check ngoài transaction. Nếu Start thắng trước, attempt đó hưởng quyền hoàn tất; nếu withdrawal/ẩn thắng trước, không tạo lượt mới. Audit xác định thứ tự hiệu lực; không tin timestamp do client gửi.

Save/submit/timeout/hủy cạnh tranh trên cùng attempt/draft version; chỉ một kết quả terminal hợp lệ được commit, retry không tạo bài/grade/audit trùng. Trạng thái từ chối không được làm mất câu trả lời đã lưu. Account suspension/cancellation và học kỳ khóa ưu tiên hơn ngoại lệ tiếp tục.

Đóng Course chặn lượt đang làm; archive chặn cả lượt đang làm lẫn công việc chấm/trả cần thiết chưa xử lý. Khóa/kết thúc Term/Year phải kiểm cả Assignment/Exam/Attendance và yêu cầu xử lý xong công việc cần trả kết quả; không để việc đổi status tạo bài làm kẹt. Legacy đã kẹt trong phạm vi khóa: giữ nguyên và lập exception review, không chạy autoscore/backdate/mở khóa ngầm. Trường hợp cần chỉ niêm phong dữ liệu để bảo toàn không đồng nghĩa được ghi Grade vào phạm vi khóa.

## 8. Đối chiếu code hiện tại — chưa khớp hoàn toàn

| Phân hệ và nguồn đã đọc | Hiện có | Phần phải đổi theo chính sách |
| --- | --- | --- |
| [CourseService](../src/modules/courses/course.service.ts), [removeStudent](../src/modules/academic-data/application/services/academic-data.service.ts) | Withdrawal giữ enrollment/record; đồng bộ Course class-bound có gate; có danh sách Course history | Chưa có boundary active-work/close/archive theo toàn chuỗi; Course chưa cutover nên không áp luật Course ID ngay vào dữ liệu cũ |
| [ContentService](../src/modules/academic-data/application/services/content.service.ts) | Student access xét enrollment/visibility; fail-closed và không cấp URL mới khi nguồn bị ẩn; file/history được giữ | Cần đường activity snapshot riêng và guard archive descendants; không nới guard Content để cứu lượt Exam/Assignment |
| [AssignmentService](../src/modules/assignments/application/assignment.service.ts) | Submit cần active membership/parent visibility; bài nộp và snapshot có history; history không eligible và chưa có submission bị chặn | Chưa có server draft nên chưa hưởng ngoại lệ; chưa có metadata-history và participation-discontinued cho recipient chưa nộp |
| [AssessmentService](../src/modules/assessment/application/services/assessment.service.ts) | Attempt có owner/snapshot/hạn; save/submit dùng audience; SNAPSHOT audience không đòi enrollment active, legacy audience lại đòi active; Start kiểm Term/Year | Start mới còn có thể dựa recipient sau transfer; resume/saved-answer giữa legacy và snapshot chưa thống nhất; history đọc còn phụ thuộc `exam.published`; archive chỉ kiểm lượt đang làm, chưa đủ pending grading/return và atomic boundary |
| [AttendanceService](../src/modules/engagement/application/services/attendance.service.ts) | Recipient snapshot, finalize/reopen/audit, own/parent history và khóa lưu/chốt đã có | Chưa có trạng thái UI “Đang rà soát”/quy trình xử lý snapshot buổi tương lai sau withdrawal; khóa buổi không thay khóa enrollment/Term |
| [ProgressService](../src/modules/academic-data/application/services/progress.service.ts), [GradebookService](../src/modules/academic-data/application/services/gradebook.service.ts) | Own completion history và published-grade report giữ được dữ liệu cũ | Cần duyệt lịch sử đa lớp/đã rút, không giới hạn teacher historical roster bằng current enrollment; test trả lại kết quả sau transfer/archive |
| [CalendarService](../src/modules/calendar/calendar.service.ts) | Projection từ source, Assignment dùng active enrollment/parents; Exam SNAPSHOT dùng recipient | Chưa tách quyền bắt đầu và resume sau transfer/ẩn; lịch/canStart chưa phản ánh toàn bộ khóa học vụ hoặc ngoại lệ hoàn tất |

Tham chiếu sửa trước: [Exam permissions/Term lock](lms-exam-permissions-and-term-lock-fix.md), [Attendance date/concurrency](lms-attendance-date-and-concurrency-fix.md). Gate Exam hiện chặn lượt/chấm chưa hoàn tất, **chưa bảo đảm toàn bộ Assignment/Attendance hoặc công việc trả kết quả**; không coi gate này đã đạt chính sách đóng chung. Tất cả bảng trên là kiểm tra tĩnh code, không phải audit DB mới hay kết quả acceptance.

## 9. Tiêu chí nghiệm thu trước triển khai

1. Withdraw trước Start → từ chối; Start trước withdraw → chỉ resume attempt cũ; re-enroll không cấp thêm lượt/hồi tố audience.
2. Sau withdrawal/ẩn, existing attempt autosave/submit được trong hạn; request quá hạn không thêm câu trả lời; người khác không đọc/ghi được bằng ID.
3. Ẩn cấp cha không làm mất snapshot đang làm; archive/close bị chặn nếu còn lượt hoặc công việc bắt buộc chưa xử lý; hủy có audit không mặc định tạo điểm 0.
4. Assignment chưa có server draft không được giả nhận đang làm; nếu triển khai draft phải test start/withdraw/submit/cutoff và file snapshot tương đương Exam.
5. History giữ bài/điểm đã trả/điểm danh đã chốt sau transfer/archive; không lộ Grade DRAFT, current instructions/correct answers/tài liệu ẩn hoặc dữ liệu bạn học.
6. Parent link revoked và teacher assignment ended mất quyền đọc mới; current teacher xem được historical recipients; creator không bypass.
7. Calendar loại nghĩa vụ chưa bắt đầu sau withdrawal, vẫn dẫn đúng attempt đang làm; UI và API thống nhất canStart/canResume/canSubmit/history.
8. Test đồng thời trên Mongo test riêng cho Start/withdraw/ẩn, save/submit/timeout/hủy, closure/grading/Attendance; test mock không đủ xác nhận isolation thực tế.
9. Legacy thiếu audience/Term/snapshot/lịch sử effective time được quarantine/review, không suy từ roster hiện tại. Không cutover Course hoặc thay dữ liệu lịch sử chỉ bằng việc duyệt tài liệu này.

**Kết luận:** Chính sách đã được chốt ở mức đặc tả. Bước triển khai ưu tiên là tách guard học hiện tại/hoàn tất lượt/lịch sử, sửa Exam Start và resume cho cả SNAPSHOT/legacy có bằng chứng, rồi đồng bộ Calendar và closure gates. Server draft Assignment là task bổ sung rõ ràng, không mở rộng ngầm quyền nộp bài. Chưa thay đổi hành vi hệ thống trong lượt này.
