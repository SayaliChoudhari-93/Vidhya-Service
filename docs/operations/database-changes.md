# Database changes: rollback and tenant keys

## Rolling back a release

Every changeset from `020` on carries a `--rollback` (rule DB-03), and CI
proves each one works: `scripts/test-postgres.sh` applies all changelogs,
rolls back every changeset from 020 on, and applies them again before the
tests run.

To undo the last *n* changesets on an environment:

```sh
cd sql
liquibase --changelog-file=dbchangelog.xml --url=<jdbc url> rollback-count --count=<n>
# or preview the SQL first
liquibase --changelog-file=dbchangelog.xml --url=<jdbc url> rollback-count-sql --count=<n>
```

Deploy the previous application version **before** rolling back a schema
change the new version depends on. A rollback that drops a column also drops
the data written to it since the release.

Changesets `001`–`019` were written before the rule. They cannot be edited
(DB-01), so they have no rollback; to undo them, restore the database to a
point in time before the release (RDS point-in-time recovery, see
`docs/architecture/dr-playbook.md`).

## Tenant composite keys (changelog 021)

Changelog 021 adds `UNIQUE (id, school_id)` on `classes`, `students`,
`subjects`, `users` and `fee_items`, and composite foreign keys
`(col, school_id)` from students, classes (class teacher), teachers,
attendance, exams, homework, announcements, timetable slots, student fees
and leave requests. The database then refuses any row that links two
schools, even from a buggy query or a manual fix.

The keys are added `NOT VALID` and validated in the last changeset. If that
validation fails, existing rows already link two schools. Find them before
re-running, for example:

```sql
-- students whose class belongs to another school
SELECT s.user_id, s.school_id, c.school_id AS class_school
FROM students s JOIN classes c ON c.id = s.class_id
WHERE c.school_id <> s.school_id;

-- attendance filed under a class or student of another school
SELECT a.id FROM attendance a
JOIN classes c ON c.id = a.class_id
JOIN students s ON s.user_id = a.student_id
WHERE c.school_id <> a.school_id OR s.school_id <> a.school_id;
```

Same pattern for the other keys: join the child to its parent on the single
id and compare `school_id`. Fix or remove each row (it is a data leak
between schools), then run `liquibase update` again.

The composite keys are `NO ACTION`; the original single-column keys keep
their `ON DELETE CASCADE` / `SET NULL`, so deleting a class still clears
`students.class_id`, and deleting a school still removes everything in it.
