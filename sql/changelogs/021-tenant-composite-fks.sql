--liquibase formatted sql

-- Tenant integrity enforced by the database, not only by the app: a row that
-- names a class, student, subject, teacher or fee item must name one of the
-- SAME school. Each composite foreign key (col, school_id) sits alongside the
-- existing single-column key, which keeps its ON DELETE action; the
-- composite key is NO ACTION, checked at the end of the statement, so
-- CASCADE / SET NULL behaviour is unchanged.
--
-- Keys are added NOT VALID (no table scan, short lock) and validated in the
-- last changeset. If validation fails, existing data links two schools:
-- docs/operations/database-changes.md has the queries that find the rows.

--changeset vidhya:021-uq_classes_id_school
ALTER TABLE classes ADD CONSTRAINT uq_classes_id_school UNIQUE (id, school_id);
--rollback ALTER TABLE classes DROP CONSTRAINT IF EXISTS uq_classes_id_school;

--changeset vidhya:021-uq_students_user_school
ALTER TABLE students ADD CONSTRAINT uq_students_user_school UNIQUE (user_id, school_id);
--rollback ALTER TABLE students DROP CONSTRAINT IF EXISTS uq_students_user_school;

--changeset vidhya:021-uq_subjects_id_school
ALTER TABLE subjects ADD CONSTRAINT uq_subjects_id_school UNIQUE (id, school_id);
--rollback ALTER TABLE subjects DROP CONSTRAINT IF EXISTS uq_subjects_id_school;

--changeset vidhya:021-uq_users_id_school
ALTER TABLE users ADD CONSTRAINT uq_users_id_school UNIQUE (id, school_id);
--rollback ALTER TABLE users DROP CONSTRAINT IF EXISTS uq_users_id_school;

--changeset vidhya:021-uq_fee_items_id_school
ALTER TABLE fee_items ADD CONSTRAINT uq_fee_items_id_school UNIQUE (id, school_id);
--rollback ALTER TABLE fee_items DROP CONSTRAINT IF EXISTS uq_fee_items_id_school;

--changeset vidhya:021-fk_students_class_id_school
ALTER TABLE students ADD CONSTRAINT fk_students_class_id_school FOREIGN KEY (class_id, school_id) REFERENCES classes (id, school_id) NOT VALID;
--rollback ALTER TABLE students DROP CONSTRAINT IF EXISTS fk_students_class_id_school;

--changeset vidhya:021-fk_students_user_id_school
ALTER TABLE students ADD CONSTRAINT fk_students_user_id_school FOREIGN KEY (user_id, school_id) REFERENCES users (id, school_id) NOT VALID;
--rollback ALTER TABLE students DROP CONSTRAINT IF EXISTS fk_students_user_id_school;

--changeset vidhya:021-fk_classes_class_teacher_id_school
ALTER TABLE classes ADD CONSTRAINT fk_classes_class_teacher_id_school FOREIGN KEY (class_teacher_id, school_id) REFERENCES users (id, school_id) NOT VALID;
--rollback ALTER TABLE classes DROP CONSTRAINT IF EXISTS fk_classes_class_teacher_id_school;

--changeset vidhya:021-fk_teachers_user_id_school
ALTER TABLE teachers ADD CONSTRAINT fk_teachers_user_id_school FOREIGN KEY (user_id, school_id) REFERENCES users (id, school_id) NOT VALID;
--rollback ALTER TABLE teachers DROP CONSTRAINT IF EXISTS fk_teachers_user_id_school;

--changeset vidhya:021-fk_attendance_class_id_school
ALTER TABLE attendance ADD CONSTRAINT fk_attendance_class_id_school FOREIGN KEY (class_id, school_id) REFERENCES classes (id, school_id) NOT VALID;
--rollback ALTER TABLE attendance DROP CONSTRAINT IF EXISTS fk_attendance_class_id_school;

--changeset vidhya:021-fk_attendance_student_id_school
ALTER TABLE attendance ADD CONSTRAINT fk_attendance_student_id_school FOREIGN KEY (student_id, school_id) REFERENCES students (user_id, school_id) NOT VALID;
--rollback ALTER TABLE attendance DROP CONSTRAINT IF EXISTS fk_attendance_student_id_school;

--changeset vidhya:021-fk_attendance_subject_id_school
ALTER TABLE attendance ADD CONSTRAINT fk_attendance_subject_id_school FOREIGN KEY (subject_id, school_id) REFERENCES subjects (id, school_id) NOT VALID;
--rollback ALTER TABLE attendance DROP CONSTRAINT IF EXISTS fk_attendance_subject_id_school;

--changeset vidhya:021-fk_exams_class_id_school
ALTER TABLE exams ADD CONSTRAINT fk_exams_class_id_school FOREIGN KEY (class_id, school_id) REFERENCES classes (id, school_id) NOT VALID;
--rollback ALTER TABLE exams DROP CONSTRAINT IF EXISTS fk_exams_class_id_school;

--changeset vidhya:021-fk_exams_subject_id_school
ALTER TABLE exams ADD CONSTRAINT fk_exams_subject_id_school FOREIGN KEY (subject_id, school_id) REFERENCES subjects (id, school_id) NOT VALID;
--rollback ALTER TABLE exams DROP CONSTRAINT IF EXISTS fk_exams_subject_id_school;

--changeset vidhya:021-fk_homework_class_id_school
ALTER TABLE homework ADD CONSTRAINT fk_homework_class_id_school FOREIGN KEY (class_id, school_id) REFERENCES classes (id, school_id) NOT VALID;
--rollback ALTER TABLE homework DROP CONSTRAINT IF EXISTS fk_homework_class_id_school;

--changeset vidhya:021-fk_homework_subject_id_school
ALTER TABLE homework ADD CONSTRAINT fk_homework_subject_id_school FOREIGN KEY (subject_id, school_id) REFERENCES subjects (id, school_id) NOT VALID;
--rollback ALTER TABLE homework DROP CONSTRAINT IF EXISTS fk_homework_subject_id_school;

--changeset vidhya:021-fk_announcements_class_id_school
ALTER TABLE announcements ADD CONSTRAINT fk_announcements_class_id_school FOREIGN KEY (class_id, school_id) REFERENCES classes (id, school_id) NOT VALID;
--rollback ALTER TABLE announcements DROP CONSTRAINT IF EXISTS fk_announcements_class_id_school;

--changeset vidhya:021-fk_timetable_slots_class_id_school
ALTER TABLE timetable_slots ADD CONSTRAINT fk_timetable_slots_class_id_school FOREIGN KEY (class_id, school_id) REFERENCES classes (id, school_id) NOT VALID;
--rollback ALTER TABLE timetable_slots DROP CONSTRAINT IF EXISTS fk_timetable_slots_class_id_school;

--changeset vidhya:021-fk_timetable_slots_subject_id_school
ALTER TABLE timetable_slots ADD CONSTRAINT fk_timetable_slots_subject_id_school FOREIGN KEY (subject_id, school_id) REFERENCES subjects (id, school_id) NOT VALID;
--rollback ALTER TABLE timetable_slots DROP CONSTRAINT IF EXISTS fk_timetable_slots_subject_id_school;

--changeset vidhya:021-fk_timetable_slots_teacher_id_school
ALTER TABLE timetable_slots ADD CONSTRAINT fk_timetable_slots_teacher_id_school FOREIGN KEY (teacher_id, school_id) REFERENCES users (id, school_id) NOT VALID;
--rollback ALTER TABLE timetable_slots DROP CONSTRAINT IF EXISTS fk_timetable_slots_teacher_id_school;

--changeset vidhya:021-fk_student_fees_student_user_id_school
ALTER TABLE student_fees ADD CONSTRAINT fk_student_fees_student_user_id_school FOREIGN KEY (student_user_id, school_id) REFERENCES users (id, school_id) NOT VALID;
--rollback ALTER TABLE student_fees DROP CONSTRAINT IF EXISTS fk_student_fees_student_user_id_school;

--changeset vidhya:021-fk_student_fees_fee_item_id_school
ALTER TABLE student_fees ADD CONSTRAINT fk_student_fees_fee_item_id_school FOREIGN KEY (fee_item_id, school_id) REFERENCES fee_items (id, school_id) NOT VALID;
--rollback ALTER TABLE student_fees DROP CONSTRAINT IF EXISTS fk_student_fees_fee_item_id_school;

--changeset vidhya:021-fk_leave_requests_user_id_school
ALTER TABLE leave_requests ADD CONSTRAINT fk_leave_requests_user_id_school FOREIGN KEY (user_id, school_id) REFERENCES users (id, school_id) NOT VALID;
--rollback ALTER TABLE leave_requests DROP CONSTRAINT IF EXISTS fk_leave_requests_user_id_school;

--changeset vidhya:021-validate-tenant-fks
ALTER TABLE students VALIDATE CONSTRAINT fk_students_class_id_school;
ALTER TABLE students VALIDATE CONSTRAINT fk_students_user_id_school;
ALTER TABLE classes VALIDATE CONSTRAINT fk_classes_class_teacher_id_school;
ALTER TABLE teachers VALIDATE CONSTRAINT fk_teachers_user_id_school;
ALTER TABLE attendance VALIDATE CONSTRAINT fk_attendance_class_id_school;
ALTER TABLE attendance VALIDATE CONSTRAINT fk_attendance_student_id_school;
ALTER TABLE attendance VALIDATE CONSTRAINT fk_attendance_subject_id_school;
ALTER TABLE exams VALIDATE CONSTRAINT fk_exams_class_id_school;
ALTER TABLE exams VALIDATE CONSTRAINT fk_exams_subject_id_school;
ALTER TABLE homework VALIDATE CONSTRAINT fk_homework_class_id_school;
ALTER TABLE homework VALIDATE CONSTRAINT fk_homework_subject_id_school;
ALTER TABLE announcements VALIDATE CONSTRAINT fk_announcements_class_id_school;
ALTER TABLE timetable_slots VALIDATE CONSTRAINT fk_timetable_slots_class_id_school;
ALTER TABLE timetable_slots VALIDATE CONSTRAINT fk_timetable_slots_subject_id_school;
ALTER TABLE timetable_slots VALIDATE CONSTRAINT fk_timetable_slots_teacher_id_school;
ALTER TABLE student_fees VALIDATE CONSTRAINT fk_student_fees_student_user_id_school;
ALTER TABLE student_fees VALIDATE CONSTRAINT fk_student_fees_fee_item_id_school;
ALTER TABLE leave_requests VALIDATE CONSTRAINT fk_leave_requests_user_id_school;
--rollback SELECT 1;
