# Sensitive personal data: who may read what, and for how long

Most of the data in Vidhya belongs to children. This page lists the
personal fields we hold, who may **read** each, which reads are audited,
how the most sensitive fields are protected at rest and when data is
erased. Writing is narrower still: only ADMIN and PRINCIPAL edit a
student's record (parents may also update medical details, see below).

"Teacher" always means a teacher **of that student**: the class teacher or
a subject teacher of the student's current division. Teachers never see
students of other divisions.

The rules follow the Digital Personal Data Protection Act 2023 and the
DPDP Rules 2025 (verifiable parental consent, data minimisation, erasure
once the purpose is served, logs kept at least a year), the RTE Act 2009
and the Delhi School Education Rules 1973 (the admission and withdrawal
register and Transfer Certificate details are kept long-term).

## Who reads what (all decided and enforced, December 2026)

| Field | ADMIN, PRINCIPAL | Class teacher | Subject teacher | ACCOUNTANT | STAFF (custom role) | Student, parent (own) | Read audited |
|---|---|---|---|---|---|---|---|
| Date of birth | ✅ | ✅ | ❌ | ❌ | ❌ (even with `students.profile`) | ✅ | ✅ |
| Home address | ✅ | ✅ one student at a time, not in lists | ✅ one student at a time, not in lists | ❌ | `students.profile` only | ✅ | ✅ |
| Blood group | ✅ | ✅ one student at a time, not in lists | ✅ one student at a time, not in lists | ❌ | `students.profile` only | ✅ | ✅ |
| Aadhaar | masked `XXXX-XXXX-1234`; full number only by **Reveal** with a reason | ❌ | ❌ | ❌ | ❌ | masked | ✅ (reveal logs the reason) |
| Category (GENERAL/SC/ST/OBC/EWS/DG), RTE quota | ✅ | ❌ | ❌ | ✅ (RTE fee rules) | ❌ | ✅ | ✅ |
| Allergies, emergency conditions | ✅ | ✅ | ✅ (trips, sports) | ❌ | ❌ | ✅ | ✅ |
| Other medical notes | ✅ | ✅ | ❌ | ❌ | ❌ | ✅ | ✅ |
| Student email, phone | ✅ | ✅ | ✅ | ✅ | `students.profile` only | ✅ | no |
| Parents' name, email, phone (`GET …/students/{id}/parents`) | ✅ | ✅ | ✅ (e.g. child unwell) | only for students with **fees due**, also in `GET …/fees/outstanding` | ❌ | — | no |
| Who is barred from the child (court order) | ✅ with reason and order | ✅ names only | ✅ names only | ❌ | ❌ | ❌ | write audited |
| Gender, parent link | ✅ | ✅ | ✅ | ✅ | `students.profile` only | ✅ | no |
| Name, admission and roll number, division | ✅ | ✅ | ✅ | ✅ | `students.directory` | ✅ | no |
| Audit log (`GET …/audit-logs`) | ✅ (admin also sees the principal's reads) | ❌ | ❌ | ❌ | ❌ | ❌ | — |

Notes:

- The student and their parent see the student's own data (DPDP right of
  access), including the date of birth and the masked Aadhaar.
- **Lists (Q).** A class list carrying home addresses is a download in all
  but name, so teachers get address and blood group only on a single
  student's record. The office gets them in lists; its full-record
  download (`…/students/{id}/export`) is logged as an export.
- **Accountants (S)** need contact details for fees, not where a child
  lives or their health.

## Aadhaar, category and medical details (G–J)

`GET/PUT …/students/{id}/sensitive-profile`, `POST …/students/{id}/aadhaar/reveal`.

- **Stored encrypted.** AES-256-GCM under `PII_ENCRYPTION_KEY` (separate
  from the JWT and MFA keys), each value bound to its student and field,
  so a database dump, a backup or a value copied to another row shows
  nothing. Only two derived values are in the clear: the last 4 Aadhaar
  digits (for the masked display) and a keyed hash (HMAC) used to refuse
  the same Aadhaar for two students of a school.
- **Aadhaar** is checked (12 digits, not starting 0/1, Verhoeff check
  digit) and shown as `XXXX-XXXX-1234`. The full number needs a separate
  **Reveal** by ADMIN or PRINCIPAL with a written reason (10–300
  characters), logged with who and why.
- **Category** is recorded by the office; `rteQuota` needs EWS or DG, and
  is refused in a school marked `minorityInstitution` (Art. 30).
  Teachers do not see it, so RTE students are not identifiable in class,
  and no feature may sort, filter or allot by it (rule DATA-10).
- **Accommodations** (RPwD Act: extra exam time, a scribe, seating) are
  recorded by the office or the parent, encrypted like the medical fields,
  and visible to every teacher of the child; not to the accountant.
- **Medical.** Parents update allergies, emergency conditions and notes
  **directly, without approval**; teachers see the change at once. Every
  change is in the write audit (values are never logged).
- Losing `PII_ENCRYPTION_KEY` makes these fields unreadable: it is a
  retained Secrets Manager secret; back it up.

## Read audit

Every response that carries a student's date of birth, address, blood
group, masked Aadhaar, category or medical details writes **one**
`SENSITIVE_READ` row per request: who read, their role, the route, which
fields, and every student whose values were returned (a class list of 40
is one row naming 40 students). A reveal is logged as field `aadhaarFull`
with its reason. Downloads of the full record count as reads. Phone and
email are not logged. ADMIN and PRINCIPAL filter the log by `action`,
`actorId`, `actorRole`, `studentId` and dates.

## Leaving and retention (K–N)

| # | Decision |
|---|---|
| K | **"Left"** is the date on the Transfer Certificate (or the day a student passed out or was withdrawn); for staff the last working day. The office records it (`POST …/students/{id}/exit`, `POST …/users/{id}/exit`); the login and any custom roles end that day. Re-admission before erasure is `DELETE …/exit`. `GET …/departures` lists leavers and their erasure date. |
| L | **One year after leaving**, a daily job erases personal data: contact details, address, blood group, Aadhaar, category, medical details, parent links, the login (password, two-factor, sessions), queued emails, leave-application text and activity-registration answers. It **keeps the academic record** the school must produce for verification, duplicate TCs and board queries for years: name, admission number, date of birth, gender, classes, attendance, marks, TC number, fees and consent records. |
| M | A **parent** is erased, name included, together with their last child in the school. A parent with another child still enrolled keeps the account. |
| N | **Teachers and staff** follow the same one-year rule; their name stays on the marks and attendance they recorded. **Audit logs** are kept for the school's `auditLogYears` (default 3, allowed 1–10; DPDP Rules require at least 1), longer than the data they describe; they hold ids, never values. |

Fee receipts keep the payer details printed on them: financial records
have their own legal retention.

## Court orders (O)

`POST …/students/{id}/parent-blocks` (ADMIN, PRINCIPAL, with a reason and
the order reference). From the parent's next request they cannot see the
child or any of the child's records, do not get the child's class notices
and are not offered to teachers as a contact. Teachers of the child see
**who** is barred (never the court details) so they never hand the child
over to that person. Lifting needs a reason; the history is kept for the
office.

## Photos (P)

Not stored today. When added: visible to the office, the student's
teachers and the student and parent; not shown in lists to anyone but the
office; used outside school records (notice boards, newsletter, website)
only with a granted `PHOTO` / `PUBLICITY` consent; erased with the rest of
the personal data a year after leaving.

## Consent (R)

The DPDP Act requires verifiable parental consent for a child's data, and
the DPDP Rules exempt schools for education and child safety. So the app
does **not** stop attendance, marks or fees for want of consent (that
would break the school's own legal duties). Instead:

- the office records consents (`DATA_PROCESSING` at admission, `PHOTO`,
  `PUBLICITY`, `THIRD_PARTY_SHARING`) with how the parent was verified,
  and parents give or withdraw them in the app against the newest
  privacy notice; every change is kept in the consent history;
- `GET …/consents/missing?consentType=` lists current students without a
  granted consent, so the office can follow up;
- optional purposes (photos, publicity, sharing outside the school) are
  used only with a granted consent.

## How it is enforced

| Where | What |
|---|---|
| `src/web/sensitive.go` | `limitStudentFields`/`limitStudentList` clear what a caller may not read (date of birth, list-only and accountant rules) and write the read audit; `handleStudentParents` |
| `src/web/handlers_sensitive.go`, `src/services/sensitive` | Aadhaar/category/medical sections per role, encryption, reveal |
| `src/services/retention`, `src/repository/retention_repository.go` | exits, the daily erasure job, audit-log trimming |
| `src/repository/parent_repository.go`, `src/web/handlers_parent_blocks.go` | court-order blocks on every parent path (access, children lists, contacts, class notices) |
| Tests | `sensitive_test.go`, `sensitive_profile_http_test.go`, `retention_http_test.go`, `parent_blocks_http_test.go`, `services/sensitive`, `services/retention` |
