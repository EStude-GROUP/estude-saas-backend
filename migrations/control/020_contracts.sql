-- Online contracts for paid SaaS orders and the buyer's recorded acceptance of the
-- legal documents. A contract row is an immutable snapshot (content) of the terms the
-- customer accepted; only its lifecycle and e-mail delivery state change afterwards.

CREATE SEQUENCE platform.contract_number_seq;

-- Contracts are issued only for orders paid from the moment this feature is deployed.
-- Customers who paid earlier are never back-filled or e-mailed unexpectedly.
CREATE TABLE platform.contract_settings (
 id text PRIMARY KEY DEFAULT 'current' CHECK(id='current'),
 issue_from timestamptz NOT NULL
);
INSERT INTO platform.contract_settings(id,issue_from) VALUES('current',now());

-- Click-wrap acceptance captured when the order is created (before payment).
CREATE TABLE platform.billing_order_terms (
 order_id uuid PRIMARY KEY REFERENCES platform.billing_orders(id),
 terms_version text NOT NULL CHECK(length(terms_version) BETWEEN 1 AND 32),
 accepted_at timestamptz NOT NULL DEFAULT now(),
 accepted_ip text NOT NULL DEFAULT '' CHECK(length(accepted_ip) <= 64),
 user_agent text NOT NULL DEFAULT '' CHECK(length(user_agent) <= 300)
);

CREATE TABLE platform.contracts (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 number text NOT NULL UNIQUE,
 order_id uuid NOT NULL UNIQUE REFERENCES platform.billing_orders(id),
 tenant_id uuid REFERENCES platform.tenants(id),
 kind text NOT NULL CHECK(kind IN ('NEW','RENEW','UPGRADE')),
 status text NOT NULL DEFAULT 'ACTIVE' CHECK(status IN ('ACTIVE','TERMINATED')),
 terms_version text NOT NULL,
 customer_name text NOT NULL,
 customer_email text NOT NULL,
 customer_phone text NOT NULL DEFAULT '',
 school_name text,
 plan_code text NOT NULL,
 plan_name text NOT NULL,
 cycle text NOT NULL CHECK(cycle IN ('MONTH','YEAR')),
 list_amount bigint NOT NULL,
 credit_amount bigint NOT NULL DEFAULT 0,
 amount bigint NOT NULL,
 period_start timestamptz,
 period_end timestamptz,
 signed_at timestamptz NOT NULL,
 accepted_ip text NOT NULL DEFAULT '',
 content jsonb NOT NULL,
 email_status text NOT NULL DEFAULT 'PENDING' CHECK(email_status IN ('PENDING','SENT','FAILED')),
 email_attempts integer NOT NULL DEFAULT 0,
 email_next_attempt_at timestamptz NOT NULL DEFAULT now(),
 email_sent_at timestamptz,
 email_error text,
 terminated_at timestamptz,
 terminated_reason text CHECK(terminated_reason IS NULL OR length(terminated_reason) <= 500),
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now(),
 CHECK((status='TERMINATED') = (terminated_at IS NOT NULL))
);
CREATE INDEX contracts_created_idx ON platform.contracts(created_at DESC,id DESC);
CREATE INDEX contracts_tenant_idx ON platform.contracts(tenant_id) WHERE tenant_id IS NOT NULL;
CREATE INDEX contracts_email_queue_idx ON platform.contracts(email_next_attempt_at) WHERE email_status='PENDING';

-- The owner-run provisioner issues contracts and sends e-mail; the control API only
-- records acceptance, reads contracts and manages delivery/termination state.
GRANT SELECT,INSERT ON platform.billing_order_terms TO estude_control;
GRANT SELECT ON platform.contracts TO estude_control;
GRANT UPDATE(status,terminated_at,terminated_reason,email_status,email_attempts,email_next_attempt_at,email_error,updated_at)
 ON platform.contracts TO estude_control;
