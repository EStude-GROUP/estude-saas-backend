# Contract nền G01

Các endpoint dùng success/error envelope đã chốt trong G00; lỗi thêm `statusCode`, `path`, `requestId`, `code`. Mọi entity ID là UUID. HTTP 400 invalid input, 401 session/token, 403 entitlement/quota, 404 resource outside scope, 409 revision/idempotency conflict, 413 body limit, 429 rate limit, 503 dependency/schema unavailable. Không trả provider/SQL error hoặc credential.

## School API

| Method/path | Input / response data | Quyền |
|---|---|---|
| GET `/api/v1/health` | `{status:"ok",database:"up"}`; 503 khi DB/control schema không sẵn sàng | Public infrastructure |
| GET `/api/v1/tenant` | `{id,slug,name,portal,branding:{displayName,primaryColor,timezone,revision}}` | Registered tenant host, active lifecycle/schema |
| POST `/api/v1/storage/uploads` | `{originalName,mimeType,size,sha256,idempotencyKey}` → `{object,uploadUrl}` | Active school session, current portal; owner is principal |
| POST `/api/v1/storage/objects/:objectId/confirm` | No body → confirmed object | Same tenant + owner; invalid checksum/type/size rejected |
| GET `/api/v1/storage/objects/:objectId/download` | `{url,expiresIn:60}` | Same tenant + owner, READY only |

G01 MIME allowlist: PDF, text/plain, JPEG, PNG; file size 1–20 MiB, originalName 1–180 bytes không chứa separator/control character, SHA256 lowercase hex, idempotency key 1–100 bytes. Đây là endpoint nền; G04/G05 thêm policy loại file và quyền chia sẻ theo lesson/submission. Chưa tự mở private object cho giáo viên khác hoặc phụ huynh vì có UUID.

Staging PUT URL sống 15 phút, trỏ key phát sinh theo tenant/object, không nhận raw bucket key từ client. Confirm đọc bounded stream, xác minh bytes và ghi immutable sealed version bằng SHA256 SigV4; đổi staging sau confirm không đổi file đã chốt. Bốn confirm/process là giới hạn concurrency cho buffer. Retry cùng key+metadata trả object cũ; key có metadata khác trả 409. Download là attachment, TTL ngắn; URL đã cấp còn dùng được đến expiry. Storage_bytes là capacity dùng bucket lifetime `1970-01-01`, không reset mỗi chu kỳ subscription. Orphan chưa confirm được release quota sau cleanup; xóa nội dung đã xác nhận và reclaim capacity thuộc workflow content ở phase sau.

## Platform API

Process riêng `control`, hostname `PLATFORM_HOST`, prefix `/api/platform/v1`. Login giới hạn 5 request/phút/IP theo trusted proxy policy. Access token có audience `estude-platform`, kind `platform_access`, session 15 phút và key độc lập. Session được kiểm DB mỗi request, logout revoke ngay. Không có refresh cho operator trong G01. School JWT và operator JWT không dùng chéo nhau.

| Method/path | Contract |
|---|---|
| POST `/login` | `{accountName,password}` → `{accessToken,expiresIn:900}` |
| GET `/me`, POST `/logout` | Operator profile / revoke current session |
| GET `/tenants` | Tối đa 100 tenant metadata; operator CLI tenant-list đọc toàn bộ |
| GET `/plans` | Plan records `{id,code,name,active}` |
| POST `/plans` | `{code,name,limits:{resource:maxAmount},features:{feature:boolean}}` → plan; plan definitions immutable trong G01 |
| GET `/tenants/:tenantId/subscription` | `{tenantId,planId,status,periodStart,periodEnd,revision}` |
| PUT `/tenants/:tenantId/subscription` | `{planId,status,expectedRevision}`; status ACTIVE/TRIAL/SUSPENDED/EXPIRED; plan active; không đổi plan khi quota reserved hoặc usage vượt limit mới |
| POST `/tenants/:tenantId/subscription/renew` | `{periodStart:"YYYY-MM-DD",periodEnd:RFC3339,expectedRevision}`; kỳ cũ hết hạn, kỳ mới không chồng lấn, tối đa 367 ngày |
| GET/PUT `/tenants/:tenantId/settings` | Read branding; write `{displayName,primaryColor:"#rrggbb",expectedRevision}` |
| GET `/tenants/:tenantId/usage` | Tối đa 100 usage bucket gần nhất; used/reserved theo resource/period |

Operator mutations có append-only audit cùng transaction. Không có endpoint impersonation, raw SQL, DDL, arbitrary object key hoặc cập nhật bảng tenant. Provision/lifecycle/migrations dùng owner CLI hiện có; UI control plane ở G12. Plan usage là accounting core, chưa tích hợp billing provider.

## Application adapters

- `saas.Reserve(tx,resource,amount,key)` → reservation UUID. Cùng key/resource/amount chỉ một reservation; key RELEASED không tái dùng. `Settle(tx,id,true|false)` capture/release idempotent, hai kết quả trái nhau conflict. Cần gọi cùng transaction của durable business intent; không dùng một reservation để chạy nhiều provider operation. SQL derives tenant từ role, không cấp DML platform cho tenant.
- `mailer.Enqueue(ctx,tenant,Input)` → delivery ID. Template `otp` V1 có biến `{code:6 digits}`; `welcome` V1 có `{school}`. ExpiresAt nằm trong 24h; secret variables AES-256-GCM với AAD tenant/delivery/template/version. Outbox/Redis chỉ có reference và operation ID, không OTP. Retry tối đa 5 lần đối với lỗi chắc chắn chưa được chấp nhận; lỗi sau SMTP DATA chuyển AMBIGUOUS, không tự resend. Accepted/SENT nghĩa SMTP đã nhận, không đảm bảo thư đã vào inbox người nhận.
- `jobs.EmitFor(tx,type,consumer,aggregateID,payloadVersion,operationID,payload)` cùng transaction nguồn, payload tối đa 64 KiB. Enqueued reference V1 chứa tenant/event/operation. Envelope V0 còn được đọc cho task foundation cũ; dispatcher mới luôn phát V1. Consumer check payloadVersion=1, owner consumer, inbox; unknown task metadata/type vào DLQ. External handler phải có durable state/lease riêng như mailer, không được dựa inbox để hứa exactly-once provider.
- Scheduler tạo maintenance tick mỗi 5 phút; key theo tenant/name/bucket, event cùng transaction. Startup tạo bucket hiện tại, maintenance truy các record quá hạn để catch-up; không phát lại hàng loạt mọi tick cũ. G01 maintenance chưa thay các cron học tập của G07/G10/G11.
