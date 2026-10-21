# Vận hành G02

G02 thêm `AUTH_OTP_SECRET`: tối thiểu 32 bytes ngẫu nhiên, độc lập JWT key. Production từ chối thiếu/template/key trùng. API cần SMTP và `MAIL_ENCRYPTION_KEY` của G01 để nhận OTP request; worker cần cùng khóa giải mã email và credentials SMTP. Request không gọi SMTP trực tiếp: challenge + encrypted mail intent + quota + outbox commit cùng nhau, worker gửi sau. Redis/outbox không chứa OTP plaintext; không bật SQL/body logging cho auth.

S3 bucket private và SMTP/TLS dùng adapter G01. Ảnh chỉ public qua facade avatar đã kiểm tenant/user; không thêm bucket public policy. Thiếu adapter trả dependency unavailable; không chuyển request sang NestJS.

## Nâng cấp schema

Chỉ owner CLI chạy migration. Dừng/đưa các runtime cũ vào maintenance khi nâng schema vì binary kiểm exact version/checksum; không rolling binary v2/v3 với cùng schema đang ghi. Sao lưu/restore diễn tập thuộc G13. Chạy control migration trước, rồi tenant upgrades, kiểm kết quả từng tenant trước khi chạy API/worker/dispatcher/scheduler mới:

```bash
go run ./cmd/estude migrate-control
go run ./cmd/estude migrate-tenants
```

Giữ migration 001/002 bất biến. 003 thêm profile/settings/OTP/policy/audit/refs avatar và function reclaim quota hẹp. Runtime không được sửa/xóa audit hoặc tự thay schema. Không thực hiện quy trình này lên dữ liệu production trong lượt triển khai hiện tại.

Maintenance scheduler của G01 chạy mỗi 5 phút; worker bổ sung identity cleanup trong batch 500: retired tokens hết hạn, session hết hạn (FK cascade), OTP quá thời gian hiệu lực và cửa sổ resend. Retry an toàn; không xóa replay evidence còn hiệu lực. Janitor avatar batch 25 dùng object lock, kiểm lại reference, xóa bytes rồi reclaim quota một lần. Nếu S3 xóa lỗi, quota chưa được hoàn lại và worker retry.

## Staging frontend

Giữ `NEXT_PUBLIC_BACKEND` chưa đặt để tiếp tục backend cũ. Bản staging Go đặt `NEXT_PUBLIC_BACKEND=go`, bỏ API_URL cũ hoặc đặt `NEXT_PUBLIC_API_URL=/api/v1`, build/restart Next và dùng reverse proxy cùng origin. Nginx giữ Host đã xác thực, chỉ chuyển `/api/v1` tới Go; không dùng frontend rewrite làm nơi quyết định tenant. Khai báo cả bốn hostname portal trong registry. Web Locks cần browser hỗ trợ và HTTPS (localhost dùng cho fixture); không nới reuse detection để chữa race giữa tab.

Chỉ luồng G02 đạt gate được bàn giao ở staging. Điều hướng dashboard/academic/report/chat/AI có thể gọi API chưa port; không xem 404 của các phase sau là dữ liệu rỗng đã nghiệm thu. Full portal/realtime integration chạy lại ở G09/G12/G13. Self-registration học sinh vẫn đóng.

## Kiểm chứng tái lập

```bash
bash scripts/test-g01.sh                  # toàn bộ foundation + G01 + G02 integration
bash scripts/test-g02.sh                 # thêm Next UI / Chrome thật; cần checkout frontend
go vet ./...
go test -race -count=1 ./...
go build ./cmd/...
docker build -t estude-go:local .
bash scripts/smoke-container.sh
```

Chrome là process test mới, không nối profile trình duyệt đang dùng. PG/Redis/S3/email là fixture cô lập trên loopback, Docker project tạm có cleanup trap. Mật khẩu/email là fixture `.test`; không gửi SMTP thật. Browser test chỉ mở mail-code endpoint trong test Go opt-in, không tồn tại trong API production. Thư mục frontend `.next-g02-test` là output tạm; test khôi phục file cấu hình Next tự sinh sau khi dừng process.

G00/G01 là snapshot lịch sử, không sửa evidence cũ để che source drift. G02 có manifest source và log riêng; verify G01 trên source G02 sẽ báo thay đổi có chủ đích.

## Chính sách đăng nhập lần đầu

Migration `018_optional_first_login.sql` thêm hai lựa chọn đổi mật khẩu lần đầu (giáo viên/học sinh, mặc định tắt) và gỡ cờ bắt buộc cũ cho ba vai trò. Không sửa mật khẩu, email, trạng thái tài khoản, liên kết phụ huynh hoặc phiên hiện hữu. Triển khai migration/backend trước frontend mới. Không cần SMTP để đăng nhập hoặc hoàn tất bước đổi mật khẩu lần đầu; SMTP vẫn cần cho khôi phục mật khẩu bằng email.
