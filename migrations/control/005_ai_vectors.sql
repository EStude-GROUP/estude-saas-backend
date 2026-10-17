-- Owner migration only. Runtime logins cannot install extensions or create objects.
CREATE SCHEMA extensions;
REVOKE ALL ON SCHEMA extensions FROM PUBLIC;
CREATE EXTENSION vector WITH SCHEMA extensions;
GRANT USAGE ON SCHEMA extensions TO estude_api,estude_worker;

-- Settle only AI reservations, charging the measured generation usage plus a
-- conservative embedding budget. Unused reserved capacity is returned atomically.
ALTER TABLE platform.quota_reservations ADD COLUMN captured_amount bigint CHECK(captured_amount>=0 AND captured_amount<=amount);
CREATE FUNCTION platform.settle_ai_quota(p_id uuid,p_amount bigint) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
DECLARE tid uuid:=platform.current_tenant(); r platform.quota_reservations;
BEGIN
 PERFORM 1 FROM platform.tenant_subscriptions WHERE tenant_id=tid FOR UPDATE;
 SELECT * INTO r FROM platform.quota_reservations WHERE id=p_id AND tenant_id=tid FOR UPDATE;
 IF NOT FOUND OR r.resource<>'ai_tokens' OR p_amount<0 OR p_amount>r.amount THEN RAISE EXCEPTION 'invalid AI settlement' USING ERRCODE='22023'; END IF;
 IF r.state='CAPTURED' AND r.captured_amount=p_amount THEN RETURN; END IF;
 IF r.state<>'RESERVED' THEN RAISE EXCEPTION 'AI settlement conflict' USING ERRCODE='23505'; END IF;
 UPDATE platform.quota_usage SET reserved=reserved-r.amount,used=used+p_amount WHERE tenant_id=tid AND resource=r.resource AND period_start=r.period_start;
 UPDATE platform.quota_reservations SET state='CAPTURED',captured_amount=p_amount,settled_at=now() WHERE id=r.id;
END $$;
REVOKE ALL ON FUNCTION platform.settle_ai_quota(uuid,bigint) FROM PUBLIC;
