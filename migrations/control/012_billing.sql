-- SaaS billing: sellable plan catalogue, payOS orders, payment log, invoices.
--
-- Money rules live here, in SECURITY DEFINER functions, so that the control API,
-- the school API and the provisioner share one implementation and no caller can
-- supply a price. Runtime logins get EXECUTE on the narrow functions only.

-- ---------------------------------------------------------------------------
-- Catalogue. SAMPLE PRICES BELOW ARE PLACEHOLDERS: the project owner must change
-- them (see docs/billing/README.md) before selling.
-- ---------------------------------------------------------------------------
ALTER TABLE platform.plans
 ADD COLUMN tier integer NOT NULL DEFAULT 0 CHECK(tier BETWEEN 0 AND 100),
 ADD COLUMN description text NOT NULL DEFAULT '' CHECK(length(description) <= 500),
 ADD COLUMN public_sale boolean NOT NULL DEFAULT false,
 ADD COLUMN sort_order integer NOT NULL DEFAULT 0;

CREATE TABLE platform.plan_prices (
 plan_id uuid NOT NULL REFERENCES platform.plans(id),
 cycle text NOT NULL CHECK(cycle IN ('MONTH','YEAR')),
 amount_vnd bigint NOT NULL CHECK(amount_vnd >= 2000 AND amount_vnd <= 1000000000),
 active boolean NOT NULL DEFAULT true,
 updated_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(plan_id,cycle)
);

CREATE TABLE platform.billing_settings (
 id boolean PRIMARY KEY DEFAULT true CHECK(id),
 order_ttl_minutes integer NOT NULL DEFAULT 30 CHECK(order_ttl_minutes BETWEEN 5 AND 1440),
 min_amount_vnd bigint NOT NULL DEFAULT 2000 CHECK(min_amount_vnd >= 2000)
);
INSERT INTO platform.billing_settings DEFAULT VALUES;

UPDATE platform.plans SET tier=0,description='Dùng thử 30 ngày khi tạo trường thủ công',public_sale=false,sort_order=0 WHERE code='starter';
INSERT INTO platform.plans(id,code,name,active,tier,description,public_sale,sort_order) VALUES
 ('20000000-0000-4000-8000-000000000002','basic','Cơ bản',true,1,'Cho lớp học nhỏ, trung tâm mới bắt đầu',true,1),
 ('20000000-0000-4000-8000-000000000003','standard','Tiêu chuẩn',true,2,'Cho trường và trung tâm vừa, dùng AI thường xuyên',true,2),
 ('20000000-0000-4000-8000-000000000004','premium','Cao cấp',true,3,'Cho trường lớn, hạn mức AI và lưu trữ cao',true,3);
INSERT INTO platform.plan_limits(plan_id,resource,max_amount) VALUES
 ('20000000-0000-4000-8000-000000000002','storage_bytes',5368709120),
 ('20000000-0000-4000-8000-000000000002','ai_tokens',1000000),
 ('20000000-0000-4000-8000-000000000002','email_messages',5000),
 ('20000000-0000-4000-8000-000000000003','storage_bytes',21474836480),
 ('20000000-0000-4000-8000-000000000003','ai_tokens',5000000),
 ('20000000-0000-4000-8000-000000000003','email_messages',20000),
 ('20000000-0000-4000-8000-000000000004','storage_bytes',107374182400),
 ('20000000-0000-4000-8000-000000000004','ai_tokens',20000000),
 ('20000000-0000-4000-8000-000000000004','email_messages',100000);
INSERT INTO platform.plan_features(plan_id,feature,enabled) VALUES
 ('20000000-0000-4000-8000-000000000002','ai',true),
 ('20000000-0000-4000-8000-000000000003','ai',true),
 ('20000000-0000-4000-8000-000000000004','ai',true);
-- SAMPLE PRICES (VND, tax included). REPLACE BEFORE GOING LIVE.
INSERT INTO platform.plan_prices(plan_id,cycle,amount_vnd) VALUES
 ('20000000-0000-4000-8000-000000000002','MONTH',299000),
 ('20000000-0000-4000-8000-000000000002','YEAR',2990000),
 ('20000000-0000-4000-8000-000000000003','MONTH',799000),
 ('20000000-0000-4000-8000-000000000003','YEAR',7990000),
 ('20000000-0000-4000-8000-000000000004','MONTH',1999000),
 ('20000000-0000-4000-8000-000000000004','YEAR',19990000);

-- ---------------------------------------------------------------------------
-- Quota buckets: period quotas (AI tokens, mail) reset every calendar month from
-- the subscription start, so a yearly subscription receives twelve allowances
-- instead of one. Storage remains a permanent bucket. Subscriptions of up to one
-- month (all existing ones) map to the same bucket as before.
-- ---------------------------------------------------------------------------
CREATE FUNCTION platform.quota_bucket(p_start date,p_at date) RETURNS date LANGUAGE sql IMMUTABLE AS $$
 SELECT (p_start + greatest(0,(extract(year FROM age(p_at,p_start))*12+extract(month FROM age(p_at,p_start)))::int) * interval '1 month')::date
$$;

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
 SELECT l.max_amount INTO maximum FROM platform.plan_limits l JOIN platform.plans p ON p.id=l.plan_id WHERE l.plan_id=sub.plan_id AND l.resource=p_resource AND p.active;
 IF maximum IS NULL THEN RAISE EXCEPTION 'resource not entitled' USING ERRCODE='42501'; END IF;
 bucket_start:=CASE WHEN p_resource='storage_bytes' THEN DATE '1970-01-01' ELSE platform.quota_bucket(sub.period_start,current_date) END;
 INSERT INTO platform.quota_usage(tenant_id,resource,period_start) VALUES(tid,p_resource,bucket_start) ON CONFLICT DO NOTHING;
 SELECT * INTO usage FROM platform.quota_usage WHERE tenant_id=tid AND resource=p_resource AND period_start=bucket_start FOR UPDATE;
 IF p_amount > maximum-usage.used-usage.reserved THEN RAISE EXCEPTION 'quota exceeded' USING ERRCODE='P0001'; END IF;
 UPDATE platform.quota_usage SET reserved=reserved+p_amount WHERE tenant_id=tid AND resource=p_resource AND period_start=bucket_start;
 INSERT INTO platform.quota_reservations(id,tenant_id,resource,period_start,amount,idempotency_key,state) VALUES(p_id,tid,p_resource,bucket_start,p_amount,p_key,'RESERVED');
 RETURN p_id;
END $$;

-- ---------------------------------------------------------------------------
-- Orders, payment log, invoices.
-- ---------------------------------------------------------------------------
CREATE SEQUENCE platform.billing_invoice_seq;

CREATE TABLE platform.billing_orders (
 id uuid PRIMARY KEY,
 order_code bigint NOT NULL UNIQUE CHECK(order_code > 0 AND order_code <= 9007199254740991),
 kind text NOT NULL CHECK(kind IN ('NEW','RENEW','UPGRADE')),
 tenant_id uuid REFERENCES platform.tenants(id),
 slug text CHECK(slug IS NULL OR slug ~ '^[a-z][a-z0-9-]{1,48}[a-z0-9]$'),
 school_name text CHECK(school_name IS NULL OR length(school_name) BETWEEN 2 AND 150),
 admin_account text CHECK(admin_account IS NULL OR admin_account ~ '^[a-z0-9._-]{3,50}$'),
 admin_password_hash text,
 contact_name text NOT NULL CHECK(length(contact_name) BETWEEN 2 AND 120),
 contact_email text NOT NULL CHECK(length(contact_email) BETWEEN 5 AND 254),
 contact_phone text NOT NULL DEFAULT '' CHECK(length(contact_phone) <= 20),
 plan_id uuid NOT NULL REFERENCES platform.plans(id),
 cycle text NOT NULL CHECK(cycle IN ('MONTH','YEAR')),
 list_amount bigint NOT NULL CHECK(list_amount > 0),
 credit_amount bigint NOT NULL DEFAULT 0 CHECK(credit_amount >= 0),
 amount bigint NOT NULL CHECK(amount >= 2000),
 value_amount bigint NOT NULL CHECK(value_amount >= amount),
 currency text NOT NULL DEFAULT 'VND' CHECK(currency='VND'),
 status text NOT NULL DEFAULT 'PENDING' CHECK(status IN ('PENDING','PAID','CANCELLED','EXPIRED')),
 fulfilment_status text NOT NULL DEFAULT 'NONE' CHECK(fulfilment_status IN ('NONE','PENDING','DONE','FAILED')),
 fulfilment_error text,
 fulfilment_attempts integer NOT NULL DEFAULT 0,
 idempotency_key text NOT NULL UNIQUE,
 access_token_hash text NOT NULL CHECK(access_token_hash ~ '^[0-9a-f]{64}$'),
 payos_payment_link_id text,
 checkout_url text,
 payos_reference text,
 paid_amount bigint,
 paid_at timestamptz,
 period_start timestamptz,
 period_end timestamptz,
 superseded_by uuid REFERENCES platform.billing_orders(id),
 expires_at timestamptz NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now(),
 CHECK((kind='NEW' AND tenant_id IS NULL AND slug IS NOT NULL AND admin_account IS NOT NULL AND school_name IS NOT NULL)
    OR (kind='NEW' AND tenant_id IS NOT NULL AND fulfilment_status='DONE')
    OR (kind<>'NEW' AND tenant_id IS NOT NULL)),
 CHECK(status='PAID' OR fulfilment_status='NONE'),
 CHECK(period_end IS NULL OR period_end > period_start)
);
CREATE INDEX billing_orders_tenant_idx ON platform.billing_orders(tenant_id,created_at DESC) WHERE tenant_id IS NOT NULL;
CREATE INDEX billing_orders_status_idx ON platform.billing_orders(status,expires_at);
-- One live reservation per slug and one open checkout per school.
CREATE UNIQUE INDEX billing_orders_open_slug ON platform.billing_orders(slug)
 WHERE kind='NEW' AND (status='PENDING' OR (status='PAID' AND fulfilment_status='PENDING'));
CREATE UNIQUE INDEX billing_orders_open_tenant ON platform.billing_orders(tenant_id)
 WHERE tenant_id IS NOT NULL AND status='PENDING';

CREATE TABLE platform.billing_payments (
 id uuid PRIMARY KEY,
 order_id uuid NOT NULL REFERENCES platform.billing_orders(id),
 order_code bigint NOT NULL,
 source text NOT NULL CHECK(source IN ('WEBHOOK','RECONCILE')),
 reference text NOT NULL CHECK(length(reference) BETWEEN 1 AND 128),
 amount bigint NOT NULL,
 outcome text NOT NULL CHECK(outcome IN ('APPLIED','DUPLICATE','AMOUNT_MISMATCH','LINK_MISMATCH')),
 created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(order_code,source,reference)
);

CREATE TABLE platform.billing_invoices (
 id uuid PRIMARY KEY,
 invoice_no text NOT NULL UNIQUE,
 order_id uuid NOT NULL UNIQUE REFERENCES platform.billing_orders(id),
 tenant_id uuid NOT NULL REFERENCES platform.tenants(id),
 plan_id uuid NOT NULL REFERENCES platform.plans(id),
 cycle text NOT NULL,
 kind text NOT NULL,
 amount bigint NOT NULL,
 credit_amount bigint NOT NULL,
 period_start timestamptz NOT NULL,
 period_end timestamptz NOT NULL,
 buyer_name text NOT NULL,
 buyer_email text NOT NULL,
 issued_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX billing_invoices_tenant_idx ON platform.billing_invoices(tenant_id,issued_at DESC);

-- ---------------------------------------------------------------------------
-- Functions
-- ---------------------------------------------------------------------------
CREATE FUNCTION platform.billing_add_cycle(p_at timestamptz,p_cycle text) RETURNS timestamptz LANGUAGE sql IMMUTABLE AS $$
 SELECT ((p_at AT TIME ZONE 'UTC') + CASE p_cycle WHEN 'MONTH' THEN interval '1 month' WHEN 'YEAR' THEN interval '1 year' END) AT TIME ZONE 'UTC'
$$;

-- Price of a purchase, computed from the catalogue only.
--   NEW      no tenant: list price.
--   RENEW    same plan: list price; time is added after the current expiry.
--   UPGRADE  different plan. While a paid subscription is active only a higher
--            tier is allowed and the unused value of the current period is
--            credited (see docs/billing/README.md); the new period starts now.
CREATE FUNCTION platform.billing_quote(p_tenant uuid,p_plan uuid,p_cycle text)
RETURNS TABLE(kind text,list_amount bigint,credit bigint,amount bigint)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
DECLARE pl platform.plans; cur platform.plans; sub platform.tenant_subscriptions; price bigint; cr bigint := 0; k text; live boolean; minimum bigint;
BEGIN
 IF p_cycle NOT IN ('MONTH','YEAR') THEN RAISE EXCEPTION 'invalid billing cycle' USING ERRCODE='22023'; END IF;
 SELECT * INTO pl FROM platform.plans WHERE id=p_plan AND active AND public_sale;
 IF NOT FOUND THEN RAISE EXCEPTION 'plan not for sale' USING ERRCODE='22023'; END IF;
 SELECT amount_vnd INTO price FROM platform.plan_prices WHERE plan_id=p_plan AND cycle=p_cycle AND active;
 IF price IS NULL THEN RAISE EXCEPTION 'price unavailable' USING ERRCODE='22023'; END IF;
 SELECT min_amount_vnd INTO minimum FROM platform.billing_settings;
 IF p_tenant IS NULL THEN
  RETURN QUERY SELECT 'NEW'::text,price,0::bigint,price; RETURN;
 END IF;
 SELECT * INTO sub FROM platform.tenant_subscriptions WHERE tenant_id=p_tenant;
 IF NOT FOUND THEN RAISE EXCEPTION 'subscription unavailable' USING ERRCODE='P0002'; END IF;
 SELECT * INTO cur FROM platform.plans WHERE id=sub.plan_id;
 live := sub.status='ACTIVE' AND sub.period_end>now();
 IF p_plan=sub.plan_id THEN
  k:='RENEW';
 ELSE
  k:='UPGRADE';
  IF live AND pl.tier <= cur.tier THEN RAISE EXCEPTION 'downgrade unavailable' USING ERRCODE='22023'; END IF;
  IF live THEN
   SELECT coalesce(sum(floor(o.value_amount::numeric * extract(epoch FROM (o.period_end-greatest(o.period_start,now()))) / extract(epoch FROM (o.period_end-o.period_start)))),0)::bigint INTO cr
   FROM platform.billing_orders o
   WHERE o.tenant_id=p_tenant AND o.status='PAID' AND o.fulfilment_status='DONE' AND o.superseded_by IS NULL AND o.plan_id=sub.plan_id AND o.period_end>now();
  END IF;
 END IF;
 cr := least(cr,price);
 RETURN QUERY SELECT k,price,cr,greatest(price-cr,minimum);
END $$;

CREATE FUNCTION platform.billing_create_order(
 p_id uuid,p_order_code bigint,p_tenant uuid,p_slug text,p_school text,p_admin_account text,p_admin_hash text,
 p_contact_name text,p_contact_email text,p_contact_phone text,p_plan uuid,p_cycle text,p_idem text,p_token_hash text)
RETURNS platform.billing_orders LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
DECLARE o platform.billing_orders; q record; ttl integer; t platform.tenants;
BEGIN
 IF p_id IS NULL OR length(p_idem) NOT BETWEEN 8 AND 128 OR p_token_hash !~ '^[0-9a-f]{64}$' THEN RAISE EXCEPTION 'invalid order request' USING ERRCODE='22023'; END IF;
 IF p_tenant IS NULL THEN
  IF p_slug IS NULL OR p_slug !~ '^[a-z][a-z0-9-]{1,48}[a-z0-9]$' OR p_admin_hash IS NULL OR p_admin_account IS NULL OR p_school IS NULL
   OR p_admin_hash !~ '^\$argon2id\$v=19\$m=65536,t=3,p=1\$[A-Za-z0-9+/]{22}\$[A-Za-z0-9+/]{43}$' THEN
   RAISE EXCEPTION 'invalid order request' USING ERRCODE='22023';
  END IF;
  -- Same lock the provisioner takes, so a slug cannot be taken twice.
  PERFORM pg_advisory_xact_lock(hashtextextended('estude:tenant:'||p_slug,0));
 ELSE
  PERFORM pg_advisory_xact_lock(hashtextextended('estude:billing-tenant:'||p_tenant::text,0));
 END IF;
 SELECT * INTO o FROM platform.billing_orders WHERE idempotency_key=p_idem;
 IF FOUND THEN
  IF o.plan_id<>p_plan OR o.cycle<>p_cycle OR o.tenant_id IS DISTINCT FROM p_tenant OR o.slug IS DISTINCT FROM p_slug THEN
   RAISE EXCEPTION 'idempotency key conflict' USING ERRCODE='23505';
  END IF;
  RETURN o;
 END IF;
 UPDATE platform.billing_orders SET status='EXPIRED',admin_password_hash=NULL,updated_at=now()
  WHERE status='PENDING' AND expires_at<=now() AND ((p_tenant IS NULL AND kind='NEW' AND slug=p_slug) OR (p_tenant IS NOT NULL AND tenant_id=p_tenant));
 IF p_tenant IS NULL THEN
  IF EXISTS(SELECT 1 FROM platform.tenants WHERE slug=p_slug)
   OR EXISTS(SELECT 1 FROM platform.provision_requests WHERE slug=p_slug AND status='PENDING')
   OR EXISTS(SELECT 1 FROM platform.billing_orders WHERE kind='NEW' AND slug=p_slug AND (status='PENDING' OR (status='PAID' AND fulfilment_status='PENDING'))) THEN
   RAISE EXCEPTION 'slug unavailable' USING ERRCODE='23505';
  END IF;
 ELSE
  SELECT * INTO t FROM platform.tenants WHERE id=p_tenant;
  IF NOT FOUND OR t.status<>'ACTIVE' THEN RAISE EXCEPTION 'tenant unavailable' USING ERRCODE='P0002'; END IF;
  IF EXISTS(SELECT 1 FROM platform.billing_orders WHERE tenant_id=p_tenant AND status='PENDING') THEN
   RAISE EXCEPTION 'pending order exists' USING ERRCODE='55006';
  END IF;
 END IF;
 SELECT * INTO q FROM platform.billing_quote(p_tenant,p_plan,p_cycle);
 SELECT order_ttl_minutes INTO ttl FROM platform.billing_settings;
 INSERT INTO platform.billing_orders(id,order_code,kind,tenant_id,slug,school_name,admin_account,admin_password_hash,contact_name,contact_email,contact_phone,
  plan_id,cycle,list_amount,credit_amount,amount,value_amount,idempotency_key,access_token_hash,expires_at)
 VALUES(p_id,p_order_code,q.kind,p_tenant,p_slug,p_school,p_admin_account,CASE WHEN p_tenant IS NULL THEN p_admin_hash END,p_contact_name,p_contact_email,coalesce(p_contact_phone,''),
  p_plan,p_cycle,q.list_amount,q.credit,q.amount,q.amount+q.credit,p_idem,p_token_hash,now()+make_interval(mins=>ttl))
 RETURNING * INTO o;
 RETURN o;
END $$;

CREATE FUNCTION platform.billing_attach_checkout(p_code bigint,p_link text,p_url text) RETURNS void
LANGUAGE sql SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
 UPDATE platform.billing_orders SET payos_payment_link_id=p_link,checkout_url=p_url,updated_at=now()
 WHERE order_code=p_code AND status='PENDING' AND payos_payment_link_id IS NULL
$$;

-- PENDING -> CANCELLED | EXPIRED only; a paid order never reverts.
CREATE FUNCTION platform.billing_close(p_code bigint,p_status text) RETURNS text
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
DECLARE result text;
BEGIN
 IF p_status NOT IN ('CANCELLED','EXPIRED') THEN RAISE EXCEPTION 'invalid status' USING ERRCODE='22023'; END IF;
 UPDATE platform.billing_orders SET status=p_status,admin_password_hash=NULL,updated_at=now() WHERE order_code=p_code AND status='PENDING' RETURNING status INTO result;
 IF result IS NULL THEN SELECT status INTO result FROM platform.billing_orders WHERE order_code=p_code; END IF;
 RETURN result;
END $$;

CREATE FUNCTION platform.billing_issue_invoice(p_order uuid) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
BEGIN
 INSERT INTO platform.billing_invoices(id,invoice_no,order_id,tenant_id,plan_id,cycle,kind,amount,credit_amount,period_start,period_end,buyer_name,buyer_email)
 SELECT gen_random_uuid(),'EST-'||to_char(now() AT TIME ZONE 'UTC','YYYY')||'-'||lpad(nextval('platform.billing_invoice_seq')::text,6,'0'),
  o.id,o.tenant_id,o.plan_id,o.cycle,o.kind,o.amount,o.credit_amount,o.period_start,o.period_end,o.contact_name,o.contact_email
 FROM platform.billing_orders o WHERE o.id=p_order AND o.tenant_id IS NOT NULL AND o.fulfilment_status='DONE'
 ON CONFLICT(order_id) DO NOTHING;
END $$;

CREATE FUNCTION platform.billing_fail(p_order uuid,p_error text) RETURNS void
LANGUAGE sql SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
 UPDATE platform.billing_orders SET fulfilment_status='FAILED',fulfilment_error=left(p_error,200),admin_password_hash=NULL,updated_at=now()
 WHERE id=p_order AND status='PAID' AND fulfilment_status IN ('NONE','PENDING')
$$;

-- Applies a paid RENEW/UPGRADE to the school's subscription.
--   RENEW: the paid cycle is appended after the current expiry (or starts now if
--          the subscription has lapsed), so early renewals lose no time.
--   UPGRADE: new plan from now for one full cycle; the unused value was credited
--          in the price, and the superseded orders no longer count as credit.
-- Operator-set SUSPENDED status is never lifted by a payment.
CREATE FUNCTION platform.billing_apply(p_order uuid) RETURNS void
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
   LEFT JOIN platform.plan_limits l ON l.plan_id=o.plan_id AND l.resource=u.resource
   WHERE u.tenant_id=o.tenant_id AND (u.resource='storage_bytes' OR u.period_start=bucket) AND u.used>coalesce(l.max_amount,0);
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

-- Confirms a payment that payOS reported (verified webhook or API lookup).
-- Idempotent: only the first matching payment changes anything. A late payment on
-- a cancelled/expired order is honoured because the money has been received.
CREATE FUNCTION platform.billing_settle(p_code bigint,p_amount bigint,p_ref text,p_link text,p_paid_at timestamptz,p_source text) RETURNS text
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
  s_start := now();
  UPDATE platform.billing_orders SET fulfilment_status=CASE WHEN admin_password_hash IS NULL THEN 'FAILED' ELSE 'PENDING' END,
   fulfilment_error=CASE WHEN admin_password_hash IS NULL THEN 'NO_CREDENTIAL' END,
   period_start=s_start,period_end=platform.billing_add_cycle(s_start,o.cycle) WHERE id=o.id;
 ELSE
  PERFORM platform.billing_apply(o.id);
 END IF;
 RETURN 'APPLIED';
END $$;

-- Provisioner only: attach the freshly created school to its paid order.
CREATE FUNCTION platform.billing_finish_new(p_order uuid,p_tenant uuid) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
DECLARE o platform.billing_orders;
BEGIN
 SELECT * INTO o FROM platform.billing_orders WHERE id=p_order AND kind='NEW' AND status='PAID' AND fulfilment_status='PENDING' FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION 'order unavailable' USING ERRCODE='P0002'; END IF;
 UPDATE platform.tenant_subscriptions SET plan_id=o.plan_id,status='ACTIVE',period_start=current_date,period_end=o.period_end,revision=revision+1 WHERE tenant_id=p_tenant;
 IF NOT FOUND THEN RAISE EXCEPTION 'subscription unavailable' USING ERRCODE='P0002'; END IF;
 UPDATE platform.billing_orders SET tenant_id=p_tenant,fulfilment_status='DONE',admin_password_hash=NULL,fulfilment_error=NULL,updated_at=now() WHERE id=o.id;
 PERFORM platform.billing_issue_invoice(o.id);
 INSERT INTO platform.tenant_audits(id,tenant_id,action,operator) VALUES(gen_random_uuid(),p_tenant,'BILLING:NEW:'||o.order_code,'billing');
END $$;

-- Background maintenance: expire unpaid orders (erasing the stored password hash)
-- and mark lapsed subscriptions EXPIRED. Quota/entitlement already refuse an
-- expired period; this keeps the visible status truthful.
CREATE FUNCTION platform.billing_sweep() RETURNS TABLE(expired_orders integer,expired_subscriptions integer)
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
DECLARE a integer; b integer;
BEGIN
 UPDATE platform.billing_orders SET status='EXPIRED',admin_password_hash=NULL,updated_at=now() WHERE status='PENDING' AND expires_at<=now()-interval '5 minutes';
 GET DIAGNOSTICS a=ROW_COUNT;
 UPDATE platform.tenant_subscriptions SET status='EXPIRED',revision=revision+1 WHERE status='ACTIVE' AND period_end<=now();
 GET DIAGNOSTICS b=ROW_COUNT;
 RETURN QUERY SELECT a,b;
END $$;

REVOKE ALL ON FUNCTION platform.quota_bucket(date,date),platform.billing_add_cycle(timestamptz,text),
 platform.billing_quote(uuid,uuid,text),
 platform.billing_create_order(uuid,bigint,uuid,text,text,text,text,text,text,text,uuid,text,text,text),
 platform.billing_attach_checkout(bigint,text,text),platform.billing_close(bigint,text),
 platform.billing_issue_invoice(uuid),platform.billing_fail(uuid,text),platform.billing_apply(uuid),
 platform.billing_settle(bigint,bigint,text,text,timestamptz,text),platform.billing_finish_new(uuid,uuid),platform.billing_sweep() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION platform.billing_quote(uuid,uuid,text),
 platform.billing_create_order(uuid,bigint,uuid,text,text,text,text,text,text,text,uuid,text,text,text),
 platform.billing_attach_checkout(bigint,text,text),platform.billing_close(bigint,text),
 platform.billing_settle(bigint,bigint,text,text,timestamptz,text),platform.billing_sweep() TO estude_control,estude_api;
GRANT EXECUTE ON FUNCTION platform.quota_bucket(date,date) TO estude_control,estude_api;

-- Read access. Credential hashes, idempotency keys and tokens stay out of reach of
-- the school API; the control API cannot read the stored password hash.
GRANT SELECT ON platform.plans,platform.plan_limits,platform.plan_features,platform.plan_prices,platform.billing_settings,
 platform.tenant_subscriptions,platform.billing_invoices TO estude_api;
GRANT SELECT(id,order_code,kind,tenant_id,plan_id,cycle,list_amount,credit_amount,amount,status,fulfilment_status,checkout_url,paid_at,period_start,period_end,expires_at,created_at)
 ON platform.billing_orders TO estude_api;
GRANT SELECT,UPDATE ON platform.plan_prices TO estude_control;
GRANT SELECT ON platform.billing_settings,platform.billing_payments,platform.billing_invoices TO estude_control;
GRANT SELECT(id,order_code,kind,tenant_id,slug,school_name,admin_account,contact_name,contact_email,contact_phone,plan_id,cycle,list_amount,credit_amount,amount,value_amount,currency,
 status,fulfilment_status,fulfilment_error,fulfilment_attempts,access_token_hash,payos_payment_link_id,checkout_url,payos_reference,paid_amount,paid_at,period_start,period_end,superseded_by,expires_at,created_at,updated_at)
 ON platform.billing_orders TO estude_control;
