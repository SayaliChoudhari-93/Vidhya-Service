# Logs and correlation IDs

Every request gets **one correlation ID** (`requestId`). Each log line the
service writes while handling that request carries it, and so do the error
body, the audit rows and any email the request queued. To see what happened
in a production incident, search for that one ID.

## Why one ID per request, not per session

- A request is the unit that succeeds or fails. One ID per request gives
  exactly the lines of that one call: the access line, any warning or error,
  the SQL error if any, the audit rows, the email it queued.
- A session (one sign-in) can last days, run on many servers and make
  thousands of requests. A session ID would mix them all together. Tokens
  are also refreshed and two-factor sign-in starts with a different token,
  so no single value lasts the whole session.
- What a **person** did over a session is still one search away: every line
  of a signed-in request carries `userId`, `role` and `schoolId`. To trace a
  session, filter by `userId` and time; to trace one call, filter by
  `requestId`.

## Where the ID comes from

1. If the caller sends `X-Request-Id` and it is safe (1-64 characters, only
   letters, digits, `-`, `_` and `.`), the service keeps it. A load balancer,
   the web app or Postman (`pm-<uuid>`) can then link its own logs to ours.
2. Otherwise the service generates a UUID. An unsafe header (too long,
   spaces, newlines, quotes) is dropped, never logged, so it cannot forge or
   break log lines.
3. The ID is sent back in the `X-Request-Id` response header, and in every
   error body:

   ```json
   {"error": {"code": "FORBIDDEN", "message": "..."}, "requestId": "4f0c..."}
   ```

   Support can ask a user for the `requestId` shown with an error and go
   straight to the log lines.

Background jobs have no request, so each run gets its own ID:
`job-mail-1a2b3c4d`, `job-retention-…`, `job-audit-seal-…`. When the mail
dispatcher sends or fails an email, it logs under the **ID of the request
that queued it**, which is stored in `notification_outbox.request_id`. So
"why did this parent not get the invite?" leads back to the request that
sent it.

## What each line looks like (`LOG_FORMAT=JSON`, production)

```json
{"time":"2026-12-22T13:37:06Z","level":"WARN","requestId":"pm-a45b…","code":"HTTP_REFUSED",
 "msg":"GET /vidhyaservice/v1/schools/{school_id}/audit-logs 403 1ms",
 "userId":"7655c750-…","role":"PARENT","schoolId":"f1da5ee4-…",
 "method":"GET","route":"/vidhyaservice/v1/schools/{school_id}/audit-logs",
 "status":403,"durationMs":1,"bytes":131}
```

`route` is the **route template**, not the real path, so lines group per
API. The query string is never logged (it can hold search terms or names).

## What is logged, and at which level

| Event | Level | `code` |
|-------|-------|--------|
| Every request (one access line) | INFO | |
| Refused: 401, 403, 429 | WARN | `HTTP_REFUSED` |
| Slower than 1 s | WARN | `SLOW_REQUEST` |
| Any 5xx | ERROR | `HTTP_5XX`, plus the cause as `UNHANDLED_ERROR` or `PANIC` |
| SQL error (except "not found" and a cancelled request) | ERROR | `SQL_ERROR` |
| SQL slower than 200 ms | WARN | `SLOW_SQL` |
| Email failed after all retries | ERROR | `MAIL_FAILED` |
| Retention erase, audit seal | INFO / ERROR | `RETENTION_ERASE_FAILED`, `AUDIT_SEAL` |

`/health`, `/metrics` and `/metrics/prometheus` are not logged: load
balancers call them every few seconds.

## What is never logged

- Passwords, tokens (access, refresh, MFA, invite, reset), OTPs, recovery
  codes, the `Authorization` header.
- SQL **values**. Only the statement with `?` placeholders is logged, so
  names, Aadhaar numbers and medical notes never reach the logs.
- Request and response bodies, and query strings.
- Email addresses in full: they are masked (`p***@school.in`).

`src/db/sqllog_test.go` and `src/web/correlation_test.go` check this.

## Searching in production (CloudWatch Logs Insights)

The service logs to the log group `<service>-<environment>`, kept for 180
days.

One request, every line, in order:

```
fields @timestamp, level, code, msg
| filter requestId = "4f0c2a7e-…"
| sort @timestamp asc
```

What one person did today (their session):

```
fields @timestamp, requestId, method, route, status
| filter userId = "7655c750-…"
| sort @timestamp asc
```

All errors in the last hour, grouped by API:

```
filter level = "ERROR" and ispresent(route)
| stats count(*) as errors by route, status
| sort errors desc
```

Who was refused access, by role (spot probing or a broken permission):

```
filter code = "HTTP_REFUSED"
| stats count(*) by role, route, status
```

Slow APIs:

```
filter ispresent(durationMs)
| stats avg(durationMs), pct(durationMs, 95), count(*) by route
| sort pct(durationMs, 95) desc
| limit 20
```

The **audit log** (`audit_logs.request_id`) carries the same ID. A log line
says what the request did; the audit row says which record it changed,
before and after. `GET /v1/schools/{school_id}/audit-logs` shows them to an
ADMIN or PRINCIPAL.

## In code

- Use `logger.Log.InfoCtx(ctx, …)`, `WarnCtx` and `ErrorCtx(ctx, code, …)`
  where a request context is available. They add `requestId`, `userId`,
  `role` and `schoolId` themselves.
- A new background job starts each run with `ctx = requestid.ForJob(ctx, "name")`.
- Never put a secret or a person's data in a log message. Log an ID instead.
