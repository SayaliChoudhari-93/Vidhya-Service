# Divisions: impact, access by role, and risks

December 2026, branch `claude/high-fixes-and-divisions`.

## 1. How divisions are modelled

A **class row is one division**: standard `name` + `section` + `academic_year`
(2-A, 2-B and 2-C are three rows; class 6 with ten divisions is ten rows).
Students, the class teacher, subjects and their teachers, the timetable,
attendance, exams, marks, homework and class announcements all belong to one
division. A standard is the set of rows with the same name and year;
`grade_level` orders standards (Nursery, LKG, UKG, 1 … 12).

A teacher is **allocated** to a division in exactly two ways:

- as its **class teacher** (`classes.class_teacher_id`), or
- as the **teacher of a subject** there (`class_subjects.teacher_id`).

Allocation is read live from the database on every request, so a change by
the principal takes effect at once, in both directions. Every allocation
change is audited.

## 2. Access by role

| Role | Divisions visible | What they can do there | Enforced by |
|------|-------------------|------------------------|-------------|
| ADMIN (platform) | All, every school | Everything | role lists |
| PRINCIPAL | All of their school | Everything in the school | `resolveSchoolID`, `own` |
| TEACHER, e.g. class teacher of 2-B, Maths in 4-C | 2-B and 4-C only | Students, attendance, exams, marks, homework, timetable, announcements of those two. Class 9 and every other division: 403, and filtered out of every list | `visibleDivisions`, `requireTeachesClass/Exam`, `CanAccessStudent`; 35 routes in `TestTeacherSeesOnlyAllocatedDivisions` |
| STUDENT | Their own division | Own records; school-wide and own-division announcements | `CanAccessStudent`, `visibleDivisions` |
| PARENT | Divisions of their linked children (siblings in 2-B and 6-F: both) | Children's records | parent links |
| ACCOUNTANT | All (fees are school-wide) | Fees, payments, receipts, defaulters; no attendance, marks or remarks | role lists |
| TRUSTEE (future) | See §5 | | |
| LIBRARIAN (future) | See §5 | | |

## 3. What breaks, or could break, when divisions are introduced

| # | Problem | Severity | Status |
|---|---------|----------|--------|
| 1 | Teachers could read every student of the school (any division, any standard) | Critical | **Fixed**: division isolation on every route and list |
| 2 | Attendance or marks could be recorded for a student under another division | High | **Fixed**: 400 unless the student is in that division now (single and bulk) |
| 3 | Deleting a division cascaded away its attendance, exams and marks: one mis-click by the principal erased a year of records | Critical | **Fixed**: delete refused (409) while the division has students or history |
| 4 | Standards sorted as text ("10" before "2") | Low | **Fixed**: `grade_level` |
| 5 | Creating ten divisions took ten calls and could stop half-way | Medium | **Fixed**: `POST /classes/divisions`, all or nothing |
| 6 | No way to see standards with their divisions, per role | Medium | **Fixed**: `GET /grades`, scoped per role |
| 7 | A row of one school could point at another school's class, student or teacher | High | **Fixed**: composite foreign keys (changelog 021) |
| 8 | Allocation changes were not audited | Medium | **Fixed**: CREATE_DIVISION, ASSIGN_CLASS_TEACHER, ALLOCATE/REMOVE_SUBJECT_TEACHER, DELETE_CLASS |
| 9 | **Fee plans name divisions, not standards.** A division added mid-year (6-K) is not in "Class 6 tuition", so its students are never billed | High (revenue) | **Fixed**: a plan can name standards (`gradeLevels`); `GET /fees/unbilled-divisions` lists divisions with students that no plan bills, with the plans of the same standard; `POST /fee-plans/{id}/classes` adds them |
| 10 | **One exam per division.** "Class 6 Maths unit test" means ten exams, and standard-wide results need ten lookups | Medium | **Fixed**: `POST /exams/standard` creates it in every division that teaches the subject, all or nothing. A standard-wide results report is still to do |
| 11 | **Announcements** go to the whole school or one division, not to "all of class 6" | Low | **Fixed**: `gradeLevel` on an announcement (changelog 024); divisions opened later see it too |
| 12 | **Substitute teachers.** Timetable slots alone do not grant access, so a substitute cannot take attendance. The risk is that schools share the principal's login instead | High (security in practice) | **Fixed**: custom roles (changelog 023). ADMIN gives a STAFF user a role such as "Substitute teacher" for chosen divisions and dates; see RBAC-08 |
| 13 | **Moving a student between divisions** mid-year: access follows the student, so the old division's teachers lose access, and new marks for the old division's exams are refused. Existing marks can still be corrected | Medium | By design; document for schools. A "history" view for the previous class teacher can be added if needed |
| 14 | **Re-dividing at promotion** (6-A to 6-D shuffled into 7-A to 7-E) needs per-student moves; bulk promotion maps division to division | Medium | **Fixed**: `POST /students/moves`, up to 500 moves with new roll numbers, all or nothing |
| 15 | Roll numbers are unique per division, so moving a student can clash (409) | Low | Expected; the move asks for a new roll number |
| 16 | Every teacher request runs one extra query for the teacher's divisions | Low (performance) | Indexed (changelog 022); cache per request if load grows |

## 4. Severe failure scenarios to watch

1. **Wrong allocation is a data leak.** Making a teacher class teacher of
   the wrong division gives them that division's children's records at
   once. Mitigations: audited; the principal's division screen should show
   each teacher's allocations clearly. Consider a review report: "teachers
   with more than N divisions".
2. **Shared logins** (because of item 12) defeat every rule above and make
   the audit log useless. Substitution is the most important open item for
   security, not only convenience.
3. **Unbilled divisions** (item 9) are silent: no error, just missing fee
   records. Until it is fixed, check after creating any division that it is
   in the standard's fee plans.
4. **New routes without division checks.** Any new teacher-reachable
   endpoint must call the division helpers. RBAC-06 in `RULES.md` requires a
   case in `TestTeacherSeesOnlyAllocatedDivisions`; reviewers must insist.
5. **Historical integrity.** The database guarantees records stay inside
   their school, not inside the right division at the time (a student's
   division changes over time). That check is in the application (RBAC-07).
   A direct SQL fix that bypasses the app can still file attendance under
   the wrong division.

## 5. Future roles: how to add them safely

Add each as a **new role** with its own row in `visibleDivisions` and its own
route lists. Do not reuse TEACHER (it would see nothing) or PRINCIPAL (it
would see everything).

- **TRUSTEE**: read-only, school-wide **aggregates** (enrolment per
  standard and division, attendance percentages, fee collection, results
  summaries). No individual child's records, health data or contact details
  (DPDP Act data minimisation). A trust that runs several schools needs a
  user linked to several schools, which `resolveSchoolID` does not support
  today (one school per token). This is the main design work.
- **LIBRARIAN**: a student directory (name, admission number, division,
  photo) for every division, to issue books, and the library module's own
  data. No marks, attendance, fees, remarks or health fields. This needs
  field-level filtering on the student response, which does not exist yet.
- **Coordinator / section head** (e.g. primary 1–5): like a principal but
  limited to a range of standards. `visibleDivisions` can return the
  divisions whose `grade_level` is in the range, so every existing check
  applies unchanged.

## 6. Tests that guard this

- `division_isolation_http_test.go`: 35 teacher routes against another
  division; allocation grants and revokes access; access follows the
  student; announcements stay in their division.
- `divisions_http_test.go`: the 2-A/B/C, 4, 6 (ten divisions), 9 example;
  all-or-nothing creation with wrong role and other-school cases; delete
  guard; audit of allocation changes.
- `input_integrity_http_test.go`: attendance and marks only for students
  of that division.
- `TestDatabaseRefusesCrossSchoolLinks` (Postgres): cross-school rows
  refused by the database itself.
