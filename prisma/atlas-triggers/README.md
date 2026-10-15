# Trigger đồng bộ search keyword

Tạo Database Trigger trong MongoDB Atlas cho các collection sau và dùng chung function
`sync-search-keyword.js`:

- `users`
- `subjects`
- `school_classes`
- `topics`
- `class_topics`
- `questions`
- `exams`
- `subject_teacher_assignments`
- `learning_materials`

Cấu hình mỗi trigger:

- Operation types: Insert, Update, Replace
- Full document: Update Lookup
- Service name trong function: `mongodb-atlas`

Application đã tự ghi `keyword` trong các luồng create/update. Trigger là lớp bảo vệ cho dữ
liệu được sửa trực tiếp ngoài application và đồng bộ lại keyword denormalized của phân công,
tài liệu khi tên user, môn, lớp hoặc chủ đề thay đổi.

Sau khi cập nhật schema và trước khi bật tìm kiếm, chạy một lần:

```bash
npm run prisma:generate
npm run keywords:backfill
```
