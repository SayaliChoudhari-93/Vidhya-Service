# Vidhya Service

Vidhya Service is the backend for a multi-school ERP: student management,
attendance, and exams/marksheets, with role-based access control (RBAC) for
five roles — **Admin**, **Principal**, **Teacher**, **Student**, **Parent**.

Phase 1 scope (this repo, today):

- Go (Golang) REST API, PostgreSQL only. Redis and Kafka are wired in but
  **disabled by default** — nothing in phase 1 requires them.
- Local JWT auth (no external identity provider). Bcrypt password hashing.
  Two-factor sign-in (authenticator app + one-time recovery codes) is
  mandatory for ADMIN, PRINCIPAL and TEACHER.
- Multi-tenant: every academic record is scoped to a `school_id`; an `ADMIN`
  can see all schools, everyone else only their own.
- The web UI lives in `web/` (React + TypeScript + Vite), in this repo so a
  change to the API and the screens that use it land in one pull request.
  See §3.5.

---

## 1. Architecture at a glance

```
src/
├── main.go              entrypoint, graceful shutdown
├── app/                 wiring: config → db → repos → services, seed admin
├── config/               env-var configuration (see .env.example)
├── db/                    Postgres connection (GORM)
├── cache/                 optional Redis client (REDIS_ENABLED)
├── messaging/             optional Kafka producer (KAFKA_ENABLED)
├── model/                 domain structs (School, User, Student, ...)
├── repository/            GORM data access, one file per aggregate
├── services/              business logic, one package per module (auth,
│                          school, academic, student, teacher, parent,
│                          attendance, exam, grading, calendar, operations,
│                          fees, compliance, analytics, onboarding, ...)
├── platform/              audit log, email outbox (notify), idempotency, metrics
├── web/                   HTTP layer: router, middleware (auth/RBAC/CORS),
│                          handlers per resource
├── util/                  JWT, password hashing, pagination, JSON helpers
├── logger/, apperrors/, requestid/   cross-cutting concerns
└── testutil/              test databases (SQLite, or migrated Postgres) and seed helpers
sql/
├── dbchangelog.xml        Liquibase root changelog (includeAll)
├── liquibase.properties   connection template (envsubst'd at container start)
└── changelogs/            001..016, append-only, ordered by FK deps
devops/
├── local/                docker-compose.yml + Postgres/Liquibase/Redis images
└── aws/                  CloudFormation for phase 2 (Aurora/ElastiCache/MSK)
```

Request flow: `router.go` → `AuthMiddleware` (parses JWT) → `RequireRoles`
(RBAC) → handler → service (validation + business rules) → repository (GORM)
→ Postgres. Multi-tenancy is enforced by `resolveSchoolID()` in
`src/web/scope.go`, which checks the `{school_id}` path param against the
caller's JWT claims before any handler logic runs.

---

## 2. Prerequisites

- Go 1.26.12 (pinned in `go.mod`; with `GOTOOLCHAIN=auto`, which the Makefile
  sets, Go fetches it automatically)
- Docker + Docker Compose (for local Postgres/Redis, and `make test-postgres`)
- `curl` (or Postman) to exercise the API

---

## 3. Running locally

### 3.1 Start Postgres (+ optional Redis)

```bash
cp devops/local/.env.example devops/local/.env   # first time only
make local-up          # starts postgres + redis containers
make migrate           # applies sql/changelogs via Liquibase (idempotent)
```

> Postgres publishes on **host port 55432** (not 5432) and Redis on
> **63790** (not 6379), so this stack won't collide with any other local
> Postgres/Redis you might already be running. Adjust in
> `devops/local/docker-compose.yml` if you'd rather use the standard ports.

Verify the schema landed:

```bash
docker exec vidhya_postgres psql -U appuser -d vidhyadb -c '\dt'
# schools, users, classes, subjects, students, teachers, attendance, exams,
# exam_results, fee_items, audit_logs, mfa_recovery_codes, ... (41 app tables)
# plus databasechangelog and databasechangeloglock
```

### 3.2 Run the Go service

```bash
cp .env.example .env      # first time only
set -a; source .env; set +a
go run ./src
```

or simply `make run` (after sourcing `.env`). You should see:

```
[INFO] Connected to Postgres at localhost:55432/vidhyadb
[INFO] Redis is disabled (REDIS_ENABLED=false) - skipping connection
[INFO] Kafka is disabled (KAFKA_ENABLED=false) - skipping connection
[INFO] Seeded default admin user: email=admin@vidhya.local (password is not logged)
[INFO] Vidhya Service listening on :8080/vidhyaservice
```

The service seeds a default `ADMIN` user (`admin@vidhya.local` /
`Vidhya@Local1`, overridable via `SEED_ADMIN_EMAIL`/`SEED_ADMIN_PASSWORD`) on a
fresh database, so you can log in immediately without touching SQL.

**Change `JWT_SECRET` and the seed admin password before using this outside
your own machine.**

**Two-factor sign-in.** By default ADMIN, PRINCIPAL and TEACHER must use an
authenticator app. The first login answers `mfaSetupRequired: true` with a
token that only works for `/v1/auth/*`: call `POST /v1/auth/mfa/setup`, add
the secret to an authenticator app, then `POST /v1/auth/mfa/enable` with a
6-digit code. That returns a full session and 10 recovery codes (shown once).
Later logins answer `mfaRequired: true` and an `mfaToken`; finish with
`POST /v1/auth/mfa/verify`. To skip this on your own machine only, set
`APP_MFA_REQUIRED_ROLES=none` in `.env` (refused outside `APP_ENV=local`/`test`).

### 3.3 Running from Cursor (or VS Code UI)

Prerequisites: **Docker Desktop** running, and the **Go** extension installed
in Cursor (`golang.go`).

**One-time setup**

```bash
cp devops/local/.env.example devops/local/.env   # if not done yet
cp .env.example .env
```

If you change root `.env`, update `.vscode/vidhya-app.env` too (same keys,
`KEY=value` format without `export` — the debugger reads that file).

**Option A — Terminal in Cursor** (`Ctrl+`` ` or **View → Terminal**)

```bash
make local-up
make migrate
set -a && source .env && set +a && make run
```

**Option B — Tasks** (**Terminal → Run Task…** or `Ctrl+Shift+P` → `Tasks: Run Task`)

| Task | What it does |
|------|----------------|
| `vidhya: docker up (postgres + redis)` | Starts Postgres + Redis |
| `vidhya: migrate (liquibase)` | Applies SQL migrations |
| `vidhya: run server (terminal)` | Runs `go run ./src` with `.env` |
| `vidhya: start full stack` | All three in order |

**Option C — Run and Debug** (left sidebar **Run and Debug** icon, or `Ctrl+Shift+D`)

1. Choose **Vidhya Service (debug)** — starts Docker Postgres/Redis, then
   launches the API with breakpoints.
2. Or **Vidhya Service (debug, skip docker)** if containers are already up.

When healthy you should see logs like `Vidhya Service listening on :8080/vidhyaservice`.

**Smoke test** (browser or terminal):

```bash
curl -s http://localhost:8080/vidhyaservice/health
```

Login: `admin@vidhya.local` / `Vidhya@Local1` → `POST http://localhost:8080/vidhyaservice/v1/auth/login`

**Postman:** import `docs/postman/vidhya-service.postman_collection.json` and
`docs/postman/vidhya-service-local.postman_environment.json`. The collection
has every route (248 routes in 259 requests). It is generated from the code,
and a test runs it against the API on every push. Run **00 - Start here →
Login (admin)**, then any request, or the whole collection with the Collection
Runner. Start the service with `APP_MFA_REQUIRED_ROLES=none` to skip
two-factor sign-in locally. See `docs/postman/README.md`.

### 3.4 Stopping / resetting

```bash
make local-down    # stop containers, keep data volume
make local-reset   # stop + delete the Postgres volume (fresh DB next time)
```

### 3.5 The web UI (`web/`)

Needs Node 22. With the API running on `:8080`:

```bash
cd web
npm ci
npm run dev        # http://localhost:3000, proxies /vidhyaservice to :8080
```

Sign in as `admin@vidhya.local` (start the API with `APP_MFA_REQUIRED_ROLES=none`
to skip two-factor sign-in locally), choose a school in the top bar, or create
one under **Platform**. Email links (`/reset-password`, `/accept-invite`) open
the UI's own pages because `APP_PUBLIC_URL` defaults to `http://localhost:3000`.

| Command | What it does |
|---------|--------------|
| `npm run gen` | Regenerates `src/api/catalog.gen.json` from `docs/api/openapi.yaml`. Run it after regenerating the spec. |
| `npm test` | Unit and screen tests, including the coverage test: every API operation is on a screen for every role allowed to call it |
| `npm run check` | What CI runs: generated files current, typecheck, tests, production build |

How it is built:

- `src/nav.ts` is the map from the design (side-menu sections → pages →
  horizontal tabs → API operations). Menus are filtered by role, STAFF
  permissions and the school's module switches.
- Most tabs are generic: lists load into tables, writes open forms built
  from the request schema, IDs are picked from real records.
- Daily jobs have hand-built screens: dashboards per role, attendance
  register, marks entry, fee counter, inbox, family concerns, complaint box,
  two-factor setup.
- Rules for the UI: `docs/engineering/RULES.md` §7. Where every API lives in
  the UI: `docs/ui/api-inventory.md`. What the backend still needs:
  `docs/ui/pending-backend.md`.

---

## 4. API quick-start (curl)

Base URL: `http://localhost:8080/vidhyaservice`

This walkthrough uses the admin account directly, so run the service with
`APP_MFA_REQUIRED_ROLES=none` (local only; see 3.2), or finish the 2FA steps
first and use the token from `/v1/auth/mfa/verify`.

```bash
BASE=http://localhost:8080/vidhyaservice

# 1. Log in as the seeded admin
TOKEN=$(curl -s -X POST $BASE/v1/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"email":"admin@vidhya.local","password":"Vidhya@Local1"}' \
  | python3 -c "import sys,json;print(json.load(sys.stdin)['accessToken'])")

# 2. Create a school
SCHOOL_ID=$(curl -s -X POST $BASE/v1/schools \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"name":"Vidhya Public School","code":"VID-001","address":"MG Road, Pune"}' \
  | python3 -c "import sys,json;print(json.load(sys.stdin)['id'])")

# 3. Create a class and a subject
CLASS_ID=$(curl -s -X POST $BASE/v1/schools/$SCHOOL_ID/classes \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"name":"10","section":"A","academicYear":"2026-27"}' \
  | python3 -c "import sys,json;print(json.load(sys.stdin)['id'])")

SUBJECT_ID=$(curl -s -X POST $BASE/v1/schools/$SCHOOL_ID/subjects \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"name":"Mathematics","code":"MATH"}' \
  | python3 -c "import sys,json;print(json.load(sys.stdin)['id'])")

# 4. Create a student (this also provisions their login)
STUDENT_ID=$(curl -s -X POST $BASE/v1/schools/$SCHOOL_ID/students \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d "{\"firstName\":\"Riya\",\"lastName\":\"Sharma\",\"email\":\"riya@vidhya.local\",\"phone\":\"+919800000001\",\"password\":\"Student@123\",\"admissionNumber\":\"ADM-2026-001\",\"rollNumber\":\"1\",\"classId\":\"$CLASS_ID\"}" \
  | python3 -c "import sys,json;print(json.load(sys.stdin)['userId'])")

# 5. Mark attendance
curl -s -X POST $BASE/v1/schools/$SCHOOL_ID/attendance \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d "{\"studentId\":\"$STUDENT_ID\",\"classId\":\"$CLASS_ID\",\"date\":\"2026-08-16\",\"status\":\"PRESENT\"}"

# 6. Create an exam and record marks
EXAM_ID=$(curl -s -X POST $BASE/v1/schools/$SCHOOL_ID/exams \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d "{\"name\":\"Mid-Term Mathematics\",\"classId\":\"$CLASS_ID\",\"subjectId\":\"$SUBJECT_ID\",\"examType\":\"MID_TERM\",\"examDate\":\"2026-09-10\",\"maxMarks\":100}" \
  | python3 -c "import sys,json;print(json.load(sys.stdin)['id'])")

curl -s -X POST $BASE/v1/schools/$SCHOOL_ID/exams/$EXAM_ID/results \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d "{\"studentId\":\"$STUDENT_ID\",\"marksObtained\":87}"

# 7. Consolidated marksheet
curl -s $BASE/v1/schools/$SCHOOL_ID/students/$STUDENT_ID/marksheet \
  -H "Authorization: Bearer $TOKEN"
```

Every step returns `200`/`201`. Student and teacher accounts created without
a `password` get an invitation email instead (with `MAIL_DRIVER=log`, the
email is written to the service log).

---

## 5. Endpoint reference

The complete API (request and response bodies, errors, query parameters) is
[`docs/api/openapi.yaml`](docs/api/openapi.yaml), OpenAPI 3.0. Open it in
any OpenAPI viewer, or import it into Postman (**Import → File**). It is
generated from the code and a test fails if it is stale, so it always matches
the server (see 7.3).

Below is the summary. `…` stands for `/v1/schools/{school_id}`. Roles:
`staff` = ADMIN, PRINCIPAL · `teachers` = TEACHER · `any` = all five roles.
The role list is the first check only. Handlers then narrow access further:

- Everyone except ADMIN works only in their own school. An ID from another
  school answers `404`.
- A teacher can act only on the classes they teach.
- A student sees only their own records, and a parent only their linked
  children.

The enforced table is `expectedRBAC` in
`src/web/router_security_test.go`.

#### System

| Method | Path | Roles | What it does |
|---|---|---|---|
| GET | `/health` | public | Liveness and database check |
| GET | `/metrics` | admin, or `METRICS_TOKEN` | In-process request and login counters (JSON) |
| GET | `/v1/platform/health` | admin | Email queue (pending, oldest waiting, sent and failed in 24 h), locked accounts, active schools; `degraded` with reasons when emails are stuck or failing |
| GET | `/version` | public | Build version |

#### Auth

| Method | Path | Roles | What it does |
|---|---|---|---|
| POST | `/v1/auth/login` | public | Sign in with email and password |
| POST | `/v1/auth/logout` | any | Sign out everywhere |
| GET | `/v1/auth/me` | any | The signed-in user |
| POST | `/v1/auth/mfa/verify` | public | Second step of sign-in |
| POST | `/v1/auth/password-reset/confirm` | public | Set a new password from a reset or invitation link |
| POST | `/v1/auth/password-reset/request` | public | Email a password reset link |
| POST | `/v1/auth/password/change` | any | Change your password |
| POST | `/v1/auth/refresh` | public | Exchange a refresh token for a new session |

#### Two-factor sign-in

| Method | Path | Roles | What it does |
|---|---|---|---|
| POST | `/v1/auth/mfa/disable` | any | Turn 2FA off (password and current code) |
| POST | `/v1/auth/mfa/enable` | any | Finish enrolment with a code from the app |
| POST | `/v1/auth/mfa/recovery-codes` | any | Replace your recovery codes |
| POST | `/v1/auth/mfa/setup` | any | Start enrolment: get a secret for the authenticator app |
| GET | `/v1/auth/mfa/status` | any | Is 2FA on, required, and how many recovery codes are left |

#### Onboarding

| Method | Path | Roles | What it does |
|---|---|---|---|
| POST | `/v1/onboarding/schools` | admin | Onboard a whole school in one call |

#### Schools

| Method | Path | Roles | What it does |
|---|---|---|---|
| GET | `/v1/schools` | admin | List schools |
| POST | `/v1/schools` | admin | Create a school |
| GET | `/v1/schools/{school_id}` | any | Get a school |
| PUT | `/v1/schools/{school_id}` | staff | Update a school |
| DELETE | `/v1/schools/{school_id}` | admin | Delete a school |

#### Users

| Method | Path | Roles | What it does |
|---|---|---|---|
| GET | `…/notifications` | staff | Emails queued or sent for the school |
| GET | `…/users` | staff | List the school's accounts |
| POST | `…/users/{user_id}/activate` | staff | Reactivate an account |
| POST | `…/users/{user_id}/deactivate` | staff | Deactivate an account (signs it out everywhere) |
| POST | `…/users/{user_id}/invite` | staff | Resend the invitation email |
| POST | `…/users/{user_id}/mfa/reset` | staff | Reset a user's 2FA (lost phone) |
| POST | `…/users/{user_id}/unlock` | staff | Clear a sign-in lockout |

#### People

| Method | Path | Roles | What it does |
|---|---|---|---|
| POST | `…/parents` | staff | Create a parent |
| GET | `…/parents/{parent_id}/children` | staff, teachers, parents | A parent's linked children |
| POST | `…/parents/{parent_id}/children/{student_id}` | staff | Link a parent to a student |
| DELETE | `…/parents/{parent_id}/children/{student_id}` | staff | Unlink a parent from a student |
| POST | `…/principals` | admin | Create a principal (invited by email) |
| GET | `…/promotions` | staff | Promotion history |
| POST | `…/promotions` | staff | Move one student to another class (`toClassId`), or out of school (`graduate: true`) |
| POST | `…/promotions/bulk` | staff | Promote a whole class at year end, holding back the students listed in `holdBack` (idempotent) |
| GET | `…/students` | staff, teachers, accountant | List students |
| GET | `…/students/search?q=` | staff, teachers, accountant | Find a student by name, admission or roll number (teachers: their classes only) |
| POST | `…/students` | staff | Create a student |
| POST | `…/students/bulk-import` | staff | Import students from CSV |
| POST | `…/students/moves` | staff | Move students between divisions, with new roll numbers (all or nothing) |
| GET | `…/students/{student_id}` | any (own) | Get a student |
| GET | `…/students/{student_id}/parents` | staff, teachers of the student, accountant (fees due only) | Parents' name, phone and email |
| GET | `…/students/{student_id}/sensitive-profile` | all roles, sections by role | Aadhaar (masked), category/RTE, allergies, emergency conditions, medical notes. Encrypted at rest; reads audited |
| PUT | `…/students/{student_id}/sensitive-profile` | staff; parent (medical fields only, no approval) | Record or clear those fields |
| POST | `…/students/{student_id}/aadhaar/reveal` | staff | Full Aadhaar number, with a `reason`, audited |
| POST/DELETE | `…/students/{student_id}/exit` | staff | Student left (TC date, reason, TC number) / re-admitted. Login off at once; personal data erased a year later |
| POST/DELETE | `…/users/{user_id}/exit` | staff | Teacher or staff member left / stayed |
| GET | `…/departures` | staff | Who left and when their personal data is erased |
| POST, GET | `…/students/{student_id}/parent-blocks` | staff (teachers of the student: names only) | Bar a parent from a child (court order) / who is barred |
| POST | `…/students/{student_id}/parent-blocks/{block_id}/lift` | staff | Lift a block, with a reason |
| PUT | `…/students/{student_id}` | staff | Update a student |
| DELETE | `…/students/{student_id}` | staff | Deactivate a student |
| GET | `…/teachers` | staff | List teachers |
| POST | `…/teachers` | staff | Create a teacher |
| GET | `…/teachers/{teacher_id}` | staff | Get a teacher |
| PUT | `…/teachers/{teacher_id}` | staff | Update a teacher |
| DELETE | `…/teachers/{teacher_id}` | staff | Deactivate a teacher |

#### Me (the signed-in user)

| Method | Path | Roles | What it does |
|---|---|---|---|
| GET | `…/me/classes` | teacher | Classes I teach, with my subjects there |
| GET | `…/me/timetable` | teacher | My periods this week |
| GET | `…/me/children` | parent | Each child: class, attendance (30 days), fees due |
| GET | `…/me/leave-requests` | any | My leave requests (a parent's include their children's) |
| GET | `…/me/permissions` | any (STAFF) | What my custom roles allow today, and where |

#### Classes and subjects

| Method | Path | Roles | What it does |
|---|---|---|---|
| GET | `…/classes` | staff, teachers | List classes |
| POST | `…/classes` | staff | Create a class |
| GET | `…/classes/{class_id}` | any | Get a class |
| PUT | `…/classes/{class_id}` | staff | Update a class |
| DELETE | `…/classes/{class_id}` | staff | Delete a class |
| GET | `…/classes/{class_id}/subjects` | staff, teachers | Subjects of a class |
| POST | `…/classes/{class_id}/subjects` | staff | Assign a subject (and teacher) to a class |
| DELETE | `…/classes/{class_id}/subjects/{class_subject_id}` | staff | Remove a subject from a class |
| GET | `…/subjects` | staff, teachers | List subjects |
| POST | `…/subjects` | staff | Create a subject |
| PUT | `…/subjects/{subject_id}` | staff | Update a subject |
| DELETE | `…/subjects/{subject_id}` | staff | Delete a subject |

#### Attendance

| Method | Path | Roles | What it does |
|---|---|---|---|
| POST | `…/attendance` | staff, teachers | Mark one student's attendance |
| POST | `…/attendance/bulk` | staff, teachers | Mark a whole class |
| DELETE | `…/attendance/{attendance_id}` | staff, teachers | Delete an attendance record |
| GET | `…/classes/{class_id}/attendance` | staff, teachers | A class's attendance on a date |
| GET | `…/students/{student_id}/attendance` | any | A student's attendance |
| GET | `…/students/{student_id}/attendance/export.csv` | any | Download attendance as CSV |
| GET | `…/students/{student_id}/attendance/summary` | any | Attendance totals and percentage |
| GET | `…/teacher-attendance` | staff | Staff attendance |
| POST | `…/teacher-attendance` | staff | Mark staff attendance |

#### Exams and marks

Marks stay hidden from students and parents until the principal
**publishes** the exam; published marks are frozen (no entry, correction or
deletion) until it is unpublished, and both actions are audited. The report
card groups marks by subject for an academic year, with totals, grades,
attendance and the class teacher's remark, and is also served as a PDF.

| Method | Path | Roles | What it does |
|---|---|---|---|
| GET | `…/classes/{class_id}/exams` | any | Exams of a class |
| POST | `…/exams` | staff, teachers | Schedule an exam |
| POST | `…/exams/standard` | staff | Schedule an exam in every division of a standard |
| GET | `…/exams/{exam_id}` | staff, teachers | Get an exam |
| PUT | `…/exams/{exam_id}` | staff, teachers | Update an exam |
| DELETE | `…/exams/{exam_id}` | staff, teachers | Delete an exam and its results |
| GET | `…/exams/{exam_id}/results` | staff, teachers | All results of an exam |
| POST | `…/exams/{exam_id}/results` | staff, teachers | Record (or correct) one student's marks |
| POST | `…/exams/{exam_id}/results/bulk` | staff, teachers | Record marks for many students |
| PUT | `…/exams/{exam_id}/results/{result_id}` | staff, teachers | Correct a result |
| DELETE | `…/exams/{exam_id}/results/{result_id}` | staff, teachers | Delete a result |
| POST | `…/exams/{exam_id}/publish` | staff | Show results to students and parents (freezes them) |
| POST | `…/exams/{exam_id}/unpublish` | staff | Hide results again to correct them |
| PUT | `…/students/{student_id}/remarks?academicYearId=` | staff, the student's teachers | Report-card remark |
| GET | `…/grading-bands` | staff, teachers | Grading bands |
| POST | `…/grading-bands` | staff | Add a grading band |
| PUT | `…/grading-bands/{band_id}` | staff | Update a grading band |
| DELETE | `…/grading-bands/{band_id}` | staff | Delete a grading band |
| GET | `…/students/{student_id}/marks/export.csv` | any (own) | Download marks as CSV |
| GET | `…/students/{student_id}/marksheet` | any (own) | A student's marks across all exams |
| GET | `…/students/{student_id}/marksheet/report?academicYearId=` | any (own) | Report card |
| GET | `…/students/{student_id}/marksheet/pdf?academicYearId=` | any (own) | Report card as PDF |

#### Calendar

| Method | Path | Roles | What it does |
|---|---|---|---|
| GET | `…/academic-years` | staff, teachers | Academic years |
| POST | `…/academic-years` | staff | Create an academic year |
| GET | `…/academic-years/{year_id}/terms` | staff, teachers | Terms of a year |
| POST | `…/academic-years/{year_id}/terms` | staff | Add a term |
| PUT | `…/academic-years/{year_id}/terms/{term_id}` | staff | Update a term |
| DELETE | `…/academic-years/{year_id}/terms/{term_id}` | staff | Delete a term |
| GET | `…/holidays` | staff, teachers | Holidays |
| POST | `…/holidays` | staff | Add a holiday |
| PUT | `…/holidays/{holiday_id}` | staff | Update a holiday |
| DELETE | `…/holidays/{holiday_id}` | staff | Delete a holiday |

#### Timetable and homework

| Method | Path | Roles | What it does |
|---|---|---|---|
| GET | `…/classes/{class_id}/homework` | any | Homework of a class |
| GET | `…/classes/{class_id}/timetable` | any | A class's weekly timetable |
| POST | `…/homework` | staff, teachers | Set homework |
| PUT | `…/homework/{homework_id}` | staff, teachers | Update homework |
| DELETE | `…/homework/{homework_id}` | staff, teachers | Delete homework |
| POST | `…/timetable` | staff | Create or replace a timetable period |

#### Leave

| Method | Path | Roles | What it does |
|---|---|---|---|
| GET | `…/leave-requests` | staff | Leave requests |
| POST | `…/leave-requests` | any | Request leave |
| POST | `…/leave-requests/{leave_id}/review` | staff | Approve or reject leave |

#### Announcements

| Method | Path | Roles | What it does |
|---|---|---|---|
| GET | `…/announcements` | any | Announcements |
| POST | `…/announcements` | staff | Publish to the school, a division (`classId`) or a standard (`gradeLevel`) |
| PUT | `…/announcements/{announcement_id}` | staff | Correct an announcement |
| DELETE | `…/announcements/{announcement_id}` | staff | Delete an announcement |

#### Fees

Money is kept in a ledger: every payment has a receipt number, is applied
to the student's dues (oldest first) and can be reversed but never edited.
More than is due is refused. Each school sets its own rules per academic
year in its **fee policy**: due day, late fee (flat or per day, grace days,
cap), whether an instalment may be paid in part, accepted payment modes and
the receipt prefix. **Fee plans** charge a fee item to classes MONTHLY,
BI_MONTHLY, QUARTERLY, HALF_YEARLY, ANNUAL or ONE_TIME; generating a plan
creates the instalments, with each student's **concessions** (sibling,
staff ward, RTE...) applied. An **ACCOUNTANT** collects fees and runs fee
reports but cannot see marks or attendance, and always uses 2FA.

| Method | Path | Roles | What it does |
|---|---|---|---|
| GET | `…/fee-items` | staff, accountant | Fee items |
| POST | `…/fee-items` | staff | Define a fee item |
| PUT | `…/fee-items/{fee_item_id}` | staff | Update a fee item |
| DELETE | `…/fee-items/{fee_item_id}` | staff | Delete a fee item |
| GET | `…/fee-policy?academicYearId=` | staff, accountant | The school's fee rules for a year |
| PUT | `…/fee-policy?academicYearId=` | staff | Save the fee rules |
| GET | `…/fee-plans` | staff, accountant | Fee plans |
| POST | `…/fee-plans` | staff | Charge an item to classes, per instalment |
| DELETE | `…/fee-plans/{fee_plan_id}` | staff | Delete a plan (not once generated) |
| POST | `…/fee-plans/{fee_plan_id}/generate` | staff | Create the instalments (safe to repeat) |
| POST | `…/fee-plans/{fee_plan_id}/classes` | staff | Add divisions (by id or standard) to a plan |
| GET | `…/fees/unbilled-divisions` | staff, accountant | Divisions with students that no plan bills |
| GET | `…/concession-types` | staff, accountant | Concessions |
| POST | `…/concession-types` | staff | Define a concession (% off) |
| DELETE | `…/concession-types/{concession_type_id}` | staff | Delete an unused concession |
| GET | `…/students/{student_id}/concessions` | staff, accountant | A student's concessions |
| POST | `…/students/{student_id}/concessions` | staff | Give a concession |
| DELETE | `…/students/{student_id}/concessions/{concession_id}` | staff | Remove a concession |
| POST | `…/student-fees` | staff | Charge one fee to one student |
| GET | `…/students/{student_id}/fees` | any (own) | A student's fees with what is outstanding |
| POST | `…/students/{student_id}/payments` | staff, accountant | Collect a payment (send `Idempotency-Key`) |
| GET | `…/students/{student_id}/payments` | any (own) | A student's payments |
| POST | `…/student-fees/{student_fee_id}/payments` | staff, accountant | Pay one fee row (older form) |
| GET | `…/payments?from=&to=&mode=&collectedBy=` | staff, accountant | Day book with totals by mode |
| GET | `…/payments/{payment_id}/receipt` | any (own) | Receipt, with the amount in words |
| GET | `…/payments/{payment_id}/receipt.pdf` | any (own) | Printable receipt (PDF) |
| POST | `…/payments/{payment_id}/reverse` | staff | Reverse a payment (bounced cheque) |
| POST | `…/student-fees/{student_fee_id}/waive` | staff | Waive a fee or only its late fee |
| POST | `…/fees/late-fees/apply?asOf=` | staff | Update late fees (run daily) |
| GET | `…/fees/outstanding?classId=&asOf=` | staff, accountant | Defaulters with ageing |
| POST | `…/accountants` | staff | Create an accountant |

#### Parent-teacher meetings and notifications

How a meeting runs, and what the UI shows:

1. **Schedule** (class teacher, subject teacher of the division, or
   principal): `POST …/meetings` with `classId`, `title`, `agenda` (a list of
   points), `mode` (`IN_PERSON`, `ONLINE` with an https link, or `PHONE`),
   `location`, `startsAt`, `endsAt` and `slotMinutes` (0 = everyone at the
   start). Add `studentIds` to invite chosen students only. Slots follow
   roll order.
2. **Invite**: every active parent of each invited student gets one email
   and one in-app notification naming their child's slot and the agenda. A
   parent under a court-order block gets nothing.
3. **Parent's view**: the bell badge (`GET …/me/notifications/unread-count`),
   the notifications page (`GET …/me/notifications`), and the meeting
   (`GET …/me/meetings` or `GET …/meetings/{id}`) with only their own child's
   slot. The parent answers with
   `POST …/meetings/{id}/invites/{student_id}/response
   {"response":"ACCEPTED","note":"…"}`.
4. **Teacher's view**: `GET …/meetings` (only the divisions they teach) with
   accepted, declined and pending counts and each family's note.
5. **Changes**: `PUT …/meetings/{id}` (a new time, slots, place or mode
   notifies everyone again) and `POST …/meetings/{id}/cancel {"reason":…}`.
6. **Afterwards**: `PUT …/meetings/{id}/outcome` records who came and
   per-child notes and completes the meeting. Families with notes are
   notified and read them in the app.
7. **A student's meeting dates**: `GET …/students/{id}/meetings`, for
   whoever may see the student.

### Custom roles (ADMIN only)

| Method | Path | Roles | What it does |
|---|---|---|---|
| GET | `…/custom-roles/permissions` | admin | The permission catalogue |
| GET, POST | `…/custom-roles` | admin | List or create custom roles |
| GET, PUT | `…/custom-roles/{role_id}` | admin | Read, change or switch off a role |
| GET, POST | `…/staff` | admin | List or create STAFF users |
| GET, POST | `…/staff/{user_id}/assignments` | admin | List or make assignments |
| DELETE | `…/staff/{user_id}/assignments/{assignment_id}` | admin | Revoke an assignment |

#### Data protection

| Method | Path | Roles | What it does |
|---|---|---|---|
| POST | `…/consents` | staff | Record parental consent |
| GET | `…/consents/missing?consentType=` | staff | Current students without a granted consent (default DATA_PROCESSING), to follow up |
| GET | `…/retention-policy` | staff | Data retention policy |
| PUT | `…/retention-policy` | staff | Set the data retention policy |
| GET | `…/students/{student_id}/consents` | any | A student's consents |
| GET | `…/students/{student_id}/export` | staff, parent | Everything held about a student (right of access): profile, attendance, marks, fees, consents and history, requests, sensitive profile masked, processors |
| POST | `…/students/{student_id}/consents/parent` | parent | Give or withdraw consent against the newest privacy notice |
| GET | `…/students/{student_id}/consents/history` | staff, parent | Every consent given or withdrawn, how and against which notice |
| POST, GET | `…/privacy-notices` | staff | Publish a new version of the privacy notice (English + any Eighth Schedule language); list versions |
| GET | `…/privacy-notice?language=` | signed in | The current notice with the grievance officer's contact |
| POST | `…/data-requests` | signed in | File a grievance, or an access, correction, erasure or nomination request (due in 90 days) |
| GET | `…/data-requests?status=&open=` | staff | The office's queue, oldest due first, `overdue` flagged |
| GET | `…/me/data-requests` | signed in | My requests |
| GET | `…/data-requests/{request_id}` | signed in | One request (the office or whoever filed it) |
| POST | `…/data-requests/{request_id}/status` | staff | Work on, resolve or reject a request |
| POST, GET | `…/security-incidents` | staff | Record a breach or cyber incident (CERT-In 6 h and Board 72 h deadlines); list them |
| GET, PUT | `…/security-incidents/{incident_id}` | staff | Read; record the reports and close |
| POST | `…/security-incidents/{incident_id}/notify-families` | staff | Email the affected families once each |

#### Child protection and registers

| Method | Path | Roles | What it does |
|---|---|---|---|
| POST | `…/child-protection-concerns` | all staff | Raise a POCSO concern; encrypted; the reporter gets a receipt |
| GET | `…/child-protection-concerns?status=` | principal, designated officer | Concerns, with the 24-hour police deadline; reads audited |
| GET | `…/child-protection-concerns/{concern_id}` | principal, designated officer | One concern |
| POST | `…/child-protection-concerns/{concern_id}/status` | principal, designated officer | Record the police report or close |
| PUT | `…/users/{user_id}/police-verification` | staff | Record a staff member's police verification |
| GET | `…/police-verifications/missing?olderThanYears=` | staff | Staff not verified (or verified too long ago) |
| GET | `…/admission-register?from=&to=` | staff | Admission and withdrawal register, kept for good |
| GET | `…/fees/approvals/{year_id}` | staff, accountant | Fee approval of a year |
| POST | `…/fees/approvals/{year_id}` | staff | Record the fee committee's approval; locks the year's fees |
| POST | `…/fees/approvals/{year_id}/unlock` | admin | Unlock with a reason |

#### Reports

| Method | Path | Roles | What it does |
|---|---|---|---|
| GET | `…/analytics/dashboard` | staff | School dashboard numbers |
| GET | `…/audit-logs?action=&actorId=&actorRole=&studentId=&from=&to=` | staff | Audit log: every change by any role, refused attempts, sign-ins, and reads of date of birth, address, blood group, Aadhaar, category or medical details (`SENSITIVE_READ`, reveals with their reason). Never request bodies |
| GET | `…/audit-logs/verify` | staff | Recompute the daily hash chain of the audit log and name any day changed since it was sealed |
| GET | `…/alerts?date=` | staff | Today's alerts: classes with no attendance, students absent several days in a row or below the minimum attendance, exams with marks missing or unpublished, overdue fees, failed emails |

#### Co-curricular activities

Cultural programmes, sports, debates, speech, quizzes, science exhibitions
and research, art, music, dance, drama, clubs, community service, field
trips. "in-charge" means a teacher, STAFF user or the principal put in
charge of that activity.

| Method | Path | Roles | What it does |
|---|---|---|---|
| GET | `…/activities/categories` | any | Categories and result positions (for dropdowns) |
| POST | `…/activities` | staff | Create a draft: title, category, dates, venue, registration window, capacity, a question for registrants, audience (standards and/or divisions; none = whole school), in-charges |
| GET | `…/activities?status=&category=&from=&to=&inCharge=` | any | Activities the caller may see, with audience, in-charges, number registered, places left and (students, parents) their own registration |
| GET | `…/activities/{activity_id}` | any | One activity (404 if a draft or not for the student's standard) |
| PUT | `…/activities/{activity_id}` | staff, in-charge | Edit details; only staff change audience or capacity |
| DELETE | `…/activities/{activity_id}` | staff | Delete a draft |
| PUT | `…/activities/{activity_id}/in-charges` | staff | Put teachers or STAFF in charge (audited) |
| POST | `…/activities/{activity_id}/publish` | staff | Publish; `announce: true` posts an announcement to its audience (`notifyEmail` emails it) |
| POST | `…/activities/{activity_id}/cancel` | staff | Cancel with a reason |
| POST | `…/activities/{activity_id}/complete` | staff, in-charge | Complete and publish results |
| POST | `…/activities/{activity_id}/registrations` | student (self), parent (child), staff, in-charge | Register, answering the activity's question; refused when full, closed or not for that standard |
| GET | `…/activities/{activity_id}/registrations` | staff, teachers, STAFF, accountant | Total and count per division for everyone; names for staff and in-charges, own divisions for other teachers and STAFF, none for accountants |
| DELETE | `…/activities/{activity_id}/registrations/{student_id}` | student, parent, staff, in-charge | Withdraw |
| PUT | `…/activities/{activity_id}/results` | staff, in-charge | Attendance and positions: WINNER, FIRST_RUNNER_UP, SECOND_RUNNER_UP, SPECIAL_MENTION, PARTICIPATED, with award and remarks |
| GET | `…/activities/{activity_id}/results` | any | Winners board, once completed |
| GET | `…/me/activities` | student, parent | Home-page banner: open and upcoming activities for the student (or each child), places left, their registration, and recent results |
| GET | `…/students/{student_id}/activities` | any (own, child, taught) | The student's co-curricular record with results |

#### Settings

| Method | Path | Roles | What it does |
|---|---|---|---|
| GET | `…/settings` | any | Module switches, attendance minimum, absence-alert days, board, affiliation number |
| PUT | `…/settings` | staff | Change any of them; only the fields sent change |

A school can switch off modules it does not use: `FEES`, `EXAMS`,
`ATTENDANCE`, `TIMETABLE`, `HOMEWORK`, `ANNOUNCEMENTS`, `LEAVE`, `ACTIVITIES`. Their routes
then answer 403 to everyone in that school (the platform admin can still
reach them); other server instances notice within 30 seconds. Promotions
move the student and clear the roll number, so the new class numbers its
students afresh.

Grades are computed when marks are recorded or changed: from the school's
grading bands (`…/grading-bands`) if it has any, else the default scale `A+`
≥90%, `A` ≥80%, `B+` ≥70%, `B` ≥60%, `C` ≥50%, `D` ≥40%, `F` below.

Rules: [`docs/engineering/RULES.md`](docs/engineering/RULES.md) ·
Security model: [`docs/architecture/security-review.md`](docs/architecture/security-review.md) ·
Errors: [`docs/api/error-catalog.md`](docs/api/error-catalog.md).

### Classes and divisions

A **class row is one division** of a standard: name `2`, section `B` is 2-B.
A standard may have any number of divisions (up to 30), and each division
has its own students, class teacher, subjects, timetable, attendance and
exams.

- `POST /v1/schools/{id}/classes/divisions` creates every division of a
  standard in one go (`{"name":"6","academicYear":"2026-27","divisions":[{"section":"A","classTeacherId":"..."}, ...]}`);
  all or nothing.
- `GET /v1/schools/{id}/grades` lists standards with their divisions,
  ordered by grade level (Nursery, LKG, UKG, 1 … 12) then section.
- **Who sees what**: principal, admin and accountant see all divisions. A
  teacher sees only the divisions where they are the class teacher or teach
  a subject. A student sees their own division, a parent their children's.
  A STAFF user sees the divisions their custom roles cover.
  This applies to every list and every record, not only to `/grades`.
- **A whole standard at once**:
  - `POST …/exams/standard` schedules an exam in every division of a
    standard that teaches the subject;
  - an announcement with `"gradeLevel": 6` reaches all of class 6;
  - a fee plan with `"gradeLevels": [6]` bills every class-6 division, and
    `GET …/fees/unbilled-divisions?academicYearId=` shows divisions with
    students that no plan bills (add them with `POST …/fee-plans/{id}/classes`);
  - `POST …/students/moves` re-divides students (e.g. 6-A to 6-D shuffled
    into 7-A to 7-E) with new roll numbers, all or nothing.

### Custom roles

A school can give someone narrow, temporary access without sharing a
principal's login: a substitute teacher, a temporary librarian, an exam
helper. **Only ADMIN** manages this.

1. Define a role from the permission catalogue
   (`GET …/custom-roles/permissions`):
   `POST …/custom-roles {"name":"Substitute teacher","permissions":["attendance.mark","students.directory","homework.manage"]}`.
2. Create the person as a STAFF user (invited by email, two-factor sign-in
   always on): `POST …/staff`.
3. Assign the role for chosen divisions and dates:
   `POST …/staff/{user_id}/assignments {"customRoleId":"…","classIds":["<6-B>"],"validUntil":"2027-01-31"}`
   (`"allDivisions": true` instead of `classIds`; at most 366 days).
4. Revoke with `DELETE …/staff/{user_id}/assignments/{assignment_id}`, or
   switch the role off for everyone with `PUT …/custom-roles/{id} {"isActive":false}`.
   Both take effect on the next request.

The STAFF user can check what they hold with `GET …/me/permissions`. Each
route a STAFF user may call is marked `x-staff-permission` in the API spec.

### Co-curricular activities

How a school runs one, and what the UI shows:

1. **Plan** (principal): `POST …/activities` creates a draft, e.g. an
   inter-house debate for standards 6 to 8, on 10 January, registration until
   5 January, 40 places, question "For or against the motion?", with two
   teachers in charge. Drafts are seen only by the principal, the admin and
   the in-charges.
2. **Announce**: `POST …/activities/{id}/publish {"announce":true}`. Students
   of those standards (and their parents) see it at the top of their home
   page (`GET …/me/activities`) with an **Enrol** button while registration
   is open and places are left.
3. **Enrol**: the student taps Enrol and answers the question
   (`POST …/activities/{id}/registrations {"response":"For"}`); a parent can
   enrol their child. They can withdraw until registration closes.
4. **Track**: the principal and in-charges see every registration by
   division (`GET …/activities/{id}/registrations`); a class teacher sees
   their own students; everyone on the staff side sees the numbers.
5. **Results**: after the event the in-charge records attendance, winner,
   runners-up and special mentions (`PUT …/activities/{id}/results`) and
   completes it (`POST …/complete`). Students and parents then see the
   winners board and the student's record (`GET …/students/{id}/activities`).

Every step is audited by name (ACTIVITY_CREATED, ACTIVITY_IN_CHARGES_SET,
ACTIVITY_PUBLISHED, ACTIVITY_REGISTERED, ACTIVITY_WITHDRAWN,
ACTIVITY_RESULTS_RECORDED, ACTIVITY_COMPLETED, ...).

### Health and metrics

- `GET /livez`: the process is up (no database check).
- `GET /readyz`: the database answers within 2 s; 503 otherwise.
- `GET /health`: kept for existing monitors (same as `/readyz`).
- `GET /metrics?format=prometheus`: per-route request counts and latency
  histograms, database pool, email outbox backlog (needs `METRICS_TOKEN`
  or an ADMIN token).

## 6. Configuration reference

All configuration is via environment variables (see `.env.example` for the
full annotated list and defaults) — `config.Read()` in `src/config`.

| Variable | Default | Purpose |
|---|---|---|
| `APP_SERVER_ADDRESS` | `:8080` | HTTP bind address |
| `APP_SERVER_URL_PREFIX` | `/vidhyaservice` | Path prefix for all routes |
| `DB_HOST` / `DB_PORT` / `DB_USER` / `DB_PASS` / `DB_NAME` | `localhost` / `55432` (local compose) / `appuser` / `appuser` / `vidhyadb` | Postgres connection |
| `JWT_SECRET` | *(dev placeholder — change it!)* | HMAC signing key |
| `JWT_ACCESS_TOKEN_DURATION` | `15m` | Access token lifetime (at most `1h`; never longer than the session) |
| `AUTH_SESSION_IDLE_TIMEOUT` | `1h` | A session ends this long after sign-in or the last **Continue** (5m to 1h). Background refreshes do not extend it |
| `AUTH_SESSION_MAX_LIFETIME` | `12h` | Hard end of every session, even if the user keeps continuing |
| `AUTH_END_SESSIONS_ON_START` | `true` | A restart or deploy signs everyone out (must be `true` outside local and test) |
| `REDIS_ENABLED` | `false` | Set `true` to connect Redis (currently no code path uses it) |
| `KAFKA_ENABLED` | `false` | Set `true` to connect Kafka (currently no code path uses it) |
| `SEED_ADMIN_ENABLED` | `true` | Auto-create the default admin user |

When Redis/Kafka are enabled but unreachable, startup logs a warning and
continues — **the service always runs on Postgres alone**.

---

### Security & email settings

| Variable | Default | Notes |
|----------|---------|-------|
| `APP_ENV` | `local` | Anything except `local`/`test` enables strict start-up validation and HSTS |
| `MFA_ENCRYPTION_KEY` | dev value | ≥ 32 chars, ≠ `JWT_SECRET`; required in production |
| `PII_ENCRYPTION_KEY` | dev value | Encrypts Aadhaar, category and medical details. ≥ 32 chars, ≠ `JWT_SECRET` and `MFA_ENCRYPTION_KEY`; required in production. Back it up: losing it makes those fields unreadable |
| `APP_MFA_REQUIRED_ROLES` | `ADMIN,PRINCIPAL,TEACHER` | Roles that must use 2FA. Production refuses to drop any of the three. ACCOUNTANT is always added. `none` is allowed only locally |
| `AUTH_MAX_FAILED_LOGINS` / `AUTH_LOCKOUT_DURATION` | `5` / `15m` | Account lockout |
| `AUTH_RATE_LIMIT_PER_MINUTE` / `APP_RATE_LIMIT_PER_MINUTE` | `20` / `300` | Per client IP, per instance |
| `APP_TRUST_PROXY_HEADERS` | `false` | Set `true` only behind the ALB |
| `AUTH_INVITE_TOKEN_TTL` | `72h` | Invite link validity |
| `APP_PUBLIC_URL` | – | Web app base URL for email links |
| `METRICS_TOKEN` | – | Bearer token for `/metrics` scrapers |
| `MEDIA_DIR` | `./data/media` | Where lesson videos and syllabus PDFs are stored. Back it up with the database; in the demo it is a Docker volume |
| `MEDIA_S3_URL` | *(empty)* | Empty: new uploads stay on the server's disk (`MEDIA_DIR`). Set (`s3://bucket/prefix` or `https://bucket.s3.ap-south-1.amazonaws.com/prefix`): new lesson videos and syllabus PDFs go to that bucket, encrypted (SSE-S3), and play from 5-minute presigned links. Files already on disk keep playing from disk, so it can be switched on and off. Credentials come only from the AWS default chain (the EC2 instance's IAM role), never from settings; the role needs `s3:PutObject`, `s3:GetObject` and `s3:DeleteObject` on the prefix |
| `MEDIA_S3_REGION` | `ap-south-1` | The bucket's region |
| `MEDIA_S3_ENDPOINT` | *(empty)* | Only for an S3-compatible store such as MinIO |
| `LEARNING_PAYMENT_GATEWAY` | *(empty)* | Empty: Premium Pro fees are paid by UPI to `LEARNING_PRO_UPI_ID` and the platform admin checks the reference. `demo`: the payment box also offers a test payment that moves no money (the admin still approves), for trying the flow; refused outside `APP_ENV=local`/`test` |
| `LEARNING_PRO_UPI_ID` | *(empty)* | The company's UPI ID that Premium Pro fees are paid to (for example `company@okhdfc`; checked at start-up). Empty: families are told payments are not set up yet (409 `PAYMENT_NOT_SET_UP`), unless the demo gateway is on |
| `LEARNING_PRO_PAYEE_NAME` | *(empty)* | The name shown next to the UPI ID and in the UPI link, at most 60 characters |
| `LEARNING_MAX_VIDEO_MB` | `500` | Largest lesson video accepted (MP4 or WebM, checked by content) |
| `LOG_FORMAT` / `LOG_LEVEL` | `TEXT` / `INFO` | Use `JSON` in production. Every line carries the request's `requestId` and the caller's `userId`, `role` and `schoolId`; see [docs/operations/logging-and-correlation.md](docs/operations/logging-and-correlation.md) |
| `MAIL_DRIVER` | `log` | `smtp` required in production |
| `MAIL_FROM` | dev value | Sender of every email, e.g. `Vidhya <no-reply@mail.yourdomain.in>`. Required in production, on a domain with SPF/DKIM/DMARC – see [docs/operations/email-domain.md](docs/operations/email-domain.md) |
| `SMTP_HOST`, `SMTP_PORT`, `SMTP_USERNAME`, `SMTP_PASSWORD` | – | STARTTLS on 587, implicit TLS on 465 |

## 7. Tests and checks

### 7.1 Before every push

```bash
make check        # gofmt, go vet, tools/rulecheck, go test ./...
```

CI (`.github/workflows/ci.yml`) runs the same, with `-race`, plus
`govulncheck` and the Postgres job below. Every change needs tests for the
happy path, the wrong role and access from another school (see
[`AGENTS.md`](AGENTS.md)).

### 7.1a What the tests prove

[`docs/engineering/TESTING.md`](docs/engineering/TESTING.md) is the catalogue.
In short, besides each feature's own tests:

- **Sweeps over every route.** A route added later is covered automatically.
  - Every role a route does not allow gets `403 FORBIDDEN`.
  - Forged, expired, edited and revoked tokens get `401`.
  - Garbage input never causes a 5xx or leaks SQL.
  - Another school's users and ids are always refused.
  - No parent, student or teacher can read or change a child who is not
    theirs.
- **Persona tests** (`src/web/personas_http_test.go`) walk through the working
  day of a parent, student, teacher, principal, accountant, trustee and
  librarian, both what they can do and what they cannot.
- **Postman run** (`src/web/postman_run_test.go`): every request of the
  generated collection runs in order and must get its expected status.
- **Correlation IDs** (`src/web/correlation_test.go`): one ID per request on
  every log line, in the error body, the audit rows and the queued emails,
  and no secrets or SQL values in the logs.

### 7.2 On real Postgres

`go test` uses in-memory SQLite by default, which is fast but does not know
the production schema. `make test-postgres` (needs Docker) runs the
same tests on the real thing:

1. It starts `postgres:16` and applies `sql/changelogs` with Liquibase
   4.33.0, the same image `make migrate` uses.
2. Each test then gets its own copy of that database, so foreign keys, column
   sizes, types and unique indexes behave as in production.
3. Extra tests check that every Go model field has a column and that every
   changeset was applied (`src/testutil/schema_test.go`).
4. Before the tests, every changeset from 020 on is rolled back and applied
   again, which proves each `--rollback` works (rule DB-03).
5. A backup of the migrated database is dumped, restored into a scratch
   database and compared table by table (`scripts/backup-verify.sh`).

CI runs this on every push. To use a database you already have, give
`PG_URL=postgres://user@host:5432/empty_db scripts/test-postgres.sh`.
In service tests, use `testutil.NewDB(t)` and seed the rows that foreign keys
need with `testutil.Schools/Users/Students/Classes/Subjects`.

### 7.3 API spec

After adding or changing a route, or a request or response type, describe it
in `apiDocs` in `src/web/openapi_test.go` and regenerate the spec:

```bash
UPDATE_OPENAPI=1 go test ./src/web -run TestOpenAPIFileIsUpToDate
```

`TestOpenAPIDocumentsEveryRoute` fails while a route is undocumented.

## 8. Local troubleshooting

**Port already in use (5432/6379/8080)**
Something else (maybe another project's containers) is bound to that port.
Either stop it, or remap the host side of the `ports:` entry in
`devops/local/docker-compose.yml` (and the matching `DB_PORT`/`REDIS_ADDRESS`
in your `.env`). This repo already uses 55432/63790 by default for exactly
this reason.

**`liquibase` container exits immediately with "Permission denied"**
The scripts in `devops/local/liquibase/init-scripts/*.sh` lost their execute
bit (common after a fresh `git clone` on some systems/editors). Fix with:
```bash
chmod +x devops/local/liquibase/init-scripts/*.sh
```

**Postgres container logs repeated `Error: in 18+, these Docker images...`**
The named volume was created under an older Postgres major version layout.
Run `make local-reset` (deletes the local volume) and `make local-up` again.

**`compile: version "go1.x" does not match go tool version "go1.y"`**
Your shell has `GOROOT` pointing at an older Go (e.g. `/usr/local/go` at
1.24.5) while `go.mod` requires 1.26.12. Quick fix — use the Makefile
(which unsets `GOROOT` and uses `GOTOOLCHAIN=auto`):

```bash
make build
```

Or run Go directly:

```bash
env -u GOROOT GOTOOLCHAIN=auto go build ./src
```

Permanent fix — upgrade system Go to 1.26.12:

```bash
chmod +x scripts/upgrade-go.sh
./scripts/upgrade-go.sh
```

Then remove any stale `export GOROOT=...` from your `~/.bashrc` or `~/.profile`.

**API returns `401 Unauthorized`**
Missing/expired/garbled `Authorization: Bearer <token>` header. Re-run
`/v1/auth/login`; tokens expire after `JWT_ACCESS_TOKEN_DURATION` (default
15m) or when the session ends (an hour without Continue, or a restart).

**API returns `403 Forbidden`**
The route enforces RBAC (`RequireRoles` in `src/web/router.go`) and/or
tenant isolation (`resolveSchoolID` in `src/web/scope.go`). Check the
caller's `role` and `schoolId` claims against the route's allowed roles and
the `{school_id}` in the path — non-admins can only act within their own
school, and students/parents can only read their own/child's records.

**`migrate` re-runs cleanly every time**
That's expected — Liquibase tracks applied changesets in
`databasechangelog`; re-running `make migrate` after adding new files in
`sql/changelogs/` only applies the new ones.

**Fresh schema changes not reflected**
Add a new numbered file under `sql/changelogs/` (never edit an already-
applied one — Liquibase checksums the content) and run `make migrate`
again.

---

## 9. Phase 2 (AWS)

Two self-contained CloudFormation templates provision the AWS footprint;
neither is deployed or required for local development.

- **`devops/aws/aws.cfn.core.yml`** — one-time per environment: IAM roles
  (deploy/execution/task), ECR repo, CloudWatch log group, artifacts S3
  bucket. Only supports `Environment: dev` or `prod` for now.
- **`aws.cfn.app.yml`** — everything else: its own VPC (2 AZs, public +
  private subnets, NAT), an ALB + ECS Fargate service, Aurora PostgreSQL
  (Serverless v2, credentials auto-managed in Secrets Manager), and
  **skeleton, OFF-by-default** ElastiCache Redis and MSK Kafka resources
  (`EnableRedis`/`EnableKafka` parameters) — flip them on later with a stack
  update once phase 2 code actually uses `src/cache`/`src/messaging`, no
  template rewrite needed.

Deploy order: `aws.cfn.core.yml` first, then `aws.cfn.app.yml` with the same
`ServiceName`/`Environment` parameters (the app stack imports the core
stack's role ARNs/ECR URI/log group via CloudFormation exports).

Both templates also carry two placeholder parameters, `MatiServiceBaseUrl`
and `GatiServiceBaseUrl`, reserved for the first external microservice
integrations Vidhya is expected to grow into (e.g. notifications, transport/
logistics). They're wired through as env vars (`APP_MATI_SERVICE_URL`,
`APP_GATI_SERVICE_URL`) and SSM parameters but unused by the app today -
fill them in when those services exist instead of editing the template.

These templates create real, billable AWS resources (VPC/NAT/ALB/Aurora at
minimum). Get phase 1 fully working locally first, and review
`ContainerCpu`/`ContainerMemory`/`DbMinCapacityAcu`/instance types before
deploying to keep dev-environment cost low.
