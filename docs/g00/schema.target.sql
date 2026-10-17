-- G00 TARGET DESIGN, not an executable application migration. Fresh disposable schema only.

-- Caller must SET LOCAL search_path to a dedicated schema. Never run against live tenant schemas.

-- Sources: schema.prisma + manual index manifests + explicit design decisions in DATA_MODEL.md.

CREATE TABLE "users" (
  "id" uuid NOT NULL PRIMARY KEY,
  "full_name" text NOT NULL,
  "account_name" text NOT NULL,
  "password_hash" text NOT NULL,
  "role" text NOT NULL CHECK ("role" IN ('ADMIN', 'TEACHER', 'STUDENT', 'PARENT')) DEFAULT 'STUDENT',
  "status" text NOT NULL CHECK ("status" IN ('PENDING', 'ACTIVE', 'INACTIVE', 'LOCKED')) DEFAULT 'ACTIVE',
  "avatar_url" text,
  "avatar_key" text,
  "phone_number" text,
  "email" text,
  "gender" text,
  "birthday" date,
  "province_city" text,
  "specific_address" text,
  "cccd" text,
  "degree" text,
  "issue_date" date,
  "join_date" date,
  "course" text,
  "grade" text,
  "keyword" text DEFAULT '',
  "must_change_password" boolean,
  "email_verified_at" timestamptz,
  "first_login_completed_at" timestamptz,
  "last_login_at" timestamptz,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL,
  "updated_by_id" uuid,
  "updated_by_account_name" text,
  "updated_by_at" timestamptz,
  "deleted_at" timestamptz
);

CREATE TABLE "parent_student_links" (
  "id" uuid NOT NULL PRIMARY KEY,
  "parent_id" uuid NOT NULL,
  "student_id" uuid NOT NULL,
  "status" text CHECK ("status" IN ('PENDING', 'ACTIVE', 'REJECTED', 'REVOKED')) DEFAULT 'ACTIVE',
  "relationship_type" text CHECK ("relationship_type" IN ('FATHER', 'MOTHER', 'GUARDIAN', 'OTHER')) DEFAULT 'GUARDIAN',
  "note" text,
  "created_by_id" uuid,
  "approved_by_id" uuid,
  "approved_at" timestamptz,
  "revoked_by_id" uuid,
  "revoked_at" timestamptz,
  "rejected_by_id" uuid,
  "rejected_at" timestamptz,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz
);

CREATE TABLE "parent_student_link_audits" (
  "id" uuid NOT NULL PRIMARY KEY,
  "link_id" uuid NOT NULL,
  "parent_id" uuid NOT NULL,
  "student_id" uuid NOT NULL,
  "action" text NOT NULL CHECK ("action" IN ('CREATED', 'REQUESTED', 'APPROVED', 'REJECTED', 'REVOKED', 'REACTIVATED', 'UPDATED_METADATA')),
  "actor_id" uuid,
  "note" text,
  "created_at" timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE "system_parent_link_settings" (
  "id" uuid NOT NULL PRIMARY KEY,
  "key" text NOT NULL DEFAULT 'default',
  "require_approval" boolean NOT NULL DEFAULT false,
  "updated_by_id" uuid,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL
);

CREATE TABLE "system_account_settings" (
  "id" uuid NOT NULL PRIMARY KEY,
  "key" text NOT NULL DEFAULT 'default',
  "teacher_default_password_hash" text,
  "student_default_password_hash" text,
  "parent_default_password_hash" text,
  "updated_by_id" uuid NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL
);

CREATE TABLE "refresh_sessions" (
  "id" uuid NOT NULL PRIMARY KEY,
  "user_id" uuid NOT NULL,
  "token_hash" text NOT NULL,
  "user_agent" text,
  "ip_address" text,
  "expires_at" timestamptz NOT NULL,
  "revoked_at" timestamptz,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL,
  portal text NOT NULL CHECK (portal IN ('admin','teacher','student','parent')),
  last_used_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE "academic_calendar_state" (
  "id" text NOT NULL PRIMARY KEY,
  "revision" integer NOT NULL DEFAULT 0
);

CREATE TABLE "questions" (
  "id" uuid NOT NULL PRIMARY KEY,
  "teacher_id" uuid,
  "folder_id" uuid,
  "owner_student_id" uuid,
  "origin" text CHECK ("origin" IN ('MANUAL', 'TEACHER_AI', 'STUDY_COACH_AI')) DEFAULT 'MANUAL',
  "subject_id" uuid NOT NULL,
  "subject_name" text NOT NULL,
  "topic_id" uuid,
  "topic_name" text NOT NULL DEFAULT '',
  "content" text NOT NULL,
  "type" text NOT NULL CHECK ("type" IN ('SINGLE_CHOICE', 'MULTIPLE_CHOICE', 'TRUE_FALSE', 'FILL_BLANK', 'ESSAY')),
  "difficulty" text NOT NULL CHECK ("difficulty" IN ('EASY', 'MEDIUM', 'HARD', 'VERY_HARD')),
  "options" jsonb NOT NULL,
  "correct_option_ids" jsonb NOT NULL,
  "default_points" numeric(18,6) NOT NULL DEFAULT 1,
  "explanation" text NOT NULL DEFAULT '',
  "disabled" boolean NOT NULL DEFAULT false,
  "keyword" text DEFAULT '',
  "generated_question_id" uuid,
  "generated_by_ai" boolean,
  "source_material_id" uuid,
  "source" jsonb,
  "source_references" jsonb,
  "concept_ids" text[] NOT NULL,
  "misconception_tag" text,
  "generation_version" integer,
  "generation_job_id" uuid,
  "image_key" text,
  "image_mime_type" text,
  "image_enabled" boolean NOT NULL DEFAULT false,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL,
  "deleted_at" timestamptz,
  payload_schema_version integer NOT NULL DEFAULT 1 CHECK (payload_schema_version > 0)
);

CREATE TABLE "question_folders" (
  "id" uuid NOT NULL PRIMARY KEY,
  "teacher_id" uuid NOT NULL,
  "parent_id" uuid,
  "name" text NOT NULL,
  "name_key" text NOT NULL,
  "depth" integer NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL
);

CREATE TABLE "generated_questions" (
  "id" uuid NOT NULL PRIMARY KEY,
  "teacher_id" uuid NOT NULL,
  "material_id" uuid NOT NULL,
  "subject_id" uuid NOT NULL,
  "subject_name" text NOT NULL,
  "topic_id" uuid NOT NULL,
  "topic_name" text NOT NULL,
  "source_focus" text,
  "content" text NOT NULL,
  "type" text NOT NULL CHECK ("type" IN ('SINGLE_CHOICE', 'MULTIPLE_CHOICE', 'TRUE_FALSE', 'FILL_BLANK', 'ESSAY')),
  "difficulty" text NOT NULL CHECK ("difficulty" IN ('EASY', 'MEDIUM', 'HARD', 'VERY_HARD')),
  "options" jsonb NOT NULL,
  "correct_option_ids" jsonb NOT NULL,
  "default_points" numeric(18,6) NOT NULL DEFAULT 1,
  "explanation" text NOT NULL DEFAULT '',
  "source" jsonb NOT NULL,
  "status" text NOT NULL CHECK ("status" IN ('PENDING', 'APPROVED', 'REJECTED')) DEFAULT 'PENDING',
  "generated_by_ai" boolean NOT NULL DEFAULT true,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL,
  payload_schema_version integer NOT NULL DEFAULT 1 CHECK (payload_schema_version > 0)
);

CREATE TABLE "ai_question_drafts" (
  "_id" uuid NOT NULL PRIMARY KEY,
  "payload" jsonb NOT NULL,
  "version" integer NOT NULL DEFAULT 1,
  "saved_at" timestamptz NOT NULL DEFAULT now(),
  payload_schema_version integer NOT NULL DEFAULT 1 CHECK (payload_schema_version > 0)
);

CREATE TABLE "system_ai_question_settings" (
  "id" uuid NOT NULL PRIMARY KEY,
  "key" text NOT NULL DEFAULT 'default',
  "difficulty_levels" jsonb NOT NULL,
  "max_questions_per_generation" integer NOT NULL DEFAULT 100,
  "updated_by_id" uuid NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL,
  payload_schema_version integer NOT NULL DEFAULT 1 CHECK (payload_schema_version > 0)
);

CREATE TABLE "teacher_ai_question_settings" (
  "id" uuid NOT NULL PRIMARY KEY,
  "teacher_id" uuid NOT NULL,
  "difficulty_levels" jsonb NOT NULL,
  "default_quantity" integer NOT NULL DEFAULT 5,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL,
  payload_schema_version integer NOT NULL DEFAULT 1 CHECK (payload_schema_version > 0)
);

CREATE TABLE "teacher_settings" (
  "id" uuid NOT NULL PRIMARY KEY,
  "teacher_id" uuid NOT NULL,
  "exam_defaults" jsonb NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL,
  payload_schema_version integer NOT NULL DEFAULT 1 CHECK (payload_schema_version > 0)
);

CREATE TABLE "exams" (
  "assessment_purpose" text CHECK ("assessment_purpose" IN ('REGULAR', 'PRACTICE', 'MOCK_MIDTERM', 'MOCK_FINAL', 'LEGACY_REVIEW')),
  "makeup_of_exam_id" uuid,
  "makeup_context" jsonb,
  "id" uuid NOT NULL PRIMARY KEY,
  "course_offering_id" uuid,
  "kind" text CHECK ("kind" IN ('ASSIGNED_EXAM', 'STUDY_COACH')) DEFAULT 'ASSIGNED_EXAM',
  "teacher_id" uuid,
  "owner_student_id" uuid,
  "source_material_id" uuid,
  "title" text NOT NULL,
  "subject_id" uuid,
  "subject_name" text,
  "class_id" uuid,
  "lesson_id" uuid,
  "required_for_completion" boolean NOT NULL DEFAULT true,
  "completion_rule" text NOT NULL CHECK ("completion_rule" IN ('FINALIZED', 'PASSED')) DEFAULT 'FINALIZED',
  "term_id" uuid,
  "class_name" text,
  "topic_name" text NOT NULL DEFAULT '',
  "description" text NOT NULL DEFAULT '',
  "keyword" text DEFAULT '',
  "status" text NOT NULL CHECK ("status" IN ('DRAFT', 'SCHEDULED', 'ONGOING', 'ENDED', 'ARCHIVED')) DEFAULT 'DRAFT',
  "published" boolean NOT NULL DEFAULT false,
  "result_status" text CHECK ("result_status" IN ('UNPUBLISHED', 'PUBLISHED')),
  "result_published_at" timestamptz,
  "result_published_by" uuid,
  "audience_provenance" text CHECK ("audience_provenance" IN ('SNAPSHOT', 'LEGACY_UNKNOWN')),
  "questions" jsonb NOT NULL,
  "question_bank_size" integer,
  "generation_version" integer,
  "total_points" numeric(18,6) NOT NULL DEFAULT 0,
  "settings" jsonb NOT NULL,
  "access_code_hash" text,
  "requires_access_code" boolean NOT NULL DEFAULT false,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL,
  "deleted_at" timestamptz,
  "archived_at" timestamptz,
  payload_schema_version integer NOT NULL DEFAULT 1 CHECK (payload_schema_version > 0)
);

CREATE TABLE "exam_recipients" (
  "id" uuid NOT NULL PRIMARY KEY,
  "exam_id" uuid NOT NULL,
  "student_id" uuid NOT NULL,
  "enrollment_id" uuid,
  "assigned_at" timestamptz NOT NULL DEFAULT now(),
  "learning_override" jsonb,
  "revision" integer NOT NULL DEFAULT 0,
  payload_schema_version integer NOT NULL DEFAULT 1 CHECK (payload_schema_version > 0)
);

CREATE TABLE "attendance_sessions" (
  "id" uuid NOT NULL PRIMARY KEY,
  "course_offering_id" uuid,
  "class_id" uuid NOT NULL,
  "subject_id" uuid NOT NULL,
  "term_id" uuid NOT NULL,
  "session_date" date NOT NULL,
  "slot_key" text NOT NULL,
  "start_time" text,
  "end_time" text,
  "period" text,
  "label" text,
  "status" text NOT NULL CHECK ("status" IN ('DRAFT', 'OPEN', 'FINALIZED')) DEFAULT 'OPEN',
  "legacy" boolean NOT NULL DEFAULT false,
  "created_by" uuid NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL,
  "finalized_at" timestamptz,
  "finalized_by" uuid,
  "reopened_count" integer NOT NULL DEFAULT 0
);

CREATE TABLE "attendance_session_recipients" (
  "id" uuid NOT NULL PRIMARY KEY,
  "session_id" uuid NOT NULL,
  "student_id" uuid NOT NULL,
  "enrollment_id" uuid NOT NULL,
  "student_name" text NOT NULL,
  "student_account" text NOT NULL,
  "assigned_at" timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE "attendance_records" (
  "id" uuid NOT NULL PRIMARY KEY,
  "session_id" uuid,
  "class_id" uuid NOT NULL,
  "subject_id" uuid NOT NULL,
  "teacher_id" uuid NOT NULL,
  "student_id" uuid NOT NULL,
  "session_date" date NOT NULL,
  "status" text NOT NULL CHECK ("status" IN ('NOT_MARKED', 'PRESENT', 'ABSENT', 'LATE', 'EXCUSED', 'LEAVE')),
  "note" text NOT NULL DEFAULT '',
  "marked_by" uuid,
  "marked_at" timestamptz NOT NULL DEFAULT now(),
  "updated_by" uuid,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL
);

CREATE TABLE "attendance_audits" (
  "id" uuid NOT NULL PRIMARY KEY,
  "session_id" uuid NOT NULL,
  "student_id" uuid,
  "action" text NOT NULL CHECK ("action" IN ('MARK_CREATED', 'MARK_UPDATED', 'SESSION_OPENED', 'SESSION_FINALIZED', 'SESSION_REOPENED')),
  "old_status" text CHECK ("old_status" IN ('NOT_MARKED', 'PRESENT', 'ABSENT', 'LATE', 'EXCUSED', 'LEAVE')),
  "new_status" text CHECK ("new_status" IN ('NOT_MARKED', 'PRESENT', 'ABSENT', 'LATE', 'EXCUSED', 'LEAVE')),
  "old_note" text,
  "new_note" text,
  "actor_id" uuid NOT NULL,
  "reason" text NOT NULL DEFAULT '',
  "created_at" timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE "notifications" (
  "id" uuid NOT NULL PRIMARY KEY,
  "sender_id" uuid NOT NULL,
  "sender_name" text NOT NULL,
  "kind" text NOT NULL CHECK ("kind" IN ('CLASS_STUDENTS', 'CLASS_PARENTS', 'SYSTEM')),
  "class_id" uuid,
  "subject_id" uuid,
  "exam_id" uuid,
  "student_id" uuid,
  "action_url" text,
  "target_role" text CHECK ("target_role" IN ('ADMIN', 'TEACHER', 'STUDENT', 'PARENT')),
  "title" text NOT NULL,
  "message" text NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE "notification_recipients" (
  "id" uuid NOT NULL PRIMARY KEY,
  "notification_id" uuid NOT NULL,
  "user_id" uuid NOT NULL,
  "read_at" timestamptz,
  "created_at" timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE "exam_attempts" (
  "id" uuid NOT NULL PRIMARY KEY,
  "exam_id" uuid NOT NULL,
  "student_id" uuid NOT NULL,
  "student_name" text NOT NULL,
  "status" text NOT NULL CHECK ("status" IN ('IN_PROGRESS', 'SUBMITTED')) DEFAULT 'IN_PROGRESS',
  "started_at" timestamptz NOT NULL DEFAULT now(),
  "expires_at" timestamptz,
  "auto_submit_eligible" boolean,
  "submitted_at" timestamptz,
  "answers" jsonb NOT NULL,
  "manual_grades" jsonb,
  "revision" integer DEFAULT 0,
  "question_snapshot" jsonb,
  "question_count" integer,
  "max_score" numeric(18,6),
  "analytics_version" integer DEFAULT 1,
  "score" numeric(18,6),
  "grading_status" text CHECK ("grading_status" IN ('PARTIAL', 'FINALIZED')),
  "finalized_at" timestamptz,
  "finalized_by" uuid,
  "correct_count" integer,
  "duration_seconds" integer,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL,
  payload_schema_version integer NOT NULL DEFAULT 1 CHECK (payload_schema_version > 0)
);

CREATE TABLE "exam_class_analyses" (
  "id" uuid NOT NULL PRIMARY KEY,
  "teacher_id" uuid NOT NULL,
  "status" text NOT NULL,
  "requested_version" text NOT NULL,
  "input" jsonb NOT NULL,
  "result" jsonb,
  "result_version" text,
  "result_snapshot" jsonb,
  "error" text,
  "lease_token" text,
  "lease_expires_at" timestamptz,
  "attempts" integer NOT NULL DEFAULT 0,
  "requested_at" timestamptz NOT NULL DEFAULT now(),
  "started_at" timestamptz,
  "completed_at" timestamptz,
  "updated_at" timestamptz NOT NULL,
  payload_schema_version integer NOT NULL DEFAULT 1 CHECK (payload_schema_version > 0)
);

CREATE TABLE "subject_support_report_caches" (
  "id" uuid NOT NULL PRIMARY KEY,
  "anchor_exam_id" uuid NOT NULL,
  "teacher_id" uuid NOT NULL,
  "class_id" uuid NOT NULL,
  "subject_id" uuid NOT NULL,
  "version" text NOT NULL,
  "report" jsonb NOT NULL,
  "generated_at" timestamptz NOT NULL,
  "refresh_after" timestamptz NOT NULL,
  "expires_at" timestamptz NOT NULL,
  "lease_token" text,
  "lease_expires_at" timestamptz,
  "last_error" text,
  "updated_at" timestamptz NOT NULL,
  payload_schema_version integer NOT NULL DEFAULT 1 CHECK (payload_schema_version > 0)
);

CREATE TABLE "exam_student_teacher_reviews" (
  "published_comment" text,
  "id" uuid NOT NULL PRIMARY KEY,
  "exam_id" uuid NOT NULL,
  "student_id" uuid NOT NULL,
  "teacher_id" uuid NOT NULL,
  "comment" text NOT NULL,
  "status" text NOT NULL CHECK ("status" IN ('DRAFT', 'PUBLISHED')) DEFAULT 'DRAFT',
  "published_at" timestamptz,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL
);

CREATE TABLE "study_analyses" (
  "id" uuid NOT NULL PRIMARY KEY,
  "attempt_id" uuid,
  "exam_id" uuid,
  "student_id" uuid NOT NULL,
  "class_id" uuid,
  "subject_id" uuid,
  "report" jsonb NOT NULL,
  "activity_review" jsonb,
  "scope_type" text CHECK ("scope_type" IN ('EXAM_ATTEMPT', 'DOCUMENT', 'STUDENT')) DEFAULT 'EXAM_ATTEMPT',
  "document_id" uuid,
  "analytics_version" integer DEFAULT 1,
  "input_hash" text,
  "insight_status" text CHECK ("insight_status" IN ('PENDING', 'PROCESSING', 'COMPLETED', 'FAILED', 'CANCELLED')),
  "provider" text,
  "model" text,
  "prompt_version" text,
  "schema_version" text,
  "language" text,
  "error_code" text,
  "retryable" boolean DEFAULT false,
  "usage" jsonb,
  "latency_ms" integer,
  "generated_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL,
  payload_schema_version integer NOT NULL DEFAULT 1 CHECK (payload_schema_version > 0)
);

CREATE TABLE "study_practice_sets" (
  "id" uuid NOT NULL PRIMARY KEY,
  "analysis_id" uuid NOT NULL,
  "student_id" uuid NOT NULL,
  "questions" jsonb NOT NULL,
  "answers" jsonb NOT NULL,
  "status" text NOT NULL CHECK ("status" IN ('READY', 'SUBMITTED')) DEFAULT 'READY',
  "score" numeric(18,6),
  "correct_count" integer,
  "submitted_at" timestamptz,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL,
  "active_attempt_id" uuid,
  "attempt_storage_version" integer,
  payload_schema_version integer NOT NULL DEFAULT 1 CHECK (payload_schema_version > 0)
);

CREATE TABLE "learning_objectives" (
  "id" uuid NOT NULL PRIMARY KEY,
  "class_id" uuid NOT NULL,
  "subject_id" uuid NOT NULL,
  "topic_id" uuid,
  "key" text NOT NULL,
  "title" text NOT NULL,
  "granularity" text NOT NULL,
  "version" integer NOT NULL DEFAULT 1,
  "created_at" timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE "study_practice_attempts" (
  "id" uuid NOT NULL PRIMARY KEY,
  "practice_set_id" uuid NOT NULL,
  "student_id" uuid NOT NULL,
  "attempt_number" integer NOT NULL,
  "status" text NOT NULL CHECK ("status" IN ('READY', 'SUBMITTED')) DEFAULT 'READY',
  "question_snapshot" jsonb NOT NULL,
  "snapshot_version" text NOT NULL,
  "grading_version" text NOT NULL,
  "answers" jsonb NOT NULL,
  "hint_question_ids" text[] NOT NULL,
  "assistance" text NOT NULL DEFAULT 'UNKNOWN',
  "mode" text NOT NULL DEFAULT 'UNSPECIFIED',
  "practice_type" text,
  "legacy" boolean NOT NULL DEFAULT false,
  "score" numeric(18,6),
  "correct_count" integer,
  "started_at" timestamptz,
  "submitted_at" timestamptz,
  "duration_seconds" integer,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  payload_schema_version integer NOT NULL DEFAULT 1 CHECK (payload_schema_version > 0)
);

CREATE TABLE "study_material_views" (
  "id" uuid NOT NULL PRIMARY KEY,
  "analysis_id" uuid NOT NULL,
  "student_id" uuid NOT NULL,
  "material_id" uuid NOT NULL,
  "material_name" text NOT NULL,
  "opened_at" timestamptz NOT NULL DEFAULT now(),
  "last_active_at" timestamptz NOT NULL DEFAULT now(),
  "closed_at" timestamptz,
  "paused" boolean NOT NULL DEFAULT false,
  "active_seconds" integer NOT NULL DEFAULT 0
);

CREATE TABLE "assessment_evidence" (
  "id" uuid NOT NULL PRIMARY KEY,
  "student_id" uuid NOT NULL,
  "class_id" uuid NOT NULL,
  "subject_id" uuid NOT NULL,
  "objective_id" uuid NOT NULL,
  "exam_id" uuid NOT NULL,
  "source_attempt_id" uuid NOT NULL,
  "practice_set_id" uuid,
  "source" text NOT NULL,
  "source_title" text NOT NULL,
  "version" text NOT NULL,
  "snapshot_origin" text NOT NULL,
  "grading_version" text NOT NULL,
  "grading_status" text NOT NULL,
  "assistance" text NOT NULL,
  "question_snapshot" jsonb NOT NULL,
  "answers" jsonb NOT NULL,
  "total_questions" integer NOT NULL,
  "scorable_count" integer NOT NULL,
  "correct_count" integer NOT NULL,
  "accuracy" double precision,
  "points_earned" numeric(18,6) NOT NULL,
  "points_possible" numeric(18,6) NOT NULL,
  "observed_at" timestamptz NOT NULL,
  "captured_at" timestamptz NOT NULL DEFAULT now(),
  payload_schema_version integer NOT NULL DEFAULT 1 CHECK (payload_schema_version > 0)
);

CREATE TABLE "baseline_selections" (
  "id" uuid NOT NULL PRIMARY KEY,
  "student_id" uuid NOT NULL,
  "objective_id" uuid NOT NULL,
  "evidence_id" uuid NOT NULL,
  "teacher_id" uuid NOT NULL,
  "reason" text NOT NULL,
  "version" integer NOT NULL,
  "selected_at" timestamptz NOT NULL
);

CREATE TABLE "baseline_selection_history" (
  "id" uuid NOT NULL PRIMARY KEY,
  "selection_id" uuid NOT NULL,
  "evidence_id" uuid NOT NULL,
  "teacher_id" uuid NOT NULL,
  "reason" text NOT NULL,
  "version" integer NOT NULL,
  "selected_at" timestamptz NOT NULL
);

CREATE TABLE "study_ai_feedback" (
  "id" uuid NOT NULL PRIMARY KEY,
  "analysis_id" uuid NOT NULL,
  "target_key" text NOT NULL,
  "reporter_id" uuid NOT NULL,
  "reason" text NOT NULL,
  "comment" text NOT NULL DEFAULT '',
  "created_at" timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE "study_ai_reviews" (
  "id" uuid NOT NULL PRIMARY KEY,
  "analysis_id" uuid NOT NULL,
  "target_key" text NOT NULL,
  "teacher_id" uuid NOT NULL,
  "original_text" text NOT NULL,
  "effective_text" text,
  "decision" text NOT NULL,
  "reason" text NOT NULL,
  "version" integer NOT NULL,
  "reviewed_at" timestamptz NOT NULL
);

CREATE TABLE "study_ai_review_history" (
  "id" uuid NOT NULL PRIMARY KEY,
  "review_id" uuid NOT NULL,
  "teacher_id" uuid NOT NULL,
  "original_text" text NOT NULL,
  "effective_text" text,
  "decision" text NOT NULL,
  "reason" text NOT NULL,
  "version" integer NOT NULL,
  "reviewed_at" timestamptz NOT NULL
);

CREATE TABLE "learning_plans" (
  "id" uuid NOT NULL PRIMARY KEY,
  "cohort_id" uuid NOT NULL,
  "exam_id" uuid NOT NULL,
  "student_id" uuid NOT NULL,
  "teacher_id" uuid NOT NULL,
  "class_id" uuid NOT NULL,
  "subject_id" uuid NOT NULL,
  "objective_id" uuid NOT NULL,
  "baseline_evidence_id" uuid,
  "title" text NOT NULL,
  "summary" text NOT NULL,
  "success_criteria" text NOT NULL,
  "target_accuracy_percent" double precision,
  "status" text NOT NULL DEFAULT 'DRAFT',
  "version" integer NOT NULL DEFAULT 1,
  "due_at" timestamptz,
  "approved_at" timestamptz,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL
);

CREATE TABLE "learning_reassessments" (
  "id" uuid NOT NULL PRIMARY KEY,
  "plan_id" uuid NOT NULL,
  "phase" text NOT NULL,
  "exam_id" uuid NOT NULL,
  "teacher_id" uuid NOT NULL,
  "minimum_questions" integer NOT NULL,
  "equivalence_rationale" text NOT NULL,
  "equivalence_confirmed" boolean,
  "assigned_at" timestamptz NOT NULL,
  "scheduled_for" timestamptz,
  "due_at" timestamptz,
  "evidence_id" uuid,
  "decision" text,
  "decision_reason" text,
  "computed_status" text,
  "commentary" text,
  "commentary_source" text,
  "reviewed_at" timestamptz,
  "version" integer NOT NULL DEFAULT 1,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL
);

CREATE TABLE "learning_reassessment_history" (
  "id" uuid NOT NULL PRIMARY KEY,
  "reassessment_id" uuid NOT NULL,
  "teacher_id" uuid NOT NULL,
  "version" integer NOT NULL,
  "snapshot" jsonb NOT NULL,
  "reason" text NOT NULL,
  "changed_at" timestamptz NOT NULL DEFAULT now(),
  payload_schema_version integer NOT NULL DEFAULT 1 CHECK (payload_schema_version > 0)
);

CREATE TABLE "learning_plan_history" (
  "id" uuid NOT NULL PRIMARY KEY,
  "plan_id" uuid NOT NULL,
  "teacher_id" uuid NOT NULL,
  "version" integer NOT NULL,
  "snapshot" jsonb NOT NULL,
  "reason" text NOT NULL,
  "changed_at" timestamptz NOT NULL DEFAULT now(),
  payload_schema_version integer NOT NULL DEFAULT 1 CHECK (payload_schema_version > 0)
);

CREATE TABLE "learning_tasks" (
  "id" uuid NOT NULL PRIMARY KEY,
  "plan_id" uuid NOT NULL,
  "order" integer NOT NULL,
  "kind" text NOT NULL,
  "title" text NOT NULL,
  "description" text NOT NULL,
  "material_id" uuid,
  "practice_set_id" uuid,
  "action_url" text,
  "due_at" timestamptz,
  "status" text NOT NULL DEFAULT 'DRAFT',
  "version" integer NOT NULL DEFAULT 1,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL
);

CREATE TABLE "learning_task_history" (
  "id" uuid NOT NULL PRIMARY KEY,
  "task_id" uuid NOT NULL,
  "teacher_id" uuid NOT NULL,
  "version" integer NOT NULL,
  "snapshot" jsonb NOT NULL,
  "reason" text NOT NULL,
  "changed_at" timestamptz NOT NULL DEFAULT now(),
  payload_schema_version integer NOT NULL DEFAULT 1 CHECK (payload_schema_version > 0)
);

CREATE TABLE "task_progress" (
  "id" uuid NOT NULL PRIMARY KEY,
  "task_id" uuid NOT NULL,
  "plan_id" uuid NOT NULL,
  "student_id" uuid NOT NULL,
  "practice_set_id" uuid,
  "status" text NOT NULL DEFAULT 'NOT_STARTED',
  "difficulty_note" text,
  "started_at" timestamptz,
  "completed_at" timestamptz,
  "source_attempt_id" uuid,
  "updated_at" timestamptz NOT NULL
);

CREATE TABLE "learning_support_requests" (
  "id" uuid NOT NULL PRIMARY KEY,
  "plan_id" uuid NOT NULL,
  "task_id" uuid NOT NULL,
  "student_id" uuid NOT NULL,
  "teacher_id" uuid NOT NULL,
  "status" text NOT NULL CHECK ("status" IN ('OPEN', 'IN_PROGRESS', 'RESOLVED')) DEFAULT 'OPEN',
  "teacher_read_at" timestamptz,
  "student_read_at" timestamptz,
  "resolved_at" timestamptz,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL
);

CREATE TABLE "learning_support_messages" (
  "id" uuid NOT NULL PRIMARY KEY,
  "request_id" uuid NOT NULL,
  "author_id" uuid NOT NULL,
  "author_role" text NOT NULL CHECK ("author_role" IN ('STUDENT', 'TEACHER')),
  "content" text NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE "academic_years" (
  "date_boundary_mode" text,
  "id" uuid NOT NULL PRIMARY KEY,
  "name" text NOT NULL,
  "starts_at" timestamptz NOT NULL,
  "ends_at" timestamptz NOT NULL,
  "status" text NOT NULL CHECK ("status" IN ('UPCOMING', 'ACTIVE', 'COMPLETED')) DEFAULT 'UPCOMING',
  "is_active" boolean NOT NULL DEFAULT false,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL,
  "deleted_at" timestamptz
);

CREATE TABLE "terms" (
  "date_boundary_mode" text,
  "id" uuid NOT NULL PRIMARY KEY,
  "academic_year_id" uuid NOT NULL,
  "name" text NOT NULL,
  "starts_at" timestamptz NOT NULL,
  "ends_at" timestamptz NOT NULL,
  "display_order" integer NOT NULL DEFAULT 1,
  "grade_revision" integer NOT NULL DEFAULT 0,
  "status" text NOT NULL CHECK ("status" IN ('UPCOMING', 'ACTIVE', 'COMPLETED', 'LOCKED')) DEFAULT 'UPCOMING',
  "is_active" boolean NOT NULL DEFAULT false,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL,
  "deleted_at" timestamptz
);

CREATE TABLE "gradebooks" (
  "result_mode" text,
  "policy_version" integer,
  "id" uuid NOT NULL PRIMARY KEY,
  "course_offering_id" uuid,
  "class_id" uuid NOT NULL,
  "subject_id" uuid NOT NULL,
  "term_id" uuid NOT NULL,
  "assessment_mode" text NOT NULL,
  "annual_periods" integer NOT NULL,
  "specialized" boolean NOT NULL DEFAULT false,
  "revision" integer NOT NULL DEFAULT 1,
  "updated_by_id" uuid NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL
);

CREATE TABLE "grade_items" (
  "assessment_purpose" text CHECK ("assessment_purpose" IN ('REGULAR', 'PRACTICE', 'MOCK_MIDTERM', 'MOCK_FINAL', 'LEGACY_REVIEW')),
  "attempt_policy" text,
  "policy_version" integer,
  "id" uuid NOT NULL PRIMARY KEY,
  "course_offering_id" uuid,
  "gradebook_id" uuid,
  "class_id" uuid NOT NULL,
  "subject_id" uuid NOT NULL,
  "academic_year_id" uuid NOT NULL,
  "term_id" uuid NOT NULL,
  "source_type" text NOT NULL CHECK ("source_type" IN ('ASSIGNMENT', 'EXAM', 'MANUAL', 'LEGACY')),
  "source_id" uuid,
  "source_key" text NOT NULL,
  "title" text NOT NULL,
  "max_score" numeric(18,6) NOT NULL,
  "status" text NOT NULL CHECK ("status" IN ('PENDING_GRADEBOOK_CONFIGURATION', 'ACTIVE', 'ARCHIVED')) DEFAULT 'ACTIVE',
  "created_by_id" uuid NOT NULL,
  "published_at" timestamptz,
  "revision" integer NOT NULL DEFAULT 0,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL
);

CREATE TABLE "grade_slot_mappings" (
  "id" uuid NOT NULL PRIMARY KEY,
  "gradebook_id" uuid NOT NULL,
  "grade_item_id" uuid NOT NULL,
  "slot_key" text NOT NULL,
  "mapped_by_id" uuid NOT NULL,
  "mapped_at" timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE "gradebook_student_comments" (
  "id" uuid NOT NULL PRIMARY KEY,
  "gradebook_id" uuid NOT NULL,
  "student_id" uuid NOT NULL,
  "comment" text NOT NULL DEFAULT '',
  "updated_by_id" uuid NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL
);

CREATE TABLE "student_grades" (
  "feedback" text,
  "published_feedback" text,
  "id" uuid NOT NULL PRIMARY KEY,
  "grade_item_id" uuid NOT NULL,
  "student_id" uuid NOT NULL,
  "evaluation_status" text NOT NULL CHECK ("evaluation_status" IN ('NOT_GRADED', 'GRADED', 'MISSING', 'EXCUSED')) DEFAULT 'NOT_GRADED',
  "publication_status" text NOT NULL CHECK ("publication_status" IN ('DRAFT', 'PUBLISHED')) DEFAULT 'DRAFT',
  "raw_score" numeric(18,6),
  "assessment_value" text,
  "max_score_snapshot" numeric(18,6) NOT NULL,
  "source_attempt_id" uuid,
  "graded_by_id" uuid,
  "graded_at" timestamptz,
  "published_raw_score" numeric(18,6),
  "published_assessment_value" text,
  "published_evaluation_status" text CHECK ("published_evaluation_status" IN ('NOT_GRADED', 'GRADED', 'MISSING', 'EXCUSED')),
  "published_source_attempt_id" uuid,
  "published_by_id" uuid,
  "published_at" timestamptz,
  "revision" integer NOT NULL DEFAULT 0,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL
);

CREATE TABLE "student_grade_records" (
  "id" uuid NOT NULL PRIMARY KEY,
  "gradebook_id" uuid NOT NULL,
  "student_id" uuid NOT NULL,
  "marks" jsonb NOT NULL,
  "comment" text NOT NULL DEFAULT '',
  "updated_by_id" uuid NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL,
  payload_schema_version integer NOT NULL DEFAULT 1 CHECK (payload_schema_version > 0)
);

CREATE TABLE "grade_record_audits" (
  "id" uuid NOT NULL PRIMARY KEY,
  "gradebook_id" uuid,
  "assignment_id" uuid,
  "submission_id" uuid,
  "grade_item_id" uuid,
  "student_grade_id" uuid,
  "exam_id" uuid,
  "exam_attempt_id" uuid,
  "source_type" text,
  "action" text,
  "reason" text,
  "student_id" uuid,
  "actor_id" uuid,
  "actor_kind" text,
  "before" jsonb NOT NULL,
  "after" jsonb NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  payload_schema_version integer NOT NULL DEFAULT 1 CHECK (payload_schema_version > 0)
);

CREATE TABLE "subjects" (
  "id" uuid NOT NULL PRIMARY KEY,
  "code" text NOT NULL,
  "name" text NOT NULL,
  "vietnamese_name" text,
  "description" text NOT NULL DEFAULT '',
  "keyword" text DEFAULT '',
  "is_active" boolean NOT NULL DEFAULT true,
  "created_by_id" uuid,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL,
  "deleted_at" timestamptz
);

CREATE TABLE "grade_components" (
  "id" uuid NOT NULL PRIMARY KEY,
  "subject_id" uuid NOT NULL,
  "code" text NOT NULL,
  "name" text NOT NULL,
  "required_columns" integer NOT NULL DEFAULT 1,
  "weight" numeric(18,6) NOT NULL,
  "teacher_can_configure_calculation" boolean NOT NULL DEFAULT false,
  "sort_order" integer NOT NULL DEFAULT 0,
  "is_active" boolean NOT NULL DEFAULT true,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL,
  "deleted_at" timestamptz
);

CREATE TABLE "school_classes" (
  "id" uuid NOT NULL PRIMARY KEY,
  "course_roster_revision" integer NOT NULL DEFAULT 0,
  "academic_year_id" uuid NOT NULL,
  "code" text NOT NULL,
  "name" text NOT NULL,
  "keyword" text DEFAULT '',
  "is_active" boolean NOT NULL DEFAULT true,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL,
  "deleted_at" timestamptz
);

CREATE TABLE "class_teacher_assignments" (
  "id" uuid NOT NULL PRIMARY KEY,
  "class_id" uuid NOT NULL,
  "teacher_id" uuid NOT NULL,
  "is_active" boolean NOT NULL DEFAULT true,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL,
  "deleted_at" timestamptz
);

CREATE TABLE "class_student_enrollments" (
  "id" uuid NOT NULL PRIMARY KEY,
  "class_id" uuid NOT NULL,
  "student_id" uuid NOT NULL,
  "is_active" boolean NOT NULL DEFAULT true,
  "joined_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL,
  "deleted_at" timestamptz,
  left_at timestamptz
);

CREATE TABLE "class_chat_messages" (
  "id" uuid NOT NULL PRIMARY KEY,
  "class_id" uuid NOT NULL,
  "sender_id" uuid NOT NULL,
  "content" text NOT NULL DEFAULT '',
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL,
  "deleted_at" timestamptz,
  client_message_id text
);

CREATE TABLE "class_chat_attachments" (
  "id" uuid NOT NULL PRIMARY KEY,
  "message_id" uuid NOT NULL,
  "original_name" text NOT NULL,
  "s3_key" text NOT NULL,
  "mime_type" text NOT NULL,
  "size" integer NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE "subject_teacher_assignments" (
  "id" uuid NOT NULL PRIMARY KEY,
  "class_id" uuid NOT NULL,
  "subject_id" uuid NOT NULL,
  "teacher_id" uuid NOT NULL,
  "keyword" text DEFAULT '',
  "is_active" boolean NOT NULL DEFAULT true,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL,
  "deleted_at" timestamptz
);

CREATE TABLE "course_offerings" (
  "id" uuid NOT NULL PRIMARY KEY,
  "academic_year_id" uuid NOT NULL,
  "term_id" uuid NOT NULL,
  "primary_class_id" uuid NOT NULL,
  "subject_id" uuid NOT NULL,
  "section_key" text NOT NULL DEFAULT 'MAIN',
  "display_name_override" text,
  "enrollment_mode" text NOT NULL CHECK ("enrollment_mode" IN ('CLASS_ROSTER', 'MANUAL')),
  "status" text NOT NULL CHECK ("status" IN ('DRAFT', 'OPEN', 'CLOSED', 'ARCHIVED')) DEFAULT 'DRAFT',
  "revision" integer NOT NULL DEFAULT 0,
  "created_by_id" uuid NOT NULL,
  "opened_at" timestamptz,
  "closed_at" timestamptz,
  "archived_at" timestamptz,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL
);

CREATE TABLE "course_teacher_assignments" (
  "id" uuid NOT NULL PRIMARY KEY,
  "course_offering_id" uuid NOT NULL,
  "teacher_id" uuid NOT NULL,
  "role" text NOT NULL CHECK ("role" IN ('PRIMARY_TEACHER', 'CO_TEACHER')),
  "effective_from" timestamptz NOT NULL DEFAULT now(),
  "effective_to" timestamptz,
  "assigned_by_id" uuid NOT NULL,
  "ended_by_id" uuid,
  "created_at" timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE "course_enrollments" (
  "id" uuid NOT NULL PRIMARY KEY,
  "course_offering_id" uuid NOT NULL,
  "student_id" uuid NOT NULL,
  "status" text NOT NULL CHECK ("status" IN ('ACTIVE', 'WITHDRAWN')) DEFAULT 'ACTIVE',
  "enrolled_at" timestamptz NOT NULL DEFAULT now(),
  "withdrawn_at" timestamptz,
  "enrollment_source" text NOT NULL CHECK ("enrollment_source" IN ('CLASS_ROSTER', 'MANUAL')),
  "source_class_enrollment_id" uuid,
  "assigned_by_id" uuid,
  "withdrawn_by_id" uuid
);

CREATE TABLE "course_offering_audits" (
  "id" uuid NOT NULL PRIMARY KEY,
  "course_offering_id" uuid NOT NULL,
  "action" text NOT NULL,
  "actor_id" uuid NOT NULL,
  "reason" text,
  "before" jsonb,
  "after" jsonb,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  payload_schema_version integer NOT NULL DEFAULT 1 CHECK (payload_schema_version > 0)
);

CREATE TABLE "topics" (
  "id" uuid NOT NULL PRIMARY KEY,
  "subject_id" uuid NOT NULL,
  "name" text NOT NULL,
  "description" text NOT NULL DEFAULT '',
  "keyword" text DEFAULT '',
  "is_active" boolean NOT NULL DEFAULT true,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL
);

CREATE TABLE "class_topics" (
  "id" uuid NOT NULL PRIMARY KEY,
  "course_offering_id" uuid,
  "class_id" uuid NOT NULL,
  "subject_id" uuid NOT NULL,
  "teacher_id" uuid NOT NULL,
  "name" text NOT NULL,
  "description" text NOT NULL DEFAULT '',
  "keyword" text DEFAULT '',
  "sort_order" integer NOT NULL DEFAULT 0,
  "status" text CHECK ("status" IN ('DRAFT', 'PUBLISHED', 'ARCHIVED')),
  "published_at" timestamptz,
  "available_from" timestamptz,
  "available_until" timestamptz,
  "content_revision" integer DEFAULT 0,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL,
  "deleted_at" timestamptz
);

CREATE TABLE "lessons" (
  "id" uuid NOT NULL PRIMARY KEY,
  "topic_id" uuid NOT NULL,
  "title" text NOT NULL,
  "description" text NOT NULL DEFAULT '',
  "content" text NOT NULL DEFAULT '',
  "sort_order" integer NOT NULL DEFAULT 0,
  "status" text NOT NULL CHECK ("status" IN ('DRAFT', 'PUBLISHED', 'ARCHIVED')) DEFAULT 'DRAFT',
  "published_at" timestamptz,
  "available_from" timestamptz,
  "available_until" timestamptz,
  "created_by" uuid NOT NULL,
  "revision" integer NOT NULL DEFAULT 0,
  "requirement_revision" integer NOT NULL DEFAULT 1,
  "required_for_completion" boolean NOT NULL DEFAULT true,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL,
  "deleted_at" timestamptz
);

CREATE TABLE "lms_assignments" (
  "assessment_purpose" text CHECK ("assessment_purpose" IN ('REGULAR', 'PRACTICE', 'MOCK_MIDTERM', 'MOCK_FINAL', 'LEGACY_REVIEW')),
  "id" uuid NOT NULL PRIMARY KEY,
  "course_offering_id" uuid,
  "lesson_id" uuid NOT NULL,
  "term_id" uuid NOT NULL,
  "title" text NOT NULL,
  "description" text NOT NULL DEFAULT '',
  "instructions" text NOT NULL DEFAULT '',
  "status" text NOT NULL CHECK ("status" IN ('DRAFT', 'PUBLISHED', 'ARCHIVED')) DEFAULT 'DRAFT',
  "required_for_completion" boolean NOT NULL DEFAULT true,
  "completion_rule" text NOT NULL CHECK ("completion_rule" IN ('SUBMITTED', 'GRADED', 'PASSED')) DEFAULT 'SUBMITTED',
  "passing_score" numeric(18,6),
  "submission_type" text NOT NULL CHECK ("submission_type" IN ('TEXT', 'FILE', 'TEXT_AND_FILE')) DEFAULT 'TEXT_AND_FILE',
  "max_score" numeric(18,6) NOT NULL DEFAULT 10,
  "available_from" timestamptz,
  "due_at" timestamptz,
  "cutoff_at" timestamptz,
  "allow_late_submission" boolean NOT NULL DEFAULT false,
  "allow_resubmit" boolean NOT NULL DEFAULT false,
  "max_attempts" integer DEFAULT 1,
  "created_by" uuid NOT NULL,
  "published_at" timestamptz,
  "published_snapshot" jsonb,
  "revision" integer NOT NULL DEFAULT 0,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL,
  "deleted_at" timestamptz,
  payload_schema_version integer NOT NULL DEFAULT 1 CHECK (payload_schema_version > 0)
);

CREATE TABLE "assignment_recipients" (
  "id" uuid NOT NULL PRIMARY KEY,
  "assignment_id" uuid NOT NULL,
  "student_id" uuid NOT NULL,
  "enrollment_id" uuid NOT NULL,
  "student_name" text NOT NULL,
  "student_account" text NOT NULL,
  "assigned_at" timestamptz NOT NULL DEFAULT now(),
  "last_attempt_number" integer NOT NULL DEFAULT 0,
  "excused_at" timestamptz,
  "excused_by" uuid,
  "excuse_reason" text NOT NULL DEFAULT '',
  "revision" integer NOT NULL DEFAULT 0,
  "learning_override" jsonb,
  payload_schema_version integer NOT NULL DEFAULT 1 CHECK (payload_schema_version > 0)
);

CREATE TABLE "assignment_submissions" (
  "id" uuid NOT NULL PRIMARY KEY,
  "assignment_id" uuid NOT NULL,
  "student_id" uuid NOT NULL,
  "attempt_number" integer NOT NULL,
  "idempotency_key" text NOT NULL,
  "payload_hash" text NOT NULL,
  "status" text NOT NULL CHECK ("status" IN ('WAITING_FOR_GRADING', 'GRADED_DRAFT', 'RETURNED')) DEFAULT 'WAITING_FOR_GRADING',
  "submitted_at" timestamptz NOT NULL,
  "is_late" boolean NOT NULL,
  "text_content" text NOT NULL DEFAULT '',
  "max_score" numeric(18,6) NOT NULL,
  "assignment_snapshot" jsonb NOT NULL,
  "score" numeric(18,6),
  "feedback" text NOT NULL DEFAULT '',
  "graded_by" uuid,
  "graded_at" timestamptz,
  "returned_score" numeric(18,6),
  "returned_feedback" text,
  "returned_by" uuid,
  "returned_at" timestamptz,
  "revision" integer NOT NULL DEFAULT 0,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL,
  payload_schema_version integer NOT NULL DEFAULT 1 CHECK (payload_schema_version > 0)
);

CREATE TABLE "submission_files" (
  "id" uuid NOT NULL PRIMARY KEY,
  "assignment_id" uuid NOT NULL,
  "student_id" uuid NOT NULL,
  "submission_id" uuid,
  "original_name" text NOT NULL,
  "mime_type" text NOT NULL,
  "size" integer NOT NULL,
  "upload_key" text NOT NULL,
  "sealed_key" text,
  "sha256" text,
  "status" text NOT NULL CHECK ("status" IN ('PENDING', 'READY')) DEFAULT 'PENDING',
  "confirmed_at" timestamptz,
  "revision" integer NOT NULL DEFAULT 0,
  "created_at" timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE "lesson_resources" (
  "id" uuid NOT NULL PRIMARY KEY,
  "lesson_id" uuid NOT NULL,
  "material_id" uuid,
  "title" text NOT NULL,
  "description" text DEFAULT '',
  "type" text NOT NULL CHECK ("type" IN ('FILE', 'PDF', 'DOCUMENT', 'IMAGE', 'VIDEO', 'AUDIO', 'LINK')) DEFAULT 'FILE',
  "link_url" text,
  "sort_order" integer NOT NULL DEFAULT 0,
  "status" text NOT NULL CHECK ("status" IN ('DRAFT', 'PUBLISHED', 'ARCHIVED')) DEFAULT 'DRAFT',
  "required_for_completion" boolean NOT NULL DEFAULT true,
  "published_at" timestamptz,
  "available_from" timestamptz,
  "available_until" timestamptz,
  "created_by" uuid NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL,
  "deleted_at" timestamptz
);

CREATE TABLE "student_resource_progress" (
  "id" uuid NOT NULL PRIMARY KEY,
  "student_id" uuid NOT NULL,
  "resource_id" uuid NOT NULL,
  "first_viewed_at" timestamptz NOT NULL DEFAULT now(),
  "last_viewed_at" timestamptz NOT NULL DEFAULT now(),
  "completed_at" timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE "student_lesson_completions" (
  "id" uuid NOT NULL PRIMARY KEY,
  "student_id" uuid NOT NULL,
  "lesson_id" uuid NOT NULL,
  "requirement_revision" integer NOT NULL,
  "requirement_snapshot" jsonb NOT NULL,
  "completed_at" timestamptz NOT NULL DEFAULT now(),
  payload_schema_version integer NOT NULL DEFAULT 1 CHECK (payload_schema_version > 0)
);

CREATE TABLE "learning_materials" (
  "id" uuid NOT NULL PRIMARY KEY,
  "topic_id" uuid,
  "teacher_id" uuid,
  "owner_id" uuid,
  "owner_role" text CHECK ("owner_role" IN ('ADMIN', 'TEACHER', 'STUDENT', 'PARENT')),
  "purpose" text CHECK ("purpose" IN ('COURSE_MATERIAL', 'STUDY_COACH')) DEFAULT 'COURSE_MATERIAL',
  "subject_id" uuid,
  "original_name" text NOT NULL,
  "s3_key" text NOT NULL,
  "mime_type" text NOT NULL,
  "keyword" text DEFAULT '',
  "size" integer NOT NULL,
  "status" text NOT NULL CHECK ("status" IN ('PENDING', 'READY')) DEFAULT 'PENDING',
  "processing_status" text CHECK ("processing_status" IN ('PENDING', 'PROCESSING', 'COMPLETED', 'FAILED', 'CANCELLED')),
  "processing_error_code" text,
  "content_hash" text,
  "page_count" integer,
  "content_version" integer DEFAULT 1,
  "processed_at" timestamptz,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL,
  "deleted_at" timestamptz
);

CREATE TABLE "learning_material_chunks" (
  "id" uuid NOT NULL PRIMARY KEY,
  "learning_material_id" uuid NOT NULL,
  "teacher_id" uuid NOT NULL,
  "document_name" text NOT NULL,
  "content" text NOT NULL,
  "page" integer NOT NULL,
  "chunk_index" integer NOT NULL,
  "embedding" double precision[] NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL
);

CREATE TABLE "learning_material_assignments" (
  "id" uuid NOT NULL PRIMARY KEY,
  "material_id" uuid NOT NULL,
  "topic_id" uuid NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE "knowledge_maps" (
  "id" uuid NOT NULL PRIMARY KEY,
  "document_id" uuid NOT NULL,
  "version" integer NOT NULL,
  "title" text NOT NULL DEFAULT '',
  "summary" text NOT NULL DEFAULT '',
  "content_hash" text,
  "status" text NOT NULL CHECK ("status" IN ('PENDING', 'PROCESSING', 'COMPLETED', 'FAILED', 'CANCELLED')) DEFAULT 'PENDING',
  "generation_job_id" uuid,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL
);

CREATE TABLE "knowledge_topics" (
  "id" uuid NOT NULL PRIMARY KEY,
  "knowledge_map_id" uuid NOT NULL,
  "document_id" uuid NOT NULL,
  "generation_job_id" uuid,
  "version" integer NOT NULL DEFAULT 1,
  "stable_key" text NOT NULL,
  "canonical_topic_id" uuid,
  "parent_topic_id" uuid,
  "name" text NOT NULL,
  "summary" text NOT NULL DEFAULT '',
  "order" integer NOT NULL DEFAULT 0,
  "source_references" jsonb NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL,
  payload_schema_version integer NOT NULL DEFAULT 1 CHECK (payload_schema_version > 0)
);

CREATE TABLE "knowledge_concepts" (
  "id" uuid NOT NULL PRIMARY KEY,
  "topic_id" uuid NOT NULL,
  "document_id" uuid NOT NULL,
  "stable_key" text NOT NULL,
  "generation_job_id" uuid,
  "name" text NOT NULL,
  "definition" text NOT NULL,
  "importance" text NOT NULL CHECK ("importance" IN ('CORE', 'SUPPORTING')) DEFAULT 'SUPPORTING',
  "source_references" jsonb NOT NULL,
  "version" integer NOT NULL,
  "status" text NOT NULL CHECK ("status" IN ('DRAFT', 'ACTIVE', 'ARCHIVED')) DEFAULT 'DRAFT',
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL,
  payload_schema_version integer NOT NULL DEFAULT 1 CHECK (payload_schema_version > 0)
);

CREATE TABLE "knowledge_concept_relations" (
  "id" uuid NOT NULL PRIMARY KEY,
  "document_id" uuid NOT NULL,
  "generation_job_id" uuid,
  "generation_version" integer NOT NULL DEFAULT 1,
  "from_concept_id" uuid NOT NULL,
  "to_concept_id" uuid NOT NULL,
  "type" text NOT NULL CHECK ("type" IN ('PREREQUISITE', 'PART_OF', 'RELATED_TO', 'CAUSES', 'CONTRASTS')),
  "source_references" jsonb,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL,
  payload_schema_version integer NOT NULL DEFAULT 1 CHECK (payload_schema_version > 0)
);

CREATE TABLE "flashcards" (
  "id" uuid NOT NULL PRIMARY KEY,
  "document_id" uuid NOT NULL,
  "concept_id" uuid NOT NULL,
  "front" text NOT NULL,
  "back" text NOT NULL,
  "difficulty" text NOT NULL CHECK ("difficulty" IN ('EASY', 'MEDIUM', 'HARD', 'VERY_HARD')) DEFAULT 'MEDIUM',
  "generation_job_id" uuid,
  "source_references" jsonb NOT NULL,
  "generation_version" integer NOT NULL,
  "status" text NOT NULL CHECK ("status" IN ('DRAFT', 'ACTIVE', 'ARCHIVED')) DEFAULT 'DRAFT',
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL,
  payload_schema_version integer NOT NULL DEFAULT 1 CHECK (payload_schema_version > 0)
);

CREATE TABLE "learning_events" (
  "id" uuid NOT NULL PRIMARY KEY,
  "student_id" uuid NOT NULL,
  "event_type" text NOT NULL CHECK ("event_type" IN ('FLASHCARD_REVIEWED', 'FLASHCARD_SESSION_COMPLETED', 'QUIZ_STARTED', 'QUESTION_ANSWERED', 'QUIZ_SUBMITTED', 'RECOMMENDATION_COMPLETED', 'RECOMMENDATION_DISMISSED')),
  "concept_id" uuid,
  "document_id" uuid,
  "flashcard_id" uuid,
  "exam_id" uuid,
  "attempt_id" uuid,
  "recommendation_id" uuid,
  "client_event_id" text NOT NULL,
  "metadata" jsonb NOT NULL,
  "mastery_processed_at" timestamptz,
  "mastery_algorithm_version" integer,
  "mastery_policy_version" integer,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  payload_schema_version integer NOT NULL DEFAULT 1 CHECK (payload_schema_version > 0)
);

CREATE TABLE "concept_masteries" (
  "id" uuid NOT NULL PRIMARY KEY,
  "student_id" uuid NOT NULL,
  "concept_id" uuid NOT NULL,
  "mastery_score" double precision NOT NULL DEFAULT 0.5,
  "accuracy" double precision NOT NULL DEFAULT 0,
  "attempt_count" integer NOT NULL DEFAULT 0,
  "correct_count" integer NOT NULL DEFAULT 0,
  "incorrect_count" integer NOT NULL DEFAULT 0,
  "evidence_count" double precision NOT NULL DEFAULT 0,
  "alpha" double precision NOT NULL DEFAULT 1,
  "beta" double precision NOT NULL DEFAULT 1,
  "last_observed_at" timestamptz,
  "last_reviewed_at" timestamptz,
  "next_review_at" timestamptz,
  "confidence" double precision NOT NULL DEFAULT 0,
  "calculation_version" integer NOT NULL DEFAULT 1,
  "policy_version" integer NOT NULL DEFAULT 1,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL
);

CREATE TABLE "review_schedules" (
  "id" uuid NOT NULL PRIMARY KEY,
  "student_id" uuid NOT NULL,
  "flashcard_id" uuid NOT NULL,
  "interval_days" integer NOT NULL DEFAULT 0,
  "ease_factor" double precision NOT NULL DEFAULT 2.5,
  "repetitions" integer NOT NULL DEFAULT 0,
  "lapses" integer NOT NULL DEFAULT 0,
  "last_rating" integer,
  "last_reviewed_at" timestamptz,
  "next_review_at" timestamptz NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL
);

CREATE TABLE "recommendations" (
  "id" uuid NOT NULL PRIMARY KEY,
  "student_id" uuid NOT NULL,
  "document_id" uuid,
  "concept_id" uuid,
  "type" text NOT NULL CHECK ("type" IN ('REVIEW_FLASHCARDS', 'PRACTICE_QUIZ', 'SPACED_REVIEW', 'REINFORCE_CONCEPT', 'REASSESS_CONCEPT')),
  "target_type" text NOT NULL CHECK ("target_type" IN ('DOCUMENT', 'CONCEPT', 'FLASHCARD', 'EXAM', 'ANALYSIS')),
  "target_id" uuid NOT NULL,
  "reason" text NOT NULL,
  "priority" integer NOT NULL DEFAULT 0,
  "status" text NOT NULL CHECK ("status" IN ('ACTIVE', 'COMPLETED', 'DISMISSED', 'EXPIRED')) DEFAULT 'ACTIVE',
  "source_analysis_id" uuid,
  "valid_until" timestamptz,
  "analytics_version" integer NOT NULL DEFAULT 1,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL
);

CREATE TABLE "ai_generation_jobs" (
  "id" uuid NOT NULL PRIMARY KEY,
  "kind" text NOT NULL CHECK ("kind" IN ('CONTENT_BUNDLE', 'LEARNING_INSIGHT')),
  "document_id" uuid NOT NULL,
  "owner_student_id" uuid,
  "content_hash" text NOT NULL,
  "source_fingerprint" text,
  "content_version" integer NOT NULL,
  "generation_version" integer NOT NULL,
  "prompt_version" text NOT NULL,
  "schema_version" text NOT NULL DEFAULT '1',
  "provider" text NOT NULL DEFAULT 'gemini',
  "model" text NOT NULL DEFAULT '',
  "generation_profile_hash" text NOT NULL,
  "status" text NOT NULL CHECK ("status" IN ('PENDING', 'PROCESSING', 'COMPLETED', 'FAILED', 'CANCELLED')) DEFAULT 'PENDING',
  "idempotency_key" text NOT NULL,
  "attempts" integer NOT NULL DEFAULT 0,
  "lease_until" timestamptz,
  "lease_owner" text,
  "lease_token" text,
  "heartbeat_at" timestamptz,
  "next_attempt_at" timestamptz,
  "error_code" text,
  "retryable" boolean NOT NULL DEFAULT false,
  "usage" jsonb,
  "latency_ms" integer,
  "processing_metrics" jsonb,
  "started_at" timestamptz,
  "completed_at" timestamptz,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL,
  payload_schema_version integer NOT NULL DEFAULT 1 CHECK (payload_schema_version > 0)
);

CREATE TABLE "auth_otp_challenges" (
  "id" uuid NOT NULL PRIMARY KEY,
  "user_id" uuid,
  "portal" text NOT NULL,
  "purpose" text NOT NULL,
  "email" text,
  "code_hash" text NOT NULL,
  "password_hash_snapshot" text,
  "attempts" integer NOT NULL DEFAULT 0,
  "window_started_at" timestamptz NOT NULL,
  "send_count" integer NOT NULL DEFAULT 0,
  "sent_at" timestamptz NOT NULL,
  "expires_at" timestamptz NOT NULL,
  "consumed_at" timestamptz
);

CREATE TABLE policy_state (id text PRIMARY KEY CHECK(id='current'), revision bigint NOT NULL DEFAULT 0, updated_at timestamptz NOT NULL DEFAULT now());
CREATE TABLE permission_groups (id uuid PRIMARY KEY, name text NOT NULL, default_for text UNIQUE CHECK(default_for IN ('ADMIN','TEACHER','STUDENT','PARENT')));
CREATE TABLE group_permissions (group_id uuid REFERENCES permission_groups(id), permission text NOT NULL, PRIMARY KEY(group_id,permission));
CREATE TABLE user_permission_assignments (user_id uuid PRIMARY KEY REFERENCES users(id), revision bigint NOT NULL DEFAULT 0);
CREATE TABLE user_permission_groups (user_id uuid REFERENCES user_permission_assignments(user_id), group_id uuid REFERENCES permission_groups(id), PRIMARY KEY(user_id,group_id));
CREATE TABLE permission_policy_audits (id uuid PRIMARY KEY, actor_id uuid NOT NULL REFERENCES users(id), revision bigint NOT NULL, before_state jsonb NOT NULL, after_state jsonb NOT NULL, created_at timestamptz NOT NULL DEFAULT now());
CREATE TABLE retired_refresh_tokens (token_hash text PRIMARY KEY, session_id uuid NOT NULL REFERENCES refresh_sessions(id), expires_at timestamptz NOT NULL);
CREATE TABLE class_enrollment_intervals (id uuid PRIMARY KEY, enrollment_id uuid NOT NULL REFERENCES class_student_enrollments(id), effective_from timestamptz NOT NULL, effective_to timestamptz, revision bigint NOT NULL DEFAULT 0, CHECK(effective_to IS NULL OR effective_to >= effective_from));
CREATE UNIQUE INDEX enrollment_one_open_interval ON class_enrollment_intervals(enrollment_id) WHERE effective_to IS NULL;
CREATE TABLE teacher_assignment_intervals (id uuid PRIMARY KEY, teacher_id uuid NOT NULL REFERENCES users(id), class_id uuid NOT NULL REFERENCES school_classes(id), subject_id uuid REFERENCES subjects(id), effective_from timestamptz NOT NULL, effective_to timestamptz, revision bigint NOT NULL DEFAULT 0, CHECK(effective_to IS NULL OR effective_to >= effective_from));
CREATE UNIQUE INDEX teacher_one_open_assignment ON teacher_assignment_intervals(teacher_id,class_id,subject_id) NULLS NOT DISTINCT WHERE effective_to IS NULL;
CREATE TABLE question_concepts (question_id uuid REFERENCES questions(id), concept_id uuid REFERENCES knowledge_concepts(id), PRIMARY KEY(question_id,concept_id));
CREATE UNIQUE INDEX chat_message_dedupe ON class_chat_messages(sender_id,client_message_id) WHERE client_message_id IS NOT NULL;
CREATE TABLE outbox_events (id uuid PRIMARY KEY, event_type text NOT NULL, aggregate_type text NOT NULL, operation_id uuid NOT NULL, payload_version integer NOT NULL, aggregate_id uuid NOT NULL, aggregate_version bigint NOT NULL, payload jsonb NOT NULL, occurred_at timestamptz NOT NULL DEFAULT now(), published_at timestamptz, available_at timestamptz NOT NULL DEFAULT now(), attempts integer NOT NULL DEFAULT 0);
CREATE INDEX outbox_pending_idx ON outbox_events(available_at,occurred_at) WHERE published_at IS NULL;
CREATE TABLE consumed_events (consumer text NOT NULL, event_id uuid NOT NULL, consumed_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY(consumer,event_id));

CREATE UNIQUE INDEX "g00_001_users" ON "users" ("account_name");

ALTER TABLE "users" ADD CONSTRAINT "g00_fk_2" FOREIGN KEY ("updated_by_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_003_users" ON "users" ("updated_by_id");

CREATE INDEX "g00_004_users" ON "users" ("role");

CREATE INDEX "g00_005_users" ON "users" ("status");

CREATE INDEX "g00_006_users" ON "users" ("deleted_at");

CREATE INDEX "g00_007_users" ON "users" ("keyword");

ALTER TABLE "parent_student_links" ADD CONSTRAINT "g00_fk_8" FOREIGN KEY ("parent_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_009_parent_student_links" ON "parent_student_links" ("parent_id");

ALTER TABLE "parent_student_links" ADD CONSTRAINT "g00_fk_10" FOREIGN KEY ("student_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_011_parent_student_links" ON "parent_student_links" ("student_id");

ALTER TABLE "parent_student_links" ADD CONSTRAINT "g00_fk_12" FOREIGN KEY ("created_by_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_013_parent_student_links" ON "parent_student_links" ("created_by_id");

ALTER TABLE "parent_student_links" ADD CONSTRAINT "g00_fk_14" FOREIGN KEY ("approved_by_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_015_parent_student_links" ON "parent_student_links" ("approved_by_id");

ALTER TABLE "parent_student_links" ADD CONSTRAINT "g00_fk_16" FOREIGN KEY ("revoked_by_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_017_parent_student_links" ON "parent_student_links" ("revoked_by_id");

ALTER TABLE "parent_student_links" ADD CONSTRAINT "g00_fk_18" FOREIGN KEY ("rejected_by_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_019_parent_student_links" ON "parent_student_links" ("rejected_by_id");

CREATE UNIQUE INDEX "g00_020_parent_student_links" ON "parent_student_links" ("parent_id", "student_id");

ALTER TABLE "parent_student_link_audits" ADD CONSTRAINT "g00_fk_21" FOREIGN KEY ("link_id") REFERENCES "parent_student_links" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_022_parent_student_link_audits" ON "parent_student_link_audits" ("link_id");

ALTER TABLE "parent_student_link_audits" ADD CONSTRAINT "g00_fk_23" FOREIGN KEY ("parent_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_024_parent_student_link_audits" ON "parent_student_link_audits" ("parent_id");

ALTER TABLE "parent_student_link_audits" ADD CONSTRAINT "g00_fk_25" FOREIGN KEY ("student_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_026_parent_student_link_audits" ON "parent_student_link_audits" ("student_id");

ALTER TABLE "parent_student_link_audits" ADD CONSTRAINT "g00_fk_27" FOREIGN KEY ("actor_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_028_parent_student_link_audits" ON "parent_student_link_audits" ("actor_id");

CREATE INDEX "g00_029_parent_student_link_audits" ON "parent_student_link_audits" ("parent_id", "student_id");

CREATE UNIQUE INDEX "g00_030_system_parent_link_settings" ON "system_parent_link_settings" ("key");

ALTER TABLE "system_parent_link_settings" ADD CONSTRAINT "g00_fk_31" FOREIGN KEY ("updated_by_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_032_system_parent_link_settings" ON "system_parent_link_settings" ("updated_by_id");

CREATE UNIQUE INDEX "g00_033_system_account_settings" ON "system_account_settings" ("key");

ALTER TABLE "system_account_settings" ADD CONSTRAINT "g00_fk_34" FOREIGN KEY ("updated_by_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_035_system_account_settings" ON "system_account_settings" ("updated_by_id");

ALTER TABLE "refresh_sessions" ADD CONSTRAINT "g00_fk_36" FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_037_refresh_sessions" ON "refresh_sessions" ("user_id");

CREATE UNIQUE INDEX "g00_038_refresh_sessions" ON "refresh_sessions" ("token_hash");

CREATE INDEX "g00_039_refresh_sessions" ON "refresh_sessions" ("expires_at");

CREATE INDEX "g00_040_refresh_sessions" ON "refresh_sessions" ("revoked_at");

CREATE INDEX "g00_041_refresh_sessions" ON "refresh_sessions" ("user_id", "revoked_at");

ALTER TABLE "questions" ADD CONSTRAINT "g00_fk_42" FOREIGN KEY ("teacher_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_043_questions" ON "questions" ("teacher_id");

ALTER TABLE "questions" ADD CONSTRAINT "g00_fk_44" FOREIGN KEY ("folder_id") REFERENCES "question_folders" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_045_questions" ON "questions" ("folder_id");

ALTER TABLE "questions" ADD CONSTRAINT "g00_fk_46" FOREIGN KEY ("owner_student_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_047_questions" ON "questions" ("owner_student_id");

ALTER TABLE "questions" ADD CONSTRAINT "g00_fk_48" FOREIGN KEY ("subject_id") REFERENCES "subjects" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_049_questions" ON "questions" ("subject_id");

ALTER TABLE "questions" ADD CONSTRAINT "g00_fk_50" FOREIGN KEY ("topic_id") REFERENCES "topics" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_051_questions" ON "questions" ("topic_id");

ALTER TABLE "questions" ADD CONSTRAINT "g00_fk_52" FOREIGN KEY ("generated_question_id") REFERENCES "generated_questions" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_053_questions" ON "questions" ("generated_question_id");

ALTER TABLE "questions" ADD CONSTRAINT "g00_fk_54" FOREIGN KEY ("source_material_id") REFERENCES "learning_materials" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_055_questions" ON "questions" ("source_material_id");

ALTER TABLE "questions" ADD CONSTRAINT "g00_fk_56" FOREIGN KEY ("generation_job_id") REFERENCES "ai_generation_jobs" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_057_questions" ON "questions" ("generation_job_id");

CREATE INDEX "g00_058_questions" ON "questions" ("teacher_id", "deleted_at");

CREATE INDEX "g00_059_questions" ON "questions" ("teacher_id", "folder_id", "deleted_at");

CREATE INDEX "g00_060_questions" ON "questions" ("owner_student_id", "origin", "deleted_at");

CREATE INDEX "g00_061_questions" ON "questions" ("difficulty");

CREATE INDEX "g00_062_questions" ON "questions" ("type");

CREATE INDEX "g00_063_questions" ON "questions" ("keyword");

ALTER TABLE "question_folders" ADD CONSTRAINT "g00_fk_64" FOREIGN KEY ("teacher_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_065_question_folders" ON "question_folders" ("teacher_id");

ALTER TABLE "question_folders" ADD CONSTRAINT "g00_fk_66" FOREIGN KEY ("parent_id") REFERENCES "question_folders" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_067_question_folders" ON "question_folders" ("parent_id");

CREATE UNIQUE INDEX "g00_068_question_folders" ON "question_folders" ("teacher_id", "parent_id", "name_key") NULLS NOT DISTINCT;

ALTER TABLE "generated_questions" ADD CONSTRAINT "g00_fk_69" FOREIGN KEY ("teacher_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_070_generated_questions" ON "generated_questions" ("teacher_id");

ALTER TABLE "generated_questions" ADD CONSTRAINT "g00_fk_71" FOREIGN KEY ("material_id") REFERENCES "learning_materials" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_072_generated_questions" ON "generated_questions" ("material_id");

ALTER TABLE "generated_questions" ADD CONSTRAINT "g00_fk_73" FOREIGN KEY ("subject_id") REFERENCES "subjects" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_074_generated_questions" ON "generated_questions" ("subject_id");

ALTER TABLE "generated_questions" ADD CONSTRAINT "g00_fk_75" FOREIGN KEY ("topic_id") REFERENCES "topics" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_076_generated_questions" ON "generated_questions" ("topic_id");

CREATE INDEX "g00_077_generated_questions" ON "generated_questions" ("teacher_id", "status");

ALTER TABLE "ai_question_drafts" ADD CONSTRAINT "g00_fk_78" FOREIGN KEY ("_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_079_ai_question_drafts" ON "ai_question_drafts" ("_id");

CREATE UNIQUE INDEX "g00_080_system_ai_question_settings" ON "system_ai_question_settings" ("key");

ALTER TABLE "system_ai_question_settings" ADD CONSTRAINT "g00_fk_81" FOREIGN KEY ("updated_by_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_082_system_ai_question_settings" ON "system_ai_question_settings" ("updated_by_id");

CREATE UNIQUE INDEX "g00_083_teacher_ai_question_settings" ON "teacher_ai_question_settings" ("teacher_id");

ALTER TABLE "teacher_ai_question_settings" ADD CONSTRAINT "g00_fk_84" FOREIGN KEY ("teacher_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_085_teacher_ai_question_settings" ON "teacher_ai_question_settings" ("teacher_id");

CREATE UNIQUE INDEX "g00_086_teacher_settings" ON "teacher_settings" ("teacher_id");

ALTER TABLE "teacher_settings" ADD CONSTRAINT "g00_fk_87" FOREIGN KEY ("teacher_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_088_teacher_settings" ON "teacher_settings" ("teacher_id");

ALTER TABLE "exams" ADD CONSTRAINT "g00_fk_89" FOREIGN KEY ("makeup_of_exam_id") REFERENCES "exams" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_090_exams" ON "exams" ("makeup_of_exam_id");

ALTER TABLE "exams" ADD CONSTRAINT "g00_fk_91" FOREIGN KEY ("course_offering_id") REFERENCES "course_offerings" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_092_exams" ON "exams" ("course_offering_id");

ALTER TABLE "exams" ADD CONSTRAINT "g00_fk_93" FOREIGN KEY ("teacher_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_094_exams" ON "exams" ("teacher_id");

ALTER TABLE "exams" ADD CONSTRAINT "g00_fk_95" FOREIGN KEY ("owner_student_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_096_exams" ON "exams" ("owner_student_id");

ALTER TABLE "exams" ADD CONSTRAINT "g00_fk_97" FOREIGN KEY ("source_material_id") REFERENCES "learning_materials" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_098_exams" ON "exams" ("source_material_id");

ALTER TABLE "exams" ADD CONSTRAINT "g00_fk_99" FOREIGN KEY ("subject_id") REFERENCES "subjects" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_100_exams" ON "exams" ("subject_id");

ALTER TABLE "exams" ADD CONSTRAINT "g00_fk_101" FOREIGN KEY ("class_id") REFERENCES "school_classes" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_102_exams" ON "exams" ("class_id");

ALTER TABLE "exams" ADD CONSTRAINT "g00_fk_103" FOREIGN KEY ("lesson_id") REFERENCES "lessons" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_104_exams" ON "exams" ("lesson_id");

ALTER TABLE "exams" ADD CONSTRAINT "g00_fk_105" FOREIGN KEY ("term_id") REFERENCES "terms" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_106_exams" ON "exams" ("term_id");

ALTER TABLE "exams" ADD CONSTRAINT "g00_fk_107" FOREIGN KEY ("result_published_by") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_108_exams" ON "exams" ("result_published_by");

CREATE INDEX "g00_109_exams" ON "exams" ("teacher_id", "deleted_at");

CREATE INDEX "g00_110_exams" ON "exams" ("kind", "owner_student_id", "deleted_at");

CREATE INDEX "g00_111_exams" ON "exams" ("source_material_id", "kind");

CREATE INDEX "g00_112_exams" ON "exams" ("lesson_id", "published");

CREATE INDEX "g00_113_exams" ON "exams" ("status", "published");

CREATE INDEX "g00_114_exams" ON "exams" ("keyword");

ALTER TABLE "exam_recipients" ADD CONSTRAINT "g00_fk_115" FOREIGN KEY ("exam_id") REFERENCES "exams" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_116_exam_recipients" ON "exam_recipients" ("exam_id");

ALTER TABLE "exam_recipients" ADD CONSTRAINT "g00_fk_117" FOREIGN KEY ("student_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_118_exam_recipients" ON "exam_recipients" ("student_id");

ALTER TABLE "exam_recipients" ADD CONSTRAINT "g00_fk_119" FOREIGN KEY ("enrollment_id") REFERENCES "class_student_enrollments" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_120_exam_recipients" ON "exam_recipients" ("enrollment_id");

CREATE UNIQUE INDEX "g00_121_exam_recipients" ON "exam_recipients" ("exam_id", "student_id");

CREATE INDEX "g00_122_exam_recipients" ON "exam_recipients" ("student_id", "assigned_at");

ALTER TABLE "attendance_sessions" ADD CONSTRAINT "g00_fk_123" FOREIGN KEY ("course_offering_id") REFERENCES "course_offerings" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_124_attendance_sessions" ON "attendance_sessions" ("course_offering_id");

ALTER TABLE "attendance_sessions" ADD CONSTRAINT "g00_fk_125" FOREIGN KEY ("class_id") REFERENCES "school_classes" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_126_attendance_sessions" ON "attendance_sessions" ("class_id");

ALTER TABLE "attendance_sessions" ADD CONSTRAINT "g00_fk_127" FOREIGN KEY ("subject_id") REFERENCES "subjects" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_128_attendance_sessions" ON "attendance_sessions" ("subject_id");

ALTER TABLE "attendance_sessions" ADD CONSTRAINT "g00_fk_129" FOREIGN KEY ("term_id") REFERENCES "terms" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_130_attendance_sessions" ON "attendance_sessions" ("term_id");

ALTER TABLE "attendance_sessions" ADD CONSTRAINT "g00_fk_131" FOREIGN KEY ("created_by") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_132_attendance_sessions" ON "attendance_sessions" ("created_by");

ALTER TABLE "attendance_sessions" ADD CONSTRAINT "g00_fk_133" FOREIGN KEY ("finalized_by") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_134_attendance_sessions" ON "attendance_sessions" ("finalized_by");

CREATE UNIQUE INDEX "g00_135_attendance_sessions" ON "attendance_sessions" ("class_id", "subject_id", "session_date", "slot_key");

CREATE INDEX "g00_136_attendance_sessions" ON "attendance_sessions" ("class_id", "subject_id", "session_date");

CREATE INDEX "g00_137_attendance_sessions" ON "attendance_sessions" ("term_id", "status");

CREATE INDEX "g00_138_attendance_sessions" ON "attendance_sessions" ("course_offering_id", "session_date");

ALTER TABLE "attendance_session_recipients" ADD CONSTRAINT "g00_fk_139" FOREIGN KEY ("session_id") REFERENCES "attendance_sessions" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_140_attendance_session_recipients" ON "attendance_session_recipients" ("session_id");

ALTER TABLE "attendance_session_recipients" ADD CONSTRAINT "g00_fk_141" FOREIGN KEY ("student_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_142_attendance_session_recipients" ON "attendance_session_recipients" ("student_id");

ALTER TABLE "attendance_session_recipients" ADD CONSTRAINT "g00_fk_143" FOREIGN KEY ("enrollment_id") REFERENCES "class_student_enrollments" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_144_attendance_session_recipients" ON "attendance_session_recipients" ("enrollment_id");

CREATE UNIQUE INDEX "g00_145_attendance_session_recipients" ON "attendance_session_recipients" ("session_id", "student_id");

CREATE INDEX "g00_146_attendance_session_recipients" ON "attendance_session_recipients" ("student_id", "assigned_at");

ALTER TABLE "attendance_records" ADD CONSTRAINT "g00_fk_147" FOREIGN KEY ("session_id") REFERENCES "attendance_sessions" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_148_attendance_records" ON "attendance_records" ("session_id");

ALTER TABLE "attendance_records" ADD CONSTRAINT "g00_fk_149" FOREIGN KEY ("class_id") REFERENCES "school_classes" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_150_attendance_records" ON "attendance_records" ("class_id");

ALTER TABLE "attendance_records" ADD CONSTRAINT "g00_fk_151" FOREIGN KEY ("subject_id") REFERENCES "subjects" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_152_attendance_records" ON "attendance_records" ("subject_id");

ALTER TABLE "attendance_records" ADD CONSTRAINT "g00_fk_153" FOREIGN KEY ("teacher_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_154_attendance_records" ON "attendance_records" ("teacher_id");

ALTER TABLE "attendance_records" ADD CONSTRAINT "g00_fk_155" FOREIGN KEY ("student_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_156_attendance_records" ON "attendance_records" ("student_id");

ALTER TABLE "attendance_records" ADD CONSTRAINT "g00_fk_157" FOREIGN KEY ("marked_by") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_158_attendance_records" ON "attendance_records" ("marked_by");

ALTER TABLE "attendance_records" ADD CONSTRAINT "g00_fk_159" FOREIGN KEY ("updated_by") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_160_attendance_records" ON "attendance_records" ("updated_by");

CREATE INDEX "g00_161_attendance_records" ON "attendance_records" ("student_id", "session_date");

CREATE INDEX "g00_162_attendance_records" ON "attendance_records" ("class_id", "subject_id", "session_date");

ALTER TABLE "attendance_audits" ADD CONSTRAINT "g00_fk_163" FOREIGN KEY ("session_id") REFERENCES "attendance_sessions" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_164_attendance_audits" ON "attendance_audits" ("session_id");

ALTER TABLE "attendance_audits" ADD CONSTRAINT "g00_fk_165" FOREIGN KEY ("student_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_166_attendance_audits" ON "attendance_audits" ("student_id");

ALTER TABLE "attendance_audits" ADD CONSTRAINT "g00_fk_167" FOREIGN KEY ("actor_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_168_attendance_audits" ON "attendance_audits" ("actor_id");

CREATE INDEX "g00_169_attendance_audits" ON "attendance_audits" ("session_id", "created_at");

CREATE INDEX "g00_170_attendance_audits" ON "attendance_audits" ("student_id", "created_at");

ALTER TABLE "notifications" ADD CONSTRAINT "g00_fk_171" FOREIGN KEY ("sender_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_172_notifications" ON "notifications" ("sender_id");

ALTER TABLE "notifications" ADD CONSTRAINT "g00_fk_173" FOREIGN KEY ("class_id") REFERENCES "school_classes" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_174_notifications" ON "notifications" ("class_id");

ALTER TABLE "notifications" ADD CONSTRAINT "g00_fk_175" FOREIGN KEY ("subject_id") REFERENCES "subjects" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_176_notifications" ON "notifications" ("subject_id");

ALTER TABLE "notifications" ADD CONSTRAINT "g00_fk_177" FOREIGN KEY ("exam_id") REFERENCES "exams" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_178_notifications" ON "notifications" ("exam_id");

ALTER TABLE "notifications" ADD CONSTRAINT "g00_fk_179" FOREIGN KEY ("student_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_180_notifications" ON "notifications" ("student_id");

CREATE INDEX "g00_181_notifications" ON "notifications" ("created_at");

CREATE INDEX "g00_182_notifications" ON "notifications" ("sender_id", "created_at");

ALTER TABLE "notification_recipients" ADD CONSTRAINT "g00_fk_183" FOREIGN KEY ("notification_id") REFERENCES "notifications" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_184_notification_recipients" ON "notification_recipients" ("notification_id");

ALTER TABLE "notification_recipients" ADD CONSTRAINT "g00_fk_185" FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_186_notification_recipients" ON "notification_recipients" ("user_id");

CREATE UNIQUE INDEX "g00_187_notification_recipients" ON "notification_recipients" ("notification_id", "user_id");

CREATE INDEX "g00_188_notification_recipients" ON "notification_recipients" ("user_id", "created_at");

ALTER TABLE "exam_attempts" ADD CONSTRAINT "g00_fk_189" FOREIGN KEY ("exam_id") REFERENCES "exams" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_190_exam_attempts" ON "exam_attempts" ("exam_id");

ALTER TABLE "exam_attempts" ADD CONSTRAINT "g00_fk_191" FOREIGN KEY ("student_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_192_exam_attempts" ON "exam_attempts" ("student_id");

ALTER TABLE "exam_attempts" ADD CONSTRAINT "g00_fk_193" FOREIGN KEY ("finalized_by") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_194_exam_attempts" ON "exam_attempts" ("finalized_by");

CREATE UNIQUE INDEX "g00_195_exam_attempts" ON "exam_attempts" ("exam_id", "student_id", "created_at");

CREATE INDEX "g00_196_exam_attempts" ON "exam_attempts" ("expires_at", "status");

CREATE INDEX "g00_197_exam_attempts" ON "exam_attempts" ("student_id", "status");

ALTER TABLE "exam_class_analyses" ADD CONSTRAINT "g00_fk_198" FOREIGN KEY ("id") REFERENCES "exams" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_199_exam_class_analyses" ON "exam_class_analyses" ("id");

ALTER TABLE "exam_class_analyses" ADD CONSTRAINT "g00_fk_200" FOREIGN KEY ("teacher_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_201_exam_class_analyses" ON "exam_class_analyses" ("teacher_id");

CREATE INDEX "g00_202_exam_class_analyses" ON "exam_class_analyses" ("status", "lease_expires_at");

ALTER TABLE "subject_support_report_caches" ADD CONSTRAINT "g00_fk_203" FOREIGN KEY ("anchor_exam_id") REFERENCES "exams" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_204_subject_support_report_caches" ON "subject_support_report_caches" ("anchor_exam_id");

ALTER TABLE "subject_support_report_caches" ADD CONSTRAINT "g00_fk_205" FOREIGN KEY ("teacher_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_206_subject_support_report_caches" ON "subject_support_report_caches" ("teacher_id");

ALTER TABLE "subject_support_report_caches" ADD CONSTRAINT "g00_fk_207" FOREIGN KEY ("class_id") REFERENCES "school_classes" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_208_subject_support_report_caches" ON "subject_support_report_caches" ("class_id");

ALTER TABLE "subject_support_report_caches" ADD CONSTRAINT "g00_fk_209" FOREIGN KEY ("subject_id") REFERENCES "subjects" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_210_subject_support_report_caches" ON "subject_support_report_caches" ("subject_id");

CREATE INDEX "g00_211_subject_support_report_caches" ON "subject_support_report_caches" ("refresh_after", "lease_expires_at");

CREATE INDEX "g00_212_subject_support_report_caches" ON "subject_support_report_caches" ("teacher_id", "class_id", "subject_id");

ALTER TABLE "exam_student_teacher_reviews" ADD CONSTRAINT "g00_fk_213" FOREIGN KEY ("exam_id") REFERENCES "exams" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_214_exam_student_teacher_reviews" ON "exam_student_teacher_reviews" ("exam_id");

ALTER TABLE "exam_student_teacher_reviews" ADD CONSTRAINT "g00_fk_215" FOREIGN KEY ("student_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_216_exam_student_teacher_reviews" ON "exam_student_teacher_reviews" ("student_id");

ALTER TABLE "exam_student_teacher_reviews" ADD CONSTRAINT "g00_fk_217" FOREIGN KEY ("teacher_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_218_exam_student_teacher_reviews" ON "exam_student_teacher_reviews" ("teacher_id");

CREATE UNIQUE INDEX "g00_219_exam_student_teacher_reviews" ON "exam_student_teacher_reviews" ("exam_id", "student_id");

CREATE INDEX "g00_220_exam_student_teacher_reviews" ON "exam_student_teacher_reviews" ("teacher_id", "updated_at");

CREATE INDEX "g00_221_exam_student_teacher_reviews" ON "exam_student_teacher_reviews" ("student_id", "status");

ALTER TABLE "study_analyses" ADD CONSTRAINT "g00_fk_222" FOREIGN KEY ("attempt_id") REFERENCES "exam_attempts" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_223_study_analyses" ON "study_analyses" ("attempt_id");

ALTER TABLE "study_analyses" ADD CONSTRAINT "g00_fk_224" FOREIGN KEY ("exam_id") REFERENCES "exams" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_225_study_analyses" ON "study_analyses" ("exam_id");

ALTER TABLE "study_analyses" ADD CONSTRAINT "g00_fk_226" FOREIGN KEY ("student_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_227_study_analyses" ON "study_analyses" ("student_id");

ALTER TABLE "study_analyses" ADD CONSTRAINT "g00_fk_228" FOREIGN KEY ("class_id") REFERENCES "school_classes" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_229_study_analyses" ON "study_analyses" ("class_id");

ALTER TABLE "study_analyses" ADD CONSTRAINT "g00_fk_230" FOREIGN KEY ("subject_id") REFERENCES "subjects" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_231_study_analyses" ON "study_analyses" ("subject_id");

ALTER TABLE "study_analyses" ADD CONSTRAINT "g00_fk_232" FOREIGN KEY ("document_id") REFERENCES "learning_materials" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_233_study_analyses" ON "study_analyses" ("document_id");

CREATE INDEX "g00_234_study_analyses" ON "study_analyses" ("student_id", "scope_type", "generated_at");

CREATE INDEX "g00_235_study_analyses" ON "study_analyses" ("student_id", "subject_id", "generated_at");

CREATE INDEX "g00_236_study_analyses" ON "study_analyses" ("student_id", "document_id", "generated_at");

CREATE INDEX "g00_237_study_analyses" ON "study_analyses" ("student_id", "input_hash");

CREATE UNIQUE INDEX "g00_238_study_practice_sets" ON "study_practice_sets" ("analysis_id");

ALTER TABLE "study_practice_sets" ADD CONSTRAINT "g00_fk_239" FOREIGN KEY ("analysis_id") REFERENCES "study_analyses" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_240_study_practice_sets" ON "study_practice_sets" ("analysis_id");

ALTER TABLE "study_practice_sets" ADD CONSTRAINT "g00_fk_241" FOREIGN KEY ("student_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_242_study_practice_sets" ON "study_practice_sets" ("student_id");

ALTER TABLE "study_practice_sets" ADD CONSTRAINT "g00_fk_243" FOREIGN KEY ("active_attempt_id") REFERENCES "study_practice_attempts" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_244_study_practice_sets" ON "study_practice_sets" ("active_attempt_id");

CREATE INDEX "g00_245_study_practice_sets" ON "study_practice_sets" ("student_id", "status");

ALTER TABLE "learning_objectives" ADD CONSTRAINT "g00_fk_246" FOREIGN KEY ("class_id") REFERENCES "school_classes" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_247_learning_objectives" ON "learning_objectives" ("class_id");

ALTER TABLE "learning_objectives" ADD CONSTRAINT "g00_fk_248" FOREIGN KEY ("subject_id") REFERENCES "subjects" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_249_learning_objectives" ON "learning_objectives" ("subject_id");

ALTER TABLE "learning_objectives" ADD CONSTRAINT "g00_fk_250" FOREIGN KEY ("topic_id") REFERENCES "topics" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_251_learning_objectives" ON "learning_objectives" ("topic_id");

CREATE INDEX "g00_252_learning_objectives" ON "learning_objectives" ("class_id", "subject_id");

ALTER TABLE "study_practice_attempts" ADD CONSTRAINT "g00_fk_253" FOREIGN KEY ("practice_set_id") REFERENCES "study_practice_sets" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_254_study_practice_attempts" ON "study_practice_attempts" ("practice_set_id");

ALTER TABLE "study_practice_attempts" ADD CONSTRAINT "g00_fk_255" FOREIGN KEY ("student_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_256_study_practice_attempts" ON "study_practice_attempts" ("student_id");

CREATE UNIQUE INDEX "g00_257_study_practice_attempts" ON "study_practice_attempts" ("practice_set_id", "attempt_number");

CREATE INDEX "g00_258_study_practice_attempts" ON "study_practice_attempts" ("student_id", "submitted_at");

ALTER TABLE "study_material_views" ADD CONSTRAINT "g00_fk_259" FOREIGN KEY ("analysis_id") REFERENCES "study_analyses" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_260_study_material_views" ON "study_material_views" ("analysis_id");

ALTER TABLE "study_material_views" ADD CONSTRAINT "g00_fk_261" FOREIGN KEY ("student_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_262_study_material_views" ON "study_material_views" ("student_id");

ALTER TABLE "study_material_views" ADD CONSTRAINT "g00_fk_263" FOREIGN KEY ("material_id") REFERENCES "learning_materials" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_264_study_material_views" ON "study_material_views" ("material_id");

CREATE INDEX "g00_265_study_material_views" ON "study_material_views" ("analysis_id", "student_id", "opened_at");

CREATE INDEX "g00_266_study_material_views" ON "study_material_views" ("student_id", "material_id", "opened_at");

ALTER TABLE "assessment_evidence" ADD CONSTRAINT "g00_fk_267" FOREIGN KEY ("student_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_268_assessment_evidence" ON "assessment_evidence" ("student_id");

ALTER TABLE "assessment_evidence" ADD CONSTRAINT "g00_fk_269" FOREIGN KEY ("class_id") REFERENCES "school_classes" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_270_assessment_evidence" ON "assessment_evidence" ("class_id");

ALTER TABLE "assessment_evidence" ADD CONSTRAINT "g00_fk_271" FOREIGN KEY ("subject_id") REFERENCES "subjects" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_272_assessment_evidence" ON "assessment_evidence" ("subject_id");

ALTER TABLE "assessment_evidence" ADD CONSTRAINT "g00_fk_273" FOREIGN KEY ("objective_id") REFERENCES "learning_objectives" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_274_assessment_evidence" ON "assessment_evidence" ("objective_id");

ALTER TABLE "assessment_evidence" ADD CONSTRAINT "g00_fk_275" FOREIGN KEY ("exam_id") REFERENCES "exams" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_276_assessment_evidence" ON "assessment_evidence" ("exam_id");

ALTER TABLE "assessment_evidence" ADD CONSTRAINT "g00_fk_277" FOREIGN KEY ("practice_set_id") REFERENCES "study_practice_sets" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_278_assessment_evidence" ON "assessment_evidence" ("practice_set_id");

CREATE UNIQUE INDEX "g00_279_assessment_evidence" ON "assessment_evidence" ("source", "source_attempt_id", "objective_id", "version");

CREATE INDEX "g00_280_assessment_evidence" ON "assessment_evidence" ("student_id", "class_id", "subject_id", "observed_at");

CREATE INDEX "g00_281_assessment_evidence" ON "assessment_evidence" ("exam_id", "student_id");

ALTER TABLE "baseline_selections" ADD CONSTRAINT "g00_fk_282" FOREIGN KEY ("student_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_283_baseline_selections" ON "baseline_selections" ("student_id");

ALTER TABLE "baseline_selections" ADD CONSTRAINT "g00_fk_284" FOREIGN KEY ("objective_id") REFERENCES "learning_objectives" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_285_baseline_selections" ON "baseline_selections" ("objective_id");

ALTER TABLE "baseline_selections" ADD CONSTRAINT "g00_fk_286" FOREIGN KEY ("evidence_id") REFERENCES "assessment_evidence" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_287_baseline_selections" ON "baseline_selections" ("evidence_id");

ALTER TABLE "baseline_selections" ADD CONSTRAINT "g00_fk_288" FOREIGN KEY ("teacher_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_289_baseline_selections" ON "baseline_selections" ("teacher_id");

CREATE UNIQUE INDEX "g00_290_baseline_selections" ON "baseline_selections" ("student_id", "objective_id");

ALTER TABLE "baseline_selection_history" ADD CONSTRAINT "g00_fk_291" FOREIGN KEY ("selection_id") REFERENCES "baseline_selections" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_292_baseline_selection_history" ON "baseline_selection_history" ("selection_id");

ALTER TABLE "baseline_selection_history" ADD CONSTRAINT "g00_fk_293" FOREIGN KEY ("evidence_id") REFERENCES "assessment_evidence" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_294_baseline_selection_history" ON "baseline_selection_history" ("evidence_id");

ALTER TABLE "baseline_selection_history" ADD CONSTRAINT "g00_fk_295" FOREIGN KEY ("teacher_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_296_baseline_selection_history" ON "baseline_selection_history" ("teacher_id");

CREATE UNIQUE INDEX "g00_297_baseline_selection_history" ON "baseline_selection_history" ("selection_id", "version");

ALTER TABLE "study_ai_feedback" ADD CONSTRAINT "g00_fk_298" FOREIGN KEY ("analysis_id") REFERENCES "study_analyses" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_299_study_ai_feedback" ON "study_ai_feedback" ("analysis_id");

ALTER TABLE "study_ai_feedback" ADD CONSTRAINT "g00_fk_300" FOREIGN KEY ("reporter_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_301_study_ai_feedback" ON "study_ai_feedback" ("reporter_id");

CREATE INDEX "g00_302_study_ai_feedback" ON "study_ai_feedback" ("analysis_id", "target_key", "created_at");

ALTER TABLE "study_ai_reviews" ADD CONSTRAINT "g00_fk_303" FOREIGN KEY ("analysis_id") REFERENCES "study_analyses" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_304_study_ai_reviews" ON "study_ai_reviews" ("analysis_id");

ALTER TABLE "study_ai_reviews" ADD CONSTRAINT "g00_fk_305" FOREIGN KEY ("teacher_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_306_study_ai_reviews" ON "study_ai_reviews" ("teacher_id");

CREATE UNIQUE INDEX "g00_307_study_ai_reviews" ON "study_ai_reviews" ("analysis_id", "target_key");

ALTER TABLE "study_ai_review_history" ADD CONSTRAINT "g00_fk_308" FOREIGN KEY ("review_id") REFERENCES "study_ai_reviews" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_309_study_ai_review_history" ON "study_ai_review_history" ("review_id");

ALTER TABLE "study_ai_review_history" ADD CONSTRAINT "g00_fk_310" FOREIGN KEY ("teacher_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_311_study_ai_review_history" ON "study_ai_review_history" ("teacher_id");

CREATE UNIQUE INDEX "g00_312_study_ai_review_history" ON "study_ai_review_history" ("review_id", "version");

ALTER TABLE "learning_plans" ADD CONSTRAINT "g00_fk_313" FOREIGN KEY ("exam_id") REFERENCES "exams" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_314_learning_plans" ON "learning_plans" ("exam_id");

ALTER TABLE "learning_plans" ADD CONSTRAINT "g00_fk_315" FOREIGN KEY ("student_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_316_learning_plans" ON "learning_plans" ("student_id");

ALTER TABLE "learning_plans" ADD CONSTRAINT "g00_fk_317" FOREIGN KEY ("teacher_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_318_learning_plans" ON "learning_plans" ("teacher_id");

ALTER TABLE "learning_plans" ADD CONSTRAINT "g00_fk_319" FOREIGN KEY ("class_id") REFERENCES "school_classes" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_320_learning_plans" ON "learning_plans" ("class_id");

ALTER TABLE "learning_plans" ADD CONSTRAINT "g00_fk_321" FOREIGN KEY ("subject_id") REFERENCES "subjects" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_322_learning_plans" ON "learning_plans" ("subject_id");

ALTER TABLE "learning_plans" ADD CONSTRAINT "g00_fk_323" FOREIGN KEY ("objective_id") REFERENCES "learning_objectives" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_324_learning_plans" ON "learning_plans" ("objective_id");

ALTER TABLE "learning_plans" ADD CONSTRAINT "g00_fk_325" FOREIGN KEY ("baseline_evidence_id") REFERENCES "assessment_evidence" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_326_learning_plans" ON "learning_plans" ("baseline_evidence_id");

CREATE INDEX "g00_327_learning_plans" ON "learning_plans" ("teacher_id", "exam_id", "created_at");

CREATE INDEX "g00_328_learning_plans" ON "learning_plans" ("student_id", "status", "created_at");

CREATE INDEX "g00_329_learning_plans" ON "learning_plans" ("cohort_id");

ALTER TABLE "learning_reassessments" ADD CONSTRAINT "g00_fk_330" FOREIGN KEY ("plan_id") REFERENCES "learning_plans" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_331_learning_reassessments" ON "learning_reassessments" ("plan_id");

ALTER TABLE "learning_reassessments" ADD CONSTRAINT "g00_fk_332" FOREIGN KEY ("exam_id") REFERENCES "exams" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_333_learning_reassessments" ON "learning_reassessments" ("exam_id");

ALTER TABLE "learning_reassessments" ADD CONSTRAINT "g00_fk_334" FOREIGN KEY ("teacher_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_335_learning_reassessments" ON "learning_reassessments" ("teacher_id");

ALTER TABLE "learning_reassessments" ADD CONSTRAINT "g00_fk_336" FOREIGN KEY ("evidence_id") REFERENCES "assessment_evidence" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_337_learning_reassessments" ON "learning_reassessments" ("evidence_id");

CREATE UNIQUE INDEX "g00_338_learning_reassessments" ON "learning_reassessments" ("plan_id", "phase");

CREATE INDEX "g00_339_learning_reassessments" ON "learning_reassessments" ("exam_id", "phase");

ALTER TABLE "learning_reassessment_history" ADD CONSTRAINT "g00_fk_340" FOREIGN KEY ("reassessment_id") REFERENCES "learning_reassessments" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_341_learning_reassessment_history" ON "learning_reassessment_history" ("reassessment_id");

ALTER TABLE "learning_reassessment_history" ADD CONSTRAINT "g00_fk_342" FOREIGN KEY ("teacher_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_343_learning_reassessment_history" ON "learning_reassessment_history" ("teacher_id");

CREATE UNIQUE INDEX "g00_344_learning_reassessment_history" ON "learning_reassessment_history" ("reassessment_id", "version");

ALTER TABLE "learning_plan_history" ADD CONSTRAINT "g00_fk_345" FOREIGN KEY ("plan_id") REFERENCES "learning_plans" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_346_learning_plan_history" ON "learning_plan_history" ("plan_id");

ALTER TABLE "learning_plan_history" ADD CONSTRAINT "g00_fk_347" FOREIGN KEY ("teacher_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_348_learning_plan_history" ON "learning_plan_history" ("teacher_id");

CREATE UNIQUE INDEX "g00_349_learning_plan_history" ON "learning_plan_history" ("plan_id", "version");

ALTER TABLE "learning_tasks" ADD CONSTRAINT "g00_fk_350" FOREIGN KEY ("plan_id") REFERENCES "learning_plans" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_351_learning_tasks" ON "learning_tasks" ("plan_id");

ALTER TABLE "learning_tasks" ADD CONSTRAINT "g00_fk_352" FOREIGN KEY ("material_id") REFERENCES "learning_materials" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_353_learning_tasks" ON "learning_tasks" ("material_id");

ALTER TABLE "learning_tasks" ADD CONSTRAINT "g00_fk_354" FOREIGN KEY ("practice_set_id") REFERENCES "study_practice_sets" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_355_learning_tasks" ON "learning_tasks" ("practice_set_id");

CREATE UNIQUE INDEX "g00_356_learning_tasks" ON "learning_tasks" ("plan_id", "order");

CREATE INDEX "g00_357_learning_tasks" ON "learning_tasks" ("plan_id", "status");

ALTER TABLE "learning_task_history" ADD CONSTRAINT "g00_fk_358" FOREIGN KEY ("task_id") REFERENCES "learning_tasks" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_359_learning_task_history" ON "learning_task_history" ("task_id");

ALTER TABLE "learning_task_history" ADD CONSTRAINT "g00_fk_360" FOREIGN KEY ("teacher_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_361_learning_task_history" ON "learning_task_history" ("teacher_id");

CREATE UNIQUE INDEX "g00_362_learning_task_history" ON "learning_task_history" ("task_id", "version");

CREATE UNIQUE INDEX "g00_363_task_progress" ON "task_progress" ("task_id");

ALTER TABLE "task_progress" ADD CONSTRAINT "g00_fk_364" FOREIGN KEY ("task_id") REFERENCES "learning_tasks" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_365_task_progress" ON "task_progress" ("task_id");

ALTER TABLE "task_progress" ADD CONSTRAINT "g00_fk_366" FOREIGN KEY ("plan_id") REFERENCES "learning_plans" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_367_task_progress" ON "task_progress" ("plan_id");

ALTER TABLE "task_progress" ADD CONSTRAINT "g00_fk_368" FOREIGN KEY ("student_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_369_task_progress" ON "task_progress" ("student_id");

ALTER TABLE "task_progress" ADD CONSTRAINT "g00_fk_370" FOREIGN KEY ("practice_set_id") REFERENCES "study_practice_sets" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_371_task_progress" ON "task_progress" ("practice_set_id");

CREATE INDEX "g00_372_task_progress" ON "task_progress" ("student_id", "status");

CREATE INDEX "g00_373_task_progress" ON "task_progress" ("plan_id", "status");

CREATE INDEX "g00_374_task_progress" ON "task_progress" ("practice_set_id", "student_id");

ALTER TABLE "learning_support_requests" ADD CONSTRAINT "g00_fk_375" FOREIGN KEY ("plan_id") REFERENCES "learning_plans" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_376_learning_support_requests" ON "learning_support_requests" ("plan_id");

CREATE UNIQUE INDEX "g00_377_learning_support_requests" ON "learning_support_requests" ("task_id");

ALTER TABLE "learning_support_requests" ADD CONSTRAINT "g00_fk_378" FOREIGN KEY ("task_id") REFERENCES "learning_tasks" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_379_learning_support_requests" ON "learning_support_requests" ("task_id");

ALTER TABLE "learning_support_requests" ADD CONSTRAINT "g00_fk_380" FOREIGN KEY ("student_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_381_learning_support_requests" ON "learning_support_requests" ("student_id");

ALTER TABLE "learning_support_requests" ADD CONSTRAINT "g00_fk_382" FOREIGN KEY ("teacher_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_383_learning_support_requests" ON "learning_support_requests" ("teacher_id");

CREATE INDEX "g00_384_learning_support_requests" ON "learning_support_requests" ("teacher_id", "status", "updated_at");

CREATE INDEX "g00_385_learning_support_requests" ON "learning_support_requests" ("teacher_id", "teacher_read_at", "updated_at");

CREATE INDEX "g00_386_learning_support_requests" ON "learning_support_requests" ("student_id", "updated_at");

CREATE INDEX "g00_387_learning_support_requests" ON "learning_support_requests" ("plan_id", "updated_at");

ALTER TABLE "learning_support_messages" ADD CONSTRAINT "g00_fk_388" FOREIGN KEY ("request_id") REFERENCES "learning_support_requests" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_389_learning_support_messages" ON "learning_support_messages" ("request_id");

ALTER TABLE "learning_support_messages" ADD CONSTRAINT "g00_fk_390" FOREIGN KEY ("author_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_391_learning_support_messages" ON "learning_support_messages" ("author_id");

CREATE INDEX "g00_392_learning_support_messages" ON "learning_support_messages" ("request_id", "created_at");

CREATE UNIQUE INDEX "g00_393_academic_years" ON "academic_years" ("name");

CREATE INDEX "g00_394_academic_years" ON "academic_years" ("is_active");

CREATE INDEX "g00_395_academic_years" ON "academic_years" ("deleted_at");

ALTER TABLE "terms" ADD CONSTRAINT "g00_fk_396" FOREIGN KEY ("academic_year_id") REFERENCES "academic_years" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_397_terms" ON "terms" ("academic_year_id");

CREATE UNIQUE INDEX "g00_398_terms" ON "terms" ("academic_year_id", "name");

CREATE INDEX "g00_399_terms" ON "terms" ("deleted_at");

ALTER TABLE "gradebooks" ADD CONSTRAINT "g00_fk_400" FOREIGN KEY ("course_offering_id") REFERENCES "course_offerings" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_401_gradebooks" ON "gradebooks" ("course_offering_id");

ALTER TABLE "gradebooks" ADD CONSTRAINT "g00_fk_402" FOREIGN KEY ("class_id") REFERENCES "school_classes" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_403_gradebooks" ON "gradebooks" ("class_id");

ALTER TABLE "gradebooks" ADD CONSTRAINT "g00_fk_404" FOREIGN KEY ("subject_id") REFERENCES "subjects" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_405_gradebooks" ON "gradebooks" ("subject_id");

ALTER TABLE "gradebooks" ADD CONSTRAINT "g00_fk_406" FOREIGN KEY ("term_id") REFERENCES "terms" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_407_gradebooks" ON "gradebooks" ("term_id");

ALTER TABLE "gradebooks" ADD CONSTRAINT "g00_fk_408" FOREIGN KEY ("updated_by_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_409_gradebooks" ON "gradebooks" ("updated_by_id");

CREATE UNIQUE INDEX "g00_410_gradebooks" ON "gradebooks" ("class_id", "subject_id", "term_id");

ALTER TABLE "grade_items" ADD CONSTRAINT "g00_fk_411" FOREIGN KEY ("course_offering_id") REFERENCES "course_offerings" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_412_grade_items" ON "grade_items" ("course_offering_id");

ALTER TABLE "grade_items" ADD CONSTRAINT "g00_fk_413" FOREIGN KEY ("gradebook_id") REFERENCES "gradebooks" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_414_grade_items" ON "grade_items" ("gradebook_id");

ALTER TABLE "grade_items" ADD CONSTRAINT "g00_fk_415" FOREIGN KEY ("class_id") REFERENCES "school_classes" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_416_grade_items" ON "grade_items" ("class_id");

ALTER TABLE "grade_items" ADD CONSTRAINT "g00_fk_417" FOREIGN KEY ("subject_id") REFERENCES "subjects" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_418_grade_items" ON "grade_items" ("subject_id");

ALTER TABLE "grade_items" ADD CONSTRAINT "g00_fk_419" FOREIGN KEY ("academic_year_id") REFERENCES "academic_years" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_420_grade_items" ON "grade_items" ("academic_year_id");

ALTER TABLE "grade_items" ADD CONSTRAINT "g00_fk_421" FOREIGN KEY ("term_id") REFERENCES "terms" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_422_grade_items" ON "grade_items" ("term_id");

CREATE UNIQUE INDEX "g00_423_grade_items" ON "grade_items" ("source_key");

ALTER TABLE "grade_items" ADD CONSTRAINT "g00_fk_424" FOREIGN KEY ("created_by_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_425_grade_items" ON "grade_items" ("created_by_id");

CREATE INDEX "g00_426_grade_items" ON "grade_items" ("gradebook_id", "status");

CREATE INDEX "g00_427_grade_items" ON "grade_items" ("class_id", "subject_id", "term_id");

CREATE INDEX "g00_428_grade_items" ON "grade_items" ("source_type", "source_id");

CREATE INDEX "g00_429_grade_items" ON "grade_items" ("course_offering_id", "status");

ALTER TABLE "grade_slot_mappings" ADD CONSTRAINT "g00_fk_430" FOREIGN KEY ("gradebook_id") REFERENCES "gradebooks" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_431_grade_slot_mappings" ON "grade_slot_mappings" ("gradebook_id");

CREATE UNIQUE INDEX "g00_432_grade_slot_mappings" ON "grade_slot_mappings" ("grade_item_id");

ALTER TABLE "grade_slot_mappings" ADD CONSTRAINT "g00_fk_433" FOREIGN KEY ("grade_item_id") REFERENCES "grade_items" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_434_grade_slot_mappings" ON "grade_slot_mappings" ("grade_item_id");

ALTER TABLE "grade_slot_mappings" ADD CONSTRAINT "g00_fk_435" FOREIGN KEY ("mapped_by_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_436_grade_slot_mappings" ON "grade_slot_mappings" ("mapped_by_id");

CREATE UNIQUE INDEX "g00_437_grade_slot_mappings" ON "grade_slot_mappings" ("gradebook_id", "slot_key");

ALTER TABLE "gradebook_student_comments" ADD CONSTRAINT "g00_fk_438" FOREIGN KEY ("gradebook_id") REFERENCES "gradebooks" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_439_gradebook_student_comments" ON "gradebook_student_comments" ("gradebook_id");

ALTER TABLE "gradebook_student_comments" ADD CONSTRAINT "g00_fk_440" FOREIGN KEY ("student_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_441_gradebook_student_comments" ON "gradebook_student_comments" ("student_id");

ALTER TABLE "gradebook_student_comments" ADD CONSTRAINT "g00_fk_442" FOREIGN KEY ("updated_by_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_443_gradebook_student_comments" ON "gradebook_student_comments" ("updated_by_id");

CREATE UNIQUE INDEX "g00_444_gradebook_student_comments" ON "gradebook_student_comments" ("gradebook_id", "student_id");

ALTER TABLE "student_grades" ADD CONSTRAINT "g00_fk_445" FOREIGN KEY ("grade_item_id") REFERENCES "grade_items" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_446_student_grades" ON "student_grades" ("grade_item_id");

ALTER TABLE "student_grades" ADD CONSTRAINT "g00_fk_447" FOREIGN KEY ("student_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_448_student_grades" ON "student_grades" ("student_id");

ALTER TABLE "student_grades" ADD CONSTRAINT "g00_fk_449" FOREIGN KEY ("graded_by_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_450_student_grades" ON "student_grades" ("graded_by_id");

ALTER TABLE "student_grades" ADD CONSTRAINT "g00_fk_451" FOREIGN KEY ("published_by_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_452_student_grades" ON "student_grades" ("published_by_id");

CREATE UNIQUE INDEX "g00_453_student_grades" ON "student_grades" ("grade_item_id", "student_id");

CREATE INDEX "g00_454_student_grades" ON "student_grades" ("student_id", "published_at");

CREATE INDEX "g00_455_student_grades" ON "student_grades" ("source_attempt_id");

ALTER TABLE "student_grade_records" ADD CONSTRAINT "g00_fk_456" FOREIGN KEY ("gradebook_id") REFERENCES "gradebooks" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_457_student_grade_records" ON "student_grade_records" ("gradebook_id");

ALTER TABLE "student_grade_records" ADD CONSTRAINT "g00_fk_458" FOREIGN KEY ("student_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_459_student_grade_records" ON "student_grade_records" ("student_id");

ALTER TABLE "student_grade_records" ADD CONSTRAINT "g00_fk_460" FOREIGN KEY ("updated_by_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_461_student_grade_records" ON "student_grade_records" ("updated_by_id");

CREATE UNIQUE INDEX "g00_462_student_grade_records" ON "student_grade_records" ("gradebook_id", "student_id");

ALTER TABLE "grade_record_audits" ADD CONSTRAINT "g00_fk_463" FOREIGN KEY ("gradebook_id") REFERENCES "gradebooks" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_464_grade_record_audits" ON "grade_record_audits" ("gradebook_id");

ALTER TABLE "grade_record_audits" ADD CONSTRAINT "g00_fk_465" FOREIGN KEY ("assignment_id") REFERENCES "lms_assignments" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_466_grade_record_audits" ON "grade_record_audits" ("assignment_id");

ALTER TABLE "grade_record_audits" ADD CONSTRAINT "g00_fk_467" FOREIGN KEY ("submission_id") REFERENCES "assignment_submissions" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_468_grade_record_audits" ON "grade_record_audits" ("submission_id");

ALTER TABLE "grade_record_audits" ADD CONSTRAINT "g00_fk_469" FOREIGN KEY ("grade_item_id") REFERENCES "grade_items" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_470_grade_record_audits" ON "grade_record_audits" ("grade_item_id");

ALTER TABLE "grade_record_audits" ADD CONSTRAINT "g00_fk_471" FOREIGN KEY ("student_grade_id") REFERENCES "student_grades" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_472_grade_record_audits" ON "grade_record_audits" ("student_grade_id");

ALTER TABLE "grade_record_audits" ADD CONSTRAINT "g00_fk_473" FOREIGN KEY ("exam_id") REFERENCES "exams" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_474_grade_record_audits" ON "grade_record_audits" ("exam_id");

ALTER TABLE "grade_record_audits" ADD CONSTRAINT "g00_fk_475" FOREIGN KEY ("exam_attempt_id") REFERENCES "exam_attempts" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_476_grade_record_audits" ON "grade_record_audits" ("exam_attempt_id");

ALTER TABLE "grade_record_audits" ADD CONSTRAINT "g00_fk_477" FOREIGN KEY ("student_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_478_grade_record_audits" ON "grade_record_audits" ("student_id");

ALTER TABLE "grade_record_audits" ADD CONSTRAINT "g00_fk_479" FOREIGN KEY ("actor_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_480_grade_record_audits" ON "grade_record_audits" ("actor_id");

CREATE INDEX "g00_481_grade_record_audits" ON "grade_record_audits" ("gradebook_id", "student_id", "created_at");

CREATE INDEX "g00_482_grade_record_audits" ON "grade_record_audits" ("assignment_id", "student_id", "created_at");

CREATE INDEX "g00_483_grade_record_audits" ON "grade_record_audits" ("submission_id", "created_at");

CREATE INDEX "g00_484_grade_record_audits" ON "grade_record_audits" ("grade_item_id", "student_id", "created_at");

CREATE UNIQUE INDEX "g00_485_subjects" ON "subjects" ("code");

ALTER TABLE "subjects" ADD CONSTRAINT "g00_fk_486" FOREIGN KEY ("created_by_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_487_subjects" ON "subjects" ("created_by_id");

CREATE INDEX "g00_488_subjects" ON "subjects" ("is_active");

CREATE INDEX "g00_489_subjects" ON "subjects" ("deleted_at");

CREATE INDEX "g00_490_subjects" ON "subjects" ("keyword");

ALTER TABLE "grade_components" ADD CONSTRAINT "g00_fk_491" FOREIGN KEY ("subject_id") REFERENCES "subjects" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_492_grade_components" ON "grade_components" ("subject_id");

CREATE UNIQUE INDEX "g00_493_grade_components" ON "grade_components" ("subject_id", "code");

CREATE INDEX "g00_494_grade_components" ON "grade_components" ("subject_id", "is_active");

CREATE INDEX "g00_495_grade_components" ON "grade_components" ("deleted_at");

ALTER TABLE "school_classes" ADD CONSTRAINT "g00_fk_496" FOREIGN KEY ("academic_year_id") REFERENCES "academic_years" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_497_school_classes" ON "school_classes" ("academic_year_id");

CREATE UNIQUE INDEX "g00_498_school_classes" ON "school_classes" ("academic_year_id", "code");

CREATE INDEX "g00_499_school_classes" ON "school_classes" ("academic_year_id", "is_active");

CREATE INDEX "g00_500_school_classes" ON "school_classes" ("deleted_at");

CREATE INDEX "g00_501_school_classes" ON "school_classes" ("keyword");

ALTER TABLE "class_teacher_assignments" ADD CONSTRAINT "g00_fk_502" FOREIGN KEY ("class_id") REFERENCES "school_classes" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_503_class_teacher_assignments" ON "class_teacher_assignments" ("class_id");

ALTER TABLE "class_teacher_assignments" ADD CONSTRAINT "g00_fk_504" FOREIGN KEY ("teacher_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_505_class_teacher_assignments" ON "class_teacher_assignments" ("teacher_id");

CREATE UNIQUE INDEX "g00_506_class_teacher_assignments" ON "class_teacher_assignments" ("class_id", "teacher_id");

CREATE INDEX "g00_507_class_teacher_assignments" ON "class_teacher_assignments" ("class_id", "is_active");

CREATE INDEX "g00_508_class_teacher_assignments" ON "class_teacher_assignments" ("teacher_id", "is_active");

ALTER TABLE "class_student_enrollments" ADD CONSTRAINT "g00_fk_509" FOREIGN KEY ("class_id") REFERENCES "school_classes" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_510_class_student_enrollments" ON "class_student_enrollments" ("class_id");

ALTER TABLE "class_student_enrollments" ADD CONSTRAINT "g00_fk_511" FOREIGN KEY ("student_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_512_class_student_enrollments" ON "class_student_enrollments" ("student_id");

CREATE UNIQUE INDEX "g00_513_class_student_enrollments" ON "class_student_enrollments" ("class_id", "student_id");

CREATE INDEX "g00_514_class_student_enrollments" ON "class_student_enrollments" ("class_id", "is_active");

CREATE INDEX "g00_515_class_student_enrollments" ON "class_student_enrollments" ("student_id", "is_active");

ALTER TABLE "class_chat_messages" ADD CONSTRAINT "g00_fk_516" FOREIGN KEY ("class_id") REFERENCES "school_classes" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_517_class_chat_messages" ON "class_chat_messages" ("class_id");

ALTER TABLE "class_chat_messages" ADD CONSTRAINT "g00_fk_518" FOREIGN KEY ("sender_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_519_class_chat_messages" ON "class_chat_messages" ("sender_id");

CREATE INDEX "g00_520_class_chat_messages" ON "class_chat_messages" ("class_id", "created_at");

CREATE INDEX "g00_521_class_chat_messages" ON "class_chat_messages" ("sender_id", "created_at");

ALTER TABLE "class_chat_attachments" ADD CONSTRAINT "g00_fk_522" FOREIGN KEY ("message_id") REFERENCES "class_chat_messages" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_523_class_chat_attachments" ON "class_chat_attachments" ("message_id");

CREATE UNIQUE INDEX "g00_524_class_chat_attachments" ON "class_chat_attachments" ("s3_key");

ALTER TABLE "subject_teacher_assignments" ADD CONSTRAINT "g00_fk_525" FOREIGN KEY ("class_id") REFERENCES "school_classes" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_526_subject_teacher_assignments" ON "subject_teacher_assignments" ("class_id");

ALTER TABLE "subject_teacher_assignments" ADD CONSTRAINT "g00_fk_527" FOREIGN KEY ("subject_id") REFERENCES "subjects" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_528_subject_teacher_assignments" ON "subject_teacher_assignments" ("subject_id");

ALTER TABLE "subject_teacher_assignments" ADD CONSTRAINT "g00_fk_529" FOREIGN KEY ("teacher_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_530_subject_teacher_assignments" ON "subject_teacher_assignments" ("teacher_id");

CREATE UNIQUE INDEX "g00_531_subject_teacher_assignments" ON "subject_teacher_assignments" ("class_id", "subject_id");

CREATE INDEX "g00_532_subject_teacher_assignments" ON "subject_teacher_assignments" ("teacher_id", "is_active");

CREATE INDEX "g00_533_subject_teacher_assignments" ON "subject_teacher_assignments" ("subject_id", "is_active");

CREATE INDEX "g00_534_subject_teacher_assignments" ON "subject_teacher_assignments" ("class_id", "is_active");

CREATE INDEX "g00_535_subject_teacher_assignments" ON "subject_teacher_assignments" ("deleted_at");

CREATE INDEX "g00_536_subject_teacher_assignments" ON "subject_teacher_assignments" ("keyword");

ALTER TABLE "course_offerings" ADD CONSTRAINT "g00_fk_537" FOREIGN KEY ("academic_year_id") REFERENCES "academic_years" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_538_course_offerings" ON "course_offerings" ("academic_year_id");

ALTER TABLE "course_offerings" ADD CONSTRAINT "g00_fk_539" FOREIGN KEY ("term_id") REFERENCES "terms" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_540_course_offerings" ON "course_offerings" ("term_id");

ALTER TABLE "course_offerings" ADD CONSTRAINT "g00_fk_541" FOREIGN KEY ("primary_class_id") REFERENCES "school_classes" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_542_course_offerings" ON "course_offerings" ("primary_class_id");

ALTER TABLE "course_offerings" ADD CONSTRAINT "g00_fk_543" FOREIGN KEY ("subject_id") REFERENCES "subjects" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_544_course_offerings" ON "course_offerings" ("subject_id");

ALTER TABLE "course_offerings" ADD CONSTRAINT "g00_fk_545" FOREIGN KEY ("created_by_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_546_course_offerings" ON "course_offerings" ("created_by_id");

CREATE UNIQUE INDEX "g00_547_course_offerings" ON "course_offerings" ("term_id", "primary_class_id", "subject_id", "section_key");

CREATE INDEX "g00_548_course_offerings" ON "course_offerings" ("academic_year_id", "status");

CREATE INDEX "g00_549_course_offerings" ON "course_offerings" ("primary_class_id", "status");

CREATE INDEX "g00_550_course_offerings" ON "course_offerings" ("subject_id", "status");

ALTER TABLE "course_teacher_assignments" ADD CONSTRAINT "g00_fk_551" FOREIGN KEY ("course_offering_id") REFERENCES "course_offerings" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_552_course_teacher_assignments" ON "course_teacher_assignments" ("course_offering_id");

ALTER TABLE "course_teacher_assignments" ADD CONSTRAINT "g00_fk_553" FOREIGN KEY ("teacher_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_554_course_teacher_assignments" ON "course_teacher_assignments" ("teacher_id");

ALTER TABLE "course_teacher_assignments" ADD CONSTRAINT "g00_fk_555" FOREIGN KEY ("assigned_by_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_556_course_teacher_assignments" ON "course_teacher_assignments" ("assigned_by_id");

ALTER TABLE "course_teacher_assignments" ADD CONSTRAINT "g00_fk_557" FOREIGN KEY ("ended_by_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_558_course_teacher_assignments" ON "course_teacher_assignments" ("ended_by_id");

CREATE INDEX "g00_559_course_teacher_assignments" ON "course_teacher_assignments" ("course_offering_id", "effective_to");

CREATE INDEX "g00_560_course_teacher_assignments" ON "course_teacher_assignments" ("teacher_id", "effective_to");

ALTER TABLE "course_enrollments" ADD CONSTRAINT "g00_fk_561" FOREIGN KEY ("course_offering_id") REFERENCES "course_offerings" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_562_course_enrollments" ON "course_enrollments" ("course_offering_id");

ALTER TABLE "course_enrollments" ADD CONSTRAINT "g00_fk_563" FOREIGN KEY ("student_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_564_course_enrollments" ON "course_enrollments" ("student_id");

ALTER TABLE "course_enrollments" ADD CONSTRAINT "g00_fk_565" FOREIGN KEY ("source_class_enrollment_id") REFERENCES "class_student_enrollments" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_566_course_enrollments" ON "course_enrollments" ("source_class_enrollment_id");

ALTER TABLE "course_enrollments" ADD CONSTRAINT "g00_fk_567" FOREIGN KEY ("assigned_by_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_568_course_enrollments" ON "course_enrollments" ("assigned_by_id");

ALTER TABLE "course_enrollments" ADD CONSTRAINT "g00_fk_569" FOREIGN KEY ("withdrawn_by_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_570_course_enrollments" ON "course_enrollments" ("withdrawn_by_id");

CREATE INDEX "g00_571_course_enrollments" ON "course_enrollments" ("course_offering_id", "status");

CREATE INDEX "g00_572_course_enrollments" ON "course_enrollments" ("student_id", "status");

ALTER TABLE "course_offering_audits" ADD CONSTRAINT "g00_fk_573" FOREIGN KEY ("course_offering_id") REFERENCES "course_offerings" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_574_course_offering_audits" ON "course_offering_audits" ("course_offering_id");

ALTER TABLE "course_offering_audits" ADD CONSTRAINT "g00_fk_575" FOREIGN KEY ("actor_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_576_course_offering_audits" ON "course_offering_audits" ("actor_id");

CREATE INDEX "g00_577_course_offering_audits" ON "course_offering_audits" ("course_offering_id", "created_at");

ALTER TABLE "topics" ADD CONSTRAINT "g00_fk_578" FOREIGN KEY ("subject_id") REFERENCES "subjects" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_579_topics" ON "topics" ("subject_id");

CREATE UNIQUE INDEX "g00_580_topics" ON "topics" ("subject_id", "name");

CREATE INDEX "g00_581_topics" ON "topics" ("subject_id", "is_active");

CREATE INDEX "g00_582_topics" ON "topics" ("keyword");

ALTER TABLE "class_topics" ADD CONSTRAINT "g00_fk_583" FOREIGN KEY ("course_offering_id") REFERENCES "course_offerings" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_584_class_topics" ON "class_topics" ("course_offering_id");

ALTER TABLE "class_topics" ADD CONSTRAINT "g00_fk_585" FOREIGN KEY ("class_id") REFERENCES "school_classes" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_586_class_topics" ON "class_topics" ("class_id");

ALTER TABLE "class_topics" ADD CONSTRAINT "g00_fk_587" FOREIGN KEY ("subject_id") REFERENCES "subjects" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_588_class_topics" ON "class_topics" ("subject_id");

ALTER TABLE "class_topics" ADD CONSTRAINT "g00_fk_589" FOREIGN KEY ("teacher_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_590_class_topics" ON "class_topics" ("teacher_id");

CREATE UNIQUE INDEX "g00_591_class_topics" ON "class_topics" ("class_id", "subject_id", "name");

CREATE INDEX "g00_592_class_topics" ON "class_topics" ("class_id", "subject_id", "sort_order");

CREATE INDEX "g00_593_class_topics" ON "class_topics" ("course_offering_id", "sort_order");

CREATE INDEX "g00_594_class_topics" ON "class_topics" ("teacher_id", "deleted_at");

CREATE INDEX "g00_595_class_topics" ON "class_topics" ("keyword");

ALTER TABLE "lessons" ADD CONSTRAINT "g00_fk_596" FOREIGN KEY ("topic_id") REFERENCES "class_topics" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_597_lessons" ON "lessons" ("topic_id");

ALTER TABLE "lessons" ADD CONSTRAINT "g00_fk_598" FOREIGN KEY ("created_by") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_599_lessons" ON "lessons" ("created_by");

CREATE INDEX "g00_600_lessons" ON "lessons" ("topic_id", "sort_order");

ALTER TABLE "lms_assignments" ADD CONSTRAINT "g00_fk_601" FOREIGN KEY ("course_offering_id") REFERENCES "course_offerings" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_602_lms_assignments" ON "lms_assignments" ("course_offering_id");

ALTER TABLE "lms_assignments" ADD CONSTRAINT "g00_fk_603" FOREIGN KEY ("lesson_id") REFERENCES "lessons" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_604_lms_assignments" ON "lms_assignments" ("lesson_id");

ALTER TABLE "lms_assignments" ADD CONSTRAINT "g00_fk_605" FOREIGN KEY ("term_id") REFERENCES "terms" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_606_lms_assignments" ON "lms_assignments" ("term_id");

ALTER TABLE "lms_assignments" ADD CONSTRAINT "g00_fk_607" FOREIGN KEY ("created_by") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_608_lms_assignments" ON "lms_assignments" ("created_by");

CREATE INDEX "g00_609_lms_assignments" ON "lms_assignments" ("lesson_id", "created_at");

CREATE INDEX "g00_610_lms_assignments" ON "lms_assignments" ("term_id", "status");

CREATE INDEX "g00_611_lms_assignments" ON "lms_assignments" ("course_offering_id", "status");

CREATE INDEX "g00_612_lms_assignments" ON "lms_assignments" ("due_at", "status");

ALTER TABLE "assignment_recipients" ADD CONSTRAINT "g00_fk_613" FOREIGN KEY ("assignment_id") REFERENCES "lms_assignments" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_614_assignment_recipients" ON "assignment_recipients" ("assignment_id");

ALTER TABLE "assignment_recipients" ADD CONSTRAINT "g00_fk_615" FOREIGN KEY ("student_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_616_assignment_recipients" ON "assignment_recipients" ("student_id");

ALTER TABLE "assignment_recipients" ADD CONSTRAINT "g00_fk_617" FOREIGN KEY ("enrollment_id") REFERENCES "class_student_enrollments" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_618_assignment_recipients" ON "assignment_recipients" ("enrollment_id");

ALTER TABLE "assignment_recipients" ADD CONSTRAINT "g00_fk_619" FOREIGN KEY ("excused_by") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_620_assignment_recipients" ON "assignment_recipients" ("excused_by");

CREATE UNIQUE INDEX "g00_621_assignment_recipients" ON "assignment_recipients" ("assignment_id", "student_id");

CREATE INDEX "g00_622_assignment_recipients" ON "assignment_recipients" ("student_id", "assigned_at");

ALTER TABLE "assignment_submissions" ADD CONSTRAINT "g00_fk_623" FOREIGN KEY ("assignment_id") REFERENCES "lms_assignments" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_624_assignment_submissions" ON "assignment_submissions" ("assignment_id");

ALTER TABLE "assignment_submissions" ADD CONSTRAINT "g00_fk_625" FOREIGN KEY ("student_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_626_assignment_submissions" ON "assignment_submissions" ("student_id");

ALTER TABLE "assignment_submissions" ADD CONSTRAINT "g00_fk_627" FOREIGN KEY ("graded_by") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_628_assignment_submissions" ON "assignment_submissions" ("graded_by");

ALTER TABLE "assignment_submissions" ADD CONSTRAINT "g00_fk_629" FOREIGN KEY ("returned_by") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_630_assignment_submissions" ON "assignment_submissions" ("returned_by");

CREATE UNIQUE INDEX "g00_631_assignment_submissions" ON "assignment_submissions" ("assignment_id", "student_id", "attempt_number");

CREATE UNIQUE INDEX "g00_632_assignment_submissions" ON "assignment_submissions" ("assignment_id", "student_id", "idempotency_key");

CREATE INDEX "g00_633_assignment_submissions" ON "assignment_submissions" ("assignment_id", "submitted_at");

CREATE INDEX "g00_634_assignment_submissions" ON "assignment_submissions" ("student_id", "submitted_at");

ALTER TABLE "submission_files" ADD CONSTRAINT "g00_fk_635" FOREIGN KEY ("assignment_id") REFERENCES "lms_assignments" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_636_submission_files" ON "submission_files" ("assignment_id");

ALTER TABLE "submission_files" ADD CONSTRAINT "g00_fk_637" FOREIGN KEY ("student_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_638_submission_files" ON "submission_files" ("student_id");

ALTER TABLE "submission_files" ADD CONSTRAINT "g00_fk_639" FOREIGN KEY ("submission_id") REFERENCES "assignment_submissions" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_640_submission_files" ON "submission_files" ("submission_id");

CREATE UNIQUE INDEX "g00_641_submission_files" ON "submission_files" ("upload_key");

CREATE INDEX "g00_642_submission_files" ON "submission_files" ("assignment_id", "student_id");

ALTER TABLE "lesson_resources" ADD CONSTRAINT "g00_fk_643" FOREIGN KEY ("lesson_id") REFERENCES "lessons" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_644_lesson_resources" ON "lesson_resources" ("lesson_id");

ALTER TABLE "lesson_resources" ADD CONSTRAINT "g00_fk_645" FOREIGN KEY ("material_id") REFERENCES "learning_materials" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_646_lesson_resources" ON "lesson_resources" ("material_id");

ALTER TABLE "lesson_resources" ADD CONSTRAINT "g00_fk_647" FOREIGN KEY ("created_by") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_648_lesson_resources" ON "lesson_resources" ("created_by");

CREATE INDEX "g00_649_lesson_resources" ON "lesson_resources" ("lesson_id", "sort_order");

ALTER TABLE "student_resource_progress" ADD CONSTRAINT "g00_fk_650" FOREIGN KEY ("student_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_651_student_resource_progress" ON "student_resource_progress" ("student_id");

ALTER TABLE "student_resource_progress" ADD CONSTRAINT "g00_fk_652" FOREIGN KEY ("resource_id") REFERENCES "lesson_resources" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_653_student_resource_progress" ON "student_resource_progress" ("resource_id");

CREATE UNIQUE INDEX "g00_654_student_resource_progress" ON "student_resource_progress" ("student_id", "resource_id");

CREATE INDEX "g00_655_student_resource_progress" ON "student_resource_progress" ("resource_id", "student_id");

ALTER TABLE "student_lesson_completions" ADD CONSTRAINT "g00_fk_656" FOREIGN KEY ("student_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_657_student_lesson_completions" ON "student_lesson_completions" ("student_id");

ALTER TABLE "student_lesson_completions" ADD CONSTRAINT "g00_fk_658" FOREIGN KEY ("lesson_id") REFERENCES "lessons" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_659_student_lesson_completions" ON "student_lesson_completions" ("lesson_id");

CREATE UNIQUE INDEX "g00_660_student_lesson_completions" ON "student_lesson_completions" ("student_id", "lesson_id", "requirement_revision");

CREATE INDEX "g00_661_student_lesson_completions" ON "student_lesson_completions" ("lesson_id", "student_id");

ALTER TABLE "learning_materials" ADD CONSTRAINT "g00_fk_662" FOREIGN KEY ("topic_id") REFERENCES "class_topics" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_663_learning_materials" ON "learning_materials" ("topic_id");

ALTER TABLE "learning_materials" ADD CONSTRAINT "g00_fk_664" FOREIGN KEY ("teacher_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_665_learning_materials" ON "learning_materials" ("teacher_id");

ALTER TABLE "learning_materials" ADD CONSTRAINT "g00_fk_666" FOREIGN KEY ("owner_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_667_learning_materials" ON "learning_materials" ("owner_id");

ALTER TABLE "learning_materials" ADD CONSTRAINT "g00_fk_668" FOREIGN KEY ("subject_id") REFERENCES "subjects" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_669_learning_materials" ON "learning_materials" ("subject_id");

CREATE UNIQUE INDEX "g00_670_learning_materials" ON "learning_materials" ("s3_key");

CREATE INDEX "g00_671_learning_materials" ON "learning_materials" ("topic_id", "status", "deleted_at");

CREATE INDEX "g00_672_learning_materials" ON "learning_materials" ("teacher_id", "deleted_at");

CREATE INDEX "g00_673_learning_materials" ON "learning_materials" ("owner_id", "purpose", "deleted_at");

CREATE INDEX "g00_674_learning_materials" ON "learning_materials" ("content_hash");

CREATE INDEX "g00_675_learning_materials" ON "learning_materials" ("keyword");

ALTER TABLE "learning_material_chunks" ADD CONSTRAINT "g00_fk_676" FOREIGN KEY ("learning_material_id") REFERENCES "learning_materials" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_677_learning_material_chunks" ON "learning_material_chunks" ("learning_material_id");

ALTER TABLE "learning_material_chunks" ADD CONSTRAINT "g00_fk_678" FOREIGN KEY ("teacher_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_679_learning_material_chunks" ON "learning_material_chunks" ("teacher_id");

CREATE UNIQUE INDEX "g00_680_learning_material_chunks" ON "learning_material_chunks" ("learning_material_id", "chunk_index");

ALTER TABLE "learning_material_assignments" ADD CONSTRAINT "g00_fk_681" FOREIGN KEY ("material_id") REFERENCES "learning_materials" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_682_learning_material_assignments" ON "learning_material_assignments" ("material_id");

ALTER TABLE "learning_material_assignments" ADD CONSTRAINT "g00_fk_683" FOREIGN KEY ("topic_id") REFERENCES "class_topics" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_684_learning_material_assignments" ON "learning_material_assignments" ("topic_id");

CREATE UNIQUE INDEX "g00_685_learning_material_assignments" ON "learning_material_assignments" ("material_id", "topic_id");

ALTER TABLE "knowledge_maps" ADD CONSTRAINT "g00_fk_686" FOREIGN KEY ("document_id") REFERENCES "learning_materials" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_687_knowledge_maps" ON "knowledge_maps" ("document_id");

ALTER TABLE "knowledge_maps" ADD CONSTRAINT "g00_fk_688" FOREIGN KEY ("generation_job_id") REFERENCES "ai_generation_jobs" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_689_knowledge_maps" ON "knowledge_maps" ("generation_job_id");

CREATE UNIQUE INDEX "g00_690_knowledge_maps" ON "knowledge_maps" ("document_id", "version");

CREATE INDEX "g00_691_knowledge_maps" ON "knowledge_maps" ("document_id", "status");

ALTER TABLE "knowledge_topics" ADD CONSTRAINT "g00_fk_692" FOREIGN KEY ("knowledge_map_id") REFERENCES "knowledge_maps" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_693_knowledge_topics" ON "knowledge_topics" ("knowledge_map_id");

ALTER TABLE "knowledge_topics" ADD CONSTRAINT "g00_fk_694" FOREIGN KEY ("document_id") REFERENCES "learning_materials" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_695_knowledge_topics" ON "knowledge_topics" ("document_id");

ALTER TABLE "knowledge_topics" ADD CONSTRAINT "g00_fk_696" FOREIGN KEY ("generation_job_id") REFERENCES "ai_generation_jobs" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_697_knowledge_topics" ON "knowledge_topics" ("generation_job_id");

ALTER TABLE "knowledge_topics" ADD CONSTRAINT "g00_fk_698" FOREIGN KEY ("canonical_topic_id") REFERENCES "topics" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_699_knowledge_topics" ON "knowledge_topics" ("canonical_topic_id");

ALTER TABLE "knowledge_topics" ADD CONSTRAINT "g00_fk_700" FOREIGN KEY ("parent_topic_id") REFERENCES "knowledge_topics" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_701_knowledge_topics" ON "knowledge_topics" ("parent_topic_id");

CREATE UNIQUE INDEX "g00_702_knowledge_topics" ON "knowledge_topics" ("knowledge_map_id", "stable_key");

CREATE INDEX "g00_703_knowledge_topics" ON "knowledge_topics" ("knowledge_map_id", "order");

ALTER TABLE "knowledge_concepts" ADD CONSTRAINT "g00_fk_704" FOREIGN KEY ("topic_id") REFERENCES "knowledge_topics" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_705_knowledge_concepts" ON "knowledge_concepts" ("topic_id");

ALTER TABLE "knowledge_concepts" ADD CONSTRAINT "g00_fk_706" FOREIGN KEY ("document_id") REFERENCES "learning_materials" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_707_knowledge_concepts" ON "knowledge_concepts" ("document_id");

ALTER TABLE "knowledge_concepts" ADD CONSTRAINT "g00_fk_708" FOREIGN KEY ("generation_job_id") REFERENCES "ai_generation_jobs" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_709_knowledge_concepts" ON "knowledge_concepts" ("generation_job_id");

CREATE UNIQUE INDEX "g00_710_knowledge_concepts" ON "knowledge_concepts" ("document_id", "stable_key", "version");

CREATE INDEX "g00_711_knowledge_concepts" ON "knowledge_concepts" ("topic_id", "status");

CREATE INDEX "g00_712_knowledge_concepts" ON "knowledge_concepts" ("document_id", "version");

ALTER TABLE "knowledge_concept_relations" ADD CONSTRAINT "g00_fk_713" FOREIGN KEY ("document_id") REFERENCES "learning_materials" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_714_knowledge_concept_relations" ON "knowledge_concept_relations" ("document_id");

ALTER TABLE "knowledge_concept_relations" ADD CONSTRAINT "g00_fk_715" FOREIGN KEY ("generation_job_id") REFERENCES "ai_generation_jobs" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_716_knowledge_concept_relations" ON "knowledge_concept_relations" ("generation_job_id");

ALTER TABLE "knowledge_concept_relations" ADD CONSTRAINT "g00_fk_717" FOREIGN KEY ("from_concept_id") REFERENCES "knowledge_concepts" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_718_knowledge_concept_relations" ON "knowledge_concept_relations" ("from_concept_id");

ALTER TABLE "knowledge_concept_relations" ADD CONSTRAINT "g00_fk_719" FOREIGN KEY ("to_concept_id") REFERENCES "knowledge_concepts" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_720_knowledge_concept_relations" ON "knowledge_concept_relations" ("to_concept_id");

CREATE UNIQUE INDEX "g00_721_knowledge_concept_relations" ON "knowledge_concept_relations" ("from_concept_id", "to_concept_id", "type");

CREATE INDEX "g00_722_knowledge_concept_relations" ON "knowledge_concept_relations" ("to_concept_id", "type");

ALTER TABLE "flashcards" ADD CONSTRAINT "g00_fk_723" FOREIGN KEY ("document_id") REFERENCES "learning_materials" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_724_flashcards" ON "flashcards" ("document_id");

ALTER TABLE "flashcards" ADD CONSTRAINT "g00_fk_725" FOREIGN KEY ("concept_id") REFERENCES "knowledge_concepts" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_726_flashcards" ON "flashcards" ("concept_id");

ALTER TABLE "flashcards" ADD CONSTRAINT "g00_fk_727" FOREIGN KEY ("generation_job_id") REFERENCES "ai_generation_jobs" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_728_flashcards" ON "flashcards" ("generation_job_id");

CREATE INDEX "g00_729_flashcards" ON "flashcards" ("document_id", "concept_id");

CREATE INDEX "g00_730_flashcards" ON "flashcards" ("concept_id", "status");

ALTER TABLE "learning_events" ADD CONSTRAINT "g00_fk_731" FOREIGN KEY ("student_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_732_learning_events" ON "learning_events" ("student_id");

ALTER TABLE "learning_events" ADD CONSTRAINT "g00_fk_733" FOREIGN KEY ("concept_id") REFERENCES "knowledge_concepts" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_734_learning_events" ON "learning_events" ("concept_id");

ALTER TABLE "learning_events" ADD CONSTRAINT "g00_fk_735" FOREIGN KEY ("document_id") REFERENCES "learning_materials" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_736_learning_events" ON "learning_events" ("document_id");

ALTER TABLE "learning_events" ADD CONSTRAINT "g00_fk_737" FOREIGN KEY ("flashcard_id") REFERENCES "flashcards" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_738_learning_events" ON "learning_events" ("flashcard_id");

ALTER TABLE "learning_events" ADD CONSTRAINT "g00_fk_739" FOREIGN KEY ("exam_id") REFERENCES "exams" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_740_learning_events" ON "learning_events" ("exam_id");

ALTER TABLE "learning_events" ADD CONSTRAINT "g00_fk_741" FOREIGN KEY ("attempt_id") REFERENCES "exam_attempts" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_742_learning_events" ON "learning_events" ("attempt_id");

ALTER TABLE "learning_events" ADD CONSTRAINT "g00_fk_743" FOREIGN KEY ("recommendation_id") REFERENCES "recommendations" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_744_learning_events" ON "learning_events" ("recommendation_id");

CREATE UNIQUE INDEX "g00_745_learning_events" ON "learning_events" ("student_id", "client_event_id");

CREATE INDEX "g00_746_learning_events" ON "learning_events" ("student_id", "created_at");

CREATE INDEX "g00_747_learning_events" ON "learning_events" ("student_id", "concept_id", "created_at");

CREATE INDEX "g00_748_learning_events" ON "learning_events" ("document_id", "created_at");

CREATE INDEX "g00_749_learning_events" ON "learning_events" ("event_type", "mastery_processed_at", "created_at");

ALTER TABLE "concept_masteries" ADD CONSTRAINT "g00_fk_750" FOREIGN KEY ("student_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_751_concept_masteries" ON "concept_masteries" ("student_id");

ALTER TABLE "concept_masteries" ADD CONSTRAINT "g00_fk_752" FOREIGN KEY ("concept_id") REFERENCES "knowledge_concepts" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_753_concept_masteries" ON "concept_masteries" ("concept_id");

CREATE UNIQUE INDEX "g00_754_concept_masteries" ON "concept_masteries" ("student_id", "concept_id");

CREATE INDEX "g00_755_concept_masteries" ON "concept_masteries" ("student_id", "mastery_score");

CREATE INDEX "g00_756_concept_masteries" ON "concept_masteries" ("student_id", "next_review_at");

ALTER TABLE "review_schedules" ADD CONSTRAINT "g00_fk_757" FOREIGN KEY ("student_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_758_review_schedules" ON "review_schedules" ("student_id");

ALTER TABLE "review_schedules" ADD CONSTRAINT "g00_fk_759" FOREIGN KEY ("flashcard_id") REFERENCES "flashcards" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_760_review_schedules" ON "review_schedules" ("flashcard_id");

CREATE UNIQUE INDEX "g00_761_review_schedules" ON "review_schedules" ("student_id", "flashcard_id");

CREATE INDEX "g00_762_review_schedules" ON "review_schedules" ("student_id", "next_review_at");

ALTER TABLE "recommendations" ADD CONSTRAINT "g00_fk_763" FOREIGN KEY ("student_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_764_recommendations" ON "recommendations" ("student_id");

ALTER TABLE "recommendations" ADD CONSTRAINT "g00_fk_765" FOREIGN KEY ("document_id") REFERENCES "learning_materials" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_766_recommendations" ON "recommendations" ("document_id");

ALTER TABLE "recommendations" ADD CONSTRAINT "g00_fk_767" FOREIGN KEY ("concept_id") REFERENCES "knowledge_concepts" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_768_recommendations" ON "recommendations" ("concept_id");

ALTER TABLE "recommendations" ADD CONSTRAINT "g00_fk_769" FOREIGN KEY ("source_analysis_id") REFERENCES "study_analyses" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_770_recommendations" ON "recommendations" ("source_analysis_id");

CREATE INDEX "g00_771_recommendations" ON "recommendations" ("student_id", "status", "priority");

CREATE INDEX "g00_772_recommendations" ON "recommendations" ("student_id", "document_id", "status");

ALTER TABLE "ai_generation_jobs" ADD CONSTRAINT "g00_fk_773" FOREIGN KEY ("document_id") REFERENCES "learning_materials" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_774_ai_generation_jobs" ON "ai_generation_jobs" ("document_id");

ALTER TABLE "ai_generation_jobs" ADD CONSTRAINT "g00_fk_775" FOREIGN KEY ("owner_student_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_776_ai_generation_jobs" ON "ai_generation_jobs" ("owner_student_id");

CREATE UNIQUE INDEX "g00_777_ai_generation_jobs" ON "ai_generation_jobs" ("idempotency_key");

CREATE INDEX "g00_778_ai_generation_jobs" ON "ai_generation_jobs" ("document_id", "status");

CREATE INDEX "g00_779_ai_generation_jobs" ON "ai_generation_jobs" ("document_id", "source_fingerprint", "prompt_version");

CREATE INDEX "g00_780_ai_generation_jobs" ON "ai_generation_jobs" ("owner_student_id", "status", "created_at");

CREATE INDEX "g00_781_ai_generation_jobs" ON "ai_generation_jobs" ("kind", "status", "next_attempt_at", "created_at");

CREATE INDEX "g00_782_ai_generation_jobs" ON "ai_generation_jobs" ("status", "lease_until");

ALTER TABLE "auth_otp_challenges" ADD CONSTRAINT "g00_fk_783" FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE NO ACTION DEFERRABLE INITIALLY IMMEDIATE;

CREATE INDEX "g00_784_auth_otp_challenges" ON "auth_otp_challenges" ("user_id");

CREATE UNIQUE INDEX "g00_785_study_analyses" ON "study_analyses" ("attempt_id") WHERE "attempt_id" IS NOT NULL;

CREATE UNIQUE INDEX "g00_786_study_analyses" ON "study_analyses" ("attempt_id") WHERE attempt_id IS NOT NULL;

CREATE UNIQUE INDEX "g00_787_academic_years" ON "academic_years" ("is_active") WHERE is_active AND deleted_at IS NULL;

CREATE UNIQUE INDEX "g00_788_terms" ON "terms" ("academic_year_id") WHERE is_active AND deleted_at IS NULL;

CREATE UNIQUE INDEX "g00_789_exam_attempts" ON "exam_attempts" ("exam_id", "student_id") WHERE status = 'IN_PROGRESS';

ALTER TABLE "academic_years" ADD CHECK (starts_at < ends_at);

ALTER TABLE "terms" ADD CHECK (starts_at < ends_at);

ALTER TABLE class_student_enrollments ADD CHECK (left_at IS NULL OR left_at >= joined_at);
