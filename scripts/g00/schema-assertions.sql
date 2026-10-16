-- Actual PostgreSQL target tables in a disposable schema, not mocked SQL.
DO $$
BEGIN
  IF (SELECT count(*) FROM information_schema.tables WHERE table_schema='g00_design' AND table_type='BASE TABLE') <> 103 THEN
    RAISE EXCEPTION 'Expected 103 target tables';
  END IF;
  IF NOT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema='g00_design' AND table_name='student_grades' AND column_name='raw_score' AND data_type='numeric' AND numeric_scale=6 AND is_nullable='YES') THEN
    RAISE EXCEPTION 'Grade score must be nullable decimal';
  END IF;
  IF NOT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema='g00_design' AND table_name='academic_calendar_state' AND column_name='id' AND data_type='text') THEN
    RAISE EXCEPTION 'Calendar singleton ID is text, not an entity UUID';
  END IF;
  IF NOT EXISTS (SELECT 1 FROM pg_constraint c JOIN pg_class r ON r.oid=c.conrelid JOIN pg_namespace n ON n.oid=r.relnamespace WHERE n.nspname='g00_design' AND r.relname='lessons' AND c.contype='f' AND c.confrelid='g00_design.class_topics'::regclass) THEN
    RAISE EXCEPTION 'Lesson.topic_id must reference ClassTopic';
  END IF;
  IF 0::numeric(18,6) IS NOT DISTINCT FROM NULL OR 1.234567::numeric(18,6) <> 1.234567 THEN RAISE EXCEPTION 'Zero/null/precision mismatch'; END IF;
END $$;
INSERT INTO users(id,full_name,account_name,password_hash,role,updated_at) VALUES
 ('10000000-0000-4000-8000-000000000011','Synthetic teacher','teacher.demo','synthetic-no-login-hash','TEACHER',now());
INSERT INTO question_folders(id,teacher_id,parent_id,name,name_key,depth,updated_at) VALUES
 ('10000000-0000-4000-8000-000000000061','10000000-0000-4000-8000-000000000011',NULL,'Root','root',0,now());
DO $$ BEGIN
  BEGIN
    INSERT INTO question_folders(id,teacher_id,parent_id,name,name_key,depth,updated_at) VALUES
      ('10000000-0000-4000-8000-000000000062','10000000-0000-4000-8000-000000000011',NULL,'Root','root',0,now());
    RAISE EXCEPTION 'Duplicate root accepted';
  EXCEPTION WHEN unique_violation THEN NULL;
  END;
  BEGIN
    INSERT INTO question_folders(id,teacher_id,name,name_key,depth,updated_at) VALUES
      ('10000000-0000-4000-8000-000000000063','10000000-0000-4000-8000-000000000099','Foreign','foreign',0,now());
    RAISE EXCEPTION 'Missing teacher accepted';
  EXCEPTION WHEN foreign_key_violation THEN NULL;
  END;
END $$;
INSERT INTO academic_years(id,name,starts_at,ends_at,is_active,updated_at) VALUES
 ('10000000-0000-4000-8000-000000000020','2026-2027','2026-09-01Z','2027-07-01Z',true,now());
DO $$ BEGIN
  BEGIN
    INSERT INTO academic_years(id,name,starts_at,ends_at,is_active,updated_at) VALUES
      ('10000000-0000-4000-8000-000000000070','2027-2028','2027-09-01Z','2028-07-01Z',true,now());
    RAISE EXCEPTION 'Multiple active years accepted';
  EXCEPTION WHEN unique_violation THEN NULL;
  END;
  BEGIN
    INSERT INTO academic_years(id,name,starts_at,ends_at,updated_at) VALUES
      ('10000000-0000-4000-8000-000000000071','Invalid dates','2028-09-01Z','2027-07-01Z',now());
    RAISE EXCEPTION 'Reversed date range accepted';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
END $$;
SELECT 'G00 target DDL and SQL assertions PASS' AS result;
