# Code Review Checklist

Every change to `main` goes through a pull request. Two layers review it:

1. **Automated gate** (`.github/workflows/ci.yml`, required check): build,
   `gofmt`, `go vet`, the full test suite (including the RBAC matrix and
   tenant-isolation tests), `govulncheck`, and `tools/rulecheck`, which
   scans the code against [`RULES.md`](RULES.md). Any failure blocks the merge.
2. **Human review** with this checklist. The reviewer ticks every
   applicable box in the PR template.

A PR that touches `src/web/router.go`, `src/web/middleware*.go`,
`src/web/scope.go`, `src/util/jwt.go`, `src/services/auth/`,
`src/config/` or `sql/changelogs/` needs a second reviewer who owns
security (see `.github/CODEOWNERS`).

---

## Checklist

### Access control
- [ ] New/changed routes are registered with `route()`/`bulkRoute()` and the narrowest role list that works (SEC-01, SEC-02).
- [ ] `expectedRBAC` was updated on purpose, and the new roles make sense for a school (RBAC-02).
- [ ] Handler calls `resolveSchoolID(r)` and proves every path/body ID belongs to the school with `own(...)` or a school-scoped service call (TEN-01, TEN-02).
- [ ] Students see only themselves, parents only linked children, teachers only classes they teach (RBAC-04).
- [ ] Nothing lets a principal act on another school, on an admin/principal, or on themselves via admin endpoints (RBAC-05).
- [ ] A route opened to STAFF goes through `permRoute` with the narrowest catalogue permission, and its handler checks the division (RBAC-08). No new permission grants user, fee-setting or school management.

### Data and secrets
- [ ] No secrets, keys or real personal data in code, tests, fixtures or logs (SEC-04, LOG-01).
- [ ] Responses use view structs; no new field exposes hashes, secrets or another user's PII (DATA-01).
- [ ] Error messages are generic to the caller; details go to logs with the request id (SEC-08).
- [ ] Admin/sensitive actions are audited (DATA-04); new write routes are registered through the route helpers so `AuditWrites` records them (DATA-05). Nothing from a request body goes into the audit log.
- [ ] A response that returns student records passes them through `limitStudentFields` (DATA-06); no new field classed S3 in `docs/architecture/sensitive-data.md` reaches teachers, accountants or STAFF; a new response or download carrying S3 fields records a `SENSITIVE_READ` (DATA-07).
- [ ] Aadhaar, category, medical or similar data goes through `services/sensitive` (encrypted, masked) and never into a plain column, a log line or an error message (DATA-08).
- [ ] A new table holding personal data is erased by `RetentionRepository` a year after leaving; a new query linking parents to children excludes active `parent_access_blocks` (DATA-09).
- [ ] Category, Aadhaar or health data never filter, sort or allot anything (DATA-10, rulecheck); a change to consents, data requests, incidents or child-protection concerns keeps their deadlines, history and access limits (DATA-11).
- [ ] No code updates or deletes `audit_logs` rows outside the retention purge (DATA-12); a new write to fee items, plans or policies calls `checkUnlocked` (DATA-13).

### Database
- [ ] Queries are parameterised and filter by `school_id` (SQL-01, TEN-03).
- [ ] Schema changes are a **new** changelog file; indexes added for new lookup columns (DB-01).
- [ ] Multi-step writes are in one transaction (DB-02).
- [ ] Lists are paginated; bulk endpoints are capped (API-01).

### Behaviour
- [ ] Tests: happy path, wrong role, cross-school, and the bug's regression test (TEST-01, TEST-02).
- [ ] The sweeps pass with no new exclusions; a persona whose day changed has an updated persona test (TEST-04, TEST-05, `docs/engineering/TESTING.md`).
- [ ] OpenAPI and the Postman collection regenerated for API changes (API-02); new request values added to `pmOverrides` if the run test needed them.
- [ ] New log lines use `InfoCtx`/`WarnCtx`/`ErrorCtx(ctx, …)` so they carry the `requestId`, and log no password, token, OTP or personal data.
- [ ] Schema changes are a new changelog file, and `make test-postgres` passes (DB-01).
- [ ] New config has a safe default and, if security-relevant, a production check in `config.validate()` (SEC-09).
- [ ] Emails go through the outbox (NOTIF-01).
- [ ] Backwards compatible for existing mobile/web clients, or versioned.

---

## Blocking vs non-blocking

**Blocking** (must be fixed before merge): any violation of a rule in
`RULES.md`, missing tests for new endpoints, any cross-tenant data access,
any credential/PII leak, any weakened auth or validation.

**Non-blocking** (comment, can follow up): naming, small refactors,
performance improvements without correctness impact.
