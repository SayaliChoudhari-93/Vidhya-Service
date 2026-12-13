## What & why

<!-- What does this change do, and why? Link the issue. -->

## Security & rules ([RULES.md](../docs/engineering/RULES.md))

- [ ] Routes use `route()`/`bulkRoute()` with the narrowest roles; `expectedRBAC` updated if roles changed
- [ ] `resolveSchoolID` + `own(...)` (or school-scoped service call) for every ID from path/body
- [ ] Student/parent/teacher row-level scoping considered
- [ ] No secrets / PII in code, tests or logs; responses use view structs
- [ ] Queries parameterised and filtered by `school_id`; schema change is a **new** changelog
- [ ] Sensitive actions audited; emails sent via the outbox

## Tests

- [ ] Happy path, wrong role and cross-school tests added
- [ ] `make check` passes locally

## API / docs

- [ ] `docs/api/openapi.yaml` and Postman collection updated (or N/A)
