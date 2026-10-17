-- G08 additive extension of the accepted source grade core.
ALTER TABLE gradebooks DROP CONSTRAINT gradebooks_result_mode_check;
UPDATE gradebooks SET result_mode='LEGACY' WHERE result_mode='OFFICIAL';
ALTER TABLE gradebooks ADD CHECK(result_mode IN('INTERNAL','LEGACY'));
ALTER TABLE gradebooks ADD COLUMN assessment_mode text NOT NULL DEFAULT 'NUMERIC' CHECK(assessment_mode IN('NUMERIC','COMMENT'));
ALTER TABLE gradebooks ADD COLUMN annual_periods integer NOT NULL DEFAULT 35 CHECK(annual_periods BETWEEN 35 AND 1000);
ALTER TABLE gradebooks ADD COLUMN specialized boolean NOT NULL DEFAULT false;
ALTER TABLE gradebooks ADD COLUMN policy_version integer NOT NULL DEFAULT 1;
ALTER TABLE gradebooks ADD COLUMN updated_by_id uuid REFERENCES users(id);
ALTER TABLE gradebooks ADD CHECK(assessment_mode<>'COMMENT' OR NOT specialized);
ALTER TABLE grade_items DROP CONSTRAINT grade_items_source_type_check;
ALTER TABLE grade_items DROP CONSTRAINT grade_items_check;
ALTER TABLE grade_items ADD CHECK(source_type IN('ASSIGNMENT','EXAM','MANUAL','LEGACY'));
ALTER TABLE grade_items ALTER COLUMN source_id DROP NOT NULL;
ALTER TABLE grade_items ADD CHECK((source_type IN('ASSIGNMENT','EXAM') AND source_id IS NOT NULL AND source_key=source_type||':'||source_id::text) OR (source_type IN('MANUAL','LEGACY') AND source_id IS NULL AND source_key LIKE source_type||':%'));
ALTER TABLE grade_items ADD COLUMN created_at timestamptz NOT NULL DEFAULT now();
ALTER TABLE student_grades DROP CONSTRAINT student_grades_check;
ALTER TABLE student_grades ADD COLUMN assessment_value text CHECK(assessment_value IN('PASS','FAIL'));
ALTER TABLE student_grades ADD COLUMN published_assessment_value text CHECK(published_assessment_value IN('PASS','FAIL'));
ALTER TABLE student_grades ADD CHECK((evaluation_status='GRADED' AND ((raw_score IS NOT NULL AND raw_score BETWEEN 0 AND max_score_snapshot AND assessment_value IS NULL) OR (raw_score IS NULL AND assessment_value IS NOT NULL))) OR (evaluation_status<>'GRADED' AND raw_score IS NULL AND assessment_value IS NULL));
CREATE TABLE grade_slot_mappings(id uuid PRIMARY KEY,gradebook_id uuid NOT NULL REFERENCES gradebooks(id),grade_item_id uuid NOT NULL UNIQUE REFERENCES grade_items(id),slot_key text NOT NULL CHECK(slot_key IN('TX1','TX2','TX3','TX4','TX5','GK','CK')),mapped_by_id uuid NOT NULL REFERENCES users(id),created_at timestamptz NOT NULL DEFAULT now(),UNIQUE(gradebook_id,slot_key));
CREATE TABLE gradebook_student_comments(id uuid PRIMARY KEY,gradebook_id uuid NOT NULL REFERENCES gradebooks(id),student_id uuid NOT NULL REFERENCES users(id),comment text NOT NULL DEFAULT '' CHECK(char_length(comment)<=2000),updated_by_id uuid NOT NULL REFERENCES users(id),updated_at timestamptz NOT NULL DEFAULT now(),UNIQUE(gradebook_id,student_id));
CREATE TABLE student_grade_records(id uuid PRIMARY KEY,gradebook_id uuid NOT NULL REFERENCES gradebooks(id),student_id uuid NOT NULL REFERENCES users(id),marks jsonb NOT NULL,comment text NOT NULL DEFAULT '',updated_at timestamptz NOT NULL DEFAULT now(),UNIQUE(gradebook_id,student_id));
ALTER TABLE grade_record_audits ADD COLUMN gradebook_id uuid REFERENCES gradebooks(id);
CREATE TABLE student_lesson_completions(id uuid PRIMARY KEY,student_id uuid NOT NULL REFERENCES users(id),lesson_id uuid NOT NULL REFERENCES lessons(id),requirement_revision bigint NOT NULL,requirement_snapshot jsonb NOT NULL,completed_at timestamptz NOT NULL,UNIQUE(student_id,lesson_id,requirement_revision));
CREATE INDEX lesson_completion_history ON student_lesson_completions(student_id,lesson_id,completed_at DESC);
CREATE TABLE progress_audits(id uuid PRIMARY KEY,student_id uuid NOT NULL REFERENCES users(id),lesson_id uuid NOT NULL REFERENCES lessons(id),action text NOT NULL,requirement_revision bigint NOT NULL,created_at timestamptz NOT NULL DEFAULT now());

-- Historical unclassified sources may be reviewed once; normal source commands
-- still accept only the four classified purposes. Published snapshots stay frozen.
ALTER TABLE lms_assignments DROP CONSTRAINT lms_assignments_assessment_purpose_check;
ALTER TABLE lms_assignments ADD CHECK(assessment_purpose IN('REGULAR','PRACTICE','MOCK_MIDTERM','MOCK_FINAL','LEGACY_REVIEW'));
ALTER TABLE exams DROP CONSTRAINT exams_assessment_purpose_check;
ALTER TABLE exams ADD CHECK(assessment_purpose IN('REGULAR','PRACTICE','MOCK_MIDTERM','MOCK_FINAL','LEGACY_REVIEW'));
CREATE OR REPLACE FUNCTION assignment_preserve_source() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF TG_TABLE_NAME='assignment_submissions' THEN
  IF (to_jsonb(OLD)-ARRAY['score','feedback','graded_by','graded_at','returned_score','returned_feedback','returned_by','returned_at','status','revision','updated_at']) IS DISTINCT FROM (to_jsonb(NEW)-ARRAY['score','feedback','graded_by','graded_at','returned_score','returned_feedback','returned_by','returned_at','status','revision','updated_at']) THEN RAISE EXCEPTION 'Immutable submission snapshot' USING ERRCODE='23514';END IF;
 ELSE
  IF OLD.lesson_id<>NEW.lesson_id OR OLD.created_by<>NEW.created_by OR OLD.published_at IS NOT NULL AND (OLD.published_at IS DISTINCT FROM NEW.published_at OR OLD.published_snapshot IS DISTINCT FROM NEW.published_snapshot OR OLD.term_id<>NEW.term_id OR OLD.max_score<>NEW.max_score OR (OLD.assessment_purpose<>NEW.assessment_purpose AND OLD.assessment_purpose<>'LEGACY_REVIEW') OR OLD.submission_type<>NEW.submission_type OR OLD.allow_resubmit<>NEW.allow_resubmit OR OLD.max_attempts IS DISTINCT FROM NEW.max_attempts OR NEW.deleted_at IS NOT NULL) THEN RAISE EXCEPTION 'Immutable published assignment context' USING ERRCODE='23514';END IF;
 END IF;RETURN NEW;END $$;
