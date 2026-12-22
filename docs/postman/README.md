# Postman — Vidhya Service API

Import these files into Postman to test the API without writing curl commands.

## Files

| File | Purpose |
|------|---------|
| `vidhya-service-local.postman_environment.json` | Local variables (`baseUrl`, tokens, IDs) |
| `vidhya-service.postman_collection.json` | 68 requests in folders, with scripts that save tokens and IDs and tests that check the status |

For **every** endpoint (247 operations), import `docs/api/openapi.yaml`
instead: Postman → **Import** → select the file → it builds a collection
from the spec, which is generated from the code and always up to date.

**Two-factor sign-in:** ADMIN, PRINCIPAL and TEACHER must use 2FA by default,
so **Login (admin)** returns `mfaSetupRequired` and a token that only works
for `/v1/auth/*`. For local testing, run the service with
`APP_MFA_REQUIRED_ROLES=none` (local only), or enrol with
`/v1/auth/mfa/setup` and `/v1/auth/mfa/enable` first (see the main README, 3.2).

## Import steps

1. Start the service locally (`make local-up`, `make migrate`, `make run`).
2. Open Postman → **Import** → select both JSON files in this folder.
3. Top-right environment dropdown → choose **Vidhya Service - Local**.
4. Open collection **Vidhya Service API** → folder **00 - Setup** → run **Login (admin)**.
   - `accessToken` is saved automatically to the environment.
5. Run **Create school**, **Create class**, etc. — IDs (`school_id`, `class_id`, …) are saved from responses when possible.
6. Use other folders for attendance, exams, marksheet.
7. Folder **11 - Negative checks**: set `parentEmail` and `parentPassword` in
   the environment to a parent you created, then run **Login (parent)**
   (saves `parentToken`). Run the folder with the Postman runner. Every
   request there must be **refused** (401, 403 or 400), and its test fails
   if the API lets it through.
8. Folder **09 - Parent-teacher meetings**: schedule as the admin or
   principal (saves `meeting_id`), then answer as the parent. Folder
   **10 - Notifications** shows the parent's inbox (saves `notification_id`).

## Base URL

```
http://localhost:8080/vidhyaservice
```

## Default admin (seed user)

| Field | Value |
|-------|-------|
| Email | `admin@vidhya.local` |
| Password | `Vidhya@Local1` |

## Suggested test order

1. Login (admin)
2. Create school
3. Create teacher *(before assigning class teacher)*
4. Create class
5. Create subject
6. Assign subject to class
7. Create student
8. Mark attendance
9. Create exam → record results → marksheet

## All endpoints (quick reference)

### Public
| Method | Path |
|--------|------|
| GET | `/health` |
| GET | `/version` |
| POST | `/v1/auth/login` |

### Auth
| Method | Path | Roles |
|--------|------|-------|
| GET | `/v1/auth/me` | any |

### Schools `/v1/schools`
| Method | Path | Roles |
|--------|------|-------|
| POST | `/v1/schools` | ADMIN |
| GET | `/v1/schools` | ADMIN |
| GET | `/v1/schools/{school_id}` | any |
| PUT | `/v1/schools/{school_id}` | ADMIN, PRINCIPAL |
| DELETE | `/v1/schools/{school_id}` | ADMIN |

### Classes `/v1/schools/{school_id}/classes`
| Method | Path | Roles |
|--------|------|-------|
| POST | `/classes` | staff |
| GET | `/classes` | staff + teachers |
| GET | `/classes/{class_id}` | any |
| PUT | `/classes/{class_id}` | staff |
| DELETE | `/classes/{class_id}` | staff |

### Subjects `/v1/schools/{school_id}/subjects`
| Method | Path | Roles |
|--------|------|-------|
| POST | `/subjects` | staff |
| GET | `/subjects` | staff + teachers |
| PUT | `/subjects/{subject_id}` | staff |
| DELETE | `/subjects/{subject_id}` | staff |

### Class subjects `/v1/schools/{school_id}/classes/{class_id}/subjects`
| Method | Path | Roles |
|--------|------|-------|
| POST | `/` | staff |
| GET | `/` | staff + teachers |
| DELETE | `/{class_subject_id}` | staff |

### Teachers `/v1/schools/{school_id}/teachers`
| Method | Path | Roles |
|--------|------|-------|
| POST | `/` | staff |
| GET | `/` | staff |
| GET | `/{teacher_id}` | staff |
| DELETE | `/{teacher_id}` | staff |

### Students `/v1/schools/{school_id}/students`
| Method | Path | Roles |
|--------|------|-------|
| POST | `/` | staff |
| GET | `/` (`?classId=`) | staff + teachers |
| GET | `/{student_id}` | any |
| PUT | `/{student_id}` | staff |
| DELETE | `/{student_id}` | staff |

### Attendance
| Method | Path | Roles |
|--------|------|-------|
| POST | `/v1/schools/{school_id}/attendance` | staff + teachers |
| POST | `/v1/schools/{school_id}/attendance/bulk` | staff + teachers |
| DELETE | `/v1/schools/{school_id}/attendance/{attendance_id}` | staff + teachers |
| GET | `/v1/schools/{school_id}/classes/{class_id}/attendance?date=` | staff + teachers |
| GET | `/v1/schools/{school_id}/students/{student_id}/attendance` | any |
| GET | `/v1/schools/{school_id}/students/{student_id}/attendance/summary` | any |

### Exams
| Method | Path | Roles |
|--------|------|-------|
| POST | `/v1/schools/{school_id}/exams` | staff + teachers |
| GET | `/v1/schools/{school_id}/classes/{class_id}/exams` | any |
| GET | `/v1/schools/{school_id}/exams/{exam_id}` | staff + teachers |
| DELETE | `/v1/schools/{school_id}/exams/{exam_id}` | staff + teachers |
| POST | `/v1/schools/{school_id}/exams/{exam_id}/results` | staff + teachers |
| POST | `/v1/schools/{school_id}/exams/{exam_id}/results/bulk` | staff + teachers |
| GET | `/v1/schools/{school_id}/exams/{exam_id}/results` | staff + teachers |
| GET | `/v1/schools/{school_id}/students/{student_id}/marksheet` | any |

**Role groups:** `staff` = ADMIN, PRINCIPAL · `staff + teachers` = ADMIN, PRINCIPAL, TEACHER · `any` = all five roles (with row-level checks in handlers).
