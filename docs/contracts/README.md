# Hợp đồng điện tử và tài liệu pháp lý

Mã nguồn: `internal/modules/contracts`, migration `migrations/control/020_contracts.sql`, route
`internal/transport/httpapi/contracts.go`, console `estude-saas-admin` (tab **Hợp đồng**, trang `/legal`).

> **Quan trọng — cần luật sư rà soát trước khi bán thật.** Nội dung điều khoản, chính sách và hợp đồng
> (`documents.go`, `contract.go`) là bản soạn thảo để vận hành sản phẩm, **chưa được kiểm tra pháp lý**.
> Các quyết định kinh doanh được đặt tạm và cần chủ dự án xác nhận: hoàn tiền 100% trong 7 ngày đầu nếu chưa dùng
> đáng kể, mục tiêu khả dụng 99,5%/tháng, mức bồi thường tối đa bằng phí của kỳ phát sinh sự việc, lưu và xuất dữ liệu
> 30 ngày sau chấm dứt, bảo mật 2 năm, tòa án có thẩm quyền theo pháp luật. Mỗi lần sửa chữ phải đổi hằng số `Version`.

## Luồng

1. Trang `/buy` yêu cầu tích đồng ý Điều khoản sử dụng, Chính sách bảo mật, Chính sách thanh toán và hoàn tiền. Client gửi
   `termsAccepted: true` và `termsVersion` (lấy từ `GET /public/legal`). Server từ chối (`400 TERMS_NOT_ACCEPTED`) nếu thiếu
   hoặc sai phiên bản, và ghi thời điểm, IP, user-agent vào `platform.billing_order_terms`.
2. Khi đơn chuyển `PAID`, **provisioner** (chạy bằng owner DSN) lập hợp đồng:
   `contracts.IssuePending` tạo một dòng `platform.contracts` cho mỗi đơn đã thanh toán, số `HD-<năm>-<6 số>`,
   lưu **bản chụp bất biến** nội dung (bên A/B, gói, hạn mức, giá bằng số và bằng chữ, thời hạn, các điều khoản).
   Hợp đồng gắn với trường sau khi trường được tạo (`LinkTenants`).
3. `contracts.SendPending` sinh PDF (A4 theo thể thức văn bản hành chính Việt Nam: font Liberation Serif tương thích Times New Roman 13 pt, căn đều hai bên, lề trái 30 mm và các lề còn lại 20 mm, quốc hiệu – tiêu ngữ có gạch chân, các dòng "Căn cứ", điều khoản đánh số 1.1, 1.2…, đánh số trang x/y) từ bản chụp và gửi email có đính kèm tới email
   người mua. Thất bại tạm thời được thử lại (lùi dần, tối đa 5 lần) rồi chuyển `FAILED` để vận hành xử lý trong console.
   Chưa cấu hình SMTP thì hợp đồng ở trạng thái chờ gửi và được gửi khi bật SMTP.
4. Console SaaS (tab **Hợp đồng**): danh sách, tìm kiếm, lọc theo trạng thái hợp đồng và trạng thái email, xem nội dung, tải PDF,
   gửi lại email, chấm dứt hợp đồng (bắt buộc ghi lý do). Người mua tải lại hợp đồng của đơn mình ở trang kết quả thanh toán
   bằng chính token của đơn.

Gia hạn và nâng cấp cũng lập một hợp đồng bổ sung riêng cho từng đơn.

## Không lập hợp đồng cho đơn cũ

Migration ghi `platform.contract_settings.issue_from = now()`. Chỉ đơn có giao dịch thanh toán ghi nhận **từ thời điểm đó**
mới được lập hợp đồng, nên triển khai không gửi email hàng loạt cho khách đã mua trước đây. Muốn cấp hợp đồng cho đơn cũ,
đặt `issue_from` về mốc cũ có chủ đích (mỗi đơn cũ sẽ được gửi email).

## Cấu hình

| Biến | Dịch vụ | Ý nghĩa |
|---|---|---|
| `CONTRACT_PROVIDER_NAME` (mặc định `Công ty TNHH Công nghệ EStude`), `_CITY` (tùy chọn, in ở dòng "tại …"), `_ADDRESS`, `_TAX_CODE`, `_REPRESENTATIVE`, `_TITLE`, `_PHONE`, `_EMAIL`, `_BANK` | control, provisioner | Pháp nhân bán dịch vụ in trên hợp đồng và trang pháp lý. Địa chỉ, mã số thuế, người đại diện, điện thoại, email mặc định là chỗ trống dạng `[ĐỊA CHỈ TRỤ SỞ]` để không bao giờ phát hành hợp đồng mang thông tin bịa. **Phải điền trước khi bán.** Provisioner cảnh báo khi còn placeholder |
| `SMTP_ADDRESS`, `SMTP_HOST`, `SMTP_FROM`, `SMTP_USERNAME`, `SMTP_PASSWORD`, `SMTP_REQUIRE_TLS` | provisioner | Cùng biến với api/worker. Production bắt buộc TLS. Thiếu `SMTP_ADDRESS` thì không gửi và hợp đồng chờ |
| `BILLING_PUBLIC_URL` | provisioner | Gốc trang bán hàng, dùng để dán link `/legal/...` vào email |

Hợp đồng đã lập lưu thông tin bên A tại thời điểm giao kết; đổi biến môi trường chỉ ảnh hưởng hợp đồng mới. Trang pháp lý
(`/legal/*`) luôn hiển thị thông tin hiện hành.

## API

Công khai (`/api/platform/v1`): `GET /public/legal`, `GET /public/legal/:slug` (`terms`, `privacy`, `payment-refund`),
`GET /public/billing/orders/:code/contract?token=` (PDF của chính đơn, 409 `CONTRACT_PENDING` nếu chưa lập xong).

Quản trị (cần phiên operator): `GET /billing/contracts?q&status&email&limit&offset` (`X-Total-Count`),
`GET /billing/contracts/summary`, `GET /billing/contracts/:id`, `GET /billing/contracts/:id/pdf`,
`POST /billing/contracts/:id/resend`, `POST /billing/contracts/:id/terminate` (`{"reason": "..."}`).
Chấm dứt chỉ đánh dấu hợp đồng để lưu vết; không hoàn tiền và không khóa trường.

## Kiểm thử

`ESTUDE_TEST_RUN='TestBillingPayOS' bash scripts/test-g01.sh` (subtest `online_contracts_…`) kiểm tra ghi nhận đồng ý, lập đúng một
hợp đồng mỗi đơn, không lập cho đơn cũ hoặc chưa trả tiền, gửi email đính kèm PDF, thử lại và thất bại vĩnh viễn, console, chấm dứt,
tải PDF bằng token và trang pháp lý. `go test ./internal/modules/contracts ./internal/platform/mailer` kiểm tra nội dung hợp đồng,
đọc số tiền bằng chữ, sinh PDF và MIME.
