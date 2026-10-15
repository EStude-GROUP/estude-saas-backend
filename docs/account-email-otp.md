# Xác minh email lần đầu và khôi phục mật khẩu qua Gmail

Backend gửi OTP bằng Gmail SMTP; web và app dùng chung API, không có OTP/mật khẩu mẫu hoặc thông tin SMTP trong client.

## Cấu hình

Đặt `GMAIL_USER` (địa chỉ Gmail gửi thư) và `GMAIL_APP_PASSWORD` trong `.env` backend hoặc secret của deployment. App Password cần bật xác minh hai bước trong tài khoản Google; không dùng mật khẩu đăng nhập Gmail thông thường. Khoảng trắng trong App Password được bỏ trước khi đăng nhập SMTP. Xem [hướng dẫn Gmail của Nodemailer](https://nodemailer.com/guides/using-gmail) và [App Password của Google](https://support.google.com/accounts/answer/185833).

`AUTH_OTP_SECRET` tùy chọn, tối thiểu 32 ký tự; nếu bỏ trống, backend dùng `JWT_REFRESH_SECRET` để tạo HMAC. Docker Compose chuyển các biến này vào container API. Backend vẫn chạy nếu chưa có SMTP; request gửi OTP trả 503 khi thiếu cấu hình. Thay đổi biến môi trường cần khởi động lại backend.

Chạy `npm run prisma:generate` và build/restart API sau khi lấy code. Các trường User mới đều optional để đọc được tài khoản cũ. Collection `auth_otp_challenges` dùng khóa `_id` sẵn có của MongoDB, tạo khi ghi OTP đầu tiên; thay đổi này không cần `prisma db push` hoặc rollout index mới. Các thao tác đổi mật khẩu dùng transaction MongoDB, tương tự phiên đăng nhập hiện có.

## Luồng học sinh đăng nhập lần đầu

Tài khoản học sinh mới do nhà trường tạo/import có `mustChangePassword=true`. Tài khoản cũ chưa từng đăng nhập (chưa có `lastLoginAt` và chưa có cờ này) được đánh dấu trong transaction đăng nhập, trước khi lưu ngày đăng nhập. Học sinh cũ đã đăng nhập trước đây không bị tự động buộc thiết lập lại.

Login và `/auth/me` trả `requiresFirstLoginSetup`. Web/app hiển thị popup bắt buộc trước khi tải dữ liệu học tập. Học sinh nhập email khôi phục, nhận OTP, nhập OTP và mật khẩu mới khác mật khẩu hiện tại. Email phải đúng địa chỉ đã được gửi mã. Chỉ khi backend xác nhận OTP mới lưu email, `emailVerifiedAt`, `firstLoginCompletedAt`, bỏ cờ bắt đổi mật khẩu và thu hồi mọi phiên. Sau đó đăng nhập lại bằng mật khẩu mới. Popup chỉ có hành động hoàn tất hoặc đăng xuất.

Backend chặn các API nghiệp vụ, sửa hồ sơ, đổi mật khẩu thông thường và Socket.IO chat trong thời gian còn cờ này; chỉ cho phép đọc tài khoản/phiên, đăng xuất và API thiết lập lần đầu. Chỉnh trạng thái giao diện không bỏ qua được kiểm tra backend.

## Luồng quên mật khẩu

Nhập tên tài khoản tại đúng portal. Backend chọn email đã lưu trong tài khoản; client không gửi địa chỉ email thay thế. Phản hồi gửi mã có nội dung chung cho cả tài khoản không tồn tại, không có email, bị khóa hoặc sai portal. Việc gửi SMTP thực hiện sau khi tạo challenge để thời gian gửi thư/lỗi SMTP không tiết lộ tài khoản có tồn tại. Nếu SMTP gửi thất bại, backend ghi cảnh báo đã lược bỏ thông tin nhạy cảm; người dùng có thể yêu cầu mã mới sau thời gian chờ. Học sinh chưa lưu email cần nhà trường hỗ trợ.

Sau khi nhập OTP và mật khẩu mới, backend cập nhật mật khẩu và thu hồi mọi phiên trong cùng transaction. OTP không dùng được nếu email, mật khẩu hoặc trạng thái tài khoản đã thay đổi. Đặt lại mật khẩu không bỏ cờ thiết lập lần đầu; học sinh vẫn phải hoàn tất xác minh email trên popup.

## API

Tất cả đường dẫn có tiền tố `/api/v1`.

| Endpoint POST | Xác thực | Payload |
| --- | --- | --- |
| `/auth/:portal/password-reset/request` | Public | `{ accountName }` |
| `/auth/:portal/password-reset/confirm` | Public | `{ challengeId, code, newPassword, confirmNewPassword }` |
| `/auth/student/first-login/request-otp` | Student access token | `{ email }` |
| `/auth/student/first-login/complete` | Student access token | `{ challengeId, email, code, newPassword, confirmNewPassword }` |

Request gửi mã trả `{ challengeId, expiresIn: 600, retryAfter: 60 }` trong `data`. OTP gồm 6 chữ số, hết hạn sau 10 phút, dùng một lần; tối đa 5 lần xác nhận mỗi mã, 5 lần gửi mỗi tài khoản/mục đích trong 15 phút và chờ 60 giây giữa các lần gửi. Gửi lại thay challenge hiện tại. MongoDB chỉ lưu HMAC của OTP, không lưu mã rõ. HMAC gắn mã với portal/mục đích/tài khoản; việc đếm lượt thử và tiêu thụ mã là atomic, dùng được khi chạy nhiều API instance. Backend dọn bản ghi hết hạn hơn 24 giờ mỗi giờ.

Email sửa qua hồ sơ thông thường sẽ bỏ dấu xác minh trước đó. Khôi phục mật khẩu vẫn có thể xác thực lại email này bằng OTP.

## Kiểm tra

Backend: `npm run lint`, `npm test`, `npm run build`. Test OTP/mailer dùng mock, không gửi thư và không ghi tài khoản mẫu vào database. Có kiểm tra OTP sai/hết hạn/dùng lại, giới hạn lượt thử đồng thời, gửi lại, email/mật khẩu thay đổi, phiên bị thu hồi, xác minh đúng email lần đầu và guard chống bỏ qua popup.

Web: `node --test tests/account-recovery.test.cjs`; app: `npm run test:student`, `npm run typecheck`, `npm run export:check`.

Kiểm tra thực tế: dùng tài khoản học sinh mới do nhà trường cấp, nhập email do học sinh sở hữu, hoàn tất OTP + mật khẩu mới, đăng nhập lại và thử quên mật khẩu với cùng tài khoản. Không ghi OTP hoặc App Password vào log/tài liệu công khai.
