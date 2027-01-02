--liquibase formatted sql
-- Learning: the school's Premium package and Premium Pro courses.
--
-- Why: premium content now belongs to the platform (the company), not to a
-- school. There are four kinds of course:
--   GENERAL      free, for everyone (a school's own, or the platform's for every school)
--   SYLLABUS     free, one standard of one school (grade and subject)
--   PREMIUM      the platform's; every student of a school whose Premium
--                package is active watches free (the school pays the company)
--   PREMIUM_PRO  the platform's; a student enrols, pays the company, and the
--                platform admin approves. Hidden from the school's staff.
-- A school could make its own paid PREMIUM course before; those become free
-- SYLLABUS courses (their enrolments and recorded payments stay as history).
-- Premium Pro enrolments live in their own table, which no school route
-- reads: the principal, teachers and other staff never see who enrolled or
-- paid for what.

--changeset vidhya:047a-course-kinds
UPDATE learning_courses SET kind = 'SYLLABUS', price_paise = 0 WHERE kind = 'PREMIUM' AND school_id IS NOT NULL;
ALTER TABLE learning_courses DROP CONSTRAINT IF EXISTS ck_course_price;
ALTER TABLE learning_courses DROP CONSTRAINT IF EXISTS ck_course_scope;
ALTER TABLE learning_courses DROP CONSTRAINT IF EXISTS ck_course_kind;
ALTER TABLE learning_courses ADD CONSTRAINT ck_course_kind CHECK (kind IN ('GENERAL', 'SYLLABUS', 'PREMIUM', 'PREMIUM_PRO'));
ALTER TABLE learning_courses ADD CONSTRAINT ck_course_scope CHECK (
    (kind = 'GENERAL' AND grade_level IS NULL)
    OR (kind = 'SYLLABUS' AND school_id IS NOT NULL AND grade_level BETWEEN -3 AND 12 AND grade_level <> 0)
    OR (kind IN ('PREMIUM', 'PREMIUM_PRO') AND school_id IS NULL AND (grade_level IS NULL OR (grade_level BETWEEN -3 AND 12 AND grade_level <> 0))));
ALTER TABLE learning_courses ADD CONSTRAINT ck_course_price CHECK (price_paise BETWEEN 0 AND 10000000 AND (kind = 'PREMIUM_PRO' OR price_paise = 0));
ALTER TABLE learning_certificates DROP CONSTRAINT IF EXISTS ck_certificate_kind;
ALTER TABLE learning_certificates ADD CONSTRAINT ck_certificate_kind CHECK (course_kind IN ('GENERAL', 'SYLLABUS', 'PREMIUM', 'PREMIUM_PRO'));
--rollback DELETE FROM learning_courses WHERE kind IN ('PREMIUM', 'PREMIUM_PRO') AND school_id IS NULL;
--rollback DELETE FROM learning_certificates WHERE course_kind = 'PREMIUM_PRO';
--rollback ALTER TABLE learning_certificates DROP CONSTRAINT IF EXISTS ck_certificate_kind;
--rollback ALTER TABLE learning_certificates ADD CONSTRAINT ck_certificate_kind CHECK (course_kind IN ('GENERAL', 'SYLLABUS', 'PREMIUM'));
--rollback ALTER TABLE learning_courses DROP CONSTRAINT IF EXISTS ck_course_price;
--rollback ALTER TABLE learning_courses DROP CONSTRAINT IF EXISTS ck_course_scope;
--rollback ALTER TABLE learning_courses DROP CONSTRAINT IF EXISTS ck_course_kind;
--rollback ALTER TABLE learning_courses ADD CONSTRAINT ck_course_kind CHECK (kind IN ('GENERAL', 'SYLLABUS', 'PREMIUM'));
--rollback ALTER TABLE learning_courses ADD CONSTRAINT ck_course_scope CHECK ((kind = 'GENERAL' AND grade_level IS NULL) OR (kind IN ('SYLLABUS', 'PREMIUM') AND school_id IS NOT NULL AND grade_level BETWEEN -3 AND 12 AND grade_level <> 0));
--rollback ALTER TABLE learning_courses ADD CONSTRAINT ck_course_price CHECK (price_paise BETWEEN 0 AND 10000000 AND (kind = 'PREMIUM' OR price_paise = 0));

--changeset vidhya:047b-premium-packages
-- One row per school that has (or had) the Premium package. Its students
-- watch PREMIUM courses up to and including premium_until (a day in India).
CREATE TABLE IF NOT EXISTS school_premium_packages (
    school_id      VARCHAR(64)  PRIMARY KEY REFERENCES schools (id) ON DELETE CASCADE,
    premium_until  DATE,
    note           VARCHAR(400) NOT NULL DEFAULT '',
    updated_by     VARCHAR(64)  REFERENCES users (id) ON DELETE SET NULL,
    updated_at     TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);
--rollback DROP TABLE IF EXISTS school_premium_packages;

--changeset vidhya:047c-pro-enrolments
-- A student's Premium Pro enrolment: they enrol, pay the company and give
-- the payment reference; the platform admin checks it and approves. The
-- amount is fixed when they enrol. A payment reference is used once.
CREATE TABLE IF NOT EXISTS learning_pro_enrolments (
    id                    VARCHAR(64)  PRIMARY KEY,
    course_id             VARCHAR(64)  NOT NULL REFERENCES learning_courses (id) ON DELETE CASCADE,
    student_id            VARCHAR(64)  NOT NULL,
    school_id             VARCHAR(64)  NOT NULL,
    status                VARCHAR(20)  NOT NULL DEFAULT 'AWAITING_PAYMENT',
    note                  VARCHAR(400) NOT NULL DEFAULT '',
    amount_paise          INTEGER      NOT NULL,
    payment_mode          VARCHAR(20),
    payment_ref           VARCHAR(60),
    payment_submitted_at  TIMESTAMPTZ,
    payment_submitted_by  VARCHAR(64)  REFERENCES users (id) ON DELETE SET NULL,
    decided_by            VARCHAR(64)  REFERENCES users (id) ON DELETE SET NULL,
    decided_at            TIMESTAMPTZ,
    reason                VARCHAR(400) NOT NULL DEFAULT '',
    created_at            TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at            TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    CONSTRAINT ck_pro_status CHECK (status IN ('AWAITING_PAYMENT', 'PAYMENT_SUBMITTED', 'APPROVED', 'REJECTED', 'REVOKED')),
    CONSTRAINT ck_pro_amount CHECK (amount_paise BETWEEN 1 AND 10000000),
    CONSTRAINT ck_pro_payment_mode CHECK (payment_mode IS NULL OR payment_mode IN ('UPI', 'ONLINE', 'DEMO')),
    CONSTRAINT ck_pro_payment CHECK (status NOT IN ('PAYMENT_SUBMITTED', 'APPROVED') OR payment_ref IS NOT NULL),
    CONSTRAINT uq_pro_enrolment UNIQUE (course_id, student_id),
    CONSTRAINT fk_pro_student FOREIGN KEY (student_id, school_id) REFERENCES users (id, school_id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_pro_payment_ref ON learning_pro_enrolments (payment_ref) WHERE payment_ref IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_pro_enrolments_status ON learning_pro_enrolments (status, updated_at);
CREATE INDEX IF NOT EXISTS idx_pro_enrolments_student ON learning_pro_enrolments (student_id);
--rollback DROP TABLE IF EXISTS learning_pro_enrolments;
