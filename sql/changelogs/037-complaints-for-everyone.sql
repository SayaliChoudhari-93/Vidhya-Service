--liquibase formatted sql
-- The complaint box is open to everyone at the school.
--
-- Why: a teacher, an accountant or any member of staff may also need to
-- complain, confidentially: about another teacher, a student, a parent or
-- anyone else. A complaint may now name the person it is about
-- (about_user_id), and need not concern a child (student_user_id is
-- optional for staff filers). Readers are unchanged in spirit: the filer,
-- the principal (never for a complaint about the principal), trustees and
-- the platform admin (read only). The person a complaint is about never
-- sees it.

--changeset vidhya:037a-complaints-about-anyone
ALTER TABLE complaints ALTER COLUMN student_user_id DROP NOT NULL;
ALTER TABLE complaints ADD COLUMN IF NOT EXISTS about_user_id VARCHAR(64);
ALTER TABLE complaints ADD CONSTRAINT fk_complaints_about_school FOREIGN KEY (about_user_id, school_id) REFERENCES users (id, school_id);
CREATE INDEX IF NOT EXISTS ix_complaints_about ON complaints (about_user_id);
ALTER TABLE complaints DROP CONSTRAINT IF EXISTS ck_complaints_filer_role;
ALTER TABLE complaints ADD CONSTRAINT ck_complaints_filer_role CHECK (filer_role IN ('STUDENT', 'PARENT', 'TEACHER', 'ACCOUNTANT', 'STAFF'));
ALTER TABLE complaints DROP CONSTRAINT IF EXISTS ck_complaints_category;
ALTER TABLE complaints ADD CONSTRAINT ck_complaints_category CHECK (category IN ('PHYSICAL_ABUSE', 'MENTAL_ABUSE', 'SEXUAL_ABUSE', 'BULLYING', 'HARASSMENT', 'MISCONDUCT', 'OTHER'));
-- A student or a parent always files about a child; staff name a child,
-- a person, or neither (the account says who).
ALTER TABLE complaints ADD CONSTRAINT ck_complaints_child_for_families CHECK (filer_role NOT IN ('STUDENT', 'PARENT') OR student_user_id IS NOT NULL);
--rollback DELETE FROM complaints WHERE filer_role NOT IN ('STUDENT', 'PARENT') OR student_user_id IS NULL OR category IN ('HARASSMENT', 'MISCONDUCT');
--rollback ALTER TABLE complaints DROP CONSTRAINT IF EXISTS ck_complaints_child_for_families;
--rollback ALTER TABLE complaints DROP CONSTRAINT IF EXISTS ck_complaints_category;
--rollback ALTER TABLE complaints ADD CONSTRAINT ck_complaints_category CHECK (category IN ('PHYSICAL_ABUSE', 'MENTAL_ABUSE', 'SEXUAL_ABUSE', 'BULLYING', 'OTHER'));
--rollback ALTER TABLE complaints DROP CONSTRAINT IF EXISTS ck_complaints_filer_role;
--rollback ALTER TABLE complaints ADD CONSTRAINT ck_complaints_filer_role CHECK (filer_role IN ('STUDENT', 'PARENT'));
--rollback DROP INDEX IF EXISTS ix_complaints_about;
--rollback ALTER TABLE complaints DROP CONSTRAINT IF EXISTS fk_complaints_about_school;
--rollback ALTER TABLE complaints DROP COLUMN IF EXISTS about_user_id;
--rollback ALTER TABLE complaints ALTER COLUMN student_user_id SET NOT NULL;
