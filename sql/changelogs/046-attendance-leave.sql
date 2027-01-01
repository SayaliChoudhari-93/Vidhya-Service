--liquibase formatted sql
-- Approved leave shows in the attendance register.
--
-- Why: a student asks for leave and the class teacher approves it; those
-- days should read "Leave" in the register, not "Absent", and the family
-- should not get an absence alert for them. The check on attendance.status
-- (named by Postgres when 008 created the table) gains LEAVE.

--changeset vidhya:046a-attendance-leave-status
ALTER TABLE attendance DROP CONSTRAINT IF EXISTS attendance_status_check;
ALTER TABLE attendance ADD CONSTRAINT attendance_status_check CHECK (status IN ('PRESENT', 'ABSENT', 'LATE', 'HALF_DAY', 'LEAVE'));
--rollback UPDATE attendance SET status = 'ABSENT' WHERE status = 'LEAVE';
--rollback ALTER TABLE attendance DROP CONSTRAINT IF EXISTS attendance_status_check;
--rollback ALTER TABLE attendance ADD CONSTRAINT attendance_status_check CHECK (status IN ('PRESENT', 'ABSENT', 'LATE', 'HALF_DAY'));

--changeset vidhya:046b-leave-requests-user-dates-idx
-- Marking attendance asks "is this student on approved leave today?".
CREATE INDEX IF NOT EXISTS ix_leave_requests_user_dates ON leave_requests (user_id, from_date, to_date);
--rollback DROP INDEX IF EXISTS ix_leave_requests_user_dates;
