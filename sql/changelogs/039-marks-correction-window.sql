--liquibase formatted sql
-- Marks lock: a 10-day correction window after results are published, then
-- final for everyone.
--
-- Why: a teacher could change a mark weeks after the exam, and the principal
-- could unpublish published results at any time, so nothing was ever final.
-- Now: until the principal first publishes, the teacher enters marks freely.
-- Publishing opens a 10-day window (correction_until, set once and never
-- moved, even by unpublishing) for re-checks and totalling errors; each change
-- needs a reason and is audited with the old and new mark. When the window
-- ends, or the principal finalises earlier (finalized_at), no one can change
-- the marks or unpublish them.

--changeset vidhya:039a-exam-correction-window
ALTER TABLE exams ADD COLUMN IF NOT EXISTS correction_until TIMESTAMPTZ;
ALTER TABLE exams ADD COLUMN IF NOT EXISTS finalized_at     TIMESTAMPTZ;
ALTER TABLE exams ADD COLUMN IF NOT EXISTS finalized_by     VARCHAR(64) REFERENCES users (id) ON DELETE SET NULL;
-- Results already published get their window from the day they were published.
UPDATE exams SET correction_until = published_at + INTERVAL '10 days' WHERE published_at IS NOT NULL AND correction_until IS NULL;
--rollback ALTER TABLE exams DROP COLUMN IF EXISTS finalized_by;
--rollback ALTER TABLE exams DROP COLUMN IF EXISTS finalized_at;
--rollback ALTER TABLE exams DROP COLUMN IF EXISTS correction_until;
