--liquibase formatted sql
-- Learning: premium course fees and course completion certificates.
--
-- Why: a premium course has a price (₹10 by default; the principal sets
-- it). After the class teacher or principal approves an enrolment, the
-- student plays the course only once its fee is paid: online (when a
-- payment gateway is configured) or at the school office, recorded by the
-- principal or the accountant with a receipt number. Free courses need no
-- payment. A student who watches every lesson of any course gets a
-- certificate with their name and the date, kept even if the course is
-- later changed (title and name are copied at the time).
-- Files may now live in S3: a storage key starting "s3:" is in S3, any
-- other on the server's disk; no column change is needed for that.

--changeset vidhya:043a-course-price
ALTER TABLE learning_courses ADD COLUMN IF NOT EXISTS price_paise INTEGER NOT NULL DEFAULT 0;
ALTER TABLE learning_courses ADD CONSTRAINT ck_course_price CHECK (price_paise BETWEEN 0 AND 10000000 AND (kind = 'PREMIUM' OR price_paise = 0));
--rollback ALTER TABLE learning_courses DROP CONSTRAINT IF EXISTS ck_course_price; ALTER TABLE learning_courses DROP COLUMN IF EXISTS price_paise;

--changeset vidhya:043b-enrolment-payment
ALTER TABLE learning_enrolments ADD COLUMN IF NOT EXISTS amount_paise INTEGER NOT NULL DEFAULT 0;
ALTER TABLE learning_enrolments ADD COLUMN IF NOT EXISTS paid_at TIMESTAMPTZ;
ALTER TABLE learning_enrolments ADD COLUMN IF NOT EXISTS payment_mode VARCHAR(20);
ALTER TABLE learning_enrolments ADD COLUMN IF NOT EXISTS payment_ref VARCHAR(100);
ALTER TABLE learning_enrolments ADD COLUMN IF NOT EXISTS receipt_no VARCHAR(40);
ALTER TABLE learning_enrolments ADD COLUMN IF NOT EXISTS paid_recorded_by VARCHAR(64);
ALTER TABLE learning_enrolments ADD CONSTRAINT ck_enrolment_amount CHECK (amount_paise BETWEEN 0 AND 10000000);
ALTER TABLE learning_enrolments ADD CONSTRAINT ck_enrolment_payment_mode CHECK (payment_mode IS NULL OR payment_mode IN ('CASH', 'UPI', 'CARD', 'CHEQUE', 'BANK_TRANSFER', 'ONLINE', 'DEMO'));
ALTER TABLE learning_enrolments ADD CONSTRAINT fk_enrolment_payment_recorder FOREIGN KEY (paid_recorded_by, school_id) REFERENCES users (id, school_id) ON DELETE SET NULL (paid_recorded_by);
CREATE UNIQUE INDEX IF NOT EXISTS uq_enrolment_receipt ON learning_enrolments (school_id, receipt_no) WHERE receipt_no IS NOT NULL;
--rollback DROP INDEX IF EXISTS uq_enrolment_receipt; ALTER TABLE learning_enrolments DROP CONSTRAINT IF EXISTS fk_enrolment_payment_recorder; ALTER TABLE learning_enrolments DROP CONSTRAINT IF EXISTS ck_enrolment_payment_mode; ALTER TABLE learning_enrolments DROP CONSTRAINT IF EXISTS ck_enrolment_amount; ALTER TABLE learning_enrolments DROP COLUMN IF EXISTS paid_recorded_by; ALTER TABLE learning_enrolments DROP COLUMN IF EXISTS receipt_no; ALTER TABLE learning_enrolments DROP COLUMN IF EXISTS payment_ref; ALTER TABLE learning_enrolments DROP COLUMN IF EXISTS payment_mode; ALTER TABLE learning_enrolments DROP COLUMN IF EXISTS paid_at; ALTER TABLE learning_enrolments DROP COLUMN IF EXISTS amount_paise;

--changeset vidhya:043c-learning-certificates
CREATE TABLE IF NOT EXISTS learning_certificates (
    id            VARCHAR(64)  PRIMARY KEY,
    school_id     VARCHAR(64)  NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    course_id     VARCHAR(64)  NOT NULL,
    student_id    VARCHAR(64)  NOT NULL,
    serial        VARCHAR(40)  NOT NULL,
    student_name  VARCHAR(200) NOT NULL,
    course_title  VARCHAR(200) NOT NULL,
    course_kind   VARCHAR(20)  NOT NULL,
    grade_level   INTEGER,
    lessons       INTEGER      NOT NULL DEFAULT 0,
    completed_at  TIMESTAMPTZ  NOT NULL,
    created_at    TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_certificate UNIQUE (course_id, student_id),
    CONSTRAINT uq_certificate_serial UNIQUE (serial),
    CONSTRAINT uq_certificate_school UNIQUE (id, school_id),
    CONSTRAINT ck_certificate_kind CHECK (course_kind IN ('GENERAL', 'SYLLABUS', 'PREMIUM')),
    CONSTRAINT fk_certificate_student FOREIGN KEY (student_id, school_id) REFERENCES users (id, school_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_learning_certificates_student ON learning_certificates (school_id, student_id);
--rollback DROP TABLE IF EXISTS learning_certificates;
