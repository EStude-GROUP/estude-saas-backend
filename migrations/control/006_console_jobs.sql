-- Control stays outside all tenant schemas. Narrow functions expose operational
-- metadata and replay only dead, unacknowledged work, using a live SaaS session.
CREATE FUNCTION platform.console_jobs(p_tenant uuid,p_session uuid,p_limit integer,p_offset integer)
RETURNS jsonb LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
DECLARE t platform.tenants; result jsonb;
BEGIN
 IF NOT EXISTS(SELECT 1 FROM platform.operator_sessions s JOIN platform.operators o ON o.id=s.operator_id WHERE s.id=p_session AND s.revoked_at IS NULL AND s.expires_at>now() AND o.active) THEN RAISE EXCEPTION 'operator session required' USING ERRCODE='42501'; END IF;
 IF p_limit NOT BETWEEN 1 AND 100 OR p_offset NOT BETWEEN 0 AND 100000 THEN RAISE EXCEPTION 'invalid pagination' USING ERRCODE='22023'; END IF;
 SELECT * INTO t FROM platform.tenants WHERE id=p_tenant;
 IF NOT FOUND OR t.schema_name<>'tenant_'||replace(t.id::text,'-','') THEN RAISE EXCEPTION 'tenant unavailable' USING ERRCODE='P0002'; END IF;
 PERFORM pg_advisory_xact_lock_shared(hashtextextended('estude:tenant-id:'||t.id::text,0));
 EXECUTE format($q$SELECT jsonb_build_object('total',(SELECT count(*) FROM %1$I.outbox_events),'items',coalesce(jsonb_agg(v),'[]'::jsonb)) FROM (
 SELECT o.id,o.event_type AS "eventType",o.consumer,o.occurred_at AS "occurredAt",o.published_at AS "publishedAt",o.dead_letter_at AS "deadLetterAt",o.last_error_code AS "errorCode",
 CASE WHEN EXISTS(SELECT 1 FROM %1$I.consumed_events i WHERE i.event_id=o.id AND i.consumer=o.consumer) THEN 'ACKNOWLEDGED' WHEN o.dead_letter_at IS NOT NULL THEN 'DEAD' WHEN o.published_at IS NULL THEN 'WAITING' ELSE 'DISPATCHED' END AS state,
 (SELECT coalesce(jsonb_agg(a),'[]'::jsonb) FROM (SELECT action,operator,reason,created_at AS "createdAt" FROM %1$I.job_operation_audits WHERE event_id=o.id ORDER BY created_at DESC,id LIMIT 20)a) AS audits
 FROM %1$I.outbox_events o ORDER BY o.occurred_at DESC,o.id LIMIT $1 OFFSET $2)v$q$,t.schema_name) INTO result USING p_limit,p_offset;
 RETURN result;
END $$;
REVOKE ALL ON FUNCTION platform.console_jobs(uuid,uuid,integer,integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION platform.console_jobs(uuid,uuid,integer,integer) TO estude_control;

-- Called inside one API transaction, before Redis inspection. Row/lifecycle
-- locks remain held through reset + both append-only audit inserts.
CREATE FUNCTION platform.console_lock_dead_job(p_tenant uuid,p_event uuid,p_session uuid,p_expected timestamptz)
RETURNS jsonb LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
DECLARE t platform.tenants; result jsonb; ack boolean;
BEGIN
 IF NOT EXISTS(SELECT 1 FROM platform.operator_sessions s JOIN platform.operators o ON o.id=s.operator_id WHERE s.id=p_session AND s.revoked_at IS NULL AND s.expires_at>now() AND o.active) THEN RAISE EXCEPTION 'operator session required' USING ERRCODE='42501'; END IF;
 SELECT * INTO t FROM platform.tenants WHERE id=p_tenant;
 IF NOT FOUND OR t.schema_name<>'tenant_'||replace(t.id::text,'-','') THEN RAISE EXCEPTION 'tenant unavailable' USING ERRCODE='P0002'; END IF;
 PERFORM pg_advisory_xact_lock_shared(hashtextextended('estude:tenant-id:'||t.id::text,0));
 IF NOT EXISTS(SELECT 1 FROM platform.tenants WHERE id=t.id AND status='ACTIVE') THEN RAISE EXCEPTION 'tenant suspended' USING ERRCODE='42501'; END IF;
 EXECUTE format('SELECT jsonb_build_object(''id'',id,''eventType'',event_type,''consumer'',consumer) FROM %I.outbox_events WHERE id=$1 AND dead_letter_at=$2 FOR UPDATE',t.schema_name) INTO result USING p_event,p_expected;
 IF result IS NULL THEN RAISE EXCEPTION 'job changed or not dead' USING ERRCODE='40001'; END IF;
 EXECUTE format('SELECT EXISTS(SELECT 1 FROM %I.consumed_events WHERE event_id=$1 AND consumer=$2)',t.schema_name) INTO ack USING p_event,result->>'consumer';
 IF ack THEN RAISE EXCEPTION 'job acknowledged' USING ERRCODE='40001'; END IF;
 RETURN result;
END $$;
REVOKE ALL ON FUNCTION platform.console_lock_dead_job(uuid,uuid,uuid,timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION platform.console_lock_dead_job(uuid,uuid,uuid,timestamptz) TO estude_control;

CREATE FUNCTION platform.console_replay_dead_job(p_tenant uuid,p_event uuid,p_session uuid,p_expected timestamptz,p_reason text)
RETURNS void LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
DECLARE t platform.tenants; op uuid;
BEGIN
 IF length(trim(p_reason)) NOT BETWEEN 10 AND 500 THEN RAISE EXCEPTION 'reason required' USING ERRCODE='22023'; END IF;
 PERFORM platform.console_lock_dead_job(p_tenant,p_event,p_session,p_expected);
 SELECT operator_id INTO op FROM platform.operator_sessions WHERE id=p_session;
 SELECT * INTO t FROM platform.tenants WHERE id=p_tenant;
 EXECUTE format('UPDATE %I.outbox_events SET published_at=NULL,dead_letter_at=NULL,available_at=now(),last_error_code=NULL WHERE id=$1',t.schema_name) USING p_event;
 EXECUTE format('INSERT INTO %I.job_operation_audits(id,event_id,action,operator,reason) VALUES(gen_random_uuid(),$1,''REPLAY'',$2,$3)',t.schema_name) USING p_event,op::text,trim(p_reason);
 INSERT INTO platform.operator_audits(id,operator_id,tenant_id,action,operation_id) VALUES(gen_random_uuid(),op,t.id,'JOB_REPLAY:'||p_event::text,gen_random_uuid());
END $$;
REVOKE ALL ON FUNCTION platform.console_replay_dead_job(uuid,uuid,uuid,timestamptz,text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION platform.console_replay_dead_job(uuid,uuid,uuid,timestamptz,text) TO estude_control;
