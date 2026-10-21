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

## Nâng cấp sổ điểm hai luồng

Chạy migration tenant `020_dual_gradebooks.sql` bằng owner trước khi chạy phiên bản API/frontend này. Migration chuyển sổ hiện có sang DUAL, giữ số cột theo kế hoạch cũ và mặc định hệ số 1/2/3. Những nguồn từng ánh xạ trực tiếp sang điểm học kỳ được chụp từ điểm đã công bố, quy đổi về thang 10, thành cột độc lập. Điểm nháp của nguồn không bị công bố qua migration.

Admin cấu hình trong **Môn học theo lớp → Chỉnh sửa → Cấu hình sổ điểm**. Giáo viên dùng hai tab ở sổ điểm; học sinh/phụ huynh dùng hai tab trong báo cáo điểm. Nhập/import học kỳ lưu nháp, cần thao tác công bố riêng. Thay hệ số tính lại trung bình trên điểm đã công bố, nên cần rà soát cấu hình trước khi thay đổi.

Kiểm thử API mới: `ESTUDE_TEST_RUN='TestDualGradebooks|TestG08Gradebook|TestCourseWorkspace' bash scripts/test-g01.sh`. Bao gồm riêng tư bản nháp/nhận xét, quy đổi/hệ số, CAS, ranh giới tenant/quyền, thu hồi liên kết phụ huynh và nâng cấp dữ liệu nguồn đã công bố.
