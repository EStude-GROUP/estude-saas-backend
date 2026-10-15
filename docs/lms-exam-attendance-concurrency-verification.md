# Exam sát deadline, Attendance tab cũ và khóa học kỳ

**Follow-up 03/10/2026:** [Thi bù đề riêng, câu hỏi lỗi và Chrome Teacher/Student](lms-makeup-question-recovery-browser-acceptance.md). Nghiệm thu mới dùng API mock, không nâng bằng chứng dưới đây thành Mongo concurrency/HTTP thật.

Ngày 03/10/2026. Follow-up của [cổng học kỳ và quyền học/lịch sử](lms-academic-closure-and-learning-access-implementation.md).

## Phạm vi và mức bằng chứng

Đã sửa backend, Teacher/Student Web và nối version API trên Mobile. Không sửa schema, `.env`, Course flags; không migration, không kết nối/ghi DB hoặc S3. Các test dưới đây là unit/component và mô hình transaction có lịch xen kẽ chủ động, **không phải Mongo concurrency/HTTP/browser/device acceptance**.

## Exam: nộp sát deadline

- Lỗi cũ: payload nộp được đặt vào bản sao `attempt.answers` trước khi chốt; nếu vượt deadline, bỏ biến payload vẫn có thể chấm chính các đáp án chưa lưu đó. Nay giữ riêng bản ghi đã lưu và payload.
- Sau shared lock Year/Term, đọc lại Attempt trong transaction. `now >= expiresAt` là hết giờ: chỉ chấm **câu trả lời đã lưu mới nhất**, không nhận payload muộn hoặc dùng snapshot cũ trước autosave. Bài lịch sử thiếu opt-in vẫn cần rà soát.
- Trước deadline, nộp có revision cũ trả 409, không đè autosave mới. Ghi trạng thái/điểm/Gradebook cùng transaction; chỉ CAS thắng mới ghi điểm. Replay bài đã SUBMITTED không ghi mới.
- Student Web chờ queue autosave đã gửi, chặn double confirmation bằng ref, không khởi động thêm autosave trong lúc nộp. Nút thử nộp lại sau hết giờ được sửa để còn dùng khi lỗi mạng; ô đáp án vẫn khóa.
- Thời điểm quyết định là trong transaction sau các kiểm tra/khóa, không phải đồng hồ client hay lúc HTTP vừa tới. Request đến trước hạn nhưng chờ quá hạn có thể chỉ chốt stored answers. Commit có thể kết thúc sau hạn đối với ghi được chấp nhận trước hạn. Không cộng grace period ngầm.

## Attendance: tab cũ không ghi đè

- Khóa theo phiên bản vừa đọc ở server chưa đủ: tab cũ vẫn có thể gửi marks cũ, server đọc version mới rồi ghi đè. Mọi lưu/mở/chốt/mở lại nay bắt buộc gửi `expectedUpdatedAt` và `expectedReopenedCount` từ lần tải của client.
- So version **trước write locks**. Version cũ trả 409 trước sửa Session/Record/Audit. Thiếu/sai dạng version bị DTO từ chối; không fallback tự lấy version mới cho client cũ.
- API detail đọc version và marks cùng transaction snapshot. Timestamp tăng ít nhất 1 ms mỗi thao tác; save trả version mới. Reopened count chặn tab từ vòng chốt trước ghi vào vòng mở lại mới.
- Web giữ lựa chọn khi 409/403 và khóa thao tác ghi đến khi giáo viên chủ động tải lại. Mobile gửi cùng version, cho chọn giữ để đối chiếu hoặc tải lại. Không retry payload cũ tự động.
- “Chốt buổi” lưu chỉnh sửa đang có rồi chốt bằng version **trả về từ chính save này**. Đây là hai request/transaction: save thành công nhưng finalize xung đột thì marks đã lưu và buổi vẫn OPEN; cần tải lại/kiểm tra rồi chốt lại.
- Backend và client cần triển khai đồng bộ. Tab/app cũ không gửi version bị chặn; cần reload Web/cập nhật Mobile, không nới gate ngầm.

## Tranh chấp với khóa học kỳ

- Giữ shared write Year/Term trước ghi Exam/Attendance; closure lấy Term lock trước kiểm tra công việc dang dở.
- Mô hình hai service kiểm cả thứ tự: mở lại Attendance thắng → khóa không commit, khóa lại bị chặn vì OPEN; khóa thắng → mở lại không commit, request mới bị gate học kỳ từ chối.
- Khóa đọc thấy buổi OPEN phải rollback; sau chốt đúng version mới khóa lại được. Không tự đánh dấu học sinh còn thiếu.
- Các transaction ghi Exam (lifecycle, chấm, trả kết quả, ngoại lệ) dùng chung mapper P2034 → 409 thay vì lỗi 500; không auto retry. Gate vẫn chặn khóa khi còn bài chưa nộp/chưa chấm, kết quả chưa trả, buổi chưa chốt hoặc lịch học/thi còn mở.
- Term bị khóa cưỡng bức ngoài nghiệp vụ không được tự mở lại để chốt lịch sử; giữ bằng chứng và yêu cầu rà soát.

## Kiểm chứng

| Tình huống | Kết quả trong test |
| --- | --- |
| Nộp đúng deadline / deadline + 1 ms / vượt hạn khi chờ Term | Bỏ payload chưa lưu, chấm stored answers; submittedAt không vượt expiry |
| Autosave mới trước timeout seal | Chấm revision mới nhất |
| Autosave đổi revision trước manual submit | 409, không ghi payload/điểm cũ |
| Hai submit cùng revision và terminal replay | Một seal, một ghi điểm; replay không ghi |
| Save chờ khóa rồi hết giờ | Không ghi đáp án muộn |
| Tab Attendance cũ / thiếu version / sai vòng reopen | Từ chối trước sửa marks/audit |
| Save/finalize Attendance cùng version | Chỉ một thao tác thắng CAS |
| Reopen Attendance đối đầu khóa Term | Không cả hai commit trong mô hình lock/rollback |
| Trả kết quả Exam mất transaction lock | 409, không trả kết quả từng phần |
| Web chốt dirty, conflict, reload chủ động | Dùng version save, giữ lựa chọn khi lỗi, không tự retry |
| Web submit đang autosave, double confirmation, retry hết giờ | Chờ queue, một submit, retry khả dụng nhưng đáp án khóa |

Kết quả: backend **74 suites / 931 tests pass**; Web **57 component/navigation tests pass** (6 test mới cho Attendance/Attempt). Scoped backend/Web ESLint, backend build, e2e TypeScript compile-only, Web typecheck/build và Mobile typecheck đạt. Mobile scoped ESLint chưa chạy được vì không có ESLint cục bộ và registry bị chặn; không cài thêm dependency. `git diff --check` kiểm tra riêng ở cuối lượt.

## Acceptance còn lại

Chưa chạy nhiều transaction trên Mongo thật hoặc browser/device. Đã hỏi quyền fixture Exam/Attendance/Term tạm có nonce và cleanup chính xác; **chưa nhận phê duyệt trong lượt này**, nên không ghi DB. Fixture trong một transaction rollback-only không thể làm dữ liệu nền nhìn thấy bởi các transaction cạnh tranh độc lập; cần DB test cô lập hoặc fixture tạm committed được duyệt riêng. Quyền rollback-only Resource trước đây không được hiểu thành quyền fixture committed cho task này.

Acceptance tiếp cần kiểm thứ tự commit, rollback marks/audit/grade, worker timeout đối đầu manual submit, lỗi mạng sau commit và tab/browser/app cũ. Không gọi Mongo/HTTP/browser là PASS dựa trên unit. CourseOffering vẫn chưa cutover.
