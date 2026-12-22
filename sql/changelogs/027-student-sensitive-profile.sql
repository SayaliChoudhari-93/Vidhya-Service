--liquibase formatted sql

--changeset vidhya:027-student-sensitive-profiles
-- Aadhaar, social category / RTE admission and medical details of a student
-- (docs/architecture/sensitive-data.md, DATA-08). Every *_enc column holds
-- AES-256-GCM ciphertext (base64 nonce||ciphertext) under PII_ENCRYPTION_KEY,
-- bound to the student and the column, so a database dump or a backup shows
-- no readable value. Only two derived values are stored in the clear:
--   aadhaar_last4: for the masked display XXXX-XXXX-1234;
--   aadhaar_hash:  HMAC-SHA256 of the number under a key derived from
--                  PII_ENCRYPTION_KEY, to refuse the same Aadhaar twice in a
--                  school without decrypting every row.
CREATE TABLE IF NOT EXISTS student_sensitive_profiles (
    student_user_id          VARCHAR(64)  PRIMARY KEY,
    school_id                VARCHAR(64)  NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    aadhaar_enc              TEXT,
    aadhaar_last4            VARCHAR(4),
    aadhaar_hash             VARCHAR(64),
    category_enc             TEXT,
    allergies_enc            TEXT,
    emergency_conditions_enc TEXT,
    medical_notes_enc        TEXT,
    updated_by               VARCHAR(64)  REFERENCES users (id) ON DELETE SET NULL,
    created_at               TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at               TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    CONSTRAINT fk_student_sensitive_student FOREIGN KEY (student_user_id, school_id)
        REFERENCES students (user_id, school_id) ON DELETE CASCADE,
    CONSTRAINT ck_student_sensitive_aadhaar CHECK (
        (aadhaar_enc IS NULL AND aadhaar_last4 IS NULL AND aadhaar_hash IS NULL)
        OR (aadhaar_enc IS NOT NULL AND aadhaar_last4 ~ '^[0-9]{4}$' AND length(aadhaar_hash) = 64))
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_student_sensitive_aadhaar
    ON student_sensitive_profiles (school_id, aadhaar_hash) WHERE aadhaar_hash IS NOT NULL;
CREATE INDEX IF NOT EXISTS ix_student_sensitive_school ON student_sensitive_profiles (school_id);
--rollback DROP TABLE IF EXISTS student_sensitive_profiles;
