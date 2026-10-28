-- Locked accounts still occupy a slot. Deleted accounts release it.
-- Refuse upgrades of schools already above the limit; never silently remove users.
DO $$ BEGIN
 IF (SELECT count(*) FROM users WHERE role='ADMIN' AND deleted_at IS NULL)>3 THEN
  RAISE EXCEPTION 'school has more than three administrators; reconcile accounts before upgrade';
 END IF;
END $$;
ALTER TABLE users ADD COLUMN admin_slot smallint;
WITH ranked AS (SELECT id,row_number() OVER(ORDER BY created_at,id) AS slot FROM users WHERE role='ADMIN' AND deleted_at IS NULL)
UPDATE users u SET admin_slot=r.slot FROM ranked r WHERE u.id=r.id;
ALTER TABLE users ADD CONSTRAINT users_admin_slot_check CHECK (
 (role='ADMIN' AND deleted_at IS NULL AND admin_slot IS NOT NULL AND admin_slot BETWEEN 1 AND 3)
 OR ((role<>'ADMIN' OR deleted_at IS NOT NULL) AND admin_slot IS NULL));
CREATE UNIQUE INDEX users_admin_slot_unique ON users(admin_slot) WHERE admin_slot IS NOT NULL;
CREATE FUNCTION enforce_admin_slots() RETURNS trigger
LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 IF NEW.role<>'ADMIN' OR NEW.deleted_at IS NOT NULL THEN
  NEW.admin_slot := NULL;
  RETURN NEW;
 END IF;
 PERFORM pg_advisory_xact_lock(hashtextextended(TG_TABLE_SCHEMA||':admin-slots',0));
 -- Assign slots inside the database for every insert, promotion and restore.
 -- The unique index also protects against a concurrent stale snapshot.
 EXECUTE format('SELECT slot FROM generate_series(1,3) slot WHERE NOT EXISTS (SELECT 1 FROM %I.users WHERE admin_slot=slot AND id<>$1) ORDER BY slot LIMIT 1',TG_TABLE_SCHEMA)
 INTO NEW.admin_slot USING NEW.id;
 IF NEW.admin_slot IS NULL THEN
  RAISE EXCEPTION 'school administrator limit reached' USING ERRCODE='P0103';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER users_admin_slots BEFORE INSERT OR UPDATE OF role,deleted_at,admin_slot ON users
FOR EACH ROW EXECUTE FUNCTION enforce_admin_slots();
