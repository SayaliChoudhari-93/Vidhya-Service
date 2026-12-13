--liquibase formatted sql

--changeset vidhya:012a-refresh-tokens
CREATE TABLE IF NOT EXISTS refresh_tokens (
    id           VARCHAR(64)  PRIMARY KEY,
    user_id      VARCHAR(64)  NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    token_hash   VARCHAR(128) NOT NULL,
    device_label VARCHAR(100) DEFAULT '',
    expires_at   TIMESTAMPTZ  NOT NULL,
    created_at   TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS ux_refresh_tokens_hash ON refresh_tokens (token_hash);
CREATE INDEX IF NOT EXISTS ix_refresh_tokens_user_id ON refresh_tokens (user_id);

--changeset vidhya:012b-password-reset-tokens
CREATE TABLE IF NOT EXISTS password_reset_tokens (
    id         VARCHAR(64)  PRIMARY KEY,
    user_id    VARCHAR(64)  NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    token_hash VARCHAR(128) NOT NULL,
    expires_at TIMESTAMPTZ  NOT NULL,
    used_at    TIMESTAMPTZ,
    created_at TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS ux_password_reset_tokens_hash ON password_reset_tokens (token_hash);

--changeset vidhya:012c-audit-logs
CREATE TABLE IF NOT EXISTS audit_logs (
    id          VARCHAR(64)  PRIMARY KEY,
    school_id   VARCHAR(64)  REFERENCES schools (id) ON DELETE SET NULL,
    actor_id    VARCHAR(64)  REFERENCES users (id) ON DELETE SET NULL,
    action      VARCHAR(50)  NOT NULL,
    entity_type VARCHAR(50)  NOT NULL,
    entity_id   VARCHAR(64)  NOT NULL,
    before_json TEXT         DEFAULT '',
    after_json  TEXT         DEFAULT '',
    request_id  VARCHAR(64)  DEFAULT '',
    created_at  TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS ix_audit_logs_school_created ON audit_logs (school_id, created_at DESC);
CREATE INDEX IF NOT EXISTS ix_audit_logs_entity ON audit_logs (entity_type, entity_id);

--changeset vidhya:012d-idempotency-keys
CREATE TABLE IF NOT EXISTS idempotency_keys (
    key             VARCHAR(128) PRIMARY KEY,
    school_id       VARCHAR(64)  NOT NULL,
    path            VARCHAR(255) NOT NULL,
    response_status INT          NOT NULL,
    response_body   TEXT         NOT NULL,
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    expires_at      TIMESTAMPTZ  NOT NULL
);
CREATE INDEX IF NOT EXISTS ix_idempotency_keys_expires ON idempotency_keys (expires_at);

--changeset vidhya:012e-parent-students
CREATE TABLE IF NOT EXISTS parent_students (
    parent_user_id  VARCHAR(64) NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    student_user_id VARCHAR(64) NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    school_id       VARCHAR(64) NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (parent_user_id, student_user_id)
);
CREATE INDEX IF NOT EXISTS ix_parent_students_student ON parent_students (student_user_id);
