# Backend APIs the UI still needs

Building the phase 1 UI (`web/`) against all 258 operations showed what is
missing or awkward. Section 1 is now done (274 operations); section 2 is
what the backend still lacks.
Priorities: **P1** the UI is weaker without it now; **P2** next term;
**P3** later modules. The older role-by-role list is in
[`docs/product/gap-analysis.md`](../product/gap-analysis.md); this file is
what the UI work found.

## 1. Found while wiring the UI: done

All 14 are now in the backend, with tests for the happy path, the wrong
role and another school. Where the UI still uses its old workaround, the
last column says so.

| # | Gap | Now | UI follow-up |
|---|-----|-----|--------------|
| 1 | Refresh token as an httpOnly, `SameSite=Strict` cookie | Send `X-Refresh-Transport: cookie` on sign-in: the token goes into the `vidhya_refresh` cookie (path `/v1/auth`) instead of the body, and `POST /v1/auth/refresh` with an empty body reads it; logout clears it | Done: "Keep me signed in" on sign-in, one silent refresh on expiry or a new tab |
| 2 | Names next to IDs | Exam results carry `studentName`, `admissionNumber`, `rollNumber`; class subjects `subjectName`, `subjectCode`, `teacherName`; leave requests `userName`, `reviewedByName`; staff assignments `roleName`; concessions `concessionName`; profile changes `requestedByName`, `subjectName`. Every lookup stays inside the school | Done: tables show names; any remaining ID is named from the school's lists (`web/src/names.tsx`) |
| 3 | STAFF cannot list classes | `GET ~/classes` allows STAFF and returns only the divisions their custom role covers | Done: STAFF get the division picker |
| 4 | Spec: `q` required on student search | Marked required | Done |
| 5 | Spec: enums for string fields | Enums on complaint, concern, fee, attendance, privacy, meeting, activity, compliance, operations, sensitive-data and profile-change fields | Done: forms read enums from the catalog first (`enums.ts` is only a fallback) |
| 6 | A student's own class | `GET ~/me/class`: the division, class teacher's name and subjects with teachers | Done (My classes) |
| 7 | List, read and edit parents | `GET ~/parents?q=` (name, email or 4+ digits of a phone, with children), `GET/PUT ~/parents/{id}` (name and phone; email is the sign-in name) | Done (People → Parents → Directory; parent picker) |
| 8 | List and edit principals and accountants | Listed with `GET ~/users?role=`; `PUT ~/users/{id}` corrects name or phone of a parent, accountant or STAFF member, and only the platform admin edits a principal | Done (Accounts tab) |
| 9 | Users change their own phone or address, with office approval | `POST/GET ~/me/profile-changes` (PHONE for yourself; ADDRESS for a student, or a parent's own child), `GET ~/profile-changes?status=`, `POST ~/profile-changes/{id}/approve` (applies it, once) and `/reject` | Done: request form on My account → Change my details; approve or reject from each row's ⋯ menu |
| 10 | School-wide exam list | `GET ~/exams?from&to&classId` with class and subject names | Done: Exams → Exam calendar (date sheet) |
| 11 | Timetable: update and delete a period, school-wide view | `PUT/DELETE ~/timetable/{id}` (409 on a clash), `GET ~/timetable?dayOfWeek&teacherId` with names. **Substitutions are not built yet** | Done: week grid; click an empty cell to add, hover a period to change or delete; Whole school by day |
| 12 | Monthly register | `GET ~/classes/{id}/attendance-register?month=YYYY-MM`: one row per student, the status for each day, totals | Done: Attendance → Monthly register |
| 13 | Dashboard trends | `GET ~/analytics/trends?months=1..12`: attendance % and fees collected per month | Done: Dashboard → Trends (3, 6, 12 months) |
| 14 | Unread count typed as `object` | Typed `{ unread: integer }` | Done |

## 2. Features the backend does not have yet

| Area | Missing | Pri |
|------|---------|-----|
| Auth | Sign out of one device: `POST /v1/auth/logout` ends every session of the user, so "Sign out" from a kept session signs the person out everywhere. A logout that revokes only the presented refresh cookie would let the UI offer a true "this device only" | P2 |
| Files | Uploads and storage: student photo, documents (birth certificate, DOB proof scan), homework attachments, circular PDFs | P1 |
| Homework | Submissions, checking, feedback | P2 |
| Fees | Online payment gateway (UPI/cards) with webhook; the `ONLINE` mode exists but nothing creates it. Refunds and cheque bounce as their own steps | P1 |
| Messaging | SMS and WhatsApp channel for absence, dues and results (email and in-app only today) | P1 |
| Search | One search across students, parents (by phone) and staff | P2 |
| Certificates | Transfer certificate, bonafide and character certificates as PDFs | P2 |
| Admissions | Enquiry → registration → admission pipeline | P2 |
| Exams | Hall tickets, seating plans, co-scholastic grades | P2 |
| Trust level | TRUSTEE role across one trust's schools; financial reports (demand vs collection) | P2 |
| Language | Hindi text in notifications, PDFs and the UI | P2 |
| Other modules | Transport, library, hostel, inventory, payroll and staff leave balance, visitor log, ID cards | P3 |
