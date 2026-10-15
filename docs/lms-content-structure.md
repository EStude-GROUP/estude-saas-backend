# LMS content structure

## Analysis and decision (2026-09-29)

Current: SchoolClass + Subject + SubjectTeacherAssignment -> ClassTopic -> LearningMaterial, with reusable materialAssignments. AcademicDataController/Service, teacher class-learning-space/material-library-panel, student-course-pages and mobile learning-api/types consume these contracts. Question Bank uses a separate global Topic model; exams, attendance, gradebooks, dashboards and reports use classId + subjectId. StudyAnalysis reads course PDFs; Study Coach owns separate student materials.

Keep classId + subjectId as the course offering. No Course entity: independent enrollment/templates/co-teaching are not requirements. Expand ClassTopic, add Lesson, add LessonResource (a placement of an optional reusable LearningMaterial or a LINK). Future assessment activities can reference Lesson without turning it into a file container.

## Rules

- New topics, lessons and resource placements start DRAFT. Upload READY is distinct from publication.
- PUBLISHED is visible only within [availableFrom, availableUntil). Both parents must be visible and class/subject/assignment/enrollment must be active and not deleted.
- Unpublish sets DRAFT and keeps publishedAt (ever-published marker). ARCHIVED hides content; restoring to DRAFT is explicit. Neither operation deletes descendants, files or history.
- Delete only soft-deletes never-published drafts, retaining children and files. Ever-published content must be archived. No S3 deletion in course/library delete flows.
- Current subject teacher manages all content of the class+subject, regardless of creator. Creator fields are immutable. Homeroom alone does not authorize editing another subject. Admin can use content endpoints with teaching permissions.
- Ordering uses sortOrder, normalized transactionally on insert/move/batch reorder. Batch reorder requires exactly the current non-deleted sibling IDs; concurrent reorder writes the parent/context revision so MongoDB detects conflicts.
- Signed file URLs already issued remain valid until their expiry; subsequent URL requests recheck the entire chain. Archive does not retroactively revoke a signed URL.

## Compatibility and migration

Legacy topic name/teacherId/materials and legacy material endpoints are preserved. teacherId remains original creator, not owner authorization. New responses add createdBy/status/lessons/resources. topic.materials is a filtered flattened compatibility projection.

Legacy topics without status remain effectively PUBLISHED; only genuinely pre-migration material links are projected into a stable default Lesson named Nội dung. New uploads create explicit DRAFT placements, never a legacy link. Once an explicit placement exists, a legacy link cannot bypass its archived/draft state.

Migration: audit -> EJSON backup -> atomic batch transaction -> default published Lesson + published file placements; original topic/material IDs, S3 keys and legacy links remain. Deterministic IDs and insert-only planning make reruns idempotent. Never run on production automatically. Rollback uses the backup and refuses to overwrite post-migration edits; old links remain throughout. Deploy migration/indexes before starting new production code. Remove legacy fields/endpoints only after all consumers migrate and legacy references count is zero. For a large deployment, split the same plan into bounded batches before running; current development migration is small.

## Out of scope

Assignment/Submission, Progress/Completion, AI generation and copying content. Visibility windows are implemented. Copy/duplicate is FUTURE. Lesson IDs and resource placement IDs provide anchors for later activity/progress/history models.
