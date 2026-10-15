# UPDATE 01 / P0 — Dữ liệu và bằng chứng học tập

## Phạm vi đã triển khai

- `StudyPracticeSet` giữ bộ câu luyện; `StudyPracticeAttempt` lưu từng lượt độc lập. Nộp lần đầu cố định đáp án, điểm và thời điểm; gửi lại request không sửa kết quả. Làm lại tạo lượt kế tiếp, không reset lượt cũ.
- Mỗi lượt giữ snapshot câu, phương án, đáp án đúng, điểm từng câu, độ khó và phiên bản quy tắc chấm `exact-options-v1`. Bài kiểm tra được giao chốt snapshot khi bắt đầu; bài luyện chốt khi tạo lượt.
- `LearningObjective` dùng mã xác định từ lớp, môn, mã chủ đề và phiên bản. Đổi tên không đổi mã; tên giống nhau không ghép mục tiêu. Câu chưa gắn chủ đề dùng mục tiêu riêng theo mã câu, không tự suy luận quan hệ giữa hai câu khác nhau.
- Câu luyện kế thừa `objectiveId` từ câu nguồn; mã này là hợp đồng để nối tài liệu và nhiệm vụ ở Update 03. Update 01 chưa tạo mô hình nhiệm vụ hoặc bài đánh giá lại; các nguồn hiện có là `ASSIGNED_EXAM`, `STUDY_PRACTICE`, với điều kiện hỗ trợ riêng.
- `AssessmentEvidence` giữ bằng chứng theo mục tiêu: nguồn, snapshot, đáp án, số câu có thể chấm, số đúng, tỷ lệ, điểm, thời điểm và trạng thái chấm. Một bài có tự luận được đánh dấu `PARTIAL` ở mọi bằng chứng của bài; không chọn làm mốc chấm hoàn chỉnh. Phân tích mới cũng không xếp mức tổng điểm cho bài này.
- `BaselineSelection` do giáo viên chọn và nêu lý do. Lưu phiên bản, người chọn, thời điểm và lịch sử thay đổi; lượt mới không tự thay mốc. Cập nhật dùng `expectedVersion` để chống ghi đè từ tab cũ.
- Học sinh xem từng lượt cũ trong trang phân tích sau kiểm tra. Giáo viên mở **chi tiết bài nộp → Bằng chứng và mốc ban đầu**, xem câu/đáp án làm căn cứ và xác nhận mốc.

## Điều kiện bằng chứng

Chỉ bài kiểm tra được giao, snapshot đầy đủ từ cơ chế mới, đã chấm đủ và không dùng gợi ý hệ thống mới được chọn làm mốc. Tỷ lệ đúng tính trên câu có thể chấm; điểm tính theo trọng số câu. Bỏ trống câu trắc nghiệm đã nộp là sai; lượt chưa nộp không phải điểm 0.

`NO_SYSTEM_HINTS` chỉ chứng minh không gọi gợi ý của ứng dụng. Không chứng minh học sinh không nhận giúp đỡ từ bên ngoài. `SYSTEM_HINTS_USED` được ghi ở server trước khi trả gợi ý ở chế độ EASY; HARD không cung cấp gợi ý. Dữ liệu chuyển từ hệ thống cũ là `UNKNOWN`.

Luyện lại cùng bộ câu được lưu làm bằng chứng hoạt động, chưa tự kết luận cải thiện hoặc làm bài đánh giá độc lập. So sánh trước/sau có kiểm soát độ khó và bài đánh giá lại thuộc Update 04.

## API và phân quyền

Các response nằm trong envelope API hiện có (`data`). Prefix API theo cấu hình ứng dụng.

| API                                                        | Body / quyền                                                                  |
| ---------------------------------------------------------- | ----------------------------------------------------------------------------- |
| `POST /study-practice-sets/:id/start`                      | `{ attemptId, mode: "EASY" \| "HARD" }`, `study.submit`                       |
| `POST /study-practice-sets/:id/submit`                     | `{ attemptId, answers: [{ questionId, selectedOptionIds }] }`, `study.submit` |
| `POST /study-practice-sets/:id/retry`                      | `{ attemptId }` là lượt đã nộp muốn làm lại, `study.submit`                   |
| `POST /study-practice-sets/:id/questions/:questionId/hint` | `{ attemptId }`, `study.read` theo catalog hiện có                            |
| `GET /study-practice-sets/:id/attempts/:attemptId`         | `study.read`                                                                  |
| `GET /exams/:id/students/:studentId/evidence`              | `exams.submissions`                                                           |
| `POST /exams/:id/students/:studentId/baseline`             | `{ evidenceId, reason, expectedVersion }`, `exams.submissions`                |

Kiểm tra thêm ở service: học sinh sở hữu lượt/bộ luyện và còn ghi danh; giáo viên sở hữu bài kiểm tra, còn phân công lớp/môn, học sinh còn ghi danh. Bằng chứng ở bài kiểm tra khác chỉ truy cập/chọn khi cùng lớp/môn và thuộc giáo viên. Trước nộp, API lượt luyện không trả đáp án đúng hay giải thích. Sau làm lại, request nộp lượt cũ trả 409; replay request retry cùng lượt trả lượt kế tiếp đã có.

Gợi ý đổi từ GET sang POST vì ghi nhận sử dụng. Frontend và backend cần phát hành cùng đợt; client cũ thiếu `attemptId` nhận lỗi validation. Không hỗ trợ tự suy ra lượt hiện hành vì có thể ghi nhầm khi nhiều tab cùng mở.

## Chuẩn bị cơ sở dữ liệu

Chưa áp dụng chuyển đổi vào database của dự án. Script dùng `DATABASE_URL` theo môi trường hiện có và không in dữ liệu cá nhân.

1. Xác nhận database đích và sao lưu theo quy trình dự án.
2. Sinh Prisma client: `npx prisma generate`.
3. Kiểm tra chỉ đọc: `npm run study-evidence:db:audit`.
4. Xem các index thiếu/xung đột và số bộ luyện cần chuyển đổi.
5. Áp dụng trên database đã xác nhận: `npm run study-evidence:db:prepare`.
6. Chạy audit lại và kiểm tra một bài nộp, một bộ luyện cũ trong UI.

Script chỉ bổ sung index cho 5 collection mới và backfill bằng chứng/lượt còn lưu. Không dùng `prisma db push` toàn schema: dự án có các unique partial index quản lý riêng. Index trùng tên nhưng khác cấu hình sẽ dừng để kiểm tra, không tự xóa. Chạy lại không nhân đôi lượt/bằng chứng. MongoDB phải hỗ trợ transaction (replica set, như cấu hình Prisma hiện có).

Tạo sẵn collection/index trước phát hành giúp transaction đầu tiên có namespace cần thiết. API cũng chuyển bộ luyện cũ khi mở lần đầu; script chuyển cả kết quả của học sinh đã rời lớp để giữ lịch sử. Snapshot hỏng bị từ chối toàn bộ, không bỏ vài câu rồi giảm mẫu số.

### Dữ liệu cũ

- Chỉ giữ được kết quả còn trong `StudyPracticeSet` thành lượt 1; không khôi phục các lượt đã bị ghi đè trước cập nhật.
- Snapshot cũ thiếu mục tiêu/độ khó/phiên bản được giữ với `LEGACY_INCOMPLETE`, không làm mốc tin cậy.
- Lượt kiểm tra không có snapshot hợp lệ không được tái dựng bằng ngân hàng câu hiện tại. UI báo thiếu bằng chứng.
- Bản phân tích AI đã lưu vẫn được giữ; không tự gọi AI tạo lại. Báo cáo cũ chưa có `objectiveId` không ghép vào lịch sử của mục tiêu mới chỉ vì trùng tên.
- Mốc nguồn đang thiếu chủ đề ở dữ liệu cũ có thể là mục tiêu theo câu; cần chuẩn hóa chủ đề trước khi tạo các lượt mới muốn đối chiếu theo chủ đề.
- Snapshot mới giữ khóa ảnh; ảnh còn được tham chiếu bởi lượt làm không bị xóa khi đổi/xóa ảnh ngân hàng. Ảnh cũ đã mất trước cập nhật không thể khôi phục. URL xem ảnh được tạo khi đọc, không lưu URL có hạn vào bằng chứng.

## Kiểm chứng

```bash
# Backend: quy tắc chấm, dữ liệu phân tích và hồi quy bài kiểm tra
npm test -- --runTestsByPath src/modules/assessment/domain/learning-evidence.spec.ts src/modules/assessment/application/services/learning-profile.spec.ts src/modules/assessment/application/services/study-analysis.service.spec.ts src/modules/assessment/application/services/assessment.service.spec.ts
npx tsc --noEmit
npx tsc -p tsconfig.seed.json --noEmit

# MongoDB cục bộ dùng riêng, phải là replica set; không lấy DATABASE_URL của ứng dụng
STUDY_EVIDENCE_TEST_URL='mongodb://127.0.0.1:27028/?replicaSet=estude-update01&directConnection=true' npm run test:study-evidence:integration

# Frontend
npm run test:study-evidence
npm run test:assessment-report
npx tsc --noEmit
```

Integration test chỉ nhận host cục bộ, tạo database tên ngẫu nhiên `estude_evidence_test_*` và xóa chính database đó khi xong. Kiểm tra transaction nộp/retry đồng thời, tính bất biến, snapshot cũ, chuyển legacy, gợi ý, quyền sở hữu/phân công, chọn/đổi mốc có version, loại bài chưa chấm đầy đủ và tính idempotent của index/bằng chứng. Không gọi AI.

## Kết quả kiểm chứng trong workspace (26/09/2026)

- Backend: 56 unit test đạt; 5 integration test với MongoDB cục bộ đạt.
- Frontend: 5 test cho bằng chứng/lịch sử đạt; 20 test hồi quy báo cáo đạt.
- TypeScript backend, script migration và frontend đạt; ESLint các file thay đổi đạt.
- Build Nest và build Next production đạt. Build Next dùng thư mục kiểm tra riêng, không thay output của môi trường đang phát triển.
- Chưa áp dụng migration/backfill trên database thật, chưa phát hành bản mới. Cần chạy quy trình chuẩn bị database ở trên trước khi sử dụng tính năng.
