# What Vidhya does today

This is the inventory of every feature built so far: what it is for, who uses
it, and where its code lives. Each package also opens with a comment that
explains why it exists (`src/services/<module>/`). For the endpoints, see
`README.md` §5 and `docs/api/openapi.yaml`.

**Roles.** The fixed roles are:

- ADMIN (the platform owner)
- PRINCIPAL
- TEACHER
- ACCOUNTANT
- STUDENT
- PARENT
- STAFF (anyone given custom roles, such as a librarian or a trustee)

`docs/architecture/role-review.md` checks each one.

## 1. Schools and people

| Feature | Why / what | Code |
|---------|------------|------|
| One-call onboarding | Sets up a whole school in one atomic call: principal, year, subjects, teachers, divisions. Built for 100 schools at a time. | `services/onboarding` |
| Schools, activation, deactivation | A deactivated school's users cannot sign in, and their tokens stop working. | `services/school` |
| Users and invitations | The office creates teachers, students, parents and accountants. An invitation email sets the password. Accounts can be deactivated, reactivated and unlocked. | `services/auth`, `handlers_users.go` |
| Sign-in security | Bcrypt passwords and lockout after failed tries. Two-factor sign-in (TOTP plus recovery codes) is mandatory for staff. Short-lived tokens with refresh; a browser keeps the refresh token in an httpOnly, SameSite=Strict cookie (`X-Refresh-Transport: cookie`) so page scripts never see it. | `services/auth` |
| **Sessions end on time** (new) | A session lasts **an hour**. Five minutes before the end the app asks "Continue your session?"; only **Continue** gives another hour, and background calls never keep an unattended screen signed in. Nobody answering means a sign-out at the hour; the server stops accepting the session at the same moment. Every session ends for good 12 hours after sign-in. **Restarting or redeploying the API signs everyone out.** "Sign out here" ends only this device's session; "Sign out everywhere" ends all. Nobody is signed out for a connection problem: a refresh that gets no answer, a 5xx or a 429 keeps the session (only a refresh the server refuses ends it). Tabs share one refresh at a time (a Web Lock) and pass the new token to each other, so two tabs never spend the same single-use refresh token. Refresh has its own limit, ten times the sign-in limit, so a whole school behind one Wi-Fi address is never refused. | `services/auth`, `web/src/components/SessionTimeout.tsx` |
| Parents linked to children | One parent can have many children and one child many parents. A court-order block bars a parent from a child at once. | `services/parent`, `handlers_parent_blocks.go` |
| Custom roles | The ADMIN builds roles from a fixed permission catalogue, limited to some divisions and with an end date. No permission can gain extra access. | `services/staff`, `model/custom_role.go` |
| Police verification register | Records each staff member's police verification (POCSO and NCPCR). Lists those not yet verified. | `services/records` |
| **Parents directory and contact edits** (new) | The office finds a parent by name, email or phone (with their children), and corrects a parent's, accountant's or STAFF member's name or phone; only the platform admin edits a principal. Email, the sign-in name, is never changed here. | `services/people` |
| **Profile change requests** (new) | Anyone asks to change their phone; a student, or a parent for their own child, asks to change the home address. Nothing changes until the principal approves; approving applies it once, and two reviewers cannot both apply it. One pending request per field and person. | `services/people/profile_changes.go` |
| **Teacher expertise** (new) | Each teacher has the subjects they can teach (Sunil: English and Mathematics). A teacher can be given a division subject or a timetable period only in a subject of their expertise; the picker lists only those teachers. A subject still taught or headed cannot be removed. Recorded at onboarding and backfilled from existing assignments, so nothing working breaks. | `services/department`, `repository/expertise.go` |
| **Heads of department** (new) | The principal appoints one head per subject from that subject's experts. The head keeps every teacher power and also sees the teachers of their department only (expertise, today's attendance, leave), marks their attendance and approves or rejects their leave. A head never acts on their own record: their leave goes to the principal. Profile edits stay with the principal. | `services/department`, `handlers_department.go` |
| **Heads of department are optional** (new) | A school may have no heads, or heads for some subjects only. Where a subject has no head, the principal marks its teachers' attendance and decides their leave, as before. A head decides only leave that is still pending: once the principal has decided, only the principal can change it (409). The principal can remove a head; the old head loses the department at once. Audited (`HOD_APPOINTED`, `HOD_REMOVED`, `LEAVE_REVIEWED_BY_HOD`). | `services/department`, `handlers_department.go` |
| **Role permissions** (new) | Every fixed role has default permissions (36 in all: 13 for teachers, 5 accountants, 8 parents, 5 students, 5 the principal). The principal switches teachers', accountants', parents' and students' permissions on or off for the school; only the platform admin does so for the principal; nobody for the admin. Safe by construction: a permission only gates routes the role already reaches (a test proves each against the frozen role table), so switching one on never widens access, and the row-level rules (own divisions, own child) always apply. Signing in, notifications, privacy and data requests, consents, the complaint box and child-protection reports are never switchable. Off means hidden in the app and refused by the server (403 naming the permission), for that school only. Changes and resets are audited with what changed. | `model/role_permission.go`, `services/rolepolicy`, `web/role_gate.go` |
| **Vice principal** (new) | A teacher with `designation = VICE_PRINCIPAL`: teacher access only, shown below the principal on the organisation chart. | `services/teacher` |
| **Organisation chart and school charts** (new) | For the principal and admin: principal → vice principal → departments (head, then teachers) → accountants and staff, a class-wise view, and charts of boys and girls per standard and division, attendance today and over 30 days, and staff present. Numbers only: no chart names a child. | `services/orgchart`, `web/src/pages/Organisation.tsx` |
| Leaving and erasure | Records the leaving date. Personal data is erased a year later; the audit log is kept for 3 years. | `services/retention` |

## 2. Academics

| Feature | Why / what | Code |
|---------|------------|------|
| Standards and divisions | Class 7 can have divisions A to D. Divisions can be created in bulk, are listed grouped by standard, and students move between them in bulk. **A move is only between divisions of the same standard and year** (7-A to 7-C); changing the standard is a promotion, and the move, the student edit and the division edit all refuse it. | `services/academic`, `services/operations` |
| **Record formats** (new) | One format everywhere, checked by the server and offered as choices in the UI. A standard is Nursery, LKG, UKG or 1 to 12, a division one or two capital letters, so a division reads **4-A** or **10-B** (never "4th standerd-A"); the grade level follows the standard. An academic year is `2026-27` (consecutive years). An admission number is letters, digits, `/` and `-`, up to 30, stored in capitals and unique in the school whatever the case. A roll number is 1 to 999. Gender and blood group are fixed lists. A person's name has letters (any script), spaces and `. ' -` only. Divisions saved earlier in another form are renamed by changeset 044 when their grade level says which standard they are. | `util/formats.go`, changelog 044 |
| Subjects and allocation | Class teacher and subject teachers per division. Teachers see only the divisions they teach. | `services/academic`, `web/access.go` |
| Academic years, terms, holidays | The school calendar. Every signed-in person sees the holidays and term dates. | `services/calendar` |
| Timetable and homework | Per division. A period can be changed or removed (a clash gives 409), and the office sees the whole school's week with class, subject and teacher names. | `services/operations`, `services/schoolview` |
| Attendance | Daily and in bulk, kept consistent with the division, with a summary and CSV export. **Teachers and staff mark or correct attendance only for today and the 3 days before** (IST; no future dates); older dates need the principal or the admin. Every change to a status already entered, and every deletion, is audited as `ATTENDANCE_CHANGED` with the old and new status. A division's **monthly register** gives each student's status for every day of the month, with totals. | `services/attendance` |
| **Absence alerts to parents** (new) | When a child is marked absent for the day, each parent gets an in-app notification and an email the same day, naming only their own child. If the teacher corrects the mark, the family gets a correction. Saving the register again sends nothing more. No alert for period-wise marks, for registers older than two days or future dates, when approved leave covers the day, or to a parent barred by a court order. Sending never blocks the save; a failure is logged as `ABSENCE_ALERT_FAILED` with the request ID. | `services/attendance/alerts.go` |
| **Absent several days in a row** (new) | When a child has been absent for the school's `absenceAlertDays` school days in a row (3 by default, the same setting as the principal's alert), the parent's absence notice becomes a stronger one ("Riya has been absent 3 school days in a row … please contact the school today"). Days with no register (weekends, holidays) are skipped; a day of approved leave or any day present ends the run. | `services/attendance/alerts.go` |
| **Fee notices to parents** (new) | Parents are told at once when a payment is recorded (amount, date, mode, receipt number) and when one is reversed (with the reason). Every morning at 08:00 IST, families are reminded 3 days before an instalment falls due (with the late fee that will apply) and told the day after it falls due unpaid. Each reminder goes once per instalment (`fee_notices`), so a restart does not repeat it. | `services/fees/notices.go` |
| **School changes reach parents** (new) | A holiday added, moved or cancelled for a date in the next 30 days tells every parent of the school (in the app and by email); holidays further ahead stay in the calendar only. Every announcement now reaches its audience's parents in the app; email stays the publisher's choice (`notifyEmail`). Meeting changes and cancellations were already sent to invited families. | `services/calendar/notices.go`, `services/operations` |
| **Family concerns** (new) | A two-way thread about one child between the parents and the school. A parent raises it about their own child; a teacher about a child they teach; the principal about any child. The other side is told at once, and every reply and the closing too. Visible only to the child's parents, the class teacher, the teacher who raised it and the principal (admin oversees). Messages are encrypted; emails carry the child's first name and the subject only. A court-order block removes the parent from the thread. Abuse goes to the complaint box instead. | `services/familyconcern`, `handlers_family_concerns.go` |
| Exams and marks | Per division or for a whole standard. The office sees the school's exam calendar by date range. Marks are entered singly or in bulk, **only from the exam's date** (the day in India): before it, entering, correcting and publishing are refused, and an exam that has marks cannot be moved to a date that has not come. Results are hidden from families until the principal publishes them, with **Publish results** on the marks page (only once marks are saved; a confirmation says who will see them). The same page offers **Hide results** and **Finalise marks** during the correction window, and asks for the reason of a correction. | `services/exam` |
| **Marks lock** (new) | Stops a teacher from quietly raising a favourite student's mark later. Before publishing there is no deadline: the teacher takes their time. Publishing opens a **10-day correction window** (fixed at the first publication; unpublishing does not move it): a mark can still be corrected for a re-check or a totalling error, but each change needs a reason, and the student and parents are told the old mark, the new mark and why. After 10 days, or when the principal presses **Finalise**, the marks are **final**: no one, the principal and the platform admin included, can change, delete or unpublish them, or edit or delete the exam. Every change to a mark already entered is audited as `MARKS_CHANGED` with the old and new mark, the reason, who changed it and when; only the principal and the admin read the audit log. Exams carry `marksStage` (DRAFT, CORRECTION, FINAL) and `correctionUntil`. | `services/exam/publish.go`, `handlers_results.go`, changelog 039 |
| Grading bands | Each school sets its own grading scale. | `services/grading` |
| Report card (progress card) | Marks, percentage, grade, attendance and the teacher's remark, as JSON and as a real PDF. Parents and students see only published results. | `services/exam/report_card.go` |
| Promotions | Promote students one by one or a whole division. | `services/operations` |
| Co-curricular activities | Plan, announce, enrol, track, record results and keep a winners board. | `services/activity` |
| **Syllabus by standard** (new) | The principal publishes each standard's syllabus for the year (units and topics, optionally a PDF up to 20 MB, per subject or for the whole standard). Open to the whole school: every teacher, student and parent reads every standard's syllabus and PDF, filtered by standard and subject. | `services/learning/syllabus.go`, Learning > Syllabus |
| **Learning: video courses** (new) | Four kinds. **For everyone** (GENERAL): safety, first aid, life skills, open to every student and staff member; the platform admin's courses reach every school. **Syllabus** (SYLLABUS): lessons for one standard (NCERT or board), open to that standard with no enrolment. Schools make only these two, always free: the principal either kind, a class teacher syllabus courses for the standards of their own divisions. **Premium** (PREMIUM) and **Premium Pro** (PREMIUM_PRO) come from the platform admin (below). A course starts as a draft only its makers see and is published once a lesson is ready. Lessons are uploaded videos (MP4 or WebM, checked by content, up to `LEARNING_MAX_VIDEO_MB`) or, on general and syllabus courses, YouTube links shown in the privacy-enhanced player. A video plays only from a link signed for that person and lesson, valid two hours and checked again on every request, so a copied link stops working and a withdrawn enrolment stops playback at once. Courses and videos can be filtered by kind and standard (staff), and then by subject; the subject list offers only the subjects that have courses in the chosen standard, and students and parents get the subject filter on their shelves too. A student's place is saved as they watch and a lesson counts as done once 95% of it has been played; parents and the child's teachers see progress per course. Every write is in the audit log. | `services/learning`, `platform/media`, `handlers_learning.go`, `web/src/pages/Learning.tsx`, changelog 042 |
| **Premium and Premium Pro** (new) | **Premium**: the platform admin gives a school the **Premium package** until a day (it ends by itself after it); while it lasts, all the school's students and staff see and play Vidhya's premium courses free. **Premium Pro**: paid courses from Vidhya, for example "AI and robotics" at ₹100, fee set by the admin. The student enrols (the fee is fixed then); the student or a parent pays the company by UPI (the app shows the company's UPI ID, `LEARNING_PRO_UPI_ID`, and a link that opens a UPI app) and types the transaction reference, usable once; the platform admin checks it and approves, or refuses or later withdraws with a reason, and the family is told in the app. **Hidden from the school**: the principal, teachers and every school role never see Premium Pro courses, enrolments, payments, progress, certificates or their audit entries (routes under `/v1/learning/pro…` with no school, audit rows without a school, in-app notices only). The schools' own earlier premium courses became free syllabus courses; their old enrolments and fees stay as read-only history (Former paid courses). | `services/learning/pro.go`, `handlers_learning_pro.go`, Learning > Premium Pro, Courses for every school, changelog 047 |
| **Videos by standard, and own standard and below** (new) | A student sees the video courses of their own standard and every standard below it (a Class 5 student: Nursery to Class 5), never a higher one, for every kind of course (Syllabus, Premium, Premium Pro); a parent what their children see. Students, parents and staff filter by standard, then by subject; platform courses carry a subject name set by the admin, matched by name with the school's subjects. | `services/learning/learning.go`, Learning > Courses and videos, changelog 049 |
| **Courses for several standards; play links bound to the browser** (new) | A course is tagged with one or more standards (or none: every standard); the lowest decides who sees it (that standard and above) and the standard filter lists it under each tag. A play link is signed, lasts two hours and is bound to the browser that asked for it by an httpOnly cookie, so a copied link plays nowhere else; a Premium Pro video plays only for the approved student, and a withdrawal stops it at once. | `services/learning/learning.go`, `platform/media`, `handlers_learning.go`, changelog 050 |
| **The school buys the Premium package** (new) | The principal orders the package for **1, 2 or 3 years** under Learning > Courses and videos > Premium package, pays Vidhya by UPI with the transaction reference (used once across all payments), and may cancel before paying; the platform admin checks the money and approves (the package runs from today, or after its current end, for the years ordered) or refuses with a reason; the principals are told in the app, and the package ends by itself after its last day. **Prices are the platform admin's alone**: a price list for every school (by default ₹20,000 / ₹40,000 / ₹50,000 for 1 / 2 / 3 years) and, for a school that asks for a concession (a government school, for example), its own price for any plan with a reason only the admin sees; the principal sees the price and the list price. An order keeps the amount it was placed at. Every step is in the school's audit trail. A real merchant gateway is phase 2. | `services/learning/package_order.go`, `handlers_learning_package.go`, Learning > Premium package, Courses for every school > Premium package and Package orders, changelog 048 |
| **Completion certificates** (new) | When a student has played every lesson of any course to the end, a certificate is issued once: the student's name, the course, the completion date (IST), the school and a serial number, as an A4 PDF. The student, their parents, their teachers and the principal can download it; no one from another school or family can. | `services/learning/certificate.go`, changelog 043 |
| **Lesson files on S3** (new) | Set `MEDIA_S3_URL` and new uploads go to S3, encrypted, playing from 5-minute presigned links; leave it empty and they stay on the server's disk. Earlier files keep working either way. | `platform/media/s3.go` |

## 3. Communication

| Feature | Why / what | Code |
|---------|------------|------|
| Announcements | School-wide, per standard or per division, sent by email too. | `services/operations` |
| Leave requests | Students, parents and teachers apply; the office reviews. | `services/operations` |
| **Student leave, approved by the class teacher** (new) | A student (or parent) applies under Leave → My leave. The class teacher sees only their own division's requests (Leave → My class's leave) and approves or rejects; the principal can still decide any request. Approving writes **LEAVE** in the register for each school day of the leave (Sundays and holidays skipped): an absent mark becomes LEAVE; a present, late or half-day mark stays. Marking a student absent on an approved-leave day saves LEAVE. Rejecting an approved leave turns past LEAVE marks back into ABSENT and clears future ones. A teacher of another division gets 404; parents and students cannot review (403). Registers, monthly sheets and summaries show a Leave column. | `services/operations`, `repository/pilot_repository.go`, changelog 046 |
| **Principal corrects anyone's name and phone** (new) | "Correct a person's name or phone" on Users and accounts now works for teachers and students too (it used to refuse with "edit teachers and students through their own endpoints"). A principal's own details stay with the platform admin. | `services/people` |
| **Parent-teacher meetings** (new) | The class teacher, a subject teacher or the principal schedules a meeting with an agenda, a mode (in person, online or phone) and family time slots, for a whole division or chosen students. Each parent gets an email and an in-app notification and accepts or declines. Families are told again if it moves or is cancelled. Afterwards the teacher records attendance and notes, which the family reads. | `services/meeting`, `handlers_meetings.go` |
| **Reschedule a meeting** (new) | Each scheduled meeting has a **Reschedule** button. The dialog shows the current time and asks for the new date, start and end time (IST, start first, end must be after start), the slot per family (0 for everyone together), the mode, the place or link, and a reason the families read. Every invited family gets their new slot and the reason, and their earlier answer is cleared so they confirm again. Cancelled or completed meetings cannot be moved. | `services/meeting`, `web/src/components/Reschedule.tsx` |
| **Meetings in the audit log** (new) | Scheduling (`MEETING_SCHEDULED`), a family's answer (`MEETING_RESPONSE_RECORDED`), moving the time (`MEETING_RESCHEDULED`), any other change (`MEETING_EDITED`), cancelling (`MEETING_CANCELLED`) and the outcome (`MEETING_OUTCOME_RECORDED`) each write a row with the meeting before and after: title, division, mode, place, start and end, slot length, status, agenda, how many families were invited, accepted, declined and attended, and the reason. No child's name or detail goes in the row. Only the principal (own school) and the admin read the audit log. | `handlers_meetings.go` |
| **Notifications page** (new) | Each person has their own inbox with an unread badge and can mark notifications read. Every meeting invitation, change, cancellation and note appears there. | `services/meeting` (inbox), `/me/notifications` |
| **Emergency button** (new) | A red **Emergency** button sits in the top bar of every page for students, teachers, the accountant, staff and the principal. Pressing it asks what happened (accident, unwell, fire, threat, other), where, and optionally who else to alert: any teacher or staff member, and students (a student may pick only classmates). Alerted at once, in the app and by email: every principal, the student's class teacher (when a student presses it) and the people picked. A red banner then shows on every page for everyone alerted until it is closed. Anyone alerted presses "I am responding"; the person who pressed it or the principal adds more people or closes it. Parents are never alerted and cannot press it; the platform admin sees every emergency but does not raise or respond. Each step is in the audit log (EMERGENCY_RAISED names who pressed it; the free-text note stays out of the log), which only the principal and the admin read. One open emergency per person, at most 20 people per alert, no contact details shown. | `services/emergency`, `handlers_emergency.go`, `web/src/pages/Emergency.tsx` |
| **Complaint box** (new) | Anyone in the school files in confidence: a student, a parent for their child, a teacher, the accountant or staff, about anyone in the school (found by name: a teacher about another teacher, a student, a parent) or about something that happened. Categories include abuse, bullying, harassment and misconduct. Only the person who filed it, the principal, trustees (custom role with `complaints.handle` for all divisions) and the platform admin can read it; the admin reads but does not act. The person it is about never sees it, even if they are a trustee. A complaint marked "about the principal" is hidden from the principal and goes to trustees only. The text is encrypted. Emails carry only the category, never the account or the child's name. Sexual abuse is flagged for the police report the POCSO Act requires. The filer gets help numbers (112, Childline 1098) and is told when there is an update. Every day at 08:00 IST the principal and trustees get the totals: pending, resolved, new, oldest waiting. **Resolving:** a complaint is resolved by the person who filed it ("Mark resolved", with an optional encrypted note; the principal and trustees are told) or by the principal (a trustee for one about the principal); either way it is final. **Meetings:** after reading a complaint the principal (or a trustee) sets up a meeting with up to 20 people of the school: when, how long, where, an optional note. Each person is told in the app and by email as a confidential matter, never what the complaint says or who filed it, and the notice links to nothing; an open complaint moves to "in progress" and the filer is told. The principal can cancel it (the invitees are told). The filer sees only meetings they are invited to; the admin reads but does not act. Every step is in the audit log against the complaint, so a complaint about the principal stays out of the principal's audit and email logs, meeting rows included. | `services/complaint`, `handlers_complaints.go` |
| Email outbox | Every email is queued in the database and sent by a background dispatcher with retries, so an outage never loses one. Logged addresses are masked. | `platform/notify` |
| "Me" screens | A teacher's classes and timetable, a parent's children, my leave, my activities and my meetings. | `services/me` |

## 4. Fees

| Feature | Why / what | Code |
|---------|------------|------|
| Fee items, plans per standard, generation | Bill a whole standard in one call. | `services/fees` |
| Payments ledger and receipts | No overpayment. Receipts are numbered and printed as PDF. Reversals and waivers need the principal. | `services/fees` |
| Concessions and late fees | Concession types, per-student concessions and the late-fee policy. | `services/fees` |
| Dues report | Outstanding and overdue amounts by age. | `services/fees/reports.go` |
| Fee approval and lock | Under Delhi fee law, once the fee committee approves a year, its fees are locked; only the ADMIN can unlock them. | `services/fees/approvals.go` |
| RTE students | Kept chargeable at a reduced amount, by the owner's decision. | settings, `docs/architecture/legal-compliance.md` §8 |

## 5. Privacy, safety and law (India)

| Feature | Why / what | Code |
|---------|------------|------|
| Sensitive profile | Aadhaar, category, medical details and accommodations are encrypted at rest. Fields are masked by role. An Aadhaar reveal is audited. Parents may edit medical details. | `services/sensitive` |
| Date of birth rule | Only the ADMIN, the principal, the class teacher, the student and the parents see a date of birth. | `web/sensitive.go` |
| Consent | Under the DPDP Act, consent is recorded by the office or online by the parent, with the version of the privacy notice the parent saw. The history is kept. | `services/compliance` |
| Privacy notice and grievance officer | The notice is published in several languages and versioned. The grievance officer is shown to every family. | `services/privacy` |
| Data-rights requests | Access, correction and erasure requests, with a 90-day clock. | `services/privacy` |
| Full data export | A parent downloads everything held about their child. | `services/compliance` |
| Security incidents | Tracks the CERT-In 6-hour and Board 72-hour deadlines and notifies the families affected. | `services/privacy` |
| Child-protection concerns | Under POCSO, a concern is encrypted and visible only to officers, with a 24-hour deadline to report it to the police. | `services/childprotection` |
| Admission register | The statutory register, exported with an audited date-of-birth read. | `services/records` |
| Audit log | Every write, plus reads of sensitive data, is recorded. A daily hash-chain seal reveals tampering, and the log can be verified on demand. | `web/audit_writes.go`, `platform/audit` |
| Data residency | Infrastructure stays in Indian regions only. Logs are kept 180 days. | `devops/`, `docs/architecture/data-residency.md` |

## 6. Running the school

| Feature | Why / what | Code |
|---------|------------|------|
| **Green Valley demo school** (new) | `setup.sh` grows the demo into a whole made-up school: Nursery to Class 12 in 45 divisions, 61 subject teachers (each an expert in what they teach), a weekly timetable where no teacher is in two places at once, 450 students and their parents, attendance, a unit test, fees by stage, the syllabus of every standard and 19 video courses (syllabus courses in several subjects of Classes 5, 7, 10 and 12) whose lessons ffmpeg makes on the server (YouTube links only if given; nothing is downloaded). It finds what exists and adds only what is missing, so it can run again. Then `seed-scenarios.py` adds a test case for every feature (leave in every state, attendance and marks from excellent to poor, fees, complaints, meetings and more) and checks the rules (`devops/demo/TESTING-THE-DEMO.md`). | `devops/demo/seed-green-valley.py`, `devops/demo/seed-scenarios.py` |
| Settings and module switches | A school can switch off modules it does not use. Settings also hold the minority-institution flag, the grievance officer and the child-protection officer. | `services/settings` |
| **Attendance charts show the whole month** (new) | "Attendance, last 30 days" lists all 30 days; Sundays, holidays and unmarked days are named instead of silently missing. "Attendance by standard" shows one bar per standard, Nursery to 12, with a drop-down to pick one division and compare it with its sister divisions. | `services/orgchart`, `web/src/pages/Organisation.tsx` |
| Dashboard | Students, teachers, divisions, pending leave, the 30-day attendance rate, fees collected and upcoming meetings. **Trends** give attendance % and fees collected for each of the last 1–12 months. Open to the principal, and to trustees through `reports.read` (school-wide figures only for a role covering every division). | `services/analytics`, `services/schoolview` |
| Alerts | Daily alerts for the principal: divisions without attendance, long absences, low attendance, results not yet entered. A platform health summary for the ADMIN. | `services/monitoring` |
| Health and metrics | Liveness, readiness, Prometheus metrics and outbox health. | `handlers_health.go`, `platform/metrics` |
| Correlation IDs and logs | One `requestId` per request on every log line, with who made it (`userId`, `role`, `schoolId`). One access line per request (route template, status, time), WARN for refusals and slow calls, ERROR for 5xx and SQL errors. The ID is in the error body, the audit rows and queued emails, so a failed email leads back to its request. Never logs passwords, tokens, OTPs, SQL values or query strings. Why per request and not per session: [logging-and-correlation.md](operations/logging-and-correlation.md). | `requestid`, `web/access_log.go`, `logger`, `db/sqllog.go` |
| Postman collection | Every route, generated from the code, with example bodies and saved IDs. A test runs it against the API on every push; checked live with newman. | `docs/postman`, `web/postman_gen_test.go` |

## 7. How safety is enforced

- **Tenancy.** Every school route calls `resolveSchoolID`, and every id is
  checked against the school with `own()`. The database adds composite
  foreign keys that refuse a link across schools.
- **RBAC.** Every route declares its roles. The matrix is frozen in
  `expectedRBAC`, and a change fails CI until a reviewer updates it.
- **Sweeps.** Tests call every route as another school and as another
  family. See `data_leak_sweep_test.go`.
- **Worst cases.** Tests call every route with the wrong role, forged and
  expired tokens, and garbage input. See `worst_case_sweep_test.go`.
- **Personas.** Tests walk through each person's working day. See
  `personas_http_test.go`.
- **Catalogue.** Every test and what it proves:
  `docs/engineering/TESTING.md`.
- **Rules.** The rules in `docs/engineering/RULES.md` are checked by
  `tools/rulecheck` in CI, together with gofmt, vet, govulncheck, the tests
  on SQLite and the tests on Postgres migrated by Liquibase.

## 8. Web UI (`web/`)

The school's screens, for every role, built from the design boards
(top bar for who and where, side menu for sections, tabs for views).

- **Every API is reachable.** All 284 operations are on a screen
  (`docs/ui/api-inventory.md`), and a test fails if a new API has no place
  or if a role is shown a page the server would refuse.
- **Menus follow the person:** role, a STAFF member's custom-role
  permissions, the school's switched-off modules. Parents pick a child in
  the top bar and every page follows that child.
- **Daily jobs:** dashboards (principal: today's alerts and complaint
  counts; teacher: today's periods and classes; parent: each child's
  attendance and dues), the attendance register (one tap per child, one
  save), marks entry for a whole class, the fee counter with receipt PDF,
  the notification inbox, family-concern threads and the confidential
  complaint box.
- **Clear to use (UI v2):** a calm design system (bundled Inter and Space
  Grotesk fonts, one accent colour, icons for every page); a side menu that
  folds into groups or an icon rail; breadcrumbs; `Ctrl K` to jump to any
  page, tab or student; tables with names instead of IDs, a quick filter
  and sortable columns; "create" as the one primary button and edit,
  delete, approve in each row's ⋯ menu; forms in a side drawer with a
  toast on save; lists that need the academic year or month take them from
  the top bar, so no list opens on an error.
- **Purpose-built views:** a greeting dashboard with quick links and a
  "needs attention" list; Trends (attendance % and fees by month); the
  week timetable (add a period by clicking an empty cell, change or delete
  in place) and the whole school's day; the monthly attendance register;
  the exam date sheet; each child's card with an attendance ring.
- **Safe by design:** the access token stays in the tab; "Keep me signed
  in" puts the refresh token only in the server's httpOnly cookie and
  refreshes silently; links from emails drop their token from the address
  bar, downloads never put a token in a URL, errors show a reference for
  support. Rules: `docs/engineering/RULES.md` §7.
- **School at a glance (new):** donuts (boys and girls, attendance today,
  teachers today), columns of boys and girls per standard or division,
  30-day attendance and attendance per division, each with a "Show as a
  table" view; the organisation chart as a tree and class-wise; a
  Departments page with Teachers, Attendance and Leave tabs for the head.
- **Learning (new):** a student's shelves (For everyone, My syllabus,
  Premium with the school's package, Premium Pro) with progress bars; a
  course page with the player (signed video link or YouTube) and the lesson
  list; locked lessons show a lock. On a Premium Pro course, "Enrol for ₹X"
  and then a payment box (the company's UPI ID, a UPI link, the reference);
  a Premium Pro tab where a student or parent sees what is due and pays.
  Staff make free courses, add lessons, upload with a progress bar (the
  length is read from the file), publish and archive; a read-only Former
  paid courses tab; a Syllabus page per standard (PDF opened without putting
  the token in a URL); a Learning tab on the student profile; the admin's
  "Courses for every school" with Premium Pro enrolments to approve, the
  Premium package per school (price list, a school's own prices) and the
  schools' package orders to approve; the principal's Premium package tab
  (plans at the school's price, order, pay, cancel, history).
- **What the backend still needs** for the UI: `docs/ui/pending-backend.md`.

## Proposed next

- **Library module:** catalogue, issue and return, fines through the fee
  ledger, and overdue notices in the inbox.
- **Trustee reports:** a monthly PDF and term-wise trends.
- **Meeting reminders:** a reminder the day before a meeting (the outbox
  and inbox already exist).
