--liquibase formatted sql

--changeset vidhya:015a-users-mfa
-- Two-factor sign-in (TOTP). Secrets are AES-256-GCM encrypted by the app.
ALTER TABLE users ADD COLUMN IF NOT EXISTS mfa_enabled        BOOLEAN      NOT NULL DEFAULT FALSE;
ALTER TABLE users ADD COLUMN IF NOT EXISTS mfa_secret         VARCHAR(255) NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN IF NOT EXISTS mfa_pending_secret VARCHAR(255) NOT NULL DEFAULT '';

--changeset vidhya:015b-users-lockout
-- Brute-force protection and instant token revocation.
ALTER TABLE users ADD COLUMN IF NOT EXISTS failed_login_count INT         NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN IF NOT EXISTS locked_until       TIMESTAMPTZ;
ALTER TABLE users ADD COLUMN IF NOT EXISTS token_version      INT         NOT NULL DEFAULT 0;

--changeset vidhya:015c-outbox-retries
-- Email dispatcher retry bookkeeping.
ALTER TABLE notification_outbox ADD COLUMN IF NOT EXISTS attempts        INT         NOT NULL DEFAULT 0;
ALTER TABLE notification_outbox ADD COLUMN IF NOT EXISTS last_error      TEXT        NOT NULL DEFAULT '';
ALTER TABLE notification_outbox ADD COLUMN IF NOT EXISTS next_attempt_at TIMESTAMPTZ;
CREATE INDEX IF NOT EXISTS ix_notification_outbox_due ON notification_outbox (status, next_attempt_at);

--changeset vidhya:015d-idempotency-scope
-- Idempotency keys are now stored namespaced by school + caller, so the raw
-- client key can no longer collide across tenants. Widen the column.
ALTER TABLE idempotency_keys ALTER COLUMN key TYPE VARCHAR(400);

--changeset vidhya:015e-tenant-lookup-indexes
-- Indexes backing the per-request tenant ownership checks.
CREATE INDEX IF NOT EXISTS ix_attendance_school_id   ON attendance (school_id);
CREATE INDEX IF NOT EXISTS ix_student_fees_school_id ON student_fees (school_id);
CREATE INDEX IF NOT EXISTS ix_consent_school_id      ON consent_records (school_id);
