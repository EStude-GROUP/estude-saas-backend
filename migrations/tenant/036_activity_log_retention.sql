-- The administrator journal has its own retention. Domain audit history stays
-- append-only: course lifecycle and permission history still depend on it.
CREATE TABLE activity_log_entries (
 source text NOT NULL CHECK(source IN('ACADEMIC','ACCOUNT','COURSE','PERMISSION','GRADE','PARENT_LINK','ATTENDANCE')),
 -- Platform and system actions may have no tenant user as their actor.
 id uuid NOT NULL, action text NOT NULL, actor_id uuid,
 reason text NOT NULL DEFAULT '', created_at timestamptz NOT NULL,
 aggregate_id uuid, target_id uuid, course_offering_id uuid, parent_id uuid, student_id uuid,
 PRIMARY KEY(source,id)
);
CREATE INDEX activity_log_entries_time ON activity_log_entries(created_at,source,id);
CREATE TABLE activity_log_retention (
 id integer PRIMARY KEY CHECK(id=1), last_run_at timestamptz,
 next_run_at timestamptz NOT NULL DEFAULT (now()+interval '30 days')
);
INSERT INTO activity_log_retention(id) VALUES(1);

CREATE FUNCTION capture_activity_log_entry() RETURNS trigger
LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
DECLARE v jsonb := to_jsonb(NEW);
BEGIN
 INSERT INTO activity_log_entries(source,id,action,actor_id,reason,created_at,aggregate_id,target_id,course_offering_id,parent_id,student_id)
 VALUES(TG_ARGV[0],NEW.id,NEW.action,NEW.actor_id,coalesce(v->>'reason',''),NEW.created_at,
  (v->>'aggregate_id')::uuid,(v->>'target_id')::uuid,(v->>'course_offering_id')::uuid,(v->>'parent_id')::uuid,(v->>'student_id')::uuid)
 ON CONFLICT(source,id) DO NOTHING;
 RETURN NEW;
END $$;

DO $$
DECLARE s record;
BEGIN
 FOR s IN SELECT * FROM (VALUES
  ('ACADEMIC','academic_audits'),('ACCOUNT','identity_audits'),
  ('COURSE','course_offering_audits'),('PERMISSION','permission_policy_audits'),
  ('GRADE','grade_record_audits'),('PARENT_LINK','parent_student_link_audits'),
  ('ATTENDANCE','attendance_audits')
 ) AS sources(source,table_name)
 LOOP
  -- Lock each source before backfilling so concurrent inserts cannot be missed.
  EXECUTE format('CREATE TRIGGER activity_log_capture AFTER INSERT ON %I FOR EACH ROW EXECUTE FUNCTION capture_activity_log_entry(%L)',s.table_name,s.source);
  EXECUTE format($sql$
   INSERT INTO activity_log_entries(source,id,action,actor_id,reason,created_at,aggregate_id,target_id,course_offering_id,parent_id,student_id)
   SELECT %L,a.id,a.action,a.actor_id,coalesce(to_jsonb(a)->>'reason',''),a.created_at,
    (to_jsonb(a)->>'aggregate_id')::uuid,(to_jsonb(a)->>'target_id')::uuid,
    (to_jsonb(a)->>'course_offering_id')::uuid,(to_jsonb(a)->>'parent_id')::uuid,(to_jsonb(a)->>'student_id')::uuid
   FROM %I a ON CONFLICT(source,id) DO NOTHING
  $sql$,s.source,s.table_name);
 END LOOP;
END $$;
