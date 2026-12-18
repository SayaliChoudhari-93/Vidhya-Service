--liquibase formatted sql

--changeset vidhya:018a-exam-publishing
-- Marks stay hidden from students and parents until the exam is published.
ALTER TABLE exams ADD COLUMN IF NOT EXISTS published_at TIMESTAMPTZ;
ALTER TABLE exams ADD COLUMN IF NOT EXISTS published_by VARCHAR(64) REFERENCES users (id) ON DELETE SET NULL;

--changeset vidhya:018b-publish-existing-results
-- Results entered before this change were already visible: keep them so.
UPDATE exams SET published_at = NOW()
WHERE published_at IS NULL AND EXISTS (SELECT 1 FROM exam_results r WHERE r.exam_id = exams.id);

--changeset vidhya:018c-report-card-remarks
-- The class teacher's or principal's remark on a student's report card,
-- one per academic year.
CREATE TABLE IF NOT EXISTS report_card_remarks (
    id               VARCHAR(64)   PRIMARY KEY,
    school_id        VARCHAR(64)   NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    student_user_id  VARCHAR(64)   NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    academic_year_id VARCHAR(64)   NOT NULL REFERENCES academic_years (id) ON DELETE CASCADE,
    remark           VARCHAR(1000) NOT NULL,
    written_by       VARCHAR(64)   REFERENCES users (id) ON DELETE SET NULL,
    created_at       TIMESTAMPTZ   NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ   NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_report_card_remark UNIQUE (student_user_id, academic_year_id)
);
CREATE INDEX IF NOT EXISTS ix_report_card_remarks_school ON report_card_remarks (school_id);
