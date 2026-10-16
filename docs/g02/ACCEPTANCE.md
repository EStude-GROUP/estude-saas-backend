# Nghiệm thu G02 theo gate G00

G00 là đặc tả lịch sử, không sửa trạng thái `SPECIFIED_NOT_EXECUTED` trong snapshot để thay cho bằng chứng runtime. Kết quả G02 được ghi riêng trong [results.json](evidence/results.json) và [integration log](evidence/integration.txt).

| Gate | Kiểm chứng G02 |
|---|---|
| SC-009 portal-session | Bốn portal đăng nhập trên Chrome; host/role/token khác tenant bị chặn; đổi loại/khóa/đổi mật khẩu thu hồi access và refresh; audit/response không có credential |
| SC-010 refresh-tabs | Web Locks thực trong hai page Chrome cùng browser context, reload đồng thời; VM kiểm single-flight và logout pending refresh; Go kiểm replay retired token concurrent làm session bị thu hồi |
| SC-011 first-login | Student HTTP/import/CLI có cờ cần setup; chỉ allowlist auth được dùng; UI giữ modal thiết lập thay vì điều hướng dashboard; email/OTP/password commit cùng nhau và phải đăng nhập lại |
| SC-012 otp-limits | TTL, cooldown 60s, 5 send/15m, 5 attempts được commit; hai confirm chỉ một thành công; consumed/expired/snapshot cũ sai; known/unknown có cùng response; email fixture `.test` |
| SC-013 registration-disabled | HTTP register trả 403; không có đường tạo tài khoản public thay thế |
| SC-014 permissions-empty | Mặc định, null/omitted, [] và hợp nhiều nhóm được kiểm bằng effective permission; không có fallback role ADMIN hoặc cấp lại quyền đã gỡ trên GET |
| SC-015 permission-revision | Hai mutation cùng revision chỉ một thắng; self lockout rollback; actor đã revoke hoặc đã bị gỡ quyền không dùng principal cũ để ghi; editor không tiếp quản/khóa manager hoặc tạo role có quyền quản lý |
| SC-016 accounts-import | Tệp valid/duplicate/invalid/formula không ghi một phần; 10.001 dòng bị chặn; 10.000 dòng có đủ user/audit/outbox; template ba role và export lọc không lộ hash, text `=1+1` không thành formula |

Bổ sung kiểm chứng ngoài tám gate: profile nullable/date/email normalization, tìm tên tiếng Việt không dấu và cập nhật keyword khi đổi tên; avatar multipart tới S3 fixture, public facade đúng tenant, reject SVG, remove/janitor/reclaim quota một lần; append-only audit; cleanup session/retired token; bộ foundation/G01 hồi quy; build production frontend, image sáu binary và smoke năm process.

27 page thuộc ledger G02 được kiểm route/identity trên Chrome. Các tương tác xuyên suốt gồm bốn login, first-login OTP, reset mật khẩu, account list, policy/default setting load và quản lý phiên nhiều tab. Đây không phải nghiệm thu dữ liệu dashboard, học vụ, assigned class, báo cáo, realtime hoặc tính năng ngoài G02 trên cùng trang. Các dependency đó tiếp tục ở G03/G09/G12/G13.

PostgreSQL/Redis thật trong container tạm; storage/email là fixture, không phải kiểm provider production. Kết quả 10.000 dòng là functional boundary check trên môi trường này, không phải cam kết tải/concurrency hoặc SLA production.
