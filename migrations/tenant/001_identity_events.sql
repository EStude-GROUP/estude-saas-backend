CREATE TABLE users (
    id uuid PRIMARY KEY,
    full_name text NOT NULL CHECK (char_length(full_name) BETWEEN 2 AND 150),
    account_name text NOT NULL UNIQUE CHECK (account_name ~ '^[a-z0-9._-]{3,50}$'),
    password_hash text NOT NULL,
    role text NOT NULL CHECK (role IN ('ADMIN', 'TEACHER', 'STUDENT', 'PARENT')),
    status text NOT NULL DEFAULT 'ACTIVE' CHECK (status IN ('PENDING', 'ACTIVE', 'INACTIVE', 'LOCKED')),
    email text,
    avatar_url text,
    last_login_at timestamptz,
    deleted_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX users_role_live_idx ON users(role, status) WHERE deleted_at IS NULL;
CREATE TABLE refresh_sessions (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users(id),
    portal text NOT NULL CHECK (portal IN ('admin', 'teacher', 'student', 'parent')),
    token_hash text NOT NULL UNIQUE,
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    user_agent text NOT NULL DEFAULT '',
    ip_address text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX refresh_sessions_user_idx ON refresh_sessions(user_id);
CREATE TABLE retired_refresh_tokens (
    token_hash text PRIMARY KEY,
    session_id uuid NOT NULL REFERENCES refresh_sessions(id) ON DELETE CASCADE,
    expires_at timestamptz NOT NULL
);
CREATE TABLE permission_groups (
    id uuid PRIMARY KEY,
    name text NOT NULL,
    default_for text UNIQUE CHECK (default_for IN ('ADMIN', 'TEACHER', 'STUDENT', 'PARENT'))
);
CREATE TABLE group_permissions (
    group_id uuid NOT NULL REFERENCES permission_groups(id) ON DELETE CASCADE,
    permission text NOT NULL,
    PRIMARY KEY(group_id, permission)
);
-- NULL/default vs an explicitly empty assignment must remain distinguishable.
CREATE TABLE user_permission_assignments (
    user_id uuid PRIMARY KEY REFERENCES users(id),
    revision bigint NOT NULL DEFAULT 0
);
CREATE TABLE user_permission_groups (
    user_id uuid NOT NULL REFERENCES user_permission_assignments(user_id) ON DELETE CASCADE,
    group_id uuid NOT NULL REFERENCES permission_groups(id),
    PRIMARY KEY(user_id, group_id)
);
CREATE TABLE outbox_events (
    id uuid PRIMARY KEY,
    event_type text NOT NULL,
    aggregate_id uuid NOT NULL,
    payload jsonb NOT NULL,
    occurred_at timestamptz NOT NULL DEFAULT now(),
    published_at timestamptz,
    attempts integer NOT NULL DEFAULT 0,
    available_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX outbox_pending_idx ON outbox_events(available_at, occurred_at) WHERE published_at IS NULL;
CREATE TABLE consumed_events (
    consumer text NOT NULL,
    event_id uuid NOT NULL REFERENCES outbox_events(id),
    consumed_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY(consumer, event_id)
);
CREATE TABLE notifications (
    id uuid PRIMARY KEY,
    recipient_id uuid NOT NULL REFERENCES users(id),
    kind text NOT NULL,
    title text NOT NULL,
    message text NOT NULL,
    read_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX notifications_recipient_idx ON notifications(recipient_id, created_at DESC);
