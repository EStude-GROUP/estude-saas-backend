-- Additional practice is appended to its original bundle so existing IDs and progress survive.
ALTER TABLE study_generation_jobs ADD COLUMN base_bundle_id uuid REFERENCES study_bundles(id);
ALTER TABLE study_generation_jobs ADD COLUMN practice_kind text NOT NULL DEFAULT '' CHECK(practice_kind IN ('','FLASHCARDS','QUESTIONS'));
ALTER TABLE study_generation_jobs ADD CHECK((base_bundle_id IS NULL) = (practice_kind=''));
CREATE UNIQUE INDEX study_one_practice_generation ON study_generation_jobs(base_bundle_id) WHERE base_bundle_id IS NOT NULL AND status IN ('PENDING','PROCESSING');

CREATE TABLE study_practice_batches (
 id uuid PRIMARY KEY REFERENCES study_generation_jobs(id),
 bundle_id uuid NOT NULL REFERENCES study_bundles(id),
 owner_id uuid NOT NULL REFERENCES users(id),
 generation_version integer NOT NULL CHECK(generation_version>0),
 payload jsonb NOT NULL CHECK(jsonb_typeof(payload)='object'),
 created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(bundle_id,generation_version)
);
