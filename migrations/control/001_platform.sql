CREATE TABLE platform.tenants (
    id uuid PRIMARY KEY,
    slug text NOT NULL UNIQUE CHECK (slug ~ '^[a-z][a-z0-9-]{1,48}[a-z0-9]$'),
    name text NOT NULL,
    schema_name text NOT NULL UNIQUE,
    status text NOT NULL CHECK (status IN ('PROVISIONING', 'ACTIVE', 'SUSPENDED')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (schema_name = 'tenant_' || replace(id::text, '-', ''))
);
CREATE TABLE platform.tenant_domains (
    hostname text PRIMARY KEY CHECK (hostname = lower(hostname)),
    tenant_id uuid NOT NULL REFERENCES platform.tenants(id),
    portal text NOT NULL CHECK (portal IN ('admin', 'teacher', 'student', 'parent'))
);
CREATE INDEX tenant_domains_tenant_idx ON platform.tenant_domains(tenant_id);
CREATE TABLE platform.tenant_audits (
    id uuid PRIMARY KEY,
    tenant_id uuid NOT NULL REFERENCES platform.tenants(id),
    action text NOT NULL,
    operator text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
GRANT USAGE ON SCHEMA platform TO estude_api, estude_worker, estude_dispatcher;
GRANT SELECT ON platform.tenants, platform.tenant_domains TO estude_api, estude_worker, estude_dispatcher;
