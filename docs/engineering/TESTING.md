# Testing: what is proved, where, and how to add to it

Vidhya holds children's records for many schools, so the tests prove two
things about every feature:

- **Happy path:** each person can do their job.
- **Worst case:** nobody can do what their role, their family or their
  school does not allow. Bad input and forged tokens never crash the server
  or leak anything.

A refusal is the "exception" the API returns:

| Status | Code | Meaning |
|--------|------|---------|
| 401 | `UNAUTHORIZED` / `TOKEN_EXPIRED` | No token, a forged or expired one, or the user was deactivated |
| 403 | `FORBIDDEN` | Wrong role, wrong school, wrong division or not your child |
| 404 | `NOT_FOUND` | The id is not of this school, or the caller may not know it exists |
| 400 | `INVALID_PAYLOAD` | Malformed JSON or values out of range |
| 409 | `CONFLICT` | The action is not allowed in the current state (e.g. a completed meeting) |

Run everything with `make check` (SQLite) and `make test-postgres` (real
Postgres migrated by Liquibase). CI runs both on every push.

## 1. Sweeps: every route, automatically

The sweeps walk the router, so a route added tomorrow is tested without
anyone editing them. Do not add exclusions to them. If a new route fails a
sweep, fix the route.

| Test | What it proves | File |
|------|----------------|------|
| `TestEveryProtectedRouteRequiresAuthentication` | Every non-public route is 401 with no token, a garbage token or an `alg: none` token | `router_security_test.go` |
| `TestRBACPolicyMatrix` | Who may call each route matches the approved `expectedRBAC` table; a change fails CI until it is reviewed | `router_security_test.go` |
| `TestSweepEveryWrongRoleIsRefused` | Every role a route does not allow gets `403 FORBIDDEN` with no data. This includes a STAFF user whose custom role holds every permission | `worst_case_sweep_test.go` |
| `TestSweepForgedTokensAreRefused` | A token signed with another key, an expired token, a token whose role was edited and a deactivated user's token are refused with 401 on every route | `worst_case_sweep_test.go` |
| `TestSweepGarbageInputNeverCrashes` | Hostile ids in every path parameter (SQL fragments, path traversal, 300-character strings, script tags) and malformed bodies on every write never cause a 5xx, a stack trace or an SQL error | `worst_case_sweep_test.go` |
| `TestSweepNoRouteServesAnotherSchool` | Every role of school B on every route of school A gets 403 | `data_leak_sweep_test.go` |
| `TestSweepNoRouteAcceptsAnotherSchoolsIDs` | School A's real ids on school B's own path never succeed, and A's data is unchanged | `data_leak_sweep_test.go` |
| `TestSweepNoStudentRouteLeaksAcrossFamiliesOrDivisions` | A parent, a student and a teacher of another division cannot read another child through any student route, but can read their own | `data_leak_sweep_test.go` |
| `TestSweepWritesOnAnotherChildOrDivisionAreRefused` | No write route that names a student, a division or one of its records works for a parent of another child, a student of another division or a teacher who does not teach it. The data is unchanged | `worst_case_sweep_test.go` |
| `TestOpenAPIDocumentsEveryRoute` | Every route is in the API spec | `openapi_test.go` |

**A sweep catches real mistakes.** For example, removing the teacher check
from `PUT /meetings/{id}` makes `TestSweepWritesOnAnotherChildOrDivisionAreRefused`
fail with: *"teacher who does not teach Class1 changed Class1/Student1 data
through PUT …/meetings/{meeting_id}: got 200"*.

## 2. Persona tests: a working day, both sides

`src/web/personas_http_test.go` has one test per person. Each covers both
what they must be able to do and what they must not see. The reasoning is in
`docs/architecture/role-review.md`.

| Persona | Can | Cannot |
|---------|-----|--------|
| Parent | Children, attendance, timetable, homework, fees, notices, holidays, meetings, notifications, progress card (only after the principal publishes) | Another child, school lists, staff screens, dashboard |
| Student | Own record, attendance, published marks, timetable, homework, exams, activities, calendar | Classmates, other divisions, results before publishing, parents' contacts |
| Teacher | Own classes and timetable, own divisions' students, attendance, marks, meetings | Other divisions, fees, users, audit log, dashboard, Aadhaar, publishing |
| Principal | Everything in the school, the dashboard with totals, legal registers | Custom roles (ADMIN only), other schools |
| Accountant | Fees, payments, dues, receipts | Marks, attendance, audit log, dashboard, meetings, reversing payments |
| Trustee (custom role, `reports.read`) | Dashboard totals, notices, holidays | Any child's record, fees by student, payments; and no dashboard at all for a role limited to some divisions |
| Librarian (custom role, `students.directory`) | Find students by name, admission number and division | Contact details, date of birth, address, marks, fees, attendance |

## 3. Feature tests

Each module has two levels of tests:

- **Service unit tests** (`src/services/<module>/*_test.go`) check the data
  rules: limits, dates, states, encryption and maths.
- **HTTP tests** (`src/web/*_http_test.go`) check the whole request: roles,
  school, division and family.

Every endpoint has a happy-path test, a wrong-role test and a cross-school
test (rule TEST-01).

| Area | HTTP tests | Service tests |
|------|------------|---------------|
| Parent-teacher meetings | `meetings_http_test.go`: lifecycle, chosen students and cancel, court-order blocks, personal inbox | `services/meeting`: slots, one message per family, validation, reschedule, answers, outcome, inbox |
| Divisions and teacher scope | `division_isolation_http_test.go`, `divisions_http_test.go` | `services/academic` |
| Fees | `fees_v2_http_test.go` | `services/fees` (ledger, concessions, late fees, approvals) |
| Results and report cards | `results_http_test.go` | `services/exam` |
| Sensitive data | `sensitive_profile_http_test.go` | `services/sensitive` |
| Legal compliance | `legal_compliance_http_test.go` | `services/privacy`, `childprotection`, `records`, `retention`, `platform/audit` |
| Custom roles | `staff_http_test.go` | `services/staff` |
| Activities | `activity_http_test.go` | `services/activity` |
| Auth, MFA, lockout | `auth_http_test.go` | `services/auth` |
| Audit of writes | `audit_writes_test.go` | |
| Database tenancy | | `testutil/tenant_fk_test.go` (composite foreign keys refuse cross-school links) |
| Schema vs models | | `testutil/schema_test.go` (Postgres) |

## 4. Adding a feature: the test checklist

1. **Service test:** the happy path, then every validation error, every
   wrong state (409) and every limit.
2. **HTTP test:** the happy path for each role that may call it, then:
   - each role that may not call it (403);
   - another school (403 on their path, 404 with their ids);
   - another division (teacher) and another child (parent, student).
3. Add the route to `expectedRBAC` and `apiDocs`, then regenerate
   `docs/api/openapi.yaml`.
4. Run `make check`. The sweeps then cover the new route by themselves. If a
   sweep fails, the route is wrong, not the sweep.
5. If a persona's day changes, update `personas_http_test.go` and
   `role-review.md`.
6. Add the new requests to the Postman collection (`docs/postman/`),
   including a negative check.

## 5. Manual testing with Postman

`docs/postman/vidhya-service.postman_collection.json` has three folders for
this:

- `09 - Parent-teacher meetings`;
- `10 - Notifications`;
- `11 - Negative checks (must be refused)`.

Each request in folder 11 has a Postman test that passes only when the API
refuses it. Run the folder with the Postman runner after any change.
