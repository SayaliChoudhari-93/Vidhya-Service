--liquibase formatted sql

--changeset vidhya:013a-academic-years
CREATE TABLE IF NOT EXISTS academic_years (
    id         VARCHAR(64) PRIMARY KEY,
    school_id  VARCHAR(64) NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    name       VARCHAR(50) NOT NULL,
    start_date DATE        NOT NULL,
    end_date   DATE        NOT NULL,
    is_current BOOLEAN     NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS ux_academic_years_school_name ON academic_years (school_id, name);

--changeset vidhya:013b-terms
CREATE TABLE IF NOT EXISTS terms (
    id               VARCHAR(64) PRIMARY KEY,
    academic_year_id VARCHAR(64) NOT NULL REFERENCES academic_years (id) ON DELETE CASCADE,
    name             VARCHAR(50) NOT NULL,
    start_date       DATE        NOT NULL,
    end_date         DATE        NOT NULL,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS ux_terms_year_name ON terms (academic_year_id, name);

--changeset vidhya:013c-holidays
CREATE TABLE IF NOT EXISTS holidays (
    id               VARCHAR(64)  PRIMARY KEY,
    school_id        VARCHAR(64)  NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    academic_year_id VARCHAR(64)  REFERENCES academic_years (id) ON DELETE SET NULL,
    date             DATE         NOT NULL,
    name             VARCHAR(150) NOT NULL,
    created_at       TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS ux_holidays_school_date ON holidays (school_id, date);

--changeset vidhya:013d-timetable-slots
CREATE TABLE IF NOT EXISTS timetable_slots (
    id            VARCHAR(64) PRIMARY KEY,
    school_id     VARCHAR(64) NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    class_id      VARCHAR(64) NOT NULL REFERENCES classes (id) ON DELETE CASCADE,
    day_of_week   INT         NOT NULL CHECK (day_of_week BETWEEN 0 AND 6),
    period_number INT         NOT NULL,
    subject_id    VARCHAR(64) NOT NULL REFERENCES subjects (id) ON DELETE CASCADE,
    teacher_id    VARCHAR(64) REFERENCES users (id) ON DELETE SET NULL,
    start_time    VARCHAR(10) DEFAULT '',
    end_time      VARCHAR(10) DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS ux_timetable_class_day_period ON timetable_slots (class_id, day_of_week, period_number);

--changeset vidhya:013e-homework
CREATE TABLE IF NOT EXISTS homework (
    id          VARCHAR(64)  PRIMARY KEY,
    school_id   VARCHAR(64)  NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    class_id    VARCHAR(64)  NOT NULL REFERENCES classes (id) ON DELETE CASCADE,
    subject_id  VARCHAR(64)  NOT NULL REFERENCES subjects (id) ON DELETE CASCADE,
    title       VARCHAR(255) NOT NULL,
    description TEXT         DEFAULT '',
    due_date    DATE         NOT NULL,
    created_by  VARCHAR(64)  NOT NULL REFERENCES users (id) ON DELETE SET NULL,
    created_at  TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS ix_homework_class_due ON homework (class_id, due_date);

--changeset vidhya:013f-leave-requests
CREATE TABLE IF NOT EXISTS leave_requests (
    id          VARCHAR(64) PRIMARY KEY,
    school_id   VARCHAR(64) NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    user_id     VARCHAR(64) NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    user_type   VARCHAR(20) NOT NULL CHECK (user_type IN ('STUDENT', 'TEACHER')),
    from_date   DATE        NOT NULL,
    to_date     DATE        NOT NULL,
    reason      TEXT        DEFAULT '',
    status      VARCHAR(20) NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING', 'APPROVED', 'REJECTED')),
    reviewed_by VARCHAR(64) REFERENCES users (id) ON DELETE SET NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS ix_leave_requests_school_status ON leave_requests (school_id, status);

--changeset vidhya:013g-announcements
CREATE TABLE IF NOT EXISTS announcements (
    id           VARCHAR(64)  PRIMARY KEY,
    school_id    VARCHAR(64)  NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    title        VARCHAR(255) NOT NULL,
    body         TEXT         NOT NULL,
    class_id     VARCHAR(64)  REFERENCES classes (id) ON DELETE SET NULL,
    published_by VARCHAR(64)  NOT NULL REFERENCES users (id) ON DELETE SET NULL,
    published_at TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    created_at   TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS ix_announcements_school_published ON announcements (school_id, published_at DESC);

--changeset vidhya:013h-teacher-attendance
CREATE TABLE IF NOT EXISTS teacher_attendance (
    id              VARCHAR(64) PRIMARY KEY,
    school_id       VARCHAR(64) NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    teacher_user_id VARCHAR(64) NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    date            DATE        NOT NULL,
    status          VARCHAR(20) NOT NULL CHECK (status IN ('PRESENT', 'ABSENT', 'LATE', 'HALF_DAY', 'LEAVE')),
    marked_by       VARCHAR(64) REFERENCES users (id) ON DELETE SET NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS ux_teacher_attendance_teacher_date ON teacher_attendance (teacher_user_id, date);

--changeset vidhya:013i-grading-bands
CREATE TABLE IF NOT EXISTS grading_bands (
    id              VARCHAR(64) PRIMARY KEY,
    school_id       VARCHAR(64) NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    min_percentage  NUMERIC(5,2) NOT NULL,
    max_percentage  NUMERIC(5,2) NOT NULL,
    grade           VARCHAR(10)  NOT NULL,
    sort_order      INT          NOT NULL DEFAULT 0,
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS ix_grading_bands_school ON grading_bands (school_id, sort_order);

--changeset vidhya:013j-class-promotions
CREATE TABLE IF NOT EXISTS class_promotions (
    id                  VARCHAR(64) PRIMARY KEY,
    school_id           VARCHAR(64) NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    student_user_id     VARCHAR(64) NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    from_class_id       VARCHAR(64) REFERENCES classes (id) ON DELETE SET NULL,
    to_class_id         VARCHAR(64) REFERENCES classes (id) ON DELETE SET NULL,
    from_academic_year_id VARCHAR(64) REFERENCES academic_years (id) ON DELETE SET NULL,
    to_academic_year_id   VARCHAR(64) REFERENCES academic_years (id) ON DELETE SET NULL,
    promoted_by         VARCHAR(64) REFERENCES users (id) ON DELETE SET NULL,
    promoted_at         TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS ix_class_promotions_student ON class_promotions (student_user_id, promoted_at DESC);
