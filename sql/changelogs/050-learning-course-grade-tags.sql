--liquibase formatted sql
-- Learning: a course for one or more standards.
--
-- Why: a course (for example a Premium Pro course for Class 5, 6 and 7) can
-- be tagged with several standards. grade_tags lists them as ",5,6,7,";
-- grade_level stays the lowest of them, and decides who sees the course: a
-- student of that standard or any higher one. No tags: every standard.

--changeset vidhya:050a-course-grade-tags
ALTER TABLE learning_courses ADD COLUMN IF NOT EXISTS grade_tags VARCHAR(80);
UPDATE learning_courses SET grade_tags = ',' || grade_level || ',' WHERE grade_level IS NOT NULL AND grade_tags IS NULL;
ALTER TABLE learning_courses ADD CONSTRAINT ck_course_grade_tags
    CHECK ((grade_tags IS NULL AND grade_level IS NULL)
        OR (grade_tags ~ '^,(-?[0-9]{1,2},)+$' AND grade_level IS NOT NULL
            AND position(',' || grade_level || ',' IN grade_tags) > 0));
CREATE INDEX IF NOT EXISTS ix_learning_courses_grade_tags ON learning_courses (grade_tags);
--rollback DROP INDEX IF EXISTS ix_learning_courses_grade_tags;
--rollback ALTER TABLE learning_courses DROP CONSTRAINT IF EXISTS ck_course_grade_tags;
--rollback ALTER TABLE learning_courses DROP COLUMN IF EXISTS grade_tags;
