ALTER TABLE users ADD COLUMN phone_number text;
ALTER TABLE users ADD COLUMN gender text CHECK(gender IN ('M','F'));
ALTER TABLE users ADD COLUMN birthday date;
ALTER TABLE users ADD COLUMN province_city text;
ALTER TABLE users ADD COLUMN specific_address text;
ALTER TABLE users ADD COLUMN cccd text;
ALTER TABLE users ADD COLUMN degree text;
ALTER TABLE users ADD COLUMN issue_date date;
ALTER TABLE users ADD COLUMN join_date date;
ALTER TABLE users ADD COLUMN course text;
ALTER TABLE users ADD COLUMN grade text;
ALTER TABLE users ADD COLUMN keyword text NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN avatar_object_id uuid;
ALTER TABLE users ADD COLUMN must_change_password boolean NOT NULL DEFAULT false;
ALTER TABLE users ADD COLUMN email_verified_at timestamptz;
ALTER TABLE users ADD COLUMN first_login_completed_at timestamptz;
UPDATE users SET must_change_password=true WHERE role='STUDENT';
ALTER TABLE users ADD COLUMN updated_by_id uuid REFERENCES users(id);
ALTER TABLE users ADD COLUMN updated_by_account_name text;
ALTER TABLE users ADD COLUMN updated_by_at timestamptz;
CREATE TABLE identity_audits(id uuid PRIMARY KEY,actor_id uuid REFERENCES users(id),target_id uuid REFERENCES users(id),action text NOT NULL,created_at timestamptz NOT NULL DEFAULT now());
CREATE TABLE system_account_settings(id text PRIMARY KEY CHECK(id='default'),teacher_default_password_hash text,student_default_password_hash text,parent_default_password_hash text,updated_by_id uuid REFERENCES users(id),updated_at timestamptz);
INSERT INTO system_account_settings(id) VALUES('default');
CREATE TABLE permission_policy_state(id text PRIMARY KEY CHECK(id='current'),revision bigint NOT NULL DEFAULT 0);
INSERT INTO permission_policy_state VALUES('current',0);
ALTER TABLE permission_groups ADD COLUMN category text NOT NULL DEFAULT 'Tùy chỉnh';
CREATE UNIQUE INDEX permission_group_name_unique ON permission_groups(lower(name));
CREATE TABLE permission_policy_audits(id uuid PRIMARY KEY,actor_id uuid NOT NULL REFERENCES users(id),actor_name text NOT NULL,action text NOT NULL,revision bigint NOT NULL UNIQUE,before_state jsonb NOT NULL,after_state jsonb NOT NULL,created_at timestamptz NOT NULL DEFAULT now());
CREATE TABLE auth_otp_challenges(
 id uuid PRIMARY KEY,user_id uuid REFERENCES users(id),portal text NOT NULL,purpose text NOT NULL CHECK(purpose IN('RESET_PASSWORD','FIRST_LOGIN')),
 scope_hash text NOT NULL UNIQUE,email text,code_hash text,password_hash_snapshot text,
 attempts integer NOT NULL DEFAULT 0 CHECK(attempts BETWEEN 0 AND 5),send_count integer NOT NULL,
 window_started_at timestamptz NOT NULL,sent_at timestamptz NOT NULL,expires_at timestamptz NOT NULL,consumed_at timestamptz
);
CREATE INDEX auth_otp_cleanup_idx ON auth_otp_challenges(expires_at);
CREATE INDEX users_live_role_name_idx ON users(role,full_name,id) WHERE deleted_at IS NULL;
ALTER TABLE private_objects ADD COLUMN purpose text NOT NULL DEFAULT 'GENERIC' CHECK(purpose IN('GENERIC','AVATAR'));
ALTER TABLE private_objects ADD COLUMN retired_at timestamptz;
ALTER TABLE users ADD CONSTRAINT users_avatar_object_fk FOREIGN KEY(avatar_object_id) REFERENCES private_objects(id);
