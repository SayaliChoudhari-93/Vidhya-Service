--liquibase formatted sql
-- Parent-teacher meetings (PTM) and an in-app notification inbox.
--
-- Why: a class teacher (or any teacher of a division, or the principal)
-- schedules a PTM with an agenda; the parents of every invited student get
-- an email and a notification they see when they sign in, can accept or
-- decline, and see their child's time slot. After the meeting the teacher
-- records who came and a short summary the parent can read.
-- All tables carry school_id with composite foreign keys, so a row can never
-- point at another school's class, student or user (rule TEN-03).

--changeset vidhya:030a-meetings
CREATE TABLE IF NOT EXISTS meetings (
    id             VARCHAR(64)  PRIMARY KEY,
    school_id      VARCHAR(64)  NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    class_id       VARCHAR(64)  NOT NULL,
    title          VARCHAR(200) NOT NULL,
    -- JSON array of agenda items (strings), shown to parents in order.
    agenda_json    TEXT         NOT NULL DEFAULT '[]',
    mode           VARCHAR(20)  NOT NULL DEFAULT 'IN_PERSON'
                   CHECK (mode IN ('IN_PERSON', 'ONLINE', 'PHONE')),
    -- Room for IN_PERSON, the meeting link for ONLINE, a note for PHONE.
    location       VARCHAR(500) NOT NULL DEFAULT '',
    starts_at      TIMESTAMPTZ  NOT NULL,
    ends_at        TIMESTAMPTZ  NOT NULL,
    -- 0: every family comes at starts_at; otherwise each invited student
    -- gets a slot of this many minutes, in order.
    slot_minutes   INTEGER      NOT NULL DEFAULT 0 CHECK (slot_minutes BETWEEN 0 AND 120),
    status         VARCHAR(20)  NOT NULL DEFAULT 'SCHEDULED'
                   CHECK (status IN ('SCHEDULED', 'CANCELLED', 'COMPLETED')),
    cancel_reason  VARCHAR(500) NOT NULL DEFAULT '',
    organizer_id   VARCHAR(64),
    created_at     TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at     TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    CONSTRAINT ck_meetings_times CHECK (ends_at > starts_at),
    CONSTRAINT uq_meetings_id_school UNIQUE (id, school_id),
    CONSTRAINT fk_meetings_class FOREIGN KEY (class_id, school_id) REFERENCES classes (id, school_id) ON DELETE CASCADE,
    CONSTRAINT fk_meetings_organizer FOREIGN KEY (organizer_id) REFERENCES users (id) ON DELETE SET NULL
);
CREATE INDEX IF NOT EXISTS idx_meetings_school_start ON meetings (school_id, starts_at);
CREATE INDEX IF NOT EXISTS idx_meetings_class_start ON meetings (class_id, starts_at);
--rollback DROP TABLE IF EXISTS meetings;

--changeset vidhya:030b-meeting-invites
CREATE TABLE IF NOT EXISTS meeting_invites (
    meeting_id       VARCHAR(64)  NOT NULL,
    school_id        VARCHAR(64)  NOT NULL,
    student_user_id  VARCHAR(64)  NOT NULL,
    slot_start       TIMESTAMPTZ,
    slot_end         TIMESTAMPTZ,
    response         VARCHAR(20)  NOT NULL DEFAULT 'PENDING'
                     CHECK (response IN ('PENDING', 'ACCEPTED', 'DECLINED')),
    responded_by     VARCHAR(64)  REFERENCES users (id) ON DELETE SET NULL,
    responded_at     TIMESTAMPTZ,
    -- What the parent wrote with their answer (e.g. "can we meet online?").
    parent_note      VARCHAR(500) NOT NULL DEFAULT '',
    -- Filled after the meeting: NULL = not recorded yet.
    attended         BOOLEAN,
    -- Summary the teacher shares with the family after the meeting.
    summary          VARCHAR(2000) NOT NULL DEFAULT '',
    PRIMARY KEY (meeting_id, student_user_id),
    CONSTRAINT fk_meeting_invites_meeting FOREIGN KEY (meeting_id, school_id) REFERENCES meetings (id, school_id) ON DELETE CASCADE,
    CONSTRAINT fk_meeting_invites_student FOREIGN KEY (student_user_id, school_id) REFERENCES students (user_id, school_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_meeting_invites_student ON meeting_invites (student_user_id);
--rollback DROP TABLE IF EXISTS meeting_invites;

--changeset vidhya:030c-user-notifications
-- The in-app inbox ("notifications page"). Email is sent through
-- notification_outbox as before; this table is what the app shows, with a
-- read/unread state per person.
CREATE TABLE IF NOT EXISTS user_notifications (
    id          VARCHAR(64)  PRIMARY KEY,
    school_id   VARCHAR(64)  NOT NULL,
    user_id     VARCHAR(64)  NOT NULL,
    kind        VARCHAR(40)  NOT NULL,
    title       VARCHAR(200) NOT NULL,
    body        VARCHAR(2000) NOT NULL DEFAULT '',
    -- What the app opens when the notification is tapped, e.g. MEETING + id.
    link_type   VARCHAR(40)  NOT NULL DEFAULT '',
    link_id     VARCHAR(64)  NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    read_at     TIMESTAMPTZ,
    CONSTRAINT fk_user_notifications_user FOREIGN KEY (user_id, school_id) REFERENCES users (id, school_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_user_notifications_inbox ON user_notifications (user_id, created_at DESC);
--rollback DROP TABLE IF EXISTS user_notifications;
