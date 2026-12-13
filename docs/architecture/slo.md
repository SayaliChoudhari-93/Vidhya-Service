# Service Level Objectives (Pilot)

| SLI | Target | Measurement |
|-----|--------|-------------|
| Availability | 99.5% monthly | ALB health check `/vidhyaservice/health` |
| Login success rate | > 99% | `loginTotal` vs `requestErrors` on login path |
| API latency p95 | < 500ms | `/metrics` `lastLoginLatencyMs` + APM (future) |
| Error rate | < 1% | `requestErrors / requestsTotal` from `/metrics` |
