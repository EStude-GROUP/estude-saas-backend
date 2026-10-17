-- Study Coach owns student practice artifacts separately from official exams.
ALTER TABLE private_objects DROP CONSTRAINT private_objects_purpose_check;
ALTER TABLE private_objects ADD CHECK(purpose IN('GENERIC','AVATAR','CONTENT','ASSIGNMENT','QUESTION','CHAT','STUDY'));
ALTER TABLE private_objects ADD CHECK(purpose<>'STUDY' OR (mime_type='application/pdf' AND size<=10485760));
CREATE TABLE study_materials(
 id uuid PRIMARY KEY, owner_id uuid NOT NULL REFERENCES users(id), subject_id uuid NOT NULL REFERENCES subjects(id), object_id uuid NOT NULL UNIQUE REFERENCES private_objects(id),
 title text NOT NULL, mime_type text NOT NULL DEFAULT 'application/pdf', size bigint NOT NULL CHECK(size BETWEEN 1 AND 10485760),
 upload_status text NOT NULL CHECK(upload_status IN('PENDING','READY')), processing_status text NOT NULL DEFAULT 'PENDING' CHECK(processing_status IN('PENDING','PROCESSING','COMPLETED','FAILED','CANCELLED')),
 version integer NOT NULL DEFAULT 1 CHECK(version>0), generation_id uuid, failure_code text, page_count integer, processed_at timestamptz, deleted_at timestamptz,
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX study_owner ON study_materials(owner_id,created_at DESC) WHERE deleted_at IS NULL;
CREATE TABLE study_generation_jobs(
 id uuid PRIMARY KEY, owner_id uuid NOT NULL REFERENCES users(id), session_id uuid NOT NULL REFERENCES refresh_sessions(id), material_id uuid NOT NULL REFERENCES study_materials(id),
 content_version integer NOT NULL, generation_version integer NOT NULL, source_hash text NOT NULL,
 status text NOT NULL CHECK(status IN('PENDING','PROCESSING','COMPLETED','FAILED','CANCELLED')), lease_token uuid, lease_until timestamptz,
 reservation_id uuid, attempts integer NOT NULL DEFAULT 0 CHECK(attempts BETWEEN 0 AND 3), model text NOT NULL,
 error_code text, retryable boolean NOT NULL DEFAULT false, completed_at timestamptz, created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(material_id,generation_version)
);
ALTER TABLE study_materials ADD FOREIGN KEY(generation_id) REFERENCES study_generation_jobs(id);
CREATE INDEX study_jobs_recover ON study_generation_jobs(lease_until) WHERE status='PROCESSING';
CREATE TABLE study_bundles(
 id uuid PRIMARY KEY REFERENCES study_generation_jobs(id), material_id uuid NOT NULL REFERENCES study_materials(id), owner_id uuid NOT NULL REFERENCES users(id),
 generation_version integer NOT NULL, source_hash text NOT NULL, model text NOT NULL, payload jsonb NOT NULL CHECK(jsonb_typeof(payload)='object'),
 created_at timestamptz NOT NULL DEFAULT now(), UNIQUE(material_id,generation_version)
);
CREATE TABLE study_learning_events(
 id uuid PRIMARY KEY, owner_id uuid NOT NULL REFERENCES users(id), material_id uuid NOT NULL REFERENCES study_materials(id),
 client_key text NOT NULL CHECK(length(client_key) BETWEEN 1 AND 128), kind text NOT NULL, payload_hash text NOT NULL, result jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(), UNIQUE(owner_id,client_key)
);
CREATE TABLE study_review_schedules(
 owner_id uuid NOT NULL REFERENCES users(id), flashcard_id uuid NOT NULL, bundle_id uuid NOT NULL REFERENCES study_bundles(id),
 interval_days integer NOT NULL CHECK(interval_days>=0), ease_factor numeric NOT NULL CHECK(ease_factor>=1.3), repetitions integer NOT NULL CHECK(repetitions>=0), lapses integer NOT NULL CHECK(lapses>=0),
 last_rating integer CHECK(last_rating BETWEEN 1 AND 4), last_reviewed_at timestamptz, next_review_at timestamptz NOT NULL,
 PRIMARY KEY(owner_id,flashcard_id)
);
CREATE TABLE study_concept_masteries(
 owner_id uuid NOT NULL REFERENCES users(id), concept_id uuid NOT NULL, bundle_id uuid NOT NULL REFERENCES study_bundles(id),
 correct_evidence numeric NOT NULL DEFAULT 0 CHECK(correct_evidence>=0), incorrect_evidence numeric NOT NULL DEFAULT 0 CHECK(incorrect_evidence>=0), updated_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(owner_id,concept_id)
);
CREATE TABLE study_quiz_attempts(
 id uuid PRIMARY KEY, owner_id uuid NOT NULL REFERENCES users(id), bundle_id uuid NOT NULL REFERENCES study_bundles(id), material_id uuid NOT NULL REFERENCES study_materials(id),
 status text NOT NULL CHECK(status IN('IN_PROGRESS','SUBMITTED')), questions jsonb NOT NULL, answers jsonb NOT NULL DEFAULT '[]', result jsonb,
 started_at timestamptz NOT NULL DEFAULT now(), submitted_at timestamptz, updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX study_one_active_attempt ON study_quiz_attempts(owner_id,bundle_id) WHERE status='IN_PROGRESS';
CREATE TABLE study_insights(
 id uuid PRIMARY KEY, owner_id uuid NOT NULL REFERENCES users(id), scope text NOT NULL CHECK(scope IN('DOCUMENT','STUDENT')), material_id uuid REFERENCES study_materials(id), input_hash text NOT NULL,
 payload jsonb NOT NULL, created_at timestamptz NOT NULL DEFAULT now(), UNIQUE(owner_id,scope,input_hash)
);
