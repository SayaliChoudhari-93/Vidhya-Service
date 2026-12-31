--liquibase formatted sql
-- Learning: the syllabus of each standard, courses of videos, premium
-- enrolment and progress. See docs/product/learning.md.
--
-- Why: the principal publishes each standard's syllabus (every teacher
-- reads every standard; a student only their own; a parent only their
-- children's). Courses come in three kinds: GENERAL (every student of the
-- school, or of every school when school_id is NULL and the platform admin
-- made it), SYLLABUS (one standard, no enrolment) and PREMIUM (one
-- standard, played only after the class teacher or principal approves an
-- enrolment). Video files live on the server's disk under a server-chosen
-- name (storage_key); nothing here is a public URL.

--changeset vidhya:042a-syllabi
CREATE TABLE IF NOT EXISTS syllabi (
    id             VARCHAR(64)   PRIMARY KEY,
    school_id      VARCHAR(64)   NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    grade_level    INTEGER       NOT NULL,
    academic_year  VARCHAR(20)   NOT NULL,
    subject_id     VARCHAR(64),
    title          VARCHAR(200)  NOT NULL,
    content        TEXT          NOT NULL DEFAULT '',
    file_key       VARCHAR(200),
    file_name      VARCHAR(200),
    file_size      BIGINT,
    created_by     VARCHAR(64)   NOT NULL,
    updated_by     VARCHAR(64),
    created_at     TIMESTAMPTZ   NOT NULL DEFAULT NOW(),
    updated_at     TIMESTAMPTZ   NOT NULL DEFAULT NOW(),
    CONSTRAINT ck_syllabus_grade CHECK (grade_level BETWEEN -3 AND 12 AND grade_level <> 0),
    CONSTRAINT uq_syllabus_school UNIQUE (id, school_id),
    CONSTRAINT fk_syllabus_subject FOREIGN KEY (subject_id, school_id) REFERENCES subjects (id, school_id) ON DELETE SET NULL (subject_id),
    CONSTRAINT fk_syllabus_creator FOREIGN KEY (created_by, school_id) REFERENCES users (id, school_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_syllabi_school_grade ON syllabi (school_id, grade_level, academic_year);
--rollback DROP TABLE IF EXISTS syllabi;

--changeset vidhya:042b-learning-courses
CREATE TABLE IF NOT EXISTS learning_courses (
    id            VARCHAR(64)   PRIMARY KEY,
    school_id     VARCHAR(64)   REFERENCES schools (id) ON DELETE CASCADE,
    kind          VARCHAR(20)   NOT NULL,
    grade_level   INTEGER,
    subject_id    VARCHAR(64),
    title         VARCHAR(200)  NOT NULL,
    description   VARCHAR(4000) NOT NULL DEFAULT '',
    status        VARCHAR(20)   NOT NULL DEFAULT 'DRAFT',
    created_by    VARCHAR(64)   NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at    TIMESTAMPTZ   NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ   NOT NULL DEFAULT NOW(),
    CONSTRAINT ck_course_kind CHECK (kind IN ('GENERAL', 'SYLLABUS', 'PREMIUM')),
    CONSTRAINT ck_course_status CHECK (status IN ('DRAFT', 'PUBLISHED', 'ARCHIVED')),
    -- A platform course (no school) is always GENERAL; the other two kinds
    -- belong to one standard of one school.
    CONSTRAINT ck_course_scope CHECK (
        (kind = 'GENERAL' AND grade_level IS NULL)
        OR (kind IN ('SYLLABUS', 'PREMIUM') AND school_id IS NOT NULL AND grade_level BETWEEN -3 AND 12 AND grade_level <> 0)),
    CONSTRAINT fk_course_subject FOREIGN KEY (subject_id, school_id) REFERENCES subjects (id, school_id) ON DELETE SET NULL (subject_id)
);
CREATE INDEX IF NOT EXISTS idx_learning_courses_school ON learning_courses (school_id, kind, grade_level, status);
--rollback DROP TABLE IF EXISTS learning_courses;

--changeset vidhya:042c-learning-videos
CREATE TABLE IF NOT EXISTS learning_videos (
    id                VARCHAR(64)   PRIMARY KEY,
    course_id         VARCHAR(64)   NOT NULL REFERENCES learning_courses (id) ON DELETE CASCADE,
    title             VARCHAR(200)  NOT NULL,
    description       VARCHAR(2000) NOT NULL DEFAULT '',
    position          INTEGER       NOT NULL DEFAULT 0,
    source            VARCHAR(10)   NOT NULL,
    status            VARCHAR(20)   NOT NULL DEFAULT 'PENDING',
    storage_key       VARCHAR(200),
    mime_type         VARCHAR(40),
    size_bytes        BIGINT,
    duration_seconds  INTEGER,
    youtube_id        VARCHAR(20),
    created_by        VARCHAR(64)   NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at        TIMESTAMPTZ   NOT NULL DEFAULT NOW(),
    updated_at        TIMESTAMPTZ   NOT NULL DEFAULT NOW(),
    CONSTRAINT ck_video_source CHECK (source IN ('UPLOAD', 'YOUTUBE')),
    CONSTRAINT ck_video_status CHECK (status IN ('PENDING', 'READY')),
    CONSTRAINT ck_video_duration CHECK (duration_seconds IS NULL OR duration_seconds BETWEEN 0 AND 86400)
);
CREATE INDEX IF NOT EXISTS idx_learning_videos_course ON learning_videos (course_id, position);
--rollback DROP TABLE IF EXISTS learning_videos;

--changeset vidhya:042d-learning-enrolments
CREATE TABLE IF NOT EXISTS learning_enrolments (
    id          VARCHAR(64)  PRIMARY KEY,
    school_id   VARCHAR(64)  NOT NULL,
    course_id   VARCHAR(64)  NOT NULL REFERENCES learning_courses (id) ON DELETE CASCADE,
    student_id  VARCHAR(64)  NOT NULL,
    status      VARCHAR(20)  NOT NULL DEFAULT 'REQUESTED',
    note        VARCHAR(400) NOT NULL DEFAULT '',
    decided_by  VARCHAR(64),
    decided_at  TIMESTAMPTZ,
    reason      VARCHAR(400) NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    CONSTRAINT ck_enrolment_status CHECK (status IN ('REQUESTED', 'APPROVED', 'REJECTED', 'REVOKED')),
    CONSTRAINT uq_enrolment UNIQUE (course_id, student_id),
    CONSTRAINT uq_enrolment_school UNIQUE (id, school_id),
    CONSTRAINT fk_enrolment_student FOREIGN KEY (student_id, school_id) REFERENCES users (id, school_id) ON DELETE CASCADE,
    CONSTRAINT fk_enrolment_decider FOREIGN KEY (decided_by, school_id) REFERENCES users (id, school_id) ON DELETE SET NULL (decided_by)
);
CREATE INDEX IF NOT EXISTS idx_learning_enrolments_school ON learning_enrolments (school_id, status);
--rollback DROP TABLE IF EXISTS learning_enrolments;

--changeset vidhya:042e-learning-progress
CREATE TABLE IF NOT EXISTS learning_progress (
    video_id          VARCHAR(64) NOT NULL REFERENCES learning_videos (id) ON DELETE CASCADE,
    student_id        VARCHAR(64) NOT NULL,
    school_id         VARCHAR(64) NOT NULL,
    position_seconds  INTEGER     NOT NULL DEFAULT 0,
    completed_at      TIMESTAMPTZ,
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (video_id, student_id),
    CONSTRAINT fk_progress_student FOREIGN KEY (student_id, school_id) REFERENCES users (id, school_id) ON DELETE CASCADE,
    CONSTRAINT ck_progress_position CHECK (position_seconds BETWEEN 0 AND 86400)
);
CREATE INDEX IF NOT EXISTS idx_learning_progress_student ON learning_progress (student_id);
--rollback DROP TABLE IF EXISTS learning_progress;
