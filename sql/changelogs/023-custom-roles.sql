--liquibase formatted sql

--changeset vidhya:023a-users-role-staff
-- STAFF: a person whose access comes only from custom roles an ADMIN assigns.
ALTER TABLE users DROP CONSTRAINT IF EXISTS users_role_check;
ALTER TABLE users ADD CONSTRAINT users_role_check
    CHECK (role IN ('ADMIN', 'PRINCIPAL', 'TEACHER', 'STUDENT', 'PARENT', 'ACCOUNTANT', 'STAFF'));
--rollback ALTER TABLE users DROP CONSTRAINT IF EXISTS users_role_check;
--rollback ALTER TABLE users ADD CONSTRAINT users_role_check CHECK (role IN ('ADMIN', 'PRINCIPAL', 'TEACHER', 'STUDENT', 'PARENT', 'ACCOUNTANT'));

--changeset vidhya:023b-custom-roles
CREATE TABLE IF NOT EXISTS custom_roles (
    id          VARCHAR(64)  PRIMARY KEY,
    school_id   VARCHAR(64)  NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    name        VARCHAR(60)  NOT NULL,
    description VARCHAR(300) NOT NULL DEFAULT '',
    permissions VARCHAR(500) NOT NULL,
    is_active   BOOLEAN      NOT NULL DEFAULT TRUE,
    created_by  VARCHAR(64)  REFERENCES users (id) ON DELETE SET NULL,
    created_at  TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_custom_roles_id_school UNIQUE (id, school_id)
);
CREATE UNIQUE INDEX IF NOT EXISTS ux_custom_roles_school_name ON custom_roles (school_id, lower(name));
--rollback DROP TABLE IF EXISTS custom_roles;

--changeset vidhya:023c-staff-assignments
-- One custom role for one STAFF user, for some divisions (or all), for a
-- period. Composite keys keep the user, role and divisions in one school.
CREATE TABLE IF NOT EXISTS staff_assignments (
    id             VARCHAR(64) PRIMARY KEY,
    school_id      VARCHAR(64) NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    user_id        VARCHAR(64) NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    custom_role_id VARCHAR(64) NOT NULL REFERENCES custom_roles (id) ON DELETE CASCADE,
    all_divisions  BOOLEAN     NOT NULL DEFAULT FALSE,
    valid_from     DATE        NOT NULL,
    valid_until    DATE,
    created_by     VARCHAR(64) REFERENCES users (id) ON DELETE SET NULL,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    revoked_at     TIMESTAMPTZ,
    revoked_by     VARCHAR(64) REFERENCES users (id) ON DELETE SET NULL,
    CONSTRAINT uq_staff_assignments_id_school UNIQUE (id, school_id),
    CONSTRAINT fk_staff_assignments_user_school FOREIGN KEY (user_id, school_id) REFERENCES users (id, school_id),
    CONSTRAINT fk_staff_assignments_role_school FOREIGN KEY (custom_role_id, school_id) REFERENCES custom_roles (id, school_id),
    CONSTRAINT ck_staff_assignments_dates CHECK (valid_until IS NULL OR valid_until >= valid_from)
);
CREATE INDEX IF NOT EXISTS ix_staff_assignments_user ON staff_assignments (user_id);
CREATE INDEX IF NOT EXISTS ix_staff_assignments_role ON staff_assignments (custom_role_id);

CREATE TABLE IF NOT EXISTS staff_assignment_classes (
    assignment_id VARCHAR(64) NOT NULL REFERENCES staff_assignments (id) ON DELETE CASCADE,
    class_id      VARCHAR(64) NOT NULL REFERENCES classes (id) ON DELETE CASCADE,
    school_id     VARCHAR(64) NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    PRIMARY KEY (assignment_id, class_id),
    CONSTRAINT fk_staff_assignment_classes_assignment_school FOREIGN KEY (assignment_id, school_id) REFERENCES staff_assignments (id, school_id),
    CONSTRAINT fk_staff_assignment_classes_class_school FOREIGN KEY (class_id, school_id) REFERENCES classes (id, school_id)
);
CREATE INDEX IF NOT EXISTS ix_staff_assignment_classes_class ON staff_assignment_classes (class_id);
--rollback DROP TABLE IF EXISTS staff_assignment_classes;
--rollback DROP TABLE IF EXISTS staff_assignments;
