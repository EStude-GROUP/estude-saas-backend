-- Exact contact matching for public new-school order lookup. No credentials or
-- buyer contact fields are included in the lookup response.
CREATE FUNCTION platform.billing_lookup_contact(p_value text) RETURNS text
LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE SET search_path=pg_catalog AS $$
 SELECT CASE WHEN strpos(p_value,'@')>0 THEN 'email:'||lower(btrim(p_value))
 ELSE 'phone:'||CASE
  WHEN digits LIKE '0084%' AND length(digits) IN (13,14) THEN '0'||substr(digits,5)
  WHEN digits LIKE '84%' AND length(digits) IN (11,12) THEN '0'||substr(digits,3)
  ELSE digits END END
 FROM (SELECT regexp_replace(p_value,'[^0-9]','','g') AS digits) normalized
$$;

CREATE INDEX billing_lookup_email_idx ON platform.billing_orders
 (platform.billing_lookup_contact(contact_email),created_at DESC,id DESC) WHERE kind='NEW';
CREATE INDEX billing_lookup_phone_idx ON platform.billing_orders
 (platform.billing_lookup_contact(contact_phone),created_at DESC,id DESC) WHERE kind='NEW' AND contact_phone<>'';
