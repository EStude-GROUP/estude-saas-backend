# Nâng cấp AI ngân hàng câu hỏi và học tập cá nhân hóa

## Giáo viên: tạo câu hỏi có căn cứ

Giữ quy trình tài liệu PDF → tạo bản nháp → giáo viên chỉnh sửa/duyệt → ngân hàng câu hỏi. Trường tùy chọn `learningObjective` (tối đa 500 ký tự) dùng cả khi truy xuất tài liệu và khi tạo câu hỏi, ví dụ “Áp dụng chuẩn hóa 3NF vào bảng dữ liệu bán hàng”.

Mỗi đợt tối đa 20 câu trải qua:

1. Kiểm tra cấu trúc, số lượng, mức độ khó, lựa chọn khác nhau và thứ tự A=Đúng/B=Sai.
2. Kiểm tra đúng tên tài liệu, trang và đoạn trích có thật trong văn bản đã truy xuất. Không tự thay nguồn sai bằng nguồn khác.
3. Chống trùng văn bản chuẩn hóa và gần trùng (Jaccard từ ≥ 0,9, tối thiểu 8 từ) trong đợt, giữa các đợt, với tối đa 100 bản nháp chưa bị từ chối và 100 câu ngân hàng gần nhất cùng giáo viên/tài liệu. Đây không phải tìm trùng ngữ nghĩa trên toàn bộ ngân hàng.
4. Một lượt gọi AI riêng kiểm tra đáp án, phương án nhiễu, tính rõ nghĩa và sự hỗ trợ của tài liệu. Cả lượt sinh và lượt kiểm tra dùng `LLM_MODEL` hiện có; chưa phải kiểm chứng bằng hai mô hình khác nhau.
5. Tạo lại tối đa hai lượt tổng cộng nếu không đạt. Chỉ bắt đầu lưu khi mọi đợt đã đạt. Lỗi lưu cơ sở dữ liệu vẫn có thể gây lưu một phần như luồng hiện tại.

`source` bổ sung `excerpt`, `learningObjective`, `verification`. Giao diện cho xem đoạn trích và đánh dấu `TEACHER_EDITED` khi bản nháp được chỉnh sửa. Kiểm tra AI không thay thế việc duyệt chuyên môn của giáo viên. JSON đúng cấu trúc không bảo đảm đúng nội dung; xem [tài liệu Gemini](https://ai.google.dev/gemini-api/docs/structured-output).

## Học sinh: đề xuất từ dữ liệu thực tế

Phân tích mới lưu `report.version = 2`, hồ sơ từng chủ đề và số bài lịch sử đã dùng. Đọc tối đa 20 báo cáo trước thời điểm nộp bài, chỉ của chính học sinh, cùng môn/lớp; loại bài hiện tại và không tính lặp nhiều lượt của cùng bài kiểm tra. Chỉ có lịch sử các bài đã được phân tích, không phải mọi bài làm trong hệ thống.

Ước lượng mức nắm vững dùng kết quả hiện tại với trọng số 2, lịch sử giảm dần 0,85 mỗi báo cáo và làm trơn cộng 1 đúng/2 tổng. Hiển thị số câu quan sát; dưới 5 câu được xem là ít dữ liệu, không kết luận thành thạo từ một câu đúng. Xu hướng chỉ so sánh khi hiện tại và lịch sử đều có ít nhất 3 câu. Đây là quy tắc đề xuất học tập, chưa phải mô hình đo năng lực đã hiệu chuẩn.

Lộ trình ưu tiên phần còn yếu, sai lặp lại và giảm sút. AI nhận mức luyện đề xuất và thống kê để tạo 3 câu mới/chủ đề, có giải thích. Kết quả được kiểm tra đầy đủ chủ đề, lựa chọn, chống chép lại câu sai và kiểm tra đáp án bằng lượt AI riêng. Truy xuất tài liệu thất bại được ghi `SOURCE_UNAVAILABLE`, không tự gọi đó là kiến thức ngoài tài liệu.

Gợi ý luyện tập hướng dẫn tự trả lời và loại trừ, không trả nhãn đáp án. Sau nộp bài, mỗi chủ đề có phản hồi và ngày ôn lại: dưới 50% → 1 ngày; dưới 80% → 3 ngày; còn lại → 7 ngày. Lịch này hiển thị trong kết quả, chưa gửi thông báo tự động. Làm lại vẫn là bộ câu hỏi cũ và đặt lại kết quả hiện tại; chưa lưu lịch sử từng lượt ôn.

AI không khả dụng hoặc không đạt kiểm tra: vẫn lưu thống kê/lộ trình dự phòng; học sinh có thể bấm “Thử lại AI”. Báo cáo cũ vẫn đọc được và không tự tạo lại để tránh phát sinh chi phí. Đánh giá đầy đủ các trường mới bằng một bài phân tích mới.

## Vận hành và kiểm thử

Không thay đổi schema Prisma, không cần migration; trường mới nằm trong JSON đang có. Cập nhật backend và frontend cùng đợt vì có nhãn nguồn mới `SOURCE_UNAVAILABLE`. Web dùng hợp đồng gợi ý mới chỉ gồm `questionId` và `message`; nếu triển khai ứng dụng khác, kiểm tra nơi đọc `optionLabel`.

Giữ các biến `GEMINI_API_KEY`, `LLM_MODEL`, `EMBEDDING_MODEL`, `EMBEDDING_DIMENSIONS`. Không đổi model hay đọc khóa thật để chạy kiểm thử. Lượt kiểm tra bổ sung làm tăng độ trễ/chi phí: sinh câu hỏi tối đa 4 lượt gọi nội dung mỗi nhóm 20 câu (2 lần sinh + 2 lần kiểm tra). Phân tích học tập có thêm lượt kiểm tra cho từng vùng kiến thức; chọn số lượng nhỏ trước khi triển khai rộng.

Điểm dự phòng truy xuất vector được đưa về `(1 + cosine) / 2`, cùng thang với [Atlas cosine Vector Search](https://www.mongodb.com/docs/vector-search/query/aggregation-stages/vector-search-stage/). Vector index phải dùng cosine; ngưỡng `STUDY_MATERIAL_MATCH_THRESHOLD` mặc định 0,66 cần được đánh giá lại bằng tài liệu thật, không xem đó là xác suất câu trả lời đúng.

Kiểm thử tự động dùng Gemini/Prisma giả lập: từ chối nguồn bịa, đáp án bị lượt kiểm tra bác bỏ, sai mức độ, câu/lựa chọn trùng; lịch sử ít dữ liệu và lỗi lặp lại; lịch ôn; gợi ý không lộ đáp án/quyền truy cập; không lưu khi một đợt sinh thất bại.

Trước khi phát hành, dùng PDF đã được giáo viên kiểm tra để đánh giá thủ công: độ đúng đáp án, mức bám nguồn, mức phù hợp độ khó, phương án nhiễu và tỷ lệ câu được duyệt. Chưa có đo lường cải thiện độ chính xác trên bộ dữ liệu thật hay kiểm thử Gemini trực tiếp trong thay đổi này.
