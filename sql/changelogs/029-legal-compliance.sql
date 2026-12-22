--liquibase formatted sql
-- Closes the gaps in docs/architecture/legal-compliance.md (DPDP Act 2023,
-- IT Act / CERT-In, POCSO, RPwD, RTE, Delhi fee law). See DATA-10..DATA-13.

--changeset vidhya:029a-settings-privacy-contacts
-- Grievance officer every family can reach (DPDP s.8(9), Rule 14; SPDI Rule
-- 5(9)); minority institutions, to whom the RTE 25% quota does not apply
-- (Art. 30, Pramati 2014); the designated child-protection officer (POCSO,
-- NCPCR school safety manual).
ALTER TABLE school_settings ADD COLUMN IF NOT EXISTS minority_institution BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE school_settings ADD COLUMN IF NOT EXISTS grievance_officer_name VARCHAR(100) NOT NULL DEFAULT '';
ALTER TABLE school_settings ADD COLUMN IF NOT EXISTS grievance_officer_email VARCHAR(254) NOT NULL DEFAULT '';
ALTER TABLE school_settings ADD COLUMN IF NOT EXISTS grievance_officer_phone VARCHAR(20) NOT NULL DEFAULT '';
ALTER TABLE school_settings ADD COLUMN IF NOT EXISTS child_protection_officer_id VARCHAR(64) REFERENCES users (id) ON DELETE SET NULL;
--rollback ALTER TABLE school_settings DROP COLUMN IF EXISTS child_protection_officer_id;
--rollback ALTER TABLE school_settings DROP COLUMN IF EXISTS grievance_officer_phone;
--rollback ALTER TABLE school_settings DROP COLUMN IF EXISTS grievance_officer_email;
--rollback ALTER TABLE school_settings DROP COLUMN IF EXISTS grievance_officer_name;
--rollback ALTER TABLE school_settings DROP COLUMN IF EXISTS minority_institution;

--changeset vidhya:029b-privacy-notices
-- The privacy notice families see before data is collected (DPDP s.5,
-- Rule 3). Versions are never edited: a change publishes a new version, and
-- every consent records the version the parent saw. One row per language.
CREATE TABLE IF NOT EXISTS privacy_notices (
    id           VARCHAR(64)  PRIMARY KEY,
    school_id    VARCHAR(64)  NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    version      INTEGER      NOT NULL,
    language     VARCHAR(5)   NOT NULL,
    title        VARCHAR(200) NOT NULL,
    body         TEXT         NOT NULL,
    published_by VARCHAR(64)  REFERENCES users (id) ON DELETE SET NULL,
    published_at TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    CONSTRAINT ck_privacy_notices_version CHECK (version > 0),
    CONSTRAINT uq_privacy_notices_version_lang UNIQUE (school_id, version, language)
);
--rollback DROP TABLE IF EXISTS privacy_notices;

--changeset vidhya:029c-consent-provenance
-- How each consent was given (DPDP s.6, s.9 + Rule 10): on paper at the
-- office or by the parent online, under which notice version, and how the
-- parent was known to be the parent. consent_history keeps every grant and
-- withdrawal; consent_records keeps only the current state.
ALTER TABLE consent_records ADD COLUMN IF NOT EXISTS notice_version INTEGER;
ALTER TABLE consent_records ADD COLUMN IF NOT EXISTS method VARCHAR(20) NOT NULL DEFAULT 'OFFICE';
ALTER TABLE consent_records ADD COLUMN IF NOT EXISTS verification VARCHAR(40) NOT NULL DEFAULT '';
ALTER TABLE consent_records ADD CONSTRAINT ck_consent_records_method CHECK (method IN ('OFFICE', 'PARENT_ONLINE'));
CREATE TABLE IF NOT EXISTS consent_history (
    id              VARCHAR(64) PRIMARY KEY,
    school_id       VARCHAR(64) NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    student_user_id VARCHAR(64) NOT NULL,
    consent_type    VARCHAR(50) NOT NULL,
    granted         BOOLEAN     NOT NULL,
    notice_version  INTEGER,
    method          VARCHAR(20) NOT NULL,
    verification    VARCHAR(40) NOT NULL DEFAULT '',
    actor_id        VARCHAR(64) REFERENCES users (id) ON DELETE SET NULL,
    actor_role      VARCHAR(20) NOT NULL DEFAULT '',
    recorded_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT fk_consent_history_student FOREIGN KEY (student_user_id, school_id) REFERENCES students (user_id, school_id) ON DELETE CASCADE,
    CONSTRAINT ck_consent_history_method CHECK (method IN ('OFFICE', 'PARENT_ONLINE'))
);
CREATE INDEX IF NOT EXISTS ix_consent_history_student ON consent_history (student_user_id, recorded_at DESC);
--rollback DROP TABLE IF EXISTS consent_history;
--rollback ALTER TABLE consent_records DROP CONSTRAINT IF EXISTS ck_consent_records_method;
--rollback ALTER TABLE consent_records DROP COLUMN IF EXISTS verification;
--rollback ALTER TABLE consent_records DROP COLUMN IF EXISTS method;
--rollback ALTER TABLE consent_records DROP COLUMN IF EXISTS notice_version;

--changeset vidhya:029d-data-requests
-- Grievances and data-rights requests (DPDP s.11-14, Rule 14): access,
-- correction, erasure, nomination, or a complaint. due_on is 90 days after
-- the request; the office sees what is open and what is late.
CREATE TABLE IF NOT EXISTS data_requests (
    id              VARCHAR(64)   PRIMARY KEY,
    school_id       VARCHAR(64)   NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    requester_id    VARCHAR(64)   REFERENCES users (id) ON DELETE SET NULL,
    requester_role  VARCHAR(20)   NOT NULL,
    subject_user_id VARCHAR(64)   NOT NULL,
    request_type    VARCHAR(20)   NOT NULL,
    details         VARCHAR(2000) NOT NULL DEFAULT '',
    status          VARCHAR(20)   NOT NULL DEFAULT 'OPEN',
    due_on          DATE          NOT NULL,
    created_at      TIMESTAMPTZ   NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ   NOT NULL DEFAULT NOW(),
    resolved_at     TIMESTAMPTZ,
    resolved_by     VARCHAR(64)   REFERENCES users (id) ON DELETE SET NULL,
    resolution      VARCHAR(2000) NOT NULL DEFAULT '',
    CONSTRAINT fk_data_requests_subject FOREIGN KEY (subject_user_id, school_id) REFERENCES users (id, school_id) ON DELETE CASCADE,
    CONSTRAINT ck_data_requests_type CHECK (request_type IN ('GRIEVANCE', 'ACCESS', 'CORRECTION', 'ERASURE', 'NOMINATION')),
    CONSTRAINT ck_data_requests_status CHECK (status IN ('OPEN', 'IN_PROGRESS', 'RESOLVED', 'REJECTED')),
    CONSTRAINT ck_data_requests_closed CHECK ((status IN ('RESOLVED', 'REJECTED')) = (resolved_at IS NOT NULL))
);
CREATE INDEX IF NOT EXISTS ix_data_requests_open ON data_requests (school_id, due_on) WHERE status IN ('OPEN', 'IN_PROGRESS');
CREATE INDEX IF NOT EXISTS ix_data_requests_requester ON data_requests (requester_id, created_at DESC);
--rollback DROP TABLE IF EXISTS data_requests;

--changeset vidhya:029e-security-incidents
-- Personal data breaches and cyber incidents: CERT-In within 6 hours of
-- detection (CERT-In Directions 2022), the Data Protection Board within 72
-- hours, every affected family without delay (DPDP s.8(6), Rule 7).
CREATE TABLE IF NOT EXISTS security_incidents (
    id                   VARCHAR(64)   PRIMARY KEY,
    school_id            VARCHAR(64)   NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    title                VARCHAR(200)  NOT NULL,
    description          VARCHAR(4000) NOT NULL DEFAULT '',
    severity             VARCHAR(10)   NOT NULL,
    data_categories      VARCHAR(300)  NOT NULL DEFAULT '',
    status               VARCHAR(12)   NOT NULL DEFAULT 'OPEN',
    detected_at          TIMESTAMPTZ   NOT NULL,
    cert_in_reported_at  TIMESTAMPTZ,
    cert_in_reference    VARCHAR(100)  NOT NULL DEFAULT '',
    board_reported_at    TIMESTAMPTZ,
    board_reference      VARCHAR(100)  NOT NULL DEFAULT '',
    families_notified_at TIMESTAMPTZ,
    created_by           VARCHAR(64)   REFERENCES users (id) ON DELETE SET NULL,
    created_at           TIMESTAMPTZ   NOT NULL DEFAULT NOW(),
    updated_at           TIMESTAMPTZ   NOT NULL DEFAULT NOW(),
    closed_at            TIMESTAMPTZ,
    CONSTRAINT uq_security_incidents_id_school UNIQUE (id, school_id),
    CONSTRAINT ck_security_incidents_severity CHECK (severity IN ('LOW', 'MEDIUM', 'HIGH', 'CRITICAL')),
    CONSTRAINT ck_security_incidents_status CHECK (status IN ('OPEN', 'CONTAINED', 'CLOSED'))
);
CREATE INDEX IF NOT EXISTS ix_security_incidents_school ON security_incidents (school_id, detected_at DESC);
-- Which students' families were told, and when (proof of notice).
CREATE TABLE IF NOT EXISTS security_incident_students (
    incident_id     VARCHAR(64) NOT NULL,
    school_id       VARCHAR(64) NOT NULL,
    student_user_id VARCHAR(64) NOT NULL,
    notified_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    recipients      INTEGER     NOT NULL DEFAULT 0,
    PRIMARY KEY (incident_id, student_user_id),
    CONSTRAINT fk_incident_students_incident FOREIGN KEY (incident_id, school_id) REFERENCES security_incidents (id, school_id) ON DELETE CASCADE,
    CONSTRAINT fk_incident_students_student FOREIGN KEY (student_user_id, school_id) REFERENCES students (user_id, school_id) ON DELETE CASCADE
);
--rollback DROP TABLE IF EXISTS security_incident_students;
--rollback DROP TABLE IF EXISTS security_incidents;

--changeset vidhya:029f-audit-seals
-- Tamper evidence for the audit log (Bharatiya Sakshya Adhiniyam 2023 s.63,
-- DPDP Rule 6). Each UTC day of each school's audit rows is hashed, and each
-- day's hash is chained to the previous day's, so a changed, added or
-- deleted row breaks the chain. scope is the school id, or '' for platform
-- rows. The audit log is history: it must not change when a user or a
-- school is deleted, so its foreign keys go.
ALTER TABLE audit_logs DROP CONSTRAINT IF EXISTS audit_logs_school_id_fkey;
ALTER TABLE audit_logs DROP CONSTRAINT IF EXISTS audit_logs_actor_id_fkey;
CREATE TABLE IF NOT EXISTS audit_seals (
    scope      VARCHAR(64) NOT NULL,
    day        DATE        NOT NULL,
    row_count  INTEGER     NOT NULL,
    day_hash   VARCHAR(64) NOT NULL,
    chain_hash VARCHAR(64) NOT NULL,
    sealed_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    purged     BOOLEAN     NOT NULL DEFAULT FALSE,
    PRIMARY KEY (scope, day)
);
--rollback DROP TABLE IF EXISTS audit_seals;
--rollback ALTER TABLE audit_logs ADD CONSTRAINT audit_logs_actor_id_fkey FOREIGN KEY (actor_id) REFERENCES users (id) ON DELETE SET NULL NOT VALID;
--rollback ALTER TABLE audit_logs ADD CONSTRAINT audit_logs_school_id_fkey FOREIGN KEY (school_id) REFERENCES schools (id) ON DELETE SET NULL NOT VALID;

--changeset vidhya:029g-fee-approvals
-- Delhi School Education (Transparency in Fixation and Regulation of Fees)
-- Act 2025: fees are approved by the school-level fee committee and may not
-- be raised without approval. Once a year's fees are approved they are
-- locked; only ADMIN can unlock, with a reason.
ALTER TABLE academic_years ADD CONSTRAINT uq_academic_years_id_school UNIQUE (id, school_id);
CREATE TABLE IF NOT EXISTS fee_approvals (
    academic_year_id VARCHAR(64)  PRIMARY KEY,
    school_id        VARCHAR(64)  NOT NULL,
    approved_on      DATE         NOT NULL,
    approved_by      VARCHAR(200) NOT NULL,
    reference        VARCHAR(200) NOT NULL DEFAULT '',
    locked           BOOLEAN      NOT NULL DEFAULT TRUE,
    recorded_by      VARCHAR(64)  REFERENCES users (id) ON DELETE SET NULL,
    recorded_at      TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    unlocked_by      VARCHAR(64)  REFERENCES users (id) ON DELETE SET NULL,
    unlocked_at      TIMESTAMPTZ,
    unlock_reason    VARCHAR(500) NOT NULL DEFAULT '',
    CONSTRAINT fk_fee_approvals_year FOREIGN KEY (academic_year_id, school_id) REFERENCES academic_years (id, school_id) ON DELETE CASCADE
);
--rollback DROP TABLE IF EXISTS fee_approvals;
--rollback ALTER TABLE academic_years DROP CONSTRAINT IF EXISTS uq_academic_years_id_school;

--changeset vidhya:029h-child-protection-concerns
-- Child-protection concerns (POCSO Act 2012 s.19-21; NCPCR school safety
-- manual). The account of what happened and the police reference are
-- encrypted like medical details (DATA-08); only ADMIN, PRINCIPAL and the
-- school's designated child-protection officer read them (POCSO s.23: the
-- child's identity is never disclosed further). Kept when a student's other
-- data is erased: a case can outlast the one-year retention.
CREATE TABLE IF NOT EXISTS child_protection_concerns (
    id                   VARCHAR(64) PRIMARY KEY,
    school_id            VARCHAR(64) NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    student_user_id      VARCHAR(64) NOT NULL,
    reported_by          VARCHAR(64) REFERENCES users (id) ON DELETE SET NULL,
    reported_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    description_enc      TEXT        NOT NULL,
    status               VARCHAR(12) NOT NULL DEFAULT 'OPEN',
    police_reported_at   TIMESTAMPTZ,
    police_reference_enc TEXT,
    closed_at            TIMESTAMPTZ,
    closure_note_enc     TEXT,
    updated_by           VARCHAR(64) REFERENCES users (id) ON DELETE SET NULL,
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT fk_cp_concerns_student FOREIGN KEY (student_user_id, school_id) REFERENCES students (user_id, school_id) ON DELETE CASCADE,
    CONSTRAINT ck_cp_concerns_status CHECK (status IN ('OPEN', 'REPORTED', 'CLOSED'))
);
CREATE INDEX IF NOT EXISTS ix_cp_concerns_school ON child_protection_concerns (school_id, status, reported_at DESC);
--rollback DROP TABLE IF EXISTS child_protection_concerns;

--changeset vidhya:029i-verification-proof-accommodations
-- Police verification of staff (NCPCR / Delhi DoE safety directions); the
-- document that proved a student's date of birth (RTE s.14 and its rules:
-- none may be demanded as a condition of admission); disability
-- accommodations every teacher of the child needs (RPwD Act 2016 s.16),
-- encrypted like the other medical details.
ALTER TABLE users ADD COLUMN IF NOT EXISTS police_verified_on DATE;
ALTER TABLE users ADD COLUMN IF NOT EXISTS police_verification_ref VARCHAR(100) NOT NULL DEFAULT '';
ALTER TABLE students ADD COLUMN IF NOT EXISTS dob_proof VARCHAR(30) NOT NULL DEFAULT '';
ALTER TABLE students ADD CONSTRAINT ck_students_dob_proof CHECK (dob_proof IN ('', 'BIRTH_CERTIFICATE',
    'HOSPITAL_RECORD', 'ANGANWADI_RECORD', 'PARENT_DECLARATION', 'OTHER'));
ALTER TABLE student_sensitive_profiles ADD COLUMN IF NOT EXISTS accommodations_enc TEXT;
--rollback ALTER TABLE student_sensitive_profiles DROP COLUMN IF EXISTS accommodations_enc;
--rollback ALTER TABLE students DROP CONSTRAINT IF EXISTS ck_students_dob_proof;
--rollback ALTER TABLE students DROP COLUMN IF EXISTS dob_proof;
--rollback ALTER TABLE users DROP COLUMN IF EXISTS police_verification_ref;
--rollback ALTER TABLE users DROP COLUMN IF EXISTS police_verified_on;
