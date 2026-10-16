# Nghiệm thu G08

Bằng chứng thực thi được ghi tại [manifest](evidence/results.json), có hash source/log, HTTP success status cho đủ 17 operation và hồi quy G01–G07/console. Đã đạt 152 integration subtest (25 G08), 28 Go unit/race, 257 frontend test, ESLint, Next production build, 58 route Chrome, Docker/container smoke và local upgrade/readiness.

| Gate | Kiểm chứng |
|---|---|
| SC-039 kiểm lại | Thi bù thang 8 quy đổi vào cùng nguồn/cột TX2 thang 10; chỉ một grade item và một nghĩa vụ tiến độ |
| SC-040 | 0 khác null, raw 7.125 quy đổi/làm tròn, chống làm tròn hai lần; đủ cột mới tính học kỳ, cả năm numeric/COMMENT và quy tắc sáu môn |
| SC-041 | Điểm và feedback nháp không lộ cho học sinh/phụ huynh; giữ snapshot đã trả đến lúc công bố tiếp |
| SC-042 | Slot/source duy nhất; chặn ghi đè nguồn từ compatibility input; CAS hai bulk chỉ một thành công; invalid last row/fault injection rollback điểm, revision, nhận xét, audit |
| SC-043 | Gate khóa học kỳ/năm học trên các module đã chuyển; G08 chặn tạo điểm, grade, mapping, record, import và completion mới; lịch sử còn đọc được. Điểm danh nối tiếp ở G09 |
| SC-044 | Page open/flag giả không hoàn thành; LINK access thành công, SUBMITTED/GRADED/PASSED theo evidence; nguồn và completion rollback cùng nhau; miễn bài, revision cũ, rút/vào lại lớp và append-only history |
| SC-045 | Checklist có code/count/source; giao dịch chấm đang giữ shared academic gate làm đóng học kỳ phải chờ và kiểm lại điểm nháp |

Kiểm tra quyền gồm tenant/host, học sinh tự xem, phụ huynh liên kết còn hiệu lực, giáo viên hiện tại theo môn/lớp, quyền bị thu hồi và phân công thay đổi. Teacher scope không lấy quyền của một môn để xem kết quả môn khác. Roster lịch sử không cấp quyền học nội dung mới.

Excel kiểm roundtrip, số 0/ô trống, công thức, dòng trùng, độ chính xác, giới hạn 500 và metadata/revision cũ; preview không có side effect. Mẫu ghi nội dung người dùng bằng string, tránh biến nhận xét thành công thức.

Chrome dùng Next production và API Go thật trong tenant tổng hợp: quản trị viên cấu hình → teacher tạo điểm thủ công → lưu nháp → học sinh chưa thấy → công bố 0 và feedback → đọc kết quả; teacher/student mở tiến độ. Các walkthrough G02–G07 tiếp tục chạy. Không mock API nghiệp vụ hoặc gọi provider AI/mail/S3 thật.

StudentResourceProgress dùng bảng `content_resource_accesses` của owner Content; G08 tổng hợp qua port, không tạo một bảng truy cập song song. StudentLessonCompletion và progress audit append-only được DB runtime role bảo vệ. StudentGradeRecord chỉ là snapshot compatibility input, GradebookStudentComment và GradeSlotMapping có audit và gate chung.

Không bao gồm G09 attendance/chat/realtime, G10–G11 AI/Study Coach/can thiệp, G12 dashboard tổng hợp, hoặc G13 production rollout. Không di chuyển dữ liệu MongoDB theo quyết định khởi tạo mới của dự án.
