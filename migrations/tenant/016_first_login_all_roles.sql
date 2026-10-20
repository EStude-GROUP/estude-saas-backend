-- Require setup for accounts that have never signed in or still use the
-- configured initial hash. Preserve passwords already changed by existing users.
UPDATE users AS u
SET must_change_password = true
WHERE u.role IN ('TEACHER', 'PARENT')
  AND u.deleted_at IS NULL
  AND u.first_login_completed_at IS NULL
  AND (
    u.last_login_at IS NULL
    OR u.password_hash = (
      SELECT CASE u.role
        WHEN 'TEACHER' THEN s.teacher_default_password_hash
        WHEN 'PARENT' THEN s.parent_default_password_hash
      END
      FROM system_account_settings AS s
      WHERE s.id = 'default'
    )
  );
