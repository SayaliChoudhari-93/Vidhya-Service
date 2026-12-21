# Sensitive personal data: who may read what

Most of the data in Vidhya belongs to children. This page lists the
personal fields we hold (or may soon hold), how sensitive each is, and who
may **read** it. Writing is narrower still: only ADMIN and PRINCIPAL edit a
student's record.

Status: **date of birth is enforced** (December 2026). The rest of the
table is a **proposal for discussion** with the school; rows marked
*proposed* are not enforced yet.

## Levels

| Level | Meaning |
|---|---|
| **S3: restricted** | Identifies or could harm a child if leaked. ADMIN and PRINCIPAL only, plus the person themselves and their parent. |
| **S2: need to know** | Needed by the people who teach or look after the child, for the divisions they handle. |
| **S1: school internal** | Any staff of the school may read it. |

## Fields

| Field | Level | ADMIN / PRINCIPAL | TEACHER (own divisions) | ACCOUNTANT | STAFF (custom role) | STUDENT / PARENT (own) | Status |
|---|---|---|---|---|---|---|---|
| Date of birth | S3 | ✅ | ❌ | ❌ | ❌ (even with `students.profile`) | ✅ | **enforced** |
| Aadhaar / ID numbers (if ever added) | S3 | ✅ masked except last 4 | ❌ | ❌ | ❌ | ✅ masked | proposed |
| Health: blood group, allergies, medical conditions | S3 | ✅ | class teacher only (emergencies) | ❌ | `students.profile` only | ✅ | proposed (blood group today: teachers see it) |
| Home address | S3 | ✅ | ❌ | ❌ | `students.profile` only | ✅ | proposed (teachers see it today) |
| Category / RTE / EWS status, fee concessions | S3 | ✅ | ❌ | ✅ (needed for billing) | `fees.read` only | ✅ | proposed (concessions already ADMIN/PRINCIPAL/ACCOUNTANT) |
| Gender | S2 | ✅ | ✅ | ❌ | `students.profile` only | ✅ | proposed |
| Student and parent email / phone | S2 | ✅ | ✅ (to reach the family) | ✅ (fee reminders) | `students.profile` only | ✅ | **enforced** for STAFF; teachers keep them |
| Parent link (who the parent is) | S2 | ✅ | ✅ | ✅ | `students.profile` only | ✅ | enforced for STAFF |
| Attendance, marks, remarks | S2 | ✅ | ✅ | ❌ | per permission | ✅ (marks after publish) | enforced |
| Leave reasons (may contain health details) | S2 | ✅ | class teacher | ❌ | ❌ | ✅ | proposed |
| Fee dues and payments | S2 | ✅ | ❌ | ✅ | `fees.read` | ✅ | enforced |
| Name, admission number, roll number, division | S1 | ✅ | ✅ | ✅ | `students.directory` | ✅ | enforced |
| Audit log | S3 | ✅ | ❌ | ❌ | ❌ | ❌ | enforced |

## Questions for the school

1. Should teachers keep seeing **home address** and **blood group**, or only
   the class teacher (for emergencies)?
2. Should the **accountant** see phone and email (for fee reminders), or
   should reminders go only through the system's email?
3. Should every **read** of an S3 field be audited too (today only writes
   are), so the school can see who looked at a child's date of birth or
   address?
4. Do we plan to store **Aadhaar**, caste category or medical records? If
   so, they need encryption at rest and masking in responses.
5. How long do we keep the data of a student who has left (retention)?

## How it is enforced

`src/web/sensitive.go` (`limitStudentFields`) clears the fields a caller may
not read, on every response that returns a student record (student get and
list, a parent's children). Tested by `sensitive_test.go`.
