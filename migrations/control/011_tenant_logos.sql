-- Small public branding images are stored with control metadata, independently
-- of private teaching materials and their bucket policies.
ALTER TABLE platform.tenant_settings
 ADD COLUMN logo_data bytea CHECK(logo_data IS NULL OR octet_length(logo_data) BETWEEN 1 AND 524288);
CREATE OR REPLACE FUNCTION platform.tenant_branding() RETURNS jsonb LANGUAGE sql STABLE SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
 SELECT jsonb_build_object('displayName',display_name,'primaryColor',primary_color,'timezone',timezone,'revision',revision,
 'logoUrl',CASE WHEN logo_data IS NULL THEN '' ELSE '/api/v1/tenant/logo?v='||revision::text END)
 FROM platform.tenant_settings WHERE tenant_id=platform.current_tenant()
$$;
CREATE FUNCTION platform.tenant_logo() RETURNS bytea LANGUAGE sql STABLE SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
 SELECT logo_data FROM platform.tenant_settings WHERE tenant_id=platform.current_tenant()
$$;
REVOKE ALL ON FUNCTION platform.tenant_logo() FROM PUBLIC;
-- Existing tenant roles need the same narrow read port as newly provisioned roles.
DO $$ DECLARE t record; BEGIN
 FOR t IN SELECT id FROM platform.tenants LOOP
  IF EXISTS(SELECT 1 FROM pg_roles WHERE rolname='tenant_'||replace(t.id::text,'-','')) THEN
   EXECUTE format('GRANT EXECUTE ON FUNCTION platform.tenant_logo() TO %I','tenant_'||replace(t.id::text,'-',''));
  END IF;
 END LOOP;
END $$;
