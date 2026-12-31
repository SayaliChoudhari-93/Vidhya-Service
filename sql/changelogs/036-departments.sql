--liquibase formatted sql
-- Subject expertise and heads of department.
--
-- Why: a teacher is expert in one or more subjects (Sunil: English and
-- Mathematics). Only an expert may be given a subject in a division or a
-- timetable period. Each subject (department) has at most one head of
-- department (HOD), appointed by the principal from its experts. The HOD
-- sees the department's teachers, their attendance and leave, and approves
-- that leave; never another department's.

--changeset vidhya:036a-teacher-subjects
CREATE TABLE IF NOT EXISTS teacher_subjects (
    teacher_user_id VARCHAR(64) NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    subject_id      VARCHAR(64) NOT NULL REFERENCES subjects (id) ON DELETE CASCADE,
    school_id       VARCHAR(64) NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (teacher_user_id, subject_id),
    CONSTRAINT fk_teacher_subjects_teacher_school FOREIGN KEY (teacher_user_id, school_id) REFERENCES users (id, school_id),
    CONSTRAINT fk_teacher_subjects_subject_school FOREIGN KEY (subject_id, school_id) REFERENCES subjects (id, school_id)
);
CREATE INDEX IF NOT EXISTS ix_teacher_subjects_subject ON teacher_subjects (subject_id);
--rollback DROP TABLE IF EXISTS teacher_subjects;

--changeset vidhya:036b-teacher-subjects-backfill
-- Teachers already teaching a subject are its experts, so nothing that
-- works today is refused tomorrow.
INSERT INTO teacher_subjects (teacher_user_id, subject_id, school_id)
SELECT DISTINCT cs.teacher_id, cs.subject_id, s.school_id
FROM class_subjects cs JOIN subjects s ON s.id = cs.subject_id JOIN users u ON u.id = cs.teacher_id
WHERE cs.teacher_id IS NOT NULL AND u.school_id = s.school_id
ON CONFLICT DO NOTHING;
INSERT INTO teacher_subjects (teacher_user_id, subject_id, school_id)
SELECT DISTINCT ts.teacher_id, ts.subject_id, ts.school_id
FROM timetable_slots ts JOIN users u ON u.id = ts.teacher_id JOIN subjects s ON s.id = ts.subject_id
WHERE ts.teacher_id IS NOT NULL AND u.school_id = ts.school_id AND s.school_id = ts.school_id
ON CONFLICT DO NOTHING;
--rollback DELETE FROM teacher_subjects;

--changeset vidhya:036c-subject-hod
ALTER TABLE subjects ADD COLUMN hod_teacher_id VARCHAR(64) REFERENCES users (id) ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS ix_subjects_hod ON subjects (hod_teacher_id);
--rollback DROP INDEX IF EXISTS ix_subjects_hod;
--rollback ALTER TABLE subjects DROP COLUMN IF EXISTS hod_teacher_id;
