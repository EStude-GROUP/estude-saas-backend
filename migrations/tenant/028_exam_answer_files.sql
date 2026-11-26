-- Photographed handwritten answers for essay questions (Maths/Physics/Chemistry...).
-- The photo is private object storage owned by the student's attempt; only the student
-- and the teachers of the exam's class can open it. Rows are never reused across attempts.
ALTER TABLE private_objects DROP CONSTRAINT private_objects_purpose_check;
ALTER TABLE private_objects ADD CHECK(purpose IN('GENERIC','AVATAR','CONTENT','ASSIGNMENT','QUESTION','CHAT','STUDY','EXAM_ANSWER'));
ALTER TABLE private_objects ADD CHECK(purpose<>'EXAM_ANSWER' OR size<=10485760);

CREATE TABLE exam_answer_files(
 id uuid PRIMARY KEY,
 attempt_id uuid NOT NULL REFERENCES exam_attempts(id),
 exam_id uuid NOT NULL REFERENCES exams(id),
 question_id uuid NOT NULL,
 student_id uuid NOT NULL REFERENCES users(id),
 object_id uuid NOT NULL UNIQUE REFERENCES private_objects(id),
 original_name text NOT NULL CHECK(char_length(original_name) BETWEEN 1 AND 255),
 mime_type text NOT NULL CHECK(mime_type IN('image/jpeg','image/png','image/webp')),
 size bigint NOT NULL CHECK(size BETWEEN 1 AND 10485760),
 sha256 text,
 status text NOT NULL CHECK(status IN('PENDING','READY')),
 retired_at timestamptz,
 revision bigint NOT NULL DEFAULT 0,
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX exam_answer_files_attempt ON exam_answer_files(attempt_id,question_id,created_at,id) WHERE retired_at IS NULL;
CREATE INDEX exam_answer_files_retention ON exam_answer_files(created_at) WHERE retired_at IS NULL;
