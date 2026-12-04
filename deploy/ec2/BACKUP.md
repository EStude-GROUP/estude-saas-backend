# Sao lưu dữ liệu các trường lên S3 Object Lock

Bản sao lưu ngoài EC2, không xóa/sửa được trong thời gian giữ, để khôi phục khi
server, database hoặc credential ứng dụng bị tấn công (ransomware, xóa dữ liệu,
mã hóa volume). Mỗi lần chạy lưu **toàn bộ** database `estude_saas`: schema
`platform` và mọi schema `tenant_<uuid>` của các trường, cùng định nghĩa role.

## Cơ chế

```text
timer (mỗi ngày 02:15) → backup.sh
  pg_dumpall --roles-only --no-role-passwords → roles.sql
  pg_dump -Fc → database.dump → pg_restore --list (kiểm tra)
  → container `backup` (/app/backup upload)
      AES-256-GCM theo khối 1 MiB, khóa riêng BACKUP_ENCRYPTION_KEY
      PutObject + Object Lock (COMPLIANCE, giữ 35 ngày) → đọc lại retention
  → xóa file tạm trên EC2
```

- **Object Lock COMPLIANCE**: trong thời gian giữ, không ai xóa/ghi đè được phiên
  bản đã lưu, kể cả root account AWS. Ghi đè cùng key chỉ tạo phiên bản mới; bản
  cũ vẫn còn và chỉ bản nào giải mã + xác thực được mới dùng để khôi phục.
- **Mã hóa phía client**: S3 chỉ giữ ciphertext. Mỗi object có salt/nonce riêng;
  sửa, cắt, đổi thứ tự khối hoặc sai khóa đều bị từ chối khi tải về.
- **Credential riêng**: container `backup` chỉ nhận biến `BACKUP_*`, không có mật
  khẩu database hoặc `STORAGE_*`. Lộ credential ứng dụng không chạm được bucket backup;
  lộ credential backup chỉ ghi thêm object, không xóa được bản đã khóa.
- **Dump được kiểm tra trước khi upload**: dump lỗi/rỗng không trở thành bản khóa.
  Lệnh upload yêu cầu đúng số byte; input ngắn hơn bị hủy, không lưu object.
- Lệnh không kết nối database, nên `pg_dump` luôn cùng phiên bản với PostgreSQL.

## 1. Tạo bucket (một lần, bằng tài khoản quản trị AWS)

Dùng bucket **riêng**, khác bucket tài liệu và khác bucket EStude cũ. Object Lock
phải bật khi tạo bucket (tự bật versioning). Ví dụ region Singapore:

```bash
aws s3api create-bucket --bucket estude-saas-backup-<tên-riêng> \
  --region ap-southeast-1 \
  --create-bucket-configuration LocationConstraint=ap-southeast-1 \
  --object-lock-enabled-for-bucket
aws s3api put-public-access-block --bucket estude-saas-backup-<tên-riêng> \
  --public-access-block-configuration BlockPublicAcls=true,IgnorePublicAcls=true,BlockPublicPolicy=true,RestrictPublicBuckets=true
aws s3api put-bucket-encryption --bucket estude-saas-backup-<tên-riêng> \
  --server-side-encryption-configuration '{"Rules":[{"ApplyServerSideEncryptionByDefault":{"SSEAlgorithm":"AES256"}}]}'
```

Retention mặc định của bucket (lưới an toàn nếu một object không mang header khóa):

```bash
aws s3api put-object-lock-configuration --bucket estude-saas-backup-<tên-riêng> \
  --object-lock-configuration '{"ObjectLockEnabled":"Enabled","Rule":{"DefaultRetention":{"Mode":"COMPLIANCE","Days":35}}}'
```

Lifecycle dọn bản hết hạn để chi phí không tăng mãi (S3 chỉ xóa sau khi hết khóa):

```bash
aws s3api put-bucket-lifecycle-configuration --bucket estude-saas-backup-<tên-riêng> \
  --lifecycle-configuration '{"Rules":[{"ID":"expire-old-backups","Status":"Enabled","Filter":{"Prefix":"estude-saas/postgres/"},"Expiration":{"Days":36},"NoncurrentVersionExpiration":{"NoncurrentDays":1},"AbortIncompleteMultipartUpload":{"DaysAfterInitiation":2}}]}'
```

> **COMPLIANCE là không thể đảo ngược**: không rút ngắn được thời gian giữ, không
> xóa sớm được, kể cả khi upload nhầm. Hãy thử trước bằng `BACKUP_LOCK_MODE=GOVERNANCE`
> và `BACKUP_RETENTION_DAYS=1` trên bucket thử nghiệm. Chi phí ước tính: kích thước
> dump × 1 lần/ngày × 35 ngày.

## 2. IAM user chỉ ghi cho EC2

Tạo IAM user riêng (ví dụ `estude-saas-backup-writer`), access key chỉ dùng trong
`.env` trên EC2. Thay `BUCKET`:

```json
{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Sid": "WriteAndVerifyBackups",
      "Effect": "Allow",
      "Action": ["s3:PutObject", "s3:PutObjectRetention", "s3:GetObject", "s3:GetObjectVersion",
                 "s3:GetObjectRetention", "s3:AbortMultipartUpload"],
      "Resource": "arn:aws:s3:::BUCKET/estude-saas/postgres/*"
    },
    {
      "Sid": "InspectBucket",
      "Effect": "Allow",
      "Action": ["s3:ListBucket", "s3:GetBucketObjectLockConfiguration", "s3:GetBucketVersioning"],
      "Resource": "arn:aws:s3:::BUCKET"
    },
    {
      "Sid": "NeverWeakenBackups",
      "Effect": "Deny",
      "Action": ["s3:DeleteObject", "s3:DeleteObjectVersion", "s3:BypassGovernanceRetention",
                 "s3:PutBucketObjectLockConfiguration", "s3:PutLifecycleConfiguration",
                 "s3:PutBucketPolicy", "s3:DeleteBucketPolicy", "s3:PutBucketVersioning", "s3:DeleteBucket"],
      "Resource": ["arn:aws:s3:::BUCKET", "arn:aws:s3:::BUCKET/*"]
    }
  ]
}
```

Bảo vệ tài khoản AWS quản trị bằng MFA; không lưu credential quản trị trên EC2.

## 3. Cấu hình trên EC2

Sinh khóa mã hóa **một lần**, lưu bản sao ở password manager/két ngoài EC2.
**Mất khóa = mọi bản backup vô dụng**; không đổi khóa khi chưa có kế hoạch,
bản cũ vẫn cần khóa cũ để giải mã.

```bash
openssl rand -base64 32
```

Thêm vào `~/estude-saas-backend/.env` (quyền 0600):

```dotenv
BACKUP_S3_REGION=ap-southeast-1
BACKUP_S3_BUCKET=estude-saas-backup-<tên-riêng>
BACKUP_S3_ACCESS_KEY=<access key IAM backup>
BACKUP_S3_SECRET_KEY=<secret key IAM backup>
BACKUP_ENCRYPTION_KEY=<base64 32 byte>
# Tùy chọn (mặc định):
# BACKUP_S3_ENDPOINT=https://s3.<region>.amazonaws.com
# BACKUP_S3_PREFIX=estude-saas/postgres/
# BACKUP_LOCK_MODE=COMPLIANCE
# BACKUP_RETENTION_DAYS=35
```

Service `backup` có trong `compose.yml` (profile `backup`, không tự chạy khi
`docker compose up`). Cần image chứa `/app/backup` (bản deploy sau thay đổi này).
Đặt `backup.sh` và hai unit systemd từ thư mục này lên server:

```bash
scp deploy/ec2/backup.sh deploy/ec2/estude-saas-backup.service deploy/ec2/estude-saas-backup.timer \
  ec2-user@<host>:~/estude-saas-backend/
# Trên EC2:
cd ~/estude-saas-backend
chmod 700 backup.sh
docker compose --profile backup run --rm --no-deps backup /app/backup check
./backup.sh            # chạy thử ngay, in key/versionId/retainUntil của roles và database
sudo cp estude-saas-backup.service estude-saas-backup.timer /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now estude-saas-backup.timer
systemctl list-timers estude-saas-backup.timer
journalctl -u estude-saas-backup.service -n 50
```

Timer chạy mỗi ngày lúc 02:15 giờ Việt Nam; `Persistent=true` chạy bù nếu
server tắt. Mất tối đa ~1 ngày dữ liệu (RPO); muốn ngắn hơn thì thêm giờ vào `OnCalendar`.
`check` yêu cầu bucket đã bật versioning + Object Lock, nếu không lệnh dừng.

## 4. Xem, kiểm tra và khôi phục

```bash
docker compose --profile backup run --rm --no-deps backup /app/backup list --limit 20
docker compose --profile backup run --rm --no-deps backup /app/backup verify --key <key>
```

`verify` tải về, giải mã, xác thực toàn bộ và in retention; không ghi file.

Khôi phục (thời gian bảo trì, dừng sáu process ứng dụng trước). Nên khôi phục vào
database/server mới, kiểm tra xong mới chuyển; không ghi đè database đang chạy:

```bash
mkdir -m 700 -p restore
docker compose --profile backup run --rm --no-deps --user "$(id -u)" -v "$PWD/restore:/restore" \
  backup /app/backup download --key <key-roles> --output /restore/roles.sql
docker compose --profile backup run --rm --no-deps --user "$(id -u)" -v "$PWD/restore:/restore" \
  backup /app/backup download --key <key-database> --output /restore/database.dump
# Server mới: PostgreSQL khởi tạo bằng 001_roles.sql và .env cũ; role đã có sẽ báo "already exists".
docker compose exec -T postgres psql -U estude_owner -d postgres < restore/roles.sql
docker compose exec -T postgres createdb -U estude_owner estude_saas_restore
docker compose exec -T postgres pg_restore -U estude_owner -d estude_saas_restore --exit-on-error < restore/database.dump
```

`download` ghi file tạm, chỉ đổi tên thành file đích khi mọi khối đã xác thực.
Muốn khôi phục **một trường**, restore vào database tạm rồi chọn schema
`tenant_<uuid>` (`pg_restore -n tenant_<uuid>`) và đối chiếu registry trong
`platform.tenants`. Xóa thư mục `restore/` sau khi xong vì chứa dữ liệu thật.

Diễn tập khôi phục ít nhất mỗi quý trên server thử nghiệm; một bản backup chưa
từng restore thử chưa được coi là dùng được.

## 5. Tab "Sao lưu" trong SaaS Admin

Tab **Sao lưu** chỉ để xem: bucket có bật Object Lock/versioning không, bản dữ liệu
gần nhất, 30 bản mới nhất cùng chế độ khóa và ngày hết hạn. Tab cảnh báo khi không
có bản **đã khóa** nào trong 26 giờ (timer ngừng chạy). Không có nút tải, khôi phục
hay xóa; các thao tác đó làm trên server theo mục 4.

Control API dùng **IAM user thứ hai chỉ đọc** (ví dụ `estude-saas-backup-reader`),
không dùng key ghi của `backup.sh`. User này liệt kê được object và đọc retention
nhưng **không tải được** nội dung, nên lộ phiên quản trị cũng không lộ dữ liệu. Thay `BUCKET`:

```json
{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Sid": "ListBackups",
      "Effect": "Allow",
      "Action": ["s3:ListBucket", "s3:ListBucketVersions", "s3:GetBucketObjectLockConfiguration", "s3:GetBucketVersioning"],
      "Resource": "arn:aws:s3:::BUCKET"
    },
    {
      "Sid": "ReadRetentionOnly",
      "Effect": "Allow",
      "Action": ["s3:GetObjectRetention"],
      "Resource": "arn:aws:s3:::BUCKET/estude-saas/postgres/*"
    }
  ]
}
```

Thêm vào `.env` trên EC2 rồi khởi động lại control (`docker compose up -d --no-deps control`):

```dotenv
BACKUP_READER_ACCESS_KEY=<access key IAM reader>
BACKUP_READER_SECRET_KEY=<secret key IAM reader>
```

Control dùng chung `BACKUP_S3_REGION/BUCKET/PREFIX` với `backup.sh` nhưng không bao
giờ nhận `BACKUP_S3_SECRET_KEY` hay `BACKUP_ENCRYPTION_KEY` (nếu có, control từ chối
khởi động). Thiếu key reader thì tab báo "Chưa kết nối kho sao lưu", control vẫn chạy.
Tab liệt kê theo **phiên bản**: nếu một key bị ghi đè, bản khóa cũ vẫn hiện và chỉ
bản có khóa còn hạn được tính là bản khôi phục.

## Giới hạn

- Chỉ sao lưu PostgreSQL. File tài liệu/ảnh của trường nằm ở bucket `STORAGE_*`
  (`tenants/<uuid>/...`) chưa được sao lưu bởi lệnh này; để bảo vệ chúng, bật
  versioning + Object Lock hoặc S3 Replication sang bucket backup có Object Lock
  (cấu hình phía AWS). Redis chỉ chứa hàng đợi/cache, không cần khôi phục.
- `.env`, TLS và `redis.conf` không nằm trong backup; giữ bản sao bí mật ở nơi
  riêng (password manager/secret manager).
- Kẻ tấn công chiếm EC2 vẫn có thể ghi thêm object rác hoặc dừng timer; bản đã khóa
  vẫn an toàn. Theo dõi `journalctl`/CloudWatch để phát hiện backup ngừng chạy.
