-- Public school contact details and a short sign-in notice shown on the
-- teacher/student/parent login pages. Plain text only; rendered as text.
ALTER TABLE platform.tenant_settings
 ADD COLUMN address text NOT NULL DEFAULT '' CHECK(length(address) <= 255),
 ADD COLUMN phone text NOT NULL DEFAULT '' CHECK(length(phone) <= 30),
 ADD COLUMN login_notice text NOT NULL DEFAULT '' CHECK(length(login_notice) <= 500);
CREATE OR REPLACE FUNCTION platform.tenant_branding() RETURNS jsonb LANGUAGE sql STABLE SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
 SELECT jsonb_build_object('displayName',display_name,'primaryColor',primary_color,'timezone',timezone,'revision',revision,
 'logoUrl',CASE WHEN logo_data IS NULL THEN '' ELSE '/api/v1/tenant/logo?v='||revision::text END,
 'coverUrl',CASE WHEN cover_data IS NULL THEN '' ELSE '/api/v1/tenant/cover?v='||revision::text END,
 'address',address,'phone',phone,'loginNotice',login_notice)
 FROM platform.tenant_settings WHERE tenant_id=platform.current_tenant()
$$;
