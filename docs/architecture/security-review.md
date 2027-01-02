# Architecture & Security Review — Vidhya Service

**Date:** 2026-12-13 · **Scope:** the whole Go service (`src/`), SQL changelogs, configuration
**Goal:** make the product safe to sell to many schools across Delhi on one shared platform.

This document answers the ten review questions. The rules that keep these
answers true over time are in [`docs/engineering/RULES.md`](../engineering/RULES.md),
and the review process is in [`docs/engineering/CODE_REVIEW.md`](../engineering/CODE_REVIEW.md).

---

## 1. API security (all listed APIs)

**State before the review.** The features worked, but the API had several
critical holes for a multi-school product:

| # | Finding | Severity | Status |
|---|---------|----------|--------|
| 1 | **Data from other schools could be read and changed (IDOR).** Handlers checked the `school_id` in the path, but not that the student, class, exam, fee, attendance or user IDs belonged to that school. A principal of school A could read or change school B's records by putting B's IDs under A's path. | Critical | Fixed: `own()` + `TenantRepository.BelongsToSchool`, which return 404 |
| 2 | `GET/PUT /v1/schools/{id}` had no tenant check, so any principal could rename any school. | Critical | Fixed |
| 3 | `/metrics` and MFA status were public. | High | Fixed: `/metrics` now needs an ADMIN token or `METRICS_TOKEN` |
| 4 | CORS sent `*` with credentials. Browser preflights also never received CORS headers, because gorilla/mux skips middleware on 405. | High | Fixed: origin allow-list; fallback handlers now carry the security stack |
| 5 | No rate limiting and no account lockout. Login responses differed for unknown and deactivated users, so attackers could find out which accounts exist. | High | Fixed: per-IP limiter (stricter on auth), lockout, timing-safe identical errors |
| 6 | Deactivated users kept valid JWTs until expiry. Refresh tokens were not rotated, and reset tokens were reusable and racy. | High | Fixed: `token_version` is checked on every request, refresh tokens rotate atomically, reset tokens are single-use |
| 7 | Teachers could mark attendance or grade exams for any class. Leave requests could be filed for anyone. | High | Fixed: teachers are limited to classes they teach; leave is filed for yourself or your child only |
| 8 | Idempotency keys were global, so one school could replay another school's cached response. | Medium | Fixed: keys are scoped to school + user + path and hashed |
| 9 | The seed admin password was written to the logs. JWT algorithm and issuer were not pinned. | Medium | Fixed |
| 10 | Most handlers had no request body size limit. Request IDs could inject text into logs. | Medium | Fixed: global body limit (413), request IDs sanitised |
| 11 | CSV bulk import and student update accepted a class ID from another school. | Medium | Fixed in `student.Service` (service-level guard) |
| 12 | Production could start with default secrets, `*` CORS, or `sslmode=disable`. | Medium | Fixed: `config.validate()` refuses to start |

**Protections now on every request:** panic recovery, request ID, security
headers (CSP, nosniff, frame-deny, no-store, plus HSTS in production), CORS
allow-list, body limit, rate limit, JWT check (HS256, issuer, expiry, purpose,
plus a live user/version check), and role check. School-scoped handlers then
apply tenant and row-level checks.

## 2. Role-based access control

| Role | Can do |
|------|--------|
| **ADMIN** | Everything, for every school (see §3) |
| **PRINCIPAL** | Everything inside their own school: classes, subjects, teachers, students, parents, fees, attendance, exams, calendar, announcements, compliance, analytics, audit, and user administration for teachers, students and parents. Cannot create schools or principals, or manage admins, principals or their own account. |
| **TEACHER** | Sees and changes data **only of the class divisions they are allocated to** (class teacher, or teacher of a subject there): students and their records, attendance, exams and marks, homework, timetable, announcements. Lists (students, classes, grades, announcements) are filtered to those divisions; other students and divisions return 403. |
| **STUDENT** | Their own profile, attendance, marks, report card, fees and consents. Timetable, homework and exams of their own class. Announcements. Can file leave for themselves. |
| **PARENT** | The same as a student, but for each **linked child**. Can file leave for a linked child. |

How it's enforced:
- At the router, every route has an explicit role list. The approved table for
  all 100 endpoints is frozen in `expectedRBAC`. `TestRBACPolicyMatrix`
  fails on any change that isn't reviewed.
- In the handlers, row-level checks use `studentScope`, `requireClassVisible`,
  `requireTeachesClass` and `requireTeachesExam`.
- Role changes take effect immediately, because the token's role is checked
  against the database on each request.

## 3. Admin can do everything for a school

`ADMIN` is allowed on every endpoint (`TestRBACPolicyMatrix` asserts this),
and `resolveSchoolID` lets an admin act in any school. Admin-only actions:
- creating, listing and deleting schools
- creating principals
- the one-call onboarding
- managing principals: activate/deactivate, unlock, MFA reset

## 4. Can we onboard 100 schools?

**Yes.** `TestOnboardHundredSchools` onboards 100 schools (each with 5
teachers and 10 classes) through the real API and then checks that each
school is isolated from the others.

Sizing for 100 Delhi schools (about 1,500 students each, so roughly 150k
students, 300k parents and 10k staff):

| Area | Assessment | Recommendation |
|------|------------|----------------|
| Data model | One shared Postgres database, with `school_id` on every tenant table and indexes added in `015-security-hardening.sql` | Fine at this size |
| Attendance | About 150k rows per school day, roughly 30M rows per year | Partition `attendance` by month or year before year 2. Keep the `(school_id, date)` indexes. |
| API instances | Stateless; run 2 or more ECS tasks behind the ALB | Turn on `APP_TRUST_PROXY_HEADERS=true` behind the ALB |
| Rate limiting | In memory, per instance | Add AWS WAF rate rules, or move the limiter to Redis, for a global limit |
| Auth check per request | One primary-key lookup of the user per request | Add a short-TTL cache (Redis) if p95 latency needs it |
| DB pool | 25 connections per instance | Use RDS Proxy as the number of instances grows |
| Bulk import | Writes one row at a time, capped at 5,000 rows | Fine for admissions; batch it later if needed |
| Email | Outbox plus a dispatcher in each instance; claims are atomic, so several instances are safe | Use SES SMTP or another provider with SPF/DKIM on the sending domain |

## 5. One API for complete school onboarding

`POST /v1/onboarding/schools` (ADMIN only, and accepts `Idempotency-Key`). In
**one database transaction** it creates:
- the school
- the principal
- the academic year
- subjects
- teachers
- classes, with their class teacher and subject teachers
- grading bands

It then queues set-password invite emails. If any part fails, for example a
duplicate school code, an unknown teacher email or an unknown subject, nothing
is written. Request limits: 500 teachers, 300 classes, 100 subjects and 20
grading bands. Tests: `src/web/onboarding_test.go`.

## 6. Email notification service

- **Transactional outbox** (`notification_outbox`). A request only queues the
  email, so a slow mail server never slows down or fails an API call.
- **Dispatcher** (`notify.Dispatcher`). It claims emails safely across
  instances and retries with exponential backoff up to `MAIL_MAX_ATTEMPTS`,
  then marks them `FAILED`. The email body is cleared once it has been sent.
- **Senders:** `log` for local use, and `smtp` with mandatory STARTTLS
  (port 587) or implicit TLS (port 465). Production refuses to start with
  `log`.
- **Templates:** invite or welcome, password reset, password changed, account
  locked, 2FA turned on or off, and announcement (with optional email to
  every student, parent and teacher of a class).
- Staff can see delivery status at `GET /v1/schools/{id}/notifications`.
  Email addresses are masked there.

## 7. Two-factor sign-in

- TOTP (RFC 6238; works with Google Authenticator and Microsoft
  Authenticator). Secrets are encrypted with AES-256-GCM under
  `MFA_ENCRYPTION_KEY`.
- Login returns `mfaRequired` and a short-lived challenge token, which you send
  to `/v1/auth/mfa/verify`. The challenge token cannot be used as an access
  token.
- **Mandatory for `ADMIN`, `PRINCIPAL` and `TEACHER`** (the default for
  `APP_MFA_REQUIRED_ROLES`; production refuses to start without all three).
  Until a user enrols, their token works only for the `/v1/auth/*`
  enrolment endpoints. Students and parents can opt in, and can be added to
  the list.
- **A code works only once.** The last accepted time step is stored per
  user and claimed in a single SQL update, so a code (or an older one) cannot
  be replayed, even by two requests racing each other.
- **Recovery codes.** Enabling 2FA returns 10 one-time backup codes
  (80 bits each, stored only as SHA-256 hashes). Each signs in once in place
  of the authenticator code; using one sends an email with the number left.
  `POST /v1/auth/mfa/recovery-codes` (password + current code, strict rate
  limit) replaces them. Wrong recovery codes count towards account lockout.
- Turning 2FA on or off sends an email. An admin or principal can reset a
  lost device, which also revokes that user's sessions and deletes the
  recovery codes.

## 8. Test coverage

| Area | Tests |
|------|-------|
| Every route requires authentication; frozen RBAC matrix | `router_security_test.go` |
| Isolation between schools (about 40 attack cases); student, parent, teacher and principal row-level rules | `tenant_isolation_test.go` |
| One-hour sessions extended only by Continue, the 12h hard end, a restart signing everyone out, sign-out on one device | `services/auth/auth_service_test.go`, `backend_gaps_http_test.go`, `config_test.go`, `web/src/test/session-timeout.test.tsx` |
| Login, refresh rotation, logout, deactivation revoking sessions, role change, lockout and unlock, invite, reset, full 2FA flow | `auth_http_test.go`, `services/auth/auth_service_test.go` |
| Onboarding (complete, atomic rollback, admin-only, 100 schools) | `onboarding_test.go` |
| Headers, CORS, HSTS, error leakage, panics, body limit, rate limits, metrics, idempotency scoping, email fan-out and dispatch | `platform_test.go`, `platform/notify/dispatcher_test.go` |
| Happy paths of every module (academics, people, CSV import, attendance, exams and report cards, calendar, operations, fees, compliance, analytics and audit, self-service) | `features_test.go` |
| JWT misuse, TOTP RFC vectors, encryption, password policy | `util/security_test.go` |
| Rule checker self-test | `tools/rulecheck/main_test.go` |

## 9 & 10. Rules and automated review

- Rules: [`docs/engineering/RULES.md`](../engineering/RULES.md).
- `tools/rulecheck` scans every change for these rules: unauthenticated or
  role-less routes, missing tenant checks, SQL built from strings, secrets in
  logs, exposed secret fields, direct DB access from handlers, disabled TLS,
  `math/rand` in security code, committed secrets, and edited migrations.
- CI (`.github/workflows/ci.yml`) runs build, gofmt, vet, rulecheck, tests
  with `-race`, and govulncheck on every push and PR.
  The PR template and CODEOWNERS complete the process.
- **To make it binding:** in GitHub, go to Settings → Branches → protect
  `main` and require the `ci / verify` check and one review (code owners).

## 11. Divisions and data separation (December 2026)

A class row is one division (2-A, 2-B, 2-C are three rows). Before this
change, divisions existed as rows but a teacher could read every student
of the school. Now:

- every role's access is computed per division (`visibleDivisions`) and
  applied to every list and every record (rules RBAC-06, RBAC-07);
- attendance and marks must name students in that division;
- the database refuses rows that link two schools (changelog 021);
- a deactivated school is locked out at once: sign-in, refresh and every
  token already issued.

Tested by `division_isolation_http_test.go` (35 teacher routes against
another division), `divisions_http_test.go` (2-B class teacher plus 4-C
subject teacher sees only those) and `TestDatabaseRefusesCrossSchoolLinks`.

## 12. Custom roles (December 2026)

Schools need people with temporary, narrow access: a substitute teacher, a
temporary librarian, an exam helper. Without a way to grant that, schools
share the principal's login. Custom roles give each such person their own
account with only what they need:

- **Who controls it**: only ADMIN creates roles, creates STAFF users and
  assigns or revokes roles. PRINCIPAL cannot, so a school cannot widen its
  own access. Every change is audited (CUSTOM_ROLE_CREATED/UPDATED,
  STAFF_CREATED, CUSTOM_ROLE_ASSIGNED/REVOKED).
- **What a role can hold**: a fixed catalogue of 11 operational
  permissions (student directory or profile, attendance read/mark, marks
  read/record, homework, timetable, fees read/collect). Nothing in it
  manages users, fee settings, schools or other roles, so a custom role can
  never escalate to PRINCIPAL or ADMIN.
- **Where and how long**: each assignment names its divisions (or all) and
  must end within 366 days; it can start later but never earlier than
  today. Each permission covers only the divisions of the assignment that
  grants it.
- **Immediate effect**: grants are read on every request, so revoking an
  assignment, switching a role off, deactivating the user or reaching the
  end date stops access on the next request.
- **Least data**: with `students.directory` only, student records come
  back without contact details, date of birth, address or parent link.
- **Sign-in**: STAFF always uses two-factor sign-in.

Tested by `staff_http_test.go` (wrong role, other school, no assignment,
start date, expiry, revocation, role switched off, per-permission scope,
redaction), `TestRBACPolicyMatrix` (STAFF with every permission) and
`staff_service_test.go`.

## 13. Audit of every change (December 2026)

Every write by any role (ADMIN, PRINCIPAL, TEACHER, ACCOUNTANT, STAFF,
STUDENT, PARENT) is now written to `audit_logs`, as well as refused
attempts and sign-in attempts. Each row carries:

| Column | Meaning |
|---|---|
| `actor_id`, `actor_role` | who (empty for a failed sign-in) |
| `school_id` | the school the row belongs to; a non-admin reaching for another school is recorded under their own school with `otherSchool: true` |
| `action` | `API_POST`/`API_PUT`/`API_PATCH`/`API_DELETE`, or a named action such as `CUSTOM_ROLE_ASSIGNED` |
| `http_method`, `route` | the route template, e.g. `/v1/schools/{school_id}/classes/{class_id}` |
| `entity_type`, `entity_id` | what was changed (for a create, the new id) |
| `status_code`, `outcome` | SUCCESS, DENIED (401/403), REJECTED (other 4xx), ERROR (5xx) |
| `details` | JSON: the path ids, the query keys (never values) and the created id |
| `request_id`, `created_at` | ties the row to logs and gives the time |

Request bodies are never stored, so the log holds no password, date of
birth, phone or address. Indexes on `(actor_id, created_at)` and
`(school_id, action, created_at)` keep per-person and per-school queries
fast for later data engineering. Named actions (custom roles, user changes)
add a second row with the business meaning; role and responsibility
allocations are therefore recorded twice: once by the route and once by
name. `TestEveryWriteRouteIsAudited` calls every write route and fails if
any is not recorded.

Reads of sensitive data are audited too (`SENSITIVE_READ`): one row per
request that returned a student's date of birth, address or blood group,
naming the fields and the students, including full-record downloads. See
`docs/architecture/sensitive-data.md`.

## 14. Co-curricular activities (December 2026)

- **Who manages**: ADMIN and PRINCIPAL create, publish, cancel and delete
  activities and choose in-charges. In-charges (teachers, STAFF or the
  principal, chosen per activity) edit details, see registrations, register
  students on their behalf and record results; they cannot change who an
  activity is for or its capacity. Putting a STAFF user in charge gives them
  that one activity only, not any custom-role permission.
- **Who sees what**: drafts only by managers and in-charges; students and
  parents only activities for their standard or division (others answer
  404, so they do not learn they exist); registration lists by name only for
  managers and in-charges, otherwise the teacher's own divisions, and counts
  only for accountants. Results are hidden from students and parents until
  the activity is completed.
- **Integrity**: registration only in its window and for eligible students;
  capacity is enforced under a row lock (tested with concurrent
  registrations on Postgres); a student answers the registration question;
  a withdrawn registration cannot receive a result; all rows of a results
  upload are checked before any is saved.
- **Tenancy**: every table carries `school_id` with composite foreign keys
  to the activity, class and user of the same school.
- **Audit**: every write is recorded by `AuditWrites`, plus a named action
  for each step.
- **Module switch**: `ACTIVITIES` can be switched off per school.

Tested by `activity_http_test.go` and `activity_service_test.go`.

## 15. Aadhaar, medical data, retention and court orders (December 2026)

Decisions G–S are recorded in [sensitive-data.md](sensitive-data.md).

- **Encryption at rest**: Aadhaar, category and medical details live only in
  `student_sensitive_profiles`, as AES-256-GCM ciphertext under
  `PII_ENCRYPTION_KEY` (a separate, retained Secrets Manager secret,
  validated at start-up: ≥ 32 characters, different from the JWT and MFA
  keys). Each value is bound to its student and field, so copying a
  ciphertext to another row does not reveal it. Aadhaar duplicates are found
  by a keyed hash, never by decrypting. Updates lock the row so a parent's
  medical edit and the office's Aadhaar entry cannot overwrite each other.
- **Least privilege**: masked Aadhaar to the office and the family; the full
  number only by an audited reveal with a reason; category not to teachers;
  medical notes only to the class teacher; accountants and teacher lists no
  longer carry address or blood group.
- **Erasure**: a daily job erases personal data a year after a student or
  staff member leaves, keeps the academic record, erases a parent with their
  last child and trims audit logs after `auditLogYears` (default 3). It is
  idempotent and safe on several instances.
- **Court orders**: an active `parent_access_blocks` row removes a parent's
  access to the child on every path (record access, children lists, contacts
  given to teachers, class notices) from the next request.

Tested by `sensitive_profile_http_test.go`, `retention_http_test.go`,
`parent_blocks_http_test.go` and the `sensitive` and `retention` service
tests, on SQLite and Postgres.

## 16. Premium Pro: paid courses hidden from the school (January 2027)

Premium Pro courses are sold by the company to families. The school must
not learn who bought what.

- **Routes without a school.** Enrolling, paying, playing, progress and the
  admin's decisions are under `/v1/learning/pro…` and `/v1/learning/pro-enrolments…`.
  The school ID is taken from the caller's token, never the path.
- **Audit rows without a school.** `AuditWrites` stores these writes (and
  refused attempts) with no `school_id`; the principal's audit log filters
  strictly by school, so it never lists them.
- **In-app notices only.** The family is told in the app; nothing goes to the
  school's email outbox, which the principal can list.
- **Left out of school views.** For every school role a Premium Pro course
  is 404, and its progress and certificates are removed from the student's
  learning, certificate list and certificate PDF.
- **Payments.** The amount is fixed at enrolment. Only the student or their
  own parent submits a reference, only while it is due; a reference can be
  used once (unique in the database). Only the platform admin approves, from
  the paid state only; refusing and withdrawing need a reason. The company's
  UPI ID is validated at start-up; with none set, payment is refused rather
  than sent anywhere.
- **Database.** Constraints (changelog 047) stop a school course being
  Premium or Premium Pro, and any course but Premium Pro having a price;
  the service also requires a Premium Pro fee of at least ₹1.

Tested by `learning_pro_http_test.go`, which also reads the principal's audit
log and notifications and checks that no enrolment ID, course title,
reference or Premium Pro action appears. By the owner's decision, payment
records are deleted with the student's data after the retention period,
and no parent consent is needed to enrol.


## 17. The school buys the Premium package (January 2027)

- **Who may do what.** Prices (the price list and a school's own prices)
  and decisions on orders are the platform admin's alone (`adminOnly`). The
  school's orders are under `/v1/schools/{school_id}/premium-package/orders`
  for ADMIN and PRINCIPAL only: `resolveSchoolID` pins the school and the
  order id is proved to belong to it (`own(ResPackageOrder)`), so another
  school's principal gets 403 and another school's order 404. Teachers, the
  accountant, students and parents get 403 on every package route.
- **Money.** The amount is copied onto the order when it is placed, from
  the school's price then, so changing a price cannot change what an open
  order asks for. A payment reference is normalised and accepted once across
  package orders and Premium Pro enrolments (checked in code, and a unique
  index on each table). Approval needs a submitted payment; the order moves
  with a conditional update (`WHERE status = from`) and the package is
  extended in the same transaction, so two approvals cannot extend twice.
  The database also constrains years (1 to 3), the amount, the status and
  that an approved order has its dates.
- **Length.** A package may not run more than 5 years ahead; it ends by
  itself after its last day because access is checked against the day on
  every request.
- **What the school sees.** Its own prices and the list price, its orders
  and their references; never the admin's reason for a concession nor
  another school's prices or orders. The package is the school's business,
  so every step is in the school's audit trail, the admin's decision
  included; notices to the principals are in-app only.
- **Left for phase 2.** A merchant gateway with a signed webhook, so no one
  types a reference, and refunds recorded in the app.
## Remaining recommendations (not yet done)

1. Put WAF or a Redis-backed rate limit in front of the ALB; turn on RDS
   encryption, backups and PITR (see `dr-playbook.md`).
2. Track the last used TOTP time step per user to stop a code being replayed
   within its 30-second window.
3. Partition `attendance` before year 2. Add a Redis cache for the
   per-request user lookup if latency needs it.
4. Have an external penetration test done before the first paid school, and
   complete the DPDP 2023 notices and parental consent (see `pii-policy.md`).
5. Set up SPF, DKIM and DMARC on the email sending domain
   ([docs/operations/email-domain.md](../operations/email-domain.md)).
