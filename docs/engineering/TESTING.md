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
| Parent-teacher meetings | `meetings_http_test.go`: lifecycle, chosen students and cancel, court-order blocks, personal inbox. `meeting_reschedule_http_test.go`: moving a meeting clears every family's answer to PENDING, moves their slots and tells them the new time, the reason and to confirm again; only the meeting's own teacher or the principal may move it (not another teacher, a parent or another school); end before start and a reason over 500 characters are refused; a cancelled meeting cannot be moved; the audit log keeps MEETING_SCHEDULED, MEETING_RESPONSE_RECORDED, MEETING_RESCHEDULED (before and after times, counts, reason), MEETING_EDITED and MEETING_CANCELLED, with no child's name in any row; only the principal reads them | `services/meeting`: slots, one message per family, validation, reschedule, answers, outcome, inbox |
| Divisions and teacher scope | `division_isolation_http_test.go`, `divisions_http_test.go` | `services/academic` |
| Fees | `fees_v2_http_test.go` | `services/fees` (ledger, concessions, late fees, approvals) |
| Results and report cards | `results_http_test.go` | `services/exam` |
| Sensitive data | `sensitive_profile_http_test.go` | `services/sensitive` |
| Legal compliance | `legal_compliance_http_test.go` | `services/privacy`, `childprotection`, `records`, `retention`, `platform/audit` |
| Custom roles | `staff_http_test.go` | `services/staff` |
| Role permissions | `role_permissions_http_test.go`: the catalogue only narrows the frozen role table; every permission of every role, switched off, refuses each route it gates, at that school only, never the admin; who may set which role; bad keys change nothing; audit; heads of department switched off | `services/rolepolicy` |
| Heads of department | `department_http_test.go`: department scope, optional heads, the principal's decision is final | `services/department` |
| Emergency button | `emergency_http_test.go`: a student presses it and the principal, the class teacher and the teacher picked are told (in the app and by email), nobody else; parents, the admin and another school's principal cannot press it; a student cannot pick another division's student, a parent or someone of another school; the audit row names who pressed it, without the note; only the raiser, those alerted, the principal and the admin see it (others 404, other school 403/404); the admin cannot respond; only the raiser or principal adds people or closes it; one open per person | `services/emergency` |
| Complaint box | `complaints_http_test.go`: anyone files about anyone, the person named never sees it, admin reads but cannot act, people search. `complaint_meetings_http_test.go`: only the filer closes their own (others 404, the principal resolves through the status route), final after; the principal sets up and cancels meetings (not the admin, filer, person named or another school), invitations carry time and place but nothing of the complaint and link to nothing, the filer sees only meetings they are invited to, a trustee's meeting about the principal leaves no trace in the principal's audit or email log (this test fails with the old audit filter) | `services/complaint` |
| Removed head of department | `department_http_test.go` `TestHOD_RemovedHeadKeepsNormalTeacherAccess`: before, during and after being head the teacher keeps their classes, attendance, marks and own leave (and still not other divisions); removal takes only the department; their pending leave is decided by the new head | |
| Marks lock and attendance window | `marks_lock_http_test.go`: reason needed in the 10-day window, old and new mark audited, family told, finalise by principal or admin only, final for everyone including the admin; `attendance_alerts_http_test.go`: teachers refused outside today and the 3 days before, the principal allowed. The complaint test also proves the principal's audit and email logs say nothing about a complaint about them. | `services/exam/report_card_test.go` (window fixed at first publication, day 10 locks by itself, early finalise) |
| Learning | `learning_http_test.go` (`TestLearning_FourKindsOfCourse`): a school makes only GENERAL and SYLLABUS courses, never priced (PREMIUM, PREMIUM_PRO or a price is 400); only the admin makes platform PREMIUM and PREMIUM_PRO courses, a PRO fee at least ₹1; PREMIUM is seen and played by a school's students and staff only while its package is on, and disappears when the package ends (clock moved past the day) or is switched off; a student sees GENERAL courses and their own standard's SYLLABUS courses, never another standard's; a play link is signed for one user and lesson, expires, and is checked again on every request (a forged or other-user token is refused); uploads are checked by content (text sent as a video or a PDF is refused with 415); a teacher makes courses only for their own divisions' standards; a teacher reads only the learning of students they teach; another school's courses and syllabi are refused; the syllabus: the principal writes, every teacher reads all standards, a student their own, a parent their children's. Web: `web/src/test/learning.test.tsx` (shelves, locked lessons ask for no play link, enrolment on the platform route, course forms per role, the principal never sees Premium Pro, the UPI payment box, the demo test payment, Pro playback on the platform routes, a parent paying, the admin approving and refusing with a reason, the package, former paid courses read-only, the Reschedule dialog) | `services/learning` |
| Standards: own and below; open syllabus | `learning_http_test.go` (`TestLearning_OwnStandardAndBelow`, `TestLearning_SyllabusPerStandard`): a Class 7 student sees and plays Nursery, Class 5 and 6 courses of every kind (Syllabus, Premium, Premium Pro) and gets 404 on Class 8 and 9 courses, in the list, opened, played and through the standard filter; a Class 10 student sees all of them; every student and parent reads every standard's syllabus and PDF; another school's students never do; a platform course's subject name is checked (2 to 60 characters, not on school courses) and can be cleared. |
| Several standards; Pro links cannot be shared | `learning_grades_http_test.go` (`TestLearning_GradeTagsAndProLinkSharing`): a course for Class 5 to 7 reaches Class 7 and 10, one for 8 and 9 never Class 7; the filter lists a course under each tag; a class teacher cannot tag another standard; Pro plays only after enrol, pay and admin approval; the play cookie is httpOnly, SameSite=Strict, path-scoped and never in the answer or link; the payer's link gets 404 with no cookie, a forged cookie or another student's cookie; a parent, another student and the principal cannot play; a withdrawal stops the payer's own link. |
| Premium Pro and certificates | `learning_pro_http_test.go` (`TestLearning_PremiumPro`): the principal and teachers get 404 on a PRO course and see it in no list; a parent sees it (VIEW) and cannot play; only a student enrols, the fee is fixed at enrolment and a second enrolment is 409; with no UPI ID a payment is 409 `PAYMENT_NOT_SET_UP`, with one the payment box shows the amount and a `upi://` link; the student's parent pays, the reference is stored normalised and a reused reference is 409; only the admin approves (from paid only), refuses or withdraws (a reason required); the family gets in-app notices, the principal and teacher none; playback only when approved, through the PRO routes only; withdrawing stops a link already issued; enrolling again after a withdrawal charges the new fee; the demo gateway takes a test payment; another school's student is refused; **no audit row with a school is written for any PRO route or action, and the principal's audit log and notifications contain no enrolment ID, course title, reference or `PRO_` action**; a PRO certificate is hidden from staff (list and PDF 404). `learning_certificate_http_test.go`: finishing every lesson issues one certificate, readable as a PDF by the student, parents, teachers and principal but not by another family or school. `platform/media/s3_test.go`: S3 on and off against a fake S3. | `services/learning` |
| Premium package purchase | `learning_package_http_test.go` (`TestLearning_PremiumPackageOrder`): the default price list is ₹20,000 / 40,000 / 50,000; only the admin reads or sets the price list and a school's own prices (every school role 403), a price outside ₹1 to the cap is 400, own prices need a reason, the principal sees the school's price and the list price but not the reason, another school keeps the price list; only the principal (or the admin) orders, lists, pays and cancels (teacher, accountant, student, parent 403; another school's principal 403/404; another school's order 404); years must be 1 to 3; a second open order is 409; the amount is fixed at ordering (a later price change leaves it); with no UPI ID paying is 409, a bad reference 400, the reference is stored normalised and used once across schools (409); approving before payment or twice is 409; approval runs the package 3 years minus a day and students then see the Premium course, the other school's do not; ordering again extends after the current end; a refusal needs a reason and changes nothing; cancel only before paying; moving the clock past the last day switches the package off and hides the course; the principals get an in-app notice; every step is in the school's audit trail. Web: `learning.test.tsx` (the principal's plans with a concession and ordering; paying an open order and cancelling; the admin's own prices with a reason and the price list; approving an order). | `services/learning` |
| Session limits | `services/auth/auth_service_test.go`: a session lasts the idle time and a background refresh does not extend it; Continue (`extend`) gives another idle period, never past the hard end; no access token outlives its session; `EndAllSessions` (run at start-up) makes every old access token and refresh token fail. `config_test.go`: an idle time over 1h, an access token over 1h or keeping sessions across a restart in production is refused. `backend_gaps_http_test.go`: the kept cookie lasts to the hard end, otherwise it is a browser-session cookie; Continue through the cookie; "sign out here" ends only this device (another user's token is ignored). Web: `session-timeout.test.tsx` (asked 5 minutes before, Continue extends, no answer signs out with a note, no Continue at the hard end) and `client.test.ts` | `services/auth`, `web/src/components/SessionTimeout.tsx` |
| Record formats and same-standard moves | `formats_http_test.go`: divisions must be a standard (Nursery to 12) and a letter, and are stored as 4-A; admission numbers, roll numbers, gender, blood group and names are checked and normalised; an admission number is unique whatever its case; academic years are `2026-27`. `standard_wide_http_test.go`: a move to another standard (or a mixed batch) is refused, and so is a student edit or a division edit that would change the standard. Web: `forms.test.tsx` (standard and division are drop-downs, no grade level box, roll and admission number patterns) | `util/formats.go`, `services/operations`, `services/student` |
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
6. Regenerate the Postman collection:
   `UPDATE_POSTMAN=1 go test ./src/web -run TestPostmanCollectionIsUpToDate`.
   `TestPostmanCollectionCoversEveryRoute` fails until the route is in it.
   If `TestPostmanCollectionRunsAgainstTheAPI` fails, give the request real
   values in `pmOverrides` (see `docs/postman/README.md`).

## 5. Postman and newman

`docs/postman/vidhya-service.postman_collection.json` holds every route. It
is generated from the code and checked by four tests:

| Test | Proves |
|------|--------|
| `TestPostmanCollectionCoversEveryRoute` | No route is missing |
| `TestPostmanCollectionIsUpToDate` | The committed file matches the generator |
| `TestPostmanCollectionRunsAgainstTheAPI` | All 259 requests, in order, get their expected status from the real handlers (no 5xx anywhere) |
| `TestPostmanCollectionMatchesRoutes` | Every request calls a real route; the 9 negative checks accept no 2xx |

Folder **27 - Negative checks (must be refused)** asserts refusals: no token,
a garbage token, a parent reading every student, the audit log or another
school, malformed JSON. A live run with newman against Postgres:

```bash
APP_MFA_REQUIRED_ROLES=none make run   # local only
npx newman run docs/postman/vidhya-service.postman_collection.json \
  -e docs/postman/vidhya-service-local.postman_environment.json
```

The first live run found two bugs that SQLite could not show. The
timetable accepted `dayOfWeek: 10`, which only Postgres's CHECK constraint
refused: the service now checks the day, period and times itself. Finishing
a two-factor enrolment after `MFA_ENCRYPTION_KEY` changed gave a 500: it now
gives a 400 asking the user to set up again.

## 5a. Logs and correlation IDs

`src/web/correlation_test.go`, `src/requestid`, `src/logger` and
`src/db/sqllog_test.go` prove:

- each request gets its own ID, kept from a safe `X-Request-Id` and replaced
  when the header is unsafe;
- exactly one access line per request, with the route template, the status
  and the caller (`userId`, `role`, `schoolId`), and no query string or
  token;
- the right level for each event: WARN for 401, 403 and 429, ERROR for 5xx
  and panics, all under the request's ID, which the error body also carries;
- audit rows and queued emails keep the request's ID, and the mail
  dispatcher logs a failure under it;
- SQL errors are logged without values, including for raw `Scan` queries;
- health checks are not logged.

## 5b. The UI robot

`tools/robot/robot.js` signs in as one role and clicks through the web
UI like a person: every menu page and tab, every picker, then every action
form, which it fills with sensible values and saves. It reports each form
that did not save (with the message shown), anything the browser would not
accept, HTTP and browser errors, and any ID on screen. It writes data, so it
runs only against a local copy (it refuses another address unless
`ROBOT_WRITES_OK=1`), and it skips actions that delete, lock people out or
alert families.

```sh
cd web && npx vite --port 3000          # UI proxied to a local API with the Green Valley seed
ROLE=TEACHER DEMO_PASSWORD=... node tools/robot/robot.js
ROLE=ADMIN ADMIN_EMAIL=... ADMIN_PASSWORD=... node tools/robot/robot.js
```

Run it for ADMIN, PRINCIPAL, TEACHER, ACCOUNTANT, PARENT and STUDENT. A
refusal for a duplicate or a date the robot made up is the server doing its
job; look for forms that stay open with no message, free-text boxes where a
choice belongs, IDs on screen and messages nobody can act on. Its first
run found, and `web/src/test/robot-fixes.test.tsx` now pins:

- a saved record (homework, exam, subject, holiday …) left the form open,
  because a result with `createdAt` was taken for one worth showing;
- leave asked the teacher or student to pick who it was for; a principal's
  own leave failed on a database constraint (now a clear 400: leave is kept
  for students and teachers);
- a parent saw Aadhaar and category boxes they may not fill, and typed a
  meeting's ID to answer an invitation;
- exit reasons, data-request and child-protection statuses, consent
  checks and custom-role permissions were free text, not choices;
- activity in-charges, the child-protection officer and staff leavers
  were picked from everyone, students and parents included;
- a grading band could take a grade longer than an exam result can hold;
- a fee-plan clash named divisions by ID; a slot message read "3h20m0s";
- errors the person can fix said "Something went wrong" with a support
  reference, and spoke in field names ("endsAt").
