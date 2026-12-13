# API Error Catalog

Stable error codes returned in `{ "error": { "code", "message" } }` responses.

| HTTP | Code | When |
|------|------|------|
| 400 | `BAD_REQUEST` | Request could not be understood |
| 400 | `INVALID_PAYLOAD` | Malformed JSON, validation failure, body too large |
| 401 | `UNAUTHORIZED` | Missing/invalid token or credentials |
| 401 | `TOKEN_EXPIRED` | Expired access or refresh token |
| 403 | `FORBIDDEN` | Authenticated but not permitted (RBAC or parent link) |
| 404 | `NOT_FOUND` | Resource does not exist or wrong school scope |
| 409 | `CONFLICT` | Duplicate email, admission number, idempotency conflict |
| 429 | `RATE_LIMITED` | Rate limit exceeded (reserved for future middleware) |
| 500 | `INTERNAL_ERROR` | Unexpected server error |

Parent RBAC: parents receive `403 FORBIDDEN` when accessing a student they are not linked to via `parent_students`.
