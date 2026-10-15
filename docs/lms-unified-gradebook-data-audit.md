# Unified Gradebook — audit dữ liệu MongoDB chỉ đọc

Ngày chạy: 29/09/2026. Phạm vi: database cấu hình trong `estude-backend/.env` tại thời điểm chạy. Không ghi connection string, ID cá nhân hay điểm từng học sinh vào báo cáo. Script: [`prisma/gradebook-db-readonly-audit.ts`](../prisma/gradebook-db-readonly-audit.ts).

## 1. Database Access Result

**AUDIT EXECUTED READ ONLY.** Script độc lập chỉ gọi `findMany` trên các collection cần kiểm tra, không có nhánh `--apply`, thao tác ghi, transaction, DDL hay cập nhật schema. Đã kiểm tra bằng TypeScript compile và quét mã tìm các lời gọi mutation; không phát hiện. Lần chạy trong sandbox không kết nối được; lần chạy đúng script này với quyền mạng được kiểm duyệt đã thành công. Không có migration hoặc dữ liệu DB nào được thay đổi.

```powershell
cd D:\Estude\estude-backend
node --env-file=.env node_modules/ts-node/dist/bin.js --project tsconfig.seed.json prisma/gradebook-db-readonly-audit.ts
```

Quyền DB tối thiểu: chỉ đọc (`find`) trên AcademicYear, Term, SchoolClass, Subject, User (chỉ ID/role), ClassStudentEnrollment, Gradebook, StudentGradeRecord, GradeRecordAudit, ClassTopic, Lesson, Assignment, AssignmentRecipient, Submission, Exam, ExamAttempt và Question. Không cần quyền ghi, tạo index hoặc quản trị. Output chỉ là aggregate JSON. Các truy vấn không nằm trong một snapshot liên collection nên số liệu có thể thay đổi nếu ứng dụng ghi đồng thời.

## 2. Gradebook Counts

Có **1 Gradebook**, **1 AcademicYear**, **2 Term**, **8 Class**, **11 Subject**. Gradebook duy nhất thuộc một năm, một học kỳ, một lớp, một môn. Không có duplicate `(classId, subjectId, termId)`, orphan class/subject/term hoặc lệch năm học với term. Có một cấu hình Gradebook nhưng chưa có bất kỳ điểm học sinh nào trong `StudentGradeRecord`.

## 3. Legacy StudentGradeRecord Analysis

`StudentGradeRecord`: **0**. Vì vậy duplicate, orphan Gradebook/Student, row có regular/midterm/final/comment, row có null, row có 0, row có audit đều là **0**. Đây là kết quả do *không có row*, không phải bằng chứng rằng dữ liệu điểm hiện hữu đã sạch. Không có record legacy nào cần quy thuộc Assignment/Exam/Manual trong snapshot này.

## 4. Legacy Marks Distribution

Không có `marks` để phân tích: thống kê độ dài `regular[]`, số slot đã dùng/null/0, min/max, âm, vượt 10 và shape bất thường đều rỗng hoặc 0. `null` và `0` được đếm riêng trong script; ở snapshot này cả hai không xuất hiện vì không có StudentGradeRecord. Gradebook hiện có tương ứng **5 slot theo policy** nếu cần giữ cả cấu trúc cột trống, nhưng không có score legacy để chuyển.

## 5. Grade Audit Coverage

`GradeRecordAudit`: **0**; không có action/actor/before/after, Gradebook audit, Assignment audit hoặc orphan audit. Không có bằng chứng audit để phục hồi provenance từng ô điểm legacy. Trong snapshot này cũng không có legacy score cần phục hồi. Script chỉ xuất action thuộc allowlist; nhãn khác được gom `OTHER_OR_LEGACY` để tránh rò nội dung tùy ý.

## 6. Assignment Data Analysis

`Assignment`: **0** ở mọi trạng thái; published/archived/recipient snapshot/returned submission/graded draft đều **0**. `AssignmentRecipient`: **0**; duplicate, orphan, excused và recipient có enrollment lịch sử đều **0**. Không thể xác thực audience snapshot hoặc bài chuyển lớp bằng dữ liệu thực ở thời điểm audit. Không có Assignment GradeItem cần backfill từ snapshot này.

## 7. Submission Data Analysis

`Submission`: **0**; không có attempt, returned, graded draft, late, score 0/null, returnedScore 0/null, orphan, maxScore snapshot hay attemptNumber duplicate. Khả năng dùng `returnedScore` làm điểm chính thức chỉ được xác nhận ở mức thiết kế mã nguồn, **chưa được kiểm chứng bằng dữ liệu thật**.

## 8. Exam Data Analysis

`Exam`: **24** gồm **17 ASSIGNED_EXAM**, **7 STUDY_COACH**. Có **17 published**, không có soft-deleted. 17 Exam có class, 24 có subject field; 15 Exam có attempt. Trong 17 Assigned Exam, **2 tham chiếu Subject ID không còn trong tập Subject hiện tại**; không có Exam nào có class thiếu. Cả 2 Exam subject bất hợp lệ đều có attempt đã nộp và có điểm số. Không có Assigned Exam chứa câu ESSAY hoặc loại câu hỏi không xác định theo dữ liệu Question hiện tại. Schema Exam **không có termId**; không có field khác lưu học kỳ đã xác nhận.

## 9. ExamAttempt Data Analysis

`ExamAttempt`: **27** gồm **26 SUBMITTED**, **1 IN_PROGRESS**; **1 score null**, **2 score = 0**. Có **3 cặp Exam–Student làm nhiều attempt**. Cả 26 submitted có numeric score và hiện được phân loại objective-only; **0** attempt essay có numeric score; **0** attempt không xác định loại câu hỏi. Không có orphan Exam/Student hay maxScore snapshot bất hợp lệ. Có **2 submitted scored attempt thuộc 2 Exam có Subject không tồn tại**; phải cách ly, không tự đưa vào Gradebook.

`score = 0` ở đây là điểm thật trên ExamAttempt, không phải missing. `SUBMITTED` hiện chưa đồng nghĩa một StudentGrade đã công bố cho học sinh.

## 10. Term Resolution Analysis

Với 17 Assigned Exam, `settings.startsAt` rơi vào đúng **một** khoảng Term thuộc AcademicYear của Class tương ứng: 17 ứng viên lịch học kỳ duy nhất, **0** trường hợp nhiều Term, **0** trường hợp không tìm thấy. Quy tắc không dùng active term hiện tại. Đây là **suy ra từ lịch**, không phải `termId` đã lưu hoặc xác nhận nghiệp vụ; không được tự ghi Term vào Exam khi chưa duyệt. Trong 17 Exam này, 2 vẫn bị cách ly vì Subject không tồn tại.

## 11. Legacy Migration Classification

| Nhóm | Số lượng | Kết luận |
| --- | ---: | --- |
| StudentGradeRecord legacy có đủ context/score | 0 | Safe: không có row để chuyển |
| StudentGradeRecord legacy cần review | 0 | Không có row |
| StudentGradeRecord không thể xác định nguồn | 0 | Không có row |
| Assigned Exam có context hợp lệ + một ứng viên Term | 15 | Ứng viên GradeItem, chưa được phép migration |
| Assigned Exam thiếu Subject hiện hữu | 2 | Quarantine/manual review |

Không gán score Exam vào ô TX/GK/CK legacy hoặc coi score giống nhau là cùng nguồn. Không có evidence về source publication state trong Exam hiện tại.

## 12. Potential Duplicate / Double-count Risk

`legacy + returned Assignment`: **0**; `legacy + scored Exam`: **0**; cả ba nguồn: **0**, vì không có legacy record và Assignment. Không có double-count đang quan sát được trong dữ liệu này. Rủi ro tương lai vẫn tồn tại nếu đưa Exam GradeItem vào công thức TX/GK/CK mà không có slot mapping rõ ràng. 3 cặp Exam–Student nhiều attempt cũng cần một policy chọn attempt trước khi tạo điểm chính thức.

## 13. Estimated GradeItem Counts

- LEGACY/MANUAL bắt buộc để preserve *điểm đang có*: **0**. Nếu giữ cả 5 cột rỗng của Gradebook đang cấu hình như item thì **5 định nghĩa slot**, không phải 5 điểm đã có.
- ASSIGNMENT từ nguồn published hiện có: **0**; quarantine **0**.
- EXAM: **15 ứng viên** có class/subject hợp lệ và một Term suy ra từ lịch; **2 quarantine** vì Subject không còn tồn tại. Không tạo GradeItem trong audit này.

## 14. Estimated StudentGrade Counts

- LEGACY có score: **0**. ASSIGNMENT recipient/returned: **0**.
- EXAM objective có **11 cặp Exam–Student ứng viên** trên các Exam không bị cách ly; đây là distinct pair, không phải 11 Grade chính thức. Phải xác nhận term, chọn attempt khi nhiều lần làm, xác lập publish-result state và audience trước khi tạo StudentGrade.
- **2 scored attempts** trên 2 Exam subject bất hợp lệ bị cách ly; không gán sang một Subject khác bằng suy đoán. Không có essay score trong snapshot.

## 15. Historical Data Risks

Exam không snapshot recipient, vì thế học sinh không làm bài và audience lịch sử không thể tái tạo chắc chắn sau khi chuyển lớp. `Exam.classId/subjectId` có 2 trường hợp subject dangling dù attempt còn tồn tại. 3 cặp multiple attempts cần policy cố định. Teacher replacement/transfer/archive không thể kiểm thử thực tế cho Assignment vì không có dữ liệu Assignment. Kết quả aggregate đọc liên collection không phải ảnh chụp transactionally consistent.

## 16. Migration Readiness

**READY WITH QUARANTINE** ở mức *kiểm kê dữ liệu*: không có legacy StudentGradeRecord cần chuyển, và phần lớn Assigned Exam có class/subject hiện hữu cùng ứng viên Term duy nhất. Tuy nhiên **đây không phải phê duyệt triển khai migration**: 2 Exam có Subject không tồn tại phải cách ly, Term chỉ suy từ lịch, Exam chưa có result-publication lifecycle và không có audience snapshot. Không có phép so sánh projected outcome cũ/mới nào chạy được vì 0 StudentGradeRecord; `projectionCompared = 0`, không được diễn giải là đã chứng minh report parity.

## 17. Blocking Issues

1. Hai Assigned Exam đang published có Subject không tồn tại, mỗi Exam có ít nhất một submitted scored attempt (tổng 2 attempt). Cần xác định Subject đúng hoặc quyết định cách ly lâu dài; không tự gán.
2. Không có persisted `termId` cho Exam; 17 ứng viên theo `startsAt` cần được rà soát trước bất kỳ write nào.
3. Không có publish-result state và recipient snapshot cho Exam; score submitted chưa thể mặc nhiên trở thành Grade công bố.
4. Không có dữ liệu legacy/Assignment để xác thực đường backfill, overlap và report parity bằng ví dụ thật.

## 18. Final Recommendation

Dừng ở audit theo đúng phạm vi task. Giữ nguyên toàn bộ database/schema. Trước task migration sau này, xác minh 2 Subject dangling bằng quy trình nghiệp vụ, duyệt mapping Term của Exam, quyết định trạng thái công bố/kỳ thi nhiều attempt và snapshot audience; chạy lại script chỉ đọc sát thời điểm migration. Không tự tạo GradeItem/StudentGrade từ 26 ExamAttempt chỉ vì có numeric score.
