--liquibase formatted sql
-- Role permissions: a school's choices about what each fixed role may do.
--
-- Why: every role (teacher, accountant, parent, student, principal) has a
-- default set of permissions (src/model/role_permission.go). The principal,
-- or the platform admin, switches them on or off for their school; only the
-- platform admin does so for the principal. A row exists only where the
-- school differs from the default, so a new permission takes its default
-- everywhere and resetting a role deletes its rows. A permission only ever
-- gates routes the role can already reach, so no choice here widens access.

--changeset vidhya:038a-role-permission-overrides
CREATE TABLE IF NOT EXISTS role_permission_overrides (
    school_id   VARCHAR(64) NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    role        VARCHAR(20) NOT NULL,
    capability  VARCHAR(64) NOT NULL,
    enabled     BOOLEAN     NOT NULL,
    updated_by  VARCHAR(64) REFERENCES users (id) ON DELETE SET NULL,
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (school_id, role, capability),
    CONSTRAINT ck_role_permission_role CHECK (role IN ('TEACHER', 'ACCOUNTANT', 'PARENT', 'STUDENT', 'PRINCIPAL')),
    CONSTRAINT ck_role_permission_capability CHECK (capability LIKE LOWER(role) || '.%')
);
--rollback DROP TABLE IF EXISTS role_permission_overrides;
