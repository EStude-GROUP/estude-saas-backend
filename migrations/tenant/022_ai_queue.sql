-- Fair per-school queue for AI work. A ticket is WAITING until a slot is free,
-- ACTIVE while it holds one (bounded by lease_until so a crashed holder frees it),
-- then DONE. ABANDONED/EXPIRED rows keep their place in line for a short while:
-- a client that was told to retry resumes with its original seniority.
CREATE TABLE ai_queue_tickets (
 id uuid PRIMARY KEY,
 owner_id uuid NOT NULL,
 kind text NOT NULL CHECK(char_length(kind) BETWEEN 1 AND 60),
 lane text NOT NULL CHECK(lane IN('INTERACTIVE','BACKGROUND')),
 status text NOT NULL CHECK(status IN('WAITING','ACTIVE','DONE','ABANDONED','EXPIRED')),
 seniority_at timestamptz NOT NULL,
 sort_key timestamptz NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 touched_at timestamptz NOT NULL DEFAULT now(),
 activated_at timestamptz,
 lease_until timestamptz,
 finished_at timestamptz,
 CHECK(status<>'ACTIVE' OR (lease_until IS NOT NULL AND activated_at IS NOT NULL)),
 CHECK(status IN('WAITING','ACTIVE') OR finished_at IS NOT NULL)
);
CREATE INDEX ai_queue_waiting ON ai_queue_tickets(sort_key,id) WHERE status='WAITING';
CREATE INDEX ai_queue_active ON ai_queue_tickets(lease_until) WHERE status='ACTIVE';
CREATE INDEX ai_queue_owner ON ai_queue_tickets(owner_id,kind,status);
CREATE INDEX ai_queue_finished ON ai_queue_tickets(finished_at) WHERE finished_at IS NOT NULL;
