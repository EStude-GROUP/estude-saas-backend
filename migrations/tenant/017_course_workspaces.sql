-- Native source identity. Existing records keep their IDs, recipients, attempts,
-- published snapshots, audit history and grade policy versions.
ALTER TABLE class_topics ADD COLUMN course_offering_id uuid REFERENCES course_offerings(id);
ALTER TABLE lms_assignments ADD COLUMN course_offering_id uuid REFERENCES course_offerings(id);
ALTER TABLE exams ADD COLUMN course_offering_id uuid REFERENCES course_offerings(id);
ALTER TABLE gradebooks ADD COLUMN course_offering_id uuid REFERENCES course_offerings(id);
ALTER TABLE grade_items ADD COLUMN course_offering_id uuid REFERENCES course_offerings(id);
ALTER TABLE attendance_sessions ADD COLUMN course_offering_id uuid REFERENCES course_offerings(id);

-- Topics formerly had no term. A shared legacy topic can belong to multiple
-- semesters without copying its lessons or changing published source IDs.
CREATE TABLE course_topic_scopes (
 topic_id uuid NOT NULL REFERENCES class_topics(id),
 course_offering_id uuid NOT NULL REFERENCES course_offerings(id),
 PRIMARY KEY(topic_id,course_offering_id)
);

INSERT INTO course_offerings(id,academic_year_id,term_id,primary_class_id,subject_id,section_key,enrollment_mode,status,created_by_id,ready_for_open)
SELECT gen_random_uuid(),cl.academic_year_id,t.id,cl.id,scope.subject_id,'MAIN','CLASS_ROSTER',
 CASE t.status WHEN 'ACTIVE' THEN 'OPEN' WHEN 'UPCOMING' THEN 'DRAFT' WHEN 'LOCKED' THEN 'ARCHIVED' ELSE 'CLOSED' END,
 (SELECT id FROM users WHERE role='ADMIN' AND deleted_at IS NULL ORDER BY created_at,id LIMIT 1),true
FROM school_classes cl JOIN terms t ON t.academic_year_id=cl.academic_year_id
JOIN (
 SELECT class_id,subject_id FROM subject_teacher_assignments
 UNION SELECT class_id,subject_id FROM class_topics
 UNION SELECT class_id,subject_id FROM exams
 UNION SELECT class_id,subject_id FROM gradebooks
 UNION SELECT class_id,subject_id FROM attendance_sessions
) scope ON scope.class_id=cl.id
ON CONFLICT(term_id,primary_class_id,subject_id,section_key) DO NOTHING;

INSERT INTO course_teacher_assignments(id,course_offering_id,teacher_id,role,effective_from,assigned_by_id)
SELECT gen_random_uuid(),c.id,a.teacher_id,'PRIMARY_TEACHER',a.effective_from,c.created_by_id
FROM course_offerings c JOIN subject_teacher_assignments a ON a.class_id=c.primary_class_id AND a.subject_id=c.subject_id AND a.effective_to IS NULL
WHERE NOT EXISTS(SELECT 1 FROM course_teacher_assignments old WHERE old.course_offering_id=c.id AND old.effective_to IS NULL AND old.role='PRIMARY_TEACHER');

INSERT INTO course_enrollments(id,course_offering_id,student_id,status,enrolled_at,withdrawn_at,enrollment_source,source_class_enrollment_id,assigned_by_id)
SELECT gen_random_uuid(),c.id,e.student_id,CASE WHEN e.left_at IS NULL THEN 'ACTIVE' ELSE 'WITHDRAWN' END,e.joined_at,e.left_at,'CLASS_ROSTER',e.id,c.created_by_id
FROM course_offerings c JOIN class_student_enrollments e ON e.class_id=c.primary_class_id
WHERE NOT EXISTS(SELECT 1 FROM course_enrollments old WHERE old.course_offering_id=c.id AND old.source_class_enrollment_id=e.id);

INSERT INTO course_topic_scopes SELECT t.id,c.id FROM class_topics t JOIN course_offerings c ON c.primary_class_id=t.class_id AND c.subject_id=t.subject_id AND c.section_key='MAIN';
UPDATE class_topics t SET course_offering_id=(SELECT min(s.course_offering_id::text)::uuid FROM course_topic_scopes s WHERE s.topic_id=t.id)
WHERE (SELECT count(*) FROM course_topic_scopes s WHERE s.topic_id=t.id)=1;
UPDATE lms_assignments a SET course_offering_id=c.id FROM lessons l,class_topics t,course_offerings c WHERE a.lesson_id=l.id AND l.topic_id=t.id AND c.primary_class_id=t.class_id AND c.subject_id=t.subject_id AND c.term_id=a.term_id AND c.section_key='MAIN';
UPDATE exams s SET course_offering_id=c.id FROM course_offerings c WHERE c.primary_class_id=s.class_id AND c.subject_id=s.subject_id AND c.term_id=s.term_id AND c.section_key='MAIN';
UPDATE gradebooks s SET course_offering_id=c.id FROM course_offerings c WHERE c.primary_class_id=s.class_id AND c.subject_id=s.subject_id AND c.term_id=s.term_id AND c.section_key='MAIN';
UPDATE grade_items s SET course_offering_id=c.id FROM course_offerings c WHERE c.primary_class_id=s.class_id AND c.subject_id=s.subject_id AND c.term_id=s.term_id AND c.section_key='MAIN';
UPDATE attendance_sessions s SET course_offering_id=c.id FROM course_offerings c WHERE c.primary_class_id=s.class_id AND c.subject_id=s.subject_id AND c.term_id=s.term_id AND c.section_key='MAIN';

ALTER TABLE class_topics DROP CONSTRAINT class_topics_class_id_subject_id_name_key;
CREATE UNIQUE INDEX class_topic_course_name ON class_topics(course_offering_id,name) WHERE course_offering_id IS NOT NULL;
CREATE UNIQUE INDEX class_topic_legacy_name ON class_topics(class_id,subject_id,name) WHERE course_offering_id IS NULL;
ALTER TABLE gradebooks DROP CONSTRAINT gradebooks_class_id_subject_id_term_id_key;
CREATE UNIQUE INDEX gradebook_course ON gradebooks(course_offering_id) WHERE course_offering_id IS NOT NULL;
CREATE UNIQUE INDEX gradebook_legacy_scope ON gradebooks(class_id,subject_id,term_id) WHERE course_offering_id IS NULL;
DO $$ DECLARE cname text; BEGIN
 SELECT conname INTO cname FROM pg_constraint WHERE conrelid='attendance_sessions'::regclass AND contype='u';
 IF cname IS NOT NULL THEN EXECUTE format('ALTER TABLE attendance_sessions DROP CONSTRAINT %I',cname);END IF;
END $$;
CREATE UNIQUE INDEX attendance_course_slot ON attendance_sessions(course_offering_id,session_date,slot_key) WHERE course_offering_id IS NOT NULL;
CREATE UNIQUE INDEX attendance_legacy_slot ON attendance_sessions(class_id,subject_id,session_date,slot_key) WHERE course_offering_id IS NULL;

CREATE FUNCTION course_source_visible(p_course uuid,p_history boolean DEFAULT false) RETURNS boolean
LANGUAGE sql STABLE SET search_path FROM CURRENT AS $$
 SELECT CASE
 WHEN coalesce(current_setting('estude.actor_id',true),'')='' THEN true
 WHEN p_course IS NULL THEN coalesce(current_setting('estude.request_course',true),'')=''
 ELSE EXISTS(SELECT 1 FROM course_offerings c WHERE c.id=p_course
 AND (coalesce(current_setting('estude.request_course',true),'')='' OR c.id::text=current_setting('estude.request_course',true))
 AND (current_setting('estude.actor_role',true)='ADMIN'
 OR current_setting('estude.actor_role',true)='TEACHER' AND EXISTS(SELECT 1 FROM course_teacher_assignments a WHERE a.course_offering_id=c.id AND a.teacher_id::text=current_setting('estude.actor_id',true) AND a.effective_to IS NULL)
 OR current_setting('estude.actor_role',true)='STUDENT' AND EXISTS(SELECT 1 FROM course_enrollments e WHERE e.course_offering_id=c.id AND e.student_id::text=current_setting('estude.actor_id',true) AND (p_history OR c.status='OPEN' AND e.status='ACTIVE'))
 OR current_setting('estude.actor_role',true)='PARENT' AND p_history AND EXISTS(SELECT 1 FROM course_enrollments e JOIN parent_student_links l ON l.student_id=e.student_id AND l.status='ACTIVE' WHERE e.course_offering_id=c.id AND l.parent_id::text=current_setting('estude.actor_id',true)))) END
$$;

CREATE FUNCTION course_source_writable(p_course uuid) RETURNS boolean
LANGUAGE sql STABLE SET search_path FROM CURRENT AS $$
 SELECT coalesce(current_setting('estude.actor_id',true),'')='' OR current_setting('estude.actor_role',true) IN('ADMIN','TEACHER') AND course_source_visible(p_course,true)
$$;

-- PostgreSQL policies also protect direct joins, source-ID endpoints and exports;
-- omitting the optional workspace selector cannot expose another group's work.
DO $$ DECLARE tbl text; BEGIN
 FOREACH tbl IN ARRAY ARRAY['lms_assignments','exams','gradebooks','grade_items','attendance_sessions'] LOOP
  EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY',tbl);
  EXECUTE format('CREATE POLICY course_read ON %I FOR SELECT USING(course_source_visible(course_offering_id,true))',tbl);
  EXECUTE format('CREATE POLICY course_insert ON %I FOR INSERT WITH CHECK(course_source_writable(course_offering_id))',tbl);
  EXECUTE format('CREATE POLICY course_update ON %I FOR UPDATE USING(course_source_visible(course_offering_id,true)) WITH CHECK(course_source_visible(course_offering_id,true))',tbl);
  EXECUTE format('CREATE POLICY course_delete ON %I FOR DELETE USING(course_source_writable(course_offering_id))',tbl);
 END LOOP;
END $$;
ALTER TABLE class_topics ENABLE ROW LEVEL SECURITY;
CREATE POLICY course_read ON class_topics FOR SELECT USING(
 course_offering_id IS NOT NULL AND course_source_visible(course_offering_id,true)
 OR course_offering_id IS NULL AND (
  NOT EXISTS(SELECT 1 FROM course_topic_scopes s WHERE s.topic_id=class_topics.id) AND course_source_visible(NULL,false)
  OR EXISTS(SELECT 1 FROM course_topic_scopes s WHERE s.topic_id=class_topics.id AND course_source_visible(s.course_offering_id,true))));
CREATE POLICY course_insert ON class_topics FOR INSERT WITH CHECK(course_source_writable(course_offering_id));
CREATE POLICY course_update ON class_topics FOR UPDATE USING(course_source_writable(course_offering_id) OR EXISTS(SELECT 1 FROM course_topic_scopes s WHERE s.topic_id=class_topics.id AND course_source_writable(s.course_offering_id))) WITH CHECK(course_source_writable(course_offering_id) OR EXISTS(SELECT 1 FROM course_topic_scopes s WHERE s.topic_id=class_topics.id AND course_source_writable(s.course_offering_id)));
CREATE POLICY course_delete ON class_topics FOR DELETE USING(course_source_writable(course_offering_id));

-- The caller's source checks already validate publication, timestamps, identity
-- and recipients. These policies add the missing ancestry check for raw reads.
DO $$ DECLARE r record; BEGIN
 FOR r IN SELECT * FROM (VALUES
 ('lessons','EXISTS(SELECT 1 FROM class_topics t WHERE t.id=topic_id)'),
 ('lesson_resources','EXISTS(SELECT 1 FROM lessons l WHERE l.id=lesson_id)'),
 ('assignment_recipients','EXISTS(SELECT 1 FROM lms_assignments a WHERE a.id=assignment_id)'),
 ('assignment_submissions','EXISTS(SELECT 1 FROM lms_assignments a WHERE a.id=assignment_id)'),
 ('exam_recipients','EXISTS(SELECT 1 FROM exams e WHERE e.id=exam_id)'),
 ('exam_attempts','EXISTS(SELECT 1 FROM exams e WHERE e.id=exam_id)'),
 ('attendance_session_recipients','EXISTS(SELECT 1 FROM attendance_sessions s WHERE s.id=session_id)'),
 ('attendance_records','EXISTS(SELECT 1 FROM attendance_sessions s WHERE s.id=session_id)')
 ) AS rules(tbl,predicate) LOOP
  EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY',r.tbl);
  EXECUTE format('CREATE POLICY course_ancestry ON %I USING(%s) WITH CHECK(%s)',r.tbl,r.predicate,r.predicate);
 END LOOP;
END $$;

CREATE INDEX source_course_topics ON class_topics(course_offering_id);
CREATE INDEX source_course_assignments ON lms_assignments(course_offering_id);
CREATE INDEX source_course_exams ON exams(course_offering_id);
CREATE INDEX source_course_grade_items ON grade_items(course_offering_id);

-- Enforce immutable source identity even for internal writers and stale clients.
CREATE FUNCTION course_validate_source() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
DECLARE c course_offerings; parent uuid; selected uuid; fields jsonb; expected_class uuid; expected_subject uuid; expected_term uuid;
BEGIN
 IF TG_OP='UPDATE' AND OLD.course_offering_id IS DISTINCT FROM NEW.course_offering_id THEN
  RAISE EXCEPTION 'Source workspace is immutable' USING ERRCODE='23514';
 END IF;
 fields:=to_jsonb(NEW);
 expected_class:=(fields->>'class_id')::uuid;
 expected_subject:=(fields->>'subject_id')::uuid;
 expected_term:=(fields->>'term_id')::uuid;
 IF TG_TABLE_NAME='lms_assignments' THEN
  SELECT t.class_id,t.subject_id,t.course_offering_id INTO expected_class,expected_subject,parent FROM lessons l JOIN class_topics t ON t.id=l.topic_id WHERE l.id=NEW.lesson_id;
  IF NEW.course_offering_id IS NULL THEN NEW.course_offering_id:=parent;END IF;
  IF parent IS NOT NULL AND NEW.course_offering_id IS DISTINCT FROM parent THEN RAISE EXCEPTION 'Assignment lesson workspace mismatch' USING ERRCODE='23514';END IF;
 END IF;
 IF TG_OP='INSERT' AND NEW.course_offering_id IS NULL THEN
  selected:=nullif(current_setting('estude.work_course',true),'')::uuid;
  IF selected IS NOT NULL THEN NEW.course_offering_id:=selected;END IF;
 END IF;
 IF NEW.course_offering_id IS NOT NULL THEN
  SELECT * INTO c FROM course_offerings WHERE id=NEW.course_offering_id;
  IF NOT FOUND OR c.primary_class_id IS DISTINCT FROM expected_class OR c.subject_id IS DISTINCT FROM expected_subject OR expected_term IS NOT NULL AND c.term_id<>expected_term THEN
   RAISE EXCEPTION 'Source workspace context mismatch' USING ERRCODE='23514';
  END IF;
  IF TG_TABLE_NAME='grade_items' THEN
   IF NEW.gradebook_id IS NOT NULL THEN
   SELECT course_offering_id INTO parent FROM gradebooks WHERE id=NEW.gradebook_id;
   IF parent IS DISTINCT FROM NEW.course_offering_id THEN RAISE EXCEPTION 'Gradebook workspace mismatch' USING ERRCODE='23514';END IF;
   END IF;
  END IF;
 END IF;
 RETURN NEW;
END $$;
DO $$ DECLARE tbl text; BEGIN
 FOREACH tbl IN ARRAY ARRAY['class_topics','lms_assignments','exams','gradebooks','grade_items','attendance_sessions'] LOOP
  EXECUTE format('CREATE TRIGGER course_source_guard BEFORE INSERT OR UPDATE ON %I FOR EACH ROW EXECUTE FUNCTION course_validate_source()',tbl);
 END LOOP;
END $$;
