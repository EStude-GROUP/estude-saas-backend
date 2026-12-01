-- Optional school cover image shown behind public sign-in headers. Stored like
-- the logo: a normalized raster kept with control metadata, never a remote URL.
ALTER TABLE platform.tenant_settings
 ADD COLUMN cover_data bytea CHECK(cover_data IS NULL OR octet_length(cover_data) BETWEEN 1 AND 1048576);
CREATE OR REPLACE FUNCTION platform.tenant_branding() RETURNS jsonb LANGUAGE sql STABLE SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
 SELECT jsonb_build_object('displayName',display_name,'primaryColor',primary_color,'timezone',timezone,'revision',revision,
 'logoUrl',CASE WHEN logo_data IS NULL THEN '' ELSE '/api/v1/tenant/logo?v='||revision::text END,
 'coverUrl',CASE WHEN cover_data IS NULL THEN '' ELSE '/api/v1/tenant/cover?v='||revision::text END)
 FROM platform.tenant_settings WHERE tenant_id=platform.current_tenant()
$$;
CREATE FUNCTION platform.tenant_cover() RETURNS bytea LANGUAGE sql STABLE SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
 SELECT cover_data FROM platform.tenant_settings WHERE tenant_id=platform.current_tenant()
$$;
REVOKE ALL ON FUNCTION platform.tenant_cover() FROM PUBLIC;
-- Existing tenant roles need the same narrow read port as newly provisioned roles.
DO $$ DECLARE t record; BEGIN
 FOR t IN SELECT id FROM platform.tenants LOOP
  IF EXISTS(SELECT 1 FROM pg_roles WHERE rolname='tenant_'||replace(t.id::text,'-','')) THEN
   EXECUTE format('GRANT EXECUTE ON FUNCTION platform.tenant_cover() TO %I','tenant_'||replace(t.id::text,'-',''));
  END IF;
 END LOOP;
END $$;
