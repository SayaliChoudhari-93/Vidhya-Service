# Vidhya: gap analysis by role, fees design and roadmap

December 2026. This document looks at the product from the chair of a trustee,
principal, office/accounts staff, teacher, student and parent. It records
what the backend does today, what each of them will miss, and a design for
fees that can differ from school to school. Each gap is checked against the
code as it stands on `claude/festive-fermat-2s6ci7` (123 API operations).

Legend: **P1** needed before a paying school goes live · **P2** expected
within the first year · **P3** later or for larger schools.

## Progress (updated December 2026)

Done on `claude/festive-fermat-2s6ci7` (now 158 API operations, each with
tests for the happy path, wrong roles and other schools):

| Gap | What was built |
|---|---|
| 1. Fees too simple | Payment ledger (mode, date, collector, reference, receipt number per school and year), no overpayment, reversal and waiver with reasons, per-school fee policy (due day, late fee, partial payments, modes, receipt prefix), fee plans by class with monthly to annual instalments, concessions, late fees, day book, outstanding with ageing, receipt PDF |
| 3. Fixed roles | ACCOUNTANT role (always with two-factor sign-in) |
| 4. Per-school settings | School settings and module switches (fees, exams, attendance, timetable, homework, announcements, leave) |
| 7. Report card | Marks publishing (hidden from students and parents until published, frozen after), report card remarks, real report card PDF |
| 8. Views by role | Teacher's classes and timetable, parent's children summary (attendance and dues), my leave requests, student search |
| 10. Monitoring | Principal's daily alerts (unmarked attendance, long absences, low attendance, marks pending, overdue fees, failed emails); platform health for the Vidhya team |
| Bug | Promotions now move the student (single and whole-class, with hold-backs) |

Still open, each waiting on a decision in section 8 or on later phases:
online payments (gateway choice), SMS or WhatsApp (provider and DLT
templates), file uploads (storage choice), roles built from permissions
and the trustee role, admissions, certificates, transport, library,
payroll and Hindi.

---

## 1. Summary

The backend covers the academic core well: schools, users, classes and
subjects, attendance, exams and marks, calendar, timetable, homework, leave,
announcements, basic fees, consent and audit. It also has a strong security
base: two-factor sign-in, tenant isolation, an audit log and an email outbox.

What a school will miss most, in order:

1. **Fees are too simple to run a school's money.** No fee structure by
   class, no monthly or quarterly instalments, no concessions or late fees,
   and no receipts. Payments are kept only as a running total, so there is
   no record of who paid what, when, or how. See section 3.
2. **No online payment.** Parents in Delhi expect UPI and card payment
   through a gateway (Razorpay, PayU, Cashfree and similar).
3. **Only five fixed roles.** Real schools also have an accountant, a
   receptionist, class teachers, heads of department, a librarian, a
   transport in-charge and trustees. Each needs different access.
4. **No per-school settings or module switches.** Schools cannot turn
   modules on or off, or set their own rules (attendance rules, working
   days, receipt format, fee policy).
5. **Parents and students only get email.** No SMS, WhatsApp or app push,
   and no in-app inbox. The outbox table already allows SMS and PUSH, but
   nothing sends them.
6. **No file uploads anywhere.** No photos, documents, homework
   submissions, circulars or certificates.
7. **The report card PDF is a placeholder.** Report cards are the one
   document every parent sees.
8. **Missing views for each role.** A teacher has no "my classes and
   timetable" view, a parent cannot see the status of a leave request they
   submitted, and a principal's dashboard shows only four counts.
9. **No admissions, transport, library or staff payroll.** These are
   standard modules in Indian school ERPs.
10. **No monitoring that tells anyone something is wrong.** This covers
    both the school (fee defaulters, chronic absence, marks not entered)
    and the platform (errors, failed emails, backups).

---

## 2. Gaps by role

### 2.1 Trustee / management (owns one or more schools)

| Gap | Why it matters | Pri |
|---|---|---|
| No TRUSTEE role: read-only across the schools of one trust | Today it is ADMIN (every school on the platform) or PRINCIPAL (one school). Needs a "group" level between them | P2 |
| No financial reports: collection vs demand, outstanding by class, month-on-month trend, concessions given | The first thing a trustee asks for | P1 |
| No approval workflow for fee changes, large concessions or refunds | Money decisions need a second person (maker-checker) | P2 |
| No cross-school comparison (attendance, results, fee collection) | Trusts with several branches | P3 |
| No staff strength, salary cost or vacancy view | Needs an HR/payroll module | P3 |
| No yearly or statutory data export (UDISE+ style figures) | Required by the education department each year | P2 |

### 2.2 Principal

| Gap | Why it matters | Pri |
|---|---|---|
| Dashboard has only 4 counts (students, teachers, classes, pending leave) | Needs today's attendance %, absent teachers, classes with no attendance marked, marks pending, fee collection today/month, defaulters | P1 |
| No alerts (student absent 3+ days, attendance below 75%, marks not entered by the deadline) | The principal shouldn't have to go looking | P2 |
| No substitute-teacher arrangement when a teacher is absent | Daily task in every school | P2 |
| No exam schedule (date sheet) or seating plan; exams are created one subject at a time | Term exams have 6–10 papers per class | P2 |
| No marks lock/publish step: marks are visible as soon as they are entered | Results should go to parents only after the principal publishes them | P1 |
| No report card PDF with the school's logo and layout, co-scholastic grades, remarks, attendance | CBSE-style report cards | P1 |
| No transfer certificate (TC), bonafide or character certificates | Constant office requests | P2 |
| No discipline or incident log, and no counsellor notes | Child safety records | P3 |
| No staff appraisal or lesson-plan review | Academic quality | P3 |
| Leave approval only by principal/admin; class teachers can't approve student leave | Overloads the principal | P2 |
| No events or PTM scheduling with parent slot booking | Common request | P3 |

### 2.3 Office: accountant, receptionist, admin clerk

These people do the most clicks in a school ERP, and today they have no role
of their own. They must be given PRINCIPAL (too much power) or nothing.

| Gap | Why it matters | Pri |
|---|---|---|
| No ACCOUNTANT role (fees only, no marks) | Least privilege; a cashier must not change marks | P1 |
| No RECEPTIONIST/FRONT_OFFICE role (enquiries, visitors, admissions) | Same | P2 |
| Fee collection counter: search student → see dues → take cash/cheque/UPI → print receipt | Daily core workflow; impossible today (section 3) | P1 |
| Day book / cash register, closing balance per collector, bank deposit | Cash handling and audit | P1 |
| Cheque bounce, refund and receipt cancellation with a reason | Real-world corrections; today the payment total cannot be reduced | P1 |
| Admission enquiry → registration → test/interview → admission → fee → roll number | Start of every student's life in the system | P2 |
| Bulk actions: assign fees to a whole class, promote a whole class, import teachers | Today promotions and fee assignment are one student at a time | P1 |
| Student ID cards, documents (birth certificate, Aadhaar copy, photos) | Needs file storage | P2 |
| Search across students by name, admission number, phone or parent name | No search endpoint exists | P1 |

### 2.4 Teacher

| Gap | Why it matters | Pri |
|---|---|---|
| No "my classes, my subjects, my timetable today" endpoint | First screen of a teacher app; today the UI must work it out from every class | P1 |
| Class teacher has no extra powers (approve leave, write remarks, see the whole class's marks) | Class teacher is a central role in Indian schools | P2 |
| Homework: no submissions, no attachments, no checking/grading | Homework is announce-only | P2 |
| No lesson plan or syllabus tracking (chapter covered on date) | Principals ask for it | P3 |
| No own leave balance (casual/medical/earned) or own payslip | Staff self-service | P3 |
| Attendance by period/subject is not possible (daily only) | Some senior classes need it | P3 |
| No remarks or co-scholastic grades (art, sport, conduct) for report cards | Needed for the CBSE report card | P1 |
| Can't message a parent directly (with a record kept) | Teacher–parent communication | P2 |

### 2.5 Student

| Gap | Why it matters | Pri |
|---|---|---|
| No single "my day" view (timetable, homework due, notices) | Main student screen | P2 |
| Homework submission and seeing feedback | See teacher | P2 |
| Downloadable report card, admit card, ID card | Documents | P2 |
| Study material / notes shared by the teacher | Common LMS request | P3 |
| Library: books issued, due dates | If the library module is used | P3 |

Students are minors, so keep their access narrow: no messaging other
students, and no personal data of other students.

### 2.6 Parent

| Gap | Why it matters | Pri |
|---|---|---|
| **Pay fees online** and download receipts | The feature parents use most | P1 |
| See fee schedule: what is due when, with late fee if missed | Section 3 | P1 |
| SMS/WhatsApp/push for absence, fee due, results, notices | Parents don't read school email | P1 |
| See their own leave requests and the decision | The list endpoint is staff-only today | P1 |
| One login for several children with a child switcher | Data supports it (parent_students); the UI needs a "my children" summary | P1 |
| Consent screen for DPDP (view, give, withdraw) | Law; the backend records consent but has no self-service | P1 |
| Update contact details (phone, address) with office approval | Common request | P2 |
| Transport: bus route, stop, pickup time, live location | If the transport module is used | P3 |
| PTM slot booking, feedback, complaints/grievance with a tracked status | Engagement | P3 |
| Hindi (and other languages) in the app and messages | Many Delhi parents prefer Hindi | P2 |

### 2.7 Platform admin (Vidhya's own team)

| Gap | Why it matters | Pri |
|---|---|---|
| No plans or module switches per school (what each school pays for) | Section 4 | P1 |
| No school suspension for non-payment, keeping data read-only | Commercial control | P2 |
| No usage metrics per school (active users, messages sent, storage) | Billing and support | P2 |
| No support "view as" with consent and audit | Support without asking for passwords | P3 |
| No per-school data export and deletion on contract end | DPDP and contracts | P2 |
| SMS/WhatsApp cost tracking per school | These messages cost money | P2 |

---

## 3. Fees and payments

### 3.1 What exists today

- `fee_items`: a name and **one amount** per school (optionally per academic
  year).
- `student_fees`: one item assigned to **one student**, with amount due,
  amount paid, status (DUE/PARTIAL/PAID/WAIVED) and a due date.
- `RecordPayment` adds to `amount_paid`. Nothing else is stored.

### 3.2 Problems with it (some of them are bugs)

1. **No payment records.** Each payment only increases a total, so there
   is no date, mode (cash/UPI/cheque), reference number, collector or
   receipt number. The school cannot answer "who collected ₹5,000 on 3 July?".
   For money this is a must-have, not a nice-to-have.
2. **Overpayment is accepted.** Paying ₹15,000 against ₹12,000 due is
   stored as paid ₹15,000, with no refund or advance handling.
3. **No reversal.** A bounced cheque or a mistake cannot be undone, because
   the amount paid can only go up.
4. **WAIVED cannot be reached.** Nothing in the code sets it, and there is
   no concession or waiver with a reason and an approver.
5. **No structure.** Fees can't vary by class, there are no instalments
   (monthly, quarterly and so on) and no late fees. Every fee must be
   assigned to every student by hand.
6. **No receipts and no online payment.**

I recommend fixing 1–3 before any school takes real money through the
system, even before the larger design below.

### 3.3 Your question: one rule file per school?

You suggested a separate file per school that the code reads to learn that
school's fee rules. The need is right: every school must be able to have its
own fee rules. I recommend **not** using code or config files in the
repository for this. Use **per-school fee settings stored in the database
as data**, edited from the admin screens, with versions per academic year.

| | A file per school in the code | Per-school settings in the database (recommended) |
|---|---|---|
| Who changes it | A developer; needs a code release | The school's accountant or principal, from the UI, with approval |
| Mistakes | Typos found in production | Checked by the app before saving (e.g. instalment amounts must add up) |
| History | Git only | Each academic year keeps its own version; old receipts still match old rules |
| Security | Every school's rules sit in one shared codebase | Covered by tenant isolation like all other school data |
| Scale | 100 schools = 100 files to maintain | Same code for all; schools differ only in their data |

Truly unusual rules ("girl child gets 10% off from the second daughter
on") are handled by **adding a new rule type to the engine once**.
After that, any school can switch it on and set its own numbers. No school
gets its own branch of code.

### 3.4 Proposed fee model

```
Fee head          what is charged        Tuition, Admission, Annual, Transport, Lab, Exam
Fee plan          a head for a group     Tuition for Class 6–8, 2026-27: ₹3,000 per month
Frequency         how it is billed       ONE_TIME | MONTHLY | BI_MONTHLY | QUARTERLY | HALF_YEARLY | ANNUAL | CUSTOM
Instalments       when each part is due  Q1 due 10 Apr, Q2 due 10 Jul, ... (generated from the frequency)
Applies to        who pays it            classes, new vs existing students, transport users, hostel, category
Concession rules  discounts              sibling %, staff ward, merit, RTE/EWS = 100%, one-off with approval
Late fee rule     after the due date     flat ₹/day, or ₹ once, or % ; grace days; maximum cap
Demand / invoice  what a student owes    one line per student per instalment, created from the above
Payment           money received         amount, date, mode, reference, collector, receipt no., status
Allocation        what a payment paid    one payment can settle several invoice lines (oldest first)
Receipt           proof for the parent   school-specific number series and PDF layout
Refund / reversal undo with a reason     cheque bounce, excess paid, withdrawal; needs approval
```

**The per-school "fee policy"** is the settings object that answers your
question. One row per school per academic year, edited in the UI:

```json
{
  "academicYear": "2026-27",
  "defaultFrequency": "QUARTERLY",
  "dueDay": 10,
  "allowedFrequencies": ["MONTHLY", "QUARTERLY", "ANNUAL"],
  "parentMayChooseFrequency": true,
  "annualPaymentDiscountPercent": 5,
  "lateFee": { "type": "PER_DAY", "amount": 10, "graceDays": 5, "maxAmount": 500 },
  "concessions": [
    { "type": "SIBLING", "percent": 10, "appliesTo": ["TUITION"], "from": "SECOND_CHILD" },
    { "type": "STAFF_WARD", "percent": 50, "appliesTo": ["TUITION"] },
    { "type": "RTE", "percent": 100, "appliesTo": ["*"] }
  ],
  "paymentModes": ["CASH", "UPI", "CARD", "CHEQUE", "NETBANKING", "DD"],
  "onlinePayments": { "enabled": true, "passGatewayChargesToParent": false },
  "partialPaymentAllowed": true,
  "receiptPrefix": "DPS/26-27/",
  "rounding": "NEAREST_RUPEE",
  "approvals": { "concessionAbovePercent": 25, "refund": "PRINCIPAL" }
}
```

How this answers "monthly, annually, quarterly differs by school": School A
sets `defaultFrequency: MONTHLY`, and School B sets `QUARTERLY` with a 5%
discount for paying the year in advance. A third school allows parents to
choose. The code is the same for all three. Each school's policy creates
different instalments and due dates.

### 3.5 Online payments

- **Gateway:** Razorpay, PayU or Cashfree are typical in India. Each school
  should receive money into **its own bank account**, through the
  gateway's sub-merchant or route feature. Vidhya should never hold school
  money; holding other people's money can bring payment-aggregator rules
  into play.
- **Flow:** the parent selects dues, the server creates a gateway order for
  the exact amount, and the parent pays (UPI, card or net banking). The
  gateway then sends a signed webhook. The server verifies the signature
  and amount, records the payment, issues the receipt and notifies the
  parent.
- **Never trust the browser's "success" message.** Only the verified
  webhook, or a server-side status check, marks a fee as paid.
- **Reconcile every night** against the gateway's settlement report.
  Missed webhooks and duplicate payments are then found and fixed.
- Secrets per school (gateway keys) go in a secret manager, never in the
  database in plain text and never in logs.

### 3.6 Reports the accounts office needs

Daily collection (by mode and collector), day book, outstanding by
class/student, defaulters with ageing (30/60/90 days), concessions given,
late fees collected, refunds, head-wise income, and gateway reconciliation.
All reports are exportable to Excel.

### 3.7 Compliance to check with a CA or lawyer before launch

- **Delhi fee regulation.** Private unaided schools in Delhi are regulated
  by the Directorate of Education on fees. This includes disclosing the
  fee structure and limits on increases during the year. The system should
  lock a published fee structure for the year and keep its history. Please
  confirm the exact current rules with the DoE or a lawyer.
- **RTE (EWS/DG seats).** These students must not be charged tuition. Use a
  100% concession category that cannot be overridden by mistake.
- **Receipts.** Some heads may need tax treatment (e.g. transport run by
  a third party). The receipt format and GST applicability are a CA
  question.
- **Records.** Fee records are financial records. Their retention period is
  longer than for other data and should be reflected in the retention
  policy.

---

## 4. School privileges, facilities and settings

### 4.1 Modules per school (feature switches)

Each school (or plan) switches modules on or off. A switched-off module's
routes answer 403 for that school, and the UI hides it.

| Module | Status today |
|---|---|
| Core: students, staff, classes, attendance, exams, calendar, notices | Exists |
| Fees (basic) | Exists, needs section 3 |
| Online payments | Missing |
| Admissions and enquiries | Missing |
| Transport (routes, stops, vehicles, drivers, students per stop, GPS) | Missing |
| Library (catalogue, issue/return, fines) | Missing |
| Hostel (rooms, allocation, mess fees) | Missing |
| HR and payroll (staff leave balance, salary, PF/ESI, payslips) | Missing |
| Inventory and assets (lab equipment, furniture, uniforms/books store) | Missing |
| Visitor and gate management (visitor log, student pickup authorisation) | Missing |
| Health and infirmary (allergies, medical visits) | Missing; sensitive data |
| LMS (study material, online tests) | Missing |
| Communication (SMS/WhatsApp/push, in-app inbox, templates) | Email only |

### 4.2 Roles and permissions

The five fixed roles should become **roles made of permissions**, and each
school can adjust them.

- Built-in roles: ADMIN (platform), TRUSTEE, PRINCIPAL, VICE_PRINCIPAL,
  ACCOUNTANT, RECEPTIONIST, TEACHER (+ class teacher and head of
  department as assignments, not roles), LIBRARIAN, TRANSPORT_MANAGER,
  STUDENT, PARENT.
- Permissions are fine-grained, such as `fees.collect`, `fees.refund`,
  `marks.enter`, `marks.publish` and `students.edit`. A school may add a
  permission to a role or create a custom role. A custom role can never be
  given platform-level powers.
- This needs care: today's frozen role table (`expectedRBAC`) and tests stay
  as the baseline, and permission checks are added alongside them.
- One person can hold two roles (a teacher who is also a parent at the same
  school).

### 4.3 School settings (one screen per school)

Logo, address, affiliation number (CBSE etc.), board, working days, period
timings, attendance rules (minimum %, late after X minutes), grading scheme,
report card template, receipt template and numbering, fee policy (section 3),
message templates and languages, holidays, the academic-year roll-over, and
which roles must use 2FA (the platform minimum still applies).

---

## 5. Monitoring

Two different kinds are needed.

### 5.1 School monitoring: is the school running well? (for the principal and trustee)

Dashboards and alerts, sent in-app and by message:

- **Attendance:** classes with no attendance marked by 10:00, students
  absent 3+ days in a row, students below 75% (exam eligibility), staff
  absent today.
- **Academics:** marks not entered by the deadline, results not published,
  syllabus behind plan.
- **Fees:** today's collection, defaulters, cheques due to clear, failed
  online payments.
- **Communication:** messages that failed to deliver to a parent.
- **Safety:** student not picked up, visitor still on campus after hours
  (when those modules exist).
- **Unusual access:** marks changed after publishing, many records
  exported, sign-ins at odd hours. The audit log already records these;
  nothing reads it yet.

### 5.2 Platform monitoring: is Vidhya working? (for your team)

What exists: structured logs with request IDs, a `/metrics` endpoint with
in-process counters, a health check, and the audit log.

What is missing:

| Item | Pri |
|---|---|
| Central logs and metrics (e.g. CloudWatch, which AWS already gives you) with alerts on error rate, latency, 5xx, sign-in failures | P1 |
| Uptime check from outside, with SMS/phone alert to whoever is on call | P1 |
| Email/SMS delivery monitoring (outbox rows stuck PENDING or FAILED) | P1 |
| Database backups tested by an actual restore, every month | P1 |
| Payment webhook failures and reconciliation differences | P1 (with payments) |
| Per-school usage and error rates | P2 |
| Security alerts: account lockouts, 2FA resets, admin actions, mass exports | P2 |
| Tracing across requests (OpenTelemetry) | P3 |
| Status page for schools | P3 |

---

## 6. The UI perspective

### 6.1 Screens each role needs first

- **Parent app (mobile first, Hindi and English):** child switcher, today
  (attendance, homework, notices), fees (dues, pay, receipts), results and
  report card, leave request, messages, profile and consent.
- **Teacher app (mobile):** my day (timetable), take attendance in under a
  minute for a class of 40, homework, marks entry grid, my leave, messages.
- **Office (desktop):** fee counter, student search, admissions, reports,
  bulk import/export, certificates.
- **Principal (desktop + mobile):** dashboard with alerts, approvals queue
  (leave, concessions, refunds, results publishing), staff attendance,
  reports.
- **Trustee:** read-only finance and academic dashboards across schools.
- **Student:** my day, homework, results, timetable.

### 6.2 Backend gaps the UI team will hit

| Gap | Pri |
|---|---|
| "Me" endpoints: my classes/timetable (teacher), my children summary (parent), my leave requests | P1 |
| Search (students, staff, parents) and consistent filtering/sorting on lists | P1 |
| File upload and download (signed URLs to object storage; virus scan; size/type limits) | P1 |
| Real report card PDF (template per school) and fee receipt PDF | P1 |
| Dashboard data endpoints per role (aggregates, not many small calls) | P1 |
| Push notification device registration, and an in-app notification inbox with read/unread | P2 |
| Bulk endpoints: class-wide fee assignment, class promotion, attendance correction | P1 |
| Hindi text in emails/messages; store each user's preferred language | P2 |
| Excel/CSV export for every list the office uses | P2 |
| Offline-tolerant attendance (teacher marks on a weak network; the server accepts it later, idempotently) | P2 |
| A versioning and deprecation policy that the mobile apps can rely on | P2 |

---

## 7. Suggested order of work

**Phase 2a: money and the first school (P1)**
1. Fee fixes: payment records with mode/date/collector/receipt number,
   no overpayment, reversal with a reason (section 3.2).
2. Fee structure: heads, plans by class, frequency and instalments,
   per-school fee policy, concessions, late fees, bulk demand generation.
3. Receipts (PDF) and the fee-collection screen APIs; accountant role.
4. Online payments through one gateway, with webhook and reconciliation.
5. Report card PDF, marks publishing, remarks and co-scholastic grades.
6. Parent and teacher "me" endpoints, search, file uploads.
7. SMS/WhatsApp through a provider (DLT templates registered as Indian
   rules require), parent leave view, consent self-service.
8. Platform monitoring basics: central logs, alerts, uptime, backup restore test.

**Phase 2b: running the school (P2)**
Permissions-based roles and school settings; admissions; certificates;
homework submissions; substitutions; exam date sheet; school alerts;
Hindi; trustee role and finance dashboards; module switches and plans.

**Phase 3: extra modules (P3)**
Transport with GPS, library, hostel, HR/payroll, inventory, visitor
management, LMS, PTM booking, grievance tracking.

---

## 8. Decisions needed from you

1. Which payment gateway, and will each school have its own account? (Recommended: yes.)
2. Do the first schools need monthly fees, quarterly fees, or both? Do parents choose?
3. Which concessions do the pilot schools actually use (sibling, staff ward, RTE, merit)?
4. SMS or WhatsApp first? Both need a provider and registered templates.
5. Which board's report card format comes first (CBSE?), and does each school want its own layout?
6. Which extra module, if any, is a pilot school asking for (transport is the most common)?
