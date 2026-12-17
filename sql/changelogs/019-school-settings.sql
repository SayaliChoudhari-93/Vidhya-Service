--liquibase formatted sql

--changeset vidhya:019a-school-settings
-- One row per school: modules the school has switched off and the
-- thresholds used by its daily alerts. A school without a row uses the
-- defaults below.
CREATE TABLE IF NOT EXISTS school_settings (
    school_id              VARCHAR(64)  PRIMARY KEY REFERENCES schools (id) ON DELETE CASCADE,
    disabled_modules       VARCHAR(300) NOT NULL DEFAULT '',
    attendance_min_percent INTEGER      NOT NULL DEFAULT 75,
    absence_alert_days     INTEGER      NOT NULL DEFAULT 3,
    board                  VARCHAR(40)  NOT NULL DEFAULT '',
    affiliation_no         VARCHAR(40)  NOT NULL DEFAULT '',
    updated_by             VARCHAR(64)  REFERENCES users (id) ON DELETE SET NULL,
    updated_at             TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    CONSTRAINT ck_school_settings_min_percent CHECK (attendance_min_percent BETWEEN 0 AND 100),
    CONSTRAINT ck_school_settings_absence_days CHECK (absence_alert_days BETWEEN 1 AND 30)
);
