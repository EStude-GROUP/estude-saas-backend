-- Durable provider work follows the committed hostname mappings. Provider calls
-- run outside school/payment transactions; failures cannot undo paid purchases.
CREATE TABLE platform.domain_provision_jobs (
 hostname text PRIMARY KEY,
 tenant_id uuid NOT NULL REFERENCES platform.tenants(id),
 portal text NOT NULL CHECK(portal IN ('admin','teacher','student','parent')),
 status text NOT NULL DEFAULT 'PENDING' CHECK(status IN ('PENDING','PROCESSING','WAITING','READY','ERROR','REMOVED')),
 revision bigint NOT NULL DEFAULT 1,
 attempts integer NOT NULL DEFAULT 0,
 next_attempt_at timestamptz NOT NULL DEFAULT now(),
 lease_until timestamptz,
 last_error text,
 updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX domain_provision_due ON platform.domain_provision_jobs(next_attempt_at) WHERE status IN ('PENDING','WAITING','ERROR','PROCESSING');
GRANT SELECT ON platform.domain_provision_jobs TO estude_control,estude_api;

CREATE FUNCTION platform.enqueue_domain_mapping() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
BEGIN
 IF TG_OP='DELETE' THEN
  UPDATE platform.domain_provision_jobs SET status='REMOVED',revision=revision+1,lease_until=NULL,updated_at=now() WHERE hostname=OLD.hostname;
  RETURN OLD;
 END IF;
 INSERT INTO platform.domain_provision_jobs(hostname,tenant_id,portal)
 VALUES(NEW.hostname,NEW.tenant_id,NEW.portal)
 ON CONFLICT(hostname) DO UPDATE SET tenant_id=excluded.tenant_id,portal=excluded.portal,status='PENDING',revision=domain_provision_jobs.revision+1,attempts=0,next_attempt_at=now(),lease_until=NULL,last_error=NULL,updated_at=now();
 RETURN NEW;
END $$;
REVOKE ALL ON FUNCTION platform.enqueue_domain_mapping() FROM PUBLIC;
CREATE TRIGGER enqueue_domain_mapping AFTER INSERT OR DELETE ON platform.tenant_domains FOR EACH ROW EXECUTE FUNCTION platform.enqueue_domain_mapping();

CREATE FUNCTION platform.console_retry_domains(p_tenant uuid,p_session uuid) RETURNS void LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
DECLARE op uuid;
BEGIN
 SELECT o.id INTO op FROM platform.operator_sessions s JOIN platform.operators o ON o.id=s.operator_id
 WHERE s.id=p_session AND s.revoked_at IS NULL AND s.expires_at>now() AND o.active FOR SHARE OF s,o;
 IF op IS NULL THEN RAISE EXCEPTION 'operator session required' USING ERRCODE='42501'; END IF;
 IF NOT EXISTS(SELECT 1 FROM platform.tenants WHERE id=p_tenant) THEN RAISE EXCEPTION 'tenant unavailable' USING ERRCODE='P0002'; END IF;
 INSERT INTO platform.domain_provision_jobs(hostname,tenant_id,portal)
 SELECT hostname,tenant_id,portal FROM platform.tenant_domains WHERE tenant_id=p_tenant
 ON CONFLICT(hostname) DO UPDATE SET tenant_id=excluded.tenant_id,portal=excluded.portal,status='PENDING',revision=domain_provision_jobs.revision+1,attempts=0,next_attempt_at=now(),lease_until=NULL,last_error=NULL,updated_at=now();
 INSERT INTO platform.operator_audits(id,operator_id,tenant_id,action,operation_id) VALUES(gen_random_uuid(),op,p_tenant,'DOMAIN_SYNC_REQUESTED',gen_random_uuid());
END $$;
REVOKE ALL ON FUNCTION platform.console_retry_domains(uuid,uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION platform.console_retry_domains(uuid,uuid) TO estude_control;

-- New and explicitly updated schools use a single DNS label for each portal.
-- Existing mappings remain intact until an operator saves the school profile.
CREATE OR REPLACE FUNCTION platform.console_set_tenant_profile(p_tenant uuid,p_name text,p_slug text,p_base text,p_expected bigint,p_session uuid)
RETURNS void LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
DECLARE t platform.tenants; op uuid; old_domains jsonb; new_domains jsonb; operation uuid := gen_random_uuid();
BEGIN
 SELECT o.id INTO op FROM platform.operator_sessions s JOIN platform.operators o ON o.id=s.operator_id
 WHERE s.id=p_session AND s.revoked_at IS NULL AND s.expires_at>now() AND o.active FOR SHARE OF s,o;
 IF op IS NULL THEN RAISE EXCEPTION 'operator session required' USING ERRCODE='42501'; END IF;
 IF p_tenant IS NULL OR p_name IS NULL OR char_length(btrim(p_name))<2 OR octet_length(p_name)>150
 OR p_slug IS NULL OR p_slug !~ '^[a-z][a-z0-9-]{1,48}[a-z0-9]$'
 OR p_slug IN ('admin','api','app','www','platform','teacher','student','parent','localhost','public','pg-catalog')
 OR p_expected IS NULL OR p_expected<0 OR p_base IS NULL OR length('teacher.'||p_slug||'.'||p_base)>253
 OR NOT (p_base='localhost' OR (p_base ~ '^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$' AND p_base !~ '^[0-9.]+$')) THEN
  RAISE EXCEPTION 'invalid tenant profile' USING ERRCODE='22023';
 END IF;
 -- Serialize against requests/provisioning for the destination slug, then school work.
 PERFORM pg_advisory_xact_lock(hashtextextended('estude:tenant:'||p_slug,0));
 PERFORM pg_advisory_xact_lock(hashtextextended('estude:tenant-id:'||p_tenant::text,0));
 SELECT * INTO t FROM platform.tenants WHERE id=p_tenant FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION 'tenant unavailable' USING ERRCODE='P0002'; END IF;
 IF t.status NOT IN ('ACTIVE','SUSPENDED') OR t.profile_revision<>p_expected THEN
  RAISE EXCEPTION 'tenant profile changed' USING ERRCODE='40001';
 END IF;
 IF EXISTS(SELECT 1 FROM platform.tenants WHERE slug=p_slug AND id<>p_tenant)
 OR EXISTS(SELECT 1 FROM platform.provision_requests WHERE slug=p_slug AND status='PENDING') THEN
  RAISE EXCEPTION 'slug already in use' USING ERRCODE='23505';
 END IF;
 SELECT coalesce(jsonb_agg(jsonb_build_object('hostname',hostname,'portal',portal) ORDER BY portal,hostname),'[]'::jsonb)
 INTO old_domains FROM platform.tenant_domains WHERE tenant_id=p_tenant;
 SELECT jsonb_agg(jsonb_build_object('hostname',portal||'-'||p_slug||'.'||p_base,'portal',portal) ORDER BY portal)
 INTO new_domains FROM unnest(ARRAY['admin','teacher','student','parent']) AS portal;
 IF t.name=p_name AND t.slug=p_slug AND old_domains=new_domains THEN RETURN; END IF;
 -- Unique hostname constraints arbitrate collisions even with concurrent operators.
 DELETE FROM platform.tenant_domains WHERE tenant_id=p_tenant;
 INSERT INTO platform.tenant_domains(hostname,tenant_id,portal)
 SELECT portal||'-'||p_slug||'.'||p_base,p_tenant,portal FROM unnest(ARRAY['admin','teacher','student','parent']) AS portal;
 UPDATE platform.tenants SET name=p_name,slug=p_slug,profile_revision=profile_revision+1,updated_at=now() WHERE id=p_tenant;
 INSERT INTO platform.tenant_profile_history(id,tenant_id,revision,operator_id,before_profile,after_profile)
 VALUES(operation,p_tenant,t.profile_revision+1,op,
  jsonb_build_object('name',t.name,'slug',t.slug,'domains',old_domains),
  jsonb_build_object('name',p_name,'slug',p_slug,'baseDomain',p_base,'domains',new_domains));
 INSERT INTO platform.tenant_audits(id,tenant_id,action,operator) VALUES(gen_random_uuid(),p_tenant,'PROFILE_UPDATED',op::text);
 INSERT INTO platform.operator_audits(id,operator_id,tenant_id,action,operation_id)
 VALUES(gen_random_uuid(),op,p_tenant,'TENANT_PROFILE_UPDATED',operation);
END $$;
