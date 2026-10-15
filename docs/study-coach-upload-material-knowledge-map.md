# Study Coach Upload, Material Library & Knowledge Map

## 1. Executive Summary

Prompt 13 đã tích hợp trải nghiệm tài liệu Study Coach vào web và mobile bằng API backend thật, không dùng mock trong production path. Web hỗ trợ thư viện có phân trang, upload PDF theo signed URL, confirm, process, lifecycle/polling, detail, Knowledge Map và điều hướng theo tài liệu. Mobile hỗ trợ read-only material library, detail, Knowledge Map và các luồng học theo `documentId`.

Kết quả: **PASS WITH CONDITIONS**. Read flow, UI integration, regression và security allow-list đều pass. Upload S3 thật và xử lý Gemini thật chưa chạy vì chưa có môi trường external isolation/opt-in trong phiên này.

## 2. Existing Architecture Audit

- Web là Next.js App Router, route Student được bọc bởi `RoleGate`, dùng `authenticatedRequest` và access token chỉ tồn tại trong module auth; refresh token là httpOnly cookie.
- Web không dùng React Query/SWR; pattern hiện hữu là state/effect/callback cục bộ. Phần mới giữ nguyên pattern này.
- `StudentShell`, `Button`, `Select`, `ActionNotification` và Tailwind design tokens được tái sử dụng.
- Danh sách môn học tái sử dụng `academicDataService.getSubjects()`.
- Backend là NestJS modular monolith, Prisma/MongoDB, JWT guards và ownership service sẵn có. Không tạo model, controller hoặc API trùng lặp.
- Mobile là Expo SDK 57/React Native với navigator state-based, `apiRequest`, `useAsyncData`, `Screen`, `AppCard` và `ScreenState`. Tài liệu Expo SDK 57 cho DocumentPicker đã được audit; package picker chưa tồn tại nên Prompt 13 không thêm upload native giả.

## 3. API Contracts Consumed

- `GET /api/v1/study-coach/capabilities`
- `GET /api/v1/study-coach/materials?page&limit`
- `GET /api/v1/study-coach/materials/:materialId`
- `GET /api/v1/study-coach/materials/:materialId/knowledge-map`
- `POST /api/v1/study-coach/materials/upload-url`
- Signed `PUT` tới URL do backend cấp
- `POST /api/v1/study-coach/materials/:materialId/confirm`
- `POST /api/v1/study-coach/materials/:materialId/process`
- Các API flashcard, quiz, mastery và insights hiện có với filter `documentId` khi contract hỗ trợ.

Backend upload contract được giữ nguyên: PDF, MIME `application/pdf`, 1 byte đến 50 MB, subject đang active, signed PUT hết hạn sau 600 giây.

## 4. Material Library

Web home giữ cấu trúc Study Coach hiện hữu và thay nguồn material suy diễn từ quiz bằng `GET /study-coach/materials`. Card chỉ render allow-listed fields: title, MIME/type, size, upload/processing status, lifecycle, version, created date và `readyForStudy`.

UI hỗ trợ sáu lifecycle: `UPLOAD_PENDING`, `READY_TO_PROCESS`, `PROCESSING`, `READY`, `FAILED`, `UNAVAILABLE`. Pagination dùng limit 6 trên web; mobile dùng limit 20. Empty/loading/error states không tạo material local.

## 5. Upload Flow

Web thực hiện đúng chuỗi:

1. Chọn PDF và môn học.
2. Validate MIME, extension và giới hạn 50 MB giống constraint công khai của backend.
3. Xin upload authorization.
4. PUT file với `Content-Type` và progress upload thật.
5. Confirm material.
6. Refetch material list.
7. Gọi process endpoint.
8. Refetch backend state.

Upload 100% không được dùng làm AI progress. Signed URL không được log hoặc lưu cache. Khi signed URL hết hạn hoặc network lỗi, UI yêu cầu bắt đầu lại thay vì retry vô hạn.

Mobile chưa có `expo-document-picker` hoặc upload abstraction. Vì vậy mobile không giả lập upload thành công; empty state hướng Student sang web để upload thật.

## 6. Material Detail

Route web mới: `/student/study-coach/materials/[materialId]`.

Màn hình hiển thị title, MIME, size, page count, version, upload/processing state và `readyForStudy`. Hành động học chỉ render khi `readyForStudy === true`; frontend không tái tính readiness từ các status. Với `READY_TO_PROCESS`/`FAILED`, CTA process/retry chỉ gọi endpoint sẵn có.

Mobile có màn hình detail tương ứng và polling 4 giây chỉ trong trạng thái `PROCESSING` khi app active.

## 7. Knowledge Map

Route web mới: `/student/study-coach/materials/[materialId]/knowledge-map`.

Map render hierarchy topic/concept dạng accordion nhẹ, không thêm graph dependency. Topic hiển thị title, summary, số concept; concept hiển thị title, definition và importance từ backend. Relations giữ nguyên enum backend và bổ sung nhãn trình bày, không đổi semantic.

Response 200 với `topics: []` là empty state hợp lệ. Mobile có hierarchy/accordion tương ứng.

## 8. Flashcard/Quiz/Mastery/Insights Integration

- Flashcard và quiz web đọc `documentId` từ query string và gọi filter backend.
- Mastery web truyền `documentId` cùng state filter; không truyền Student ID và không tính mastery client-side.
- Insights web/mobile lấy document list từ material API, chỉ cho chọn material có `readyForStudy`, thay vì suy ra material từ quiz.
- Mobile navigator giữ selected material ID và truyền vào flashcard, quiz, mastery, insights.
- Flashcard và Quiz không còn selector 10/20/30; backend tự lấy toàn bộ nội dung phù hợp, tối đa
  30 flashcard hoặc 30 câu hỏi cho mỗi phiên.

## 9. Capability Contract

Home tải capability trước, sau đó chỉ gọi/render các feature đang enabled. `materials=false` ẩn thư viện; `processing=false` ẩn upload/process/retry nhưng vẫn cho học nội dung đã hoàn tất; `knowledgeMap=false` không gọi map endpoint; `insights=false` không gọi insights list/generation và không render CTA. Detail cũng kiểm tra capability trước read/action.

Next action từ insights chỉ được dùng khi capability đích tương ứng đang enabled.

## 10. Error States

Các status được map sang thông báo an toàn:

- 401: phiên đăng nhập hết hạn.
- 403: không có quyền; signed upload 403 hết hạn có thông báo bắt đầu lại.
- 404: không tìm thấy tài liệu, không xác nhận resource có tồn tại cho user khác.
- 409: material/map đang được chuẩn bị.
- 413: vượt giới hạn tài liệu.
- 429: thử lại sau.
- 500/503: hệ thống/Knowledge Map tạm thời không khả dụng.
- Network/timeout: kiểm tra kết nối.

Không render raw provider error, stack trace, retry internals hoặc signed URL.

## 11. Security

Backend bug cần thiết đã được sửa: `createUpload` và `confirmUpload` trước đây trả raw Prisma material, có nguy cơ lộ `s3Key`. Hai response nay dùng public allow-list và có regression tests.

Frontend không gửi `studentId`, không gọi Gemini trực tiếp, không chứa API key, answer key, `correctOptionIndexes`, mastery internals, job lease hoặc token usage. Backend ownership/RBAC vẫn là authorization source of truth; route visibility chỉ là UX.

## 12. Accessibility

- Upload có label, help/error association, `progress` và `aria-live`.
- Processing sử dụng live region; container có `aria-busy`.
- Knowledge Map accordion có button semantics, focus ring, `aria-expanded` và `aria-controls`.
- Trạng thái có text label, không chỉ dựa vào màu.
- Buttons và navigation có semantic/accessible labels trên web và mobile.

## 13. Responsive UX

Material cards stack trên mobile browser, lên grid ở tablet/desktop. Detail metadata và actions chuyển từ một cột sang grid theo breakpoint. Knowledge Map dùng accordion/tree không tạo horizontal overflow. Thiết kế giữ soft corners, whitespace, hierarchy và tokens hiện hữu.

## 14. Browser E2E

`NOT RUN`: repository không có browser automation command/tooling cho authenticated workflow trong phiên này.

Các component integration tests đã thực thi API contracts ở boundary UI. Real upload-to-ready không được mô phỏng:

- `REAL UPLOAD -> BLOCKED BY S3 isolation/opt-in`
- `REAL AI PROCESSING -> BLOCKED BY GEMINI isolation/opt-in`

Real JWT/RBAC/IDOR HTTP flow trên isolated MongoDB đã được xác nhận ở Prompt 12.x; không được khai báo lại như lần chạy mới của Prompt 13.

## 15. Tests

- Backend: 46 suites, 412 tests pass.
- Web Study Coach: 30 tests pass.
- Material tests bao phủ lifecycle, loading, empty, pagination, detail readiness, safe 404/409/503, map success/empty/errors, accordion, relations, capability gating, invalid file, upload/confirm/network failure và forbidden-field scan.
- Mobile không có test runner trong package; TypeScript validation pass.
- Backend upload response allow-list có unit regression cho create và confirm.

## 16. Commands

Đã chạy thành công:

```text
estude-backend: npm test -- --runInBand
estude-backend: npm run lint
estude-backend: npm run build
estude-frontend: npm run test:study-coach
estude-frontend: npm run lint
estude-frontend: npm run build
estude-frontend: npx tsc --noEmit
estude-mo: npm run typecheck
```

`npm run test:e2e` không chạy trong Prompt 13 vì local isolated replica set từ Prompt 12.x đã dừng và không được phép dùng Atlas target không xác định. S3/Gemini smoke vẫn yêu cầu explicit opt-in.

## 17. Files Changed

Backend Prompt 13:

- `src/modules/study-coach/application/services/study-coach-material.service.ts`
- `src/modules/study-coach/application/services/study-coach-material.service.spec.ts`
- `docs/study-coach-upload-material-knowledge-map.md`

Web Prompt 13:

- Material/capability/map/upload types và API trong `types/study-coach.ts`, `lib/study-coach-api.ts`, `lib/study-coach-view.ts`.
- Home, material library, detail, Knowledge Map, flashcard, quiz, mastery và insights components.
- Hai material routes mới dưới `app/student/study-coach/materials/[materialId]`.
- `tests/study-coach-materials.test.cjs`, cập nhật insight test fixtures và `test:study-coach` script.

Mobile Prompt 13:

- Study Coach types/API/view mappings.
- Home material library, material detail, Knowledge Map screens.
- Navigator và document-scoped flashcard/quiz/mastery/insights integration.

## 18. Remaining Blockers

- Real signed PUT/HEAD confirmation: **BLOCKED** cho đến khi có S3 bucket/credentials cô lập và các smoke flags được opt-in.
- Real Gemini document-to-ready: **BLOCKED** cho đến khi có Gemini key/quota cô lập và explicit smoke opt-in.
- Authenticated browser E2E: **NOT RUN** vì repo chưa có browser automation command.
- Native upload mobile: chưa triển khai vì app chưa có DocumentPicker/upload infrastructure; read flows là thật và không có fake success.
- Process endpoint hiện synchronous theo backend hiện tại; UI phản ánh request/processing state nhưng không thay đổi sang worker architecture trong Prompt 13.

## 19. Final Verdict

**PASS WITH CONDITIONS**

Material read flow, detail, Knowledge Map, capability gating, document-scoped navigation, security fix, tests, build, lint và typecheck đều pass. Điều kiện còn lại chỉ là external execution của S3/Gemini và browser E2E, được đánh dấu rõ `BLOCKED/NOT RUN` thay vì PASS.
