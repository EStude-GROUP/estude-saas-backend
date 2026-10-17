# Vận hành và facade G03

Owner CLI nâng schema tenant đang có bằng migration 004, sau control migration. Tenant mới được CLI hoặc provisioner tạo schema và áp dụng cùng bộ migration trong một transaction. Runtime kiểm exact checksum/version; đưa binary cũ vào maintenance trước khi nâng, không chạy lẫn binary G02/G03 trên schema đang nâng. Không sửa migration 001–003. Nghiệm thu tự động dùng PostgreSQL/Redis tạm, Chrome profile mới và adapter fixture; chưa chạy trên database hay provider production. Riêng môi trường Compose development đã được khởi tạo `platform` và tenant `demo-school` khi xử lý lỗi thiếu migration; đây không phải dữ liệu dùng trong acceptance test.

```bash
go run ./cmd/estude migrate-control
go run ./cmd/estude migrate-tenants
bash scripts/test-g03.sh
node scripts/g03/verify-evidence.cjs
```

Runtime không có DDL, không được UPDATE/DELETE audit hoặc DELETE bảng interval/parent links. Partial unique index bảo đảm một enrollment hiện hành/học sinh/năm, một homeroom/lớp, một giáo viên/lớp/môn. FK composite giữ class/enrollment/Course cùng năm. Trigger chỉ cho kết thúc interval đang mở, giữ khóa/thời điểm bắt đầu và cấm sửa interval đã đóng. Lệnh ứng dụng không nhận ngày ghi danh/phân công từ client; thời điểm được tạo sau khi giữ gate, chuẩn hóa microsecond.

Khóa theo thứ tự **tenant lifecycle → shared identity → academic**. Academic mutation dùng exclusive advisory gate theo tenant đến commit; đọc scope và source write tương lai dùng shared gate. Đây là lựa chọn nhất quán ban đầu, chưa tối ưu throughput theo lớp. Close term, đổi giáo viên và parent revoke chờ các giao dịch scope đang chạy; giao dịch bắt đầu sau revoke không thể dùng link cũ. Các tenant có gate riêng.

G04–G09 gọi facade với **cùng tenant transaction** do outer application sở hữu; không mở transaction mới hoặc commit trong facade:

- `identity.AuthorizeTx(tx, principal, permissions...)` kiểm session, role và grant hiện hành, giữ identity read lock.
- `academic.RequireCurrentTeacherTx` / `RequireCurrentStudentTx` cho nội dung mới; kiểm account ACTIVE đúng vai trò, class/subject hoạt động và interval hiện hành.
- `RequireWritableTx(tx, AcademicScope{ClassID,SubjectID,TermID}, serverTime)` kiểm năm/kỳ ACTIVE, cùng năm, cửa sổ `[start,end)` và giữ shared academic gate đến commit.
- `ScopeAtTx`, `RequireTeacherTx`, `RequireStudentTx`, `SnapshotRecipientsTx` cung cấp interval tại thời điểm nguồn/snapshot. Đây là chứng cứ lịch sử, **không thay current guard để cấp nội dung mới**. Không cho client chọn tùy ý `at` trong API truy cập nội dung.
- `RequireParentTx(tx,parentID,studentID)` kiểm link ACTIVE và account ACTIVE; G09 phải gọi lại khi authorize push, G12 khi đọc báo cáo.
- Owner mới đăng ký `ClosureValidators` synchronous trong `academic.Service` trước khi bật source writes. G03 kiểm Course OPEN; G08/G09 bổ sung settlement của bài tập/bài thi/điểm/điểm danh. Không đọc/ghi trực tiếp repository của owner khác.

Identity cấp `DirectoryTx` dạng projection, loại password hash; academic không mutate user/session/policy. `ClassProjection` được inject vào identity và dùng trong login/refresh/me/list/detail/update. Teacher `assignedClasses` theo phân công môn và student `assignedClass` từ enrollment gần nhất như source; danh sách scope đầy đủ vẫn lấy qua facade học vụ.

Mọi thay đổi học vụ ghi `academic_audits` và outbox cùng transaction. Ghi danh phát `academic.enrollment-changed.v1` kèm interval ID, class/year/student và revision 1 (join) hoặc 2 (withdraw). Phụ huynh phát `academic.parent-link-changed.v1` kèm link/parent/student ID, status và revision. Tên event giữ contract G00; danh mục/phân công dùng `academic.changed.v1`. Worker đăng ký consumer `academic.projection.v1`, kiểm payload, inbox bảo đảm một lần cho mỗi event và tăng durable invalidation version. Event không chứa ghi chú/liên hệ/OTP. Đây là invalidation foundation; G09/G12 bổ sung consumer nghiệp vụ trước khi phát push/report, không giả lập các side effect đó ở G03. Quyền luôn đọc source trong giao dịch, không đọc projection eventual để quyết định quyền.

Giữ frontend opt-in G02 qua same-origin proxy: `NEXT_PUBLIC_BACKEND=go`, `NEXT_PUBLIC_API_URL=/api/v1`, Host đã đăng ký. Không fallback dữ liệu sang NestJS. Các phần nhiều module như mở nội dung/sổ điểm từ trang lớp, báo cáo học sinh và dashboard sẽ nghiệm thu tiếp tại G04–G12. Load/restore/TLS/deploy thuộc G13.

## Lệnh kiểm tra G03

`make test-g03` build FE trường rồi chạy các ca học vụ/identity trên Go + PostgreSQL/Redis fixture và Chrome thật. `make verify-g03` kiểm hash source/log và trạng thái ledger sau khi đã ghi nghiệm thu. SaaS admin chạy ở project riêng và không cần khởi động để kiểm G03. Các kiểm tra build/format/vet/test thông thường dùng `make build` và `make check`.
