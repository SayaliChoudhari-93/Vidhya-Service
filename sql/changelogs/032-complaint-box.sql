--liquibase formatted sql
-- Complaint box: a student or a parent reports physical, mental or sexual
-- abuse, or bullying, in confidence.
--
-- Why: a child who is being hurt needs a way to tell someone that does not
-- go through the adults around them every day. Only the person who filed,
-- the principal and trustees given "complaints.handle" can read a
-- complaint; teachers, accountants and the platform admin cannot. A
-- complaint about the principal is hidden from the principal and goes to
-- the trustees only. The account and the outcome note are encrypted at
-- rest under PII_ENCRYPTION_KEY (like child-protection concerns).

--changeset vidhya:032a-complaints
CREATE TABLE IF NOT EXISTS complaints (
    id                 VARCHAR(64) PRIMARY KEY,
    school_id          VARCHAR(64) NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    student_user_id    VARCHAR(64) NOT NULL,
    filed_by           VARCHAR(64) REFERENCES users (id) ON DELETE SET NULL,
    filer_role         VARCHAR(12) NOT NULL,
    category           VARCHAR(20) NOT NULL,
    about_principal    BOOLEAN     NOT NULL DEFAULT FALSE,
    description_enc    TEXT        NOT NULL,
    status             VARCHAR(12) NOT NULL DEFAULT 'OPEN',
    outcome_note_enc   TEXT,
    filed_at           TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    resolved_at        TIMESTAMPTZ,
    updated_by         VARCHAR(64) REFERENCES users (id) ON DELETE SET NULL,
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT fk_complaints_student FOREIGN KEY (student_user_id, school_id) REFERENCES students (user_id, school_id) ON DELETE CASCADE,
    CONSTRAINT ck_complaints_status CHECK (status IN ('OPEN', 'IN_PROGRESS', 'RESOLVED')),
    CONSTRAINT ck_complaints_category CHECK (category IN ('PHYSICAL_ABUSE', 'MENTAL_ABUSE', 'SEXUAL_ABUSE', 'BULLYING', 'OTHER')),
    CONSTRAINT ck_complaints_filer_role CHECK (filer_role IN ('STUDENT', 'PARENT'))
);
CREATE INDEX IF NOT EXISTS ix_complaints_school ON complaints (school_id, status, filed_at DESC);
CREATE INDEX IF NOT EXISTS ix_complaints_filer ON complaints (filed_by, filed_at DESC);
--rollback DROP TABLE IF EXISTS complaints;

--changeset vidhya:032b-complaint-digests
-- One row per school per day the daily summary went out, so a restart or a
-- second server never sends it twice.
CREATE TABLE IF NOT EXISTS complaint_digests (
    school_id   VARCHAR(64) NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    digest_date DATE        NOT NULL,
    sent_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (school_id, digest_date)
);
--rollback DROP TABLE IF EXISTS complaint_digests;
