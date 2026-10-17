# Vận hành G08

Migration tenant `009_gradebook_progress.sql` bổ sung cấu hình/mapping/nhận xét/snapshot nhập tương thích, đánh giá bằng nhận xét và lịch sử hoàn thành. Control 001–004 và tenant 001–008 giữ nguyên checksum. Dùng owner để migrate, sau đó cập nhật API, worker, dispatcher, scheduler, control và provisioner cùng phiên bản. Runtime từ chối schema khác phiên bản.

```bash
make build
make migrate
make up
make control-up
make ps
```

Giữ biến môi trường và volume hiện có. Không chạy `down --volumes` trên dữ liệu local. Frontend vẫn `npm run dev:saas`, `NEXT_PUBLIC_API_URL=/api/v1`; vào `admin.<tenant>.localhost:8091` để cấu hình sổ điểm trong Quản lý lớp, `teacher.<tenant>.localhost:8091` để nhập/công bố điểm và xem tiến độ, `student.<tenant>.localhost:8091/student/grades` để đọc kết quả. SaaS admin giữ project/control API riêng.

Học kỳ UPCOMING cho cấu hình và chuẩn bị hoạt động; ACTIVE cho học/nộp/chấm; COMPLETED cho chấm và công bố nốt bài cũ; LOCKED hoặc năm học COMPLETED chặn sửa điểm. Tiến độ mới chỉ được ghi trong học kỳ đang mở; đọc lịch sử vẫn được phép. Checklist liệt kê cửa sổ nộp/thi còn mở, lượt thi đang làm, bài chưa chấm/trả, điểm nháp và nguồn chưa được cấu hình sổ. Không yêu cầu mọi hoạt động nội bộ có cột TX/GK/CK.

Khi import báo revision cũ, tải lại mẫu và đối chiếu trước khi lưu. Preview có lỗi từng dòng không ghi dữ liệu; bulk từ chối toàn bộ nếu bất kỳ dòng nào lỗi hoặc một cột đang dùng nguồn Assignment/Exam. Mẫu nhập chỉ chứa học sinh đang học; kết quả lịch sử vẫn được đọc trong báo cáo. Tệp tối đa 5 MiB/500 học sinh, không nhận công thức. Không sửa điểm nguồn qua SQL để bỏ qua audit.

```bash
make test-g08
make verify-g08
```

Bộ kiểm tra chạy API trước, sau đó mở fixture Chrome riêng để giải phóng bộ nhớ của bài import tài khoản lớn.

`ESTUDE_G08_API_ONLY=1 make test-g08` chạy toàn bộ API regression bằng PostgreSQL/Redis/S3 fixture cô lập. `ESTUDE_G08_SKIP_BUILD=1` chỉ dùng khi đã build FE Go từ đúng source. Manifest G00–G07 giữ snapshot lịch sử; verifier cũ có thể báo source đã đổi, không ghi đè bằng chứng cũ. Provider thật, TLS/restore/load và nghiệm thu toàn hệ thống thuộc G13.
