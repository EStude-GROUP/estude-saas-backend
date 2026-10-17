# Vận hành và ranh giới G04

## Chạy và nâng cấp

```bash
cd estude-backend-go
make check
make test-g04
make verify-g04
make build
```

`make test-g04` build FE Go production, dùng Chrome và fixture PostgreSQL/Redis/S3 cô lập, tự dọn container/volume. `ESTUDE_G04_API_ONLY=1 make test-g04` chạy integration không browser. `ESTUDE_TEST_RUN=TestG04Content ESTUDE_G04_API_ONLY=1 make test-g04` dùng để chẩn đoán riêng, không thay cho nghiệm thu đầy đủ. `ESTUDE_G04_SKIP_BUILD=1` chỉ dùng khi FE Go vừa build thành công.

Database đã chạy G03 phải nâng bằng binary mới. Không sửa migration đã phát hành, không AutoMigrate:

```bash
# MIGRATION_DATABASE_URL đã export theo .env.example, dùng owner của môi trường đích.
make migrate
make up control-up
```

Migration tenant 005 và grant được áp dụng theo lifecycle lock. Binary/schema khác phiên bản fail closed, vì vậy cần phối hợp nâng API, worker, dispatcher, scheduler, control và provisioner. Không dùng `down --volumes`. CLI owner không được dùng làm runtime DATABASE_URL. Fresh tenant từ SaaS provisioner nhận đủ 005.

FE trường giữ `npm run dev:saas`, API same-origin `/api/v1`, cổng 8091; không chạy thêm Nginx cùng cổng. SaaS admin vẫn là source riêng. G04 không thay tài khoản, mật khẩu hoặc dữ liệu MongoDB.

## S3-compatible riêng tư

Cấu hình `STORAGE_ENDPOINT`, `STORAGE_PUBLIC_ENDPOINT`, `STORAGE_BUCKET`, `STORAGE_REGION`, `STORAGE_ACCESS_KEY`, `STORAGE_SECRET_KEY` trong môi trường API/worker. Bucket phải private/block public access; signer dùng đúng host browser. Cả endpoint nội bộ và endpoint public phải truy cập được từ backend để kiểm đọc ẩn danh. Với Docker, `localhost` của container không phải máy host; đặt endpoint/DNS phù hợp với mạng đang chạy. G01 có hướng dẫn adapter chung.

CORS bucket cho phép origin tenant thực tế, PUT/GET/HEAD và Content-Type; production không dùng wildcard Origin nếu không cần. Browser PUT trực tiếp S3, sau đó gọi Go confirm. Không có storage thì upload/file access trả 503; LINK, topic và lesson vẫn hoạt động. G04 không tự tạo bucket/credential thật hoặc đổi policy provider.

Confirm tối đa 4 luồng/process, buffer tối đa 50 MiB/file. MIME/extension/chữ ký được kiểm; checksum client nếu có phải trùng. Quota reserve cùng transaction object/material/placement; capture ở settlement sealed. Ghi lại staging không thay file READY. Kiểm có file và từ chối đọc ẩn danh trước confirm/cấp URL; nếu không xác minh được thì fail closed. Đây là kiểm tra thời điểm yêu cầu; G13 vẫn cần block-public-policy, TLS và kiểm edge đầy đủ.

File CONTENT bị chặn ở generic storage confirm/download. Chỉ content facade, sau scope checks trong transaction, được cấp URL 60 giây. Cleanup G01 xử lý pending/lease/orphan hết hạn và staging dư, không xóa READY có history. Xóa material không trả quota của bytes vẫn giữ; cần policy retention được kiểm ở G13 trước khi thu hồi bytes lịch sử.

## Module ports và background jobs

`academic.ContentContextTx/ContentCoursesTx/ContentCalendarTx/ContentEnrollmentTx/ContentSubjectTx` chỉ cung cấp projection và current scope trong transaction, không cấp quyền bằng timestamp tùy ý. Content không truy vấn repository identity/academic trực tiếp. Mọi command theo tenant → current identity/session/permission → academic shared gate → content shared/exclusive gate. Academic đổi phân công/rút lớp dùng exclusive gate, chờ writer hiện tại commit.

`content.AuthorizeTeacherLessonTx` và `AuthorizeStudentLessonTx` là điểm gắn G05/G07. Chủ activity phải đăng ký `Service.ActivityGuards` đồng bộ trước khi enable ghi, kiểm `ARCHIVE`, `DELETE`, `SHOW` và dùng cùng content gate. Không gọi owner ngược theo thứ tự gây khóa vòng. G05/G07 tự áp term writable gate khi source có term; G04 content theo lớp/môn không tạo một term ID ngầm.

Mỗi mutation có append-only audit + `content.changed.v1` → `content.projection.v1`, cùng transaction nguồn. Inbox bảo vệ hiệu ứng invalidation; failure rollback inbox/effect, retry trùng không tăng phiên bản hai lần. Đây là event invalidation bổ sung nội bộ; event `content.activity-published.v1` và các consumer engagement/progress trong thiết kế G00 được nối theo chính sách snapshot của G05/G07/G08, chưa được giả lập bằng notification/grade/completion.

`content_resource_accesses` tổng hợp lần mở; `content_resource_access_history` giữ snapshot resource revision và lesson requirement revision bất biến. Chỉ ghi sau khi access được cấp thành công. Không coi lần mở là hoàn thành học tập. G08 phải dùng revision, không tái dùng kết quả hoàn thành cũ một cách mặc định. Rút học sinh/ẩn bài giữ các observation; quyền đọc submission history sẽ do G05/G07 xác minh riêng.

Hồ sơ G00–G03 là snapshot lịch sử, không ghi lại để che source drift do G04. `verify-g04` xác minh source hiện tại, checks và migration cũ; verifier các phase cũ có thể báo source khác snapshot sau khi phase mới thay đổi code, đúng mục đích kiểm snapshot.
