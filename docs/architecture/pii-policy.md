# PII Policy (Pilot)

**Collected PII**: student/parent/teacher names, emails, phones, DOB, addresses, attendance, exam marks, fee records.

**Access controls**: JWT RBAC + `parent_students` link checks (`CanAccessStudent`).

**Export**: `GET .../students/{id}/export` and CSV exports for attendance/marks — staff or linked parent/student only.

**Logging**: Passwords and tokens are never logged; audit logs store entity IDs and JSON snapshots without password fields.
