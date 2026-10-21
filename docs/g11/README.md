# G11 — Phân tích học tập, minh chứng và can thiệp

Phạm vi: 62 API, 22 model legacy, 13 trang, 2 background jobs và 4 work package trong ledger. Trạng thái được chốt bằng kiểm thử, không theo số route đã khai báo.

Module Go `internal/modules/learning` quản lý analysis, practice, evidence, baseline, nhận định giáo viên, plans/tasks/cohorts, reassessment, support inbox và cache/reminders. Migration mới duy nhất là `tenant/014_learning_evidence.sql`; không thay checksum các migration G00–G10.

- Evidence lấy snapshot từ Exams qua port; chấm lại tạo version mới, không viết lại mốc đã duyệt. Bài có gợi ý, câu lỗi, snapshot không gốc hoặc chưa chấm đầy đủ không được coi là bằng chứng so sánh tự làm.
- Analysis có unique index chỉ cho attempt khác NULL. Phiên bản báo cáo và lịch sử review riêng; feedback/review phải gửi `expectedAnalysisVersion`. Source hoặc review version cũ nhận 409.
- Practice có active pointer/FK, snapshot bất biến và submit first-wins. Retry giữ lượt cũ; EASY mới được dùng hint, assistance được ghi nhận. Đáp án chỉ trả khi đã nộp, lịch công bố bài nguồn vẫn có hiệu lực.
- Giáo viên tạo draft theo cá nhân/nhóm, duyệt publish có version, chốt tiêu chí/ngưỡng, chỉnh nhiệm vụ và hủy có lịch sử. Điểm luyện được chấm ở server; xác nhận đã đọc là tự báo cáo, không suy diễn đã hiểu. Bài luyện MATERIAL phải đạt ngưỡng đã giao để hoàn thành.
- Reassessment cần tối thiểu 2–50 câu mới cùng mục tiêu, không trùng câu baseline/đánh giá trước, đúng lớp/môn/học sinh/quy tắc chấm và giáo viên xác nhận tương đương. Kết quả thiếu không tính là 0 hay là cải thiện; giữ baseline đã đóng băng trong plan.
- Inbox kiểm tra lại chủ sở hữu và enrollment, có trạng thái/đã đọc, message append-only, thông báo nội bộ trong cùng transaction. Không gửi email bên ngoài.
- `learning.subject-support-cache.v1` làm mới cache theo input hash/lease; `learning.review-reminder.v1` chạy lúc 18:00 Asia/Ho_Chi_Minh. Scheduler phát outbox; worker xử lý qua Asynq, kiểm tra lại tenant, tài khoản, quyền, phân công/enrollment và source release. Nhắc có unique tenant+student+local date và khoảng cách 1/3/7 ngày theo dữ liệu gần nhất.

Dùng `make test-g11` để kiểm lại; Xem [quy tắc và giới hạn](#van-hanh).

<a id="van-hanh"></a>

## Vận hành G11

Frontend tiếp tục `npm run dev:saas`, same-origin `/api/v1`. Backend cần migration tenant 014 cùng image API/worker/scheduler mới; binary cũ sẽ bị schema fencing từ chối. Chạy `make migrate` bằng migration role rồi khởi động lại các process Go. Không đặt khóa Gemini trên frontend.

AI/RAG dùng provider/quota/S3/pgvector/Poppler của G10. Không có provider hoặc tài liệu thì báo cáo bài thi chỉ dùng số liệu và hiển thị trạng thái thiếu nguồn/fallback. Chuẩn bị bộ câu từ PDF cần provider và tài liệu thực, không tạo câu giả để thay thế lỗi. Chỉ PDF có lớp chữ, tối đa 10 MiB; không OCR hay suy luận từ ảnh câu hỏi. Không coi trích dẫn nguyên văn là kiểm chứng sư phạm tự động.

Schema gửi Gemini cho `EXAM_STUDY` và `MATERIAL_STUDY` mô tả giới hạn mảng bằng lời để tránh lỗi 400 do nhiều mảng có giới hạn lồng nhau. Backend vẫn kiểm tra schema đầy đủ (số nhóm, 1–3 câu mỗi nhóm, 4 phương án, 1 đáp án đúng, giới hạn nguồn và trích dẫn) trước khi lưu. `ai_operations.error_code` ghi lỗi provider nếu tác vụ thất bại; trạng thái báo cáo `FALLBACK` không có nghĩa là đã tạo được lộ trình hoặc bộ câu hỏi mới. Không lưu/log nội dung lỗi thô từ provider, khóa API hoặc tài liệu trong log chẩn đoán.

Chuẩn bị material plan lấy lượt nộp gần nhất đã được phép xem đáp án của tối đa 20 đề công bố cùng lớp/môn do giáo viên phụ trách. Tối đa 20 câu sai khác nhau mỗi bản chuẩn bị và 1–3 câu mới cho mỗi nhóm; phân tích bài thi dùng tối đa 3 PDF đã công bố trong khóa học. Material plan tách theo học sinh, tài liệu và phiên bản nguồn; bộ câu cũ không bị ghi đè khi nguồn đổi. Nguồn chưa công bố, học sinh đã rời lớp hoặc tài liệu bị ẩn không được dùng để phát sinh hoạt động mới. Khi đọc practice/material plan, kiểm lại lịch công bố đáp án nguồn.

`GET subject-support` kiểm tra quyền và tính input version hiện tại trước khi dùng cache. Policy dùng lựa chọn lượt đã chấm của Exams (HIGHEST_FINALIZED), thống nhất báo cáo lớp/sổ điểm Go. Bài chưa nộp được đếm quá hạn, không đổi thành điểm 0. Một bài có điểm đầy đủ dưới 50% là tín hiệu hỗ trợ hiện tại; xu hướng cần ít nhất ba bài. Thiếu dữ liệu được ghi rõ. Theo dõi nhiều môn không suy ra xếp loại chính thức.

`GET /exams/support/overview` trả một scope cho từng `courseOfferingId`, kèm `term`, `sectionKey` và `displayName`; cùng lớp/môn ở hai học kỳ hoặc nhóm không bị gộp. Bài neo phải đã mở và nằm trong khoảng ngày chọn. Báo cáo chi tiết lấy phạm vi từ bài neo; danh sách học sinh, đề, PDF và input version của cache đều theo lớp môn học đó. Link chi tiết giữ `courseOfferingId`; `GET /learning-plans/teacher/scopes/:classId/:subjectId` gửi header `X-Course-Offering-ID` để đọc đúng lộ trình. Link cũ thiếu ID khi có nhiều scope yêu cầu chọn lại từ danh sách.

Worker làm mới cache khôi phục `courseOfferingId` từ báo cáo đã lưu trước khi tìm đề; cache cũ chưa có phạm vi nhưng đã có lớp môn học được loại bỏ để tính lại theo yêu cầu, không tự chọn học kỳ/nhóm. Link mở tài liệu trong nhiệm vụ và trang luyện tập giữ ID từ bài nguồn; bản xem nhiệm vụ cũ cũng được dựng lại link có phạm vi khi đọc.

Nhận xét bài thi có draft và published comment riêng. Lưu draft không làm mất nhận xét học sinh đang thấy và không tự công bố điểm. Review AI giữ original/effective/version/history; sửa câu luyện không viết lại snapshot đã tạo. Nhận xét cải thiện dùng số liệu server đã tính, ghi nguồn FALLBACK và không suy luận quan hệ nhân quả.

Các job chỉ gửi notification nội bộ. Scheduler bù trong cùng ngày sau 18:00; job của ngày cũ được bỏ qua, không gửi dồn. Claim delivery và notification cùng transaction; retry/concurrency không phát sinh trùng. Khóa lease cache được kiểm lại trước commit; cache không vượt qua kiểm tra quyền mới. Raw test logs ở `/tmp/estude-g11-evidence`, không đưa vào Git. Live provider quality/cost, tải lớn và production cutover thuộc G13.
