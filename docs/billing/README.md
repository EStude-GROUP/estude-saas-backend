# Bán gói SaaS qua PayOS

Tài liệu vận hành cho chủ dự án / DevOps. Mã nguồn: `internal/modules/billing`, `internal/platform/payos`,
migration `migrations/control/012_billing.sql`, route `internal/transport/httpapi/billing.go`.

> **Trạng thái xác minh:** toàn bộ luồng đã được kiểm thử end-to-end với **máy chủ PayOS giả** (chữ ký, tạo link,
> lấy trạng thái, huỷ, webhook hợp lệ/giả mạo/sai số tiền/gửi lặp). **Chưa chạy với PayOS thật** (không có khoá).
> Xem mục [Chưa xác minh với PayOS thật](#chưa-xác-minh-với-payos-thật) trước khi bán.

## 1. Cần làm trước khi bán (checklist)

0. **Hợp đồng và điều khoản pháp lý**: điền `CONTRACT_PROVIDER_*`, cấu hình SMTP cho provisioner và nhờ luật sư rà soát nội dung
   trước khi bán thật. Xem [docs/contracts/README.md](../contracts/README.md).

1. **Thay giá mẫu.** Migration seed 3 gói (`basic`, `standard`, `premium`) với **giá mẫu** – xem [mục 4](#4-giá-và-gói-cấu-hình-trong-db).
2. Chạy migration control (đến `014_payment_before_school`): `make migrate` rồi khởi động lại
   `control`, `api` **và `provisioner`** (provisioner tạo trường sau khi thanh toán).
3. Đặt biến môi trường (mục 2) cho `control` và `api`; deploy lại.
4. Cấu hình **Webhook URL** trên PayOS (mục 3) và kiểm tra bằng nút xác nhận của PayOS.
5. Đảm bảo domain nền tảng (`PLATFORM_HOST`) phục vụ trang `/`, `/buy`, `/payment/result` (app `estude-saas-admin`)
   và proxy `/api/platform/v1/*` tới control API (`CONTROL_API_URL`).
6. Đặt `TRUSTED_PROXY_CIDRS` chứa địa chỉ proxy phía trước control API để giới hạn tốc độ theo IP thật của khách.

Khi bật `DOMAIN_AUTO_ENABLED=true`, trường mới sau thanh toán và trường tạo từ console dùng
`DOMAIN_ZONE_NAME` làm tên miền gốc (ví dụ `estude.io.vn`), kể cả khi `BASE_DOMAIN` hoặc mặc định
đã lưu còn là `saas.estude.io.vn`. Địa chỉ sinh ra có dạng `admin-<slug>.estude.io.vn`.
Local với tên miền gốc `localhost` vẫn giữ nguyên. Trường đã tạo trước đó cần chuyển địa chỉ
trong console; đổi cấu hình không tự chuyển các địa chỉ đang sử dụng.

## 2. Biến môi trường

### Tra cứu khi khách đã đóng trang thanh toán

Trang công khai `/orders/lookup` cho phép nhập **email hoặc số điện thoại đặt hàng**, không yêu cầu mã đơn hay OTP.
Danh sách chỉ có thông tin giao dịch, không chứa thông tin liên hệ, tài khoản hoặc mật khẩu.
Khách chọn đơn để quay lại `/payment/result`: đơn đã trả tiền và chưa thiết lập sẽ mở form thông tin trường;
đơn đã tạo trường sẽ hiện link đăng nhập khi domain sẵn sàng. Đơn chưa trả tiền vẫn phải được PayOS xác nhận.

Deploy backend kèm migration `019_billing_lookup.sql`, sau đó deploy `estude-saas-admin`.
Control API ký quyền mở lại riêng cho từng đơn, có hạn 24 giờ, bằng khoá máy chủ hiện có;
link PayOS và các tab đang mở trước đó vẫn dùng được. Không cần thêm biến môi trường.
Hai endpoint `POST /api/platform/v1/public/billing/orders/lookup` (`contact`, `page`) và
`POST /api/platform/v1/public/billing/orders/:code/resume` (`contact`) giới hạn tần suất theo IP;
email/SĐT nằm trong request body, không nằm trên URL.

| Biến | Dịch vụ | Ý nghĩa |
|---|---|---|
| `PAYOS_CLIENT_ID` | control, api | Client ID của kênh thanh toán trên my.payos.vn |
| `PAYOS_API_KEY` | control, api | API Key |
| `PAYOS_CHECKSUM_KEY` | control, api | Checksum Key (ký yêu cầu, xác minh webhook) |
| `BILLING_PUBLIC_URL` | control (bắt buộc khi có khoá PayOS) | Origin trang bán hàng công khai, ví dụ `https://saas-admin.estude.io.vn` (không có `/` cuối). PayOS đưa khách về `${BILLING_PUBLIC_URL}/payment/result`. Production bắt buộc HTTPS |
| `PAYOS_BASE_URL` | (chỉ test) | Mặc định `https://api-merchant.payos.vn`; chỉ cho phép HTTPS, hoặc HTTP tới loopback |

- Khoá **chỉ** được đọc từ môi trường; không có trong mã, test, log hay phản hồi. `payos.Config` in ra `payos.Config{redacted}`.
- Thiếu bất kỳ khoá nào ⇒ thanh toán bị tắt: trang giá vẫn hiển thị, nút mua bị khoá, API trả `503 PAYMENTS_DISABLED`.
- Đơn gia hạn/nâng cấp từ cổng trường dùng chính host của trường (đã được resolve) để dựng `returnUrl`/`cancelUrl`.

## 3. Cấu hình PayOS

1. Tạo **kênh thanh toán** trên https://my.payos.vn, lấy 3 khoá ở trên.
2. **Webhook URL**: `https://<PLATFORM_HOST>/api/platform/v1/public/billing/payos/webhook`
   (đặt trong trang cài đặt kênh thanh toán, hoặc gọi `POST /confirm-webhook` của PayOS với `{"webhookUrl": "..."}`).
   Endpoint trả `200` cho mọi webhook có chữ ký hợp lệ (kể cả đơn không tồn tại – để PayOS không gửi lại vô hạn),
   `400` khi sai chữ ký, `500` khi lỗi tạm thời (PayOS sẽ gửi lại).
3. Không cần khai báo returnUrl/cancelUrl trên dashboard: mỗi đơn gửi URL riêng khi tạo link.
4. Bật cho phép đúng tên miền (nếu PayOS yêu cầu allow-list) cho `BILLING_PUBLIC_URL` và host các trường.

## 4. Giá và gói (cấu hình trong DB)

Bảng `platform.plans` (có thêm `tier`, `description`, `public_sale`, `sort_order`), `platform.plan_limits`,
`platform.plan_features` và **`platform.plan_prices(plan_id, cycle MONTH|YEAR, amount_vnd, active)`**.
Chỉ gói `active AND public_sale` và có giá `active` được bán. Gói `starter` (dùng thử 30 ngày khi vận hành viên tạo trường
thủ công) **không** được bán.

**Giá seed – chỉ là giá mẫu, cần thay:**

| Gói (`code`) | Tier | Tháng (VND) | Năm (VND) | Lưu trữ | AI tokens/tháng | Email/tháng |
|---|---|---|---|---|---|---|
| `basic` Cơ bản | 1 | 299.000 | 2.990.000 | 5 GB | 1 triệu | 5.000 |
| `standard` Tiêu chuẩn | 2 | 799.000 | 7.990.000 | 20 GB | 5 triệu | 20.000 |
| `premium` Cao cấp | 3 | 1.999.000 | 19.990.000 | 100 GB | 20 triệu | 100.000 |

### Quản lý gói và giá trong SaaS Admin

Chạy migration control `013_plan_sales_admin` và cập nhật đồng bộ backend trước khi sử dụng.
Vào **Gói dịch vụ → Tạo gói** để đặt tên/mã, mô tả, hạn mức, giá tháng/năm, cấp bậc và thứ tự hiển thị.
Bật **Hiển thị trên bảng giá và cho phép mua** để mở bán. Phải có ít nhất một giá hợp lệ và cấp bậc từ 1–100;
để trống giá của chu kỳ không bán. Gói dùng thử `starter` không được bán.

Nút **Chỉnh sửa gói & giá** cho sửa thông tin thương mại, giá, bật/tắt hoạt động và ẩn/mở bán.
Mã gói và hạn mức được giữ khi sửa vì hạn mức dùng chung cho các trường đang đăng ký.
Thay đổi có revision để ngăn ghi đè từ hai phiên quản trị. Giá mới chỉ áp dụng cho đơn tạo sau khi lưu;
đơn đang chờ thanh toán giữ nguyên số tiền. Các trang bán hàng tải mới khi quay lại tab và mỗi 30 giây khi đang hiển thị.

API quản trị: `POST /api/platform/v1/plans` nhận thêm `description`, `tier`, `sortOrder`, `publicSale`, `prices` (`MONTH`/`YEAR`).
`PUT /api/platform/v1/plans/:id/sale` cập nhật các trường trên (trừ mã/hạn mức), thêm `active` và `expectedRevision`.

Đổi giá bằng SQL khi vận hành (không cần deploy):

```sql
UPDATE platform.plan_prices SET amount_vnd = 399000, updated_at = now()
 WHERE plan_id = (SELECT id FROM platform.plans WHERE code = 'basic') AND cycle = 'MONTH';
```

Đổi hạn mức: sửa `platform.plan_limits`. Ẩn một gói: `UPDATE platform.plans SET public_sale = false WHERE code = '...'`.
Thêm gói mới và cấu hình giá trực tiếp qua SaaS Admin. Giá tối thiểu mỗi đơn là 2.000 ₫ (giới hạn PayOS, `billing_settings.min_amount_vnd`);
thời hạn một đơn chờ thanh toán là `billing_settings.order_ttl_minutes` (mặc định 30 phút).

Giá **luôn do máy chủ tính trong SQL** (`platform.billing_quote`) – client không gửi được số tiền, tenant hay gói ngoài
mã gói; trường lạ trong JSON bị từ chối (`400`).

## 5. Quy tắc tính tiền và thời hạn

* **Mua mới** (`NEW`): chọn gói và nhập thông tin liên hệ để thanh toán, chưa nhập thông tin trường/mật khẩu.
  Sau khi máy chủ xác nhận đã trả tiền, trang kết quả mở bước thiết lập tên trường, subdomain và tài khoản quản trị.
  Hiệu lực đủ 1 tháng/năm từ lúc trường được tạo thành công (cộng theo lịch, múi giờ UTC).
  Đơn cũ đã chứa thông tin trường vẫn được xử lý tương thích với thời hạn đã ghi nhận.
* **Gia hạn cùng gói** (`RENEW`): giá niêm yết; thời gian **cộng dồn** – nếu gói còn hạn, `hết_hạn_mới = hết_hạn_cũ + chu_kỳ`;
  nếu đã hết hạn, bắt đầu từ lúc nhận tiền (không tính bù khoảng đã hết hạn). Gia hạn sớm không mất ngày nào.
* **Nâng cấp** (`UPGRADE`, sang gói có `tier` cao hơn khi gói đang còn hạn):
  * Khấu trừ giá trị chưa dùng của gói hiện tại:
    `credit = Σ floor(value × (period_end − max(period_start, now)) / (period_end − period_start))` trên các đơn đã trả,
    chưa bị thay thế, thuộc gói hiện tại, còn hạn (`value` = số đã trả + khấu trừ đã nhận ở lần nâng cấp trước).
  * `credit` tối đa bằng giá niêm yết gói mới; **tiền phải trả = max(giá niêm yết − credit, 2.000 ₫)**. Phần giá trị dư vượt giá gói mới
    bị mất – giao diện cảnh báo và gợi ý chọn chu kỳ dài hơn.
  * Gói mới có hiệu lực **ngay**, một chu kỳ đầy đủ tính từ lúc thanh toán; các đơn cũ được đánh dấu `superseded_by`
    để không bị khấu trừ hai lần. Hạn mức mới áp dụng ngay (kỳ quota hiện tại được giữ, mức đã dùng được tính tiếp).
  * Nếu mức đã dùng vượt hạn mức gói mới (hiếm, vì chỉ nâng cấp lên) đơn ở trạng thái `PAID` + `fulfilment FAILED (QUOTA_CONFLICT)` để vận hành viên xử lý.
  * Khi gói đã hết hạn hoặc đang dùng thử, đổi sang bất kỳ gói đang bán nào là mua mới theo giá niêm yết (không khấu trừ).
* **Hạ gói** khi gói đang còn hạn: **không bán trực tuyến** (`409 DOWNGRADE_UNAVAILABLE`) – liên hệ hỗ trợ/vận hành viên đổi trong console.
* **Hạn mức theo chu kỳ**: AI tokens và email được cấp mới **mỗi tháng** kể từ ngày bắt đầu kỳ (kể cả gói năm) nhờ
  `platform.quota_bucket`; dung lượng lưu trữ là tổng cộng cho cả trường.
* **Hết hạn**: cơ chế quota/entitlement sẵn có từ chối `reserve_quota` và `tenant_entitled` khi `period_end <= now()` ⇒ tính năng dùng hạn mức
  (AI, email, tải tệp) tạm dừng, **dữ liệu và đăng nhập vẫn giữ nguyên (chế độ chỉ đọc đối với tính năng có hạn mức)**. Không có ân hạn dịch vụ.
  Job nền đổi `status` thành `EXPIRED` (`billing_sweep`, mỗi phút trong tiến trình `provisioner`). Giao diện quản lý gói cảnh báo
  khi còn ≤ 7 ngày và khi đã hết hạn. Chưa có email nhắc hạn (hạ tầng mail hiện chỉ gửi theo từng trường).
* Trạng thái `SUSPENDED` do vận hành viên đặt **không bị thanh toán gỡ bỏ**.

## 6. Luồng và trạng thái

```
POST /public/billing/orders (gói + liên hệ) ──► billing_create_checkout (SQL: giá) ─► PayOS CreatePaymentLink
                                            │ PENDING                                         └► checkoutUrl
Webhook (HMAC) hoặc trang kết quả ──► billing_settle ──► PAID ──► RENEW/UPGRADE: áp dụng ngay + hoá đơn
                                                              └─► NEW: NONE + setupRequired
                                                                    └─► POST orders/:code/setup (token + thông tin trường)
                                                                           └─► PENDING ─► provisioner ─► DONE (+hoá đơn)
PENDING ──► CANCELLED (khách/PayOS) | EXPIRED (job nền) ; thanh toán đến muộn vẫn được ghi nhận (PAID)
```

* `orderCode`: duy nhất, dạng `epoch_ms*1000 + ngẫu nhiên` (< 2^53). Idempotency: khoá khách gửi được băm cùng phạm vi; gửi lại cùng tham số trả về cùng đơn,
  khác tham số ⇒ `409`.
* Webhook: xác minh HMAC-SHA256 (so sánh hằng thời gian) trên `data`; đối chiếu `orderCode`, **số tiền phải bằng đúng số đã tính ở máy chủ**,
  `paymentLinkId`; mỗi `(orderCode, nguồn, reference)` chỉ ghi một lần (`billing_payments`); gửi lặp chỉ cho `DUPLICATE`.
  Sai số tiền / sai link được ghi `AMOUNT_MISMATCH` / `LINK_MISMATCH`, **không kích hoạt**, và log mức ERROR để xử lý thủ công.
* Trang kết quả và trang quản lý gói **không tin tham số URL**: chúng gọi máy chủ, máy chủ gọi `GET /v2/payment-requests/{orderCode}` của PayOS
  và chỉ chốt khi `status=PAID` và `amountPaid == amount`.
* Mã truy cập đơn của khách mua mới là chuỗi ngẫu nhiên 256 bit, DB chỉ lưu SHA-256; trang kết quả cất vào `sessionStorage` rồi xoá khỏi URL.
* `POST /public/billing/orders/:code/setup` bắt buộc token của đơn `NEW` đã `PAID`; đơn chưa trả tiền bị từ chối `409 PAYMENT_NOT_CONFIRMED`.
  Giữ chỗ slug và xếp hàng tạo trường trong cùng transaction. Gửi lại cùng thông tin không tạo thêm trường hoặc thay mật khẩu đã chấp nhận;
  gửi thông tin khác sau khi đã thiết lập bị từ chối. Sai slug không mất quyền thiết lập của đơn đã thanh toán.
* Đơn `PAID` + `NONE`, chưa có slug là **chờ khách thiết lập trường**, không phải lỗi. Provisioner bỏ qua đơn này;
  checkout hết hạn không làm mất quyền thiết lập hoặc trừ thời hạn gói. Tải lại trang kết quả bằng token để tiếp tục.

## 7. Bảo mật

* Khoá PayOS chỉ trong env; client PayOS từ chối URL không HTTPS (trừ loopback), không theo redirect, giới hạn kích thước phản hồi; phản hồi PayOS có chữ ký phải khớp.
* **Mật khẩu quản trị đầu tiên**: người mua tự đặt trong form **sau khi xác nhận thanh toán** (HTTPS), băm Argon2id ngay trong request, lưu hash trong đơn **chỉ đến khi trường được tạo hoặc đơn
  bị huỷ/hết hạn** (khi đó hash bị xoá), vai trò `estude_control` không đọc được cột này. Không có mật khẩu nào được gửi qua email/SMS.
* Giới hạn tốc độ theo IP (Redis) cho mọi endpoint công khai; tối đa 3 đơn chờ thanh toán/email; slug được giữ chỗ sau bước thiết lập bằng chỉ mục duy nhất + advisory lock
  dùng chung với provisioner (không thể tạo trùng); slug dành riêng bị từ chối.
* Route công khai chỉ phục vụ trên `PLATFORM_HOST`. Trường chỉ thấy đơn của chính mình (tenant lấy từ phiên, không từ request); chỉ vai trò `ADMIN` của trường mới quản lý gói.
* Quyền DB: ghi chỉ qua hàm `SECURITY DEFINER`; `estude_api` không đọc được thông tin liên hệ người mua, hash, token.
* Control proxy chuyển tiếp `X-Forwarded-For` (không chuyển host/proto) để giới hạn tốc độ theo IP; Go chỉ tin nó khi nguồn nằm trong `TRUSTED_PROXY_CIDRS`.

## 8. Vận hành

* **Console → “Đơn thanh toán”**: danh sách đơn, chi tiết, nhật ký thanh toán, nút “Đối chiếu với PayOS”. Bộ lọc “Cần xử lý” = `fulfilment FAILED`.
* **Đơn đã trả tiền nhưng `FAILED`** (`SLUG_TAKEN`, `PROVISION_FAILED`, `NO_CREDENTIAL`, `PLAN_CHANGED`, `QUOTA_CONFLICT`): tạo trường/đổi gói thủ công trong console
  hoặc hoàn tiền trong my.payos.vn, rồi ghi chú. Tiền không bị mất: đơn vẫn `PAID`.
* Provisioner phải chạy liên tục; nó tạo trường cho đơn mới đã thanh toán **và đã thiết lập thông tin** (thử lại tối đa 5 lần với lỗi tạm thời) và chạy `billing_sweep`.
* API (control): `GET /api/platform/v1/billing/orders[?status=]`, `GET …/billing/orders/:code`, `POST …/billing/orders/:code/reconcile`.
* API công khai (platform host): `GET /public/billing/plans`, `GET …/slug-check`, `POST …/orders`, `GET …/orders/:code?token=`, `POST …/orders/:code/setup`, `POST …/orders/:code/cancel`, `POST …/payos/webhook`.
* API trường (tenant, ADMIN): `GET /api/v1/billing/overview`, `POST …/billing/orders`, `GET …/billing/orders/:code`, `POST …/billing/orders/:code/cancel`.
* Trang: `/` (giới thiệu + bảng giá), `/buy`, `/payment/result` (app admin, host nền tảng); `/admin/settings/billing` (cổng trường).

## 9. Kiểm thử

| Lệnh | Phạm vi |
|---|---|
| `go test ./internal/platform/payos/... ./internal/modules/billing/...` | chữ ký (vector HMAC độc lập), client với PayOS giả, máy trạng thái, validate |
| `ESTUDE_TEST_RUN=TestBillingPayOS bash scripts/test-g01.sh` | Postgres thật: mua mới → webhook → tạo trường → đăng nhập; đối chiếu không webhook; giả mạo/sai số tiền/lặp; gia hạn tháng/năm cộng dồn; nâng cấp & khấu trừ; hết hạn; hạn mức theo tháng của gói năm; cô lập tenant; giới hạn tốc độ |
| `npm test` (admin, frontend) | helper giá/validate/trạng thái, proxy |

## Chưa xác minh với PayOS thật

* Hành vi thực của PayOS với: giới hạn độ dài `description` (dùng cố định `ESTUDE`, ≤ 9 ký tự), tập giá trị `status` (đang xử lý `PAID/CANCELLED/EXPIRED`, bỏ qua `PENDING/PROCESSING/UNDERPAID`),
  mã lỗi cụ thể, yêu cầu allow-list tên miền, và việc `expiredAt` cho phép ngắn bao nhiêu.
* Phản hồi API có trường `signature`: client xác minh khi có (cùng thuật toán với webhook, theo SDK Go chính thức) và chấp nhận khi vắng; chưa thấy phản hồi thật.
* Chữ ký tạo link và webhook được cài đặt theo tài liệu/SDK chính thức (payos.vn/docs) và vector HMAC tính độc lập bằng `openssl`, nhưng **chưa so với một webhook thật**.
  Cách an toàn nhất: dùng giao dịch thật số tiền nhỏ (đặt tạm giá 2.000 ₫) trên môi trường staging trước khi mở bán.
* Xử lý hoàn tiền, hoá đơn điện tử (VAT) và email nhắc hạn: chưa làm (hoá đơn hiện là bản ghi nội bộ `billing_invoices`).
