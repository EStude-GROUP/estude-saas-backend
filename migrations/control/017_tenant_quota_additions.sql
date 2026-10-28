-- A school's additions survive plan changes and quota bucket renewals. Public
-- plan limits remain unchanged. Only the console's authenticated function writes.
CREATE TABLE platform.tenant_quota_additions (
 tenant_id uuid PRIMARY KEY REFERENCES platform.tenants(id),
 ai_tokens bigint NOT NULL DEFAULT 0 CHECK(ai_tokens BETWEEN 0 AND 1000000000000),
 email_messages bigint NOT NULL DEFAULT 0 CHECK(email_messages BETWEEN 0 AND 1000000000000),
 storage_bytes bigint NOT NULL DEFAULT 0 CHECK(storage_bytes BETWEEN 0 AND 1000000000000),
 revision bigint NOT NULL DEFAULT 0 CHECK(revision>=0)
);
INSERT INTO platform.tenant_quota_additions(tenant_id) SELECT id FROM platform.tenants;
CREATE FUNCTION platform.seed_tenant_quota_additions() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
BEGIN
 INSERT INTO platform.tenant_quota_additions(tenant_id) VALUES(NEW.id);
 RETURN NEW;
END $$;
REVOKE ALL ON FUNCTION platform.seed_tenant_quota_additions() FROM PUBLIC;
CREATE TRIGGER seed_tenant_quota_additions AFTER INSERT ON platform.tenants FOR EACH ROW EXECUTE FUNCTION platform.seed_tenant_quota_additions();
CREATE TABLE platform.tenant_quota_history (
 id uuid PRIMARY KEY, tenant_id uuid NOT NULL REFERENCES platform.tenants(id),
 revision bigint NOT NULL, operator_id uuid NOT NULL REFERENCES platform.operators(id),
 before_additions jsonb NOT NULL, after_additions jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(), UNIQUE(tenant_id,revision)
);
GRANT SELECT ON platform.tenant_quota_additions TO estude_control,estude_api;
GRANT SELECT ON platform.tenant_quota_history TO estude_control;

-- Missing plan resources stay unentitled, even when an addition is configured.
CREATE FUNCTION platform.quota_limit(p_tenant uuid,p_plan uuid,p_resource text) RETURNS bigint
LANGUAGE sql STABLE SET search_path=pg_catalog,platform AS $$
 SELECT l.max_amount+coalesce(CASE p_resource WHEN 'ai_tokens' THEN q.ai_tokens WHEN 'email_messages' THEN q.email_messages WHEN 'storage_bytes' THEN q.storage_bytes ELSE 0 END,0)
 FROM platform.plan_limits l LEFT JOIN platform.tenant_quota_additions q ON q.tenant_id=p_tenant
 WHERE l.plan_id=p_plan AND l.resource=p_resource
$$;
REVOKE ALL ON FUNCTION platform.quota_limit(uuid,uuid,text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION platform.quota_limit(uuid,uuid,text) TO estude_control,estude_api;

-- Optional subscription changes are validated together against the final limits,
-- rather than an intermediate plan/addition combination that cannot be saved.
CREATE FUNCTION platform.console_set_quota_additions(p_tenant uuid,p_ai bigint,p_email bigint,p_storage bigint,p_expected bigint,p_session uuid,p_plan uuid,p_status text,p_sub_expected bigint) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
DECLARE op uuid; sub platform.tenant_subscriptions; old platform.tenant_quota_additions;
 target_plan uuid; operation uuid:=gen_random_uuid();
BEGIN
 SELECT o.id INTO op FROM platform.operator_sessions s JOIN platform.operators o ON o.id=s.operator_id
 WHERE s.id=p_session AND s.revoked_at IS NULL AND s.expires_at>now() AND o.active FOR SHARE OF s,o;
 IF op IS NULL THEN RAISE EXCEPTION 'operator session required' USING ERRCODE='42501'; END IF;
 IF p_tenant IS NULL OR p_expected IS NULL OR p_expected<0 OR p_ai IS NULL OR p_email IS NULL OR p_storage IS NULL
 OR p_ai NOT BETWEEN 0 AND 1000000000000 OR p_email NOT BETWEEN 0 AND 1000000000000 OR p_storage NOT BETWEEN 0 AND 1000000000000
 OR (p_plan IS NULL)<>(p_status IS NULL) OR (p_plan IS NULL)<>(p_sub_expected IS NULL)
 OR (p_plan IS NOT NULL AND (p_status NOT IN ('TRIAL','ACTIVE','SUSPENDED','EXPIRED') OR p_sub_expected<0)) THEN
  RAISE EXCEPTION 'invalid quota additions' USING ERRCODE='22023';
 END IF;
 -- The same subscription lock serializes reservations, quota edits and billing.
 SELECT * INTO sub FROM platform.tenant_subscriptions WHERE tenant_id=p_tenant FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION 'tenant unavailable' USING ERRCODE='P0002'; END IF;
 SELECT * INTO old FROM platform.tenant_quota_additions WHERE tenant_id=p_tenant FOR UPDATE;
 IF NOT FOUND OR old.revision<>p_expected OR (p_plan IS NOT NULL AND sub.revision<>p_sub_expected) THEN
  RAISE EXCEPTION 'quota or subscription changed' USING ERRCODE='40001';
 END IF;
 target_plan:=coalesce(p_plan,sub.plan_id);
 IF NOT EXISTS(SELECT 1 FROM platform.plans WHERE id=target_plan AND active) THEN
  RAISE EXCEPTION 'plan unavailable' USING ERRCODE='P0002';
 END IF;
 IF EXISTS(
  SELECT 1 FROM platform.quota_usage u LEFT JOIN platform.plan_limits l ON l.plan_id=target_plan AND l.resource=u.resource
  WHERE u.tenant_id=p_tenant AND (u.resource='storage_bytes' OR u.period_start=platform.quota_bucket(sub.period_start,current_date))
  AND (u.used+u.reserved>CASE WHEN l.max_amount IS NULL THEN 0 ELSE l.max_amount+CASE u.resource WHEN 'ai_tokens' THEN p_ai WHEN 'email_messages' THEN p_email WHEN 'storage_bytes' THEN p_storage ELSE 0 END END
   OR (target_plan<>sub.plan_id AND u.reserved>0))
 ) THEN RAISE EXCEPTION 'quota below committed usage' USING ERRCODE='P0101'; END IF;
 IF old.ai_tokens<>p_ai OR old.email_messages<>p_email OR old.storage_bytes<>p_storage THEN
  UPDATE platform.tenant_quota_additions SET ai_tokens=p_ai,email_messages=p_email,storage_bytes=p_storage,revision=revision+1 WHERE tenant_id=p_tenant;
  INSERT INTO platform.tenant_quota_history(id,tenant_id,revision,operator_id,before_additions,after_additions)
  VALUES(operation,p_tenant,old.revision+1,op,
   jsonb_build_object('ai_tokens',old.ai_tokens,'email_messages',old.email_messages,'storage_bytes',old.storage_bytes),
   jsonb_build_object('ai_tokens',p_ai,'email_messages',p_email,'storage_bytes',p_storage));
  INSERT INTO platform.operator_audits(id,operator_id,tenant_id,action,operation_id) VALUES(gen_random_uuid(),op,p_tenant,'QUOTA_UPDATE',operation);
 END IF;
 IF p_plan IS NOT NULL THEN
  UPDATE platform.tenant_subscriptions SET plan_id=p_plan,status=p_status,revision=revision+1 WHERE tenant_id=p_tenant;
  INSERT INTO platform.operator_audits(id,operator_id,tenant_id,action,operation_id) VALUES(gen_random_uuid(),op,p_tenant,'SUBSCRIPTION_UPDATE',gen_random_uuid());
 END IF;
END $$;
REVOKE ALL ON FUNCTION platform.console_set_quota_additions(uuid,bigint,bigint,bigint,bigint,uuid,uuid,text,bigint) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION platform.console_set_quota_additions(uuid,bigint,bigint,bigint,bigint,uuid,uuid,text,bigint) TO estude_control;

-- Runtime reservations and paid plan changes use the same effective limits.
CREATE OR REPLACE FUNCTION platform.reserve_quota(p_resource text,p_amount bigint,p_key text,p_id uuid) RETURNS uuid
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
DECLARE tid uuid := platform.current_tenant(); sub platform.tenant_subscriptions; existing platform.quota_reservations; maximum bigint; usage platform.quota_usage; bucket_start date;
BEGIN
 IF p_amount <= 0 OR p_amount > 1000000000000 OR length(p_key) NOT BETWEEN 1 AND 160 OR p_id IS NULL THEN RAISE EXCEPTION 'invalid quota request' USING ERRCODE='22023'; END IF;
 SELECT * INTO sub FROM platform.tenant_subscriptions WHERE tenant_id=tid FOR UPDATE;
 SELECT * INTO existing FROM platform.quota_reservations WHERE tenant_id=tid AND idempotency_key=p_key;
 IF FOUND THEN
  IF existing.resource<>p_resource OR existing.amount<>p_amount THEN RAISE EXCEPTION 'quota key conflict' USING ERRCODE='23505'; END IF;
  IF existing.state='RELEASED' THEN RAISE EXCEPTION 'quota key already released' USING ERRCODE='23505'; END IF;
  RETURN existing.id;
 END IF;
 IF sub.tenant_id IS NULL OR sub.status NOT IN ('TRIAL','ACTIVE') OR sub.period_end <= now() THEN RAISE EXCEPTION 'subscription unavailable' USING ERRCODE='42501'; END IF;
 SELECT platform.quota_limit(tid,sub.plan_id,p_resource) INTO maximum FROM platform.plans WHERE id=sub.plan_id AND active;
 IF maximum IS NULL THEN RAISE EXCEPTION 'resource not entitled' USING ERRCODE='42501'; END IF;
 bucket_start:=CASE WHEN p_resource='storage_bytes' THEN DATE '1970-01-01' ELSE platform.quota_bucket(sub.period_start,current_date) END;
 INSERT INTO platform.quota_usage(tenant_id,resource,period_start) VALUES(tid,p_resource,bucket_start) ON CONFLICT DO NOTHING;
 SELECT * INTO usage FROM platform.quota_usage WHERE tenant_id=tid AND resource=p_resource AND period_start=bucket_start FOR UPDATE;
 IF p_amount > maximum-usage.used-usage.reserved THEN RAISE EXCEPTION 'quota exceeded' USING ERRCODE='P0001'; END IF;
 UPDATE platform.quota_usage SET reserved=reserved+p_amount WHERE tenant_id=tid AND resource=p_resource AND period_start=bucket_start;
 INSERT INTO platform.quota_reservations(id,tenant_id,resource,period_start,amount,idempotency_key,state) VALUES(p_id,tid,p_resource,bucket_start,p_amount,p_key,'RESERVED');
 RETURN p_id;
END $$;

CREATE OR REPLACE FUNCTION platform.billing_apply(p_order uuid) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
DECLARE o platform.billing_orders; sub platform.tenant_subscriptions; s_start timestamptz; s_end timestamptz; live boolean; conflicts bigint; bucket date;
BEGIN
 SELECT * INTO o FROM platform.billing_orders WHERE id=p_order FOR UPDATE;
 SELECT * INTO sub FROM platform.tenant_subscriptions WHERE tenant_id=o.tenant_id FOR UPDATE;
 IF NOT FOUND THEN PERFORM platform.billing_fail(o.id,'NO_SUBSCRIPTION'); RETURN; END IF;
 live := sub.status='ACTIVE' AND sub.period_end>now();
 IF o.kind='RENEW' THEN
  IF sub.plan_id<>o.plan_id THEN PERFORM platform.billing_fail(o.id,'PLAN_CHANGED'); RETURN; END IF;
  s_start := CASE WHEN sub.period_end>now() THEN sub.period_end ELSE now() END;
  s_end := platform.billing_add_cycle(s_start,o.cycle);
  UPDATE platform.tenant_subscriptions SET period_end=s_end,
   status=CASE WHEN status IN ('EXPIRED','TRIAL') THEN 'ACTIVE' ELSE status END,
   period_start=CASE WHEN sub.period_end<=now() THEN current_date ELSE period_start END,
   revision=revision+1 WHERE tenant_id=o.tenant_id;
 ELSE
  bucket := platform.quota_bucket(sub.period_start,current_date);
  SELECT count(*) INTO conflicts FROM platform.quota_usage u
   WHERE u.tenant_id=o.tenant_id AND (u.resource='storage_bytes' OR u.period_start=bucket) AND u.used+u.reserved>coalesce(platform.quota_limit(u.tenant_id,o.plan_id,u.resource),0);
  IF conflicts>0 THEN PERFORM platform.billing_fail(o.id,'QUOTA_CONFLICT'); RETURN; END IF;
  s_start := now();
  s_end := platform.billing_add_cycle(s_start,o.cycle);
  UPDATE platform.tenant_subscriptions SET plan_id=o.plan_id,period_end=s_end,
   status=CASE WHEN status IN ('EXPIRED','TRIAL') THEN 'ACTIVE' ELSE status END,
   period_start=CASE WHEN live THEN period_start ELSE current_date END,
   revision=revision+1 WHERE tenant_id=o.tenant_id;
  UPDATE platform.billing_orders SET superseded_by=o.id WHERE tenant_id=o.tenant_id AND id<>o.id AND status='PAID' AND superseded_by IS NULL AND period_end>now();
 END IF;
 UPDATE platform.billing_orders SET period_start=s_start,period_end=s_end,fulfilment_status='DONE',updated_at=now() WHERE id=o.id;
 PERFORM platform.billing_issue_invoice(o.id);
 INSERT INTO platform.tenant_audits(id,tenant_id,action,operator) VALUES(gen_random_uuid(),o.tenant_id,'BILLING:'||o.kind||':'||o.order_code,'billing');
END $$;
