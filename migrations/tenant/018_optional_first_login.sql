-- First login does not require email, OTP, or a password change by default.
-- Schools may opt teachers/students into a password-only first-login step.
ALTER TABLE system_account_settings
 ADD COLUMN teacher_require_password_change boolean NOT NULL DEFAULT false,
 ADD COLUMN student_require_password_change boolean NOT NULL DEFAULT false;

-- Release existing accounts from the former mandatory onboarding without
-- changing passwords, verified emails, account status, links, or sessions.
UPDATE users SET must_change_password=false
 WHERE must_change_password=true AND role IN ('TEACHER','STUDENT','PARENT');
