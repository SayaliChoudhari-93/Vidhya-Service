--liquibase formatted sql
-- Complaint box: closing by the filer, and meetings from a complaint.
--
-- Why: a complaint is resolved either by the person who filed it (they are
-- satisfied, or no longer want it pursued) or by the principal. The filer
-- may leave a closing note (encrypted, like the account). After reading a
-- complaint the principal (or a trustee, for a complaint about the
-- principal) sets up a meeting with the people concerned: the invitations
-- say when and where, never what the complaint says.

--changeset vidhya:041a-complaint-filer-note
ALTER TABLE complaints ADD COLUMN IF NOT EXISTS filer_note_enc TEXT;
ALTER TABLE complaints ADD COLUMN IF NOT EXISTS resolved_by_filer BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE complaints ADD CONSTRAINT uq_complaint_school UNIQUE (id, school_id);
--rollback ALTER TABLE complaints DROP CONSTRAINT IF EXISTS uq_complaint_school;
--rollback ALTER TABLE complaints DROP COLUMN IF EXISTS resolved_by_filer;
--rollback ALTER TABLE complaints DROP COLUMN IF EXISTS filer_note_enc;

--changeset vidhya:041b-complaint-meetings
CREATE TABLE IF NOT EXISTS complaint_meetings (
    id             VARCHAR(64)  PRIMARY KEY,
    school_id      VARCHAR(64)  NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    complaint_id   VARCHAR(64)  NOT NULL,
    starts_at      TIMESTAMPTZ  NOT NULL,
    ends_at        TIMESTAMPTZ  NOT NULL,
    location       VARCHAR(200) NOT NULL,
    note           VARCHAR(400) NOT NULL DEFAULT '',
    status         VARCHAR(20)  NOT NULL DEFAULT 'SCHEDULED',
    created_by     VARCHAR(64)  REFERENCES users (id) ON DELETE SET NULL,
    cancelled_by   VARCHAR(64)  REFERENCES users (id) ON DELETE SET NULL,
    cancelled_at   TIMESTAMPTZ,
    cancel_reason  VARCHAR(400) NOT NULL DEFAULT '',
    created_at     TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    CONSTRAINT ck_complaint_meeting_status CHECK (status IN ('SCHEDULED', 'CANCELLED')),
    CONSTRAINT ck_complaint_meeting_time CHECK (ends_at > starts_at),
    CONSTRAINT uq_complaint_meeting_school UNIQUE (id, school_id),
    CONSTRAINT fk_complaint_meeting_complaint FOREIGN KEY (complaint_id, school_id) REFERENCES complaints (id, school_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_complaint_meetings_complaint ON complaint_meetings (complaint_id, starts_at);
--rollback DROP TABLE IF EXISTS complaint_meetings;

--changeset vidhya:041c-complaint-meeting-people
CREATE TABLE IF NOT EXISTS complaint_meeting_people (
    meeting_id  VARCHAR(64) NOT NULL,
    user_id     VARCHAR(64) NOT NULL,
    school_id   VARCHAR(64) NOT NULL,
    PRIMARY KEY (meeting_id, user_id),
    CONSTRAINT fk_cmp_meeting FOREIGN KEY (meeting_id, school_id) REFERENCES complaint_meetings (id, school_id) ON DELETE CASCADE,
    CONSTRAINT fk_cmp_user FOREIGN KEY (user_id, school_id) REFERENCES users (id, school_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_complaint_meeting_people_user ON complaint_meeting_people (user_id);
--rollback DROP TABLE IF EXISTS complaint_meeting_people;
