-- Cross-school directory without exposing credentials or granting tenant table access.
CREATE FUNCTION platform.console_admin_directory(p_session uuid,p_tenant uuid,p_search text,p_status text,p_limit integer,p_offset integer)
RETURNS jsonb LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
DECLARE school record; op uuid; query text := ''; result jsonb;
BEGIN
 SELECT o.id INTO op FROM platform.operator_sessions s JOIN platform.operators o ON o.id=s.operator_id
 WHERE s.id=p_session AND s.revoked_at IS NULL AND s.expires_at>now() AND o.active FOR SHARE OF s,o;
 IF op IS NULL THEN RAISE EXCEPTION 'operator session required' USING ERRCODE='42501'; END IF;
 IF p_limit NOT BETWEEN 1 AND 100 OR p_offset<0 OR p_offset>1000000 OR length(p_search)>150 OR p_status NOT IN ('','ACTIVE','LOCKED','INACTIVE','PENDING') THEN
  RAISE EXCEPTION 'invalid filter' USING ERRCODE='22023';
 END IF;
 FOR school IN SELECT * FROM platform.tenants WHERE status IN ('ACTIVE','SUSPENDED') AND (p_tenant IS NULL OR id=p_tenant) ORDER BY id LOOP
  PERFORM pg_advisory_xact_lock_shared(hashtextextended('estude:tenant-id:'||school.id::text,0));
  IF school.schema_name<>'tenant_'||replace(school.id::text,'-','') THEN RAISE EXCEPTION 'tenant unavailable' USING ERRCODE='P0002'; END IF;
  IF query<>'' THEN query:=query||' UNION ALL '; END IF;
  query:=query||format('SELECT %L::uuid AS "tenantId",%L::text AS "schoolName",%L::text AS slug,id,account_name AS "accountName",full_name AS "fullName",status FROM %I.users WHERE role=''ADMIN'' AND deleted_at IS NULL',school.id,school.name,school.slug,school.schema_name);
 END LOOP;
 IF query='' THEN RETURN jsonb_build_object('items','[]'::jsonb,'total',0); END IF;
 EXECUTE 'WITH matched AS (SELECT * FROM ('||query||$query$) accounts
 WHERE ($1='' OR strpos(lower("schoolName"||' '||slug||' '||"accountName"||' '||"fullName"),lower($1))>0)
 AND ($2='' OR status=$2)), page AS (SELECT * FROM matched ORDER BY "schoolName","tenantId","accountName",id LIMIT $3 OFFSET $4)
 SELECT jsonb_build_object('items',coalesce((SELECT jsonb_agg(to_jsonb(page)) FROM page),'[]'::jsonb),'total',(SELECT count(*) FROM matched))$query$
 INTO result USING p_search,p_status,p_limit,p_offset;
 RETURN result;
END $$;
REVOKE ALL ON FUNCTION platform.console_admin_directory(uuid,uuid,text,text,integer,integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION platform.console_admin_directory(uuid,uuid,text,text,integer,integer) TO estude_control;

CREATE FUNCTION platform.console_set_admin_status(p_tenant uuid,p_user uuid,p_expected text,p_status text,p_session uuid)
RETURNS void LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
DECLARE school platform.tenants; op uuid; target uuid; operation uuid := gen_random_uuid();
BEGIN
 SELECT o.id INTO op FROM platform.operator_sessions s JOIN platform.operators o ON o.id=s.operator_id
 WHERE s.id=p_session AND s.revoked_at IS NULL AND s.expires_at>now() AND o.active FOR SHARE OF s,o;
 IF op IS NULL THEN RAISE EXCEPTION 'operator session required' USING ERRCODE='42501'; END IF;
 -- Match tenancy and identity writers, including login and refresh, so no old
 -- password can create a surviving session while the reset commits.
 PERFORM pg_advisory_xact_lock_shared(hashtextextended('estude:tenant-id:'||p_tenant::text,0));
 SELECT * INTO school FROM platform.tenants t WHERE t.id=p_tenant;
 IF NOT FOUND OR school.status NOT IN ('ACTIVE','SUSPENDED')
 OR school.schema_name <> 'tenant_'||replace(p_tenant::text,'-','') THEN
  RAISE EXCEPTION 'tenant unavailable' USING ERRCODE='P0002';
 END IF;
 PERFORM pg_advisory_xact_lock(hashtextextended(school.schema_name||':identity',0));

 IF p_user IS NULL OR p_status NOT IN ('ACTIVE','LOCKED') OR p_expected NOT IN ('ACTIVE','LOCKED','INACTIVE','PENDING') THEN
  RAISE EXCEPTION 'invalid status' USING ERRCODE='22023';
 END IF;
 EXECUTE format('SELECT id FROM %I.users WHERE id=$1 AND role=''ADMIN'' AND deleted_at IS NULL',school.schema_name) INTO target USING p_user;
 IF target IS NULL THEN RAISE EXCEPTION 'admin unavailable' USING ERRCODE='P0002'; END IF;
 EXECUTE format('UPDATE %I.users SET status=$1,updated_at=now() WHERE id=$2 AND status=$3 RETURNING id',school.schema_name) INTO target USING p_status,p_user,p_expected;
 IF target IS NULL THEN RAISE EXCEPTION 'admin status changed' USING ERRCODE='40001'; END IF;
 EXECUTE format('UPDATE %I.refresh_sessions SET revoked_at=now() WHERE user_id=$1 AND revoked_at IS NULL',school.schema_name) USING target;
 EXECUTE format('UPDATE %I.auth_otp_challenges SET consumed_at=now(),code_hash=NULL,password_hash_snapshot=NULL WHERE user_id=$1 AND consumed_at IS NULL',school.schema_name) USING target;
 EXECUTE format('INSERT INTO %I.identity_audits(id,target_id,action) VALUES($1,$2,$3)',school.schema_name) USING operation,target,'ACCOUNT_STATUS_BY_SAAS:'||p_status;
 INSERT INTO platform.operator_audits(id,operator_id,tenant_id,action,operation_id) VALUES(gen_random_uuid(),op,p_tenant,'TENANT_ADMIN_STATUS:'||p_status,operation);
END $$;
REVOKE ALL ON FUNCTION platform.console_set_admin_status(uuid,uuid,text,text,uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION platform.console_set_admin_status(uuid,uuid,text,text,uuid) TO estude_control;

CREATE FUNCTION platform.console_create_admin(p_tenant uuid,p_user uuid,p_name text,p_account text,p_hash text,p_session uuid)
RETURNS void LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
DECLARE school platform.tenants; op uuid; operation uuid := gen_random_uuid(); n bigint;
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

 IF p_name IS NULL OR char_length(p_name) NOT BETWEEN 2 AND 150 OR p_account IS NULL OR p_account !~ '^[a-z0-9._-]{3,50}$' THEN
  RAISE EXCEPTION 'invalid account' USING ERRCODE='22023';
 END IF;
 -- Same lock as the tenant trigger; include locked/inactive administrators.
 PERFORM pg_advisory_xact_lock(hashtextextended(school.schema_name||':admin-slots',0));
 EXECUTE format('SELECT count(*) FROM %I.users WHERE role=''ADMIN'' AND deleted_at IS NULL',school.schema_name) INTO n;
 IF n>=3 THEN RAISE EXCEPTION 'school administrator limit reached' USING ERRCODE='P0103'; END IF;
 EXECUTE format('INSERT INTO %I.users(id,full_name,account_name,password_hash,role,status,keyword) VALUES($1,$2,$3,$4,''ADMIN'',''ACTIVE'',$5)',school.schema_name) USING p_user,p_name,p_account,p_hash,lower(p_name||' '||p_account);
 EXECUTE format('INSERT INTO %I.identity_audits(id,target_id,action) VALUES($1,$2,''ACCOUNT_CREATED_BY_SAAS'')',school.schema_name) USING operation,p_user;
 EXECUTE format('INSERT INTO %I.outbox_events(id,event_type,aggregate_id,payload) VALUES($1,''identity.user-created.v1'',$2,jsonb_build_object(''userId'',$2))',school.schema_name) USING gen_random_uuid(),p_user;
 INSERT INTO platform.operator_audits(id,operator_id,tenant_id,action,operation_id) VALUES(gen_random_uuid(),op,p_tenant,'TENANT_ADMIN_CREATED',operation);
END $$;
REVOKE ALL ON FUNCTION platform.console_create_admin(uuid,uuid,text,text,text,uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION platform.console_create_admin(uuid,uuid,text,text,text,uuid) TO estude_control;
