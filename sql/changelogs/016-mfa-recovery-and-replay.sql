--liquibase formatted sql

--changeset vidhya:016a-users-mfa-last-step
-- Last accepted TOTP time step. A code for this step or an earlier one is
-- refused, so a 6-digit code cannot be used twice.
ALTER TABLE users ADD COLUMN IF NOT EXISTS mfa_last_step BIGINT NOT NULL DEFAULT 0;

--changeset vidhya:016b-mfa-recovery-codes
-- One-time backup codes for two-factor sign-in. Only SHA-256 hashes are kept.
CREATE TABLE IF NOT EXISTS mfa_recovery_codes (
    id         VARCHAR(64)  PRIMARY KEY,
    user_id    VARCHAR(64)  NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    code_hash  VARCHAR(128) NOT NULL,
    used_at    TIMESTAMPTZ,
    created_at TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS ux_mfa_recovery_codes_user_hash ON mfa_recovery_codes (user_id, code_hash);
CREATE INDEX IF NOT EXISTS ix_mfa_recovery_codes_user_id ON mfa_recovery_codes (user_id);
