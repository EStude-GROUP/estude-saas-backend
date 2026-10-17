-- G03: fresh school data. All timestamps are instants; intervals are [start,end).
CREATE TABLE academic_years (
 id uuid PRIMARY KEY, name text NOT NULL CHECK(char_length(name)>=4),
 starts_at timestamptz NOT NULL, ends_at timestamptz NOT NULL CHECK(ends_at>starts_at),
 date_boundary_mode text NOT NULL DEFAULT 'EXCLUSIVE' CHECK(date_boundary_mode='EXCLUSIVE'),
 status text NOT NULL CHECK(status IN('UPCOMING','ACTIVE','COMPLETED')),
 is_active boolean NOT NULL CHECK(is_active=(status='ACTIVE')),
 deleted_at timestamptz, created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX one_active_year ON academic_years((true)) WHERE status='ACTIVE' AND deleted_at IS NULL;
CREATE TABLE terms (
 id uuid PRIMARY KEY, academic_year_id uuid NOT NULL REFERENCES academic_years(id), name text NOT NULL CHECK(char_length(name)>=2),
 starts_at timestamptz NOT NULL, ends_at timestamptz NOT NULL CHECK(ends_at>starts_at),
 date_boundary_mode text NOT NULL DEFAULT 'EXCLUSIVE' CHECK(date_boundary_mode='EXCLUSIVE'),
 display_order integer NOT NULL CHECK(display_order IN(1,2)),
 status text NOT NULL CHECK(status IN('UPCOMING','ACTIVE','COMPLETED','LOCKED')),
 is_active boolean NOT NULL CHECK(is_active=(status='ACTIVE')), grade_revision bigint NOT NULL DEFAULT 0,
 deleted_at timestamptz, created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(id,academic_year_id)
);
CREATE UNIQUE INDEX one_active_term ON terms(academic_year_id) WHERE status='ACTIVE' AND deleted_at IS NULL;
CREATE UNIQUE INDEX term_order_live ON terms(academic_year_id,display_order) WHERE deleted_at IS NULL;
CREATE TABLE subjects (
 id uuid PRIMARY KEY, code text NOT NULL CHECK(char_length(code)>=2), name text NOT NULL CHECK(char_length(name)>=2),
 vietnamese_name text NOT NULL CHECK(char_length(vietnamese_name)>=2), description text NOT NULL DEFAULT '', keyword text NOT NULL DEFAULT '',
 is_active boolean NOT NULL DEFAULT true, created_by_id uuid REFERENCES users(id), deleted_at timestamptz,
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX subjects_code_unique ON subjects(lower(code));
CREATE TABLE grade_components (
 id uuid PRIMARY KEY, subject_id uuid NOT NULL REFERENCES subjects(id), code text NOT NULL CHECK(code IN('TX','GK','CK')),
 name text NOT NULL CHECK(char_length(name)>=2), required_columns integer NOT NULL,
 weight numeric NOT NULL, teacher_can_configure_calculation boolean NOT NULL DEFAULT false CHECK(NOT teacher_can_configure_calculation),
 sort_order integer NOT NULL DEFAULT 0 CHECK(sort_order>=0), is_active boolean NOT NULL DEFAULT true, deleted_at timestamptz,
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), UNIQUE(subject_id,code),
 CHECK((code='TX' AND weight=1 AND required_columns IN(2,3,4)) OR (code='GK' AND weight=2 AND required_columns=1) OR (code='CK' AND weight=3 AND required_columns=1))
);
CREATE TABLE school_classes (
 id uuid PRIMARY KEY, academic_year_id uuid NOT NULL REFERENCES academic_years(id),
 code text NOT NULL CHECK(char_length(code)>=2), name text NOT NULL CHECK(char_length(name)>=2), keyword text NOT NULL DEFAULT '',
 is_active boolean NOT NULL DEFAULT true, deleted_at timestamptz,
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(academic_year_id,code), UNIQUE(id,academic_year_id)
);
CREATE TABLE class_teacher_assignments (
 id uuid PRIMARY KEY, class_id uuid NOT NULL REFERENCES school_classes(id), teacher_id uuid NOT NULL REFERENCES users(id),
 assigned_at timestamptz NOT NULL, ended_at timestamptz CHECK(ended_at>=assigned_at),
 is_active boolean NOT NULL DEFAULT true CHECK(is_active=(ended_at IS NULL)),
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX one_homeroom_teacher ON class_teacher_assignments(class_id) WHERE ended_at IS NULL;
CREATE INDEX homeroom_scope_history ON class_teacher_assignments(teacher_id,class_id,assigned_at,ended_at);
CREATE TABLE class_student_enrollments (
 id uuid PRIMARY KEY, class_id uuid NOT NULL, academic_year_id uuid NOT NULL REFERENCES academic_years(id), student_id uuid NOT NULL REFERENCES users(id),
 joined_at timestamptz NOT NULL, left_at timestamptz CHECK(left_at>=joined_at),
 is_active boolean NOT NULL DEFAULT true CHECK(is_active=(left_at IS NULL)),
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
 FOREIGN KEY(class_id,academic_year_id) REFERENCES school_classes(id,academic_year_id)
);
CREATE UNIQUE INDEX one_student_class_per_year ON class_student_enrollments(student_id,academic_year_id) WHERE left_at IS NULL;
CREATE INDEX student_scope_history ON class_student_enrollments(class_id,student_id,joined_at,left_at);
CREATE TABLE subject_teacher_assignments (
 id uuid PRIMARY KEY, class_id uuid NOT NULL REFERENCES school_classes(id), subject_id uuid NOT NULL REFERENCES subjects(id), teacher_id uuid NOT NULL REFERENCES users(id),
 effective_from timestamptz NOT NULL, effective_to timestamptz CHECK(effective_to>=effective_from), keyword text NOT NULL DEFAULT '',
 is_active boolean NOT NULL DEFAULT true CHECK(is_active=(effective_to IS NULL)),
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX one_subject_teacher ON subject_teacher_assignments(class_id,subject_id) WHERE effective_to IS NULL;
CREATE INDEX subject_teacher_scope_history ON subject_teacher_assignments(teacher_id,class_id,subject_id,effective_from,effective_to);
CREATE TABLE system_parent_link_settings (
 key text PRIMARY KEY CHECK(key='default'), require_approval boolean NOT NULL DEFAULT false,
 updated_by_id uuid REFERENCES users(id), updated_at timestamptz
);
INSERT INTO system_parent_link_settings(key) VALUES('default');
CREATE TABLE parent_student_links (
 id uuid PRIMARY KEY, parent_id uuid NOT NULL REFERENCES users(id), student_id uuid NOT NULL REFERENCES users(id),
 status text NOT NULL CHECK(status IN('PENDING','ACTIVE','REJECTED','REVOKED')),
 relationship_type text NOT NULL CHECK(relationship_type IN('FATHER','MOTHER','GUARDIAN','OTHER')), note text CHECK(char_length(note)<=500),
 revision bigint NOT NULL DEFAULT 1 CHECK(revision>0), created_by_id uuid NOT NULL REFERENCES users(id),
 approved_by_id uuid REFERENCES users(id), approved_at timestamptz, revoked_by_id uuid REFERENCES users(id), revoked_at timestamptz,
 rejected_by_id uuid REFERENCES users(id), rejected_at timestamptz,
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), UNIQUE(parent_id,student_id), CHECK(parent_id<>student_id)
);
CREATE INDEX parent_live_scope ON parent_student_links(parent_id,student_id) WHERE status='ACTIVE';
CREATE TABLE parent_student_link_audits (
 id uuid PRIMARY KEY, link_id uuid NOT NULL REFERENCES parent_student_links(id), parent_id uuid NOT NULL REFERENCES users(id), student_id uuid NOT NULL REFERENCES users(id),
 actor_id uuid NOT NULL REFERENCES users(id), action text NOT NULL, revision bigint NOT NULL, status text NOT NULL, relationship_type text NOT NULL, note text,
 created_at timestamptz NOT NULL DEFAULT now(), UNIQUE(link_id,revision)
);
CREATE TABLE academic_audits (
 id uuid PRIMARY KEY, actor_id uuid NOT NULL REFERENCES users(id), aggregate_id uuid NOT NULL, action text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);
-- Durable invalidation versions, advanced by an inbox-protected worker. Authorization
-- ALWAYS reads the source tables in its transaction, never this eventually consistent projection.
CREATE TABLE academic_projection_versions (
 aggregate_id uuid PRIMARY KEY, revision bigint NOT NULL DEFAULT 1, updated_at timestamptz NOT NULL DEFAULT now()
);
-- CourseOffering stays paused: model preparation is not write/cutover readiness.
CREATE TABLE course_offerings (
 id uuid PRIMARY KEY, academic_year_id uuid NOT NULL REFERENCES academic_years(id), term_id uuid NOT NULL,
 primary_class_id uuid NOT NULL, subject_id uuid NOT NULL REFERENCES subjects(id), section_key text NOT NULL DEFAULT 'MAIN' CHECK(section_key ~ '^[A-Z0-9_-]{1,24}$'),
 enrollment_mode text NOT NULL CHECK(enrollment_mode IN('CLASS_ROSTER','MANUAL')),
 status text NOT NULL DEFAULT 'DRAFT' CHECK(status IN('DRAFT','OPEN','CLOSED','ARCHIVED')),
 display_name_override text, ready_for_open boolean NOT NULL DEFAULT false, created_by_id uuid NOT NULL REFERENCES users(id),
 opened_at timestamptz, closed_at timestamptz, archived_at timestamptz, revision bigint NOT NULL DEFAULT 1,
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
 FOREIGN KEY(term_id,academic_year_id) REFERENCES terms(id,academic_year_id),
 FOREIGN KEY(primary_class_id,academic_year_id) REFERENCES school_classes(id,academic_year_id),
 UNIQUE(term_id,primary_class_id,subject_id,section_key)
);
CREATE TABLE course_teacher_assignments (
 id uuid PRIMARY KEY, course_offering_id uuid NOT NULL REFERENCES course_offerings(id), teacher_id uuid NOT NULL REFERENCES users(id),
 role text NOT NULL CHECK(role IN('PRIMARY_TEACHER','CO_TEACHER')), effective_from timestamptz NOT NULL, effective_to timestamptz CHECK(effective_to>=effective_from),
 assigned_by_id uuid NOT NULL REFERENCES users(id), ended_by_id uuid REFERENCES users(id),
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX course_teacher_live ON course_teacher_assignments(course_offering_id,teacher_id) WHERE effective_to IS NULL;
CREATE UNIQUE INDEX course_primary_live ON course_teacher_assignments(course_offering_id) WHERE effective_to IS NULL AND role='PRIMARY_TEACHER';
CREATE TABLE course_enrollments (
 id uuid PRIMARY KEY, course_offering_id uuid NOT NULL REFERENCES course_offerings(id), student_id uuid NOT NULL REFERENCES users(id),
 status text NOT NULL CHECK(status IN('ACTIVE','WITHDRAWN')), enrolled_at timestamptz NOT NULL, withdrawn_at timestamptz CHECK(withdrawn_at>=enrolled_at),
 enrollment_source text NOT NULL CHECK(enrollment_source IN('CLASS_ROSTER','MANUAL')),
 source_class_enrollment_id uuid REFERENCES class_student_enrollments(id), assigned_by_id uuid REFERENCES users(id), withdrawn_by_id uuid REFERENCES users(id),
 CHECK((status='ACTIVE')=(withdrawn_at IS NULL))
);
CREATE UNIQUE INDEX course_student_live ON course_enrollments(course_offering_id,student_id) WHERE withdrawn_at IS NULL;
CREATE TABLE course_offering_audits (
 id uuid PRIMARY KEY, course_offering_id uuid NOT NULL REFERENCES course_offerings(id), actor_id uuid NOT NULL REFERENCES users(id), action text NOT NULL, reason text, before jsonb, after jsonb,
 created_at timestamptz NOT NULL DEFAULT now()
);

-- Closed intervals are immutable, and open intervals may only be ended. This
-- complements the partial unique indexes even if a future writer bypasses Go.
CREATE FUNCTION academic_preserve_interval() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE end_column text; start_column text; old_row jsonb; new_row jsonb;
BEGIN
 IF TG_TABLE_NAME='class_student_enrollments' THEN end_column:='left_at'; start_column:='joined_at';
 ELSIF TG_TABLE_NAME='class_teacher_assignments' THEN end_column:='ended_at'; start_column:='assigned_at';
 ELSE end_column:='effective_to'; start_column:='effective_from'; END IF;
 old_row:=to_jsonb(OLD); new_row:=to_jsonb(NEW);
 IF old_row->>end_column IS NOT NULL
 OR (old_row - ARRAY[end_column,'is_active','updated_at']) IS DISTINCT FROM (new_row - ARRAY[end_column,'is_active','updated_at'])
 OR new_row->>end_column IS NULL THEN
  RAISE EXCEPTION 'Academic interval is immutable; create a new interval' USING ERRCODE='23514';
 END IF;
 RETURN NEW;
END $$;
REVOKE ALL ON FUNCTION academic_preserve_interval() FROM PUBLIC;
CREATE TRIGGER preserve_enrollment BEFORE UPDATE ON class_student_enrollments FOR EACH ROW EXECUTE FUNCTION academic_preserve_interval();
CREATE TRIGGER preserve_homeroom BEFORE UPDATE ON class_teacher_assignments FOR EACH ROW EXECUTE FUNCTION academic_preserve_interval();
CREATE TRIGGER preserve_subject_teacher BEFORE UPDATE ON subject_teacher_assignments FOR EACH ROW EXECUTE FUNCTION academic_preserve_interval();
