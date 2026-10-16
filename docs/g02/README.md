# G02 — Tài khoản, OTP, phiên và quyền động

**Trạng thái: ACCEPTED ngày 15/10/2026 trong phạm vi G02**, gồm G02.1–G02.4 và 35 endpoint tài khoản/auth/RBAC. [Bằng chứng](evidence/results.json): 37 integration subtest (9 nền + 12 G01 + 16 G02), 7 unit test Go, 257 test frontend, build frontend production, Docker build và smoke năm process đều pass. [Contract và quyết định](API.md), [vận hành](OPERATIONS.md), [đối chiếu gate G00](ACCEPTANCE.md).

| Work package | Kết quả triển khai | Kiểm chứng |
|---|---|---|
| G02.1 Auth | Bốn portal, reset mật khẩu bằng OTP, thiết lập lần đầu cho học sinh, profile/avatar, đổi mật khẩu và cleanup | Đúng portal/tenant, OTP hết hạn/nhập sai/resend/consume một lần, snapshot mật khẩu, giữ PENDING, first-login allowlist, phiên cũ bị thu hồi |
| G02.2 Accounts | Default passwords chỉ lưu hash, tạo ba loại tài khoản, filter/pagination, hồ sơ nullable, khóa/đổi loại, audit, XLSX template/import/export | Không trả hash/password; tệp lỗi không ghi một phần; chặn công thức; giới hạn ZIP/rows/size; filtered export; bảo vệ tài khoản quản lý quyền |
| G02.3 RBAC | Policy chuẩn hóa, group CRUD, assignment mặc định/null/rỗng, hợp quyền, revision CAS, lịch sử và notification trong cùng transaction | Concurrent revision, tự mất quyền quản trị, nhóm mặc định/đang được gán không bị xóa; recheck actor trước mutation, quyền thu hồi có hiệu lực ngay |
| G02.4 Sessions | Rotation/reuse, revoke thiết bị/logout-all, đổi trạng thái/loại/mật khẩu thu hồi phiên; Web Locks + thông báo logout giữa tab | Hai tab dùng cookie mới tuần tự; replay thực thu hồi phiên; không lưu token trong localStorage hoặc BroadcastChannel; logout không khôi phục access từ refresh cũ |

Schema mới nằm trong migration **003** của control và tenant. Không sửa migration 001/002 đã có bằng chứng G00/G01. Identity writer dùng advisory lock theo tenant, login/refresh dùng shared lock; các trường khác vẫn chạy độc lập. Mỗi mutation kiểm lại user, session và quyền trong transaction; không tin principal đã đọc trước đó. Quản trị SaaS tiếp tục là control plane độc lập.

Frontend giữ UI và API mặc định cũ. `NEXT_PUBLIC_BACKEND=go` bật bản staging dùng `/api/v1` qua proxy cùng origin. Không trộn JWT Go với NestJS và không fallback sang NestJS khi một nghiệp vụ chưa port. Các dashboard, assigned class, học vụ, báo cáo, realtime và job học tập vẫn có gate G03–G13. Trong G02, `assignedClass`/`assignedClasses` chưa có dữ liệu học vụ; G03 phải bổ sung hydration. Các trang alias/home chỉ nghiệm thu phần định tuyến và xác thực, không nghiệm thu dữ liệu dashboard.

Các thay đổi chủ đích so với source cũ: import nguyên tử toàn tệp để đáp ứng gate G00/G02; default password phải đạt cùng policy mật khẩu mạnh; đọc policy không âm thầm cấp lại quyền đã bị admin gỡ; ảnh đại diện không cache public một năm vì URL theo user có thể đổi/xóa; OTP challenge ID dùng UUID. Chi tiết và phạm vi tương thích ở [API.md](API.md).

Chỉ dùng PostgreSQL/Redis/container tạm, S3 protocol fixture và email fixture. Không nhập MongoDB, không gửi email thật, không dùng credential provider thật, không triển khai production. Provider/TLS/load/restore và bàn giao đầy đủ các trang nhiều module tiếp tục ở G13.
