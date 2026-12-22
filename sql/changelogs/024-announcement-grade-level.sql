--liquibase formatted sql

--changeset vidhya:024a-announcements-grade-level
-- An announcement can address a whole standard ("all of class 6"): every
-- division with that grade_level, including divisions opened later. A row
-- names a division or a standard, never both; neither means the whole school.
ALTER TABLE announcements ADD COLUMN IF NOT EXISTS grade_level INTEGER NULL;
ALTER TABLE announcements ADD CONSTRAINT announcements_grade_level_check
    CHECK (grade_level IS NULL OR (grade_level BETWEEN -3 AND 12 AND grade_level <> 0));
ALTER TABLE announcements ADD CONSTRAINT announcements_one_audience_check
    CHECK (class_id IS NULL OR grade_level IS NULL);
CREATE INDEX IF NOT EXISTS ix_announcements_school_grade ON announcements (school_id, grade_level) WHERE grade_level IS NOT NULL;
--rollback DROP INDEX IF EXISTS ix_announcements_school_grade;
--rollback ALTER TABLE announcements DROP CONSTRAINT IF EXISTS announcements_one_audience_check;
--rollback ALTER TABLE announcements DROP CONSTRAINT IF EXISTS announcements_grade_level_check;
--rollback ALTER TABLE announcements DROP COLUMN IF EXISTS grade_level;
