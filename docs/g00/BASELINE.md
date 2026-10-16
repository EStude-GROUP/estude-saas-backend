# Baseline và khác biệt đã biết — 15/10/2026

Baseline chạy trên source hiện tại, không thay đổi NestJS/Next.js. [source-snapshot.json](source-snapshot.json) giữ Git HEAD (khi có repo) cùng SHA-256 của 749 file source/test/config; [source-inventory.json](source-inventory.json) giữ 221 file backend production cùng owner/phase, DTO/call site/domain/hooks. Hash của working file mới là snapshot có thẩm quyền; commit ID không bao trùm thay đổi chưa commit. Không đọc `.env`, export MongoDB hoặc gọi provider thật.

Kết quả chính thức trong [evidence/baseline-results.json](evidence/baseline-results.json), log cùng thư mục:

| Check | Kết quả | Bằng chứng |
|---|---|---|
| NestJS unit | 101 suite, 1.127 test pass | backend-unit.txt |
| NestJS build + lint | Pass, không lint error | backend-build.txt, backend-lint.txt |
| Next unit | 250 test pass | frontend-unit.txt |
| Next build | Pass | frontend-build.txt |
| Next typecheck sau build | Pass | frontend-typecheck.txt |
| Next lint | Pass, 0 error và 1 warning có sẵn | frontend-lint.txt |
| Go vet + race tests + build | Pass; 5 unit test hiện có | go-checks.txt |
| Go integration PostgreSQL/Redis | Pass, 9 subtest của foundation | go-integration.txt |
| DDL PostgreSQL17 đích | Pass trên schema tạm, 103 table và constraint assertions | schema-validation.txt |
| OpenAPI/coverage/source/spec | Kiểm bằng verify.cjs | spec-validation.json |

Go integration dùng Compose project riêng, port ngẫu nhiên, DB test/tmpfs, cleanup trap. DDL kiểm cả cú pháp, Lesson→ClassTopic FK, missing teacher bị chặn, root folder NULL không trùng, một năm active, invalid range và nullable decimal metadata; không chạy ứng dụng nghiệp vụ chưa port. Go test thông thường bỏ qua integration khi thiếu isolated flag; dòng integration pass được chứng minh bằng script riêng.

Lần đầu typecheck chạy đồng thời Next build bị TS6053 do build xóa/tạo lại `.next/types`. Đây là lỗi thứ tự chạy kiểm chứng, đã chạy lại typecheck **sau khi build kết thúc** và pass, không sửa source để che lỗi. Log lần lỗi giữ ở frontend-typecheck-build-race.txt/exit. Quy trình chuẩn phải tuần tự build → typecheck. Warning frontend tồn tại tại `tests/assignment.test.cjs:139`: biến `permission` chưa dùng. G00 ghi nhận, không sửa test nghiệp vụ ngoài phạm vi.

Legacy E2E/live MongoDB/S3/AI/mail và browser walkthrough chưa chạy. Không có môi trường provider cô lập trong G00; unit tests/mocks và foundation isolated integration không đủ chứng minh toàn bộ production LMS. 70 scenario đích trong acceptance catalog được ghi **SPECIFIED_NOT_EXECUTED**, cần thực thi ở G01–G13.

## Khác biệt có chủ đích và việc bàn giao

| ID | Nguồn/hiện trạng | Quyết định đích | Owner |
|---|---|---|---|
| D01 | ObjectId ở entity API và client validators | UUID; giữ snapshot option/question/clientEventId opaque; sửa client cùng phase | Mọi phase |
| D02 | Error envelope Go hiện thiếu statusCode/path/code nhất quán với nguồn | Contract lỗi giữ field cũ + requestId/code; conflict chuẩn hóa 409 | G01/G02 |
| D03 | Session foundation xoay token nhưng chưa có giải pháp nhiều tab đầy đủ | Single-flight refresh giữa tab, giữ reuse detection; không double-send gây revoke giả | G02 |
| D04 | Dynamic permissions có tài liệu cross-role, UI RoleGate và test vẫn ràng portal role | Giữ portal role ở G02; permission ANY + scope không đồng nghĩa quyền vào portal khác | G02/G12 |
| D05 | `/student/calendar` thiếu route permission mapping nên deny-all | Bổ sung mapping đúng permission; test granted/denied | G09 |
| D06 | Socket.IO nguồn | Chuyển WebSocket JSON + sửa client cùng phase; REST catch-up/correlation/dedupe | G09 |
| D07 | Dates/numeric/Mongo nullable unique khác PostgreSQL | Explicit date boundary, fixed decimal, zero/null, NULLS NOT DISTINCT, partial uniqueness | G03/G07/G08/G11 |
| D08 | PermissionConfiguration.policy JSON | Chuẩn hóa policy groups/assignments/revision/audit, giữ explicit-empty | G02 |
| D09 | Notification foundation một người nhận, source fan-out recipients | Notification + recipients, consumer/dedupe migration riêng | G09 |
| D10 | Readiness chưa kiểm schema version, trusted proxy/IP và replay/reconcile chưa đủ | Hoàn thiện gate/allowlist proxy CIDR/queue operations | G01 |
| D11 | CourseOffering tạm dừng, student signup tắt, insights có flag | Giữ ba trạng thái, không tự bật hoặc bỏ endpoint | G02/G03/G10 |
| D12 | Source roster current và soft-delete có thể mất interval rõ ràng | Bổ sung enrollment/teacher assignment intervals, giữ source recipient snapshot/history | G03 |
| D13 | PostgreSQL core chưa có vector extension, source embedding array | G10 chốt provider/dimension/metric và migration pgvector; G00 chỉ bảo toàn data shape | G10 |

D01–D13 là quyết định kỹ thuật và backlog để triển khai, không có mục nào chứng minh đã sửa runtime trong G00. Phát hiện lệch mới trong từng phase phải bổ sung decision và test; không tự coi bug cũ là nghiệp vụ cần tái tạo.

## Chạy lại

Cài dependency hiện có của hai repo theo lockfile nếu thiếu. `npm ci --prefix scripts/g00/tooling --ignore-scripts` chỉ cài validator phát triển, không thêm Node vào runtime Go. Từ estude-backend-go:

```bash
bash scripts/g00/generate.sh
bash scripts/g00/validate-schema.sh
```

Sau khi source thay đổi, chạy baseline tương ứng và cập nhật evidence; không tái sử dụng log cũ để chấp nhận snapshot mới. Các command baseline đầy đủ nằm trong baseline-results.json. Không chạy build và typecheck Next đồng thời. `generate.sh` chỉ đọc source và ghi artifact, không bootstrap NestJS hoặc kết nối database.
