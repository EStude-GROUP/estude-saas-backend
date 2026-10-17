# Contract từng API

Có 339 operation; request DTO và response data được trích bằng TypeScript checker. OpenAPI là contract đích, không phải endpoint Go đã chạy.

| Operation | Phase | Source state | Auth / quyền ANY | Request | Response |
|---|---|---|---|---|---|
| GET /api/v1/permissions/me | G02 | ACTIVE_SOURCE | authenticated self-service | — | 200 JSON |
| GET /api/v1/permissions/catalog | G02 | ACTIVE_SOURCE | authorization.read | — | 200 JSON |
| GET /api/v1/permissions/policy | G02 | ACTIVE_SOURCE | authorization.read | — | 200 JSON |
| GET /api/v1/permissions/users | G02 | ACTIVE_SOURCE | authorization.manage | — | 200 JSON |
| POST /api/v1/permissions/groups | G02 | ACTIVE_SOURCE | authorization.manage | application/json | 201 JSON |
| DELETE /api/v1/permissions/groups/:id | G02 | ACTIVE_SOURCE | authorization.manage | application/json | 200 JSON |
| PATCH /api/v1/permissions/users/:id | G02 | ACTIVE_SOURCE | authorization.manage | application/json | 200 JSON |
| POST /api/v1/notifications/class | G09 | ACTIVE_SOURCE | notifications.send | application/json | 201 JSON |
| POST /api/v1/notifications/system | G09 | ACTIVE_SOURCE | notifications.broadcast | application/json | 201 JSON |
| GET /api/v1/notifications/me | G09 | ACTIVE_SOURCE | notifications.read | — | 200 JSON |
| PATCH /api/v1/notifications/:id/read | G09 | ACTIVE_SOURCE | notifications.read | — | 200 JSON |
| GET /api/v1/parent/overview | G12 | ACTIVE_SOURCE | children.read | — | 200 JSON |
| GET /api/v1/parent/children/:studentId/overview | G12 | ACTIVE_SOURCE | children.read | — | 200 JSON |
| GET /api/v1/attendance/classes/:classId/sessions | G09 | ACTIVE_SOURCE | attendance.read | — | 200 JSON |
| POST /api/v1/attendance/classes/:classId/sessions | G09 | ACTIVE_SOURCE | attendance.update | application/json | 201 JSON |
| GET /api/v1/attendance/sessions/:id | G09 | ACTIVE_SOURCE | attendance.read | — | 200 JSON |
| POST /api/v1/attendance/sessions/:id/open | G09 | ACTIVE_SOURCE | attendance.update | application/json | 201 JSON |
| PUT /api/v1/attendance/sessions/:id/records | G09 | ACTIVE_SOURCE | attendance.update | application/json | 200 JSON |
| POST /api/v1/attendance/sessions/:id/finalize | G09 | ACTIVE_SOURCE | attendance.update | application/json | 201 JSON |
| POST /api/v1/attendance/sessions/:id/reopen | G09 | ACTIVE_SOURCE | attendance.update | application/json | 201 JSON |
| GET /api/v1/attendance/sessions/:id/audit | G09 | ACTIVE_SOURCE | attendance.read | — | 200 JSON |
| GET /api/v1/attendance/me | G09 | ACTIVE_SOURCE | attendance.read | — | 200 JSON |
| GET /api/v1/attendance/children/:studentId | G09 | ACTIVE_SOURCE | attendance.read | — | 200 JSON |
| GET /api/v1/health | G01 | ACTIVE_SOURCE | public | — | 200 JSON |
| POST /api/v1/auth/:portal/password-reset/request | G02 | ACTIVE_SOURCE | public | application/json | 201 JSON |
| POST /api/v1/auth/:portal/password-reset/confirm | G02 | ACTIVE_SOURCE | public | application/json | 201 JSON |
| POST /api/v1/auth/student/first-login/request-otp | G02 | ACTIVE_SOURCE | authenticated self-service | application/json | 201 JSON |
| POST /api/v1/auth/student/first-login/complete | G02 | ACTIVE_SOURCE | authenticated self-service | application/json | 201 JSON |
| POST /api/v1/auth/student/register | G02 | DISABLED | public | — | disabled / 403 JSON |
| POST /api/v1/auth/:portal/login | G02 | ACTIVE_SOURCE | public | application/json | 201 JSON |
| POST /api/v1/auth/:portal/refresh-token | G02 | ACTIVE_SOURCE | public | — | 201 JSON |
| POST /api/v1/auth/:portal/logout | G02 | ACTIVE_SOURCE | authenticated self-service | — | 201 JSON |
| POST /api/v1/auth/:portal/logout-all | G02 | ACTIVE_SOURCE | authenticated self-service | — | 201 JSON |
| GET /api/v1/auth/sessions | G02 | ACTIVE_SOURCE | authenticated self-service | — | 200 JSON |
| DELETE /api/v1/auth/:portal/sessions/:sessionId | G02 | ACTIVE_SOURCE | authenticated self-service | — | 200 JSON |
| GET /api/v1/auth/me | G02 | ACTIVE_SOURCE | authenticated self-service | — | 200 JSON |
| PATCH /api/v1/auth/profile | G02 | ACTIVE_SOURCE | authenticated self-service | application/json | 200 JSON |
| POST /api/v1/auth/profile/avatar | G02 | ACTIVE_SOURCE | authenticated self-service | multipart/form-data | 201 JSON |
| DELETE /api/v1/auth/profile/avatar | G02 | ACTIVE_SOURCE | authenticated self-service | — | 200 JSON |
| GET /api/v1/auth/avatars/:userId | G02 | ACTIVE_SOURCE | public | — | 200 binary |
| PATCH /api/v1/auth/:portal/change-password | G02 | ACTIVE_SOURCE | authenticated self-service | application/json | 200 JSON |
| GET /api/v1/academic-years | G03 | ACTIVE_SOURCE | academic.read, reference.read | — | 200 JSON |
| POST /api/v1/academic-years | G03 | ACTIVE_SOURCE | academic.create | application/json | 201 JSON |
| PATCH /api/v1/academic-years/:id | G03 | ACTIVE_SOURCE | academic.update | application/json | 200 JSON |
| DELETE /api/v1/academic-years/:id | G03 | ACTIVE_SOURCE | academic.delete | — | 200 JSON |
| GET /api/v1/terms | G03 | ACTIVE_SOURCE | academic.read, reference.read | — | 200 JSON |
| POST /api/v1/terms | G03 | ACTIVE_SOURCE | academic.create | application/json | 201 JSON |
| GET /api/v1/terms/:id/closure-checklist | G08 | ACTIVE_SOURCE | academic.read | — | 200 JSON |
| PATCH /api/v1/terms/:id | G03 | ACTIVE_SOURCE | academic.update | application/json | 200 JSON |
| DELETE /api/v1/terms/:id | G03 | ACTIVE_SOURCE | academic.delete | — | 200 JSON |
| GET /api/v1/subjects | G03 | ACTIVE_SOURCE | subjects.read, reference.read, study.create | — | 200 JSON |
| GET /api/v1/subjects/import-template | G03 | ACTIVE_SOURCE | subjects.import | — | 200 binary |
| POST /api/v1/subjects/import | G03 | ACTIVE_SOURCE | subjects.import | multipart/form-data | 201 JSON |
| POST /api/v1/subjects | G03 | ACTIVE_SOURCE | subjects.create | application/json | 201 JSON |
| PATCH /api/v1/subjects/:id | G03 | ACTIVE_SOURCE | subjects.update | application/json | 200 JSON |
| DELETE /api/v1/subjects/:id | G03 | ACTIVE_SOURCE | subjects.delete | — | 200 JSON |
| GET /api/v1/grade-components | G03 | ACTIVE_SOURCE | academic.read, reference.read | — | 200 JSON |
| POST /api/v1/grade-components | G03 | ACTIVE_SOURCE | academic.create | application/json | 201 JSON |
| PATCH /api/v1/grade-components/:id | G03 | ACTIVE_SOURCE | academic.update | application/json | 200 JSON |
| DELETE /api/v1/grade-components/:id | G03 | ACTIVE_SOURCE | academic.delete | — | 200 JSON |
| POST /api/v1/grade-components/validate | G03 | ACTIVE_SOURCE | academic.update | application/json | 201 JSON |
| GET /api/v1/classes | G03 | ACTIVE_SOURCE | classes.read, reference.read | — | 200 JSON |
| POST /api/v1/classes | G03 | ACTIVE_SOURCE | classes.create | application/json | 201 JSON |
| PATCH /api/v1/classes/:id | G03 | ACTIVE_SOURCE | classes.update | application/json | 200 JSON |
| DELETE /api/v1/classes/:id | G03 | ACTIVE_SOURCE | classes.delete | — | 200 JSON |
| GET /api/v1/classes/:id/roster | G03 | ACTIVE_SOURCE | classes.read | — | 200 JSON |
| GET /api/v1/classes/:id/available-students | G03 | ACTIVE_SOURCE | classes.assign | — | 200 JSON |
| GET /api/v1/teacher/assigned-classes | G03 | ACTIVE_SOURCE | teaching.read | — | 200 JSON |
| GET /api/v1/teacher/students | G03 | ACTIVE_SOURCE | teaching.read | — | 200 JSON |
| GET /api/v1/student/courses | G04 | ACTIVE_SOURCE | learning.read | — | 200 JSON |
| GET /api/v1/teacher/assigned-classes/:id | G03 | ACTIVE_SOURCE | teaching.read | — | 200 JSON |
| GET /api/v1/teacher/assigned-classes/:id/topics | G04 | ACTIVE_SOURCE | teaching.read | — | 200 JSON |
| POST /api/v1/teacher/assigned-classes/:id/topics | G04 | ACTIVE_SOURCE | teaching.create | application/json | 201 JSON |
| PATCH /api/v1/teacher/class-topics/:id | G04 | ACTIVE_SOURCE | teaching.update | application/json | 200 JSON |
| DELETE /api/v1/teacher/class-topics/:id | G04 | ACTIVE_SOURCE | teaching.delete | — | 200 JSON |
| POST /api/v1/teacher/class-topics/:id/materials/upload-url | G04 | ACTIVE_SOURCE | materials.create | application/json | 201 JSON |
| GET /api/v1/teacher/material-library | G04 | ACTIVE_SOURCE | materials.read | — | 200 JSON |
| POST /api/v1/teacher/material-library/upload-url | G04 | ACTIVE_SOURCE | materials.create | application/json | 201 JSON |
| POST /api/v1/teacher/material-library/assign | G04 | ACTIVE_SOURCE | materials.assign | application/json | 201 JSON |
| DELETE /api/v1/teacher/class-topics/:topicId/materials/:materialId | G04 | ACTIVE_SOURCE | materials.assign | — | 200 JSON |
| POST /api/v1/teacher/materials/:id/confirm | G04 | ACTIVE_SOURCE | materials.create | — | 201 JSON |
| GET /api/v1/teacher/materials/:id/download-url | G04 | ACTIVE_SOURCE | materials.download | — | 200 JSON |
| GET /api/v1/student/courses/:classId/:subjectId | G04 | ACTIVE_SOURCE | learning.read | — | 200 JSON |
| GET /api/v1/student/materials/:id/download-url | G04 | ACTIVE_SOURCE | learning.download | — | 200 JSON |
| GET /api/v1/student/materials/:id/preview-url | G04 | ACTIVE_SOURCE | learning.read | — | 200 JSON |
| GET /api/v1/teacher/materials/:id/preview-url | G04 | ACTIVE_SOURCE | materials.read | — | 200 JSON |
| DELETE /api/v1/teacher/materials/:id | G04 | ACTIVE_SOURCE | materials.delete | — | 200 JSON |
| GET /api/v1/teacher/assigned-classes/:id/roster | G03 | ACTIVE_SOURCE | teaching.read | — | 200 JSON |
| POST /api/v1/classes/:id/teachers | G03 | ACTIVE_SOURCE | classes.assign | application/json | 201 JSON |
| DELETE /api/v1/classes/:id/teachers/:teacherId | G03 | ACTIVE_SOURCE | classes.assign | — | 200 JSON |
| POST /api/v1/classes/:id/students | G03 | ACTIVE_SOURCE | classes.assign | application/json | 201 JSON |
| DELETE /api/v1/classes/:id/students/:studentId | G03 | ACTIVE_SOURCE | classes.assign | — | 200 JSON |
| GET /api/v1/subject-teacher-assignments | G03 | ACTIVE_SOURCE | assignments.read | — | 200 JSON |
| POST /api/v1/subject-teacher-assignments | G03 | ACTIVE_SOURCE | assignments.create | application/json | 201 JSON |
| PATCH /api/v1/subject-teacher-assignments/:id | G03 | ACTIVE_SOURCE | assignments.update | application/json | 200 JSON |
| DELETE /api/v1/subject-teacher-assignments/:id | G03 | ACTIVE_SOURCE | assignments.delete | — | 200 JSON |
| GET /api/v1/topics | G04 | ACTIVE_SOURCE | subjects.read, reference.read | — | 200 JSON |
| POST /api/v1/topics | G04 | ACTIVE_SOURCE | subjects.create | application/json | 201 JSON |
| GET /api/v1/gradebooks | G08 | ACTIVE_SOURCE | teaching.read, academic.read | — | 200 JSON |
| POST /api/v1/gradebooks/configure | G08 | ACTIVE_SOURCE | academic.update | application/json | 201 JSON |
| GET /api/v1/gradebooks/:id/import-template | G08 | ACTIVE_SOURCE | teaching.read, academic.read | — | 200 binary |
| POST /api/v1/gradebooks/:id/import-preview | G08 | ACTIVE_SOURCE | teaching.update, academic.update | multipart/form-data | 201 JSON |
| POST /api/v1/gradebooks/:id/records/bulk | G08 | ACTIVE_SOURCE | teaching.update, academic.update | application/json | 201 JSON |
| POST /api/v1/gradebooks/:id/records | G08 | ACTIVE_SOURCE | teaching.update, academic.update | application/json | 201 JSON |
| POST /api/v1/gradebooks/:id/items/manual | G08 | ACTIVE_SOURCE | teaching.update, academic.update | application/json | 201 JSON |
| POST /api/v1/gradebooks/:id/items/:itemId/grades | G08 | ACTIVE_SOURCE | teaching.update, academic.update | application/json | 201 JSON |
| POST /api/v1/gradebooks/:id/items/:itemId/purpose-review | G08 | ACTIVE_SOURCE | academic.update | application/json | 201 JSON |
| POST /api/v1/gradebooks/:id/items/:itemId/slot | G08 | ACTIVE_SOURCE | teaching.update, academic.update | application/json | 201 JSON |
| GET /api/v1/gradebooks/students/:id/internal-results | G08 | ACTIVE_SOURCE | learning.read, children.read, student_reports.read | — | 200 JSON |
| GET /api/v1/gradebooks/students/:id | G08 | ACTIVE_SOURCE | learning.read, children.read, student_reports.read | — | 200 JSON |
| GET /api/v1/teacher/class-topics/:id/preview | G04 | ACTIVE_SOURCE | teaching.read | — | 200 JSON |
| PATCH /api/v1/teacher/class-topics/:id/lifecycle | G04 | ACTIVE_SOURCE | teaching.update | application/json | 200 JSON |
| POST /api/v1/teacher/assigned-classes/:classId/subjects/:subjectId/topics/reorder | G04 | ACTIVE_SOURCE | teaching.update | application/json | 201 JSON |
| GET /api/v1/teacher/class-topics/:id/lessons | G04 | ACTIVE_SOURCE | teaching.read | — | 200 JSON |
| POST /api/v1/teacher/class-topics/:id/lessons | G04 | ACTIVE_SOURCE | teaching.create | application/json | 201 JSON |
| PATCH /api/v1/teacher/lessons/:id | G04 | ACTIVE_SOURCE | teaching.update | application/json | 200 JSON |
| DELETE /api/v1/teacher/lessons/:id | G04 | ACTIVE_SOURCE | teaching.delete | — | 200 JSON |
| PATCH /api/v1/teacher/lessons/:id/lifecycle | G04 | ACTIVE_SOURCE | teaching.update | application/json | 200 JSON |
| POST /api/v1/teacher/class-topics/:id/lessons/reorder | G04 | ACTIVE_SOURCE | teaching.update | application/json | 201 JSON |
| POST /api/v1/teacher/lessons/:id/resources | G04 | ACTIVE_SOURCE | materials.create | application/json | 201 JSON |
| POST /api/v1/teacher/lessons/:id/materials/upload-url | G04 | ACTIVE_SOURCE | materials.create | application/json | 201 JSON |
| PATCH /api/v1/teacher/lesson-resources/:id | G04 | ACTIVE_SOURCE | teaching.update | application/json | 200 JSON |
| PATCH /api/v1/teacher/lesson-resources/:id/lifecycle | G04 | ACTIVE_SOURCE | teaching.update | application/json | 200 JSON |
| POST /api/v1/teacher/lesson-resources/:id/show-to-students | G04 | ACTIVE_SOURCE | teaching.update | — | 201 JSON |
| DELETE /api/v1/teacher/lesson-resources/:id | G04 | ACTIVE_SOURCE | materials.delete | — | 200 JSON |
| POST /api/v1/teacher/lessons/:id/resources/reorder | G04 | ACTIVE_SOURCE | teaching.update | application/json | 201 JSON |
| GET /api/v1/teacher/lesson-resources/:id/access | G04 | ACTIVE_SOURCE | materials.read | — | 200 JSON |
| GET /api/v1/student/lessons/:id | G04 | ACTIVE_SOURCE | learning.read | — | 200 JSON |
| GET /api/v1/student/lesson-resources/:id/access | G04 | ACTIVE_SOURCE | learning.read | — | 200 JSON |
| GET /api/v1/student/courses/:classId/:subjectId/progress | G08 | ACTIVE_SOURCE | learning.read | — | 200 JSON |
| GET /api/v1/teacher/assigned-classes/:classId/subjects/:subjectId/progress | G08 | ACTIVE_SOURCE | teaching.read, academic.read | — | 200 JSON |
| POST /api/v1/student/lessons/:id/complete | G08 | ACTIVE_SOURCE | learning.read | — | 201 JSON |
| GET /api/v1/student/lessons/:id/progress/history | G08 | ACTIVE_SOURCE | learning.read | — | 200 JSON |
| POST /api/v1/users/import | G02 | ACTIVE_SOURCE | accounts.import | multipart/form-data | 201 JSON |
| GET /api/v1/users/default-password-settings | G02 | ACTIVE_SOURCE | password_settings.read | — | 200 JSON |
| PATCH /api/v1/users/default-password-settings | G02 | ACTIVE_SOURCE | password_settings.update | application/json | 200 JSON |
| POST /api/v1/users | G02 | ACTIVE_SOURCE | accounts.create | application/json | 201 JSON |
| GET /api/v1/users/import-template | G02 | ACTIVE_SOURCE | accounts.import | — | 200 binary |
| GET /api/v1/users/export | G02 | ACTIVE_SOURCE | accounts.export | — | 200 binary |
| GET /api/v1/users | G02 | ACTIVE_SOURCE | accounts.read | — | 200 JSON |
| GET /api/v1/users/me/student-overview | G12 | ACTIVE_SOURCE | learning.read | — | 200 JSON |
| GET /api/v1/users/me/children | G03 | ACTIVE_SOURCE | children.read | — | 200 JSON |
| GET /api/v1/users/parent-student-links | G03 | ACTIVE_SOURCE | parent_links.read | — | 200 JSON |
| POST /api/v1/users/parent-student-links | G03 | ACTIVE_SOURCE | parent_links.assign | application/json | 201 JSON |
| GET /api/v1/users/parent-link-settings | G03 | ACTIVE_SOURCE | system_settings.read | — | 200 JSON |
| PATCH /api/v1/users/parent-link-settings | G03 | ACTIVE_SOURCE | system_settings.update | application/json | 200 JSON |
| GET /api/v1/users/:parentId/children | G03 | ACTIVE_SOURCE | parent_links.read | — | 200 JSON |
| POST /api/v1/users/:parentId/children/:studentId | G03 | ACTIVE_SOURCE | parent_links.assign | — | 201 JSON |
| PATCH /api/v1/users/:parentId/children/:studentId/approve | G03 | ACTIVE_SOURCE | parent_links.approve | — | 200 JSON |
| PATCH /api/v1/users/:parentId/children/:studentId | G03 | ACTIVE_SOURCE | parent_links.update | application/json | 200 JSON |
| PATCH /api/v1/users/:parentId/children/:studentId/reject | G03 | ACTIVE_SOURCE | parent_links.approve | — | 200 JSON |
| DELETE /api/v1/users/:parentId/children/:studentId | G03 | ACTIVE_SOURCE | parent_links.delete | — | 200 JSON |
| GET /api/v1/users/:id/student-overview | G12 | ACTIVE_SOURCE | student_reports.read | — | 200 JSON |
| GET /api/v1/users/:id | G02 | ACTIVE_SOURCE | accounts.read | — | 200 JSON |
| PATCH /api/v1/users/:id | G02 | ACTIVE_SOURCE | accounts.update | application/json | 200 JSON |
| PATCH /api/v1/users/:id/status | G02 | ACTIVE_SOURCE | accounts.status | application/json | 200 JSON |
| PATCH /api/v1/users/:id/role | G02 | ACTIVE_SOURCE | authorization.manage | application/json | 200 JSON |
| POST /api/v1/exams/:examId/attempts | G07 | ACTIVE_SOURCE | learning.submit | application/json | 201 JSON |
| GET /api/v1/exam-attempts/:id | G07 | ACTIVE_SOURCE | learning.read, exams.submissions | — | 200 JSON |
| PATCH /api/v1/exam-attempts/:id/answer | G07 | ACTIVE_SOURCE | learning.submit | application/json | 200 JSON |
| POST /api/v1/exam-attempts/:id/submit | G07 | ACTIVE_SOURCE | learning.submit | application/json | 201 JSON |
| PATCH /api/v1/exam-attempts/:id/essay-grades/:questionId | G07 | ACTIVE_SOURCE | exams.submissions | application/json | 200 JSON |
| POST /api/v1/exam-attempts/:id/finalize | G07 | ACTIVE_SOURCE | exams.submissions | application/json | 201 JSON |
| GET /api/v1/exams | G07 | ACTIVE_SOURCE | exams.read, learning.read | — | 200 JSON |
| GET /api/v1/exams/support/overview | G11 | ACTIVE_SOURCE | exams.submissions | — | 200 JSON |
| GET /api/v1/exams/:id | G07 | ACTIVE_SOURCE | exams.read, learning.read | — | 200 JSON |
| POST /api/v1/exams | G07 | ACTIVE_SOURCE | exams.create | application/json | 201 JSON |
| PATCH /api/v1/exams/:id | G07 | ACTIVE_SOURCE | exams.update | application/json | 200 JSON |
| DELETE /api/v1/exams/:id | G07 | ACTIVE_SOURCE | exams.delete | — | 200 JSON |
| POST /api/v1/exams/:id/publish | G07 | ACTIVE_SOURCE | exams.publish | — | 201 JSON |
| POST /api/v1/exams/:id/results/publish | G07 | ACTIVE_SOURCE | exams.publish | — | 201 JSON |
| POST /api/v1/exams/:id/regrade-answer-key | G07 | ACTIVE_SOURCE | exams.submissions | application/json | 201 JSON |
| POST /api/v1/exams/:id/makeup | G07 | ACTIVE_SOURCE | exams.create | application/json | 201 JSON |
| POST /api/v1/exams/:id/question-resolution | G07 | ACTIVE_SOURCE | exams.submissions | application/json | 201 JSON |
| POST /api/v1/exams/:id/archive | G07 | ACTIVE_SOURCE | exams.update | — | 201 JSON |
| POST /api/v1/exams/:id/students/:studentId/exception | G07 | ACTIVE_SOURCE | exams.update | application/json | 201 JSON |
| GET /api/v1/exams/:id/learning-exceptions | G07 | ACTIVE_SOURCE | exams.update | — | 200 JSON |
| GET /api/v1/exams/:id/submissions | G07 | ACTIVE_SOURCE | exams.submissions | — | 200 JSON |
| GET /api/v1/exams/:id/students/:studentId/evidence | G11 | ACTIVE_SOURCE | exams.submissions | — | 200 JSON |
| GET /api/v1/exams/:id/students/:studentId/attempts/:attemptId/study-analysis | G11 | ACTIVE_SOURCE | exams.submissions | — | 200 JSON |
| POST /api/v1/exams/:id/students/:studentId/attempts/:attemptId/study-analysis | G11 | ACTIVE_SOURCE | exams.submissions | — | 201 JSON |
| POST /api/v1/exams/:id/students/:studentId/attempts/:attemptId/study-analysis/topic-suggestions | G11 | ACTIVE_SOURCE | exams.submissions | — | 201 JSON |
| POST /api/v1/exams/:id/students/:studentId/attempts/:attemptId/study-analysis/feedback | G11 | ACTIVE_SOURCE | exams.submissions | application/json | 201 JSON |
| PATCH /api/v1/exams/:id/students/:studentId/attempts/:attemptId/study-analysis/review | G11 | ACTIVE_SOURCE | exams.submissions | application/json | 200 JSON |
| POST /api/v1/exams/:id/students/:studentId/baseline | G11 | ACTIVE_SOURCE | exams.submissions | application/json | 201 JSON |
| GET /api/v1/exams/:id/class-report | G07 | ACTIVE_SOURCE | exams.submissions | — | 200 JSON |
| GET /api/v1/exams/:id/subject-support | G11 | ACTIVE_SOURCE | exams.submissions | — | 200 JSON |
| POST /api/v1/exams/:id/subject-support/alerts | G11 | ACTIVE_SOURCE | notifications.send | application/json | 201 JSON |
| POST /api/v1/exams/list/ai-analysis | G10 | ACTIVE_SOURCE | exams.submissions | application/json | 201 JSON |
| GET /api/v1/exams/:id/class-report/ai-analysis | G10 | ACTIVE_SOURCE | exams.submissions | — | 200 JSON |
| POST /api/v1/exams/:id/class-report/ai-analysis | G10 | ACTIVE_SOURCE | exams.submissions | application/json | 201 JSON |
| PATCH /api/v1/exams/:id/students/:studentId/review | G11 | ACTIVE_SOURCE | exams.submissions | application/json | 200 JSON |
| POST /api/v1/exams/:id/class-report/actions | G11 | ACTIVE_SOURCE | notifications.send | application/json | 201 JSON |
| GET /api/v1/question-bank | G06 | ACTIVE_SOURCE | questions.read | — | 200 JSON |
| GET /api/v1/question-bank/folders | G06 | ACTIVE_SOURCE | questions.read | — | 200 JSON |
| POST /api/v1/question-bank/folders | G06 | ACTIVE_SOURCE | questions.create | application/json | 201 JSON |
| PATCH /api/v1/question-bank/folders/:id | G06 | ACTIVE_SOURCE | questions.update | application/json | 200 JSON |
| DELETE /api/v1/question-bank/folders/:id | G06 | ACTIVE_SOURCE | questions.delete | — | 200 JSON |
| POST /api/v1/question-bank/move-folder | G06 | ACTIVE_SOURCE | questions.update | application/json | 201 JSON |
| GET /api/v1/question-bank/:id | G06 | ACTIVE_SOURCE | questions.read | — | 200 JSON |
| POST /api/v1/question-bank | G06 | ACTIVE_SOURCE | questions.create | application/json | 201 JSON |
| POST /api/v1/question-bank/move-topic | G06 | ACTIVE_SOURCE | questions.update | application/json | 201 JSON |
| PATCH /api/v1/question-bank/:id | G06 | ACTIVE_SOURCE | questions.update | application/json | 200 JSON |
| DELETE /api/v1/question-bank/:id | G06 | ACTIVE_SOURCE | questions.delete | — | 200 JSON |
| POST /api/v1/question-bank/:id/image | G06 | ACTIVE_SOURCE | questions.update | multipart/form-data | 201 JSON |
| GET /api/v1/question-bank/:id/image | G06 | ACTIVE_SOURCE | questions.read | — | 200 JSON |
| DELETE /api/v1/question-bank/:id/image | G06 | ACTIVE_SOURCE | questions.update | — | 200 JSON |
| GET /api/v1/ai-questions/draft | G10 | ACTIVE_SOURCE | ai_questions.create | — | 200 JSON |
| POST /api/v1/ai-questions/draft | G10 | ACTIVE_SOURCE | ai_questions.create | application/json | 201 JSON |
| POST /api/v1/ai-questions/generate | G10 | ACTIVE_SOURCE | ai_questions.create | application/json | 201 JSON |
| POST /api/v1/ai-questions/approve-bulk | G10 | ACTIVE_SOURCE | ai_questions.approve | application/json | 201 JSON |
| PATCH /api/v1/ai-questions/:id | G10 | ACTIVE_SOURCE | ai_questions.update | application/json | 200 JSON |
| POST /api/v1/ai-questions/:id/regenerate | G10 | ACTIVE_SOURCE | ai_questions.create | — | 201 JSON |
| POST /api/v1/ai-questions/:id/approve | G10 | ACTIVE_SOURCE | ai_questions.approve | application/json | 201 JSON |
| POST /api/v1/ai-questions/:id/reject | G10 | ACTIVE_SOURCE | ai_questions.approve | — | 201 JSON |
| GET /api/v1/ai-question-settings/system | G10 | ACTIVE_SOURCE | ai_settings.read | — | 200 JSON |
| PUT /api/v1/ai-question-settings/system | G10 | ACTIVE_SOURCE | ai_settings.update | application/json | 200 JSON |
| GET /api/v1/ai-question-settings/me | G10 | ACTIVE_SOURCE | teacher_settings.read | — | 200 JSON |
| PUT /api/v1/ai-question-settings/me | G10 | ACTIVE_SOURCE | teacher_settings.update | application/json | 200 JSON |
| GET /api/v1/teacher-settings/exam-defaults | G07 | ACTIVE_SOURCE | teacher_settings.read | — | 200 JSON |
| PUT /api/v1/teacher-settings/exam-defaults | G07 | ACTIVE_SOURCE | teacher_settings.update | application/json | 200 JSON |
| POST /api/v1/study-material-plans/teacher/exams/:examId/prepare | G11 | ACTIVE_SOURCE | exams.submissions | application/json | 201 JSON |
| GET /api/v1/study-practice-sets/:id | G11 | ACTIVE_SOURCE | study.read | — | 200 JSON |
| POST /api/v1/study-practice-sets/:id/start | G11 | ACTIVE_SOURCE | study.submit | application/json | 201 JSON |
| GET /api/v1/study-practice-sets/:id/attempts/:attemptId | G11 | ACTIVE_SOURCE | study.read | — | 200 JSON |
| GET /api/v1/study-practice-attempts/:attemptId | G11 | ACTIVE_SOURCE | study.read | — | 200 JSON |
| POST /api/v1/exam-attempts/:id/study-analysis | G11 | ACTIVE_SOURCE | study.create | — | 201 JSON |
| GET /api/v1/exam-attempts/:id/study-analysis | G11 | ACTIVE_SOURCE | study.read | — | 200 JSON |
| POST /api/v1/exam-attempts/:id/study-analysis/retry | G11 | ACTIVE_SOURCE | study.create | — | 201 JSON |
| POST /api/v1/exam-attempts/:id/study-analysis/feedback | G11 | ACTIVE_SOURCE | study.read | application/json | 201 JSON |
| GET /api/v1/exam-attempts/:id/study-activity | G11 | ACTIVE_SOURCE | study.read | — | 200 JSON |
| GET /api/v1/exams/:examId/students/:studentId/attempts/:attemptId/study-activity | G11 | ACTIVE_SOURCE | exams.submissions | — | 200 JSON |
| POST /api/v1/exams/:examId/students/:studentId/attempts/:attemptId/study-activity/review | G11 | ACTIVE_SOURCE | exams.submissions | — | 201 JSON |
| GET /api/v1/exams/:examId/students/:studentId/attempts/:attemptId/study-practice-attempts/:practiceAttemptId | G11 | ACTIVE_SOURCE | exams.submissions | — | 200 JSON |
| POST /api/v1/exam-attempts/:id/study-activity/materials/:materialId/open | G11 | ACTIVE_SOURCE | study.read | — | 201 JSON |
| POST /api/v1/exam-attempts/:id/study-activity/views/:viewId/ping | G11 | ACTIVE_SOURCE | study.read | application/json | 201 JSON |
| POST /api/v1/exam-attempts/:id/study-activity/views/:viewId/close | G11 | ACTIVE_SOURCE | study.read | — | 201 JSON |
| POST /api/v1/study-practice-sets/:id/submit | G11 | ACTIVE_SOURCE | study.submit | application/json | 201 JSON |
| POST /api/v1/study-practice-sets/:id/retry | G11 | ACTIVE_SOURCE | study.submit | application/json | 201 JSON |
| POST /api/v1/study-practice-sets/:id/questions/:questionId/hint | G11 | ACTIVE_SOURCE | study.read | application/json | 201 JSON |
| GET /api/v1/learning-plans/teacher/report | G11 | ACTIVE_SOURCE | exams.submissions | — | 200 JSON |
| POST /api/v1/learning-plans/teacher/exams/:examId/suggestions | G11 | ACTIVE_SOURCE | exams.submissions | application/json | 201 JSON |
| POST /api/v1/learning-plans/teacher/exams/:examId | G11 | ACTIVE_SOURCE | exams.submissions | application/json | 201 JSON |
| GET /api/v1/learning-plans/teacher/exams/:examId/objectives | G11 | ACTIVE_SOURCE | exams.submissions | — | 200 JSON |
| GET /api/v1/learning-plans/teacher/exams/:examId | G11 | ACTIVE_SOURCE | exams.submissions | — | 200 JSON |
| POST /api/v1/learning-plans/teacher/cohorts/:cohortId/publish | G11 | ACTIVE_SOURCE | exams.submissions | — | 201 JSON |
| GET /api/v1/learning-plans/teacher/cohorts/:cohortId/progress | G11 | ACTIVE_SOURCE | exams.submissions | — | 200 JSON |
| GET /api/v1/learning-plans/teacher/scopes/:classId/:subjectId | G11 | ACTIVE_SOURCE | exams.submissions | — | 200 JSON |
| GET /api/v1/learning-plans/teacher/support-requests/unread-count | G11 | ACTIVE_SOURCE | exams.submissions | — | 200 JSON |
| GET /api/v1/learning-plans/teacher/support-requests | G11 | ACTIVE_SOURCE | exams.submissions | — | 200 JSON |
| GET /api/v1/learning-plans/teacher/support-requests/:requestId | G11 | ACTIVE_SOURCE | exams.submissions | — | 200 JSON |
| PATCH /api/v1/learning-plans/teacher/support-requests/:requestId/status | G11 | ACTIVE_SOURCE | exams.submissions | application/json | 200 JSON |
| POST /api/v1/learning-plans/teacher/support-requests/:requestId/replies | G11 | ACTIVE_SOURCE | exams.submissions | application/json | 201 JSON |
| GET /api/v1/learning-plans/teacher/:planId | G11 | ACTIVE_SOURCE | exams.submissions | — | 200 JSON |
| GET /api/v1/learning-plans/teacher/:planId/practice-preview | G11 | ACTIVE_SOURCE | exams.submissions | — | 200 JSON |
| POST /api/v1/learning-plans/teacher/:planId/upgrade-material | G11 | ACTIVE_SOURCE | exams.submissions | — | 201 JSON |
| GET /api/v1/learning-plans/teacher/:planId/improvement | G11 | ACTIVE_SOURCE | exams.submissions | — | 200 JSON |
| POST /api/v1/learning-plans/teacher/:planId/reassessments/:phase | G11 | ACTIVE_SOURCE | exams.submissions | application/json | 201 JSON |
| POST /api/v1/learning-plans/teacher/:planId/reassessments/:phase/review | G11 | ACTIVE_SOURCE | exams.submissions | application/json | 201 JSON |
| PATCH /api/v1/learning-plans/teacher/:planId | G11 | ACTIVE_SOURCE | exams.submissions | application/json | 200 JSON |
| POST /api/v1/learning-plans/teacher/:planId/publish | G11 | ACTIVE_SOURCE | exams.submissions | application/json | 201 JSON |
| POST /api/v1/learning-plans/teacher/:planId/cancel | G11 | ACTIVE_SOURCE | exams.submissions | application/json | 201 JSON |
| PATCH /api/v1/learning-plans/teacher/tasks/:taskId | G11 | ACTIVE_SOURCE | exams.submissions | application/json | 200 JSON |
| GET /api/v1/learning-plans/me | G11 | ACTIVE_SOURCE | study.read | — | 200 JSON |
| GET /api/v1/learning-plans/:planId/support-requests | G11 | ACTIVE_SOURCE | study.read | — | 200 JSON |
| POST /api/v1/learning-plans/:planId/support-requests/:requestId/read | G11 | ACTIVE_SOURCE | study.read | — | 201 JSON |
| GET /api/v1/learning-plans/:planId | G11 | ACTIVE_SOURCE | study.read | — | 200 JSON |
| GET /api/v1/learning-plans/:planId/improvement | G11 | ACTIVE_SOURCE | study.read | — | 200 JSON |
| POST /api/v1/learning-plans/:planId/tasks/:taskId/start | G11 | ACTIVE_SOURCE | study.submit | — | 201 JSON |
| POST /api/v1/learning-plans/:planId/tasks/:taskId/complete | G11 | ACTIVE_SOURCE | study.submit | — | 201 JSON |
| POST /api/v1/learning-plans/:planId/tasks/:taskId/difficulty | G11 | ACTIVE_SOURCE | study.submit | application/json | 201 JSON |
| GET /api/v1/dashboard/overview | G12 | ACTIVE_SOURCE | dashboard.read | — | 200 JSON |
| GET /api/v1/classes/:classId/chat/messages | G09 | ACTIVE_SOURCE | class_chat.read | — | 200 JSON |
| POST /api/v1/classes/:classId/chat/attachments/upload-url | G09 | ACTIVE_SOURCE | class_chat.send | application/json | 201 JSON |
| GET /api/v1/classes/chat/attachments/:attachmentId/url | G09 | ACTIVE_SOURCE | class_chat.read | — | 200 JSON |
| GET /api/v1/study-coach/capabilities | G10 | ACTIVE_SOURCE | study.read | — | 200 JSON |
| GET /api/v1/study-coach/materials | G10 | ACTIVE_SOURCE | study.read | — | 200 JSON |
| GET /api/v1/study-coach/materials/:id/knowledge-map | G10 | ACTIVE_SOURCE | study.read | — | 200 JSON |
| GET /api/v1/study-coach/materials/:id | G10 | ACTIVE_SOURCE | study.read | — | 200 JSON |
| DELETE /api/v1/study-coach/materials/:id | G10 | ACTIVE_SOURCE | study.create | — | 200 JSON |
| GET /api/v1/study-coach/insights | G10 | FEATURE_FLAG_STUDY_COACH_INSIGHTS_ENABLED | study.read | — | 200 JSON |
| POST /api/v1/study-coach/insights/generate | G10 | FEATURE_FLAG_STUDY_COACH_INSIGHTS_ENABLED | study.create | application/json | 201 JSON |
| GET /api/v1/study-coach/insights/:id | G10 | FEATURE_FLAG_STUDY_COACH_INSIGHTS_ENABLED | study.read | — | 200 JSON |
| POST /api/v1/study-coach/materials/upload-url | G10 | ACTIVE_SOURCE | study.create | application/json | 201 JSON |
| POST /api/v1/study-coach/materials/:id/confirm | G10 | ACTIVE_SOURCE | study.create | — | 201 JSON |
| POST /api/v1/study-coach/materials/:id/process | G10 | ACTIVE_SOURCE | study.create | — | 201 JSON |
| POST /api/v1/study-coach/materials/:id/cancel | G10 | ACTIVE_SOURCE | study.create | — | 201 JSON |
| GET /api/v1/study-coach/jobs/:id | G10 | ACTIVE_SOURCE | study.read | — | 200 JSON |
| GET /api/v1/study-coach/flashcards | G10 | ACTIVE_SOURCE | study.read | — | 200 JSON |
| GET /api/v1/study-coach/flashcards/due | G10 | ACTIVE_SOURCE | study.read | — | 200 JSON |
| GET /api/v1/study-coach/flashcards/:id | G10 | ACTIVE_SOURCE | study.read | — | 200 JSON |
| POST /api/v1/study-coach/flashcards/:id/review | G10 | ACTIVE_SOURCE | study.submit | application/json | 201 JSON |
| POST /api/v1/study-coach/flashcards/sessions/complete | G10 | ACTIVE_SOURCE | study.submit | application/json | 201 JSON |
| GET /api/v1/study-coach/quizzes | G10 | ACTIVE_SOURCE | study.read | — | 200 JSON |
| GET /api/v1/study-coach/quizzes/history | G10 | ACTIVE_SOURCE | study.read | — | 200 JSON |
| GET /api/v1/study-coach/quizzes/:examId/export | G10 | ACTIVE_SOURCE | study.read | — | 200 JSON |
| GET /api/v1/study-coach/mastery | G10 | ACTIVE_SOURCE | study.read | — | 200 JSON |
| GET /api/v1/study-coach/mastery/concepts/:conceptId | G10 | ACTIVE_SOURCE | study.read | — | 200 JSON |
| POST /api/v1/study-coach/quizzes/:examId/start | G10 | ACTIVE_SOURCE | study.create | application/json | 201 JSON |
| GET /api/v1/study-coach/quizzes/attempts/:attemptId | G10 | ACTIVE_SOURCE | study.read | — | 200 JSON |
| POST /api/v1/study-coach/quizzes/attempts/:attemptId/answers | G10 | ACTIVE_SOURCE | study.submit | application/json | 201 JSON |
| POST /api/v1/study-coach/quizzes/attempts/:attemptId/submit | G10 | ACTIVE_SOURCE | study.submit | application/json | 201 JSON |
| GET /api/v1/study-coach/quizzes/attempts/:attemptId/result | G10 | ACTIVE_SOURCE | study.read | — | 200 JSON |
| GET /api/v1/teacher/lessons/:lessonId/assignments | G05 | ACTIVE_SOURCE | teaching.read, academic.read | — | 200 JSON |
| POST /api/v1/teacher/lessons/:lessonId/assignments | G05 | ACTIVE_SOURCE | teaching.create, academic.create | application/json | 201 JSON |
| GET /api/v1/teacher/assignments/:id | G05 | ACTIVE_SOURCE | teaching.read, academic.read | — | 200 JSON |
| GET /api/v1/teacher/assignments/:id/preview | G05 | ACTIVE_SOURCE | teaching.read, academic.read | — | 200 JSON |
| PATCH /api/v1/teacher/assignments/:id | G05 | ACTIVE_SOURCE | teaching.update, academic.update | application/json | 200 JSON |
| PATCH /api/v1/teacher/assignments/:id/lifecycle | G05 | ACTIVE_SOURCE | teaching.update, academic.update | application/json | 200 JSON |
| DELETE /api/v1/teacher/assignments/:id | G05 | ACTIVE_SOURCE | teaching.delete, academic.delete | — | 200 JSON |
| PATCH /api/v1/teacher/assignments/:id/recipients/:studentId/excuse | G05 | ACTIVE_SOURCE | teaching.update, academic.update | application/json | 200 JSON |
| POST /api/v1/teacher/assignments/:id/recipients/:studentId/exception | G05 | ACTIVE_SOURCE | teaching.update, academic.update | application/json | 201 JSON |
| GET /api/v1/teacher/assignment-submissions/:id | G05 | ACTIVE_SOURCE | teaching.read, academic.read | — | 200 JSON |
| PATCH /api/v1/teacher/assignment-submissions/:id/grade | G05 | ACTIVE_SOURCE | teaching.update, academic.update | application/json | 200 JSON |
| POST /api/v1/teacher/assignment-submissions/:id/return | G05 | ACTIVE_SOURCE | teaching.update, academic.update | application/json | 200 JSON |
| GET /api/v1/student/assignments | G05 | ACTIVE_SOURCE | learning.read | — | 200 JSON |
| GET /api/v1/student/assignments/history | G05 | ACTIVE_SOURCE | learning.read | — | 200 JSON |
| GET /api/v1/student/assignments/:id/history | G05 | ACTIVE_SOURCE | learning.read | — | 200 JSON |
| GET /api/v1/student/assignments/:id | G05 | ACTIVE_SOURCE | learning.read | — | 200 JSON |
| POST /api/v1/student/assignments/:id/submissions | G05 | ACTIVE_SOURCE | learning.submit | application/json | 201 JSON |
| POST /api/v1/student/assignments/:id/files/upload-url | G05 | ACTIVE_SOURCE | learning.submit | application/json | 201 JSON |
| POST /api/v1/student/assignment-files/:id/confirm | G05 | ACTIVE_SOURCE | learning.submit | — | 201 JSON |
| GET /api/v1/assignment-files/:id/access | G05 | ACTIVE_SOURCE | learning.download, teaching.read, academic.read | — | 200 JSON |
| GET /api/v1/student/calendar | G09 | ACTIVE_SOURCE | learning.read | — | 200 JSON |
| GET /api/v1/course-offerings | G03 | PAUSED_WITH_READINESS_GATES | course_offerings.read | — | 200 JSON |
| GET /api/v1/course-offerings/readiness | G03 | PAUSED_WITH_READINESS_GATES | course_offerings.read | — | 200 JSON |
| GET /api/v1/course-offerings/my-history | G03 | PAUSED_WITH_READINESS_GATES | course_offerings.read | — | 200 JSON |
| GET /api/v1/course-offerings/:id | G03 | PAUSED_WITH_READINESS_GATES | course_offerings.read | — | 200 JSON |
| GET /api/v1/course-offerings/:id/members | G03 | PAUSED_WITH_READINESS_GATES | course_offerings.read | — | 200 JSON |
| POST /api/v1/course-offerings | G03 | PAUSED_WITH_READINESS_GATES | course_offerings.create | application/json | 201 JSON |
| PATCH /api/v1/course-offerings/:id | G03 | PAUSED_WITH_READINESS_GATES | course_offerings.update | application/json | 200 JSON |
| POST /api/v1/course-offerings/:id/teachers | G03 | PAUSED_WITH_READINESS_GATES | course_offerings.assign | application/json | 201 JSON |
| POST /api/v1/course-offerings/:id/primary-teacher | G03 | PAUSED_WITH_READINESS_GATES | course_offerings.assign | application/json | 201 JSON |
| DELETE /api/v1/course-offerings/:id/teachers/:teacherId | G03 | PAUSED_WITH_READINESS_GATES | course_offerings.assign | — | 200 JSON |
| POST /api/v1/course-offerings/:id/students | G03 | PAUSED_WITH_READINESS_GATES | course_offerings.enroll | application/json | 201 JSON |
| DELETE /api/v1/course-offerings/:id/students/:studentId | G03 | PAUSED_WITH_READINESS_GATES | course_offerings.enroll | — | 200 JSON |
| POST /api/v1/course-offerings/:id/open | G03 | PAUSED_WITH_READINESS_GATES | course_offerings.lifecycle | application/json | 201 JSON |
| POST /api/v1/course-offerings/:id/close | G03 | PAUSED_WITH_READINESS_GATES | course_offerings.lifecycle | application/json | 201 JSON |
| POST /api/v1/course-offerings/:id/archive | G03 | PAUSED_WITH_READINESS_GATES | course_offerings.lifecycle | application/json | 201 JSON |
