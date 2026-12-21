--liquibase formatted sql

--changeset vidhya:026a-activities
-- Co-curricular activities: cultural programmes, sports, debates, science
-- exhibitions, ... Composite (id, school_id) keys keep every link in one school.
CREATE TABLE IF NOT EXISTS activities (
    id                    VARCHAR(64)   PRIMARY KEY,
    school_id             VARCHAR(64)   NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    title                 VARCHAR(200)  NOT NULL,
    category              VARCHAR(30)   NOT NULL,
    description           VARCHAR(5000) NOT NULL DEFAULT '',
    venue                 VARCHAR(200)  NOT NULL DEFAULT '',
    start_date            DATE          NOT NULL,
    end_date              DATE          NOT NULL,
    registration_opens    DATE          NOT NULL,
    registration_closes   DATE          NOT NULL,
    capacity              INTEGER       NOT NULL DEFAULT 0,
    registration_question VARCHAR(300)  NOT NULL DEFAULT '',
    status                VARCHAR(20)   NOT NULL DEFAULT 'DRAFT',
    published_at          TIMESTAMPTZ,
    completed_at          TIMESTAMPTZ,
    cancel_reason         VARCHAR(500)  NOT NULL DEFAULT '',
    created_by            VARCHAR(64)   REFERENCES users (id) ON DELETE SET NULL,
    created_at            TIMESTAMPTZ   NOT NULL DEFAULT NOW(),
    updated_at            TIMESTAMPTZ   NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_activities_id_school UNIQUE (id, school_id),
    CONSTRAINT ck_activities_status CHECK (status IN ('DRAFT', 'PUBLISHED', 'COMPLETED', 'CANCELLED')),
    CONSTRAINT ck_activities_category CHECK (category IN ('CULTURAL', 'SPORTS', 'DEBATE', 'ELOCUTION', 'QUIZ',
        'SCIENCE_EXHIBITION', 'SCIENCE_RESEARCH', 'ART', 'MUSIC', 'DANCE', 'DRAMA', 'LITERARY', 'CLUB',
        'COMMUNITY_SERVICE', 'FIELD_TRIP', 'OTHER')),
    CONSTRAINT ck_activities_dates CHECK (end_date >= start_date AND registration_closes >= registration_opens
        AND registration_closes <= end_date),
    CONSTRAINT ck_activities_capacity CHECK (capacity >= 0)
);
CREATE INDEX IF NOT EXISTS ix_activities_school_start ON activities (school_id, start_date DESC);
CREATE INDEX IF NOT EXISTS ix_activities_school_status ON activities (school_id, status);
--rollback DROP TABLE IF EXISTS activities;

--changeset vidhya:026b-activity-audiences
-- Who an activity is for: a division or a whole standard. No rows: the whole school.
CREATE TABLE IF NOT EXISTS activity_audiences (
    id          VARCHAR(64) PRIMARY KEY,
    activity_id VARCHAR(64) NOT NULL,
    school_id   VARCHAR(64) NOT NULL,
    class_id    VARCHAR(64),
    grade_level INTEGER,
    CONSTRAINT fk_activity_audiences_activity FOREIGN KEY (activity_id, school_id) REFERENCES activities (id, school_id) ON DELETE CASCADE,
    CONSTRAINT fk_activity_audiences_class FOREIGN KEY (class_id, school_id) REFERENCES classes (id, school_id) ON DELETE CASCADE,
    CONSTRAINT ck_activity_audiences_one CHECK ((class_id IS NULL) <> (grade_level IS NULL)),
    CONSTRAINT ck_activity_audiences_grade CHECK (grade_level IS NULL OR (grade_level BETWEEN -3 AND 12 AND grade_level <> 0))
);
CREATE INDEX IF NOT EXISTS ix_activity_audiences_activity ON activity_audiences (activity_id);
CREATE INDEX IF NOT EXISTS ix_activity_audiences_class ON activity_audiences (class_id) WHERE class_id IS NOT NULL;
--rollback DROP TABLE IF EXISTS activity_audiences;

--changeset vidhya:026c-activity-in-charges
CREATE TABLE IF NOT EXISTS activity_in_charges (
    activity_id VARCHAR(64)  NOT NULL,
    user_id     VARCHAR(64)  NOT NULL,
    school_id   VARCHAR(64)  NOT NULL,
    duty        VARCHAR(100) NOT NULL DEFAULT '',
    assigned_by VARCHAR(64)  REFERENCES users (id) ON DELETE SET NULL,
    created_at  TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    PRIMARY KEY (activity_id, user_id),
    CONSTRAINT fk_activity_in_charges_activity FOREIGN KEY (activity_id, school_id) REFERENCES activities (id, school_id) ON DELETE CASCADE,
    CONSTRAINT fk_activity_in_charges_user FOREIGN KEY (user_id, school_id) REFERENCES users (id, school_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS ix_activity_in_charges_user ON activity_in_charges (user_id);
--rollback DROP TABLE IF EXISTS activity_in_charges;

--changeset vidhya:026d-activity-registrations
CREATE TABLE IF NOT EXISTS activity_registrations (
    id              VARCHAR(64)  PRIMARY KEY,
    activity_id     VARCHAR(64)  NOT NULL,
    school_id       VARCHAR(64)  NOT NULL,
    student_user_id VARCHAR(64)  NOT NULL,
    class_id        VARCHAR(64) REFERENCES classes (id) ON DELETE SET NULL,
    status          VARCHAR(20)  NOT NULL DEFAULT 'REGISTERED',
    response        VARCHAR(500) NOT NULL DEFAULT '',
    registered_by   VARCHAR(64)  NOT NULL,
    withdrawn_at    TIMESTAMPTZ,
    attended        BOOLEAN,
    position        VARCHAR(20)  NOT NULL DEFAULT '',
    award           VARCHAR(100) NOT NULL DEFAULT '',
    remarks         VARCHAR(500) NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_activity_registrations_student UNIQUE (activity_id, student_user_id),
    CONSTRAINT fk_activity_registrations_activity FOREIGN KEY (activity_id, school_id) REFERENCES activities (id, school_id) ON DELETE CASCADE,
    CONSTRAINT fk_activity_registrations_student FOREIGN KEY (student_user_id, school_id) REFERENCES users (id, school_id) ON DELETE CASCADE,
    CONSTRAINT ck_activity_registrations_status CHECK (status IN ('REGISTERED', 'WITHDRAWN')),
    CONSTRAINT ck_activity_registrations_position CHECK (position IN ('', 'WINNER', 'FIRST_RUNNER_UP', 'SECOND_RUNNER_UP', 'SPECIAL_MENTION', 'PARTICIPATED'))
);
CREATE INDEX IF NOT EXISTS ix_activity_registrations_student ON activity_registrations (student_user_id);
CREATE INDEX IF NOT EXISTS ix_activity_registrations_activity_status ON activity_registrations (activity_id, status);
--rollback DROP TABLE IF EXISTS activity_registrations;
