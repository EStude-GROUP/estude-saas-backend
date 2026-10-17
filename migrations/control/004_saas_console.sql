-- Durable provisioning requests. No plaintext password and no owner credential
-- reaches the control API. Only the explicit provisioner can create schemas.
CREATE TABLE platform.provision_requests (
 id uuid PRIMARY KEY, slug text NOT NULL CHECK(slug ~ '^[a-z][a-z0-9-]{1,48}[a-z0-9]$'),
 name text NOT NULL, admin_account text NOT NULL, password_hash text,
 operator_id uuid NOT NULL REFERENCES platform.operators(id),
 status text NOT NULL DEFAULT 'PENDING' CHECK(status IN ('PENDING','SUCCEEDED','FAILED')),
 tenant_id uuid REFERENCES platform.tenants(id), error_code text,
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
 CHECK ((status='PENDING' AND password_hash IS NOT NULL AND tenant_id IS NULL)
    OR (status='SUCCEEDED' AND password_hash IS NULL AND tenant_id IS NOT NULL)
    OR (status='FAILED' AND password_hash IS NULL AND tenant_id IS NULL))
);
CREATE UNIQUE INDEX provision_pending_slug ON platform.provision_requests(slug) WHERE status='PENDING';
GRANT INSERT ON platform.provision_requests TO estude_control;
GRANT SELECT(id,slug,name,admin_account,operator_id,status,tenant_id,error_code,created_at,updated_at)
 ON platform.provision_requests TO estude_control;

-- A narrow platform lifecycle operation, with the same lock order as tenancy.
-- The caller must supply a live, independently authenticated operator session.
CREATE FUNCTION platform.console_set_tenant_status(p_tenant uuid,p_expected text,p_status text,p_session uuid)
RETURNS void LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
DECLARE t platform.tenants; op uuid;
BEGIN
 SELECT o.id INTO op FROM platform.operator_sessions s JOIN platform.operators o ON o.id=s.operator_id
 WHERE s.id=p_session AND s.revoked_at IS NULL AND s.expires_at>now() AND o.active;
 IF op IS NULL THEN RAISE EXCEPTION 'operator session required' USING ERRCODE='42501'; END IF;
 IF p_status NOT IN ('ACTIVE','SUSPENDED') OR p_expected NOT IN ('ACTIVE','SUSPENDED') THEN
  RAISE EXCEPTION 'invalid tenant status' USING ERRCODE='22023';
 END IF;
 SELECT * INTO t FROM platform.tenants WHERE id=p_tenant;
 IF NOT FOUND THEN RAISE EXCEPTION 'tenant unavailable' USING ERRCODE='P0002'; END IF;
 PERFORM pg_advisory_xact_lock(hashtextextended('estude:tenant:'||t.slug,0));
 PERFORM pg_advisory_xact_lock(hashtextextended('estude:tenant-id:'||t.id::text,0));
 SELECT * INTO t FROM platform.tenants WHERE id=p_tenant FOR UPDATE;
 IF t.status<>p_expected THEN RAISE EXCEPTION 'tenant status changed' USING ERRCODE='40001'; END IF;
 UPDATE platform.tenants SET status=p_status,updated_at=now() WHERE id=t.id;
 INSERT INTO platform.tenant_audits(id,tenant_id,action,operator)
 VALUES(gen_random_uuid(),t.id,'STATUS:'||p_status,op::text);
 INSERT INTO platform.operator_audits(id,operator_id,tenant_id,action,operation_id)
 VALUES(gen_random_uuid(),op,t.id,'TENANT_STATUS:'||p_status,gen_random_uuid());
END $$;
REVOKE ALL ON FUNCTION platform.console_set_tenant_status(uuid,text,text,uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION platform.console_set_tenant_status(uuid,text,text,uuid) TO estude_control;
