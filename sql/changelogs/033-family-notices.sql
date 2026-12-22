--liquibase formatted sql
-- Notices to families, and a two-way thread about a child's wellbeing.
--
-- Why: a parent worries most when something happens and nobody tells them,
-- or when they raise something and hear nothing back. Fee reminders are
-- recorded once per instalment and kind so a family is never told twice.
-- A family concern is a thread between a child's parents and the school
-- (class teacher, the teacher who raised it, the principal) that either
-- side can open. Messages are encrypted at rest under PII_ENCRYPTION_KEY,
-- like other notes about a child.

--changeset vidhya:033a-fee-notices
CREATE TABLE IF NOT EXISTS fee_notices (
    student_fee_id VARCHAR(64) NOT NULL REFERENCES student_fees (id) ON DELETE CASCADE,
    kind           VARCHAR(40) NOT NULL,
    sent_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (student_fee_id, kind)
);
--rollback DROP TABLE IF EXISTS fee_notices;

--changeset vidhya:033b-family-concerns
CREATE TABLE IF NOT EXISTS family_concerns (
    id              VARCHAR(64) PRIMARY KEY,
    school_id       VARCHAR(64) NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    student_user_id VARCHAR(64) NOT NULL,
    raised_by       VARCHAR(64) REFERENCES users (id) ON DELETE SET NULL,
    raised_by_role  VARCHAR(12) NOT NULL,
    topic           VARCHAR(20) NOT NULL,
    subject         VARCHAR(150) NOT NULL,
    status          VARCHAR(12) NOT NULL DEFAULT 'OPEN',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    closed_at       TIMESTAMPTZ,
    closed_by       VARCHAR(64) REFERENCES users (id) ON DELETE SET NULL,
    CONSTRAINT fk_family_concerns_student FOREIGN KEY (student_user_id, school_id) REFERENCES students (user_id, school_id) ON DELETE CASCADE,
    CONSTRAINT ck_family_concerns_status CHECK (status IN ('OPEN', 'CLOSED')),
    CONSTRAINT ck_family_concerns_topic CHECK (topic IN ('ACADEMIC', 'BEHAVIOUR', 'HEALTH', 'WELLBEING', 'ATTENDANCE', 'OTHER'))
);
CREATE INDEX IF NOT EXISTS ix_family_concerns_school ON family_concerns (school_id, status, updated_at DESC);
CREATE INDEX IF NOT EXISTS ix_family_concerns_student ON family_concerns (student_user_id, updated_at DESC);
--rollback DROP TABLE IF EXISTS family_concerns;

--changeset vidhya:033c-family-concern-messages
CREATE TABLE IF NOT EXISTS family_concern_messages (
    id          VARCHAR(64) PRIMARY KEY,
    concern_id  VARCHAR(64) NOT NULL REFERENCES family_concerns (id) ON DELETE CASCADE,
    school_id   VARCHAR(64) NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    author_id   VARCHAR(64) REFERENCES users (id) ON DELETE SET NULL,
    author_role VARCHAR(12) NOT NULL,
    body_enc    TEXT        NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS ix_family_concern_messages ON family_concern_messages (concern_id, created_at);
--rollback DROP TABLE IF EXISTS family_concern_messages;
