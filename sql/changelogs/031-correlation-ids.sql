--liquibase formatted sql
-- Correlation IDs on queued notifications.
--
-- Why: an email is queued during a request but sent later by the
-- dispatcher. Storing the request's ID on the row lets a delivery failure
-- ("MAIL_FAILED") be traced back to the request that caused it: the same
-- ID appears in that request's access-log line, error lines and audit
-- rows. The column holds a short opaque ID only, never personal data.

--changeset vidhya:031a-outbox-request-id
ALTER TABLE notification_outbox ADD COLUMN IF NOT EXISTS request_id VARCHAR(64) NOT NULL DEFAULT '';
--rollback ALTER TABLE notification_outbox DROP COLUMN IF EXISTS request_id;
