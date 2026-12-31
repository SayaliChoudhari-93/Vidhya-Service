--liquibase formatted sql
-- Emergency button.
--
-- Why: when an accident happens a student, a teacher or any member of staff
-- must be able to get the right people's attention at once. Raising an
-- emergency alerts every principal of the school, the student's class
-- teacher (when a student raises it) and the people the caller picks
-- (emergency_people), in the app and by email. It is audited with who
-- pressed the button. Only the principals, the admin, the person who raised
-- it and the people alerted can see it.

--changeset vidhya:040a-emergencies
CREATE TABLE IF NOT EXISTS emergencies (
    id           VARCHAR(64)  PRIMARY KEY,
    school_id    VARCHAR(64)  NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    raised_by    VARCHAR(64)  NOT NULL,
    raised_role  VARCHAR(20)  NOT NULL,
    kind         VARCHAR(20)  NOT NULL,
    location     VARCHAR(200) NOT NULL,
    note         VARCHAR(400) NOT NULL DEFAULT '',
    status       VARCHAR(20)  NOT NULL DEFAULT 'OPEN',
    closed_by    VARCHAR(64)  REFERENCES users (id) ON DELETE SET NULL,
    closed_at    TIMESTAMPTZ,
    close_note   VARCHAR(400) NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at   TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    CONSTRAINT ck_emergency_kind CHECK (kind IN ('ACCIDENT', 'MEDICAL', 'FIRE', 'SAFETY', 'OTHER')),
    CONSTRAINT ck_emergency_status CHECK (status IN ('OPEN', 'ACKNOWLEDGED', 'CLOSED')),
    CONSTRAINT uq_emergency_school UNIQUE (id, school_id),
    CONSTRAINT fk_emergency_raiser FOREIGN KEY (raised_by, school_id) REFERENCES users (id, school_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_emergencies_school_status ON emergencies (school_id, status, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_emergencies_raised_by ON emergencies (raised_by, status);
--rollback DROP TABLE IF EXISTS emergencies;

--changeset vidhya:040b-emergency-people
CREATE TABLE IF NOT EXISTS emergency_people (
    emergency_id    VARCHAR(64) NOT NULL,
    user_id         VARCHAR(64) NOT NULL,
    school_id       VARCHAR(64) NOT NULL,
    reason          VARCHAR(20) NOT NULL,
    added_by        VARCHAR(64) NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    acknowledged_at TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (emergency_id, user_id),
    CONSTRAINT fk_emergency_people_emergency FOREIGN KEY (emergency_id, school_id)
        REFERENCES emergencies (id, school_id) ON DELETE CASCADE,
    CONSTRAINT fk_emergency_people_user FOREIGN KEY (user_id, school_id) REFERENCES users (id, school_id) ON DELETE CASCADE,
    CONSTRAINT ck_emergency_people_reason CHECK (reason IN ('PRINCIPAL', 'CLASS_TEACHER', 'CHOSEN'))
);
CREATE INDEX IF NOT EXISTS idx_emergency_people_user ON emergency_people (user_id);
--rollback DROP TABLE IF EXISTS emergency_people;
