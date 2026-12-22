# Vidhya Service — instructions for contributors and AI agents

Vidhya is a multi-school ERP (Go, gorilla/mux, GORM/Postgres, Liquibase).
One deployment serves many schools. Most of the data belongs to children.

## Read first

1. [`docs/engineering/RULES.md`](docs/engineering/RULES.md): non-negotiable rules for security, RBAC, tenancy and data. **Every change must comply.**
2. [`docs/engineering/CODE_REVIEW.md`](docs/engineering/CODE_REVIEW.md): the review checklist.
3. [`docs/architecture/security-review.md`](docs/architecture/security-review.md): the security model and scaling notes.
4. [`README.md`](README.md): running locally, endpoints and configuration.
5. [`docs/FEATURES.md`](docs/FEATURES.md): every feature built so far, and why. [`docs/architecture/role-review.md`](docs/architecture/role-review.md): what each role may and may not do. [`docs/engineering/TESTING.md`](docs/engineering/TESTING.md): what the tests prove and the checklist for a new feature.

## Where things are

| To find… | Go to |
|----------|-------|
| Routes and role lists | `src/web/router.go` (frozen policy: `expectedRBAC` in `src/web/router_security_test.go`) |
| Auth, CORS, rate limits, headers | `src/web/middleware*.go`, `src/web/ratelimit.go` |
| Tenant and row-level checks | `src/web/scope.go` (`resolveSchoolID`, `own`, `requireTeaches*`), `src/web/access.go` |
| Business logic | `src/services/<module>/` |
| SQL | `src/repository/`; schema in `sql/changelogs/` (append-only) |
| Email | `src/platform/notify/` (outbox, dispatcher, templates) |
| One-call onboarding | `src/services/onboarding/` |
| API spec | `docs/api/openapi.yaml`, Postman in `docs/postman/` |

## Must do on every change

- Register routes with `route()`/`bulkRoute()` and an explicit role list. Update `expectedRBAC` if roles change.
- In `/v1/schools/{school_id}` handlers, call `resolveSchoolID(r)` and prove that every ID belongs to the school (`own(...)`).
- Add tests for the happy path, the wrong role and access from another school. Never exclude a route from the sweeps (TEST-04).
- Run `make check` (gofmt, vet, `tools/rulecheck`, tests) before pushing. CI runs the same checks plus govulncheck, and the tests again on Postgres migrated by Liquibase (`make test-postgres`).
- New or changed route: add it to `apiDocs` in `src/web/openapi_test.go` and regenerate `docs/api/openapi.yaml`.
- Never commit secrets. Never log passwords, tokens or OTPs. Never edit an existing changelog.
