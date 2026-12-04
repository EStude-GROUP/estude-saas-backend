# SaaS backend trên EC2 dùng chung với EStude cũ

Triển khai riêng tại `ec2-user@56.10.108.71:~/estude-saas-backend`.
Compose project `estude-saas-prod` có PostgreSQL/Redis/volumes/network riêng.
Backend Node `estude-backend-dev`, port 8080, database cũ và vhost
`/etc/nginx/conf.d/estude-backend.conf` được giữ nguyên.

| Thành phần | Địa chỉ |
| --- | --- |
| SaaS API | `https://saas-api.estude.io.vn` |
| SaaS Admin trên Vercel | `https://saas-admin.estude.io.vn` |
| Portal trường | `https://<portal>-<slug>.estude.io.vn` |
| Go API trên host EC2 | `127.0.0.1:8090` |
| Go control trên host EC2 | `127.0.0.1:8092` |

## Khởi tạo

Build image trên máy phát triển để giảm dung lượng và RAM sử dụng trên EC2:

```bash
docker build -t estude-saas/backend:ec2-20261019 .
set -o pipefail
docker save estude-saas/backend:ec2-20261019 estude-postgres-vector:17-0.8.2 redis:7.4-alpine \
  | gzip -1 \
  | ssh -i /path/to/estude-backend.pem ec2-user@56.10.108.71 'set -o pipefail; gunzip | docker load'
```

Image PostgreSQL được build từ `deploy/postgres/Dockerfile`. Các file trong thư
mục này được đặt trực tiếp trong `~/estude-saas-backend` trên EC2, cùng
`deploy/postgres/001_roles.sql` được đổi tên thành `001_roles.sql`.

EC2 hiện đã có `.env` quyền 0600, mật khẩu riêng, CA/chứng chỉ nội bộ PostgreSQL
trong `tls/` và cấu hình Redis có xác thực trong `redis.conf`. Script khởi tạo
một lần đã được xóa sau khi sử dụng. Các lệnh dưới đây sử dụng cấu hình đã có;
khi chuyển sang server khác cần chuẩn bị lại các file cấu hình và chứng chỉ này.
Giữ nguyên chúng khi cập nhật image. Không nhập dữ liệu MongoDB của backend cũ.

Production dùng tài khoản DB riêng theo nhiệm vụ; chế độ một tài khoản của local
không áp dụng cho production. Ứng dụng xác thực PostgreSQL bằng TLS `verify-full`.
Port PostgreSQL và Redis chỉ nằm trong network Docker.

Trong thư mục triển khai trên EC2:

```bash
docker compose --env-file .env config --quiet
docker compose up -d --wait postgres redis
docker compose run --rm --no-deps provisioner /app/estude migrate-control
docker compose up -d
docker compose ps
curl -f http://127.0.0.1:8090/readyz
curl -f http://127.0.0.1:8092/readyz
```

Tài khoản SaaS `saas.admin` được tạo bằng CLI `operator-create`, với biến môi
trường `BOOTSTRAP_OPERATOR_PASSWORD` lấy từ `.env` riêng trên EC2. Mật khẩu này
khác mật khẩu local và không đưa vào Vercel hoặc Git. CLI không tự tạo lại hoặc
đổi mật khẩu tài khoản đã tồn tại. Hệ thống bắt đầu với dữ liệu trường trống.

## DNS và HTTPS

Trong vùng DNS **estude.io.vn**, thêm:

| Host | Loại | Giá trị |
| --- | --- | --- |
| `saas-api` | A | `56.10.108.71` |

HTTPS đã được bật cho `saas-api.estude.io.vn`. HTTP chuyển hướng sang HTTPS;
đường dẫn ACME vẫn phục vụ tại `/var/www/estude-saas-acme` để gia hạn chứng chỉ.
Kiểm tra trên EC2:

```bash
curl -f https://saas-api.estude.io.vn/readyz
systemctl status estude-saas-certbot.timer
```

Script bật HTTPS một lần đã được xóa sau khi sử dụng. Timer
`estude-saas-certbot.timer` và service tương ứng nằm trong `/etc/systemd/system/`,
gia hạn riêng chứng chỉ SaaS và reload Nginx khi gia hạn thành công. Chứng chỉ
SaaS ban đầu có hạn đến 17/01/2027; chứng chỉ và vhost của API Node cũ giữ nguyên.
File `nginx-http.conf` dành cho bước cấp chứng chỉ trên server mới, còn
`nginx-https.conf` là vhost đang dùng. Chứng chỉ PostgreSQL nội bộ nằm trong
`tls/`; chứng chỉ server có hạn 825 ngày và cần được xoay trước khi hết hạn.

## Bucket S3 dùng chung

Tài liệu SaaS nằm trong `tenants/<tenant UUID>/staging/` và
`tenants/<tenant UUID>/sealed/`. Cả hai đường dẫn phải từ chối đọc ẩn danh.
Nếu dùng chung bucket có quy tắc public-read của EStude cũ, bổ sung statement
sau vào bucket policy hiện tại (thay `BUCKET_NAME` và `STORAGE_ACCOUNT_ID`
bằng bucket và AWS account của credentials backend):

```json
{
  "Sid": "DenyExternalSaaSTenantObjectReads",
  "Effect": "Deny",
  "Principal": "*",
  "Action": ["s3:GetObject", "s3:GetObjectVersion"],
  "Resource": "arn:aws:s3:::BUCKET_NAME/tenants/*",
  "Condition": {
    "StringNotEquals": { "aws:PrincipalAccount": "STORAGE_ACCOUNT_ID" }
  }
}
```

Giữ các statement hiện có cho những thư mục khác. Theo
[AWS IAM](https://docs.aws.amazon.com/IAM/latest/UserGuide/reference_policies_condition-keys.html#condition-keys-principalaccount),
request ẩn danh có `aws:PrincipalAccount=anonymous`; URL được ký bằng credentials
backend vẫn truy cập được. Sau khi đổi policy, kiểm tra một object tồn tại:
đọc ẩn danh trả 403, đọc qua URL ký trả 200/206, và tải tài liệu qua giao diện
phải xác nhận thành công. Nếu S3 cho đọc ẩn danh, backend từ chối xác nhận;
lỗi này là cấu hình lưu trữ, không phải thiếu bản ghi tài liệu.

## Frontend Vercel

Tạo project **riêng** từ source `estude-saas-admin`, framework Next.js, Node 22+.
Thiết lập môi trường Production:

```ini
CONTROL_API_URL=https://saas-api.estude.io.vn
PLATFORM_HOST=saas-admin.estude.io.vn
```

Thêm domain `saas-admin.estude.io.vn` vào project. Tạo bản ghi CNAME `saas-admin`
theo đúng giá trị Vercel hiển thị, rồi deploy/redeploy sau khi lưu env. Truy cập
`https://saas-admin.estude.io.vn/platform`; hostname preview `.vercel.app` không
được cấu hình để đăng nhập control API. Không đưa JWT, mật khẩu DB hoặc SSH key
vào frontend. `NEXT_PUBLIC_TENANT_PORTAL_PORT` có thể bỏ trống: domain thật dùng
HTTPS mặc định, không dùng port 8091.

Next server chuyển tiếp HTTP Host của admin nhưng dùng hostname SaaS API để
xác thực chứng chỉ TLS/SNI. Hai domain có thể trỏ tới Vercel và EC2 khác nhau.
Source school frontend `estude-frontend` là project triển khai riêng, dùng
`NEXT_PUBLIC_API_URL=/api/v1` và server-only `GO_API_URL=https://saas-api.estude.io.vn`.
Next chuyển tiếp HTTP và WebSocket theo Host của trường; Vercel Functions cần
bật Fluid Compute cho chat. Xem [hướng dẫn FE](../../../estude-frontend/README.md#deploy-frontend-trường-học-lên-vercel).
Tạo trường trong console chỉ đăng ký địa chỉ, chưa tạo DNS/project/chứng chỉ
Vercel cho các portal. Wildcard một cấp không bao phủ hostname portal hai cấp.

## Vận hành và cập nhật

### CI/CD GitHub Actions

Workflow `.github/workflows/ci-cd.yml` chạy kiểm tra trên mọi push/pull request.
Khi push **`main`**, chỉ sau khi CI thành công mới publish và deploy. Có thể chạy
lại từ **Actions → Go SaaS backend CI/CD → Run workflow**, chọn `main`.
Workflow không deploy pull request/nhánh khác và bỏ qua commit đã bị `main`
mới hơn thay thế. Các lần chạy cùng nhánh được tuần tự hóa, không hủy deploy
đang chạy; server còn có `flock` chống chạy trùng với deploy thủ công.

Ba job `verify`, `integration` và `image` chạy song song. Job `image` biên dịch
tám binary trong một lệnh Go trên runner, lưu module/package cache theo revision
và đóng gói bằng target `ci` của Dockerfile. Runtime và PostgreSQL fixture dùng
cache BuildKit riêng. Lệnh `docker build .` thông thường vẫn biên dịch từ source.

Sau container/PDF smoke test, image được chuyển qua artifact có thời hạn một ngày.
Job `publish` chỉ chạy khi cả ba job thành công: kiểm tra image ID sau khi tải
artifact, tag và push đúng image đã kiểm thử; không build lại. Job `deploy` tiếp tục
nhận image theo digest từ GHCR. Không đổi các bước backup, migration và readiness.
Lần chạy đầu tiên cần tạo cache; thời gian tiết kiệm phải đo trên các lần chạy
GitHub Actions sau khi áp dụng, không suy ra trực tiếp từ tốc độ build local.

Trong repository **SaaS-Estude/estude-backend**, vào **Settings → Secrets and
variables → Actions → New repository secret**, thêm:

| Secret | Giá trị |
| --- | --- |
| `SSH_HOST` | `56.10.108.71` |
| `SSH_PORT` | `22` (có thể bỏ, mặc định 22) |
| `SSH_USER` | `ec2-user` |
| `SSH_PRIVATE_KEY` | Toàn bộ nội dung file PEM dùng kết nối EC2, gồm dòng BEGIN/END |
| `SSH_KNOWN_HOSTS` | Dòng public host key bên dưới, đã đối chiếu qua kết nối SSH hiện có |

```text
56.10.108.71 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAILXlLkmvHv+zpvaozE+UtRJOqkYWJUTHREW2Y77cubbA
```

Host key là khóa công khai của **server**, khác với PEM bí mật. Khi thay server
hoặc đổi port, xác minh lại host key; không tắt `StrictHostKeyChecking`.
Security Group cần cho phép runner GitHub kết nối SSH tới EC2. Nếu SSH chỉ cho
phép IP máy cá nhân thì runner không kết nối được; dùng runner có IP cố định
hoặc runner tự quản lý phù hợp với cấu hình mạng hiện tại.

Image riêng có tên `ghcr.io/saas-estude/estude-saas-backend:sha-<commit>`; deploy
bằng **digest bất biến** của image vừa build, không dùng tag `latest`. Workflow
publish bằng `GITHUB_TOKEN` với `packages: write`, còn job deploy chỉ có
`packages: read`. Token được truyền qua stdin của SSH, Docker login trong thư
mục tạm trên EC2 và xóa sau deploy. **Không cần thêm `GHCR_TOKEN` hoặc PAT**.
Nếu tổ chức hạn chế GitHub Packages, cho repository quyền publish/read package
này. Xem [tài liệu publish image của GitHub](https://docs.github.com/en/actions/tutorials/publish-packages/publish-docker-images).

Mỗi lần deploy:

1. Chuyển `deploy.sh` và `compose.yml` vào
   `~/estude-saas-backend/releases/<run-id>-<attempt>/`; giữ `.env`, TLS và Redis
   config đang có trên server. Kiểm tra Compose, tải image trước khi dừng ứng dụng.
2. Dừng sáu process SaaS, sao lưu PostgreSQL custom archive và kiểm tra archive
   bằng `pg_restore --list`. Bản sao Compose và `.env` cũ nằm cùng backup, quyền
   riêng cho user triển khai. Nếu backup lỗi, bật lại phiên bản cũ.
3. Chạy `migrate-control` rồi `migrate-tenants` bằng image mới, mỗi lệnh tối đa
   10 phút. Đây là khoảng bảo trì có gián đoạn API SaaS.
4. Chỉ đổi `SAAS_IMAGE` trong `.env`, cập nhật Compose rồi khởi động lại `api`,
   `control`, `worker`, `dispatcher`, `scheduler`, `provisioner` với `--no-deps`.
   PostgreSQL/Redis, volumes, Nginx và backend Node cũ không được cập nhật.
5. Kiểm tra readiness API/control nội bộ, image của sáu process, readiness qua
   HTTPS và health/ID/restart count/Nginx của backend cũ. Thành công mới ghi
   `deployed-image.txt` trên server.

Nếu migration/startup/readiness lỗi, Actions báo đỏ và giữ backup tại
`~/estude-saas-backend/backups/release-<run-id>-<attempt>/`. Khi migration đã bắt
đầu, không tự rollback image hoặc database: schema giữa các tenant có thể đã
thay đổi. Sửa nguyên nhân rồi chạy lại workflow của `main` hiện tại; nếu cần
khôi phục dữ liệu, dùng backup trong thời gian bảo trì. Không tự chạy image cũ
với schema mới. Backup chứa dữ liệu và `.env` bí mật, không đưa vào Git/artifact;
chuyển bản sao ra nơi lưu trữ riêng và quản lý thời gian giữ theo nhu cầu.
Sao lưu định kỳ ra S3 Object Lock (không xóa được khi bị tấn công) xem
[BACKUP.md](BACKUP.md); `backup.sh` và unit systemd cài thủ công, CD không tự cập nhật.

CD không build trên EC2, không chạy `compose down`, không xóa volumes hay prune
image. Image/backup cũ được giữ để phục hồi; theo dõi dung lượng ổ đĩa sau các
lần deploy. Cấu hình Nginx/TLS và image PostgreSQL thay đổi bằng quy trình vận
hành riêng, không tự áp dụng khi push code ứng dụng.

### Kiểm tra thủ công

```bash
cd ~/estude-saas-backend
docker compose ps
docker compose logs --tail=100 api control worker provisioner
docker stats --no-stream
df -h /
```

Sao lưu trước khi cập nhật image/migration (lưu bản sao ngoài EC2 trước khi đưa
dữ liệu thật vào sử dụng):

```bash
umask 077
docker compose exec -T postgres pg_dump -U estude_owner -d estude_saas -Fc \
  > "backups/estude-saas-$(date +%Y%m%d-%H%M%S).dump"
```

Chuyển image phiên bản mới lên EC2, đổi `SAAS_IMAGE` trong `.env`, chạy migration
control và `migrate-tenants` bằng provisioner, sau đó `docker compose up -d` để
các process cùng phiên bản. Chỉ chạy các lệnh này trong thư mục SaaS. Không xóa
volumes để cập nhật code. Rollback database cần dựa trên bản sao lưu và khả năng
tương thích migration; đổi image cũ không tự hoàn tác schema.

Đối chiếu backend cũ sau triển khai:

```bash
docker inspect --format '{{.Id}} {{.RestartCount}}' estude-backend-dev
sudo sha256sum /etc/nginx/conf.d/estude-backend.conf
curl -f https://api.estude.io.vn/api/v1/health
```

## Cloudflare proxy cam và tự thiết lập domain trường

Xem [hướng dẫn domain](../../docs/domains/README.md) cho migration `015`, shared
`PORTAL_PROXY_SECRET`, Cloudflare/Vercel token và thứ tự deploy. Các proxy mới dùng
Host của `saas-api` để kết nối qua Cloudflare, còn hostname trường/quản trị được ký
riêng. Địa chỉ mới dùng `admin-<slug>.estude.io.vn`; trường cũ có thể chuyển trong
chi tiết trường. Compose production chỉ truyền provider token cho provisioner.
