# LMS Estude — Exam/Quiz completion report

**Follow-up ngoại lệ 03/10/2026:** Theo lựa chọn người dùng, code Exam chọn điểm cao nhất đã chấm xong thay cho latest submitted; có lịch riêng/thi bù có điều kiện và giao bổ sung late enrollee. Xem [báo cáo riêng](lms-calendar-learning-exceptions-implementation.md) cho giới hạn, kiểm thử và trạng thái chưa HTTP acceptance. Không backfill điểm đã trả hoặc thay dữ liệu lịch sử.

**Follow-up 03/10/2026:** Đã bỏ quyền quản lý dựa vào creator, bổ sung guard phân công khi ghi, chặn khóa/kết thúc Term/Year khi còn Exam chưa xử lý và chặn lượt mới ở phạm vi đã khóa. Xem [báo cáo quyền Exam và khóa học kỳ](lms-exam-permissions-and-term-lock-fix.md) cho chính sách, test và giới hạn; không thay đổi dữ liệu lịch sử.

Ngày: 30/09/2026. Phạm vi: Assigned Exam/Quiz từ tạo đề đến điểm chính thức; không viết lại Unified Gradebook, không triển khai Progress, Attendance, Calendar hoặc AI mới. Kiểm thử MongoDB dùng fixture riêng trong transaction rollback. Không sửa hai Exam lịch sử có Subject lỗi, không suy diễn `maxScore` lịch sử.

## 1. Existing Exam State

Trước task đã có Question Bank, Exam draft/publish, lịch mở/đóng, ExamRecipient snapshot cho Exam mới, start/autosave/submit, tự chấm câu khách quan, GradeItem EXAM và StudentGrade DRAFT/PUBLISHED theo Unified Gradebook. Study Coach là nguồn riêng, không tạo GradeItem chính thức. `showScoreImmediately` là điểm lần làm, không phải quyền công bố điểm học bạ. Dữ liệu audit trước đó có 24 Exam, 27 ExamAttempt; hai Assigned Exam Subject dangling vẫn cách ly.

## 2. Problems Found

Essay chưa có luồng chấm tay và finalize đầy đủ; điểm khách quan một phần có nguy cơ bị hiểu là điểm cuối. Câu hỏi lịch sử có thể phụ thuộc Question Bank hiện tại; autosave gần nhau thiếu thứ tự client rõ ràng. Publish Result, regrade và feedback cần tách khỏi trạng thái Submitted. Báo cáo Exam cần phân biệt audience, submitted, finalized và published. Attempt lịch sử thiếu bằng chứng snapshot/auto-submit opt-in không được tự chấm. Trước thay đổi, không có chính sách phát đáp án đủ rõ cho bốn mốc yêu cầu.

## 3. Exam Lifecycle

`DRAFT` → `SCHEDULED`/đang mở (`ACTIVE`) → `ENDED` theo đồng hồ server → `ARCHIVED` bằng action riêng sau khi đóng và không còn attempt đang làm. Draft không hiển thị cho Student, Teacher preview được. Publish xác nhận Term, chụp câu hỏi và ExamRecipient, đảm bảo GradeItem, ghi audit, sau đó mới đưa vào danh sách Student theo thời gian. Archive giữ ExamAttempt, GradeItem, StudentGrade; không hard-delete lịch sử. Sau Publish không đổi class/subject/term/maxScore; khi đã có attempt không sửa đề. Giáo viên thay thế theo phân công hiện tại có thể quản lý/chấm, creator vẫn giữ trong Exam.

## 4. Attempt Lifecycle

`IN_PROGRESS` → `SUBMITTED/PARTIAL` (còn Essay) hoặc `SUBMITTED/FINALIZED` (objective-only). Chấm đủ Essay rồi explicit Finalize mới là `FINALIZED`; Publish Result là bước riêng tạo điểm chính thức. Start kiểm tra ExamRecipient, published, lịch, archive, mã truy cập và attempt limit. ID deterministic theo Exam–Student–số lượt cùng xử lý unique conflict giúp double-click Start dùng lại lượt đang làm. Submit dùng conditional status update trong transaction để retry/double-click không chấm hai lần. Autosave có `clientSequence` per answer và CAS/revision, client xếp hàng gửi và giữ bản local để retry sau offline/refresh; response cũ không ghi đè câu trả lời mới. Attempt đã nộp không nhận sửa câu trả lời.

## 5. Time Rules

Server ghi `startedAt`, `submittedAt`, `expiresAt`; deadline thực tế là `min(startedAt + durationMinutes, endsAt)`. Start trước `startsAt` hoặc từ `endsAt` trở đi bị từ chối. Server không dựa vào đồng hồ client. Submit nhận sau deadline chỉ finalize đáp án đã lưu trước hạn, bỏ qua payload đáp án muộn. Worker mỗi 30 giây xử lý tối đa 50 attempt quá hạn/lượt; đọc/lưu bài cũng xử lý quá hạn. Chỉ attempt mới có `autoSubmitEligible=true` được tự submit: một attempt lịch sử thiếu snapshot không bị âm thầm chấm khi teacher/student mở trang. Không có attempt `CANCELLED`/unlimited trong model hiện tại; `attemptsAllowed` là số nguyên hữu hạn theo validation.

## 6. Objective Grading

Single Choice, Multiple Choice, True/False dùng so khớp tập option ID từ snapshot; đúng trọn bộ mới nhận điểm câu, sai/không trả lời là 0. Score 0 là điểm thật, không phải null. `FILL_BLANK` chỉ được hỗ trợ trong Study Coach và bị từ chối khi tạo/làm Assigned Exam; không nhận điểm từ key rỗng. Exam và Attempt đều giữ nội dung, options, answer key, điểm, giải thích và metadata ảnh; đổi Question Bank không hồi tố bài đã làm. Teacher sửa key lịch sử chỉ qua explicit regrade sau khi Exam đóng.

## 7. Essay Manual Grading

Teacher có quyền và current assignment xem câu hỏi, câu trả lời, điểm tối đa, subtotal khách quan; nhập điểm 0..max, feedback và lý do. Backend kiểm tra Term còn mở, snapshot câu hỏi, trạng thái submitted, điều kiện quyền và điểm. Mỗi lần chấm/sửa điểm Essay ghi GradeRecordAudit với actor, trước/sau, reason. Chấm lại Essay đưa attempt về PARTIAL; chỉ sau explicit Finalize mới cập nhật canonical grade DRAFT. Feedback cho Student chỉ phát sau khi kết quả được công bố và không ở trạng thái chờ tái công bố.

## 8. Final Score

Score cuối = objective subtotal + tổng điểm Essay đã chấm. Partial subtotal chỉ hiển thị cho Teacher, không là điểm cuối hoặc số liệu trung bình báo cáo. Finalize yêu cầu tất cả Essay đã chấm hợp lệ, ghi `finalizedAt`, `finalizedBy`, audit và StudentGrade `GRADED/DRAFT`. Nếu attempt mới còn PARTIAL nhưng đã có attempt cũ FINALIZED, draft theo attempt finalized cũ được giữ nguyên. Passing score là cấu hình tùy chọn của Exam: `passed`/`failed` tính trên điểm được phép thấy, không thay thế evaluation/publication status.

## 9. Result Publication

Teacher thực hiện action Publish Result riêng khi Exam đã mở, chỉ chọn các attempt `FINALIZED` và Term còn mở. Có thể công bố trong lúc Exam đang mở để hỗ trợ lượt 1 đã chấm rồi lượt 2; điều này không tự phát answer key. GradeItem/StudentGrade dùng publication snapshot của Unified Gradebook. Student chỉ xem official grade sau Publish Result; điểm objective tức thời (nếu bật) được gắn nhãn kết quả lần làm, không phải điểm học bạ. Publish retry khi không có thay đổi là no-op; khi có draft mới, republish cập nhật published snapshot có audit. Answer key policy `AFTER_RESULT_PUBLISHED` vẫn chờ `endsAt` để không lộ key giữa giờ thi.

## 10. Multiple Attempts

Canonical grade dùng `LATEST_FINALIZED_ATTEMPT` (mới nhất theo submittedAt, sau đó ID), không lấy partial attempt và không dùng highest score. Kiểm thử tích hợp: attempt 1 = 0, Publish = 0; attempt 2 = 10 tạo canonical DRAFT 10 nhưng published snapshot vẫn 0; Publish lại = 10 và `publishedSourceAttemptId` trỏ attempt 2. Một lượt đang chờ chấm tay không xóa draft từ lượt đã finalized. Attempt limit hữu hạn được thực thi khi Start; không tự sinh lượt do retry.

## 11. Answer Release

`NEVER`, `AFTER_SUBMIT`, `AFTER_EXAM_END`, `AFTER_RESULT_PUBLISHED`. Exam cũ có `showCorrectAnswers=true` được diễn giải an toàn là sau Exam end; false là never. Không trả key trong Exam root dành cho Student. Attempt API chỉ phát key/explanation khi policy cho phép; khi có regrade DRAFT chờ republish thì tạm giữ key, correctCount và feedback mới để không trộn key mới với published score cũ. `AFTER_SUBMIT` có thể cho học sinh xem key trước khi toàn Exam đóng nếu teacher chủ động chọn; UI cảnh báo rủi ro này. `AFTER_RESULT_PUBLISHED` chỉ phát key sau cả Publish Result và `endsAt`.

## 12. Gradebook Integration

Publish Exam → `GradeItem(EXAM)`. Objective finalize hoặc Essay finalize → canonical `StudentGrade(GRADED,DRAFT)`. Publish Result → `PUBLISHED`, lưu raw score và source attempt snapshot. Regrade → draft update; republish → published snapshot mới. Không tạo GradeItem cho Study Coach, Exam bị cách ly hoặc source context không hợp lệ. Term LOCKED/COMPLETED chặn manual grade, finalize, regrade và publish result. Gradebook slot TX/GK/CK không được tự gán; năm, Term, class, subject được giữ từ source đã xác thực.

## 13. Audience / History

Exam mới dùng ExamRecipient snapshot lúc Publish; chuyển lớp sau đó không xóa Attempt/Grade và người vào lớp sau không tự nhận Exam cũ. Teacher report dùng snapshot cho Exam mới; Exam cũ mang `LEGACY_UNKNOWN`, báo cáo ghi cảnh báo và không coi current enrollment là mẫu số lịch sử đáng tin cậy. Archive vẫn đọc được lịch sử. Hai Exam Subject dangling giữ nguyên, không thêm GradeItem/StudentGrade. Không tạo lại audience hoặc maxScore snapshot của lịch sử bằng suy đoán.

## 14. Security

Teacher routes yêu cầu permission tương ứng và current assignment/creator theo rule hiện tại; Student chỉ xem attempt của mình, không thấy Draft Exam, key trước policy hoặc official grade chưa published. Backend kiểm tra quyền, Term và score range, không tin client timer. Manual grade/finalize/regrade/publish không nằm ở Student API. Tích hợp hiện kiểm tra service-level và permission guard hiện hữu; chưa có bộ HTTP E2E riêng thử mọi route mới bằng JWT Student/Teacher trái lớp.

## 15. Changes Implemented

- Backend: `prisma/schema.prisma`, assessment DTO/service/controllers, permission catalog; audit qua GradeRecordAudit và Gradebook service sẵn có. Các field MongoDB mới optional, Prisma Client đã generate; không chạy ghi migration dữ liệu lịch sử.
- Web: teacher cấu hình answer release/passing score, archive, chấm Essay/finalize, regrade key và report metric/filter; student autosave có thứ tự, trạng thái kết quả/feedback/điểm chính thức rõ ràng.
- Mobile: cập nhật API types cho lifecycle/result; Native Exam UI chưa thiết kế lại.
- Test: `test/exam-completion.e2e-spec.ts` là fixture MongoDB rollback-only; unit tests cập nhật cho hạn giờ và bảo vệ attempt lịch sử.

## 16. Test Results

Backend build/lint, 61/61 suites và 667/667 unit tests, Web production build, Mobile typecheck và Web assessment-report/Gradebook/Assignment/Content tests đã chạy. Exam MongoDB integration (1/1) kiểm tra Draft ẩn, publish snapshot/item, start trước/sau lịch bị từ chối, start idempotent, autosave stale, submit retry, payload sau deadline bị bỏ qua, Question Bank sửa không đổi snapshot, Student khác/Teacher chưa được phân công bị từ chối, Essay partial→manual→finalize, regrade giữ published score, republish, multiple attempts 0→10, pass/fail, answer key giữ đến hết giờ, archive/transfer/teacher replacement và Term lock. Unified Gradebook integration (1/1), Assignment HTTP integration (1/1, 76 HTTP checks), Content HTTP integration (1/1) đã chạy riêng; fixture đều rollback/dọn theo test. Web assessment-report 20/20, Gradebook 10/10, Assignment 13/13 và Content 9/9 pass.

Post-audit chỉ đọc sau các integration test: baseline giữ nguyên 1 Gradebook, 0 StudentGradeRecord, 24 Exam, 27 ExamAttempt, 0 Assignment, 15 EXAM GradeItem, 6 DRAFT StudentGrade, 21 audit rows. Duplicate/orphan/invalid scope/source attempt đều 0. Hai Exam Subject dangling vẫn có 2 scored attempts, 0 GradeItem và `alteredContext=0`. Vì truy vấn liên collection không là snapshot transaction, đây là xác nhận aggregate tại thời điểm chạy, không phải cam kết về mọi thay đổi đồng thời.

## 17. Remaining Issues

Question cancellation/excluded-point và chuẩn hóa lại maxScore theo đề lỗi chưa được triển khai; không hard-delete câu lịch sử, cần policy nghiệp vụ trước khi mở chức năng này. Native Exam UI chưa có màn chấm tay/kết quả mới; typecheck không vỡ nhưng Web là UI hoàn chỉnh của task. Legacy Attempt không có snapshot/key đủ tin cậy vẫn cần manual review, auto-submit opt-in không áp dụng hồi tố. Chưa có HTTP E2E độc lập cho mọi route security mới, test auto-submit worker theo đồng hồ thực, hoặc browser E2E offline/refresh; service/Mongo integration và UI type/build đã qua nhưng không thay thế các kiểm thử đó. Notification khi Publish Result chưa bổ sung; Exam publish/update/cancel dùng notification hiện hữu. Sau khi Publish Result giữa giờ, Teacher phải cân nhắc quyền xem điểm; answer key được chặn đến khi Exam đóng. Không có phương án tự động khôi phục audience/maxScore lịch sử hay xử lý hai Exam quarantine.

## 18. Final Conclusion

1. Objective Exam đã hoàn chỉnh chưa? **Có cho Exam mới trên Web**: tạo → publish → làm → auto-grade/finalize → publish result → Gradebook; Mobile UI vẫn deferred.
2. Essay Exam đã hoàn chỉnh chưa? **Có cho Exam mới trên Web**: partial → chấm tay → finalize → publish result; chưa có question cancellation.
3. Submitted còn bị nhầm với Finalized không? **Không**; status nộp và grading status tách biệt.
4. Finalized còn bị nhầm với Published không? **Không**; điểm chính thức chỉ hiện sau explicit publication.
5. Multiple attempts dùng rule nào? **LATEST_FINALIZED_ATTEMPT**; published snapshot cũ giữ đến lần publish lại.
6. Regrade có audit không? **Có**, gồm actor, reason, before/after; regrade objective key explicit và Essay score.
7. Gradebook sync đúng không? **Đúng trong integration Exam mới và regression Gradebook**; không suy diễn legacy/quarantine.
8. Draft score có leak Student không? **Không qua official grade API/UI**; điểm objective tức thời nếu bật được gắn nhãn kết quả lần làm, không là điểm học bạ.
9. Student chuyển lớp có mất Exam history không? **Không** cho Exam có audience snapshot và attempt đã sở hữu.
10. Còn nghiệp vụ Exam cơ bản nào thiếu? **Question cancellation và Native UI chưa làm**; legacy thiếu chứng cứ vẫn cần review, HTTP/browser E2E mở rộng là việc tiếp theo.
11. Có thể chuyển sang Progress/Completion chưa? **Có thể sau khi chấp nhận các giới hạn trên**, nhưng task này dừng tại Exam/Quiz, không tự triển khai Progress/Completion.
