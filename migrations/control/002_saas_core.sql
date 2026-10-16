DO $$ BEGIN IF NOT EXISTS(SELECT 1 FROM pg_roles WHERE rolname='estude_control') THEN CREATE ROLE estude_control NOINHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS NOLOGIN; END IF; END $$;
CREATE TABLE platform.operators (
 id uuid PRIMARY KEY, account_name text NOT NULL UNIQUE, password_hash text NOT NULL,
 active boolean NOT NULL DEFAULT true, created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE platform.operator_sessions (
 id uuid PRIMARY KEY, operator_id uuid NOT NULL REFERENCES platform.operators(id),
 expires_at timestamptz NOT NULL, revoked_at timestamptz, created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE platform.operator_audits (
 id uuid PRIMARY KEY, operator_id uuid REFERENCES platform.operators(id), action text NOT NULL,
 tenant_id uuid REFERENCES platform.tenants(id), operation_id uuid NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE platform.plans (id uuid PRIMARY KEY, code text UNIQUE NOT NULL, name text NOT NULL, active boolean NOT NULL DEFAULT true);
CREATE TABLE platform.plan_limits (plan_id uuid REFERENCES platform.plans(id), resource text NOT NULL CHECK(resource ~ '^[a-z][a-z0-9_]{1,63}$'), max_amount bigint NOT NULL CHECK(max_amount >= 0), PRIMARY KEY(plan_id,resource));
CREATE TABLE platform.plan_features (plan_id uuid REFERENCES platform.plans(id), feature text NOT NULL, enabled boolean NOT NULL, PRIMARY KEY(plan_id,feature));
CREATE TABLE platform.tenant_subscriptions (
 tenant_id uuid PRIMARY KEY REFERENCES platform.tenants(id), plan_id uuid NOT NULL REFERENCES platform.plans(id),
 status text NOT NULL CHECK(status IN ('TRIAL','ACTIVE','SUSPENDED','EXPIRED')),
 period_start date NOT NULL, period_end timestamptz NOT NULL, revision bigint NOT NULL DEFAULT 0,
 CHECK(period_end > period_start::timestamptz)
);
CREATE TABLE platform.tenant_settings (
 tenant_id uuid PRIMARY KEY REFERENCES platform.tenants(id), display_name text NOT NULL, logo_object_id uuid,
 primary_color text NOT NULL DEFAULT '#2563eb' CHECK(primary_color ~ '^#[0-9a-fA-F]{6}$'),
 timezone text NOT NULL DEFAULT 'Asia/Ho_Chi_Minh' CHECK(timezone = 'Asia/Ho_Chi_Minh'), revision bigint NOT NULL DEFAULT 0
);
CREATE TABLE platform.quota_usage (
 tenant_id uuid REFERENCES platform.tenants(id), resource text NOT NULL, period_start date NOT NULL,
 used bigint NOT NULL DEFAULT 0 CHECK(used >= 0), reserved bigint NOT NULL DEFAULT 0 CHECK(reserved >= 0),
 PRIMARY KEY(tenant_id,resource,period_start)
);
CREATE TABLE platform.quota_reservations (
 id uuid PRIMARY KEY, tenant_id uuid NOT NULL REFERENCES platform.tenants(id), resource text NOT NULL,
 period_start date NOT NULL, amount bigint NOT NULL CHECK(amount > 0), idempotency_key text NOT NULL,
 state text NOT NULL CHECK(state IN ('RESERVED','CAPTURED','RELEASED')),
 created_at timestamptz NOT NULL DEFAULT now(), settled_at timestamptz,
 UNIQUE(tenant_id,idempotency_key), FOREIGN KEY(tenant_id,resource,period_start) REFERENCES platform.quota_usage(tenant_id,resource,period_start)
);
CREATE INDEX quota_open_idx ON platform.quota_reservations(tenant_id,created_at) WHERE state='RESERVED';
INSERT INTO platform.plans VALUES ('20000000-0000-4000-8000-000000000001','starter','Starter',true);
INSERT INTO platform.plan_limits VALUES
 ('20000000-0000-4000-8000-000000000001','storage_bytes',1073741824),
 ('20000000-0000-4000-8000-000000000001','ai_tokens',100000),
 ('20000000-0000-4000-8000-000000000001','email_messages',1000);
INSERT INTO platform.plan_features VALUES ('20000000-0000-4000-8000-000000000001','ai',true);
INSERT INTO platform.tenant_settings(tenant_id,display_name) SELECT id,name FROM platform.tenants;
INSERT INTO platform.tenant_subscriptions(tenant_id,plan_id,status,period_start,period_end)
 SELECT id,'20000000-0000-4000-8000-000000000001','TRIAL',current_date,now()+interval '30 days' FROM platform.tenants;
GRANT USAGE ON SCHEMA platform TO estude_control;
GRANT SELECT ON platform.tenants,platform.tenant_domains,platform.schema_migrations,platform.tenant_audits TO estude_control;
GRANT SELECT,INSERT,UPDATE ON platform.operators,platform.operator_sessions,platform.plans,platform.plan_limits,platform.plan_features,platform.tenant_subscriptions,platform.tenant_settings TO estude_control;
GRANT SELECT,INSERT ON platform.operator_audits TO estude_control;
GRANT SELECT ON platform.quota_usage,platform.quota_reservations TO estude_control;
GRANT SELECT ON platform.schema_migrations TO estude_api,estude_worker,estude_dispatcher;

-- current_setting('role') remains the SET LOCAL tenant role within SECURITY DEFINER.
-- No caller-supplied tenant ID, no dynamic SQL, no grants to public.
CREATE FUNCTION platform.current_tenant() RETURNS uuid LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
DECLARE tid uuid;
BEGIN
 SELECT id INTO tid FROM platform.tenants WHERE schema_name=current_setting('role') AND status='ACTIVE';
 IF tid IS NULL THEN RAISE EXCEPTION 'tenant context required' USING ERRCODE='42501'; END IF;
 RETURN tid;
END $$;
CREATE FUNCTION platform.reserve_quota(p_resource text,p_amount bigint,p_key text,p_id uuid) RETURNS uuid
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
DECLARE tid uuid := platform.current_tenant(); sub platform.tenant_subscriptions; existing platform.quota_reservations; maximum bigint; usage platform.quota_usage; bucket_start date;
BEGIN
 IF p_amount <= 0 OR p_amount > 1000000000000 OR length(p_key) NOT BETWEEN 1 AND 160 OR p_id IS NULL THEN RAISE EXCEPTION 'invalid quota request' USING ERRCODE='22023'; END IF;
 -- Subscription lock serializes reserve and plan/period changes for this tenant.
 SELECT * INTO sub FROM platform.tenant_subscriptions WHERE tenant_id=tid FOR UPDATE;
 SELECT * INTO existing FROM platform.quota_reservations WHERE tenant_id=tid AND idempotency_key=p_key;
 IF FOUND THEN
  IF existing.resource<>p_resource OR existing.amount<>p_amount THEN RAISE EXCEPTION 'quota key conflict' USING ERRCODE='23505'; END IF;
  IF existing.state='RELEASED' THEN RAISE EXCEPTION 'quota key already released' USING ERRCODE='23505'; END IF;
  RETURN existing.id;
 END IF;
 IF sub.tenant_id IS NULL OR sub.status NOT IN ('TRIAL','ACTIVE') OR sub.period_end <= now() THEN RAISE EXCEPTION 'subscription unavailable' USING ERRCODE='42501'; END IF;
 SELECT l.max_amount INTO maximum FROM platform.plan_limits l JOIN platform.plans p ON p.id=l.plan_id WHERE l.plan_id=sub.plan_id AND l.resource=p_resource AND p.active;
 IF maximum IS NULL THEN RAISE EXCEPTION 'resource not entitled' USING ERRCODE='42501'; END IF;
 bucket_start:=CASE WHEN p_resource='storage_bytes' THEN DATE '1970-01-01' ELSE sub.period_start END;
 INSERT INTO platform.quota_usage(tenant_id,resource,period_start) VALUES(tid,p_resource,bucket_start) ON CONFLICT DO NOTHING;
 SELECT * INTO usage FROM platform.quota_usage WHERE tenant_id=tid AND resource=p_resource AND period_start=bucket_start FOR UPDATE;
 IF p_amount > maximum-usage.used-usage.reserved THEN RAISE EXCEPTION 'quota exceeded' USING ERRCODE='P0001'; END IF;
 UPDATE platform.quota_usage SET reserved=reserved+p_amount WHERE tenant_id=tid AND resource=p_resource AND period_start=bucket_start;
 INSERT INTO platform.quota_reservations(id,tenant_id,resource,period_start,amount,idempotency_key,state) VALUES(p_id,tid,p_resource,bucket_start,p_amount,p_key,'RESERVED');
 RETURN p_id;
END $$;
CREATE FUNCTION platform.settle_quota(p_id uuid,p_capture boolean) RETURNS text
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
DECLARE tid uuid := platform.current_tenant(); r platform.quota_reservations; wanted text := CASE WHEN p_capture THEN 'CAPTURED' ELSE 'RELEASED' END;
BEGIN
 -- Same lock order as reserve. Old-period reservations settle against their stored period.
 PERFORM 1 FROM platform.tenant_subscriptions WHERE tenant_id=tid FOR UPDATE;
 SELECT * INTO r FROM platform.quota_reservations WHERE id=p_id AND tenant_id=tid FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION 'reservation unavailable' USING ERRCODE='42501'; END IF;
 IF r.state=wanted THEN RETURN r.state; END IF;
 IF r.state<>'RESERVED' THEN RAISE EXCEPTION 'reservation already settled' USING ERRCODE='23505'; END IF;
 UPDATE platform.quota_usage SET reserved=reserved-r.amount,used=used+CASE WHEN p_capture THEN r.amount ELSE 0 END WHERE tenant_id=tid AND resource=r.resource AND period_start=r.period_start;
 UPDATE platform.quota_reservations SET state=wanted,settled_at=now() WHERE id=r.id;
 RETURN wanted;
END $$;
CREATE FUNCTION platform.tenant_entitled(p_feature text) RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
 SELECT COALESCE((SELECT f.enabled FROM platform.tenant_subscriptions s JOIN platform.plans p ON p.id=s.plan_id JOIN platform.plan_features f ON f.plan_id=p.id WHERE s.tenant_id=platform.current_tenant() AND s.status IN ('ACTIVE','TRIAL') AND s.period_end>now() AND p.active AND f.feature=p_feature),false)
$$;
REVOKE ALL ON FUNCTION platform.current_tenant(),platform.reserve_quota(text,bigint,text,uuid),platform.settle_quota(uuid,boolean),platform.tenant_entitled(text) FROM PUBLIC;

CREATE FUNCTION platform.tenant_branding() RETURNS jsonb LANGUAGE sql STABLE SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
 SELECT jsonb_build_object('displayName',display_name,'primaryColor',primary_color,'timezone',timezone,'revision',revision) FROM platform.tenant_settings WHERE tenant_id=platform.current_tenant()
$$;
REVOKE ALL ON FUNCTION platform.tenant_branding() FROM PUBLIC;
