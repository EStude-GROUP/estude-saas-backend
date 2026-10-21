CREATE TABLE online_sessions (
 id uuid PRIMARY KEY, course_offering_id uuid NOT NULL REFERENCES course_offerings(id),
 organizer_id uuid NOT NULL REFERENCES users(id), created_by uuid NOT NULL REFERENCES users(id),
 title text NOT NULL CHECK(length(title) BETWEEN 2 AND 200), description text NOT NULL DEFAULT '',
 platform text NOT NULL CHECK(platform IN ('MEET','ZOOM')), meeting_url text NOT NULL DEFAULT '',
 starts_at timestamptz NOT NULL, ends_at timestamptz NOT NULL CHECK(ends_at>starts_at),
 audience text NOT NULL CHECK(audience IN ('ALL','SELECTED')),
 status text NOT NULL CHECK(status IN ('DRAFT','SCHEDULED','CANCELLED')),
 revision bigint NOT NULL DEFAULT 1 CHECK(revision>0),
 cancel_reason text NOT NULL DEFAULT '', cancelled_by uuid REFERENCES users(id), cancelled_at timestamptz,
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), deleted_at timestamptz,
 request_key uuid NOT NULL, request_hash text NOT NULL, UNIQUE(created_by,request_key)
);
CREATE INDEX online_session_course_time ON online_sessions(course_offering_id,starts_at);
CREATE INDEX online_session_schedule ON online_sessions(starts_at) WHERE status='SCHEDULED' AND deleted_at IS NULL;
CREATE TABLE online_session_recipients (
 session_id uuid NOT NULL REFERENCES online_sessions(id), student_id uuid NOT NULL REFERENCES users(id), PRIMARY KEY(session_id,student_id)
);
CREATE TABLE online_session_audits (
 id uuid PRIMARY KEY, session_id uuid NOT NULL REFERENCES online_sessions(id), actor_id uuid NOT NULL REFERENCES users(id),
 revision bigint NOT NULL, action text NOT NULL, details jsonb NOT NULL, created_at timestamptz NOT NULL DEFAULT now(), UNIQUE(session_id,revision)
);
CREATE TABLE online_session_join_events (
 id uuid PRIMARY KEY, session_id uuid NOT NULL REFERENCES online_sessions(id), user_id uuid NOT NULL REFERENCES users(id), revision bigint NOT NULL, created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX online_session_join_user ON online_session_join_events(session_id,user_id);
ALTER TABLE online_sessions ENABLE ROW LEVEL SECURITY;
CREATE POLICY session_read ON online_sessions FOR SELECT USING(
 course_source_visible(course_offering_id,false) AND (
 coalesce(current_setting('estude.actor_id',true),'')='' OR current_setting('estude.actor_role',true) IN ('ADMIN','TEACHER')
 OR current_setting('estude.actor_role',true)='STUDENT' AND status<>'DRAFT' AND deleted_at IS NULL AND (audience='ALL' OR EXISTS(
 SELECT 1 FROM online_session_recipients r WHERE r.session_id=online_sessions.id AND r.student_id::text=current_setting('estude.actor_id',true)))));
CREATE POLICY session_insert ON online_sessions FOR INSERT WITH CHECK(course_source_writable(course_offering_id));
CREATE POLICY session_update ON online_sessions FOR UPDATE USING(course_source_writable(course_offering_id)) WITH CHECK(course_source_writable(course_offering_id));
-- Drafts are soft-deleted; published records are never physically deleted.
ALTER TABLE online_session_recipients ENABLE ROW LEVEL SECURITY;
CREATE POLICY recipient_read ON online_session_recipients FOR SELECT USING(
 coalesce(current_setting('estude.actor_id',true),'')='' OR current_setting('estude.actor_role',true) IN ('ADMIN','TEACHER')
 OR student_id::text=current_setting('estude.actor_id',true));
CREATE POLICY recipient_write ON online_session_recipients FOR ALL USING(
 coalesce(current_setting('estude.actor_id',true),'')='' OR current_setting('estude.actor_role',true) IN ('ADMIN','TEACHER'));
ALTER TABLE online_session_audits ENABLE ROW LEVEL SECURITY;
CREATE POLICY audit_access ON online_session_audits USING(EXISTS(SELECT 1 FROM online_sessions s WHERE s.id=session_id) AND
 (coalesce(current_setting('estude.actor_id',true),'')='' OR current_setting('estude.actor_role',true) IN ('ADMIN','TEACHER')));
ALTER TABLE online_session_join_events ENABLE ROW LEVEL SECURITY;
CREATE POLICY join_access ON online_session_join_events USING(EXISTS(SELECT 1 FROM online_sessions s WHERE s.id=session_id) AND
 (coalesce(current_setting('estude.actor_id',true),'')='' OR current_setting('estude.actor_role',true) IN ('ADMIN','TEACHER') OR user_id::text=current_setting('estude.actor_id',true)));
INSERT INTO group_permissions(group_id,permission)
 SELECT id,p FROM permission_groups CROSS JOIN unnest(ARRAY['online_sessions.read','online_sessions.create','online_sessions.update','online_sessions.cancel','online_sessions.manage']) p WHERE default_for='ADMIN'
 ON CONFLICT DO NOTHING;
INSERT INTO group_permissions(group_id,permission)
 SELECT id,p FROM permission_groups CROSS JOIN unnest(ARRAY['online_sessions.read','online_sessions.create','online_sessions.update','online_sessions.cancel']) p WHERE default_for='TEACHER'
 ON CONFLICT DO NOTHING;
INSERT INTO group_permissions(group_id,permission)
 SELECT id,'online_sessions.read' FROM permission_groups WHERE default_for='STUDENT' ON CONFLICT DO NOTHING;
UPDATE permission_policy_state SET revision=revision+1 WHERE id='current';

CREATE FUNCTION online_session_identity_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF OLD.course_offering_id<>NEW.course_offering_id OR OLD.created_by<>NEW.created_by OR OLD.request_key<>NEW.request_key OR OLD.request_hash<>NEW.request_hash THEN
 RAISE EXCEPTION 'Online session identity is immutable' USING ERRCODE='23514'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER online_session_identity BEFORE UPDATE ON online_sessions FOR EACH ROW EXECUTE FUNCTION online_session_identity_guard();
