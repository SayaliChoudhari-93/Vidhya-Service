--liquibase formatted sql
-- Sign-in sessions: an hour at a time, and a hard end.
--
-- Why: a session lasted 7 days and survived a restart of the service. Now
-- a session lasts an hour (AUTH_SESSION_IDLE_TIMEOUT) unless the user
-- chooses to continue it, and ends for good AUTH_SESSION_MAX_LIFETIME after
-- sign-in (12h by default). Each refresh token is replaced on use, so the
-- row keeps when its session began (to enforce the hard end) and whether
-- the user asked to be kept signed in on this device (a browser cookie that
-- survives closing the browser, or one that does not).
-- Rows from before this change have no start: their created_at is used.

--changeset vidhya:045a-session-limits
ALTER TABLE refresh_tokens ADD COLUMN IF NOT EXISTS session_started_at TIMESTAMPTZ;
ALTER TABLE refresh_tokens ADD COLUMN IF NOT EXISTS remember BOOLEAN NOT NULL DEFAULT FALSE;
--rollback ALTER TABLE refresh_tokens DROP COLUMN IF EXISTS remember;
--rollback ALTER TABLE refresh_tokens DROP COLUMN IF EXISTS session_started_at;
