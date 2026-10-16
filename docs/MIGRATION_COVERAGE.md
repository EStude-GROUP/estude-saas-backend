# Độ bao phủ kế hoạch chuyển đổi

Kế hoạch có **14 giai đoạn, 56 work package**; đã gán **339 endpoint, 92 model, 104 trang Next.js và 6 luồng nền cũ** vào giai đoạn.

Số lượng dưới đây là phạm vi được lên kế hoạch, không phải khối lượng đã chuyển xong. Phần nền có 212 route trùng path; số endpoint đã ACCEPTED về toàn bộ nghiệp vụ: 211.

| Giai đoạn | Trạng thái | Nội dung | Work packages | API cũ | Model cũ | Trang hiện có | Luồng nền cũ |
|---|---|---|---:|---:|---:|---:|---:|
| G00 | ACCEPTED | Khóa phạm vi và hợp đồng nghiệp vụ | 4 | 0 | 0 | 0 | 0 |
| G01 | ACCEPTED | Hoàn thiện nền SaaS và adapters dùng chung | 6 | 1 | 0 | 0 | 0 |
| G02 | ACCEPTED | Tài khoản, OTP, phiên và phân quyền | 4 | 35 | 5 | 27 | 1 |
| G03 | ACCEPTED | Học vụ, phân công, ghi danh và liên kết phụ huynh | 4 | 63 | 15 | 10 | 0 |
| G04 | ACCEPTED | Nội dung, tài liệu và không gian học tập | 3 | 38 | 7 | 4 | 0 |
| G05 | ACCEPTED | Nền sổ điểm và bài tập/nộp bài | 3 | 20 | 8 | 2 | 0 |
| G06 | ACCEPTED | Ngân hàng câu hỏi thủ công | 3 | 14 | 2 | 3 | 0 |
| G07 | ACCEPTED | Bài thi, lượt làm bài và chấm thi | 4 | 23 | 4 | 11 | 1 |
| G08 | ACCEPTED | Sổ điểm hoàn chỉnh, kết quả học kỳ và tiến độ | 4 | 17 | 5 | 1 | 0 |
| G09 | PLANNED | Điểm danh, lịch, thông báo và chat | 3 | 18 | 9 | 6 | 0 |
| G10 | PLANNED | AI, RAG và Study Coach | 6 | 43 | 15 | 15 | 2 |
| G11 | PLANNED | Phân tích học tập, minh chứng và can thiệp | 4 | 62 | 22 | 13 | 2 |
| G12 | IN_PROGRESS | Dashboard, portal phụ huynh và quản trị SaaS | 4 | 5 | 0 | 9 | 0 |
| G13 | PLANNED | Nghiệm thu toàn hệ thống và chuyển môi trường chạy | 4 | 0 | 0 | 3 | 0 |

SaaS admin là project riêng estude-saas-admin, có 3 page routes theo dõi trong saasAdminPages; không gộp vào số trang FE trường học.

Registry, SaaS admin, plans/quotas, storage/email adapters và vận hành mới được theo dõi thêm trong `newSaaSItems`; chúng không nằm trong 339 endpoint cũ.

CourseOffering: đủ 15 endpoint được giao G03 để không mất dấu phạm vi. Triển khai bảo toàn trạng thái tạm dừng và gate hiện có; không tự mở/cutover CourseOffering.

Xem [kế hoạch](MIGRATION_PLAN.md) và [sổ theo dõi chi tiết](MIGRATION_SCOPE.json). Các trường `verifyAgainAt` ghi giai đoạn phải chạy lại kiểm chứng liên module.

Tái tạo: chạy `node scripts/inventory-legacy.cjs` rồi `node scripts/plan-migration.cjs`. Script giữ `status`, `evidence`, `notes` theo stable key; thay đổi phân giai đoạn phải rà soát lại bằng chứng cũ.
