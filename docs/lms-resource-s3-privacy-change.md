# LMS Estude — Resource S3 privacy change

Ngày 03/10/2026. Phạm vi: chỉ `teacher-materials/*` và `class-materials/*` trong bucket `estude-resource-final` (`ap-southeast-1`). **Policy đã apply và S3 storage smoke đạt; application HTTP/browser vẫn chưa kiểm thử đầy đủ.** Không ghi DB, không migrate CourseOffering, không xóa object hiện hữu. Các script audit/backup/plan/apply/smoke nằm trong `prisma/resource-s3-*` và `prisma/course-resource-storage-readonly-audit.ts`.

## 1. Before State

Bucket policy có hai statement: `PublicReadGetObject` cho phép `Principal:*` đọc `bucket/*`, và `DenyExternalAssignmentObjectReads20260929` chặn GET từ ngoài account trên hai prefix Assignment. PAB bốn cờ đều false. Ownership là `BucketOwnerEnforced`; bucket ACL và 7 object ACL Resource không có public grant có hiệu lực. Direct anonymous GET byte-range thành công (206) trên cả 7 object Resource còn tồn tại: 6 trong `teacher-materials/`, 1 trong `class-materials/`. DB tham chiếu 13 key; 6 key còn lại không tồn tại theo signed HEAD, và anonymous 403 của chúng **không phải bằng chứng file private**. Không in key hoặc dữ liệu file vào báo cáo.

Hai mẫu ngoài scope `avatars/`, `study-coach/` đều trả anonymous 206 trước đổi. App hiện tạo direct S3 presigned URL; không có đường CloudFront hay Access Point trong mã Resource. Audit này chưa kiểm kê mọi cấu hình CloudFront/Access Point độc lập ngoài ứng dụng; nếu có public proxy bên ngoài, cần kiểm tra riêng.

## 2. Source of Public Access

Nguồn xác định là wildcard public Allow `s3:GetObject` trên `arn:aws:s3:::estude-resource-final/*` không có Deny Resource tương ứng. PAB không chặn policy public; ACL không phải nguồn vì `BucketOwnerEnforced`. Các object thiếu cần xử lý dữ liệu trong task khác, không tạo/xóa hoặc remap tại đây. Theo [AWS về `aws:PrincipalAccount`](https://docs.aws.amazon.com/IAM/latest/UserGuide/reference_policies_condition-keys.html), anonymous request có giá trị `anonymous`; [presigned URL dùng quyền của principal ký](https://docs.aws.amazon.com/AmazonS3/latest/userguide/using-presigned-url.html). Tuy nhiên rule `StringEquals anonymous` thử đầu tiên không chặn GET ẩn danh trong bucket thực tế dù policy đã lưu; đã rollback và không dùng kết quả lý thuyết để gọi PASS.

## 3. Backup

Backup nguyên trạng dùng cho policy cuối: [resource-s3-policy-2026-10-03T02-50-21-738Z.json](../../backups/resource-s3-policy-2026-10-03T02-50-21-738Z.json), tạo 2026-10-03T02:50:21Z bằng `prisma/resource-s3-policy-change.ts plan`; bucket `estude-resource-final`, region `ap-southeast-1`, caller `arn:aws:iam::955857822424:user/estude-iuh`. File gồm raw policy, PAB, bucket ACL, ownership controls và ACL metadata của 7 object Resource; không chứa access key/secret. SHA-256 raw policy trước: `1052c70c5ca2e52a949690f3a95e01f192169566a00f073d434644061ce06e6c`. Backup được tạo với exclusive-create; script apply từ chối nếu live policy/control khác snapshot. [Backup lần thử đầu](../../backups/resource-s3-policy-2026-10-03T02-39-17-355Z.json) cũng được giữ; lần thử đó đã rollback về đúng SHA gốc trước khi lập kế hoạch mới.

## 4. Proposed Policy Diff

Giữ nguyên `PublicReadGetObject` và `DenyExternalAssignmentObjectReads20260929`; không remove/modify statement nào. Thêm đúng một statement:

```json
{
  "Sid": "DenyExternalResourceObjectReads20261003",
  "Effect": "Deny",
  "Principal": "*",
  "Action": "s3:GetObject",
  "Resource": [
    "arn:aws:s3:::estude-resource-final/teacher-materials/*",
    "arn:aws:s3:::estude-resource-final/class-materials/*"
  ],
  "Condition": { "StringNotEquals": { "aws:PrincipalAccount": "955857822424" } }
}
```

Đây là Deny có điều kiện cho GET **ngoài account chủ bucket**, không phải blanket Deny; signed URL của backend principal cùng account vẫn được phép. Khác với mục tiêu chỉ anonymous, rule này cũng chặn signed GET của principal thuộc account khác trên hai prefix Resource — phải rà soát nếu có tích hợp cross-account ngoài mã ứng dụng. Statement chỉ có `GetObject`, không ảnh hưởng `PutObject`; không thay PAB/ACL. Cùng mẫu điều kiện đã hoạt động trên hai prefix Assignment. Script parse JSON, xác nhận wildcard source và exact one-statement diff. SHA-256 policy sau: `b6db6517687b09131e7ef47c6ace05fd97e68edd741a3ac6069ca89447a5759e`.

## 5. Applied Change

Lần đầu đã apply rule `StringEquals aws:PrincipalAccount=anonymous` (SHA `a0ef3c...`), nhưng nhiều lần anonymous GET trong gần 5 phút vẫn 206. Rule này **FAIL** và đã rollback về SHA gốc `1052c7...`; không smoke file trong trạng thái đó. Sau backup thứ hai, apply rule `StringNotEquals aws:PrincipalAccount=955857822424` bằng:

```powershell
node --env-file=.env node_modules/ts-node/dist/bin.js --project tsconfig.seed.json prisma/resource-s3-policy-change.ts apply D:\Estude\backups\resource-s3-policy-2026-10-03T02-50-21-738Z.json
```

Read-back policy khớp SHA `b6db6517687b09131e7ef47c6ace05fd97e68edd741a3ac6069ca89447a5759e`; hai statement trước giữ nguyên, một statement Resource được thêm. PAB/ACL/ownership không đổi. Không gọi `db push`, không sửa hoặc xóa Resource object đang có.

## 6. Anonymous Access After

**PASS direct S3:** 7/7 existing Resource objects anonymous GET byte-range trả **403**, public 0, unknown 0; 6 key DB thiếu object vẫn là vấn đề dữ liệu riêng. `avatars/` và `study-coach/` cùng object mẫu hash trước/sau vẫn anonymous **206**; signed GET trên cả hai Resource prefix vẫn **206**. Test có cả query cache-busting; direct host là `estude-resource-final.s3.ap-southeast-1.amazonaws.com`. Final read-only audit sau smoke vẫn 7 present, 6 missing, 0 public. Bucket-level `PolicyStatus.IsPublic=true` là expected vì wildcard Allow còn phục vụ các prefix khác, **không** đồng nghĩa Resource prefixes còn public.

## 7. Signed GET Test

**PASS ở mức service/direct S3:** signed GET byte-range 206 trên object có sẵn của cả hai prefix. ContentService với DB hiện tại, không inject ProgressService để giữ read-only: một Teacher đúng phân công và một Student thuộc audience nhận URL có ký đọc 206; Teacher khác và Student ngoài audience bị `NotFoundException`. Hai Teacher candidate khác không qua được context legacy, nên không suy rộng cho mọi row. Signed URL hết hạn 1 giây trả 403 sau 3 giây. Chưa có HTTP/session E2E với tài khoản đăng nhập thật; Student VIEWED không được ghi vì task cấm ghi DB.

## 8. Signed PUT Test

**PASS storage signed PUT** cho 7 file: HTTP PUT bằng URL có ký trả 200, HEAD size/MIME đúng, backend storage GET + file-policy byte verification và signed GET hash đều đạt. `ContentService.uploadLibrary`/`confirmUpload` thực sẽ tạo/update LearningMaterial, nên **không chạy trên DB chung**; `LessonResource.description` cũng chưa apply DB. Vì thế application confirm/READY và unauthorized HTTP upload intent vẫn NOT TESTED; unit service đã kiểm tra guard và validation.

## 9. Real File Smoke

**7 real binary fixtures** qua `prisma/resource-s3-real-file-smoke.ts storage-smoke`: PDF, MP4, MP3 lấy từ bộ mẫu CC0 của MDN; DOCX là OOXML package có `word/document.xml`, PPTX có presentation và một slide, XLSX do ExcelJS tạo; PNG dùng asset logo trong repo. ZIP Office được CRC-check và có `[Content_Types].xml`; tất cả qua file-policy byte verification. Dung lượng 1.5 KiB–1.13 MiB, dưới 50 MiB. Mỗi file: signed PUT 200, HEAD match, backend GET/verify pass, signed GET 200 và SHA-256 bytes bằng fixture, anonymous GET 403. Không gọi header giả là file thật. Đây là **storage smoke**, không chứng minh DOCX/PPTX mở được trong Office hay MP4/MP3 phát được trên trình duyệt/thiết bị thật. Không kiểm codec bằng browser.

Negative policy trên fixture thật (không upload malware) từ `check-fixtures`: **5/5 reject** gồm `.exe`, `application/octet-stream`, extension/MIME mismatch, quá 50 MiB và PDF khai báo đúng MIME nhưng bytes là PNG. Anonymous GET 403 và unauthorized Teacher/Student access bị từ chối như các mục trên. Không gọi đây là HTTP upload-intent negative E2E.

## 10. Cleanup

**PASS:** mỗi file dùng key trong `teacher-materials/resource-smoke/<random-UUID>/`; privacy probe cũng tự xóa key của nó. `finally` chỉ xóa 7 key thuộc prefix UUID của lượt test. Signed HEAD sau cleanup: **7/7 NotFound**. Object count Resource hiện hữu vẫn 6 `teacher-materials/` + 1 `class-materials/`; không xóa user object hoặc Material DB. Không có fixture DB.

## 11. CourseOffering Safety Verification

Verifier chỉ đọc trước/sau: CourseOffering/CourseTeacherAssignment/CourseEnrollment **0/0/0**, Topic/Lesson/Resource/Material **7/2/3/23**, Progress **0**. Audit Course chỉ đọc sau smoke: 6 TeacherAssignment thiếu Subject, 7 Topic không có Term chính danh (3 thiếu Subject), 3 Assigned Exam thiếu Term (2 thiếu Subject), đúng baseline. Hai Course flags đều false. Không sửa Subject/Topic/Exam legacy, không chạy Course index/backfill. `LessonResource.description` vẫn chỉ ở schema/code, DB chưa apply.

## 12. Remaining Risks

- Rule hiện chặn cả signed GET từ principal **ngoài AWS account**, không chỉ anonymous; không thấy tích hợp cross-account trong mã nhưng chưa audit toàn bộ client bên ngoài. CloudFront/Access Point độc lập ngoài code chưa được kiểm kê toàn account.
- DB chung chưa apply `LessonResource.description`; không dùng smoke này làm lý do `db push`.
- Sáu LearningMaterial key tham chiếu object thiếu; không tự tạo/xóa/remap. `ContentService.accessFile` đã thêm signed HEAD và fail-closed cho key thiếu, tránh cấp URL mới hoặc ghi VIEWED sai; cần xử lý dữ liệu riêng.
- HTTP/session E2E, application confirm/READY và browser/device playback chưa test. Storage success không chứng minh các bước đó. DOCX/PPTX fixture chưa được mở bằng Office thật.

## 13. Rollback Procedure

Nếu cần rollback, chỉ khi policy live còn đúng SHA-256 của bản apply và PAB/ACL/ownership chưa thay đổi, chạy từ `D:\Estude\estude-backend`:

```powershell
node --env-file=.env node_modules/ts-node/dist/bin.js --project tsconfig.seed.json prisma/resource-s3-policy-change.ts rollback D:\Estude\backups\resource-s3-policy-2026-10-03T02-50-21-738Z.json
```

Script so sánh hash và exact one-statement diff trước khi ghi raw policy cũ, rồi GET lại để verify. Rollback **sẽ mở lại đọc ẩn danh** của Resource, nên chỉ dùng khi có sự cố thật và ghi nhận cửa sổ rủi ro.

## 14. Final Conclusion

**PASS cho blocker direct-S3 privacy và storage smoke; PARTIAL cho Resource end-to-end.** Bảy object Resource tồn tại không còn anonymous-public, signed PUT/GET và hash của bảy fixture thật đạt, cleanup đạt, hai prefix ngoài scope giữ behavior đo được. Không gọi Resource production-ready/FULL vì DB field chưa apply, HTTP confirm/unauthorized upload và browser/mobile playback chưa kiểm. Nếu có CloudFront/Access Point bên ngoài app, cần audit riêng trước khi tuyên bố không còn đường public nào.

| Type | Upload | Confirm | Signed GET | Anonymous GET | Web playback/view | Result |
| --- | --- | --- | --- | --- | --- | --- |
| PDF | S3 PASS | HEAD/bytes PASS; app pending | 200 + hash PASS | 403 | Chưa browser thật | PARTIAL |
| DOCX | S3 PASS | HEAD/bytes PASS; app pending | 200 + hash PASS | 403 | Chưa mở Office thật | PARTIAL |
| PPTX | S3 PASS | HEAD/bytes PASS; app pending | 200 + hash PASS | 403 | Chưa mở Office thật | PARTIAL |
| XLSX | S3 PASS | HEAD/bytes PASS; app pending | 200 + hash PASS | 403 | Chưa mở Office thật | PARTIAL |
| Image (PNG) | S3 PASS | HEAD/bytes PASS; app pending | 200 + hash PASS | 403 | Web component test, chưa browser thật | PARTIAL |
| MP4 | S3 PASS | HEAD/bytes PASS; app pending | 200 + hash PASS | 403 | Chưa playback browser/device | PARTIAL |
| MP3 | S3 PASS | HEAD/bytes PASS; app pending | 200 + hash PASS | 403 | Chưa playback browser/device | PARTIAL |
