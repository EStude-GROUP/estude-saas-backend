# Nghiệm thu G07

[Manifest](evidence/results.json) ghi hash source/log, 23 API với HTTP success status của contract G00, 4 model, 11 trang, 4 work package và 1 luồng nền. Route tồn tại chưa đủ để nghiệm thu.

| Gate | Bằng chứng hành vi |
|---|---|
| SC-033 kiểm lại từ G06 | Đề công bố và lượt đang làm giữ câu/ảnh sau sửa/xóa ngân hàng; signed private read, không lộ đáp án |
| SC-034 start race | Hai start cùng context chỉ có một IN_PROGRESS, resume ổn định |
| SC-035 save/submit/timer | Autosave cũ không ghi đè, field giả bị chặn; submit và timer race chỉ chốt một lần, bỏ payload muộn; rollback không ghi lệch điểm/audit |
| SC-036 expiry catch-up | Outbox critical, inbox giao trùng, sweep chốt lượt bị bỏ lỡ bằng autosave và không chấm lại |
| SC-037 manual grading/publish | PARTIAL không thành 0; thiếu tự luận không finalize; điểm và feedback đã công bố giữ nguyên khi chấm lại cho tới công bố tiếp |
| SC-038 faulty question | Sửa khóa, full credit, exclude quy đổi thang điểm gốc; CAS chống bản cũ, chặn loại hết câu, giữ snapshot công bố |
| SC-039 phần G07 | Thi bù idempotent, audience riêng, giữ ID cột nguồn đã gắn sổ điểm, highest normalized finalized; quyền/phân công/học kỳ kiểm lại |

SC-039 cần kiểm lại official slot/report ở G08. G07 chỉ có grade source core, không tạo bảng mapping giả để gọi là điểm chính thức. Tương tự completion port chỉ là quan sát dữ liệu nguồn cho G08, chưa tính tiến độ tổng hợp.

20 nhóm integration G07 còn kiểm PIN/update/delete/archive, late enrollment/grant revision, continuation lịch sử sau rời lớp, ảnh gốc đã xóa, thu hồi quyền/đổi giáo viên, khóa provenance/publication tại DB và thông báo cập nhật/hủy đề với phụ huynh đã hủy liên kết. Hồi quy nền/G01–G06/console giữ 107 nhóm, tổng 127. Bộ kiểm tra gồm 25 Go unit với race detector, 257 frontend test, ESLint, Next production build, 57 route Chrome G02–G07, Docker image và container smoke.

Chrome thực hiện defaults → tạo câu tự luận → tạo/sửa/công bố đề → start/autosave/reload/submit → chấm/finalize → kiểm riêng tư điểm nháp → công bố/xem feedback. Không mock điểm hoặc API nghiệp vụ, không gọi AI/intervention G10/G11.

Không nghiệm thu provider production, official reporting/completion G08, notification/chat/calendar đầy đủ G09, AI G10/G11 hoặc release/backup/load G13 trong G07. Xem giới hạn theo phase trong manifest.
