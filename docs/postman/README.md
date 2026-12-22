# Postman: every Vidhya Service API

`vidhya-service.postman_collection.json` holds **every route of the service**:
248 routes in 259 requests, in 29 folders. Import it, sign in once, and you
can call any API, or run the whole collection in one go.

| File | Purpose |
|------|---------|
| `vidhya-service.postman_collection.json` | All requests, with example bodies, scripts that save IDs and tokens, and a test on every request |
| `vidhya-service-local.postman_environment.json` | Only `baseUrl`, `adminEmail`, `adminPassword` |

**The collection is generated from the code; do not edit it by hand.**
`src/web/postman_gen_test.go` builds it from the router and the OpenAPI
request types. Three tests keep it right:

| Test | What it proves |
|------|----------------|
| `TestPostmanCollectionCoversEveryRoute` | Every registered route has a request; a new route without one fails CI |
| `TestPostmanCollectionIsUpToDate` | The committed file is what the generator produces |
| `TestPostmanCollectionRunsAgainstTheAPI` | Every request, in collection order, gets the status its test expects from the real handlers |
| `TestPostmanCollectionMatchesRoutes` | Every request calls a real route; the negative checks accept no 2xx |

After changing a route or a request type, regenerate the file:

```bash
UPDATE_POSTMAN=1 go test ./src/web -run TestPostmanCollectionIsUpToDate
```

If the run test fails because a new route needs a real value (an enum,
a date, a query parameter), add it to `pmOverrides`, `pmQuery` or `pmRank`
in `postman_gen_test.go`. If a request cannot succeed in a scripted run, add
it to `pmExpect` with the reason.

## Import and run

1. Start the service locally on Postgres (`make local-up`, `make migrate`,
   `make run`). For local testing, turn two-factor sign-in off:
   `APP_MFA_REQUIRED_ROLES=none make run`. Keep it on everywhere else:
   ADMIN, PRINCIPAL, TEACHER, ACCOUNTANT and STAFF must use it.
2. Postman → **Import** → select both JSON files in this folder.
3. Top-right environment list → **Vidhya Service - Local**. The seed admin is
   `admin@vidhya.local` / `Vidhya@Local1` (local only; set `SEED_ADMIN_*`
   elsewhere).
4. Run **00 - Start here → Login (admin)**. It saves `accessToken`, which the
   whole collection uses (collection-level Bearer auth).
5. Either:
   - **run everything**: right-click the collection → **Run collection** →
     **Run**. The requests run in order: folder 01 builds a sample school
     (year, classes, teachers, a student, a parent, fees, an exam, a meeting
     …) and saves every new ID; the later folders use those IDs; the last
     folder signs out and deletes. Each run creates a new school with fresh
     names and emails, so you can run it again and again; or
   - **call one API**: run folder **01 - Set up a sample school** once (it
     fills `school_id`, `class_id`, `student_id` …), then open any request
     and press **Send**.

With two-factor sign-in on, Login returns `mfaRequired` and a short
`mfaToken`. Put the code from your authenticator app in the `mfaCode`
collection variable and run **Two-factor code (if asked)**: it saves the
full `accessToken`.

Checked with newman against the service on Postgres migrated by Liquibase:
259 requests and 518 assertions passed, twice in a row on the same database.

```bash
npx newman run docs/postman/vidhya-service.postman_collection.json \
  -e docs/postman/vidhya-service-local.postman_environment.json
```

## Folders

| # | Folder | What is in it |
|---|--------|---------------|
| 00 | Start here | Login (admin), two-factor code |
| 01 | Set up a sample school | Every create request, in dependency order; each saves its ID |
| 02-26 | One folder per area | Auth, two-factor, schools, onboarding, users, calendar, classes, people, timetable, attendance, exams, fees, announcements, leave, meetings, notifications, activities, custom roles, settings, me, reports, data protection, child protection, system |
| 27 | Negative checks (must be refused) | No token, garbage token, a parent reading all students or the audit log or another school, malformed JSON. Each test fails if the API lets it through |
| 28 | Last: sign out, switch off and delete | Promotions, exits, deletes, password change, deactivating the school, logout |

Requests a parent makes (answering a meeting invite, the notification inbox,
parent consent, a data-rights request) use `parentToken`. Folder 01 saves it
by signing in as the sample parent.

## Variables

All IDs are **collection variables** (`school_id`, `class_id`, `student_id`,
`exam_id` …), filled by the requests that create them. Keep them out of the
environment: an environment value would override them. Every request also
gets fresh values from the collection pre-request script: `{{rand_email_1}}`,
`{{rand_phone_1}}`, `{{rand_code_1}}`, `{{today}}`, `{{next_week}}` and so on.

## Tracing a request in the logs

Every request sends an `X-Request-Id` header (`pm-<uuid>`), and the test
prints the ID the service answered with. To find what the service did for a
request, search the logs for that ID. An error body carries it too, as
`requestId`. See `docs/operations/logging-and-correlation.md`.

The OpenAPI file (`docs/api/openapi.yaml`) can also be imported into Postman.
That gives a plain list of operations with no scripts.
