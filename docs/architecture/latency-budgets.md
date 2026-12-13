# Latency Budgets (Pilot)

| Layer | Budget |
|-------|--------|
| ALB + TLS | 20ms |
| Auth middleware (JWT verify) | 5ms |
| Handler + service | 200ms |
| Postgres query (p95) | 150ms |
| **Total p95** | **< 500ms** |

Bulk endpoints (`attendance/bulk`, `students/bulk-import`, `exam results/bulk`) may use up to 2s with `Idempotency-Key` for safe retries.
