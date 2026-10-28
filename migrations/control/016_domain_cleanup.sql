-- Removed mappings become durable cleanup work once all four replacements are
-- ready. Retain completed rows as a receipt; reusing a hostname resets its job.
ALTER TABLE platform.domain_provision_jobs DROP CONSTRAINT domain_provision_jobs_status_check;
ALTER TABLE platform.domain_provision_jobs ADD CONSTRAINT domain_provision_jobs_status_check
 CHECK(status IN ('PENDING','PROCESSING','WAITING','READY','ERROR','REMOVED','CLEANING','CLEANUP_ERROR','CLEANED'));
CREATE INDEX domain_cleanup_due ON platform.domain_provision_jobs(next_attempt_at)
 WHERE status IN ('REMOVED','CLEANUP_ERROR','CLEANING');

CREATE OR REPLACE FUNCTION platform.enqueue_domain_mapping() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
BEGIN
 -- Provisioning, cleanup and mapping changes share this lock. A hostname cannot
 -- become active while a worker is deleting its provider resources.
 IF TG_OP='DELETE' THEN
  PERFORM pg_advisory_xact_lock(hashtextextended('estude:domain:'||OLD.hostname,0));
  INSERT INTO platform.domain_provision_jobs(hostname,tenant_id,portal,status)
  VALUES(OLD.hostname,OLD.tenant_id,OLD.portal,'REMOVED')
  ON CONFLICT(hostname) DO UPDATE SET tenant_id=excluded.tenant_id,portal=excluded.portal,
   status='REMOVED',revision=domain_provision_jobs.revision+1,attempts=0,
   next_attempt_at=now(),lease_until=NULL,last_error=NULL,updated_at=now();
  RETURN OLD;
 END IF;
 PERFORM pg_advisory_xact_lock(hashtextextended('estude:domain:'||NEW.hostname,0));
 INSERT INTO platform.domain_provision_jobs(hostname,tenant_id,portal)
 VALUES(NEW.hostname,NEW.tenant_id,NEW.portal)
 ON CONFLICT(hostname) DO UPDATE SET tenant_id=excluded.tenant_id,portal=excluded.portal,
  status='PENDING',revision=domain_provision_jobs.revision+1,attempts=0,
  next_attempt_at=now(),lease_until=NULL,last_error=NULL,updated_at=now();
 RETURN NEW;
END $$;

-- Before 015, old mappings had no queue row. Recover already-replaced addresses
-- from the operator's committed history, excluding addresses active anywhere.
INSERT INTO platform.domain_provision_jobs(hostname,tenant_id,portal,status)
SELECT DISTINCT ON (d->>'hostname') d->>'hostname',h.tenant_id,d->>'portal','REMOVED'
FROM platform.tenant_profile_history h
CROSS JOIN LATERAL jsonb_array_elements(coalesce(h.before_profile->'domains','[]'::jsonb)) d
WHERE coalesce(d->>'hostname','')<>'' AND d->>'portal' IN ('admin','teacher','student','parent')
 AND NOT EXISTS(SELECT 1 FROM platform.tenant_domains active WHERE active.hostname=d->>'hostname')
ORDER BY d->>'hostname',h.created_at DESC,h.revision DESC
ON CONFLICT(hostname) DO NOTHING;

UPDATE platform.domain_provision_jobs SET attempts=0,next_attempt_at=now(),lease_until=NULL,last_error=NULL
WHERE status='REMOVED';

CREATE OR REPLACE FUNCTION platform.console_retry_domains(p_tenant uuid,p_session uuid) RETURNS void LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
DECLARE op uuid;
BEGIN
 SELECT o.id INTO op FROM platform.operator_sessions s JOIN platform.operators o ON o.id=s.operator_id
 WHERE s.id=p_session AND s.revoked_at IS NULL AND s.expires_at>now() AND o.active FOR SHARE OF s,o;
 IF op IS NULL THEN RAISE EXCEPTION 'operator session required' USING ERRCODE='42501'; END IF;
 IF NOT EXISTS(SELECT 1 FROM platform.tenants WHERE id=p_tenant) THEN RAISE EXCEPTION 'tenant unavailable' USING ERRCODE='P0002'; END IF;
 PERFORM pg_advisory_xact_lock(hashtextextended('estude:tenant-id:'||p_tenant::text,0));
 INSERT INTO platform.domain_provision_jobs(hostname,tenant_id,portal)
 SELECT hostname,tenant_id,portal FROM platform.tenant_domains WHERE tenant_id=p_tenant
 ON CONFLICT(hostname) DO UPDATE SET tenant_id=excluded.tenant_id,portal=excluded.portal,status='PENDING',revision=domain_provision_jobs.revision+1,attempts=0,next_attempt_at=now(),lease_until=NULL,last_error=NULL,updated_at=now();
 UPDATE platform.domain_provision_jobs j SET status='REMOVED',revision=revision+1,attempts=0,next_attempt_at=now(),lease_until=NULL,last_error=NULL,updated_at=now()
 WHERE j.tenant_id=p_tenant AND j.status IN ('REMOVED','CLEANUP_ERROR')
 AND NOT EXISTS(SELECT 1 FROM platform.tenant_domains d WHERE d.hostname=j.hostname);
 INSERT INTO platform.operator_audits(id,operator_id,tenant_id,action,operation_id) VALUES(gen_random_uuid(),op,p_tenant,'DOMAIN_SYNC_REQUESTED',gen_random_uuid());
END $$;
