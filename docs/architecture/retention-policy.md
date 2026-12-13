# Data Retention Policy

Per-school defaults (see `data_retention_policies` table):

| Data type | Default retention |
|-----------|-------------------|
| Attendance | 7 years |
| Exam results | 7 years |
| Audit logs | 3 years |

API: `GET/PUT /v1/schools/{school_id}/retention-policy`

Purge jobs are not automated in pilot; retention values inform future scheduled cleanup.
