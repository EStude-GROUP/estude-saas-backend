CREATE TABLE exam_class_analyses(
 exam_id uuid PRIMARY KEY REFERENCES exams(id), teacher_id uuid NOT NULL REFERENCES users(id), session_id uuid NOT NULL REFERENCES refresh_sessions(id), operation_id uuid NOT NULL UNIQUE,
 status text NOT NULL CHECK(status IN('QUEUED','PROCESSING','READY','FAILED')), input_hash text NOT NULL, input jsonb NOT NULL, result jsonb, result_hash text,
 lease_token uuid, lease_until timestamptz, attempts integer NOT NULL DEFAULT 0 CHECK(attempts BETWEEN 0 AND 3),
 requested_at timestamptz NOT NULL DEFAULT now(), started_at timestamptz, completed_at timestamptz, error text
);
CREATE INDEX class_analysis_recovery ON exam_class_analyses(lease_until) WHERE status='PROCESSING';
ALTER TABLE exam_class_analyses ADD COLUMN result_snapshot jsonb;
CREATE TABLE exam_list_analyses(
 id uuid PRIMARY KEY, teacher_id uuid NOT NULL REFERENCES users(id), class_id uuid NOT NULL REFERENCES school_classes(id), input_hash text NOT NULL,
 result jsonb NOT NULL, created_at timestamptz NOT NULL DEFAULT now(), UNIQUE(teacher_id,class_id,input_hash)
);
