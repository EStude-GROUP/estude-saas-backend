-- Control receives only these narrow operations, never access to tenant users
-- or credential hashes. Both functions require a live SaaS operator session.
CREATE TABLE platform.tenant_admin_password_resets (
 id uuid PRIMARY KEY, tenant_id uuid NOT NULL REFERENCES platform.tenants(id),
 user_id uuid NOT NULL, operator_id uuid NOT NULL REFERENCES platform.operators(id),
 created_at timestamptz NOT NULL DEFAULT now()
);
GRANT SELECT ON platform.tenant_admin_password_resets TO estude_control;

CREATE FUNCTION platform.console_tenant_admin_accounts(p_tenant uuid,p_session uuid)
RETURNS TABLE(id uuid,account_name text,full_name text,status text)
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
DECLARE school platform.tenants; op uuid;
BEGIN
 SELECT o.id INTO op FROM platform.operator_sessions s JOIN platform.operators o ON o.id=s.operator_id
 WHERE s.id=p_session AND s.revoked_at IS NULL AND s.expires_at>now() AND o.active FOR SHARE OF s,o;
 IF op IS NULL THEN RAISE EXCEPTION 'operator session required' USING ERRCODE='42501'; END IF;
 PERFORM pg_advisory_xact_lock_shared(hashtextextended('estude:tenant-id:'||p_tenant::text,0));
 SELECT * INTO school FROM platform.tenants t WHERE t.id=p_tenant;
 IF NOT FOUND OR school.status NOT IN ('ACTIVE','SUSPENDED')
 OR school.schema_name <> 'tenant_'||replace(p_tenant::text,'-','') THEN
  RAISE EXCEPTION 'tenant unavailable' USING ERRCODE='P0002';
 END IF;
 PERFORM pg_advisory_xact_lock_shared(hashtextextended(school.schema_name||':identity',0));
 RETURN QUERY EXECUTE format('SELECT id,account_name,full_name,status FROM %I.users WHERE role=''ADMIN'' AND deleted_at IS NULL ORDER BY account_name,id',school.schema_name);
END $$;
REVOKE ALL ON FUNCTION platform.console_tenant_admin_accounts(uuid,uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION platform.console_tenant_admin_accounts(uuid,uuid) TO estude_control;

CREATE FUNCTION platform.console_reset_tenant_admin_password(p_tenant uuid,p_user uuid,p_hash text,p_session uuid)
RETURNS void LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
DECLARE school platform.tenants; op uuid; target uuid; operation uuid := gen_random_uuid();
BEGIN
 SELECT o.id INTO op FROM platform.operator_sessions s JOIN platform.operators o ON o.id=s.operator_id
 WHERE s.id=p_session AND s.revoked_at IS NULL AND s.expires_at>now() AND o.active FOR SHARE OF s,o;
 IF op IS NULL THEN RAISE EXCEPTION 'operator session required' USING ERRCODE='42501'; END IF;
 IF p_user IS NULL OR p_hash IS NULL
 OR p_hash !~ '^\$argon2id\$v=19\$m=65536,t=3,p=1\$[A-Za-z0-9+/]{22}\$[A-Za-z0-9+/]{43}$' THEN
  RAISE EXCEPTION 'invalid credential' USING ERRCODE='22023';
 END IF;
 -- Match tenancy and identity writers, including login and refresh, so no old
 -- password can create a surviving session while the reset commits.
 PERFORM pg_advisory_xact_lock_shared(hashtextextended('estude:tenant-id:'||p_tenant::text,0));
 SELECT * INTO school FROM platform.tenants t WHERE t.id=p_tenant;
 IF NOT FOUND OR school.status NOT IN ('ACTIVE','SUSPENDED')
 OR school.schema_name <> 'tenant_'||replace(p_tenant::text,'-','') THEN
  RAISE EXCEPTION 'tenant unavailable' USING ERRCODE='P0002';
 END IF;
 PERFORM pg_advisory_xact_lock(hashtextextended(school.schema_name||':identity',0));
 EXECUTE format('UPDATE %I.users SET password_hash=$1,updated_at=now() WHERE id=$2 AND role=''ADMIN'' AND deleted_at IS NULL RETURNING id',school.schema_name)
 INTO target USING p_hash,p_user;
 IF target IS NULL THEN RAISE EXCEPTION 'admin unavailable' USING ERRCODE='P0002'; END IF;
 EXECUTE format('UPDATE %I.refresh_sessions SET revoked_at=now() WHERE user_id=$1 AND revoked_at IS NULL',school.schema_name) USING target;
 EXECUTE format('UPDATE %I.auth_otp_challenges SET consumed_at=now(),code_hash=NULL,password_hash_snapshot=NULL WHERE user_id=$1 AND consumed_at IS NULL',school.schema_name) USING target;
 EXECUTE format('INSERT INTO %I.identity_audits(id,target_id,action) VALUES($1,$2,''PASSWORD_RESET_BY_SAAS'')',school.schema_name) USING operation,target;
 INSERT INTO platform.tenant_admin_password_resets(id,tenant_id,user_id,operator_id) VALUES(operation,p_tenant,target,op);
 INSERT INTO platform.operator_audits(id,operator_id,tenant_id,action,operation_id)
 VALUES(gen_random_uuid(),op,p_tenant,'TENANT_ADMIN_PASSWORD_RESET',operation);
END $$;
REVOKE ALL ON FUNCTION platform.console_reset_tenant_admin_password(uuid,uuid,text,uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION platform.console_reset_tenant_admin_password(uuid,uuid,text,uuid) TO estude_control;
