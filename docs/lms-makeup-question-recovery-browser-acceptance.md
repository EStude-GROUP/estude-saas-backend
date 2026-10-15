# Thi bù đề riêng, câu hỏi lỗi và nghiệm thu trình duyệt

**Quyết định 04/10/2026:** Người dùng tạm ngừng CourseOffering, giữ nguyên code/schema và safety gates; các công việc LMS tiếp theo dùng Lớp + Môn + Học kỳ hiện hữu, không đợi Course cutover. Không thay `.env` hoặc ghi DB/S3 khi ghi nhận quyết định. Xem [phạm vi tạm ngừng](lms-course-offering-implementation-progress.md#quyết-định-hiện-hành--tạm-ngừng-từ-04102026). Kết quả nghiệm thu Exam ngày 03/10 bên dưới không thay đổi.

Ngày 03/10/2026. Tiếp nối [ngoại lệ học tập](lms-calendar-learning-exceptions-implementation.md) và [Exam/Attendance/học kỳ](lms-exam-attendance-concurrency-verification.md).

**Kết luận:** đã triển khai backend/Web và kiểm thử Teacher/Student trên Chrome thật với **API mô phỏng**. Backend unit và Web component/build đạt. Chưa nghiệm thu HTTP/Mongo thật cho tính năng Exam mới; không dùng kết quả trình duyệt mô phỏng để tuyên bố production-ready.

## Phạm vi và an toàn dữ liệu

- Chỉ mở rộng Assigned Exam legacy và Progress liên quan; không cutover CourseOffering, tự duyệt mapping legacy hoặc mở context Course-owned đang bị chặn.
- Không kết nối/ghi DB hoặc S3, migration, backfill, thay index, `db push`, đổi `.env` hay bật Course flags trong lượt này. Quyền fixture rollback-only trước đây dành cho Resource không được tự mở rộng sang Exam.
- Schema thêm `Exam.makeupOfExamId` và `makeupContext` nullable; đã validate/generate Prisma client cục bộ. Không apply schema vào DB. Môi trường triển khai cần generate client và kiểm chứng runtime/transaction riêng.

## Thi bù bằng đề riêng

1. Từ bài gốc đã kết thúc, giáo viên chọn rõ học sinh và ghi lý do; danh sách chỉ gồm tài khoản học sinh active còn trong lớp. Không tự giao cho cả lớp hoặc cho học sinh đã rời lớp.
2. Soạn đề riêng bằng wizard hiện hữu, dùng câu hỏi khác **ID câu hỏi bài gốc đã phát**. Giữ nguyên giáo viên/lớp/môn/học kỳ/bài học; lịch bắt đầu và kết thúc phải nằm trong cùng học kỳ và ở tương lai khi tạo.
3. Tạo bản nháp trước, rồi phát đề. Request key và hash payload chống tạo trùng khi gửi lại; cùng key với nội dung khác bị từ chối. Khi phát đề, kiểm tra lại phiên bản/context bài gốc, cột điểm và audience còn hợp lệ.
4. Thi bù chỉ có ExamRecipient cho học sinh đã chọn. Student không nhận danh sách audience, lý do nội bộ hoặc hash yêu cầu. Luồng mở lượt, deadline cá nhân, tiếp tục và lịch sử vẫn qua guards hiện hữu.
5. Không tạo cột điểm hoặc nghĩa vụ hoàn thành thứ hai. Bài gốc và các đề thi bù đã phát cùng chọn **điểm cao nhất trong lượt SUBMITTED + FINALIZED**, so theo tỷ lệ và quy đổi về thang điểm gốc. Ví dụ 4/5 ở đề thi bù tương đương 8/10 ở cột điểm gốc. Tiến độ PASSED cũng quy đổi theo thang bài gốc.
6. Điểm mới/chấm lại cập nhật bản dự thảo; điểm đã trả giữ nguyên đến khi giáo viên trả điểm tiếp. Student receipt quy đổi điểm đã trả về thang của attempt đang xem, không hiển thị sai kiểu 8/5.
7. Không xóa bài gốc khi còn đề thi bù chưa xóa; không lưu trữ bài gốc khi còn đề thi bù chưa lưu trữ. Lưu trữ đề thi bù không lưu trữ cột điểm gốc.

Mọi mutation mới chạm phân công giáo viên và rào chắn Term/Year trong transaction. Học kỳ khóa, bài gốc thay đổi hoặc audience không còn hợp lệ bị từ chối; không tự mở khóa học kỳ.

## Xử lý câu hỏi lỗi

Giáo viên chọn câu, cách xử lý và lý do:

| Cách xử lý | Tác động |
| --- | --- |
| Sửa đáp án đúng | Chấm lại theo key mới; chỉ cho loại câu có đáp án lựa chọn và key hợp lệ. |
| Cho điểm toàn câu | Mọi bài đã nộp được điểm câu này, kể cả bỏ trống; không tính là câu trả lời đúng. Có thể áp dụng cho câu tự luận lỗi. |
| Loại câu khỏi điểm | Bỏ điểm câu lỗi khỏi tử/mẫu, quy đổi phần còn lại về tổng điểm gốc; không cho loại toàn bộ đề. |

- Chỉ xử lý bài đã kết thúc, có snapshot/context chấm lại hợp lệ; còn lịch riêng chưa hết hoặc attempt IN_PROGRESS thì dừng. Không tự suy đoán dữ liệu lịch sử thiếu snapshot/thang điểm.
- Dùng `expectedUpdatedAt`, kiểm tra lại nguồn trong transaction và CAS từng attempt/Exam; tab cũ hoặc chấm đồng thời trả 409. Timestamp nguồn tăng ít nhất 1 ms để một quyết định cũ không được áp dụng lại trong cùng mili-giây.
- Giữ câu trả lời, điểm chấm tay và nhận xét; cập nhật snapshot/chính sách điểm có audit trước/sau. Câu tự luận được cho điểm/loại khỏi đề không còn chặn FINALIZED; câu tự luận khác vẫn phải chấm đủ.
- Tính lại điểm cao nhất trên nhóm bài gốc/thi bù. Audit ghi người xử lý, lý do, quyết định và điểm trước/sau. Chấm lại **không tự trả điểm**; Web có nút “Trả điểm sau khi chấm lại” riêng.
- Sau quyết định xử lý câu lỗi, không mở lại lịch thi trên cùng đề; giáo viên phải tạo đề riêng. Phân tích đúng/sai không coi câu được cấp điểm hoặc loại khỏi đề là bằng chứng năng lực.

## API và UI

- `POST /exams/:id/makeup`: quyền `exams.create`, kiểm tra quyền đối tượng/phân công; tạo bản nháp và danh sách học sinh chỉ định.
- `POST /exams/:id/question-resolution`: quyền `exams.submissions`, gồm questionId/mode/reason/expectedUpdatedAt và key nếu sửa đáp án.
- Endpoint regrade key cũ chuyển vào cùng nghiệp vụ xử lý câu lỗi; trả điểm dùng endpoint hiện hữu.
- Teacher: hai khu vực thu gọn “Tạo đề thi bù riêng”, “Xử lý câu hỏi lỗi”; roster chỉ tải khi mở. Wizard không cho đổi context hay chọn lại câu bài gốc.
- Student: nhãn “Thi bù · đề riêng”, tên đề hiển thị rõ trong màn hướng dẫn, giải thích cột điểm chung; receipt có thông báo khi câu lỗi được chấm lại.

## Bằng chứng kiểm thử

### Backend/Web local

- Backend full unit **76 suites / 953 tests pass**; trong đó 19 test recovery và 3 test Progress thi bù mới. Có ba cách chấm lại, tự luận lỗi, stale/CAS, lịch cá nhân/attempt đang làm, Term khóa, snapshot lệch, không loại toàn đề, audience chọn riêng, phát đề không tạo cột điểm thứ hai và điểm cao nhất quy đổi.
- Web full component/unit **162/162 tests pass**, gồm nhóm targeted **17/17**: recovery 6, results overview 3, submissions 4, learning exceptions 4. Kiểm tra lazy roster, từng mode, reason/version, trả điểm tách biệt và 409 không báo thành công.
- Prisma validate/generate cục bộ, backend build/scoped ESLint, Web scoped ESLint và Next production build/typecheck đạt. Component tests dùng mocks; không chứng minh Mongo isolation hoặc API auth thật.

### Chrome thật, API mô phỏng

Harness: [exam-recovery-browser-acceptance.cjs](../../estude-frontend/scripts/exam-recovery-browser-acceptance.cjs). Chạy built Next trên cổng localhost riêng và Chrome headless **154.0.8037.93** với hồ sơ tạm; chặn API/network ngoài phạm vi mock, không dùng tài khoản thật hoặc browser profile người dùng.

| Kịch bản | Kết quả |
| --- | --- |
| Teacher chọn câu lỗi, gửi quyết định, nhận kết quả và chủ động trả điểm | PASS |
| Teacher chọn một học sinh, soạn bằng câu mới, lưu và phát đề thi bù | PASS |
| Student thấy nhãn/tên đề, mở hướng dẫn, bắt đầu, chọn đáp án, tự lưu, xác nhận nộp và nhận receipt | PASS |
| Teacher gặp API mock 409 do khóa học kỳ; hiển thị lỗi, không báo chấm lại thành công | PASS |
| Receipt trên viewport 390×844 không tràn ngang | PASS — không phải nghiệm thu điện thoại native |

Không có unexpected API call hoặc lỗi runtime được harness ghi nhận. Ảnh và `summary.json` lưu cục bộ tại `estude-frontend/.browser-artifacts/exam-recovery/` (gitignored), gồm Teacher recovery/makeup/409 và Student list/detail/attempt/receipt. Hồ sơ Chrome tạm và các tiến trình do test tạo được dọn sau chạy; không xóa dữ liệu người dùng.

Chạy lại sau build, từ thư mục frontend:

```powershell
npm.cmd run build
node scripts/exam-recovery-browser-acceptance.cjs
```

Harness mặc định dùng Chrome đã cài trên Windows; có thể đặt `ESTUDE_BROWSER_PATH` cho đường dẫn khác. Sandbox hiện tại cần quyền chạy Chrome ngoài sandbox do GPU process bị chặn, không cần tắt sandbox trình duyệt.

## Giới hạn và cổng nghiệm thu còn lại

1. Chưa có HTTP/auth/transaction Mongo thật cho Exam mới hoặc chạy Teacher/Student với backend thật. Cần fixture Exam được duyệt riêng và cleanup/rollback được kiểm chứng; không suy rộng phê duyệt Resource.
2. Chỉ Chrome headless với API mock; chưa Firefox/Safari, thiết bị Mobile native, phụ huynh hoặc concurrency trên Mongo thật. Lỗi 409 trình duyệt là mô phỏng, không phải bằng chứng khóa đồng thời ở DB.
3. Không dùng helper thông báo toàn lớp cho đề thi bù audience riêng, để tránh gửi sai người. Đề hiển thị qua Exam/Calendar hiện hữu; chưa có tự gửi thông báo riêng cho học sinh/phụ huynh được chọn.
4. Kiểm tra câu khác dựa trên ID bài gốc, chưa so nội dung tương đương hoặc chống trùng giữa nhiều đề thi bù. Không cam kết chống lộ đề bằng phân tích ngữ nghĩa.
5. Cache phân tích AI đã lưu không tự bị xóa/chạy lại; giáo viên cần làm mới sau chấm lại. Cần benchmark truy vấn nhóm bài gốc/thi bù và quy mô chấm lại trước rollout lớn; không tự tạo index hoặc migration.
6. Không hỗ trợ loại toàn bộ đề, hủy bài hồi tố hoặc phục hồi mục đã lưu trữ bằng thao tác này. Không thay chính sách học mới/tiếp tục/lịch sử, không mở CourseOffering trước mapping/cutover được duyệt.

Đây là bàn giao code đã kiểm thử và **nghiệm thu UI trên browser với API mock**, chưa phải nghiệm thu LMS end-to-end trên dữ liệu thật.
