-- Live, tenant-owned reporting policy; no cached PII or unpublished scores.
CREATE TABLE report_policies (
 id text PRIMARY KEY CHECK(id='current'), revision bigint NOT NULL DEFAULT 1,
 absence_limit integer NOT NULL DEFAULT 3 CHECK(absence_limit BETWEEN 1 AND 1000),
 low_score numeric NOT NULL DEFAULT 5 CHECK(low_score>=0 AND low_score<=10),
 at_risk_score numeric NOT NULL DEFAULT 6.5 CHECK(at_risk_score>=low_score AND at_risk_score<=10),
 updated_by_id uuid REFERENCES users(id), updated_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO report_policies(id) VALUES('current');
ALTER TABLE notifications ADD COLUMN student_id uuid REFERENCES users(id);
CREATE INDEX notifications_student_recipient ON notifications(recipient_id,student_id,created_at DESC);
