# Role review: can every person do their job, and only their job?

This review takes the point of view of each person who uses Vidhya: the
principal, a teacher, a student, a parent, the accountant, a librarian, a
trustee, and anyone with a custom role. For each one it asks two questions:

1. **Happy:** can they do everything their job needs, without phoning the
   office?
2. **Safe:** can they see anything their job does *not* need? This covers
   another child, another division, another school, and fields such as
   Aadhaar, date of birth and address.

Each persona is checked by a test that walks through a working day
(`src/web/personas_http_test.go`). Three sweeps over **every** route back
the answers (`src/web/data_leak_sweep_test.go`):

| Sweep | What it does | Result |
|-------|--------------|--------|
| Other school, its path | Every role of school B calls all 225 school routes of school A | All 1,125 calls refused (403) |
| Other school's ids | Every role of school B calls the 126 routes that take an id, with A's real ids, on B's own path | All refused (4xx); A's data unchanged |
| Other child | A parent, a student and a teacher of another division call all 19 "read a student" routes for a child who is not theirs | All refused (403/404) |

A route added tomorrow is swept automatically, so no list needs updating.

The frozen permission matrix is `expectedRBAC` in
`src/web/router_security_test.go`. A change to who may call a route fails CI
until a reviewer updates it.

---

## Principal

**Happy.** Runs the school:

- divisions, teachers, students and parents;
- correct anyone's name, surname and phone in the school (teachers, students,
  parents, accountants, staff); only a principal's own details stay with the
  platform admin;
- timetable, exams (publishing results), report-card remarks and promotions;
- fees (setting, approving, waiving, reversing), concessions and dues;
- leave, announcements and holidays;
- parent-teacher meetings for any division;
- settings and modules;
- the dashboard (counts, attendance rate, fees collected, upcoming meetings);
- alerts and the audit log, including verification of its seals;
- legal duties: privacy notice, consents, data requests, breach incidents,
  child-protection concerns, police verification and the admission register;
- free learning courses (For everyone and Syllabus), and whether the school
  has the Premium package;
- ordering the Premium package for 1, 2 or 3 years at the school's price,
  paying it by UPI with the reference, cancelling before paying, and the
  school's orders. The principal never sets a price (only the platform admin
  sets the price list and a school's own prices) and never approves an
  order; the admin's reason for a concession is not shown to the school.

**Never sees Premium Pro.** Premium Pro is the company's paid business with
the family: the principal (and every other school role: teachers, the
accountant, custom staff) gets 404 on a Premium Pro course and never sees who
enrolled, what was paid, the progress, the certificates or the audit entries.
Schools no longer charge for courses.

**Safe.** The principal sees only their own school (sweep 1). Aadhaar is
masked until a reveal, and every reveal is audited.

By the owner's decision, the platform ADMIN keeps these three:

- creating custom roles and giving them to staff;
- unlocking an approved fee year;
- onboarding schools.

**Gaps.** None blocking.

## Teacher (class teacher or subject teacher)

**Happy.** A teacher can:

- see "my classes" and "my timetable", and the students of the divisions they
  teach;
- mark attendance;
- as class teacher, approve or reject leave for students of their own division
  only (another division's request reads as not found); approved days show as
  LEAVE in the register;
- set homework;
- create exams and enter marks;
- write report-card remarks for their students;
- schedule a parent-teacher meeting for a division they teach, see who
  accepted, reschedule or cancel it, and record attendance and notes
  afterwards;
- raise a child-protection concern;
- apply for leave;
- read announcements, holidays and their notifications.

**Safe.** A teacher reaches only the divisions they are allocated to (class
teacher or subject teacher). Another division is refused on every route,
including meetings. They have:

- no fees or payments;
- no Aadhaar and no reveal;
- no publishing of results (the principal publishes and finalises);
- marks: no deadline before publishing; in the 10 days after, corrections
  only with a reason (audited, family told); after that, or once the
  principal finalises, no changes by anyone;
- attendance: only today and the 3 days before; older dates go to the
  principal;
- no audit log and no school dashboard.

Teachers see blood group and address, as the owner decided, but only the
class teacher sees the date of birth.

**Gaps.** None blocking.

## Head of department (a teacher appointed per subject)

**Happy.** Everything a teacher does, plus, for their own department only
(the teachers expert in that subject): see the teachers and their
expertise, today's attendance and leave; mark their attendance; approve or
reject their leave.

**Safe.** A head sees no teacher outside the department, no other
department and no other school (`TestHOD_DepartmentScope`). They never act
on their own record: their own leave goes to the principal. They do not
edit teacher profiles, appoint heads or change expertise (principal and
admin only).

**No head.** A head is optional. Where a subject has none, or the school
has switched off "Heads of department" for teachers, the principal marks
attendance and decides leave (`TestHOD_Optional_PrincipalHandlesWithoutAHead`,
`TestRolePermissions_HeadsOfDepartmentCanBeSwitchedOff`). A head decides
pending leave only; the principal's decision is final.

## Vice principal

A teacher with the designation `VICE_PRINCIPAL`. Same access as any teacher
(`TestVicePrincipal_HasTeacherAccessOnly`); shown below the principal on the
organisation chart.

## Student

**Happy.** A student can see:

- their own profile, attendance and published marks;
- the timetable, homework and exam dates of their division;
- announcements;
- the holiday list and term dates (open to every signed-in person in this
  change; before it, only staff and teachers could see them);
- co-curricular activities (and enrol in them);
- their meetings and their notifications;
- learning: free courses, Premium courses while the school has the package,
  and Premium Pro courses: enrol, pay by UPI with the reference, and watch
  once the platform admin approves.

**Safe.** Classmates' records, other divisions, results before they are
published, parents' contact details, fees reports and the school meeting list
are all refused.

**Gaps.** None blocking.

## Parent

**Happy.** For each of their children, a parent can see:

- the profile, attendance summary and published marks;
- the **progress card** (the report card as JSON and as PDF);
- timetable and homework;
- fees and receipts;
- announcements, holidays and term dates.

They can also:

- apply for leave for their child;
- enrol their child in an activity;
- see their children's Premium Pro enrolments and pay the fee (the child
  enrols; the parent does not play Premium Pro lessons);
- update medical details;
- give or withdraw consent and download all of their child's data;
- raise a data request.

New in this change:

- **Parent-teacher meetings.** A parent gets an email and an in-app
  notification for each meeting, sees the agenda and their child's time
  slot, and accepts or declines with a note. They are told when the meeting
  moves or is cancelled. Afterwards they read the teacher's notes.
- **Notifications page.** Each person has their own inbox, an unread badge,
  and actions to mark one or all notifications read.

**Safe.** A parent sees only their own children: another family's child is
refused on every route (sweep 3). In a meeting a parent sees only their own
child's slot and notes, never the number of families coming or their
answers. A parent under a court-order block gets no invitation and cannot
answer. A parent cannot see school lists, staff screens or the dashboard.

**Progress card: verified.**

- A parent sees the progress card of their own child.
- Marks stay hidden until the principal publishes the exam, then appear on
  the card and in the PDF.
- Another child's card is refused.
- Covered by `TestPersonaParentDay` and `TestPublishResultsAndReportCard`.

**Gaps.** None blocking.

## Accountant

**Happy.** The accountant can:

- see fee items, plans and concessions;
- collect payments and print receipts;
- see the dues (outstanding) report and the payments list;
- see the students list, to find a payer.

**Safe.** They have no marks, attendance, meetings, audit log or dashboard.
Reversing a payment or waiving a fee needs the principal.

**Gaps.** None.

## Librarian (custom role)

Vidhya has no fixed LIBRARIAN role, so that a school does not hand out more
than a library needs. The ADMIN creates a **"Librarian"** custom role with
`students.directory` and gives it to a STAFF user, either for all divisions or
for some.

**Happy.** The librarian can search students and see their name, admission
number, roll number and division, which is enough to issue a book to the
right child. They also see announcements, holidays and their notifications.

**Safe.** They do not see:

- email, phone, date of birth, address or blood group (checked);
- marks, fees or attendance;
- the sensitive profile or the parents.

**Gap: no library module yet.** Vidhya does not record books, issues,
returns or late fines. Until it does, the library keeps its own register and
uses Vidhya only to look students up. A library module (catalogue, issue and
return, fines through the fee ledger, overdue notices through the
notification inbox) would fit the existing patterns. It is listed as a
proposed next feature.

## Trustee / management committee (custom role)

New in this change: the permission **`reports.read`** ("See school-wide
totals").

The ADMIN creates a **"Trustee"** custom role with `reports.read` for **all
divisions** and gives it to the trustee's STAFF account.

**Happy.** The trustee sees the school dashboard:

- number of students, teachers and divisions;
- pending leave;
- attendance rate over the last 30 days;
- fees collected in the last 30 days and in total;
- upcoming parent-teacher meetings.

They also see announcements and the holiday list.

**Safe.** The dashboard is aggregate only and no field names a child. A
trustee cannot open:

- the students list or any student;
- fees by student, payments or the dues list;
- marks or attendance;
- the audit log or meetings.

A reports role limited to some divisions is refused the dashboard (403). It
would otherwise learn about divisions it does not cover.

**Family concerns.** A parent can raise a concern about their own child, and a teacher about a child they teach. The thread is visible to the child's parents, the class teacher, the teacher who raised it and the principal. Other teachers, the accountant, custom roles and the student cannot see it, and a parent under a court-order block loses access.

**Complaint box.** A second permission, **`complaints.handle`**, lets a
trustee read and act on the complaint box (abuse reported by students and
parents). It must cover all divisions. It is the only way a complaint about
the principal reaches anyone at the school, so every school should give it
to at least one trustee. Trustees also get the daily complaint summary.
A complaint is resolved by the person who filed it or by the principal (a
trustee, for one about the principal). The principal or a trustee can set
up a meeting with the people concerned; invitees learn only when and where.

**Head of department removed.** Removing or replacing a head takes away the
department (its teachers' attendance and leave) and nothing else: the
teacher keeps their classes, attendance, marks, homework and own leave.

**Emergency button.** Students, teachers, the accountant, staff (any
custom role) and the principal can press it; parents cannot, and the
platform admin only reads. Those alerted are the principals, the student's
class teacher and the people picked (staff of the school, and students; a
student only classmates). An emergency is visible only to whoever pressed
it, those alerted, the principal and the admin. The audit log (principal
and admin only) records who pressed it, who responded, who was added and
who closed it.

**Gap (later).** Trustees often want a monthly PDF and a term-wise fee and
attendance trend. The data is all there, but no report endpoint has been
built yet.

## Other custom roles

Examples are a substitute teacher, lab assistant, bus attendant, data-entry
operator or office clerk. The ADMIN combines permissions from a fixed
catalogue:

- students directory or full profile;
- attendance (read or mark);
- marks (read or record);
- homework;
- timetable;
- fees (read or collect);
- reports.

The ADMIN can limit the role to some divisions and give it an end date.

**Safe by design.** No permission creates users, changes roles, waives fees,
reveals Aadhaar or changes settings, so a custom role cannot be used to gain
more access. Each STAFF request is checked against the permission and the
divisions the role covers (`StaffGrants`). The RBAC test proves STAFF
reaches nothing else.

---

## Role permissions (every fixed role)

Each fixed role has default permissions (`model/role_permission.go`). The
principal switches those of teachers, accountants, parents and students on
or off for their school; the platform admin also the principal's. A switch
can only take away: every permission gates routes the role already reaches,
so the role tables below remain the upper limit
(`TestRoleCapabilityCatalogueIsSafe`). Rights no school may remove: signing
in and two-factor, notifications, privacy notice and data requests,
consents, the complaint box, child-protection reports.

| Who | May change | Never |
|-----|------------|-------|
| Platform admin | Every configurable role, including the principal | Their own (not configurable) |
| Principal | Teachers, accountants, parents, students | The principal's own; another school |
| Everyone else | Nothing (sees what is switched off for them) | Any role |

## What changed in this review

| Change | Why |
|--------|-----|
| Role permissions (`/role-permissions`, `/me/role-permissions`) | Schools differ: one has no heads of department, another does not let teachers see fees. The principal sets what each role may do, within the defaults. |
| Optional heads of department | Some schools have no heads, or heads for some subjects only; the principal handles the rest. |
| Complaint box for everyone | Staff need a confidential channel too (a teacher about a colleague). The platform admin reads complaints for oversight, but acts on none. |
| Parent-teacher meetings (`/meetings`, `/me/meetings`, `/students/{id}/meetings`) | Teachers schedule a meeting with an agenda and slots. Parents are told by email and in the app, accept or decline, and read notes afterwards. |
| In-app notifications (`/me/notifications`) | Each person has a notifications page with an unread badge. |
| Holidays and term dates for everyone signed in | Students, parents and the accountant could not see the school calendar. |
| `reports.read` custom permission and richer dashboard | Trustees need school-wide totals without seeing any child. |
| Sweep tests over every route | Cross-school and cross-family isolation is proved for every route, current and future. |
| Persona tests | Each person's working day is tested on both sides, "can" and "cannot". |
