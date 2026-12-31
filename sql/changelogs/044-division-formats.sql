--liquibase formatted sql
-- Divisions in one format: the standard as Nursery, LKG, UKG or 1 to 12,
-- the division as capital letters, so lists read 4-A, 10-B (not
-- "4th standerd-A"). New records are checked by the service
-- (src/util/formats.go); this puts earlier records in the same form.
-- A division is renamed only when its grade level says which standard it
-- is and the new name clashes with no other division; anything else is
-- left for the school to correct. Nothing else about a division changes,
-- so its students, timetable and history stay with it.

--changeset vidhya:044a-division-standard-names
WITH t AS (
    SELECT id, school_id, academic_year,
           CASE grade_level WHEN -3 THEN 'Nursery' WHEN -2 THEN 'LKG' WHEN -1 THEN 'UKG'
                ELSE CAST(grade_level AS VARCHAR) END AS std,
           upper(trim(section)) AS sec
    FROM classes
    WHERE grade_level BETWEEN -3 AND 12 AND grade_level <> 0
), ok AS (
    SELECT t.* FROM t
    WHERE t.sec ~ '^[A-Z]{1,2}$'
      AND (SELECT count(*) FROM t u WHERE u.school_id = t.school_id AND u.academic_year = t.academic_year
             AND u.std = t.std AND u.sec = t.sec) = 1
)
UPDATE classes c SET name = ok.std, section = ok.sec, updated_at = NOW()
FROM ok
WHERE c.id = ok.id
  AND (c.name <> ok.std OR c.section <> ok.sec)
  AND NOT EXISTS (SELECT 1 FROM classes o WHERE o.school_id = c.school_id AND o.academic_year = c.academic_year
                    AND o.name = ok.std AND o.section = ok.sec AND o.id <> c.id);
--rollback SELECT 1;
