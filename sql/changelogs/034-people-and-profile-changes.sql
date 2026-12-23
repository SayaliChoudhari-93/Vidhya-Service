--liquibase formatted sql
-- Profile change requests.
--
-- Why: families move house and change phone numbers. A user asks for the
-- change; the office approves it before it lands, so a typo or someone
-- else's change never reaches the record unseen. Only the phone number
-- (any user) and a student's address (the student or a parent of the
-- student) can be requested this way.

--changeset vidhya:034a-profile-change-requests
CREATE TABLE IF NOT EXISTS profile_change_requests (
    id              VARCHAR(64) PRIMARY KEY,
    school_id       VARCHAR(64) NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    requested_by    VARCHAR(64) NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    subject_user_id VARCHAR(64) NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    field           VARCHAR(12) NOT NULL,
    old_value       VARCHAR(500) NOT NULL DEFAULT '',
    new_value       VARCHAR(500) NOT NULL,
    note            VARCHAR(400) NOT NULL DEFAULT '',
    status          VARCHAR(12) NOT NULL DEFAULT 'PENDING',
    reviewed_by     VARCHAR(64) REFERENCES users (id) ON DELETE SET NULL,
    reviewed_at     TIMESTAMPTZ,
    review_note     VARCHAR(400) NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT ck_profile_change_field CHECK (field IN ('PHONE', 'ADDRESS')),
    CONSTRAINT ck_profile_change_status CHECK (status IN ('PENDING', 'APPROVED', 'REJECTED'))
);
CREATE INDEX IF NOT EXISTS ix_profile_changes_school ON profile_change_requests (school_id, status, created_at DESC);
CREATE INDEX IF NOT EXISTS ix_profile_changes_requester ON profile_change_requests (requested_by, created_at DESC);
--rollback DROP TABLE IF EXISTS profile_change_requests;
