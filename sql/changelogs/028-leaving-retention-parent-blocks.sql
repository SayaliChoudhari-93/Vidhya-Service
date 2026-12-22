--liquibase formatted sql

--changeset vidhya:028a-users-leaving
-- When someone leaves the school (DATA-09): the date on the Transfer
-- Certificate for a student, the last working day for staff. One year after
-- it, the retention job erases their personal data and stamps
-- personal_data_erased_at.
ALTER TABLE users ADD COLUMN IF NOT EXISTS left_on DATE;
ALTER TABLE users ADD COLUMN IF NOT EXISTS leaving_reason VARCHAR(30) NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN IF NOT EXISTS personal_data_erased_at TIMESTAMPTZ;
ALTER TABLE users ADD CONSTRAINT ck_users_leaving_reason CHECK (leaving_reason IN ('', 'TC_ISSUED', 'PASSED_OUT',
    'WITHDRAWN', 'RESIGNED', 'RETIRED', 'CONTRACT_ENDED', 'TERMINATED', 'OTHER'));
ALTER TABLE users ADD CONSTRAINT ck_users_leaving_pair CHECK ((left_on IS NULL) = (leaving_reason = ''));
CREATE INDEX IF NOT EXISTS ix_users_retention_due ON users (left_on)
    WHERE left_on IS NOT NULL AND personal_data_erased_at IS NULL;
ALTER TABLE students ADD COLUMN IF NOT EXISTS tc_number VARCHAR(50) NOT NULL DEFAULT '';
--rollback ALTER TABLE students DROP COLUMN IF EXISTS tc_number;
--rollback DROP INDEX IF EXISTS ix_users_retention_due;
--rollback ALTER TABLE users DROP CONSTRAINT IF EXISTS ck_users_leaving_pair;
--rollback ALTER TABLE users DROP CONSTRAINT IF EXISTS ck_users_leaving_reason;
--rollback ALTER TABLE users DROP COLUMN IF EXISTS personal_data_erased_at;
--rollback ALTER TABLE users DROP COLUMN IF EXISTS leaving_reason;
--rollback ALTER TABLE users DROP COLUMN IF EXISTS left_on;

--changeset vidhya:028b-parent-access-blocks
-- A court order (or a child-protection decision) can bar a parent from a
-- child. While a block is active (lifted_at IS NULL) the parent cannot see
-- the child, and the child's teachers no longer get that parent's contact.
CREATE TABLE IF NOT EXISTS parent_access_blocks (
    id               VARCHAR(64)  PRIMARY KEY,
    school_id        VARCHAR(64)  NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    parent_user_id   VARCHAR(64)  NOT NULL,
    student_user_id  VARCHAR(64)  NOT NULL,
    reason           VARCHAR(500) NOT NULL,
    order_reference  VARCHAR(200) NOT NULL DEFAULT '',
    blocked_by       VARCHAR(64)  REFERENCES users (id) ON DELETE SET NULL,
    created_at       TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    lifted_at        TIMESTAMPTZ,
    lifted_by        VARCHAR(64)  REFERENCES users (id) ON DELETE SET NULL,
    lift_reason      VARCHAR(500) NOT NULL DEFAULT '',
    CONSTRAINT fk_parent_blocks_parent FOREIGN KEY (parent_user_id, school_id) REFERENCES users (id, school_id) ON DELETE CASCADE,
    CONSTRAINT fk_parent_blocks_student FOREIGN KEY (student_user_id, school_id) REFERENCES students (user_id, school_id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_parent_blocks_active
    ON parent_access_blocks (parent_user_id, student_user_id) WHERE lifted_at IS NULL;
CREATE INDEX IF NOT EXISTS ix_parent_blocks_student ON parent_access_blocks (school_id, student_user_id);
--rollback DROP TABLE IF EXISTS parent_access_blocks;
