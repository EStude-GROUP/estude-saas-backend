-- Reclaim storage only after the owning module has durably retired an object
-- and the janitor has removed its bytes. Identity is inferred from SET ROLE.
CREATE FUNCTION platform.reclaim_storage_quota(p_id uuid) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
DECLARE tid uuid := platform.current_tenant(); r platform.quota_reservations;
BEGIN
 PERFORM 1 FROM platform.tenant_subscriptions WHERE tenant_id=tid FOR UPDATE;
 SELECT * INTO r FROM platform.quota_reservations WHERE id=p_id AND tenant_id=tid AND resource='storage_bytes' FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION 'storage reservation unavailable' USING ERRCODE='42501'; END IF;
 IF r.state='RELEASED' THEN RETURN; END IF;
 IF r.state='RESERVED' THEN
  UPDATE platform.quota_usage SET reserved=reserved-r.amount WHERE tenant_id=tid AND resource=r.resource AND period_start=r.period_start;
 ELSE
  UPDATE platform.quota_usage SET used=used-r.amount WHERE tenant_id=tid AND resource=r.resource AND period_start=r.period_start;
 END IF;
 UPDATE platform.quota_reservations SET state='RELEASED',settled_at=now() WHERE id=r.id;
END $$;
REVOKE ALL ON FUNCTION platform.reclaim_storage_quota(uuid) FROM PUBLIC;
