-- Recovery is independent of the school's optional initial-password policy.
ALTER TABLE users ADD COLUMN password_reset_required boolean NOT NULL DEFAULT false;
INSERT INTO group_permissions(group_id,permission)
 SELECT id,'accounts.reset_password' FROM permission_groups WHERE default_for='ADMIN'
 ON CONFLICT DO NOTHING;
UPDATE permission_policy_state SET revision=revision+1 WHERE id='current';
