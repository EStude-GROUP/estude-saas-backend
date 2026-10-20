-- Existing 15-minute sessions remain valid until their original deadline.
ALTER TABLE platform.operator_sessions ADD COLUMN token_hash text;
CREATE UNIQUE INDEX operator_session_token_hash_idx ON platform.operator_sessions(token_hash) WHERE token_hash IS NOT NULL;
CREATE TABLE platform.retired_operator_refresh_tokens (
 token_hash text PRIMARY KEY,
 session_id uuid NOT NULL REFERENCES platform.operator_sessions(id),
 expires_at timestamptz NOT NULL
);
CREATE INDEX retired_operator_refresh_expiry_idx ON platform.retired_operator_refresh_tokens(expires_at);
GRANT SELECT,INSERT,DELETE ON platform.retired_operator_refresh_tokens TO estude_control;
