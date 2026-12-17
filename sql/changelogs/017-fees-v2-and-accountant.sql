--liquibase formatted sql

--changeset vidhya:017a-accountant-role
-- ACCOUNTANT: collects fees and runs fee reports; no access to marks.
ALTER TABLE users DROP CONSTRAINT IF EXISTS users_role_check;
ALTER TABLE users ADD CONSTRAINT users_role_check
    CHECK (role IN ('ADMIN', 'PRINCIPAL', 'TEACHER', 'STUDENT', 'PARENT', 'ACCOUNTANT'));

--changeset vidhya:017b-fee-policies
-- One fee policy per school and academic year: the school's own fee rules.
CREATE TABLE IF NOT EXISTS fee_policies (
    id                      VARCHAR(64)   PRIMARY KEY,
    school_id               VARCHAR(64)   NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    academic_year_id        VARCHAR(64)   NOT NULL REFERENCES academic_years (id) ON DELETE CASCADE,
    due_day                 SMALLINT      NOT NULL DEFAULT 10 CHECK (due_day BETWEEN 1 AND 28),
    late_fee_type           VARCHAR(10)   NOT NULL DEFAULT 'NONE' CHECK (late_fee_type IN ('NONE', 'FLAT', 'PER_DAY')),
    late_fee_amount         NUMERIC(12,2) NOT NULL DEFAULT 0 CHECK (late_fee_amount >= 0),
    late_fee_grace_days     SMALLINT      NOT NULL DEFAULT 0 CHECK (late_fee_grace_days >= 0),
    late_fee_max            NUMERIC(12,2) NOT NULL DEFAULT 0 CHECK (late_fee_max >= 0),
    partial_payment_allowed BOOLEAN       NOT NULL DEFAULT TRUE,
    payment_modes           VARCHAR(200)  NOT NULL DEFAULT 'CASH,UPI,CARD,CHEQUE,NETBANKING,DD',
    receipt_prefix          VARCHAR(30)   NOT NULL DEFAULT 'RCPT-',
    updated_by              VARCHAR(64)   REFERENCES users (id) ON DELETE SET NULL,
    created_at              TIMESTAMPTZ   NOT NULL DEFAULT NOW(),
    updated_at              TIMESTAMPTZ   NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS ux_fee_policies_school_year ON fee_policies (school_id, academic_year_id);

--changeset vidhya:017c-fee-plans
-- A fee head charged to some classes for a year, at a frequency.
CREATE TABLE IF NOT EXISTS fee_plans (
    id               VARCHAR(64)   PRIMARY KEY,
    school_id        VARCHAR(64)   NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    academic_year_id VARCHAR(64)   NOT NULL REFERENCES academic_years (id) ON DELETE CASCADE,
    fee_item_id      VARCHAR(64)   NOT NULL REFERENCES fee_items (id) ON DELETE RESTRICT,
    amount           NUMERIC(12,2) NOT NULL CHECK (amount > 0),
    frequency        VARCHAR(12)   NOT NULL CHECK (frequency IN ('ONE_TIME', 'MONTHLY', 'BI_MONTHLY', 'QUARTERLY', 'HALF_YEARLY', 'ANNUAL')),
    created_by       VARCHAR(64)   REFERENCES users (id) ON DELETE SET NULL,
    created_at       TIMESTAMPTZ   NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS ix_fee_plans_school ON fee_plans (school_id, academic_year_id);
CREATE TABLE IF NOT EXISTS fee_plan_classes (
    fee_plan_id VARCHAR(64) NOT NULL REFERENCES fee_plans (id) ON DELETE CASCADE,
    class_id    VARCHAR(64) NOT NULL REFERENCES classes (id) ON DELETE CASCADE,
    PRIMARY KEY (fee_plan_id, class_id)
);

--changeset vidhya:017d-concessions
CREATE TABLE IF NOT EXISTS fee_concession_types (
    id          VARCHAR(64)  PRIMARY KEY,
    school_id   VARCHAR(64)  NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    code        VARCHAR(30)  NOT NULL,
    name        VARCHAR(100) NOT NULL,
    percent     NUMERIC(5,2) NOT NULL CHECK (percent > 0 AND percent <= 100),
    fee_item_id VARCHAR(64)  REFERENCES fee_items (id) ON DELETE CASCADE,
    created_at  TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS ux_fee_concession_types_code ON fee_concession_types (school_id, code);
CREATE TABLE IF NOT EXISTS student_concessions (
    id                 VARCHAR(64)  PRIMARY KEY,
    school_id          VARCHAR(64)  NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    student_user_id    VARCHAR(64)  NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    concession_type_id VARCHAR(64)  NOT NULL REFERENCES fee_concession_types (id) ON DELETE CASCADE,
    reason             VARCHAR(500) NOT NULL DEFAULT '',
    granted_by         VARCHAR(64)  REFERENCES users (id) ON DELETE SET NULL,
    created_at         TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS ux_student_concessions ON student_concessions (student_user_id, concession_type_id);

--changeset vidhya:017e-student-fee-instalments
-- Instalments generated from a plan, concessions, late fees and waivers.
ALTER TABLE student_fees ADD COLUMN IF NOT EXISTS fee_plan_id VARCHAR(64) REFERENCES fee_plans (id) ON DELETE RESTRICT;
ALTER TABLE student_fees ADD COLUMN IF NOT EXISTS period VARCHAR(20) NOT NULL DEFAULT '';
ALTER TABLE student_fees ADD COLUMN IF NOT EXISTS concession_amount NUMERIC(12,2) NOT NULL DEFAULT 0;
ALTER TABLE student_fees ADD COLUMN IF NOT EXISTS late_fee_amount NUMERIC(12,2) NOT NULL DEFAULT 0;
ALTER TABLE student_fees ADD COLUMN IF NOT EXISTS late_fee_waived BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE student_fees ADD COLUMN IF NOT EXISTS waived_reason VARCHAR(500) NOT NULL DEFAULT '';
ALTER TABLE student_fees ADD COLUMN IF NOT EXISTS waived_by VARCHAR(64) REFERENCES users (id) ON DELETE SET NULL;
CREATE UNIQUE INDEX IF NOT EXISTS ux_student_fees_plan_period ON student_fees (student_user_id, fee_plan_id, period)
    WHERE fee_plan_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS ix_student_fees_due ON student_fees (school_id, status, due_date);

--changeset vidhya:017f-fee-payments
-- Every payment is a row: who paid what, when, how, and who collected it.
CREATE TABLE IF NOT EXISTS fee_payments (
    id              VARCHAR(64)   PRIMARY KEY,
    school_id       VARCHAR(64)   NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    student_user_id VARCHAR(64)   NOT NULL REFERENCES users (id) ON DELETE RESTRICT,
    receipt_no      VARCHAR(50)   NOT NULL,
    amount          NUMERIC(12,2) NOT NULL CHECK (amount > 0),
    mode            VARCHAR(12)   NOT NULL CHECK (mode IN ('CASH', 'UPI', 'CARD', 'CHEQUE', 'NETBANKING', 'DD', 'ONLINE')),
    reference       VARCHAR(100)  NOT NULL DEFAULT '',
    paid_on         DATE          NOT NULL,
    note            VARCHAR(500)  NOT NULL DEFAULT '',
    collected_by    VARCHAR(64)   REFERENCES users (id) ON DELETE SET NULL,
    status          VARCHAR(10)   NOT NULL DEFAULT 'SUCCESS' CHECK (status IN ('SUCCESS', 'REVERSED')),
    reversed_by     VARCHAR(64)   REFERENCES users (id) ON DELETE SET NULL,
    reversed_at     TIMESTAMPTZ,
    reversal_reason VARCHAR(500)  NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ   NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS ux_fee_payments_receipt ON fee_payments (school_id, receipt_no);
CREATE INDEX IF NOT EXISTS ix_fee_payments_student ON fee_payments (student_user_id);
CREATE INDEX IF NOT EXISTS ix_fee_payments_day ON fee_payments (school_id, paid_on);
CREATE TABLE IF NOT EXISTS fee_payment_allocations (
    id             VARCHAR(64)   PRIMARY KEY,
    payment_id     VARCHAR(64)   NOT NULL REFERENCES fee_payments (id) ON DELETE CASCADE,
    student_fee_id VARCHAR(64)   NOT NULL REFERENCES student_fees (id) ON DELETE RESTRICT,
    amount         NUMERIC(12,2) NOT NULL CHECK (amount > 0)
);
CREATE INDEX IF NOT EXISTS ix_fee_allocations_payment ON fee_payment_allocations (payment_id);
CREATE INDEX IF NOT EXISTS ix_fee_allocations_fee ON fee_payment_allocations (student_fee_id);
-- Receipt numbers: one gap-free series per school and prefix.
CREATE TABLE IF NOT EXISTS fee_receipt_counters (
    school_id VARCHAR(64) NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    prefix    VARCHAR(30) NOT NULL,
    last_no   BIGINT      NOT NULL DEFAULT 0,
    PRIMARY KEY (school_id, prefix)
);

--changeset vidhya:017g-legacy-payments
-- Payments recorded before 017 were kept only as student_fees.amount_paid.
-- Give each one a ledger row so totals and reversals stay consistent.
INSERT INTO fee_payments (id, school_id, student_user_id, receipt_no, amount, mode, reference, paid_on, note, status, created_at)
SELECT 'legacy-' || sf.id, sf.school_id, sf.student_user_id, 'LEGACY-' || sf.id, sf.amount_paid, 'CASH', '',
       CAST(sf.updated_at AS DATE), 'Recorded before payment receipts existed', 'SUCCESS', sf.updated_at
FROM student_fees sf
WHERE sf.amount_paid > 0;
INSERT INTO fee_payment_allocations (id, payment_id, student_fee_id, amount)
SELECT 'legacy-' || sf.id, 'legacy-' || sf.id, sf.id, sf.amount_paid
FROM student_fees sf
WHERE sf.amount_paid > 0;
