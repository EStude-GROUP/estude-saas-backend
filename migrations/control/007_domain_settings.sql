-- Domain configuration is operator-owned. Existing hostname mappings are untouched.
CREATE TABLE platform.domain_settings (
 id text PRIMARY KEY CHECK(id='current'),
 base_domain text,
 revision bigint NOT NULL DEFAULT 0 CHECK(revision>=0),
 CHECK(base_domain IS NULL OR (length(base_domain)<=253 AND
   (base_domain='localhost' OR (base_domain ~ '^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$'
    AND base_domain !~ '^[0-9.]+$'))))
);
-- NULL uses BASE_DOMAIN only as the initial default until an operator saves it.
INSERT INTO platform.domain_settings(id) VALUES('current');
CREATE TABLE platform.domain_settings_history (
 revision bigint PRIMARY KEY, base_domain text NOT NULL,
 operator_id uuid NOT NULL REFERENCES platform.operators(id),
 changed_at timestamptz NOT NULL DEFAULT now()
);
GRANT SELECT ON platform.domain_settings TO estude_control;

ALTER TABLE platform.provision_requests ADD COLUMN base_domain text;
GRANT SELECT(base_domain) ON platform.provision_requests TO estude_control;

CREATE FUNCTION platform.console_set_domain_settings(p_base text,p_expected bigint,p_session uuid)
RETURNS void LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
DECLARE op uuid; rev bigint;
BEGIN
 SELECT o.id INTO op FROM platform.operator_sessions s JOIN platform.operators o ON o.id=s.operator_id
 WHERE s.id=p_session AND s.revoked_at IS NULL AND s.expires_at>now() AND o.active
 FOR SHARE OF s,o;
 IF op IS NULL THEN RAISE EXCEPTION 'operator session required' USING ERRCODE='42501'; END IF;
 IF p_base IS NULL OR p_base='' OR p_expected IS NULL OR p_expected<0 THEN
  RAISE EXCEPTION 'invalid domain settings' USING ERRCODE='22023';
 END IF;
 UPDATE platform.domain_settings SET base_domain=p_base,revision=revision+1
 WHERE id='current' AND revision=p_expected RETURNING revision INTO rev;
 IF NOT FOUND THEN RAISE EXCEPTION 'domain settings changed' USING ERRCODE='40001'; END IF;
 INSERT INTO platform.domain_settings_history(revision,base_domain,operator_id) VALUES(rev,p_base,op);
 INSERT INTO platform.operator_audits(id,operator_id,action,operation_id)
 VALUES(gen_random_uuid(),op,'DOMAIN_SETTINGS_UPDATED',gen_random_uuid());
END $$;
REVOKE ALL ON FUNCTION platform.console_set_domain_settings(text,bigint,uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION platform.console_set_domain_settings(text,bigint,uuid) TO estude_control;
