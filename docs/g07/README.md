# G07 — Bài thi, lượt làm bài và chấm thi

Phạm vi G07 gồm 23 API, 4 model, 11 trang trường học, 4 work package và tác vụ hết giờ bài thi. [Contract](API.md), [vận hành](OPERATIONS.md), [nghiệm thu](ACCEPTANCE.md), [manifest bằng chứng](evidence/results.json).

Giáo viên tạo đề từ ngân hàng riêng, gắn lớp/môn/học kỳ, công bố cho danh sách học sinh được chụp tại thời điểm phát đề. Đề và lượt làm giữ nội dung, đáp án, phân loại và ảnh độc lập với câu hỏi gốc. Học sinh chỉ nhận nội dung câu hỏi khi bắt đầu lượt hợp lệ; đáp án đúng/lời giải tuân theo chính sách trả đáp án.

Go kiểm tra thời gian và quyền trong transaction. Start/resume chỉ có một lượt đang làm; autosave có thứ tự theo từng câu; submit và worker hết giờ dùng cùng hàm finalize. Tự luận chưa chấm đủ là PARTIAL, không phải điểm 0. Cột điểm nguồn lấy lượt FINALIZED có tỷ lệ điểm cao nhất trong gia đình đề gốc/thi bù; chưa có cấu hình sổ điểm thì giữ PENDING_GRADEBOOK_CONFIGURATION.

Kết quả công bố là snapshot chỉ thêm mới, có thứ tự PostgreSQL cấp. Chấm lại tự luận, sửa đáp án, full credit hoặc loại câu chỉ thay điểm nháp cho đến khi công bố lại. Thi bù có câu hỏi và danh sách riêng, request key/hash chống tạo trùng, giữ cột điểm gốc. Không phát đề thi bù cho cả lớp.

Bàn giao nội bộ được kiểm tra theo G07.1 (đề/defaults/snapshot), G07.2 (attempt/deadline), G07.3 (grading/publication/report), G07.4 (recovery/makeup/exception). Các checkpoint API nằm trong `evidence/g071-checkpoint.txt`, `g072-checkpoint.txt`, `g074-checkpoint.txt`; manifest cuối là bằng chứng hiện hành.

Sổ điểm cấu hình/slot chính thức, báo cáo học kỳ và tính tiến độ tổng hợp thuộc G08; cần kiểm lại SC-039 khi có official slot. Thông báo thay đổi đề đã được ghi nguyên tử cho học sinh được giao và phụ huynh còn liên kết, nhưng lịch/thông báo đầy đủ/realtime thuộc G09. AI và can thiệp học tập thuộc G10/G11; trang G07 chạy Go không gọi các API đó.
