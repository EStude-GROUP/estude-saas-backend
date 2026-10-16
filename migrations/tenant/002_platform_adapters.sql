ALTER TABLE outbox_events ADD COLUMN consumer text NOT NULL DEFAULT 'notifications.v1';
ALTER TABLE outbox_events ADD COLUMN payload_version integer NOT NULL DEFAULT 1 CHECK(payload_version > 0);
ALTER TABLE outbox_events ADD COLUMN operation_id uuid NOT NULL DEFAULT gen_random_uuid();
ALTER TABLE outbox_events ADD COLUMN dead_letter_at timestamptz;
ALTER TABLE outbox_events ADD COLUMN last_error_code text;
CREATE INDEX outbox_reconcile_idx ON outbox_events(published_at) WHERE published_at IS NOT NULL AND dead_letter_at IS NULL;
CREATE TABLE scheduler_ticks (name text NOT NULL, bucket timestamptz NOT NULL, event_id uuid NOT NULL REFERENCES outbox_events(id), PRIMARY KEY(name,bucket));
CREATE TABLE private_objects (
 id uuid PRIMARY KEY, owner_id uuid NOT NULL REFERENCES users(id), original_name text NOT NULL,
 mime_type text NOT NULL, size bigint NOT NULL CHECK(size BETWEEN 1 AND 20971520), sha256 text NOT NULL CHECK(sha256 ~ '^[a-f0-9]{64}$'),
 idempotency_key text NOT NULL, reservation_id uuid NOT NULL,
 status text NOT NULL CHECK(status IN ('PENDING','CONFIRMING','READY','CLEANING','EXPIRED')),
 lease_token uuid, sealed_token uuid, lease_until timestamptz, expires_at timestamptz NOT NULL,
 staging_cleaned_at timestamptz, created_at timestamptz NOT NULL DEFAULT now(), confirmed_at timestamptz,
 UNIQUE(owner_id,idempotency_key)
);
CREATE INDEX private_objects_cleanup_idx ON private_objects(expires_at) WHERE status <> 'READY' AND status <> 'EXPIRED';
CREATE TABLE mail_deliveries (
 id uuid PRIMARY KEY, recipient text NOT NULL, template text NOT NULL, template_version integer NOT NULL,
 encrypted_variables bytea NOT NULL, idempotency_key text NOT NULL UNIQUE, payload_hash text NOT NULL,
 reservation_id uuid NOT NULL, status text NOT NULL CHECK(status IN ('PENDING','SENDING','SENT','AMBIGUOUS','FAILED','CANCELLED')),
 attempts integer NOT NULL DEFAULT 0, next_attempt_at timestamptz NOT NULL DEFAULT now(), lease_token uuid, lease_until timestamptz,
 expires_at timestamptz NOT NULL, created_at timestamptz NOT NULL DEFAULT now(), sent_at timestamptz, last_error_code text
);
CREATE INDEX mail_pending_idx ON mail_deliveries(next_attempt_at) WHERE status='PENDING';
CREATE TABLE job_operation_audits (
 id uuid PRIMARY KEY, event_id uuid, action text NOT NULL, operator text NOT NULL,
 reason text NOT NULL, created_at timestamptz NOT NULL DEFAULT now()
);
