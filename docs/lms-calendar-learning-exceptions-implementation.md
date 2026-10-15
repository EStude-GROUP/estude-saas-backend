# Calendar và ngoại lệ học tập — bàn giao code

**Quyết định 04/10/2026:** [CourseOffering tạm ngừng theo yêu cầu người dùng](lms-course-offering-implementation-progress.md#quyết-định-hiện-hành--tạm-ngừng-từ-04102026). Calendar/ngoại lệ tiếp tục trên Lớp + Môn + Học kỳ hiện hữu; không tự nối Course ID, migrate hoặc bật Course flags. Quyết định này không thay đổi code hay các bằng chứng kiểm thử dưới đây.

**Follow-up 03/10/2026:** Thi bù đề riêng và xử lý câu hỏi lỗi đã có trong code; Teacher/Student đạt nghiệm thu Chrome với API mô phỏng, chưa HTTP/Mongo thật. Xem [báo cáo mới](lms-makeup-question-recovery-browser-acceptance.md); các số liệu baseline bên dưới giữ nguyên theo lượt triển khai trước.

Ngày 03/10/2026. Phạm vi: lịch cá nhân của Assignment/Assigned Exam và lựa chọn điểm nhiều lượt. Theo lựa chọn của người dùng, Exam lấy **điểm cao nhất trong các lượt đã chấm xong**, không lấy lượt cuối đơn thuần. Không migration, `db push`, backfill, fixture DB/S3, đổi `.env` hoặc bật Course flags trong lượt này. CourseOffering chưa cutover; không tự duyệt mapping legacy. Báo cáo nền: [Calendar](lms-calendar-implementation-report.md), [quyền Exam/Term](lms-exam-permissions-and-term-lock-fix.md), [chính sách quyền/lịch sử](lms-access-withdrawal-and-history-policy.md).

## Nghiệp vụ đã triển khai trong code

| Tình huống | Quy tắc |
|---|---|
| Gia hạn bài tập | Hạn nộp đúng hạn và ngừng nhận bài riêng trên AssignmentRecipient; không sửa thời hạn cả lớp. Không rút ngắn lịch đã cấp, không vượt học kỳ hoặc lịch đóng Topic/Lesson. Không tự tăng số lượt nộp bài tập. |
| Gia hạn/thi bù Exam | ExamRecipient lưu cửa sổ riêng, thời lượng và **tổng** lượt được phép (gồm lượt đã dùng). Không chỉnh lượt đang làm, không tái mở source lưu trữ. Thi bù dùng lại đề chỉ khi `answerReleasePolicy=NEVER` và chưa trả điểm; các trường hợp khác bị từ chối, yêu cầu đề khác. |
| Học sinh vào lớp muộn | Giáo viên chọn một học sinh còn trong lớp và giao bổ sung rõ ràng bằng lịch riêng. Không dựng lại hoặc tự mở rộng audience snapshot của cả lớp; giữ provenance legacy, không gọi đó là lịch sử được tái dựng. |
| Nhiều lượt Exam | Chỉ chọn SUBMITTED + FINALIZED có score/maxScore hợp lệ. So tỷ lệ điểm; hòa điểm lấy lượt nộp mới hơn, rồi ID ổn định. Điểm 0 có thật được giữ; null/partial/thiếu thang điểm không thành 0. Lượt có thang điểm khác được quy đổi sang thang GradeItem khi ghi điểm, không sửa attempt nguồn. |
| Điểm đã trả | Hoàn tất lượt mới hoặc chấm lại chỉ cập nhật bản điểm dự thảo. Điểm đã trả vẫn giữ cho đến thao tác trả điểm tiếp theo. Không backfill điểm hiện có. |
| Calendar | Đọc nguồn và lịch riêng của đúng học sinh trước lọc ngày; deadline gia hạn/thi bù nằm ngoài lịch chung vẫn xuất hiện. Khử trùng ID; không tạo collection event thứ hai. Trả nhãn lịch riêng và khả năng mở lượt/nộp/tiếp tục, nhưng endpoint nguồn vẫn kiểm quyền khi thao tác. |

Assignment preview, nộp bài, intent/confirm file, trạng thái recipient đều dùng deadline hiệu lực. Exam list/detail/start dùng lịch hiệu lực; `expiresAt` chốt trên attempt khi bắt đầu, không tính lại lịch sử từ lịch riêng về sau.

## Quyền, đồng thời và audit

- Chỉ giáo viên đang được phân công vào lớp–môn được cấp lịch Exam; Assignment giữ Teacher/Admin guards hiện hữu. Permission catalog bổ sung cho cả GET lịch riêng và POST điều chỉnh; role permission không thay thế object-level checks.
- Học sinh phải còn enrollment active và tài khoản active khi được giao bổ sung. Snapshot audience không cho phép rời lớp rồi mở lượt mới.
- Giao dịch kiểm tra revision (Assignment hoặc ExamRecipient), ghi rào chắn cùng Term/Year, phân công và enrollment. Start Exam chạm enrollment và revision lịch riêng; CAS source + Mongo transaction ngăn grant/start hoặc grant/closure cùng commit bằng snapshot cũ. Xung đột grant Exam trả 409, không retry ngầm làm thay đổi quyết định giáo viên.
- Chốt học kỳ xét cả cửa sổ Exam cá nhân, không chỉ lịch chung. Archive Exam kiểm tra lịch riêng và lượt chưa hoàn tất trong transaction.
- Lý do, người cấp, thời điểm, trước/sau được ghi vào GradeRecordAudit; không xóa audience, attempt hoặc history cũ.

## API và giao diện

- `POST /teacher/assignments/:id/recipients/:studentId/exception`: revision Assignment, dueAt, cutoffAt, reason.
- `GET /exams/:id/learning-exceptions`: revision/lịch riêng audience, giới hạn giáo viên có quyền sửa Exam.
- `POST /exams/:id/students/:studentId/exception`: revision recipient (0 khi chưa có), startsAt, endsAt, durationMinutes, attemptsAllowed, kind, reason.
- Ngày API bắt buộc có timezone; Teacher Web ghi rõ giờ Việt Nam UTC+7. Calendar vẫn trả timezone cấu hình server và filter local date như trước.
- Teacher Web thêm mục thu gọn “Gia hạn / giao bổ sung cho học sinh”, chỉ tải roster/lịch khi mở. Student Calendar ghi “Lịch riêng giáo viên đã cấp cho bạn”. Bảng bài nộp và báo cáo Exam dùng cùng quy tắc điểm cao nhất đã chấm xong.

Schema thêm JSON nullable `learningOverride` trên hai recipient và revision ExamRecipient, không xóa index/field cũ. Đã generate Prisma client cục bộ; không có lệnh apply schema vào DB. Cần generate client trên môi trường triển khai và kiểm tra row cũ nullable/default trước acceptance, không lấy báo cáo này làm phê duyệt migration.

## Kiểm chứng và giới hạn

Unit/component đã kiểm tra lịch cá nhân ngoài lịch chung, khử trùng source, khóa Term, học sinh rời lớp, grant có audit, late enrollee, revision stale, từ chối đề đã lộ đáp án/đã trả điểm, cấm chỉnh lượt đang làm, điểm cao nhất/finalized zero và gửi ngày UTC+7 từ Web. Không chạy HTTP/Mongo rollback-only hoặc browser/device acceptance cho tính năng mới. Unit mock transaction không chứng minh concurrency trên Mongo thật.

Ở baseline này, thi bù bằng **đề mới với audience chỉ định riêng** chưa triển khai. Follow-up đã bổ sung đề riêng, audience chọn rõ và điểm cao nhất quy đổi vào cột điểm gốc; mức bằng chứng/giới hạn ở [báo cáo nghiệm thu mới](lms-makeup-question-recovery-browser-acceptance.md). Gia hạn khi đang làm Exam chưa hỗ trợ. Không có tự giao bài cho mọi học sinh vào lớp muộn, tự gửi thông báo lịch riêng, thu hồi exception chuyên biệt hoặc UI Mobile mới. Các giới hạn historical access/ẩn nội dung trong báo cáo chính sách trước vẫn còn; không tuyên bố đã hoàn tất mọi quyền lịch sử.

Các điểm lịch sử không có thang điểm/status FINALIZED hợp lệ vẫn cần review, không suy diễn. Cache phân tích cũ không bị xóa/ghi lại; báo cáo đọc mới dùng lựa chọn điểm mới, giáo viên phải làm mới phân tích đã lưu nếu cần. Không thay đổi chính sách Assignment chọn điểm nhiều lần hoặc công thức Gradebook toàn hệ thống.

## Kết quả kiểm tra cuối

- Backend full unit: **70 suites / 839 tests pass**. Có test submit sau cutoff chung nhưng trước deadline cá nhân; Calendar Assignment/Exam; grant/revision/Term/audience; finalized highest/zero/scale conversion. Backend build và scoped ESLint đạt.
- Web: **4 tests form lịch riêng, 13 tests Assignment, 20 tests assessment-report pass** (nhóm report gồm 4 tests bảng bài nộp). Web typecheck, scoped ESLint và production build đạt. Một warning unused `permission` có sẵn trong loader test Assignment; không có lint error trong các file thay đổi.
- Prisma validate và generate client cục bộ đạt; `git diff --check` hai repo đạt. Không chạy migration/DB fixture/S3 smoke hoặc HTTP/browser/device acceptance của tính năng mới. Không xác nhận dữ liệu DB shared đã có exception vì lượt này không truy vấn hoặc ghi DB.

Đây là bàn giao triển khai code đã kiểm thử local, **không phải tuyên bố Calendar/ngoại lệ LMS đã production-ready**. Bước tiếp theo là acceptance HTTP trên fixture rollback-only được duyệt cho đúng phạm vi này, rồi thao tác Teacher/Student trên browser thật và kiểm chứng Mongo concurrency.

## Follow-up quyền học và cổng học kỳ

Kiểm chứng tiếp theo: [Exam deadline, Attendance tab cũ và tranh chấp khóa học kỳ](lms-exam-attendance-concurrency-verification.md). Đã sửa code và bổ sung test mô phỏng; không ghi DB/S3 và không bật Course flags.

Ngày 03/10/2026: Calendar phân biệt quyền mở lượt mới, tiếp tục attempt cũ và lịch sử sau rời lớp/ẩn; closure xét cả Exam/Assignment/Attendance/kết quả. Chi tiết và bằng chứng kiểm thử ở [báo cáo boundary chung](lms-academic-closure-and-learning-access-implementation.md). Không có DB migration hoặc CourseOffering cutover trong follow-up này.

