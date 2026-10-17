-- G09: tenant-local attendance aggregates and recipient-owned notification history.
CREATE TABLE academic_calendar_state(id text PRIMARY KEY CHECK(id='current'),revision bigint NOT NULL DEFAULT 0 CHECK(revision>=0));
INSERT INTO academic_calendar_state(id) VALUES('current');
CREATE TABLE attendance_sessions (
 id uuid PRIMARY KEY, class_id uuid NOT NULL REFERENCES school_classes(id), subject_id uuid NOT NULL REFERENCES subjects(id), term_id uuid NOT NULL REFERENCES terms(id),
 session_date date NOT NULL, slot_key text NOT NULL, start_time text, end_time text, period text, label text,
 status text NOT NULL CHECK(status IN ('DRAFT','OPEN','FINALIZED')), created_by uuid NOT NULL REFERENCES users(id),
 finalized_by uuid REFERENCES users(id), finalized_at timestamptz, reopened_count integer NOT NULL DEFAULT 0 CHECK(reopened_count>=0),
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(class_id,subject_id,session_date,slot_key), CHECK(end_time IS NULL OR (start_time IS NOT NULL AND end_time>start_time))
);
CREATE INDEX attendance_term_status ON attendance_sessions(term_id,status);
CREATE TABLE attendance_session_recipients (
 id uuid PRIMARY KEY, session_id uuid NOT NULL REFERENCES attendance_sessions(id), student_id uuid NOT NULL REFERENCES users(id), enrollment_id uuid NOT NULL REFERENCES class_student_enrollments(id),
 student_name text NOT NULL, student_account text NOT NULL, assigned_at timestamptz NOT NULL DEFAULT now(), UNIQUE(session_id,student_id)
);
CREATE INDEX attendance_student_history ON attendance_session_recipients(student_id,session_id);
CREATE TABLE attendance_records (
 id uuid PRIMARY KEY, session_id uuid NOT NULL, student_id uuid NOT NULL, class_id uuid NOT NULL REFERENCES school_classes(id), subject_id uuid NOT NULL REFERENCES subjects(id), session_date date NOT NULL,
 teacher_id uuid NOT NULL REFERENCES users(id), status text NOT NULL CHECK(status IN ('NOT_MARKED','PRESENT','ABSENT','LATE','EXCUSED','LEAVE')), note text NOT NULL DEFAULT '',
 marked_by uuid NOT NULL REFERENCES users(id), marked_at timestamptz NOT NULL DEFAULT now(), updated_by uuid NOT NULL REFERENCES users(id), updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(session_id,student_id), FOREIGN KEY(session_id,student_id) REFERENCES attendance_session_recipients(session_id,student_id)
);
CREATE TABLE attendance_audits (
 id uuid PRIMARY KEY, session_id uuid NOT NULL REFERENCES attendance_sessions(id), student_id uuid REFERENCES users(id), action text NOT NULL,
 old_status text, new_status text, old_note text, new_note text, actor_id uuid NOT NULL REFERENCES users(id), reason text NOT NULL DEFAULT '', created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX attendance_audit_order ON attendance_audits(session_id,created_at,id);
ALTER TABLE notifications ADD COLUMN notification_id uuid;
ALTER TABLE notifications ADD COLUMN sender_id uuid REFERENCES users(id);
ALTER TABLE notifications ADD COLUMN sender_name text NOT NULL DEFAULT 'EStude';
ALTER TABLE notifications ADD COLUMN class_id uuid REFERENCES school_classes(id);
ALTER TABLE notifications ADD COLUMN subject_id uuid REFERENCES subjects(id);
ALTER TABLE notifications ADD COLUMN target_role text;
ALTER TABLE notifications ADD COLUMN exam_id uuid;
UPDATE notifications SET exam_id=source_id WHERE action_url LIKE '/student/exams/%' OR kind='CLASS_PARENTS' AND source_id IS NOT NULL;
UPDATE notifications SET notification_id=id;
ALTER TABLE notifications ALTER COLUMN notification_id SET NOT NULL;
CREATE UNIQUE INDEX notification_recipient_once ON notifications(notification_id,recipient_id);
CREATE FUNCTION notification_identity_default() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN NEW.notification_id:=coalesce(NEW.notification_id,NEW.id); RETURN NEW; END $$;
CREATE TRIGGER notification_identity_default BEFORE INSERT ON notifications FOR EACH ROW EXECUTE FUNCTION notification_identity_default();
ALTER TABLE private_objects DROP CONSTRAINT private_objects_purpose_check;
ALTER TABLE private_objects ADD CHECK(purpose IN('GENERIC','AVATAR','CONTENT','ASSIGNMENT','QUESTION','CHAT'));
ALTER TABLE private_objects ADD CHECK(purpose<>'CHAT' OR size<=10485760);
CREATE TABLE class_chat_messages (
 id uuid PRIMARY KEY, class_id uuid NOT NULL REFERENCES school_classes(id), sender_id uuid NOT NULL REFERENCES users(id), content text NOT NULL CHECK(length(content)<=2000), payload_hash text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(), deleted_at timestamptz
);
CREATE INDEX chat_history ON class_chat_messages(class_id,created_at,id) WHERE deleted_at IS NULL;
CREATE TABLE class_chat_attachments (
 id uuid PRIMARY KEY, class_id uuid NOT NULL REFERENCES school_classes(id), owner_id uuid NOT NULL REFERENCES users(id), object_id uuid NOT NULL UNIQUE REFERENCES private_objects(id),
 message_id uuid REFERENCES class_chat_messages(id), original_name text NOT NULL, mime_type text NOT NULL, size bigint NOT NULL CHECK(size BETWEEN 1 AND 10485760), created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX chat_attachment_message ON class_chat_attachments(message_id,id);
