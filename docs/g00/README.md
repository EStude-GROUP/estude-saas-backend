# G00 — Hồ sơ chốt phạm vi và thiết kế

**Trạng thái: ACCEPTED ngày 15/10/2026**, đủ G00.1–G00.4. [Biên bản hoàn tất](evidence/completion.json) và [ledger](../MIGRATION_SCOPE.json) ghi trạng thái và bằng chứng từng mục.

Phạm vi G00: đặc tả đủ nghiệp vụ nguồn và hợp đồng đích để triển khai Go SaaS theo giai đoạn. Mỗi trường/trung tâm là một tenant, một PostgreSQL database với schema riêng, dữ liệu khởi tạo mới. G00 không bao gồm port toàn bộ API, seed dữ liệu ứng dụng hoàn chỉnh hoặc chạy 70 scenario đích trên Go.

| Work package | Đầu ra có thể kiểm tra |
|---|---|
| G00.1 — Inventory | [NON_HTTP](NON_HTTP.md), [source inventory](source-inventory.json), [source snapshot](source-snapshot.json), [call graph](call-graph.json), ledger: 339 API / 92 model / 104 page / 6 workflow nền |
| G00.2 — API contract | [API_CONTRACT](API_CONTRACT.md), [matrix](API_MATRIX.md), [OpenAPI 3.0.3](openapi.target.json), request/response schemas, auth/permission/scope/date/file/job/realtime rules |
| G00.3 — Data và module | [DATA_MODEL](DATA_MODEL.md), [model matrix](MODEL_MATRIX.md), [DDL đích](schema.target.sql), [MODULE_BOUNDARIES](MODULE_BOUNDARIES.md): owner, FK/index/unique/null/decimal/snapshot và transaction interfaces |
| G00.4 — Fixture/acceptance | [ACCEPTANCE](ACCEPTANCE.md), [70 scenario](acceptance-catalog.json), [fixture blueprint](fixtures.json): 2 tenant, khóa kỳ, rời lớp, bài đang làm, zero/null, race/retry, unlink, câu lỗi/thi bù, AI cancel |

[Báo cáo baseline](BASELINE.md) ghi test đã chạy, một lint warning có sẵn và các khác biệt có chủ đích. [Spec validation](evidence/spec-validation.json) kiểm coverage/hash/reference/shape/ownership/gates; [baseline results](evidence/baseline-results.json) và log SQL kiểm chứng đầu ra. Kết quả G00 chỉ được đánh dấu ACCEPTED trong ledger sau khi hai nhóm kiểm chứng này pass.

Nền Go còn thiếu phần G01/G02; chưa có legacy endpoint nào được nghiệm thu toàn bộ nghiệp vụ. Việc hoàn tất G00 không thay trạng thái các API/model/page/job sang ACCEPTED. CourseOffering giữ pause, insights mặc định tắt, self-register học sinh vẫn bị vô hiệu hóa.

Tái tạo artifact: `bash scripts/g00/generate.sh`. Kiểm DDL trên PostgreSQL test: `bash scripts/g00/validate-schema.sh`. Cài validator theo lockfile: `npm ci --prefix scripts/g00/tooling --ignore-scripts`.
