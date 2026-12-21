# Sensitive personal data: who may read what

Most of the data in Vidhya belongs to children. This page lists the
personal fields we hold (or may soon hold), who may **read** each, and
which reads are audited. Writing is narrower still: only ADMIN and
PRINCIPAL edit a student's record.

"Teacher" always means a teacher **of that student**: the class teacher or
a subject teacher of the student's current division. Teachers never see
students of other divisions.

## Decided and enforced (December 2026)

| Field | ADMIN, PRINCIPAL | Class teacher | Subject teacher | ACCOUNTANT | STAFF (custom role) | Student, parent (own) | Read audited |
|---|---|---|---|---|---|---|---|
| Date of birth | ✅ | ✅ | ❌ | ❌ | ❌ (even with `students.profile`) | ✅ | ✅ |
| Home address | ✅ | ✅ | ✅ | ✅ today (open question) | `students.profile` only | ✅ | ✅ |
| Blood group | ✅ | ✅ | ✅ | ✅ today (open question) | `students.profile` only | ✅ | ✅ |
| Student email, phone | ✅ | ✅ | ✅ | ✅ | `students.profile` only | ✅ | no |
| Parents' name, email, phone (`GET …/students/{id}/parents`) | ✅ | ✅ | ✅ (e.g. child unwell) | only for students with **fees due**, also in `GET …/fees/outstanding` | ❌ | — | no |
| Gender, parent link | ✅ | ✅ | ✅ | ✅ | `students.profile` only | ✅ | no |
| Name, admission and roll number, division | ✅ | ✅ | ✅ | ✅ | `students.directory` | ✅ | no |
| Audit log (`GET …/audit-logs`) | ✅ (admin also sees the principal's reads) | ❌ | ❌ | ❌ | ❌ | ❌ | — |

The student and their parent keep the right to see the student's own date
of birth (their own data; DPDP Act 2023).

### Read audit

Every response that carries a student's date of birth, address or blood
group writes **one** `SENSITIVE_READ` row to the audit log per request:
who read, their role, the route, which fields, and every student whose
values were returned (a class list of 40 is one row naming 40 students).
Downloads of the full record (`…/students/{id}/export`) count as reads.
Phone and email are not logged. ADMIN and PRINCIPAL filter the log by
`action`, `actorId`, `actorRole`, `studentId` and dates, e.g. "who read this
child's date of birth this month?".

## Decided, to build when the fields are added

- **Aadhaar, category (RTE/EWS), medical details**: encrypted in the
  database, masked in responses (Aadhaar as `XXXX-XXXX-1234`), every read
  audited as above.
- **Keep a student's records 1 year after they leave**, then remove them.

## Still to decide

| # | Question | Proposal |
|---|---|---|
| G | Full Aadhaar behind a separate "Reveal" with a reason, audited? | Yes |
| H | Who sees RTE/EWS category? | ADMIN, PRINCIPAL, ACCOUNTANT; not teachers (RTE students should not be identifiable in class) |
| I | Medical: allergies and emergency conditions to all the student's teachers, other notes to class teacher and principal? | Yes |
| J | Parents update medical details, principal approves? | Yes |
| K | "Left" means Transfer Certificate issued or account switched off? | TC date, stored as "left on" |
| L | After 1 year: delete everything, or keep a minimal academic record? | Keep name, admission number, classes, marks, TC details; delete contact, address, date of birth, medical, Aadhaar, parent links, login |
| M | Remove a parent's account 1 year after their last child leaves? | Yes |
| N | Same rule for teachers and staff who leave? How long to keep the audit log? | Yes; audit log 3 years |
| O | Principal can block a parent barred by court order? | Yes |
| P | Student photos: who sees them, in lists? | Staff of the student only |
| Q | Teachers download class lists with addresses? | Screen only |
| R | Refuse processing until a parent's consent is recorded (DPDP)? | Yes, for new admissions |
| S | Should the ACCOUNTANT still see home address and blood group? | No: accountants need contact details for fees, not address or health |

## How it is enforced

`src/web/sensitive.go`: `limitStudentFields`/`limitStudentList` clear the
fields a caller may not read and write the read audit, on every response
that returns student records (student get and list, a parent's children);
`handleStudentParents` serves parent contacts. Tested by
`sensitive_test.go`.
