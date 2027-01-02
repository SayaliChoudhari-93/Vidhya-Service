--liquibase formatted sql
-- Learning: a subject for the platform's courses.
--
-- Why: a student filters courses by standard, then by subject, for every
-- kind of course. A school's course has one of the school's subjects; a
-- platform course (For everyone, Premium, Premium Pro) reaches every
-- school, whose subjects are their own, so it carries a subject name
-- (English, Mathematics…) that the filter matches by name.
-- (Who sees which standard changes in code only: a student now sees the
-- courses of their own standard and every standard below it.)

--changeset vidhya:049a-platform-course-subject
ALTER TABLE learning_courses ADD COLUMN IF NOT EXISTS subject_name VARCHAR(60);
ALTER TABLE learning_courses ADD CONSTRAINT ck_course_subject_name
    CHECK (subject_name IS NULL OR (school_id IS NULL AND length(trim(subject_name)) BETWEEN 2 AND 60));
--rollback ALTER TABLE learning_courses DROP CONSTRAINT IF EXISTS ck_course_subject_name;
--rollback ALTER TABLE learning_courses DROP COLUMN IF EXISTS subject_name;
