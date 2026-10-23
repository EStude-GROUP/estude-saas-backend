# Hỏi đáp có trích dẫn với tài liệu

Học sinh hỏi về một PDF; câu trả lời chỉ dựa trên PDF đó và luôn kèm đoạn trích.

## Tài liệu hỏi được
- `own`: PDF học sinh tự tải lên Study Coach (chỉ chủ sở hữu, tệp đã tải xong).
- `course`: PDF giáo viên đã công bố cho lớp/môn mà học sinh đang học (dùng lại `LearningMaterialsTx`, nên đúng quy tắc hiển thị và ghi danh hiện có).

## API (vai trò học sinh)
- `POST /api/v1/study-qa/documents/{own|course}/{id}/ask` với `{question, clientRequestId}`.
- `GET  /api/v1/study-qa/documents/{own|course}/{id}/messages` lịch sử câu hỏi về tài liệu.
- `GET  /api/v1/study-qa/limits` số lượt còn lại.

## Chống bịa
Mô hình trả về `answerable`, `answer` và `citations[{chunkIndex, excerpt}]`. Máy chủ chỉ lưu khi:
- mỗi `excerpt` chép nguyên văn (sau chuẩn hoá khoảng trắng, 12-400 ký tự) từ đoạn đã truy xuất của đúng tài liệu;
- câu trả lời chứa dấu `[n]`, mọi `n` đều trỏ tới trích dẫn có thật và mọi trích dẫn đều được dùng;
- không đủ căn cứ thì `answerable=false` và câu trả lời luôn là câu chuẩn "Tài liệu này không có thông tin để trả lời câu hỏi." (lưu `NOT_FOUND`).
Kiểm tra này chứng minh trích dẫn có trong tài liệu, không chứng minh suy luận của mô hình đúng.

## Giới hạn lượt hỏi
- Mỗi học sinh `DOCQA_DAILY_LIMIT` (mặc định 20, 1-500) câu trong 24 giờ trượt. Câu đang xử lý cũng được tính (tối đa 3 phút).
- Lượt chỉ bị tính khi có kết quả được lưu (trả lời hoặc "không có trong tài liệu"). Lỗi AI, trích dẫn không hợp lệ hoặc hàng đợi bận thì **hoàn lại lượt**.
- Gửi lại cùng `clientRequestId` trả đúng kết quả đã lưu, không tốn thêm lượt và không gọi AI.
- Hết lượt: HTTP 429, mã `STUDY_QA_LIMIT`, `Retry-After` đến lúc lượt cũ nhất hết hạn.
- Giới hạn này nằm cạnh hàng đợi AI của trường (xem `docs/ai-queue`): hàng bận trả 429 `AI_QUEUE_BUSY` và giao diện tự thử lại cùng yêu cầu.

## Hỏi tiếp theo mạch
Các câu hỏi về cùng một tài liệu tạo thành **hội thoại** (`conversationId`). Câu mới nối vào hội thoại của câu trả lời gần nhất nếu cách dưới 2 giờ; ngược lại, hoặc khi gửi `newConversation: true`, nó mở hội thoại mới.
- Mô hình nhận tối đa 3 lượt gần nhất (câu hỏi và câu trả lời, đã cắt ngắn) **chỉ để hiểu câu hỏi mới nói về điều gì**. Prompt nói rõ đó không phải nguồn: không trích dẫn từ đó, không coi câu trả lời cũ là đúng. Trích dẫn vẫn phải chép nguyên văn từ tài liệu như mọi câu hỏi khác.
- Tìm đoạn liên quan: câu hỏi ngắn (dưới 60 ký tự, như "còn ví dụ thì sao?") được tìm cùng với câu hỏi liền trước; câu dài, tự đủ nghĩa, được tìm riêng.
- Giao diện hiện đường phân cách giữa các chủ đề và nút "Chủ đề mới".
- Mỗi câu hỏi tiếp theo vẫn tốn một lượt.

## Nâng cấp
Chạy migration tenant `023_document_qa.sql` (thêm bảng `document_qa_messages` và bỏ khoá ngoại của `ai_document_chunks.material_id` để lập chỉ mục cả tài liệu tự học) và `024_document_qa_conversations.sql` (thêm `conversation_id`, câu hỏi cũ mỗi câu là một hội thoại riêng), cập nhật backend rồi frontend.

## Chưa có
OCR cho PDF scan và hỏi nhiều tài liệu cùng lúc. Ngữ cảnh chỉ gồm 3 lượt gần nhất, nên câu hỏi tham chiếu xa hơn sẽ không được hiểu.
