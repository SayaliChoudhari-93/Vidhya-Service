--liquibase formatted sql

--changeset vidhya:025a-audit-logs-request-columns
-- Every create, update and delete (and every refused attempt) is recorded,
-- with who did it, in which role, through which route and with what result,
-- so the audit trail can feed reporting and data engineering. The request
-- body is never stored: it can hold passwords and children's personal data.
ALTER TABLE audit_logs ADD COLUMN IF NOT EXISTS actor_role  VARCHAR(20)  NOT NULL DEFAULT '';
ALTER TABLE audit_logs ADD COLUMN IF NOT EXISTS http_method VARCHAR(10)  NOT NULL DEFAULT '';
ALTER TABLE audit_logs ADD COLUMN IF NOT EXISTS route       VARCHAR(255) NOT NULL DEFAULT '';
ALTER TABLE audit_logs ADD COLUMN IF NOT EXISTS status_code INTEGER      NOT NULL DEFAULT 0;
ALTER TABLE audit_logs ADD COLUMN IF NOT EXISTS outcome     VARCHAR(20)  NOT NULL DEFAULT '';
ALTER TABLE audit_logs ADD COLUMN IF NOT EXISTS details     TEXT         NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS ix_audit_logs_actor_created ON audit_logs (actor_id, created_at DESC);
CREATE INDEX IF NOT EXISTS ix_audit_logs_school_action_created ON audit_logs (school_id, action, created_at DESC);
--rollback DROP INDEX IF EXISTS ix_audit_logs_school_action_created;
--rollback DROP INDEX IF EXISTS ix_audit_logs_actor_created;
--rollback ALTER TABLE audit_logs DROP COLUMN IF EXISTS details;
--rollback ALTER TABLE audit_logs DROP COLUMN IF EXISTS outcome;
--rollback ALTER TABLE audit_logs DROP COLUMN IF EXISTS status_code;
--rollback ALTER TABLE audit_logs DROP COLUMN IF EXISTS route;
--rollback ALTER TABLE audit_logs DROP COLUMN IF EXISTS http_method;
--rollback ALTER TABLE audit_logs DROP COLUMN IF EXISTS actor_role;
