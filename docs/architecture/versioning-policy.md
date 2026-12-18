# API Versioning Policy

- URL prefix: `/vidhyaservice/v1/...`
- Breaking changes require a new major path (`/v2`) or additive-only fields in JSON responses.
- Error `code` values in `docs/api/error-catalog.md` are stable within a major version.
- OpenAPI spec: `docs/api/openapi.yaml` documents every route and is generated from the code (`src/web/openapi_test.go`); extend additively during pilot.
