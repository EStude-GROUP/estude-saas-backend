# Rà soát nghiệp vụ EStude — 28/10/2026

## Cập nhật khắc phục

Đã sửa ba phát hiện trong mã nguồn: kiểm tra trước khi archive môn ở cả hai API; admin trường cấp lại mật khẩu tạm không cần email, thu hồi phiên/OTP và bắt đổi mật khẩu; tải đủ trang tài khoản cho bộ chọn giáo viên và học sinh. Các phần bên dưới giữ lại ghi nhận trước sửa để đối chiếu.

Kiểm chứng sau sửa: toàn bộ 26 nhóm integration backend qua với race detector; ca bổ sung công bố điểm sau khi đóng môn cũng qua. Frontend có 412 test, lint/typecheck/build qua; Go test và go vet toàn project qua. Các case mới kiểm tra cả OTP/refresh cũ bị vô hiệu, trạng thái khóa được giữ và quyền admin/khác tenant bị chặn.

Kiểm tra hồi quy nằm trong `tests/integration/business_flow_fixes_test.go`, `tests/integration/course_workspace_test.go` và các test frontend `account-directory`, `account-password-reset`, `account-recovery`, `course-offering-editor`. Triển khai cần migration tenant 025; bộ thay đổi hạn mức trước đó vẫn cần control 017. Chưa triển khai hoặc sửa dữ liệu production trong lượt khắc phục.

## Kết luận

Các luồng lõi đã có triển khai xuyên suốt và bộ hồi quy hiện tại đều qua. Tuy nhiên, chưa nên coi hệ thống đã sẵn sàng vận hành rộng rãi: đã tái hiện một lỗi kẹt kết thúc học kỳ, một lỗi bộ chọn khi vượt 100 giáo viên, và xác định một khoảng trống khôi phục tài khoản không có email.

Có thể tiếp tục pilot có kiểm soát sau khi xử lý các điểm dưới đây và chạy UAT theo kịch bản sử dụng của trường. Kết quả này là rà mã nguồn + kiểm thử fixture; không thay thế nghiệm thu người dùng, đo tải hay kiểm chứng mọi nhà cung cấp thật.

Phạm vi mã nguồn: ba project estude-backend, estude-frontend và estude-saas-admin. Backend HEAD a91fc8286b3b180fa8cc25c0d8f31a31cf78fb7d; có thay đổi hạn mức riêng cho trường đang chờ triển khai trong working tree. Không chỉnh nghiệp vụ hoặc dữ liệu production trong lượt rà soát này.

## Phạm vi đối chiếu

Dùng MIGRATION_PLAN.md và acceptance G00–G12 làm nền, kết hợp đặc tả cập nhật của lớp môn học, sổ điểm DUAL, online sessions, bán gói và domain. Những tuyên bố cũ về CourseOffering còn pause hoặc chỉ dùng INTERNAL không còn phản ánh code hiện hành; không coi đó là chức năng thiếu.

Luồng được rà: tạo trường/gói/domain → cấp tài khoản/phân quyền → năm/học kỳ/lớp/môn/phân công → nội dung/bài tập/thi → điểm danh/điểm/công bố → phụ huynh/lịch/thông báo/chat → kết thúc học kỳ. AI và Study Coach được đối chiếu ở mức quyền/quota/luồng nền và bộ test có sẵn.

Không đưa học phí học sinh, tuyển sinh, nhân sự/lương, kế toán trường, SMS, tạo phòng Meet/Zoom qua provider, nhập MongoDB cũ hoặc chia nhóm ngoài cấu hình hiện tại thành yêu cầu phải bổ sung.

## 1. P1 — Lưu trữ môn học có thể làm học kỳ không thể chốt

**Bằng chứng:** đã tái hiện trên PostgreSQL cô lập, dùng runtime role hạn chế và các service nghiệp vụ thật.

Các bước đã chạy:

1. Tạo môn học đang mở, có giáo viên chính và học sinh ghi danh.
2. Tạo buổi điểm danh OPEN, giáo viên lưu đầy đủ trạng thái PRESENT cho học sinh thành công, chưa finalize.
3. Admin đóng môn rồi lưu trữ; cả hai thao tác vẫn thành công.
4. Giáo viên finalize buổi điểm danh: bị từ chối với “Lớp môn học không còn cho phép thao tác này”.
5. Kiểm tra chốt học kỳ vẫn báo “Buổi điểm danh chưa chốt”. Mở lại môn bị từ chối vì đã lưu trữ.

**Nguyên nhân:** transitionCourseTx chuyển CLOSED → ARCHIVED mà không kiểm dữ liệu còn cần xử lý. Các writer học vụ chặn ARCHIVED, còn closure học kỳ vẫn bắt buộc nguồn dữ liệu phải chốt. Có thể tạo trạng thái không có đường khắc phục qua thao tác thông thường.

**Vị trí:** internal/modules/academic/course_configuration.go:216; internal/modules/academic/assignment_port.go:49; internal/modules/attendance/service.go:297 và :434. Cả ChangeCourse và ConfigureCourse dùng chung transitionCourseTx; sửa chặn ở backend để bao phủ hai đường.

**Đề xuất:** chặn lưu trữ khi còn buổi điểm danh chưa chốt, bài đang làm, bài nộp/điểm/nhận xét chưa xử lý hoặc công bố. Trả danh sách nguồn còn vướng theo môn. Giữ CLOSED cho giai đoạn giáo viên hoàn tất chấm/chốt; chỉ ARCHIVED khi đủ điều kiện. Đánh giá một đường khôi phục có audit cho trường hợp đã lưu trữ nhầm, không mở lại dữ liệu của học kỳ đã khóa tùy ý.

**Tiêu chí kiểm tra sau sửa:** archive bị từ chối với nguồn cụ thể khi còn điểm danh OPEN; sau finalize archive thành công. Rà tương tự assignment, exam, gradebook và thao tác đồng thời. Tái hiện hiện tại chứng minh trực tiếp trường hợp điểm danh; các nguồn khác cần ca kiểm tra riêng.

## 2. P2 — Bộ chọn giáo viên và một luồng liên kết phụ huynh bị cắt ở 100 tài khoản

**Bằng chứng giáo viên:** component thật CourseOfferingPanel, API fixture trả 100 items, total=101, totalPages=2. Form “Thêm môn cho lớp” chỉ có 100 lựa chọn, không có giáo viên thứ 101 và không tải trang tiếp theo. Ô tìm kiếm của bộ chọn chỉ có tập dữ liệu đã tải nên không khắc phục được.

**Vị trí:** estude-frontend/components/admin/course-offering-panel.tsx:145–150, lựa chọn tạo ở :305; cùng mảng teachers được đưa sang editor. Giáo viên đã phân công có thể được editor bổ sung từ members, nhưng không thể chọn giáo viên mới nằm ngoài trang đầu. Tên/tìm kiếm giáo viên trong bảng cũng thiếu dữ liệu tương ứng.

**Cùng mẫu lỗi:** estude-frontend/components/admin/account-management-panel.tsx:372–383 chỉ lấy page=1&limit=100 cho học sinh liên kết trong popup sửa phụ huynh. Học sinh ngoài trang đầu không chọn được ở đây. Trang ParentStudentLinksPanel riêng đã có tìm kiếm server nên vẫn có đường xử lý tạm; không kết luận toàn bộ chức năng liên kết phụ huynh bị hỏng.

**Đề xuất:** tái sử dụng bộ tìm tài khoản phía server có debounce/phân trang; giữ riêng các lựa chọn đã chọn. Dùng chung giữa tạo/sửa môn và các điểm liên kết phụ huynh để không phát sinh giới hạn khác nhau.

**Tiêu chí kiểm tra sau sửa:** 101+ giáo viên, 1.000+ học sinh; tìm theo tên/tài khoản, chọn tài khoản ngoài trang đầu, sửa giáo viên hiện có, và không mất lựa chọn khi đổi truy vấn.

## 3. P2 — Luồng “không có email, liên hệ nhà trường” thiếu thao tác hỗ trợ tương ứng

**Bằng chứng mã nguồn:** first_login.go:13 cho phép hoàn tất đổi mật khẩu mà không cần email. Trong otp.go:103, gửi OTP reset chỉ hợp lệ khi tài khoản có email đã lưu. UI password-recovery-page.tsx:101–102 hướng dẫn người không có email liên hệ nhà trường.

Nhưng identityRoutes chỉ có reset bằng OTP, tự đổi mật khẩu, cập nhật profile/trạng thái/role; không có thao tác nhà trường đặt lại mật khẩu cho STUDENT/TEACHER/PARENT. Màn quản lý tài khoản không có nút này. Chức năng reset ở SaaS Console hiện chỉ dành cho ADMIN trường. Đổi cấu hình mật khẩu mặc định cũng không phải reset mật khẩu tài khoản đã đổi riêng.

**Tác động:** tài khoản được cấp và đổi mật khẩu thành công, chưa có email hoặc mất quyền truy cập email, sau đó quên mật khẩu: không có quy trình khôi phục đầy đủ trên giao diện nhà trường. Backend cho admin cập nhật email profile là khả năng khác, không thay thế quy trình hỗ trợ có xác minh và audit rõ ràng.

**Đề xuất:** bổ sung thao tác admin trường cấp lại mật khẩu tạm cho đúng tenant và các vai trò được phép; quyền riêng, audit, thu hồi phiên và xử lý yêu cầu đổi mật khẩu lần tiếp theo theo chính sách đã chốt. Không cần bổ sung SMS hay dịch vụ bên ngoài cho nhu cầu này.

**Tiêu chí kiểm tra sau sửa:** không có email/mất email, tài khoản bị khóa, admin thiếu quyền, khác tenant, thu hồi phiên cũ và không ghi mật khẩu vào audit/log.

## Độ bao phủ và giới hạn sử dụng thực tế

| Luồng | Đánh giá trong lượt rà |
| --- | --- |
| Tạo trường, bốn portal, domain, branding, quản trị SaaS | Có triển khai và integration; hạn mức bổ sung là thay đổi đang chờ deploy |
| Tài khoản, phiên, phân quyền, import/export | Có hồi quy; thiếu đường hỗ trợ quên mật khẩu nêu trên |
| Năm/học kỳ/lớp/môn/phân công/ghi danh | Có hồi quy; bộ chọn giáo viên chưa đúng với dữ liệu lớn |
| Nội dung → giao bài → nộp → chấm → trả kết quả | Có integration xuyên các module, snapshot/revision và phạm vi dữ liệu |
| Thi → autosave/nộp → chấm → công bố/thi bù | Có hồi quy; không tương đương đo tải kỳ thi thật |
| Sổ điểm học kỳ/tự học, điểm 0/thiếu điểm, phụ huynh | Có kiểm thử công bố/scope; lỗi archive ảnh hưởng việc chốt nguồn |
| Điểm danh, online sessions, lịch, thông báo, chat | Có hồi quy fixture; online dùng link ngoài và click join không phải chứng cứ tham dự |
| AI, Q&A, Study Coach và hàng đợi | Có source và test hiện có; chất lượng nội dung/provider thật cần nghiệm thu riêng |

**Khoảng trống nghiệm thu G13:** bộ test dùng provider fixture và workload nhỏ. Chưa có bằng chứng trong lượt này cho mục tiêu số người thi đồng thời, khôi phục backup một trường/toàn DB, SMTP/AI/payment thật và UAT toàn bộ bốn vai trò với dữ liệu trường đại diện. Tài liệu G13 cũng dành riêng các mục này. Không coi đây là bằng chứng production đang lỗi; đây là điều kiện chưa được chứng minh trước khi mở rộng sử dụng.

## Kiểm chứng thực hiện

- go test ./...: qua; integration không có môi trường sẽ skip, nên đã chạy thêm fixture đầy đủ dưới đây.
- bash scripts/test-g01.sh: **25 nhóm integration, 326 subtest qua**, race detector, PostgreSQL/Redis/S3 và provider giả; tổng khoảng 186 giây. Không tạo dữ liệu thử trong production.
- estude-frontend npm test trên Node 22: **404 test qua**.
- Reproducer bổ sung archive/attendance: tái hiện thành công trạng thái kẹt. Có baseline giáo viên lưu điểm danh thành công trước khi archive, sau archive cùng actor không finalize được.
- Reproducer bộ chọn: **101 tài khoản khả dụng → 100 lựa chọn**, đúng một request trang đầu; tái hiện thành công.
- Các test chẩn đoán được chạy tạm, lưu bản tại /tmp/estude-business-audit-lifecycle-repro.go và /tmp/estude-business-picker-repro.cjs; không giữ test khẳng định hành vi lỗi là đúng trong bộ hồi quy chính.

Thứ tự xử lý đề nghị: chặn archive sai → khôi phục tài khoản → bộ chọn tài khoản → nghiệm thu G13 có dữ liệu/tải thực tế. Sau sửa cần thêm test hồi quy cho từng ca, rồi UAT từ tạo trường tới kết thúc học kỳ.
