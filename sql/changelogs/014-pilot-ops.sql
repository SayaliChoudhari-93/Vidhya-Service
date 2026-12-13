--liquibase formatted sql

--changeset vidhya:014a-notification-outbox
CREATE TABLE IF NOT EXISTS notification_outbox (
    id         VARCHAR(64)  PRIMARY KEY,
    school_id  VARCHAR(64)  REFERENCES schools (id) ON DELETE SET NULL,
    channel    VARCHAR(20)  NOT NULL CHECK (channel IN ('EMAIL', 'SMS', 'PUSH')),
    recipient  VARCHAR(255) NOT NULL,
    subject    VARCHAR(255) DEFAULT '',
    body       TEXT         DEFAULT '',
    payload_json TEXT       DEFAULT '',
    status     VARCHAR(20)  NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING', 'SENT', 'FAILED')),
    created_at TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    sent_at    TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS ix_notification_outbox_status ON notification_outbox (status, created_at);

--changeset vidhya:014b-fee-items
CREATE TABLE IF NOT EXISTS fee_items (
    id               VARCHAR(64)   PRIMARY KEY,
    school_id        VARCHAR(64)   NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    academic_year_id VARCHAR(64)   REFERENCES academic_years (id) ON DELETE SET NULL,
    name             VARCHAR(150)  NOT NULL,
    amount           NUMERIC(12,2) NOT NULL,
    created_at       TIMESTAMPTZ   NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS ux_fee_items_school_name_year ON fee_items (school_id, name, COALESCE(academic_year_id, ''));

--changeset vidhya:014c-student-fees
CREATE TABLE IF NOT EXISTS student_fees (
    id              VARCHAR(64)   PRIMARY KEY,
    school_id       VARCHAR(64)   NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    student_user_id VARCHAR(64)   NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    fee_item_id     VARCHAR(64)   NOT NULL REFERENCES fee_items (id) ON DELETE CASCADE,
    amount_due      NUMERIC(12,2) NOT NULL,
    amount_paid     NUMERIC(12,2) NOT NULL DEFAULT 0,
    status          VARCHAR(20)   NOT NULL DEFAULT 'DUE' CHECK (status IN ('DUE', 'PARTIAL', 'PAID', 'WAIVED')),
    due_date        DATE,
    created_at      TIMESTAMPTZ   NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ   NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS ix_student_fees_student ON student_fees (student_user_id);

--changeset vidhya:014d-consent-records
CREATE TABLE IF NOT EXISTS consent_records (
    id              VARCHAR(64) PRIMARY KEY,
    school_id       VARCHAR(64) NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    student_user_id VARCHAR(64) NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    consent_type    VARCHAR(50) NOT NULL,
    granted         BOOLEAN     NOT NULL,
    granted_by      VARCHAR(64) REFERENCES users (id) ON DELETE SET NULL,
    recorded_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS ux_consent_student_type ON consent_records (student_user_id, consent_type);

--changeset vidhya:014e-data-retention-policy
CREATE TABLE IF NOT EXISTS data_retention_policies (
    school_id           VARCHAR(64) PRIMARY KEY REFERENCES schools (id) ON DELETE CASCADE,
    attendance_years    INT         NOT NULL DEFAULT 7,
    exam_results_years  INT         NOT NULL DEFAULT 7,
    audit_log_years     INT         NOT NULL DEFAULT 3,
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
