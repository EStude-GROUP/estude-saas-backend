-- A paper groups durable question jobs; workers keep processing after the teacher leaves.
CREATE TABLE ai_exam_sets (
 id uuid PRIMARY KEY,
 teacher_id uuid NOT NULL REFERENCES users(id),
 client_key text NOT NULL,
 input jsonb NOT NULL,
 units jsonb NOT NULL CHECK(jsonb_typeof(units)='array'),
 folder_id uuid REFERENCES question_folders(id) ON DELETE SET NULL,
 folder_name text NOT NULL DEFAULT '',
 items jsonb NOT NULL DEFAULT '[]' CHECK(jsonb_typeof(items)='array'),
 approved_at timestamptz,
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(teacher_id,client_key)
);
CREATE INDEX ai_exam_sets_owner ON ai_exam_sets(teacher_id,created_at DESC);
ALTER TABLE ai_question_jobs ADD COLUMN exam_set_id uuid REFERENCES ai_exam_sets(id);
CREATE INDEX ai_question_jobs_exam_set ON ai_question_jobs(exam_set_id) WHERE exam_set_id IS NOT NULL;
