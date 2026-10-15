# Trang riêng cho từng học sinh của phụ huynh

- `/parent/dashboard` chỉ hiển thị danh sách con đã liên kết.
- Chọn con mở `/parent/dashboard/:studentId`. Sổ điểm, điểm danh, lịch kiểm tra và thông báo thuộc học sinh này; nút chọn học sinh khác quay về danh sách.
- API `GET /parent/children/:studentId/overview` kiểm tra liên kết phụ huynh đang hoạt động trước khi đọc dữ liệu. Không tự chuyển sang con khác nếu liên kết không còn hợp lệ.
- Cảnh báo học tập mới có `Notification.studentId` và liên kết trực tiếp vào trang của học sinh. Thông báo chung của lớp/trường vẫn xuất hiện khi áp dụng cho học sinh đang xem.
- Cảnh báo riêng cũ chưa có `studentId` không được suy đoán theo lớp, vì anh/chị/em có thể học cùng lớp. Chạy `npm run parent-notifications:audit` để kiểm tra, rồi `npm run parent-notifications:backfill` để gắn học sinh khi dòng định danh trong thông báo khớp chính xác tài khoản và lớp. Các bản ghi không xác định được giữ nguyên.

Trường mới là tùy chọn trên MongoDB. Chạy `npm run prisma:generate` sau khi cập nhật mã nguồn; nếu Windows đang khóa DLL Prisma, dừng tiến trình backend/worker trước khi tạo lại client rồi khởi động lại.

Kiểm tra frontend: `npm run test:parent`. Kiểm tra backend: `npm run test:parent-child:integration` dùng MongoDB từ `.env`, tạo dữ liệu trong transaction và rollback toàn bộ. Test bao gồm hai con cùng lớp, điểm danh/cảnh báo riêng, thông báo lớp, lịch kiểm tra và từ chối liên kết bị thu hồi.
