# CI/CD setup

Backend này dùng cùng luồng với `photo-gallery-manager-be`:

1. Chạy CI trên `main`
2. Build và push Docker image lên GHCR
3. Deploy lên server qua SSH

## Files added

- `.github/workflows/ci-cd.yml`
- `CI_CD.md`

`Dockerfile` và `.dockerignore` của EStude được giữ nguyên.

## Branch behavior

- `main` -> build image tag `dev-latest` -> deploy container `estude-backend-dev`

## Required GitHub secrets

- `SSH_HOST`
- `SSH_PORT`
- `SSH_USER`
- `SSH_PRIVATE_KEY`
- `GHCR_TOKEN`

`GHCR_TOKEN` cần có quyền pull package từ `ghcr.io`.

## Remote server structure

Tạo thư mục sau trên server:

- `$HOME/estude-backend-dev`

Đặt file `.env` tại:

- `$HOME/estude-backend-dev/.env`

## Required runtime env vars

- `PORT`
- `DATABASE_URL`
- `CORS_ORIGINS`
- `JWT_ACCESS_SECRET`
- `JWT_REFRESH_SECRET`
- `REFRESH_COOKIE_SECURE`

Các biến còn lại tham khảo `.env.example`.

## Notes

- Workflow chỉ deploy backend container. MongoDB Atlas và S3 được quản lý riêng.
- Nếu GHCR namespace khác, chỉnh logic đặt tên image trong `.github/workflows/ci-cd.yml`.
