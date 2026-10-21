# Contract G07

Prefix `/api/v1`; host phải là portal của tenant đã đăng ký. JWT, session và quyền hiện hành được kiểm tra lại trong transaction. UUID từ trường khác hoặc ngoài phân công không cấp quyền truy cập. Ghi sai field/điểm/đáp án giả bị từ chối. Các response dùng envelope chung của Go.

| Method / route | Quyền | HTTP thành công |
|---|---|---:|
| GET /teacher-settings/exam-defaults | teacher_settings.read | 200 |
| PUT /teacher-settings/exam-defaults | teacher_settings.update | 200 |
| GET /exams; GET /exams/:id | exams.read hoặc learning.read theo vai trò | 200 |
| POST /exams | exams.create | 201 |
| PATCH /exams/:id | exams.update | 200 |
| DELETE /exams/:id | exams.delete | 200 |
| POST /exams/:id/publish | exams.publish | 201 |
| POST /exams/:id/archive | exams.update | 201 |
| POST /exams/:id/attempts | learning.submit | 201 |
| GET /exam-attempts/:id | learning.read hoặc exams.submissions theo vai trò | 200 |
| PATCH /exam-attempts/:id/answer | learning.submit | 200 |
| POST /exam-attempts/:id/submit | learning.submit | 201 |
| PATCH /exam-attempts/:id/essay-grades/:questionId | exams.submissions | 200 |
| POST /exam-attempts/:id/finalize | exams.submissions | 201 |
| GET /exams/:id/submissions; GET /exams/:id/class-report | exams.submissions | 200 |
| POST /exams/:id/results/publish | exams.publish | 201 |
| POST /exams/:id/regrade-answer-key | exams.submissions | 201 |
| POST /exams/:id/question-resolution | exams.submissions | 201 |
| POST /exams/:id/makeup | exams.create | 201 |
| GET /exams/:id/learning-exceptions | exams.update | 200 |
| POST /exams/:id/students/:studentId/exception | exams.update | 201 |

Đề gửi đủ title, classId, subjectId, termId, questions `{questionId, points, order}` và settings. Subject/class display name không có thẩm quyền: server lấy từ học vụ; snapshot lấy từ ngân hàng giáo viên. Tối đa 500 câu, tổng điểm dương không quá 10, mỗi câu ít nhất 0.01. Điểm câu và tổng điểm chuẩn hóa hai chữ số thập phân trước khi lưu snapshot, giữ quy tắc làm tròn của source. Settings bắt buộc startsAt/endsAt nằm trong học kỳ, durationMinutes 1–1440, attemptsAllowed 1–1000, examVersionCount 1–10. Nhiều mã đề bật trộn câu và đáp án; thứ tự ổn định theo đề/mã đề. PIN tùy chọn 4–64 byte, chỉ lưu hash; response không có hash hoặc PIN.

Mặc định giáo viên: 45 phút, 1 lượt, 7 ngày; endpoint defaults giới hạn 20 lượt và 365 ngày. PATCH đề nhận đầy đủ definition, có thể gửi revision để kiểm tra bản cũ. Đề đã công bố chỉ sửa khi còn SCHEDULED và chưa có lượt, không đổi context/thang điểm. Không xóa đề có lượt làm; archive yêu cầu hết lịch, hết lượt đang làm/chưa chấm, đã công bố điểm nháp và xử lý đề con trước.

Answer gồm questionId, selectedOptionIds (kể cả `[]`), essayText, flagged và clientSequence tùy chọn. Sequence không tăng trả trạng thái đã lưu. Submit gửi `{answers:[...]}`; timestamp/score/client deadline không được nhận. Deadline độc quyền ở server; đến đúng expiresAt thì payload mới bị bỏ qua và chốt autosave đã lưu. Submit lặp trả cùng lượt đã nộp. Ảnh snapshot trả signed URL sau kiểm tra quyền, không public object ID/key.

Kết quả lượt làm trả `answersReleased` và `answerReleaseMessage` theo cùng quyết định phát hành đáp án được áp dụng cho phân tích AI. `showScoreImmediately` chỉ mở điểm, độc lập với đáp án. `answerReleasePolicy=AFTER_SUBMIT` mở đáp án/phân tích sau khi học sinh nộp; `AFTER_EXAM_END` chờ hết lịch hiệu lực của học sinh (gồm lịch riêng); `AFTER_RESULT_PUBLISHED` cần cả công bố kết quả lượt làm và hết lịch; `NEVER` giữ đáp án riêng tư. Kết quả đang sửa và chờ công bố lại tạm khóa đáp án/phân tích. Client dùng thông tin này để giải thích điều kiện đang chờ; server luôn kiểm tra lại khi tạo hoặc đọc phân tích.

Chấm tự luận gửi score, feedback, reason; finalize gửi reason, tùy chọn revision. Finalize khi còn thiếu điểm bị từ chối. Báo cáo lấy mẫu đã chấm xong, loại PARTIAL khỏi trung bình; thiếu dữ liệu trả null. Item analysis cần ít nhất 10 mẫu để tính tương quan, cảnh báo ít mẫu dưới 20.

`question-resolution` gửi questionId, mode CORRECT_KEY/FULL_CREDIT/EXCLUDE, reason, expectedUpdatedAt và correctOptionIds khi sửa khóa. Endpoint `regrade-answer-key` dùng questionId/correctOptionIds/reason. Chỉ xử lý khi lịch chung/lịch riêng kết thúc và không còn lượt đang làm. Không loại toàn bộ điểm; loại câu quy đổi về thang điểm gốc. Công bố lại mới thay kết quả học sinh.

Makeup gửi definition mới cộng studentIds, reason, requestKey (8–100 byte). Chỉ tạo từ đề gốc đã kết thúc, context giữ nguyên, lịch tương lai, câu khác đề gốc. Cùng key/payload trả cùng đề; khác payload trả 409. Lịch riêng gửi revision của recipient, kind EXTENSION/MAKEUP/LATE_ENROLLMENT, startsAt/endsAt/durationMinutes/attemptsAllowed/reason. Chỉ cấp khi học sinh còn trong lớp, chưa có lượt đang làm, chưa công bố điểm/chính sách trả đáp án; EXTENSION không giảm quyền đã cấp.
