--liquibase formatted sql

--changeset vidhya:020a-classes-grade-level
-- A class row is one division of a standard: name "2", section "B" is 2-B.
-- grade_level orders standards numerically (Nursery -3, LKG -2, UKG -1,
-- then 1..12), so "10" no longer sorts before "2". NULL for names that are
-- not a known standard.
ALTER TABLE classes ADD COLUMN IF NOT EXISTS grade_level SMALLINT;
UPDATE classes SET grade_level = CAST(name AS SMALLINT) WHERE name ~ '^[0-9]{1,2}$';
UPDATE classes SET grade_level = -3 WHERE upper(name) IN ('NURSERY', 'PRE-NURSERY', 'PREP');
UPDATE classes SET grade_level = -2 WHERE upper(name) = 'LKG';
UPDATE classes SET grade_level = -1 WHERE upper(name) = 'UKG';
ALTER TABLE classes ADD CONSTRAINT ck_classes_grade_level CHECK (grade_level BETWEEN -5 AND 20);
CREATE INDEX IF NOT EXISTS ix_classes_school_year_grade ON classes (school_id, academic_year, grade_level, section);
--rollback DROP INDEX IF EXISTS ix_classes_school_year_grade;
--rollback ALTER TABLE classes DROP CONSTRAINT IF EXISTS ck_classes_grade_level;
--rollback ALTER TABLE classes DROP COLUMN IF EXISTS grade_level;
