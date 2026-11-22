-- Each worker task handles one small batch. Questions, progress and the next
-- outbox event commit together, so redelivery cannot duplicate a batch.
CREATE TABLE ai_question_jobs (
 id uuid PRIMARY KEY,
 teacher_id uuid NOT NULL REFERENCES users(id),
 session_id uuid NOT NULL REFERENCES refresh_sessions(id),
 client_key text NOT NULL,
 input jsonb NOT NULL,
 source_hash text NOT NULL,
 instruction text NOT NULL,
 status text NOT NULL CHECK(status IN('QUEUED','PROCESSING','READY','FAILED')),
 quantity integer NOT NULL CHECK(quantity BETWEEN 1 AND 200),
 completed integer NOT NULL DEFAULT 0 CHECK(completed>=0 AND completed<=quantity),
 question_ids jsonb NOT NULL DEFAULT '[]' CHECK(jsonb_typeof(question_ids)='array'),
 dispatch_id uuid NOT NULL,
 attempts integer NOT NULL DEFAULT 0 CHECK(attempts BETWEEN 0 AND 3),
 lease_token uuid, lease_until timestamptz,
 error_code text,
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(teacher_id,client_key)
);
CREATE INDEX ai_question_jobs_owner ON ai_question_jobs(teacher_id,created_at DESC);
CREATE INDEX ai_question_jobs_recovery ON ai_question_jobs(updated_at) WHERE status IN('QUEUED','PROCESSING');
ALTER TABLE ai_question_settings DROP CONSTRAINT ai_question_settings_max_questions_check;
ALTER TABLE ai_question_settings ADD CHECK(max_questions BETWEEN 1 AND 200);
ALTER TABLE ai_question_settings ALTER COLUMN max_questions SET DEFAULT 200;
ALTER TABLE ai_question_settings DROP CONSTRAINT ai_question_settings_default_quantity_check;
ALTER TABLE ai_question_settings ADD CHECK(default_quantity BETWEEN 1 AND 200);
-- 100 was the former ceiling and default; preserve any lower school limit.
UPDATE ai_question_settings SET max_questions=200 WHERE max_questions=100;
