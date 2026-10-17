# Kiểm tra dự án

Chạy từ `estude-backend-go`. Các lệnh dưới đây kiểm source hiện tại; không cần báo cáo nghiệm thu đã lưu.

```bash
make check                 # gofmt, vet và unit tests với race detector
make build                 # build bảy binary Go
make integration           # PostgreSQL/Redis/S3 fixture cô lập
make test-g12              # API hồi quy, hai Next apps, Chrome và Docker
ESTUDE_G12_API_ONLY=1 make test-g12
make test-console          # SaaS admin độc lập
```

Integration cần Docker và dependency test theo lockfile trong `scripts/g01/tooling`. Luồng Chrome cần dependency frontend, SaaS admin và tooling trong `scripts/g02/tooling`. Go host cần Poppler và util-linux cho kiểm PDF. Fixture dùng database/Redis/S3 riêng, không dùng dữ liệu của trường đang chạy.

Các target `make test-g03` đến `make test-g11` vẫn giữ để chạy các bộ kiểm tra theo module. `scripts/gNN/check.sh <tên-kiểm-tra>` ghi output dưới `/tmp/estude-gNN-evidence`; đổi thư mục bằng `ESTUDE_GNN_EVIDENCE_DIR`. Repo không lưu log, ảnh chụp hoặc manifest nghiệm thu và không còn các target `verify-gNN` dựa trên báo cáo cũ.

Frontend trường:

```bash
cd ../estude-frontend
npm test
npm run lint
npm run build
```

SaaS admin:

```bash
cd ../estude-saas-admin
npm test
npm run typecheck
npm run lint
npm run build
```

Chạy build và typecheck Next.js tuần tự vì build có thể thay đổi `.next/types`.

Đặc tả migration G00 vẫn được giữ. `node scripts/g00/verify.cjs` kiểm coverage, OpenAPI, dữ liệu và source legacy; `bash scripts/g00/validate-schema.sh` kiểm DDL trên PostgreSQL fixture. Đây là kiểm thiết kế, không thay thế kiểm nghiệp vụ.

Trạng thái migration nằm trong [kế hoạch](MIGRATION_PLAN.md) và [ledger](MIGRATION_SCOPE.json). G13 tiếp tục workload/capacity, provider thật, backup/restore và cutover production.
