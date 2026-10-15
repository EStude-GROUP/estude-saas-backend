# Sổ điểm THPT

## Căn cứ và phạm vi

Đối chiếu ngày 22/09/2026: [Thông tư 22/2021/TT-BGDĐT trên Công báo](https://congbao.chinhphu.vn/van-ban/thong-tu-so-22-2021-tt-bgddt-36881/40026.htm), Điều 5, 6, 7, 9. [Bản toàn văn tra cứu](https://luatminhkhue.vn/van-ban/thong-tu-22-2021-tt-bgddt.aspx).

Triển khai đánh giá môn học theo chương trình THPT thông thường. Không dùng kết quả các bài luyện tập, lượt thi tốt nhất hay trung bình phần trăm làm điểm học bạ. Phân tích bài thi vẫn được giữ riêng cho mục đích hỗ trợ học tập.

## Kết quả rà soát

- Trang điểm cũ lấy lượt thi tốt nhất rồi trung bình đều, thiếu loại điểm và thiếu nhận xét.
- Cấu hình cũ coi trọng số là phần trăm cộng đủ 100%; không đúng hệ số từng lần đánh giá theo TT22.
- Chưa có nơi lưu điểm chính thức theo học sinh–môn–lớp–học kỳ hoặc lịch sử sửa điểm.
- Bộ lọc cả năm tự chuyển về học kỳ; không tính trọng số HKII.
- Hồ sơ quản trị tự yêu cầu điểm mẫu trong development.
- Học kỳ chưa chặn trùng thứ tự HKI/HKII; lớp/học kỳ có thể chuyển năm làm sai lịch sử.

## Quy tắc đã triển khai

1. Môn điểm số: TX có 2 cột cho 35 tiết/năm, 3 cột cho trên 35 đến 70, 4 cột cho trên 70. Một kết quả cụm chuyên đề được ghi thêm như một TX tại học kỳ tương ứng nếu có trong kế hoạch. Số tiết không bao gồm cụm chuyên đề.
2. Mỗi học kỳ có một GK và một CK. Điểm 0–10 với tối đa một chữ số thập phân. Giáo viên quy đổi bài kiểm tra thang khác về thang 10 trước khi ghi sổ.
3. ĐTB học kỳ = (tổng TX + 2×GK + 3×CK)/(số TX+5), làm tròn một chữ số. ĐTB cả năm = (HKI+2×HKII)/3.
4. Môn nhận xét có hai TX, một GK, một CK; đủ đánh giá và tất cả Đạt thì học kỳ Đạt. Cả năm dùng HKII. Khi đang nhập, thiếu đánh giá được hiển thị “Chưa đủ đánh giá”, không tự cho 0 hay Chưa đạt. Nếu học sinh không dự đánh giá bù, giáo viên ghi 0/Chưa đạt theo quyết định thực tế, không để trống rồi chốt kết quả.
5. Kết quả học tập Tốt/Khá/Đạt/Chưa đạt dựa trên toàn bộ môn, tối thiểu sáu môn điểm số đạt ngưỡng; có xử lý điều chỉnh tăng một mức khi duy nhất một môn làm giảm từ hai mức trở lên (khoản 3 Điều 9). Không xếp loại theo một điểm trung bình chung. Thiếu dữ liệu trả INCOMPLETE.
6. Lớp và học kỳ phải cùng năm; chỉ thứ tự 1/2, không hai học kỳ ACTIVE cùng năm qua luồng quản lý. Không đổi năm của lớp/học kỳ. Không xóa lớp/học kỳ có sổ điểm; không xóa năm có lớp. Khi chuyển lớp, sổ điểm lớp cũ vẫn được giữ và xem theo lớp.
7. Giáo viên chỉ nhập môn được phân công. Học sinh chỉ xem bản thân; phụ huynh cần liên kết còn hiệu lực. Quyền chức năng vẫn đi qua PermissionsGuard. Học kỳ COMPLETED/LOCKED, năm COMPLETED và lớp ngừng hoạt động không nhận chỉnh sửa điểm.
8. Sổ điểm có revision chống ghi đè; cập nhật điểm và audit trong cùng transaction; cùng chạm tài liệu học kỳ để phát hiện khóa đồng thời. Kế hoạch đã có bản ghi điểm không được đổi. Hai học kỳ thống nhất hình thức và số tiết/năm.

## Sử dụng

- Giáo viên: mở lớp được phân công → “Nhập điểm học kỳ” → chọn môn, học kỳ → xác nhận hình thức, số tiết/năm và cột chuyên đề → tạo sổ → nhập điểm/nhận xét từng học sinh.
- Học sinh: trang Điểm; quản trị/giáo viên: hồ sơ học sinh, tab Sổ điểm; phụ huynh: chọn “Xem sổ điểm” tại học sinh đã liên kết.
- Ô trống khác 0. Giáo viên chọn điểm để ghi nhận, không tự nhập mọi lượt làm bài vào sổ. Điểm đã lưu hiển thị ngay cho người có quyền xem.
- Admin sửa danh mục thành phần cũ thành TX/GK/CK, hệ số 1/2/3. Danh mục là tham chiếu; kế hoạch từng lớp/học kỳ là nguồn số cột thực tế. Không tự chuyển dữ liệu 30/20/50% cũ thành hệ số vì không thể suy đoán ý nghĩa.
- Năm học mới vẫn khởi tạo hai khoảng học kỳ gợi ý; quản trị phải đặt lại ngày theo kế hoạch thực tế của trường trước khi sử dụng. Thời gian hai học kỳ không được chồng lấn.

## Chuẩn bị dữ liệu khi triển khai

MongoDB cần replica set để chạy transaction (cùng yêu cầu với các luồng transaction hiện có).

```sh
npm run prisma:generate
npm run gradebooks:db:audit
npm run gradebooks:db:prepare
npm run build
```

Script audit mặc định chỉ đọc; prepare chỉ thêm index của ba collection mới và grade_revision còn thiếu ở terms, không sửa điểm thi hay cấu hình cũ. Không dùng `prisma db push` để tránh thay đổi index ngoài phạm vi. Trên Windows, nếu Prisma báo EPERM với DLL đang được API sử dụng, cần dừng tiến trình API tương ứng trước khi generate rồi khởi động lại.

API: GET /gradebooks?classId&subjectId&termId; POST /gradebooks/configure; POST /gradebooks/:id/records; GET /gradebooks/students/:id (hoặc me). API trả kết quả tính từ dữ liệu gốc, không lưu trung bình dẫn đến lỗi đồng bộ.

## Giới hạn nghiệp vụ cần phân biệt

Đây là sổ điểm và kết quả học tập, chưa phải quy trình phê duyệt học bạ điện tử. Chưa tự quyết định lên lớp, danh hiệu, rèn luyện, đánh giá lại hè hoặc kế hoạch giáo dục cá nhân cho học sinh khuyết tật. Các nghiệp vụ này cần thêm dữ liệu và quyền phê duyệt riêng; không suy ra chỉ từ điểm. Chuyển lớp giữ hai sổ riêng, chưa tự hợp nhất điểm giữa hai lớp. Học sinh học chuyên đề ở kỳ nào cần được giáo viên xác nhận đúng kế hoạch.

## Kiểm thử

Domain: số cột, hệ số, điểm 0, thiếu điểm, khoảng và độ chính xác điểm, làm tròn, nhận xét, cả năm, phân loại và điều chỉnh. Service: sai năm, sai phân công, sai học sinh, khóa/kết thúc kỳ, stale revision, audit và liên kết phụ huynh. UI: giữ lựa chọn Cả năm, thay năm không trộn lớp, hiển thị 0 và dữ liệu thiếu khác nhau.

`npm run test:gradebooks:integration` kiểm tra vòng lưu/đọc trên MongoDB thật bằng transaction rollback toàn bộ fixture. Không giữ lại tài khoản, lớp hoặc điểm thử. Đã thực thi thành công trong đợt triển khai này; script chuẩn bị collection/index cũng đã được áp dụng.
