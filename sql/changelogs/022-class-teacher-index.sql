--liquibase formatted sql

--changeset vidhya:022a-classes-class-teacher-idx
-- Every teacher request now resolves the teacher's divisions
-- (class_teacher_id = ? UNION class_subjects.teacher_id = ?); class_subjects
-- already has an index on teacher_id, classes did not.
CREATE INDEX IF NOT EXISTS ix_classes_class_teacher_id ON classes (class_teacher_id) WHERE class_teacher_id IS NOT NULL;
--rollback DROP INDEX IF EXISTS ix_classes_class_teacher_id;
