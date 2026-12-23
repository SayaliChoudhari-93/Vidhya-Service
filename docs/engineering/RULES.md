# Vidhya Service — Engineering Rules

These are the non-negotiable rules for this codebase. Vidhya is a
multi-school ERP: one deployment holds the data of many schools, and that
data is mostly about **children**. A single security mistake exposes every
school on the platform, so these rules win over deadlines.

Each rule has an ID. Rules marked **[auto]** are enforced on every push and
pull request by `go run ./tools/rulecheck` and/or the test suite
(`go test ./...`); a failing check blocks the merge. Rules marked
**[review]** are checked by the reviewer using
[`CODE_REVIEW.md`](CODE_REVIEW.md).

A rule may be waived only on a single line, with a reason, using
`// rulecheck:allow <RULE-ID> <reason>`. Every waiver needs reviewer approval.

---

## 1. API security can never be compromised

| ID | Rule | Enforcement |
|----|------|-------------|
| SEC-01 | Every endpoint requires a valid access token, **except** the reviewed public list: `/health`, `/version`, `/v1/auth/login`, `/v1/auth/mfa/verify`, `/v1/auth/refresh`, `/v1/auth/password-reset/request`, `/v1/auth/password-reset/confirm`. Routes are registered only through `route()` / `bulkRoute()` in `src/web/router.go`, which always apply `AuthMiddleware` + `RequireRoles`. | [auto] rulecheck + `TestEveryProtectedRouteRequiresAuthentication` |
| SEC-02 | Every protected route declares an explicit, non-empty role list. | [auto] rulecheck + `RequireRoles` panics on an empty list |
| SEC-03 | Tokens: HS256 only, issuer and expiry required, purpose-typed (an MFA challenge token is never an access token), and checked live against the user row (active, role, school, `token_version`) on every request. Never decode a JWT without `util.ParseAccessToken`. | [auto] `src/util/security_test.go`, `auth_http_test.go` |
| SEC-04 | No secrets in the repository: no `.env`, keys, tokens, passwords or DB URLs with passwords. Use environment variables / a secret manager. | [auto] rulecheck |
| SEC-05 | TLS verification is never disabled (`InsecureSkipVerify`). | [auto] rulecheck |
| SEC-06 | Security randomness comes from `crypto/rand` only. | [auto] rulecheck |
| SEC-07 | Credential-guessing surfaces (login, MFA verify, refresh, reset) stay behind the stricter auth rate limiter; accounts lock after repeated failures; login errors are identical for "no such user" and "wrong password". | [auto] `TestRateLimits`, `TestHTTPLockoutAndUnlock` |
| SEC-08 | Error responses never contain stack traces, SQL, driver errors or internal messages. Return `apperrors` values; unexpected errors become a generic 500. | [auto] `TestErrorsNeverLeakInternals` · [review] |
| SEC-10 | Two-factor sign-in is **mandatory for `ADMIN`, `PRINCIPAL` and `TEACHER`**. It is the default for `APP_MFA_REQUIRED_ROLES`, and production refuses to start if any of these roles is removed. Until they enrol, these users can call only the `/v1/auth/*` enrolment endpoints and get no refresh token. Students and parents can opt in. A TOTP code is accepted only once; recovery codes are one-time and stored only as hashes. | [auto] `TestMFAMandatoryForStaffByDefault`, `TestTOTPCodeCannotBeReused`, `TestRecoveryCodesSignInOnceEach`, `src/config/config_test.go` |
| SEC-09 | Production config is validated at start-up (strong JWT and MFA keys, no `*` CORS origin, DB TLS on, real SMTP, default seed password changed). Do not weaken `config.validate()`. | [review] |
| SEC-11 | Passwords are hashed with `bcrypt.DefaultCost`. `util.UseFastPasswordHashingForTests` exists only to keep the test suites fast and may be called only from `_test.go` files. | [auto] rulecheck, `TestProductionPasswordCost` |

## 2. Role-based access control

| ID | Rule | Enforcement |
|----|------|-------------|
| RBAC-01 | Roles: `ADMIN` (platform operator — can do everything for every school), `PRINCIPAL` (everything inside their own school except creating principals/schools), `TEACHER` (only the class divisions they are allocated to), `STUDENT` (only themselves), `PARENT` (only their linked children), `ACCOUNTANT` (fees of their own school), `STAFF` (only what their custom roles grant, see RBAC-08). | [auto] `TestRBACPolicyMatrix`, `tenant_isolation_test.go` |
| RBAC-06 | **Divisions.** A class row is one division (standard `name` + `section`, e.g. 2-B). A teacher is allocated to a division only as its class teacher (`classes.class_teacher_id`) or as a subject teacher (`class_subjects.teacher_id`); timetable slots alone do not grant access. Every teacher-reachable handler checks the division (`requireTeachesClass`, `requireTeachesExam`, `requireClassVisible`, `CanAccessStudent`), and every list is filtered with `visibleDivisions` + `divisionFilter`. A new teacher route needs a case in `TestTeacherSeesOnlyAllocatedDivisions`. | [auto] `division_isolation_http_test.go`, `divisions_http_test.go` |
| RBAC-07 | Records written for a division (attendance, marks) must name students who are in that division now (`requireStudentsInClass`, `requireStudentsInExamClass`), whoever writes them. | [auto] `TestAttendanceAndMarksStayInTheStudentsDivision` |
| RBAC-02 | The approved role list for every endpoint is frozen in `expectedRBAC` (`src/web/router_security_test.go`). Changing who can call an endpoint means changing that table in the same PR, so the change is visible and reviewed. | [auto] `TestRBACPolicyMatrix` |
| RBAC-03 | `ADMIN` must be allowed on every endpoint, except the complaint box (`/complaints`, `/me/complaints`): a child or parent reports abuse there in confidence, and only the filer, the principal and trustees (`complaints.handle`) may read it. The exception list is `adminExcluded` in `router_security_test.go`; adding to it needs a security review. | [auto] `TestRBACPolicyMatrix` |
| RBAC-04 | Role checks at the router are coarse. Row-level rules live in the handler: students/parents through `studentScope` / `CanAccessStudent` / `requireClassVisible`; teachers through `requireTeachesClass` / `requireTeachesExam`. | [auto] tests · [review] |
| RBAC-05 | Only `ADMIN` can manage `ADMIN`/`PRINCIPAL` accounts; nobody manages their own account through the admin endpoints. | [auto] `TestRowLevelAccess` |
| RBAC-08 | **Custom roles.** A school's own roles (substitute teacher, temporary librarian) are held only by `STAFF` users. Only `ADMIN` creates a custom role, creates a STAFF user or assigns, revokes or switches off a role; every such change is audited. A role holds permissions from the fixed catalogue in `src/model/custom_role.go` only (never user, fee-setting or school management). An assignment names its divisions (or all) and an end date at most 366 days ahead. STAFF reaches a route only through `permRoute` with the permission it needs, and only for the divisions that permission is assigned for; grants are read on every request so revocation is immediate. A new STAFF-reachable route needs a `permRoute` entry and a case in `TestCustomRoles_NoAssignmentNoAccess`. | [auto] `staff_http_test.go`, `TestRBACPolicyMatrix`, `staff_service_test.go` |

## 3. Tenant (school) isolation

| ID | Rule | Enforcement |
|----|------|-------------|
| TEN-01 | A handler under `/v1/schools/{school_id}` gets the school only from `resolveSchoolID(r)`, which forbids non-admins from using any school but the one in their token. Never read `mux.Vars(r)["school_id"]` directly. | [auto] rulecheck |
| TEN-02 | Every other ID taken from the path **or body** (student, class, exam, fee, user, …) is proved to belong to that school with `own(ctx, a, schoolID, ref…)` (404 if not), or is passed to a service method together with `schoolID` that scopes its query by school. | [auto] rulecheck + `TestTenantIsolation` |
| TEN-03 | Every query on tenant data filters by `school_id` (or by a parent row that does). New tenant tables carry a `school_id` column and an index on it. | [review] |
| TEN-04 | Cross-tenant probes return **404**, not 403, so IDs from other schools are not confirmed to exist. | [auto] `TestTenantIsolation` |

## 4. Data protection (DPDP Act 2023 — children's data)

| ID | Rule | Enforcement |
|----|------|-------------|
| DATA-01 | Secret fields (`PasswordHash`, `MFASecret`, `TokenHash`, …) are tagged `json:"-"`. Handlers return view structs, never raw models with secrets. | [auto] rulecheck |
| DATA-02 | Passwords: bcrypt; policy in `util.ValidatePasswordPolicy`. Refresh/reset tokens are stored only as SHA-256 hashes. TOTP secrets are AES-256-GCM encrypted. | [auto] tests |
| LOG-01 | Never log passwords, tokens, OTPs, secrets, or full email bodies. Mask emails with `notify.MaskEmail`. | [auto] rulecheck |
| LOG-02 | One correlation ID per request (`requestId`), on every log line, in the error body, in audit rows and queued emails. Log through `InfoCtx`/`WarnCtx`/`ErrorCtx(ctx, …)` in request code; background jobs use `requestid.ForJob`. Never log SQL values, request bodies or query strings. | [auto] `correlation_test.go`, `sqllog_test.go` |
| DATA-03 | Personal-data exports, consents and deletions go through the compliance service and are audited. | [review] |
| DATA-04 | Sensitive admin actions (user (de)activation, MFA reset, unlock, onboarding, role changes) write an audit record. | [review] |
| DATA-05 | **Every write is audited.** Each POST/PUT/PATCH/DELETE route goes through `AuditWrites` (wired inside `route`/`permRoute`/`bulkRoute`/`publicAuth`), which records who (user id and role), what (route template, method, entity, created id), where (school, path ids, query keys), when, request id and outcome (SUCCESS, DENIED, REJECTED, ERROR). Refused attempts are recorded too. Request bodies are **never** stored, so passwords and personal data stay out of the log. A new write route is covered automatically; `TestEveryWriteRouteIsAudited` fails if one is not. | [auto] `audit_writes_test.go` |
| DATA-06 | **Who reads which personal field** is fixed in `docs/architecture/sensitive-data.md`. Date of birth only to ADMIN, PRINCIPAL, the **class teacher**, the student and their parent. Address and blood group: never to ACCOUNTANT, and to teachers only on a single student's record, not in lists. Every handler that returns student records passes them through `limitStudentFields`/`limitStudentList`. Parents' phone and email go to teachers of the student and to the ACCOUNTANT only for students with fees due. | [auto] `sensitive_test.go`, `TestTeacherListsCarryNoAddresses` |
| DATA-07 | **Reads of sensitive data are audited.** A response carrying a student's date of birth, address, blood group, Aadhaar (masked or revealed), category or medical data writes one `SENSITIVE_READ` audit row per request naming the fields and every student returned; downloads of the full record count; a reveal records its reason. Phone and email are not logged. Only ADMIN and PRINCIPAL read the audit log. | [auto] `TestSensitiveReadsAreAudited`, `TestSensitiveProfileReadsAndRevealsAreAudited` |
| DATA-08 | **Aadhaar, category and medical details are encrypted at rest** (`services/sensitive`, AES-256-GCM under `PII_ENCRYPTION_KEY`, bound to student and field) and never stored, logged or returned in plain form except: Aadhaar masked `XXXX-XXXX-1234`; the full number only through the audited reveal with a reason (ADMIN, PRINCIPAL). New fields of this kind go in `student_sensitive_profiles`, never in plain columns. | [auto] `services/sensitive` tests, `TestSensitiveProfileRolesAndMasking` |
| DATA-09 | **Personal data is erased one year after leaving** (`services/retention`): a new table holding personal data must be added to the erasure in `RetentionRepository`, and the academic record listed in `sensitive-data.md` is what stays. Audit logs are kept `auditLogYears` (1–10, default 3). A parent barred by a court order (`parent_access_blocks`) must be excluded from every query that links a parent to a child. | [auto] `services/retention` tests, `TestParentBlock` + [review] |
| DATA-10 | **Category, Aadhaar and health data drive nothing else.** Only the sensitive-profile and export handlers (`handlers_sensitive.go`, `handlers_compliance.go`) may use `SensitiveService` or import `services/sensitive`; category can never filter, sort or allot divisions, seating or anything else (Art. 14, 15). Disability `accommodations` are in the same encrypted profile and visible to the child's teachers. | [auto] rulecheck DATA-10 |
| DATA-11 | **Legal duties have a home in the app** (`docs/architecture/legal-compliance.md`): a consent records the privacy-notice version, the method and how the parent was verified, and every change is kept in `consent_history`; data-rights requests and grievances carry a 90-day `due_on`; security incidents carry the CERT-In (6 h) and Board (72 h) deadlines and cannot close without both reports; child-protection concerns are encrypted and read only by the principal and the designated officer, every read audited. Do not add a second way around them. | [auto] `legal_compliance_http_test.go`, `services/privacy`, `services/childprotection` tests |
| DATA-12 | **The audit log is tamper-evident.** `audit.Recorder.Seal` seals each finished UTC day per school with a SHA-256 hash chained to the previous day; never update or delete `audit_logs` rows except through the retention purge, which marks the seals purged. Adding a column to `AuditLog` means adding it to `rowCanonical`, which changes future seals only. | [auto] `platform/audit` tests, `TestAuditLogSealsDetectTampering` |
| DATA-13 | **Approved fees are locked.** Any new code that creates or changes a fee item, plan or policy of an academic year calls `checkUnlocked` first (409 once the year's fees are approved); billing from approved plans is not a change. | [auto] `TestFeeApprovalLock`, `TestFeeApprovalLocksTheYear` |

## 5. Code structure

| ID | Rule | Enforcement |
|----|------|-------------|
| LAY-01 | Layering: `web` (HTTP, auth, scoping) → `services` (business rules) → `repository` (SQL). Handlers do not use gorm directly. | [auto] rulecheck |
| SQL-01 | SQL is parameterised (`?` placeholders). Never build SQL with `+` or `fmt.Sprintf`. | [auto] rulecheck |
| DB-01 | Liquibase changelogs in `sql/changelogs/` are append-only. Never edit or delete an applied file; add `NNN-description.sql`. | [auto] rulecheck `-base` (CI) |
| DB-02 | Multi-row writes that must succeed together run in one transaction (see `onboarding.Service`). | [review] |
| DB-03 | Every changeset from `020` on has a `--rollback`. CI rolls them all back and re-applies them (`scripts/test-postgres.sh`). Changesets 001-019 predate the rule and are recovered by point-in-time restore ([runbook](../operations/database-changes.md)). | [auto] rulecheck + CI round trip |
| DB-04 | A column that names another tenant-owned row also carries `school_id`, and a composite foreign key `(col, school_id)` points at the parent's `UNIQUE (id, school_id)` (changelog 021), so the database refuses cross-school links. | [review] + `TestDatabaseRefusesCrossSchoolLinks` |
| API-01 | Request bodies are decoded with `util.DecodeJSON` (size-limited); list endpoints are paginated; bulk endpoints are capped and accept `Idempotency-Key`. | [review] |
| API-02 | Every API change updates `apiDocs` in `src/web/openapi_test.go` and regenerates `docs/api/openapi.yaml` (`UPDATE_OPENAPI=1 go test ./src/web -run TestOpenAPIFileIsUpToDate`); regenerate the Postman collection (`UPDATE_POSTMAN=1 go test ./src/web -run TestPostmanCollectionIsUpToDate`), which must cover every route and run clean. | [auto] `TestOpenAPIDocumentsEveryRoute` + `TestOpenAPIFileIsUpToDate` + `TestPostmanCollectionCoversEveryRoute` + `TestPostmanCollectionRunsAgainstTheAPI` |
| NOTIF-01 | Emails are only sent through the transactional outbox (`notify.Outbox`), never inline from a request. | [review] |
| NOTIF-02 | All email is sent from `MAIL_FROM` on a domain we own with SPF, DKIM and DMARC ([setup](../operations/email-domain.md)). Production refuses a missing, invalid or non-deliverable sender domain. | [auto] `src/config/config_test.go` |

## 6. Tests

| ID | Rule | Enforcement |
|----|------|-------------|
| TEST-01 | Every new endpoint ships with: an authorised happy-path test, a wrong-role test, and a cross-school test. New routes automatically fail `TestRBACPolicyMatrix` until added to `expectedRBAC`. | [auto] + [review] |
| TEST-02 | Every bug fix ships with a test that fails without the fix. | [review] |
| TEST-04 | The route sweeps (`*_sweep_test.go`, `TestRBACPolicyMatrix`, `TestEveryProtectedRouteRequiresAuthentication`) walk every registered route and must never get a skip list or exclusion. A route that fails a sweep is fixed, not exempted. See `docs/engineering/TESTING.md`. | [review] |
| TEST-05 | A feature that changes what a person can do updates their persona test (`personas_http_test.go`) and `docs/architecture/role-review.md`. | [review] |
| TEST-03 | `go vet`, `gofmt`, `go test ./...`, `govulncheck` and `rulecheck` pass before merge. | [auto] CI |

---

## 7. Web UI (`web/`)

The UI is a convenience, never a security boundary: the server enforces every rule above on every call. The UI must still not leak, mislead or offer doors the server will refuse.

| ID | Rule | Enforcement |
|----|------|-------------|
| UI-01 | Every API operation in `docs/api/openapi.yaml` is placed on a UI screen in `web/src/nav.ts`, or listed in `NOT_CALLED` with a reason. Every role reaches every operation its `x-roles` allow, and no menu item is shown to a role the operation refuses. | [auto] `web/src/test/coverage.test.ts` |
| UI-02 | Menus follow the role, the STAFF member's custom-role permissions (`GET ~/me/permissions`) and the school's module switches (`GET ~/settings`). The complaint box is never shown to teachers, accountants or the platform admin. | [auto] `coverage.test.ts`, `screens.test.tsx` |
| UI-03 | Tokens: the access token is kept in memory and `sessionStorage` only (never `localStorage`, a script-set cookie or a URL) and sent only in the `Authorization` header. The refresh token exists only when the user ticks "Keep me signed in", and then only as the server's httpOnly, `SameSite=Strict` cookie (sign-in sends `X-Refresh-Transport: cookie`); page scripts never see it, and `localStorage` holds only the choice (`vidhya.keep`). Signing out of a kept session calls logout so the server clears the cookie. Downloads (CSV, PDF) are fetched with the header, never through a URL carrying a token. | [auto] `client.test.ts` + [review] |
| UI-04 | Tokens from email links (`?token=`) are removed from the address bar and history as soon as the page reads them. Pages set `referrer: no-referrer`. | [auto] `screens.test.tsx` |
| UI-05 | Show sensitive data only as the API returns it (masked Aadhaar, role-filtered DOB and medical fields). The UI never caches responses in storage and never unmasks anything itself; a reveal is always the audited API call. | [review] |
| UI-06 | Every error shows the server's message and the `requestId` as a "reference for support". Passwords, codes and tokens are never logged or shown again after entry (recovery codes once, at creation). | [auto] `screens.test.tsx` + [review] |
| UI-07 | Status is never shown by colour alone: every chip carries a word. Text meets 4.5:1 contrast, tap targets are at least 44px, every control has an accessible name. | [review] |
| UI-08 | Generated files are never edited by hand: `web/src/api/catalog.gen.json` (`npm run gen`), `docs/ui/api-inventory.md` (`UPDATE_INVENTORY=1`). CI fails when they are stale. | [auto] CI `web` job |
| UI-09 | No third-party requests from the page (no CDN fonts, scripts or analytics). | [review] |

---

### Running the checks locally

```bash
make check          # fmt + vet + test + rulecheck
make rulecheck      # rules only
cd web && npm run check   # UI: generated files, coverage, types, tests, build
```
