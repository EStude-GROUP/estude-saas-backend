-- New purchases collect school credentials only after a verified payment.
-- Keep legacy orders valid while allowing an unassigned NEW checkout.
DO $$
DECLARE constraint_name text;
BEGIN
 FOR constraint_name IN SELECT conname FROM pg_constraint
  WHERE conrelid='platform.billing_orders'::regclass AND contype='c'
   AND pg_get_constraintdef(oid) LIKE '%admin_account IS NOT NULL%'
 LOOP
  EXECUTE format('ALTER TABLE platform.billing_orders DROP CONSTRAINT %I',constraint_name);
 END LOOP;
END $$;
ALTER TABLE platform.billing_orders ADD CONSTRAINT billing_orders_school_setup_check CHECK (
 (kind='NEW' AND tenant_id IS NULL AND (
   (slug IS NULL AND school_name IS NULL AND admin_account IS NULL AND admin_password_hash IS NULL AND fulfilment_status='NONE')
   OR (slug IS NOT NULL AND school_name IS NOT NULL AND admin_account IS NOT NULL)))
 OR (kind='NEW' AND tenant_id IS NOT NULL AND fulfilment_status='DONE')
 OR (kind<>'NEW' AND tenant_id IS NOT NULL)
);

CREATE FUNCTION platform.billing_create_checkout(
 p_id uuid,p_code bigint,p_name text,p_email text,p_phone text,p_plan uuid,p_cycle text,p_idem text,p_token text)
RETURNS platform.billing_orders LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
DECLARE o platform.billing_orders; q record; ttl integer;
BEGIN
 IF p_id IS NULL OR p_idem IS NULL OR length(p_idem) NOT BETWEEN 8 AND 128 OR p_token IS NULL OR p_token !~ '^[0-9a-f]{64}$' THEN
  RAISE EXCEPTION 'invalid checkout' USING ERRCODE='22023';
 END IF;
 PERFORM pg_advisory_xact_lock(hashtextextended('estude:checkout:'||p_idem,0));
 SELECT * INTO o FROM platform.billing_orders WHERE idempotency_key=p_idem;
 IF FOUND THEN
  IF o.kind<>'NEW' OR o.plan_id<>p_plan OR o.cycle<>p_cycle OR o.contact_name IS DISTINCT FROM p_name
   OR o.contact_email IS DISTINCT FROM p_email OR o.contact_phone IS DISTINCT FROM coalesce(p_phone,'') THEN
   RAISE EXCEPTION 'idempotency key conflict' USING ERRCODE='23505';
  END IF;
  RETURN o;
 END IF;
 SELECT * INTO q FROM platform.billing_quote(NULL,p_plan,p_cycle);
 SELECT order_ttl_minutes INTO ttl FROM platform.billing_settings;
 INSERT INTO platform.billing_orders(id,order_code,kind,contact_name,contact_email,contact_phone,
  plan_id,cycle,list_amount,credit_amount,amount,value_amount,idempotency_key,access_token_hash,expires_at)
 VALUES(p_id,p_code,'NEW',p_name,p_email,coalesce(p_phone,''),p_plan,p_cycle,q.list_amount,q.credit,q.amount,q.amount+q.credit,
  p_idem,p_token,now()+make_interval(mins=>ttl)) RETURNING * INTO o;
 RETURN o;
END $$;

CREATE OR REPLACE FUNCTION platform.billing_settle(p_code bigint,p_amount bigint,p_ref text,p_link text,p_paid_at timestamptz,p_source text) RETURNS text
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
DECLARE o platform.billing_orders; outcome text; s_start timestamptz;
BEGIN
 IF p_source NOT IN ('WEBHOOK','RECONCILE') OR p_ref IS NULL OR length(p_ref) NOT BETWEEN 1 AND 128 THEN RAISE EXCEPTION 'invalid payment' USING ERRCODE='22023'; END IF;
 SELECT * INTO o FROM platform.billing_orders WHERE order_code=p_code FOR UPDATE;
 IF NOT FOUND THEN RETURN 'UNKNOWN_ORDER'; END IF;
 IF o.status='PAID' THEN outcome:='DUPLICATE';
 ELSIF p_amount IS DISTINCT FROM o.amount THEN outcome:='AMOUNT_MISMATCH';
 ELSIF o.payos_payment_link_id IS NOT NULL AND p_link IS NOT NULL AND p_link<>o.payos_payment_link_id THEN outcome:='LINK_MISMATCH';
 ELSE outcome:='APPLIED'; END IF;
 INSERT INTO platform.billing_payments(id,order_id,order_code,source,reference,amount,outcome)
 VALUES(gen_random_uuid(),o.id,o.order_code,p_source,p_ref,coalesce(p_amount,0),outcome) ON CONFLICT(order_code,source,reference) DO NOTHING;
 IF outcome<>'APPLIED' THEN RETURN outcome; END IF;
 UPDATE platform.billing_orders SET status='PAID',paid_amount=p_amount,paid_at=least(coalesce(p_paid_at,now()),now()),payos_reference=p_ref,updated_at=now() WHERE id=o.id;
 IF o.kind='NEW' THEN
  IF o.slug IS NULL THEN
   -- Paid and awaiting buyer setup; the provisioner must not claim this order.
   RETURN 'APPLIED';
  END IF;
  s_start := now();
  UPDATE platform.billing_orders SET fulfilment_status=CASE WHEN admin_password_hash IS NULL THEN 'FAILED' ELSE 'PENDING' END,
   fulfilment_error=CASE WHEN admin_password_hash IS NULL THEN 'NO_CREDENTIAL' END,
   period_start=s_start,period_end=platform.billing_add_cycle(s_start,o.cycle) WHERE id=o.id;
 ELSE
  PERFORM platform.billing_apply(o.id);
 END IF;
 RETURN 'APPLIED';
END $$;

-- Validate both the paid state and the buyer token inside the same locked write.
CREATE FUNCTION platform.billing_complete_setup(p_code bigint,p_token text,p_slug text,p_school text,p_account text,p_hash text)
RETURNS void LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
DECLARE o platform.billing_orders;
BEGIN
 SELECT * INTO o FROM platform.billing_orders WHERE order_code=p_code FOR UPDATE;
 IF NOT FOUND OR p_token IS NULL OR o.access_token_hash<>p_token THEN
  RAISE EXCEPTION 'order unavailable' USING ERRCODE='P0002';
 END IF;
 IF o.kind<>'NEW' OR o.status<>'PAID' THEN RAISE EXCEPTION 'payment required' USING ERRCODE='55000'; END IF;
 IF o.slug IS NOT NULL THEN
  IF o.slug=p_slug AND o.school_name=p_school AND o.admin_account=p_account THEN RETURN; END IF;
  RAISE EXCEPTION 'setup already submitted' USING ERRCODE='40001';
 END IF;
 IF o.fulfilment_status<>'NONE' OR p_slug IS NULL OR p_slug !~ '^[a-z][a-z0-9-]{1,48}[a-z0-9]$'
  OR p_school IS NULL OR length(p_school) NOT BETWEEN 2 AND 150
  OR p_account IS NULL OR p_account !~ '^[a-z0-9._-]{3,50}$'
  OR p_hash IS NULL OR p_hash !~ '^\$argon2id\$v=19\$m=65536,t=3,p=1\$[A-Za-z0-9+/]{22}\$[A-Za-z0-9+/]{43}$' THEN
  RAISE EXCEPTION 'invalid school setup' USING ERRCODE='22023';
 END IF;
 PERFORM pg_advisory_xact_lock(hashtextextended('estude:tenant:'||p_slug,0));
 IF EXISTS(SELECT 1 FROM platform.tenants WHERE slug=p_slug)
  OR EXISTS(SELECT 1 FROM platform.provision_requests WHERE slug=p_slug AND status='PENDING')
  OR EXISTS(SELECT 1 FROM platform.billing_orders WHERE id<>o.id AND kind='NEW' AND slug=p_slug
    AND (status='PENDING' OR (status='PAID' AND fulfilment_status='PENDING'))) THEN
  RAISE EXCEPTION 'slug unavailable' USING ERRCODE='23505';
 END IF;
 UPDATE platform.billing_orders SET slug=p_slug,school_name=p_school,admin_account=p_account,admin_password_hash=p_hash,
  fulfilment_status='PENDING',fulfilment_error=NULL,updated_at=now() WHERE id=o.id;
END $$;

CREATE OR REPLACE FUNCTION platform.billing_finish_new(p_order uuid,p_tenant uuid) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
DECLARE o platform.billing_orders; s_start timestamptz; s_end timestamptz;
BEGIN
 SELECT * INTO o FROM platform.billing_orders WHERE id=p_order AND kind='NEW' AND status='PAID' AND fulfilment_status='PENDING' FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION 'order unavailable' USING ERRCODE='P0002'; END IF;
 -- A payment-first purchase starts its subscription when its school is ready.
 s_start:=coalesce(o.period_start,now());
 s_end:=coalesce(o.period_end,platform.billing_add_cycle(s_start,o.cycle));
 UPDATE platform.tenant_subscriptions SET plan_id=o.plan_id,status='ACTIVE',period_start=(s_start AT TIME ZONE 'UTC')::date,period_end=s_end,revision=revision+1 WHERE tenant_id=p_tenant;
 IF NOT FOUND THEN RAISE EXCEPTION 'subscription unavailable' USING ERRCODE='P0002'; END IF;
 UPDATE platform.billing_orders SET tenant_id=p_tenant,fulfilment_status='DONE',admin_password_hash=NULL,fulfilment_error=NULL,
  period_start=s_start,period_end=s_end,updated_at=now() WHERE id=o.id;
 PERFORM platform.billing_issue_invoice(o.id);
 INSERT INTO platform.tenant_audits(id,tenant_id,action,operator) VALUES(gen_random_uuid(),p_tenant,'BILLING:NEW:'||o.order_code,'billing');
END $$;

REVOKE ALL ON FUNCTION platform.billing_create_checkout(uuid,bigint,text,text,text,uuid,text,text,text),
 platform.billing_complete_setup(bigint,text,text,text,text,text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION platform.billing_create_checkout(uuid,bigint,text,text,text,uuid,text,text,text),
 platform.billing_complete_setup(bigint,text,text,text,text,text) TO estude_control;
