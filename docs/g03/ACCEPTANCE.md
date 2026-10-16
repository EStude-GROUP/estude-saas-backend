# Nghiệm thu G03

**ACCEPTED — 15/10/2026.** [Manifest](evidence/results.json) ghi hash source/log, HTTP coverage của đủ 63 API và mapping gate G00. Mỗi kiểm tra bên dưới có exit code 0.

| Kiểm tra | Kết quả |
|---|---|
| Go format/vet/race/build | PASS; 9 unit tests |
| Integration cô lập | PASS; 57 subtests, gồm 14 G03 và 6 control regression |
| Chrome + Next production | PASS; 10 trang G03, 27 route identity G02, tạo môn và duyệt phụ huynh |
| Frontend unit + lint | PASS; 257 tests |
| Docker build + container smoke | PASS; CLI và API/control/scheduler/dispatcher/worker |

| Gate G00 | Kiểm tra thực thi |
|---|---|
| SC-017 | Ngày Việt Nam sang UTC, timestamp không cộng ngày; rollback năm có học kỳ sai; unique ACTIVE, overlap và containment; shared writer chặn term close, close chặn lần ghi sau |
| SC-018 | Join → withdraw → rejoin tạo ID/interval riêng; current roster không trùng; ScopeAt giữ enrollment cũ; DB chặn hai enrollment mở và sửa/xóa lịch sử |
| SC-019 | Teacher chỉ lớp/môn đã phân công; homeroom không cấp quyền dạy mọi môn; thay giáo viên đóng interval, teacher cũ mất scope hiện hành; user class projection cập nhật |
| SC-020 | Pending không có children; approve/reject/revoke/reactivate/metadata; duplicate idempotency; hai quyết định đồng thời một thắng; read gate serialize với revoke; revision đủ audit; redaction đúng source |
| SC-021 | Cả 15 API pause, không ghi Course; readiness false; fixture chuẩn bị riêng kiểm admin/teacher/student, Course OPEN, members/history và luôn readyForOpen=false |

Các nhóm bổ sung: CSV không được nhận thay XLSX; Excel formula/duplicate/header/error rows và giới hạn 1.000/1.001; tenant JWT/role/strict DTO; append-only audit; inbox retry/invalidation; registered source closure validator rollback trạng thái. Fixture Course do test tạo trực tiếp, không phải kích hoạt hệ thống ứng dụng.

Browser chạy Next production build và mở 10 trang G03 với API Go trả dữ liệu thật: học vụ, lớp, Course preview, phụ huynh, cấu hình duyệt, phân công môn, môn học và ba trang teacher. Thao tác tạo môn và duyệt phụ huynh đi qua UI thật. Chạy kèm lại OTP/identity/bốn portal/hai tab G02. Các phần dashboard, chi tiết nội dung/sổ điểm và báo cáo trong cùng trang chưa thuộc acceptance G03.

Kiểm chứng tái lập:

```bash
make test-g03            # PG17 + Redis + adapter fixture + Next/Chrome; không skip
make verify-g03          # Kiểm snapshot source/log và ledger đã nghiệm thu
go vet ./...
go test -race -count=1 ./...
go build ./cmd/...
docker build -t estude-go:local .
bash scripts/smoke-container.sh
```

Frontend: `node --test tests/*.test.cjs`, lint API client thay đổi, build production với Go staging flag. G03 build production trước rồi chạy Chrome trên `next start`; G02 riêng vẫn hỗ trợ Next dev. Các bước chạy tuần tự vì Next có thể cập nhật tsconfig/next-env; fixture khôi phục hai file này sau khi kết thúc.

G00/G01/G02 evidence là snapshot lịch sử, không ghi lại hash để che source drift G03. Evidence mới kiểm migration 001–003 và source NestJS giữ nguyên, hash source đích và log checks. Production provider, workload/load, backup/restore, deploy và acceptance liên module đầy đủ vẫn chờ phase sở hữu.
