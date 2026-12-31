--liquibase formatted sql
-- Teacher designations.
--
-- Why: the organisation chart shows the vice principal under the
-- principal. A vice principal is a TEACHER with a title: the designation
-- changes how the person is shown, never what they may do. Only ADMIN and
-- PRINCIPAL set it (the teacher update route).

--changeset vidhya:035a-teacher-designation
ALTER TABLE teachers ADD COLUMN designation VARCHAR(20) NOT NULL DEFAULT 'TEACHER';
ALTER TABLE teachers ADD CONSTRAINT ck_teacher_designation CHECK (designation IN ('TEACHER', 'VICE_PRINCIPAL'));
--rollback ALTER TABLE teachers DROP CONSTRAINT IF EXISTS ck_teacher_designation;
--rollback ALTER TABLE teachers DROP COLUMN IF EXISTS designation;
