# Backend APIs the UI still needs

Building the phase 1 UI (`web/`) against all 258 operations showed what is
missing or awkward. Every item says what the UI does today instead.
Priorities: **P1** the UI is weaker without it now; **P2** next term;
**P3** later modules. The older role-by-role list is in
[`docs/product/gap-analysis.md`](../product/gap-analysis.md); this file is
what the UI work found.

## 1. Found while wiring the UI (fix first)

| # | Gap | Why it matters | What the UI does today | Pri |
|---|-----|----------------|------------------------|-----|
| 1 | **Refresh token as an httpOnly, `SameSite=Strict` cookie** (and `POST /v1/auth/refresh` reading it) | Today the refresh token comes back in the JSON body, where any script on the page could read it | Does not offer "remember this device" and never calls `/v1/auth/refresh`; the access token lives in `sessionStorage` for the tab, so users sign in again when it expires | P1 |
| 2 | **Names next to IDs** in list responses: exam results (`studentName`), class subjects (`subjectName`, `teacherName`), leave requests (requester name), staff assignments (`roleName`), concessions (type name) | Lists show IDs a person cannot read | Hides ID columns; the marks screen joins results to the student list itself | P1 |
| 3 | **STAFF cannot list classes** (`GET ~/classes`), even with an attendance or marks permission | A staff member with `attendance.mark` must paste a class ID | Falls back to a "Class ID" text box for STAFF | P1 |
| 4 | **Spec: mark `q` as required** on `GET ~/students/search` (the server already answers 400 without it) | Generated clients and forms can't know | The UI treats `q` as required | P1 |
| 5 | **Spec: enums for string fields** (complaint category and status, concern topic, payment mode, fee frequency, data-request type, severity, RSVP) | Forms can only offer free text | `web/src/enums.ts` copies the values from `src/model/*.go` | P1 |
| 6 | **A student's own class**: `GET ~/me/children` is parent-only and a student has no "me" call that returns their class | The student's "My classes" page cannot find the class | The student opens their record with `GET ~/students/{own id}` | P1 |
| 7 | **List parents** (`GET ~/parents`) and **read or edit one parent** (`GET/PUT ~/parents/{id}`) | The office cannot find a parent to link or correct | Parents are picked from `GET ~/users` | P1 |
| 8 | **List principals and accountants**, and edit them | Same | Shown inside `GET ~/users` | P2 |
| 9 | **Users edit their own phone or address**, with office approval | Common request; today only a data-correction request exists | Profile page points to "My data requests" | P2 |
| 10 | **School-wide exam list** (`GET ~/exams?from&to&classId`) and a date sheet | Exams can only be listed one division at a time | Pick a division, then an exam | P2 |
| 11 | **Timetable: update and delete a period**, a school-wide view, and substitutions | A wrong period cannot be removed (seen while seeding demo data: re-adding gives 409) | Only adding is offered | P1 |
| 12 | **Monthly register for a division** (`GET ~/classes/{id}/attendance?from&to`) | The register is one day at a time; a month view needs 30 calls | One day at a time | P2 |
| 13 | **Dashboard trends** (attendance and fee collection by month) | Charts need a series, not totals | Shows the 30-day totals | P2 |
| 14 | **Unread count on `GET ~/me/notifications/unread-count`** is typed as a bare `object` in the spec | Generated types can't see the `unread` field | Reads `unread` by name | P2 |

## 2. Features the backend does not have yet

| Area | Missing | Pri |
|------|---------|-----|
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
