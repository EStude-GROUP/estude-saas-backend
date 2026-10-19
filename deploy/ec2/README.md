# SaaS backend trên EC2 dùng chung với EStude cũ

Triển khai riêng tại `ec2-user@56.10.108.71:~/estude-saas-backend`.
Compose project `estude-saas-prod` có PostgreSQL/Redis/volumes/network riêng.
Backend Node `estude-backend-dev`, port 8080, database cũ và vhost
`/etc/nginx/conf.d/estude-backend.conf` được giữ nguyên.

| Thành phần | Địa chỉ |
| --- | --- |
| SaaS API | `https://saas-api.estude.io.vn` |
| SaaS Admin trên Vercel | `https://saas-admin.estude.io.vn` |
| Portal trường | `https://<portal>.<slug>.saas.estude.io.vn` |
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
