package web

// The OpenAPI spec (docs/api/openapi.yaml) is generated from the real
// router, the frozen role policy (expectedRBAC) and the Go request and
// response types, so it cannot drift from the code:
//
//   - TestOpenAPIDocumentsEveryRoute fails if a route has no entry in
//     apiDocs (or an entry has no route).
//   - TestOpenAPIFileIsUpToDate fails if the committed file differs from
//     what the code generates.
//
// After changing routes or request/response types, regenerate it with:
//
//	UPDATE_OPENAPI=1 go test ./src/web -run TestOpenAPIFileIsUpToDate

import (
	"fmt"
	"net/http"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"vidhya-service/src/model"
	"vidhya-service/src/platform/audit"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/academic"
	"vidhya-service/src/services/activity"
	"vidhya-service/src/services/analytics"
	"vidhya-service/src/services/attendance"
	"vidhya-service/src/services/auth"
	"vidhya-service/src/services/calendar"
	"vidhya-service/src/services/childprotection"
	"vidhya-service/src/services/complaint"
	"vidhya-service/src/services/compliance"
	"vidhya-service/src/services/department"
	"vidhya-service/src/services/emergency"
	"vidhya-service/src/services/exam"
	"vidhya-service/src/services/familyconcern"
	"vidhya-service/src/services/fees"
	"vidhya-service/src/services/grading"
	"vidhya-service/src/services/learning"
	"vidhya-service/src/services/me"
	"vidhya-service/src/services/meeting"
	"vidhya-service/src/services/monitoring"
	"vidhya-service/src/services/onboarding"
	"vidhya-service/src/services/operations"
	"vidhya-service/src/services/orgchart"
	"vidhya-service/src/services/parent"
	"vidhya-service/src/services/people"
	"vidhya-service/src/services/principal"
	"vidhya-service/src/services/privacy"
	"vidhya-service/src/services/records"
	"vidhya-service/src/services/retention"
	"vidhya-service/src/services/rolepolicy"
	"vidhya-service/src/services/school"
	"vidhya-service/src/services/schoolview"
	"vidhya-service/src/services/sensitive"
	"vidhya-service/src/services/settings"
	staffsvc "vidhya-service/src/services/staff"
	"vidhya-service/src/services/student"
	"vidhya-service/src/services/teacher"
)

const openAPIPath = "../../docs/api/openapi.yaml"

// apiOp documents one route. Req and Resp are zero values of the Go types
// the handler decodes and writes; their JSON schemas are derived by
// reflection. A slice Resp documents a JSON array.
type apiOp struct {
	Tag, Summary, Desc string
	Req                interface{}
	Resp               interface{}
	Status             int      // success status (default 200)
	Query              []string // query parameters: "name:description"
	Paged              bool     // supports ?limit=&offset=
	Content            string   // non-JSON success body, e.g. text/csv
	ReqContent         string   // non-JSON request body, e.g. text/csv
}

type msg struct {
	Message string `json:"message"`
}

type healthStatus struct {
	Status   string `json:"status"`
	Database string `json:"database"`
}

type versionInfo struct {
	Service string `json:"service"`
	Version string `json:"version"`
	Commit  string `json:"commit"`
}

type linkStatus struct {
	Status string `json:"status"`
}

var apiDocs = map[string]apiOp{
	// ------------------------------------------------------------ system
	"GET /health":  {Tag: "System", Summary: "Liveness and database check", Resp: healthStatus{}, Desc: "503 with status DOWN when the database is unreachable."},
	"GET /version": {Tag: "System", Summary: "Build version", Resp: versionInfo{}},
	"GET /livez":   {Tag: "System", Summary: "Liveness probe", Resp: healthStatus{}, Desc: "200 while the process serves HTTP. Does not check the database."},
	"GET /readyz":  {Tag: "System", Summary: "Readiness probe", Resp: healthStatus{}, Desc: "503 with status DOWN when the database does not answer within 2 seconds; the load balancer then stops sending traffic to this instance."},
	"GET /metrics": {Tag: "System", Summary: "Request, latency, database pool and email outbox metrics", Resp: map[string]interface{}{},
		Desc: "JSON counters by default. With `?format=prometheus` or `Accept: text/plain`, the Prometheus text format: request counts and latency histograms per route, in-flight requests, database pool use, email outbox backlog. Send `Authorization: Bearer <METRICS_TOKEN>` (scrapers) or an ADMIN access token."},

	"GET /v1/schools/{school_id}/students/{student_id}/parents": {Tag: "People", Summary: "How to reach a student's parents", Resp: []repository.ParentContact{},
		Desc: "ADMIN and PRINCIPAL for any student; a TEACHER for students of divisions they teach; an ACCOUNTANT only while the student has fees due (403 otherwise)."},
	"GET /v1/schools/{school_id}/students/{student_id}/sensitive-profile": {Tag: "People", Summary: "Aadhaar (masked), category and medical details", Resp: sensitiveProfileView{},
		Desc: "Encrypted at rest; each caller gets only their `sections`: ADMIN, PRINCIPAL, the student and their parent all four; ACCOUNTANT `category`; " +
			"the class teacher `healthAlerts` (allergies, emergency conditions) and `medicalNotes`; other teachers of the student `healthAlerts`. " +
			"Aadhaar is shown as XXXX-XXXX-1234. Every read of a recorded value is written to the audit log (SENSITIVE_READ)."},
	"PUT /v1/schools/{school_id}/students/{student_id}/sensitive-profile": {Tag: "People", Summary: "Record Aadhaar, category or medical details", Req: sensitive.Update{}, Resp: sensitiveProfileView{},
		Desc: "Omitted fields stay as they are; an empty string clears a field. ADMIN and PRINCIPAL may set everything; a PARENT of the student may set " +
			"`allergies`, `emergencyConditions` and `medicalNotes` directly (403 for Aadhaar or category). Aadhaar: 12 digits with a valid check digit, unique in the school (409). " +
			"`category`: GENERAL, SC, ST, OBC, EWS or DG; `rteQuota` true needs EWS or DG."},
	"POST /v1/schools/{school_id}/students/{student_id}/aadhaar/reveal": {Tag: "People", Summary: "Reveal the full Aadhaar number", Req: revealAadhaarRequest{}, Resp: map[string]string{},
		Desc: "ADMIN or PRINCIPAL, with a `reason` of 10 to 300 characters, recorded with the caller in the audit log. 404 when no number is recorded."},
	"POST /v1/schools/{school_id}/students/{student_id}/exit": {Tag: "People", Summary: "Record that a student left", Req: retention.ExitRequest{}, Resp: retention.Leaver{},
		Desc: "`reason`: TC_ISSUED (needs `tcNumber`), PASSED_OUT, WITHDRAWN or OTHER; `leftOn` the TC date (default today, never in the future). " +
			"The login is switched off at once. One year after `leftOn` (`eraseOn`) contact details, address, blood group, Aadhaar, category, medical details, " +
			"parent links and the login are erased; name, admission number, date of birth, classes, attendance, marks, TC number, fees and consents stay. " +
			"A parent with no other child in the school is erased with the child."},
	"DELETE /v1/schools/{school_id}/students/{student_id}/exit": {Tag: "People", Summary: "Re-admit a student who left", Status: 204,
		Desc: "Clears the leaving date and switches the login back on; 409 once the data has been erased."},
	"POST /v1/schools/{school_id}/users/{user_id}/exit": {Tag: "People", Summary: "Record that a teacher or staff member left", Req: retention.ExitRequest{}, Resp: retention.Leaver{},
		Desc: "TEACHER, ACCOUNTANT, STAFF or (platform admin only) PRINCIPAL. `reason`: RESIGNED, RETIRED, CONTRACT_ENDED, TERMINATED or OTHER. " +
			"The login and custom roles end at once; contact details and the login are erased one year later, the name stays on records they made."},
	"DELETE /v1/schools/{school_id}/users/{user_id}/exit": {Tag: "People", Summary: "Take back a staff exit", Status: 204},
	"GET /v1/schools/{school_id}/departures":              {Tag: "People", Summary: "Who left and when their personal data will be erased", Resp: []retention.Leaver{}},
	"GET /v1/schools/{school_id}/consents/missing": {Tag: "Data protection", Summary: "Current students without a granted consent", Resp: []repository.StudentWithoutConsent{},
		Desc: "ADMIN or PRINCIPAL. Schoolwork is never held back for want of consent (the DPDP Rules exempt schools for education and safety); this list lets the office follow up. " +
			"Optional purposes (PHOTO, PUBLICITY, THIRD_PARTY_SHARING) need a granted consent before the school uses the data for them.",
		Query: []string{"consentType:DATA_PROCESSING (default), PHOTO, PUBLICITY, THIRD_PARTY_SHARING or another type the school records"}},
	"POST /v1/schools/{school_id}/students/{student_id}/parent-blocks": {Tag: "People", Summary: "Bar a parent from a child (court order)", Req: parent.BlockRequest{}, Resp: model.ParentAccessBlock{}, Status: 201,
		Desc: "ADMIN or PRINCIPAL. From the parent's next request they cannot see the child or the child's records, do not get the child's class notices, " +
			"and are not offered to teachers as the child's contact. `reason` 10 to 500 characters; `orderReference` e.g. the court and case number. 409 if already blocked."},
	"GET /v1/schools/{school_id}/students/{student_id}/parent-blocks": {Tag: "People", Summary: "Who is barred from a child", Resp: []repository.ParentBlockRow{},
		Desc: "ADMIN and PRINCIPAL: every block, lifted ones included, with reason and order reference. Teachers of the student: only active blocks, " +
			"names only, so they never hand the child over to that person."},
	"POST /v1/schools/{school_id}/students/{student_id}/parent-blocks/{block_id}/lift": {Tag: "People", Summary: "Lift a block", Req: parent.LiftRequest{}, Status: 204,
		Desc: "ADMIN or PRINCIPAL, with a `reason` of 10 to 500 characters (order set aside or expired)."},

	// ------------------------------------------------ co-curricular activities
	"GET /v1/schools/{school_id}/activities/categories": {Tag: "Co-curricular activities", Summary: "Activity categories and result positions", Resp: map[string][]string{}},
	"POST /v1/schools/{school_id}/activities": {Tag: "Co-curricular activities", Summary: "Create an activity (draft)", Req: activity.ActivityRequest{}, Resp: activity.ActivityView{}, Status: 201,
		Desc: "ADMIN or PRINCIPAL. `audience` names standards (`gradeLevels`) and/or divisions (`classIds`); empty means the whole school. " +
			"Registration opens on `registrationOpens` (default today) and closes on `registrationCloses` (default the day before `startDate`). " +
			"`capacity` 0 means no limit. `registrationQuestion` is asked of every student who registers. `inCharges` are teachers, STAFF or the principal."},
	"GET /v1/schools/{school_id}/activities": {Tag: "Co-curricular activities", Summary: "Activities the caller may see", Resp: []activity.ActivityView{}, Paged: true,
		Desc:  "ADMIN and PRINCIPAL see everything, drafts included; in-charges also see their drafts; teachers, accountants and STAFF see every published, completed or cancelled activity; students and parents see those for their standard or division.",
		Query: []string{"status:DRAFT, PUBLISHED, COMPLETED, CANCELLED, or UPCOMING (published and not ended)", "category:One of the categories", "from:Held on or after (YYYY-MM-DD)", "to:Held on or before (YYYY-MM-DD)", "inCharge:true for only activities you are in charge of"}},
	"GET /v1/schools/{school_id}/activities/{activity_id}": {Tag: "Co-curricular activities", Summary: "One activity", Resp: activity.ActivityView{},
		Desc: "404 for an activity the caller may not see (a draft, or one for another standard)."},
	"PUT /v1/schools/{school_id}/activities/{activity_id}": {Tag: "Co-curricular activities", Summary: "Edit an activity", Req: activity.UpdateActivityRequest{}, Resp: activity.ActivityView{},
		Desc: "ADMIN, PRINCIPAL or an in-charge. Only ADMIN and PRINCIPAL change `audience` or `capacity`. Not after it is completed or cancelled."},
	"DELETE /v1/schools/{school_id}/activities/{activity_id}": {Tag: "Co-curricular activities", Summary: "Delete a draft", Status: 204, Desc: "Only drafts; cancel a published activity instead."},
	"PUT /v1/schools/{school_id}/activities/{activity_id}/in-charges": {Tag: "Co-curricular activities", Summary: "Put teachers or staff in charge", Req: activity.SetInChargesRequest{}, Resp: activity.ActivityView{},
		Desc: "Replaces the in-charges. Each must be an active TEACHER, STAFF or PRINCIPAL of the school. Audited."},
	"POST /v1/schools/{school_id}/activities/{activity_id}/publish": {Tag: "Co-curricular activities", Summary: "Publish (announce) an activity", Req: activity.PublishRequest{}, Resp: PublishActivityResult{},
		Desc: "Opens it for registration in its window. With `announce: true` also posts an announcement to its audience (and emails it with `notifyEmail`)."},
	"POST /v1/schools/{school_id}/activities/{activity_id}/cancel": {Tag: "Co-curricular activities", Summary: "Cancel an activity", Req: activity.CancelRequest{}, Resp: activity.ActivityView{}},
	"POST /v1/schools/{school_id}/activities/{activity_id}/complete": {Tag: "Co-curricular activities", Summary: "Complete an activity and publish its results", Resp: activity.ActivityView{},
		Desc: "ADMIN, PRINCIPAL or an in-charge, on or after the start date. Students and parents then see positions and awards."},
	"POST /v1/schools/{school_id}/activities/{activity_id}/registrations": {Tag: "Co-curricular activities", Summary: "Register a student", Req: activity.RegisterRequest{}, Resp: model.ActivityRegistration{}, Status: 201,
		Desc: "A student registers themselves (no `studentUserId` needed) and a parent their child, while registration is open and there is room. ADMIN, PRINCIPAL and in-charges may register any eligible student until the activity ends. 409 when full, closed or already registered; 403 when the activity is not for the student's standard or division."},
	"GET /v1/schools/{school_id}/activities/{activity_id}/registrations": {Tag: "Co-curricular activities", Summary: "Who registered", Resp: activity.RegistrationsView{},
		Desc:  "`total` and `byDivision` count everyone. `registrations` names everyone for ADMIN, PRINCIPAL and in-charges, the students of their own divisions for other teachers and STAFF, and nobody for accountants.",
		Query: []string{"withdrawn:true to include withdrawn registrations"}},
	"DELETE /v1/schools/{school_id}/activities/{activity_id}/registrations/{student_id}": {Tag: "Co-curricular activities", Summary: "Withdraw a registration", Status: 204,
		Desc: "Students and parents while registration is open; ADMIN, PRINCIPAL and in-charges until the activity completes."},
	"PUT /v1/schools/{school_id}/activities/{activity_id}/results": {Tag: "Co-curricular activities", Summary: "Record attendance and results", Req: activity.ResultsRequest{}, Resp: []model.ActivityRegistration{},
		Desc: "ADMIN, PRINCIPAL or an in-charge, from the start date. Positions: WINNER, FIRST_RUNNER_UP, SECOND_RUNNER_UP, SPECIAL_MENTION, PARTICIPATED. Every row is checked before any is saved."},
	"GET /v1/schools/{school_id}/activities/{activity_id}/results": {Tag: "Co-curricular activities", Summary: "Winners board", Resp: activity.ResultsBoard{},
		Desc: "Empty lists with `published: false` until the activity is completed, except for ADMIN, PRINCIPAL and in-charges."},
	"GET /v1/schools/{school_id}/me/activities": {Tag: "Co-curricular activities", Summary: "My activities (student or parent home-page banner)", Resp: []activity.StudentActivity{},
		Desc: "For the student (or each child): published activities for their standard or division that have not ended, with whether registration is open, places left and their registration; plus completed activities of the last 30 days they took part in, with results."},
	"GET /v1/schools/{school_id}/students/{student_id}/activities": {Tag: "Co-curricular activities", Summary: "A student's co-curricular record", Resp: []activity.StudentActivity{},
		Desc: "Every activity the student registered for, newest first, with published results."},

	// -------------------------------------------------------------- auth
	"POST /v1/auth/login": {Tag: "Auth", Summary: "Sign in with email and password", Req: auth.LoginRequest{}, Resp: auth.LoginResponse{},
		Desc: "If the user has two-factor sign-in, the response has `mfaRequired: true` and an `mfaToken` instead of an access token: " +
			"send it to `/v1/auth/mfa/verify`. If 2FA is mandatory for the role and not set up yet, `mfaSetupRequired: true` and the " +
			"access token works only for `/v1/auth/*` until enrolment. Strict rate limit; accounts lock after repeated failures."},
	"POST /v1/auth/mfa/verify": {Tag: "Auth", Summary: "Second step of sign-in", Req: auth.MFAVerifyRequest{}, Resp: auth.LoginResponse{},
		Desc: "Send `code` from the authenticator app **or** a one-time `recoveryCode`, not both. A code is accepted only once. " +
			"After a recovery code, `recoveryCodesRemaining` says how many are left."},
	"POST /v1/auth/refresh": {Tag: "Auth", Summary: "Exchange a refresh token for a new session", Req: auth.RefreshRequest{}, Resp: auth.LoginResponse{},
		Desc: "Refresh tokens are single use: the response carries a new one."},
	"POST /v1/auth/password-reset/request": {Tag: "Auth", Summary: "Email a password reset link", Req: auth.PasswordResetRequestRequest{}, Resp: msg{},
		Desc: "Always answers 200, whether or not the email exists."},
	"POST /v1/auth/password-reset/confirm": {Tag: "Auth", Summary: "Set a new password from a reset or invitation link", Req: auth.PasswordResetConfirmRequest{}, Resp: msg{}},
	"GET /v1/auth/me":                      {Tag: "Auth", Summary: "The signed-in user", Resp: auth.UserView{}},
	"POST /v1/auth/password/change":        {Tag: "Auth", Summary: "Change your password", Req: auth.ChangePasswordRequest{}, Status: 204, Desc: "Signs you out on every other device."},
	"POST /v1/auth/logout": {Tag: "Auth", Summary: "Sign out everywhere, or on this device only", Status: 204,
		Query: []string{"device:true to end only this device's session (the refresh token in the cookie or the body)"}},
	"GET /v1/auth/mfa/status": {Tag: "Two-factor sign-in", Summary: "Is 2FA on, required, and how many recovery codes are left", Resp: auth.MFAStatusResponse{}},
	"POST /v1/auth/mfa/setup": {Tag: "Two-factor sign-in", Summary: "Start enrolment: get a secret for the authenticator app", Resp: auth.MFASetupResponse{},
		Desc: "Show `provisioningUri` as a QR code. 2FA is not on until `/enable` succeeds."},
	"POST /v1/auth/mfa/enable": {Tag: "Two-factor sign-in", Summary: "Finish enrolment with a code from the app", Req: auth.MFACodeRequest{}, Resp: auth.LoginResponse{},
		Desc: "Returns a fresh full session and 10 `recoveryCodes`. **Show the recovery codes once and ask the user to store them**; " +
			"they are never shown again. All other sessions are signed out."},
	"POST /v1/auth/mfa/disable": {Tag: "Two-factor sign-in", Summary: "Turn 2FA off (password and current code)", Req: auth.MFADisableRequest{}, Status: 204,
		Desc: "403 for roles where 2FA is mandatory (ADMIN, PRINCIPAL, TEACHER by default)."},
	"POST /v1/auth/mfa/recovery-codes": {Tag: "Two-factor sign-in", Summary: "Replace your recovery codes", Req: auth.MFARecoveryCodesRequest{}, Resp: auth.MFARecoveryCodesResponse{},
		Desc: "Needs the password and a current authenticator code. Old codes stop working at once. Strict rate limit."},

	// --------------------------------------------------------- onboarding
	"POST /v1/onboarding/schools": {Tag: "Onboarding", Summary: "Onboard a whole school in one call", Req: onboarding.Request{}, Resp: onboarding.Result{}, Status: 201,
		Desc: "Creates the school, principal, academic year, subjects, teachers, classes and grading bands in one transaction, " +
			"and emails invitations (no passwords are accepted). Send an `Idempotency-Key` header so a retry does not create a second school."},

	// ------------------------------------------------------------ schools
	"POST /v1/schools":            {Tag: "Schools", Summary: "Create a school", Req: school.CreateRequest{}, Resp: model.School{}, Status: 201},
	"GET /v1/schools":             {Tag: "Schools", Summary: "List schools", Resp: []model.School{}, Paged: true},
	"GET /v1/schools/{school_id}": {Tag: "Schools", Summary: "Get a school", Resp: model.School{}},
	"PUT /v1/schools/{school_id}": {Tag: "Schools", Summary: "Update a school", Req: school.UpdateRequest{}, Resp: model.School{}},
	"DELETE /v1/schools/{school_id}": {Tag: "Schools", Summary: "Deactivate a school", Status: 204,
		Desc: "Soft delete: no data is removed. Every session of the school's users ends at once, and no one in the school can sign in until the school is reactivated."},
	"POST /v1/schools/{school_id}/activate": {Tag: "Schools", Summary: "Reactivate a deactivated school", Status: 204},
	"GET /v1/schools/{school_id}/users": {Tag: "Users", Summary: "List the school's accounts", Resp: []userAdminView{}, Paged: true,
		Query: []string{"role:Filter by role (ADMIN, PRINCIPAL, TEACHER, STUDENT, PARENT, ACCOUNTANT)"}},
	"POST /v1/schools/{school_id}/users/{user_id}/deactivate": {Tag: "Users", Summary: "Deactivate an account (signs it out everywhere)", Status: 204,
		Desc: "A principal cannot manage principal or admin accounts."},
	"POST /v1/schools/{school_id}/users/{user_id}/activate":  {Tag: "Users", Summary: "Reactivate an account", Status: 204},
	"POST /v1/schools/{school_id}/users/{user_id}/mfa/reset": {Tag: "Users", Summary: "Reset a user's 2FA (lost phone)", Status: 204, Desc: "Clears the secret and recovery codes and signs the user out everywhere."},
	"POST /v1/schools/{school_id}/users/{user_id}/unlock":    {Tag: "Users", Summary: "Clear a sign-in lockout", Status: 204},
	"POST /v1/schools/{school_id}/users/{user_id}/invite":    {Tag: "Users", Summary: "Resend the invitation email", Resp: msg{}},
	"GET /v1/schools/{school_id}/notifications": {Tag: "Users", Summary: "Emails queued or sent for the school", Resp: []notificationView{}, Paged: true,
		Query: []string{"status:Filter by status (PENDING, SENT, FAILED)"}},

	// ------------------------------------------------------------ people
	"POST /v1/schools/{school_id}/principals": {Tag: "People", Summary: "Create a principal (invited by email)", Req: principal.CreateRequest{}, Resp: model.User{}, Status: 201},
	"POST /v1/schools/{school_id}/accountants": {Tag: "People", Summary: "Create an accountant", Req: principal.CreateRequest{}, Resp: model.User{}, Status: 201,
		Desc: "An accountant collects fees and runs fee reports, and cannot see marks or attendance. Without a password the accountant is invited by email. Accountants always sign in with two-factor authentication."},
	"GET /v1/schools/{school_id}/custom-roles/permissions": {Tag: "Custom roles", Summary: "The permission catalogue", Resp: []model.PermissionInfo{},
		Desc: "The fixed list of permissions a custom role may hold, grouped by area, with what each includes and whether it is narrowed to the assignment's divisions (`DIVISION`) or covers the whole school (`SCHOOL`: teachers, staff, reports). " +
			"It is read-mostly by design: the only changes a custom role can make are marking attendance (students or teachers) and, for trustees, acting on complaints. Nothing creates, deletes, records marks, takes money, waives fees, changes settings or manages roles."},
	"POST /v1/schools/{school_id}/custom-roles": {Tag: "Custom roles", Summary: "Create a custom role", Req: staffsvc.RoleRequest{}, Resp: model.CustomRole{}, Status: 201,
		Desc: "A named set of permissions for a school's own needs, such as \"Substitute teacher\" or \"Temporary librarian\". Names are unique in the school and may not be a built-in role. Audited."},
	"GET /v1/schools/{school_id}/custom-roles":           {Tag: "Custom roles", Summary: "List custom roles", Resp: []model.CustomRole{}},
	"GET /v1/schools/{school_id}/custom-roles/{role_id}": {Tag: "Custom roles", Summary: "Get a custom role", Resp: model.CustomRole{}},
	"PUT /v1/schools/{school_id}/custom-roles/{role_id}": {Tag: "Custom roles", Summary: "Update or switch off a custom role", Req: staffsvc.UpdateRoleRequest{}, Resp: model.CustomRole{},
		Desc: "Changes apply to every holder on their next request. `isActive: false` suspends every assignment of the role at once. Audited."},
	"POST /v1/schools/{school_id}/staff": {Tag: "Custom roles", Summary: "Create a STAFF user", Req: staffsvc.CreateStaffRequest{}, Resp: model.User{}, Status: 201,
		Desc: "A STAFF user is invited by email, always signs in with two-factor authentication, and reaches nothing until a custom role is assigned. Audited."},
	"GET /v1/schools/{school_id}/staff": {Tag: "Custom roles", Summary: "List STAFF users", Resp: []model.User{}, Paged: true,
		Desc: "STAFF holding `staff.directory` see names only; phone and email need `staff.contact`."},
	"POST /v1/schools/{school_id}/staff/{user_id}/assignments": {Tag: "Custom roles", Summary: "Assign a custom role", Req: staffsvc.AssignRequest{}, Resp: model.StaffAssignment{}, Status: 201,
		Desc: "Gives a STAFF user a custom role for the listed divisions (or all), from validFrom (default today, never in the past) to validUntil (required, at most 366 days). A role holding only school-wide permissions (teachers, staff, reports) needs no divisions. ADMIN and PRINCIPAL only; only STAFF users can take a custom role. Audited."},
	"GET /v1/schools/{school_id}/staff/{user_id}/assignments": {Tag: "Custom roles", Summary: "A STAFF user's assignments", Resp: []model.StaffAssignment{},
		Desc: "Includes ended and revoked assignments, for review."},
	"DELETE /v1/schools/{school_id}/staff/{user_id}/assignments/{assignment_id}": {Tag: "Custom roles", Summary: "Revoke an assignment", Status: 204,
		Desc: "Access ends on the user's next request. Audited."},
	"GET /v1/schools/{school_id}/me/permissions": {Tag: "Me", Summary: "My custom-role permissions", Resp: []myPermission{},
		Desc: "For a STAFF user, each permission they hold today and the divisions it covers. Empty for other roles."},
	"GET /v1/schools/{school_id}/me/role-permissions": {Tag: "Me", Summary: "What my role may not do here", Resp: rolepolicy.Mine{},
		Desc: "The permissions the caller's school switched off for the caller's role, and the routes they gate (the app hides those). Empty for the platform admin and STAFF."},
	"GET /v1/schools/{school_id}/role-permissions": {Tag: "Role permissions", Summary: "Role permissions", Resp: []rolepolicy.RoleView{},
		Desc: "Each fixed role's permissions at the school: teachers, accountants, parents, students and the principal, each on or off, with its default. `configurable` says whether the caller may change that role (the principal: not their own)."},
	"PUT /v1/schools/{school_id}/role-permissions/{role}": {Tag: "Role permissions", Summary: "Switch a role's permissions", Req: rolepolicy.SetRequest{}, Resp: rolepolicy.RoleView{},
		Desc: "Switches permissions of one role on or off for the school. The principal sets TEACHER, ACCOUNTANT, PARENT and STUDENT; the platform admin also PRINCIPAL. A permission only ever narrows what the role's routes allow, never widens it. Unknown keys, or another role's, are refused and nothing changes. Audited."},
	"POST /v1/schools/{school_id}/role-permissions/{role}/reset": {Tag: "Role permissions", Summary: "Reset a role to its defaults", Resp: rolepolicy.RoleView{},
		Desc: "Puts every permission of the role back to its default. Audited when something changed."},
	"POST /v1/schools/{school_id}/parents": {Tag: "People", Summary: "Create a parent", Req: parent.CreateRequest{}, Resp: model.User{}, Status: 201},
	"GET /v1/schools/{school_id}/parents/{parent_id}/children": {Tag: "People", Summary: "A parent's linked children", Resp: []model.StudentWithUser{},
		Desc: "A parent may list only their own children."},
	"POST /v1/schools/{school_id}/parents/{parent_id}/children/{student_id}":   {Tag: "People", Summary: "Link a parent to a student", Resp: linkStatus{}, Status: 201},
	"DELETE /v1/schools/{school_id}/parents/{parent_id}/children/{student_id}": {Tag: "People", Summary: "Unlink a parent from a student", Status: 204, Desc: "The parent loses access to the child's records at once."},
	"POST /v1/schools/{school_id}/teachers":                                    {Tag: "People", Summary: "Create a teacher", Req: teacher.CreateRequest{}, Resp: teacher.TeacherView{}, Status: 201, Desc: "Without a password, the teacher is invited by email."},
	"GET /v1/schools/{school_id}/teachers": {Tag: "People", Summary: "List teachers", Resp: []teacher.TeacherView{}, Paged: true,
		Query: []string{"subjectId:Only the experts in this subject (what the timetable and subject allocation offer)"},
		Desc:  "With each teacher's expertise (subjects) and the departments they head."},
	"GET /v1/schools/{school_id}/teachers/{teacher_id}":    {Tag: "People", Summary: "Get a teacher", Resp: teacher.TeacherView{}},
	"PUT /v1/schools/{school_id}/teachers/{teacher_id}":    {Tag: "People", Summary: "Update a teacher", Req: teacher.UpdateRequest{}, Resp: teacher.TeacherView{}, Desc: "Omitted fields keep their value. Email cannot be changed."},
	"DELETE /v1/schools/{school_id}/teachers/{teacher_id}": {Tag: "People", Summary: "Deactivate a teacher", Status: 204},
	"POST /v1/schools/{school_id}/students": {Tag: "People", Summary: "Create a student", Req: student.CreateRequest{}, Resp: model.StudentWithUser{}, Status: 201,
		Desc: "Formats: admissionNumber is letters, digits, / and - (up to 30, stored in capitals, unique in the school in any case); rollNumber is 1 to 999, unique in the division; gender MALE, FEMALE or OTHER; bloodGroup A+ to O-; names hold letters, spaces, . ' and - only."},
	"POST /v1/schools/{school_id}/students/bulk-import": {Tag: "People", Summary: "Import students from CSV", ReqContent: "text/csv", Resp: operations.BulkImportResult{}, Status: 201,
		Desc: "CSV header: `firstName,lastName,email,phone,password,admissionNumber,rollNumber,classId`. Send an `Idempotency-Key` header."},
	"POST /v1/schools/{school_id}/students/moves": {Tag: "People", Summary: "Move students between divisions", Req: operations.BulkMoveRequest{}, Resp: operations.BulkMoveResult{},
		Desc: "Up to 500 moves, all or nothing, each with an optional new roll number. 409 if a roll number is taken in the target division by a student who stays, or given twice. Each move is between divisions of the same standard and academic year (5-A to 5-B); a move to another standard is refused with 400 (use promotion). Each move is kept in the promotion history and audited. Send an `Idempotency-Key` header."},
	"GET /v1/schools/{school_id}/students": {Tag: "People", Summary: "List students", Resp: []model.StudentWithUser{}, Paged: true,
		Query: []string{"classId:Only students of this class"}},
	"GET /v1/schools/{school_id}/students/{student_id}": {Tag: "People", Summary: "Get a student", Resp: model.StudentWithUser{},
		Desc: "Students see only themselves, parents only their children."},
	"PUT /v1/schools/{school_id}/students/{student_id}": {Tag: "People", Summary: "Update a student", Req: student.UpdateRequest{}, Resp: model.StudentWithUser{},
		Desc: "Partial update. classId may change only to another division of the same standard and year (400 otherwise; use promotion). Formats: admissionNumber is letters, digits, / and - (up to 30, stored in capitals, unique in the school in any case); rollNumber is 1 to 999, unique in the division; gender MALE, FEMALE or OTHER; bloodGroup A+ to O-; names hold letters, spaces, . ' and - only."},
	"DELETE /v1/schools/{school_id}/students/{student_id}": {Tag: "People", Summary: "Deactivate a student", Status: 204},

	// ----------------------------------------------------------- academic
	"POST /v1/schools/{school_id}/classes": {Tag: "Classes and subjects", Summary: "Create a class", Req: academic.CreateClassRequest{}, Resp: model.Class{}, Status: 201,
		Desc: "name is the standard: Nursery, LKG, UKG or 1 to 12 (\"4th standard\", \"Class IV\" are stored as 4); section is one or two letters, stored in capitals, so the division reads 4-A; academicYear is like 2026-27. gradeLevel follows the standard (400 if it differs). 409 if that division already exists, however it is written."},
	"POST /v1/schools/{school_id}/classes/divisions": {Tag: "Classes and subjects", Summary: "Create several divisions of one standard",
		Desc: "Creates every listed division (e.g. 6-A to 6-J) in one transaction: if any section is duplicated or already exists, none is created. At most 30 divisions. Same formats as one class: the standard 1 to 12 (or Nursery, LKG, UKG), sections A, B, C.",
		Req:  academic.CreateDivisionsRequest{}, Resp: []model.Class{}, Status: 201},
	"GET /v1/schools/{school_id}/grades": {Tag: "Classes and subjects", Summary: "List standards with their divisions",
		Desc:  "Divisions are grouped under their standard, ordered by grade level then section. Each caller sees only the divisions their role allows: a teacher those they teach, a student their own, a parent their children's.",
		Resp:  []academic.Grade{},
		Query: []string{"academicYear:Only this academic year"}},
	"GET /v1/schools/{school_id}/classes":            {Tag: "Classes and subjects", Summary: "List classes", Resp: []model.Class{}, Paged: true},
	"GET /v1/schools/{school_id}/classes/{class_id}": {Tag: "Classes and subjects", Summary: "Get a class", Resp: model.Class{}},
	"PUT /v1/schools/{school_id}/classes/{class_id}": {Tag: "Classes and subjects", Summary: "Update a class", Req: academic.UpdateClassRequest{}, Resp: model.Class{},
		Desc: "Same formats as creating one. A division with students keeps its standard (409): promote the students instead."},
	"DELETE /v1/schools/{school_id}/classes/{class_id}": {Tag: "Classes and subjects", Summary: "Delete a class division", Status: 204,
		Desc: "409 while the division still has students, attendance, exams or homework: deleting it would erase that history. Move the students and keep the division."},
	"POST /v1/schools/{school_id}/subjects":                {Tag: "Classes and subjects", Summary: "Create a subject", Req: academic.CreateSubjectRequest{}, Resp: model.Subject{}, Status: 201},
	"GET /v1/schools/{school_id}/subjects":                 {Tag: "Classes and subjects", Summary: "List subjects", Resp: []model.Subject{}, Paged: true},
	"PUT /v1/schools/{school_id}/subjects/{subject_id}":    {Tag: "Classes and subjects", Summary: "Update a subject", Req: academic.UpdateSubjectRequest{}, Resp: model.Subject{}},
	"DELETE /v1/schools/{school_id}/subjects/{subject_id}": {Tag: "Classes and subjects", Summary: "Delete a subject", Status: 204},
	"POST /v1/schools/{school_id}/classes/{class_id}/subjects": {Tag: "Classes and subjects", Summary: "Assign a subject (and teacher) to a class",
		Req: academic.AssignSubjectRequest{}, Resp: model.ClassSubject{}, Status: 201},
	"GET /v1/schools/{school_id}/classes/{class_id}/subjects":                       {Tag: "Classes and subjects", Summary: "Subjects of a class", Resp: []model.ClassSubject{}},
	"DELETE /v1/schools/{school_id}/classes/{class_id}/subjects/{class_subject_id}": {Tag: "Classes and subjects", Summary: "Remove a subject from a class", Status: 204},

	// --------------------------------------------------------- attendance
	"POST /v1/schools/{school_id}/attendance": {Tag: "Attendance", Summary: "Mark one student's attendance", Req: attendance.MarkRequest{}, Resp: model.Attendance{}, Status: 201,
		Desc: "Teachers only for classes they teach. When a student newly becomes ABSENT for the whole day (no `subjectId`), for today or the two days before (IST), each active parent not barred by a court order gets an in-app notification (`ATTENDANCE_ABSENT`) and an email; correcting it later sends `ATTENDANCE_CORRECTED`. No alert when approved leave covers the day."},
	"POST /v1/schools/{school_id}/attendance/bulk": {Tag: "Attendance", Summary: "Mark a whole class", Req: attendance.BulkMarkRequest{}, Resp: []model.Attendance{}, Status: 201,
		Desc: "Send an `Idempotency-Key` header. When a student newly becomes ABSENT for the whole day (no `subjectId`), for today or the two days before (IST), each active parent not barred by a court order gets an in-app notification (`ATTENDANCE_ABSENT`) and an email; correcting it later sends `ATTENDANCE_CORRECTED`. No alert when approved leave covers the day."},
	"DELETE /v1/schools/{school_id}/attendance/{attendance_id}": {Tag: "Attendance", Summary: "Delete an attendance record", Status: 204},
	"GET /v1/schools/{school_id}/classes/{class_id}/attendance-register": {Tag: "Attendance", Summary: "A division's monthly attendance register", Resp: schoolview.Register{},
		Query: []string{"month!:The month, YYYY-MM"},
		Desc:  "One row per student now in the division with the daily status for each day marked, and totals. A teacher sees only divisions they teach."},
	"GET /v1/schools/{school_id}/classes/{class_id}/attendance": {Tag: "Attendance", Summary: "A class's attendance on a date", Resp: []model.Attendance{},
		Query: []string{"date!:YYYY-MM-DD (required)"}},
	"GET /v1/schools/{school_id}/students/{student_id}/attendance": {Tag: "Attendance", Summary: "A student's attendance", Resp: []model.Attendance{},
		Query: []string{"from:YYYY-MM-DD", "to:YYYY-MM-DD"}},
	"GET /v1/schools/{school_id}/students/{student_id}/attendance/summary": {Tag: "Attendance", Summary: "Attendance totals and percentage", Resp: model.AttendanceSummary{},
		Query: []string{"from:YYYY-MM-DD", "to:YYYY-MM-DD"}},
	"GET /v1/schools/{school_id}/students/{student_id}/attendance/export.csv": {Tag: "Attendance", Summary: "Download attendance as CSV", Content: "text/csv"},
	"POST /v1/schools/{school_id}/teacher-attendance":                         {Tag: "Attendance", Summary: "Mark staff attendance", Req: operations.TeacherAttendanceRequest{}, Resp: model.TeacherAttendance{}, Status: 201},
	"GET /v1/schools/{school_id}/teacher-attendance": {Tag: "Attendance", Summary: "Staff attendance", Resp: []model.TeacherAttendance{},
		Query: []string{"from:YYYY-MM-DD", "to:YYYY-MM-DD"}},

	// -------------------------------------------------------------- exams
	"GET /v1/schools/{school_id}/exams": {Tag: "Exams and marks", Summary: "The school's exam calendar", Resp: []schoolview.ExamView{}, Paged: true,
		Query: []string{"from:First date, YYYY-MM-DD", "to:Last date, YYYY-MM-DD", "classId:Only this division"}},
	"POST /v1/schools/{school_id}/exams": {Tag: "Exams and marks", Summary: "Schedule an exam", Req: exam.CreateExamRequest{}, Resp: model.Exam{}, Status: 201,
		Desc: "Teachers only for classes they teach. 409 if the same class, subject, type and date already has an exam."},
	"POST /v1/schools/{school_id}/exams/standard": {Tag: "Exams and marks", Summary: "Schedule an exam for a whole standard", Req: exam.StandardExamRequest{}, Resp: exam.StandardExamResult{}, Status: 201,
		Desc: "Creates the exam in every division of the standard that teaches the subject, all or nothing; divisions without the subject are listed as skipped. 409 if any division already has it. Send an `Idempotency-Key` header. Audited."},
	"GET /v1/schools/{school_id}/classes/{class_id}/exams": {Tag: "Exams and marks", Summary: "Exams of a class", Resp: []model.Exam{}, Paged: true},
	"GET /v1/schools/{school_id}/exams/{exam_id}":          {Tag: "Exams and marks", Summary: "Get an exam", Resp: model.Exam{}},
	"PUT /v1/schools/{school_id}/exams/{exam_id}": {Tag: "Exams and marks", Summary: "Update an exam", Req: exam.UpdateExamRequest{}, Resp: model.Exam{},
		Desc: "Class and subject cannot change. Changing `maxMarks` re-grades every result; it cannot go below marks already recorded (409)."},
	"DELETE /v1/schools/{school_id}/exams/{exam_id}": {Tag: "Exams and marks", Summary: "Delete an exam and its results", Status: 204},
	"POST /v1/schools/{school_id}/exams/{exam_id}/results": {Tag: "Exams and marks", Summary: "Record (or correct) one student's marks", Req: exam.RecordMarksRequest{}, Resp: model.ExamResult{}, Status: 201,
		Desc: "The grade is computed from the school's grading bands."},
	"POST /v1/schools/{school_id}/exams/{exam_id}/results/bulk": {Tag: "Exams and marks", Summary: "Record marks for many students", Req: exam.BulkRecordMarksRequest{}, Resp: []model.ExamResult{}, Status: 201,
		Desc: "Send an `Idempotency-Key` header."},
	"GET /v1/schools/{school_id}/exams/{exam_id}/results": {Tag: "Exams and marks", Summary: "All results of an exam", Resp: []model.ExamResult{}},
	"PUT /v1/schools/{school_id}/exams/{exam_id}/results/{result_id}": {Tag: "Exams and marks", Summary: "Correct a result", Req: exam.UpdateResultRequest{}, Resp: model.ExamResult{},
		Desc: "Re-grades the result and records who changed it. After results are published a reason is required; refused (409) once the marks are final. Audited as MARKS_CHANGED with the old and new mark."},
	"DELETE /v1/schools/{school_id}/exams/{exam_id}/results/{result_id}": {Tag: "Exams and marks", Summary: "Delete a result", Status: 204,
		Query: []string{"reason:Why (required once results are published)"},
		Desc:  "Refused (409) once the marks are final. Audited as MARKS_CHANGED with the old mark."},
	"GET /v1/schools/{school_id}/students/{student_id}/marksheet": {Tag: "Exams and marks", Summary: "A student's marks across all exams", Resp: model.Marksheet{},
		Desc: "Students and parents see only results of published exams."},
	"GET /v1/schools/{school_id}/students/{student_id}/marksheet/report": {Tag: "Exams and marks", Summary: "Report card", Resp: exam.ReportCard{},
		Query: []string{"academicYearId:The academic year (default: the current one)"},
		Desc:  "Subject-wise marks with totals, percentages and grades, attendance for the year and the teacher's remark. Students and parents see only published results."},
	"GET /v1/schools/{school_id}/students/{student_id}/marksheet/pdf": {Tag: "Exams and marks", Summary: "Report card as PDF", Content: "application/pdf",
		Query: []string{"academicYearId:The academic year (default: the current one)"}},
	"GET /v1/schools/{school_id}/students/{student_id}/marks/export.csv": {Tag: "Exams and marks", Summary: "Download marks as CSV", Content: "text/csv",
		Desc: "Students and parents get only results of published exams."},
	"POST /v1/schools/{school_id}/exams/{exam_id}/publish": {Tag: "Exams and marks", Summary: "Publish results", Resp: model.Exam{},
		Desc: "Shows the exam's results to students and parents. The first time, it opens the 10-day correction window (correctionUntil): marks may still be corrected for re-checks or totalling errors, each change with a reason, audited with the old and new mark, and the student and parents are told. After the window, or once finalised, the marks are final (marksStage FINAL) and no one can change them."},
	"POST /v1/schools/{school_id}/exams/{exam_id}/unpublish": {Tag: "Exams and marks", Summary: "Unpublish results", Resp: model.Exam{},
		Desc: "Hides the results again, only inside the correction window; the window keeps running. Refused (409) once the marks are final. Recorded in the audit log."},
	"POST /v1/schools/{school_id}/exams/{exam_id}/finalise": {Tag: "Exams and marks", Summary: "Finalise the marks", Resp: model.Exam{},
		Desc: "Locks the marks before the 10-day correction window ends (they lock by themselves when it ends). Final marks can never be changed, deleted or unpublished, by anyone. Results must be published. Recorded in the audit log (EXAM_MARKS_FINALISED)."},
	"PUT /v1/schools/{school_id}/students/{student_id}/remarks": {Tag: "Exams and marks", Summary: "Write the report-card remark", Req: exam.RemarkRequest{}, Resp: model.ReportCardRemark{},
		Query: []string{"academicYearId!:The academic year (required)"},
		Desc:  "One remark per student and year; writing again replaces it. Teachers may write it only for students of classes they teach."},
	"POST /v1/schools/{school_id}/grading-bands":             {Tag: "Exams and marks", Summary: "Add a grading band", Req: grading.CreateBandRequest{}, Resp: model.GradingBand{}, Status: 201},
	"GET /v1/schools/{school_id}/grading-bands":              {Tag: "Exams and marks", Summary: "Grading bands", Resp: []model.GradingBand{}},
	"PUT /v1/schools/{school_id}/grading-bands/{band_id}":    {Tag: "Exams and marks", Summary: "Update a grading band", Req: grading.UpdateBandRequest{}, Resp: model.GradingBand{}},
	"DELETE /v1/schools/{school_id}/grading-bands/{band_id}": {Tag: "Exams and marks", Summary: "Delete a grading band", Status: 204},

	// ----------------------------------------------------------- calendar
	"POST /v1/schools/{school_id}/academic-years":                 {Tag: "Calendar", Summary: "Create an academic year", Req: calendar.CreateYearRequest{}, Resp: model.AcademicYear{}, Status: 201},
	"GET /v1/schools/{school_id}/academic-years":                  {Tag: "Calendar", Summary: "Academic years", Resp: []model.AcademicYear{}},
	"POST /v1/schools/{school_id}/academic-years/{year_id}/terms": {Tag: "Calendar", Summary: "Add a term", Req: calendar.CreateTermRequest{}, Resp: model.Term{}, Status: 201},
	"GET /v1/schools/{school_id}/academic-years/{year_id}/terms":  {Tag: "Calendar", Summary: "Terms of a year", Resp: []model.Term{}},
	"PUT /v1/schools/{school_id}/academic-years/{year_id}/terms/{term_id}": {Tag: "Calendar", Summary: "Update a term", Req: calendar.UpdateTermRequest{}, Resp: model.Term{},
		Desc: "Omitted fields keep their value. 409 if another term of the year has the name."},
	"DELETE /v1/schools/{school_id}/academic-years/{year_id}/terms/{term_id}": {Tag: "Calendar", Summary: "Delete a term", Status: 204},
	"POST /v1/schools/{school_id}/holidays": {Tag: "Calendar", Summary: "Add a holiday", Req: calendar.CreateHolidayRequest{}, Resp: model.Holiday{}, Status: 201,
		Desc: "A holiday in the next 30 days is short notice: every parent of the school is told in the app and by email. Holidays further ahead are only in the calendar."},
	"GET /v1/schools/{school_id}/holidays": {Tag: "Calendar", Summary: "Holidays", Resp: []model.Holiday{}},
	"PUT /v1/schools/{school_id}/holidays/{holiday_id}": {Tag: "Calendar", Summary: "Update a holiday", Req: calendar.UpdateHolidayRequest{}, Resp: model.Holiday{},
		Desc: "Omitted fields keep their value; an empty `academicYearId` clears it. 409 if another holiday is on the date. Moving a holiday from or to a date in the next 30 days tells every parent."},
	"DELETE /v1/schools/{school_id}/holidays/{holiday_id}": {Tag: "Calendar", Summary: "Delete a holiday", Status: 204,
		Desc: "Cancelling a holiday in the next 30 days tells every parent that school is open that day."},

	// --------------------------------------------------------- operations
	"POST /v1/schools/{school_id}/timetable": {Tag: "Timetable and homework", Summary: "Create or replace a timetable period", Req: operations.TimetableSlotRequest{}, Resp: model.TimetableSlot{}, Status: 201},
	"GET /v1/schools/{school_id}/timetable": {Tag: "Timetable and homework", Summary: "The whole school's timetable", Resp: []schoolview.SlotView{},
		Query: []string{"dayOfWeek:0 (Sunday) to 6 (Saturday); all days when empty", "teacherId:Only this teacher's periods"},
		Desc:  "Every division's periods with class, subject and teacher names, by day and period."},
	"PUT /v1/schools/{school_id}/timetable/{slot_id}": {Tag: "Timetable and homework", Summary: "Change a timetable period", Req: schoolview.SlotUpdate{}, Resp: model.TimetableSlot{},
		Desc: "Omitted fields keep their value; teacherId \"\" clears the teacher. Moving onto a period the division already uses gives 409."},
	"DELETE /v1/schools/{school_id}/timetable/{slot_id}":       {Tag: "Timetable and homework", Summary: "Remove a timetable period", Status: 204},
	"GET /v1/schools/{school_id}/classes/{class_id}/timetable": {Tag: "Timetable and homework", Summary: "A class's weekly timetable", Resp: []model.TimetableSlot{}},
	"POST /v1/schools/{school_id}/homework": {Tag: "Timetable and homework", Summary: "Set homework", Req: operations.HomeworkRequest{}, Resp: model.Homework{}, Status: 201,
		Desc: "Teachers only for classes they teach."},
	"GET /v1/schools/{school_id}/classes/{class_id}/homework": {Tag: "Timetable and homework", Summary: "Homework of a class", Resp: []model.Homework{}, Paged: true},
	"PUT /v1/schools/{school_id}/homework/{homework_id}": {Tag: "Timetable and homework", Summary: "Update homework", Req: operations.UpdateHomeworkRequest{}, Resp: model.Homework{},
		Desc: "The class cannot change. Teachers only for classes they teach."},
	"DELETE /v1/schools/{school_id}/homework/{homework_id}": {Tag: "Timetable and homework", Summary: "Delete homework", Status: 204},
	"POST /v1/schools/{school_id}/leave-requests":           {Tag: "Leave", Summary: "Request leave", Req: operations.LeaveRequestPayload{}, Resp: model.LeaveRequest{}, Status: 201},
	"GET /v1/schools/{school_id}/leave-requests": {Tag: "Leave", Summary: "Leave requests", Resp: []model.LeaveRequest{}, Paged: true,
		Query: []string{"status:PENDING, APPROVED or REJECTED"}},
	"POST /v1/schools/{school_id}/leave-requests/{leave_id}/review": {Tag: "Leave", Summary: "Approve or reject leave", Req: operations.ReviewLeaveRequest{}, Resp: model.LeaveRequest{},
		Desc: "Approving a student's leave marks their school days in it (not Sundays or holidays) as LEAVE in the attendance register; a day they were marked present keeps that mark. Rejecting a leave that was approved turns those days back into absences."},
	"GET /v1/schools/{school_id}/me/class-leave-requests": {Tag: "Leave", Summary: "Leave requests of my class's students", Resp: []model.LeaveRequest{}, Paged: true,
		Query: []string{"status:PENDING, APPROVED or REJECTED"},
		Desc:  "For a class teacher: the leave requests of the students now in the divisions they are class teacher of; newest first."},
	"POST /v1/schools/{school_id}/me/class-leave-requests/{leave_id}/review": {Tag: "Leave", Summary: "Approve or reject a student's leave (class teacher)", Req: operations.ReviewLeaveRequest{}, Resp: model.LeaveRequest{},
		Desc: "Only for a student now in one of the teacher's divisions (anything else reads as not found). Approved days read LEAVE in the attendance register, and marking the roll later records LEAVE instead of ABSENT for them."},
	"POST /v1/schools/{school_id}/announcements": {Tag: "Announcements", Summary: "Publish an announcement", Req: operations.AnnouncementRequest{}, Resp: operations.AnnouncementResult{}, Status: 201,
		Desc: "Addresses the whole school, one division (`classId`) or a whole standard (`gradeLevel`, including divisions opened later). Every parent in the audience also gets it in the app (bell); `parentsNotified` says how many. With `notifyEmail`, it is also emailed to the audience's students, parents and teachers."},
	"GET /v1/schools/{school_id}/announcements": {Tag: "Announcements", Summary: "Announcements", Resp: []model.Announcement{}, Paged: true,
		Query: []string{"classId:Only announcements for this class"}},
	"PUT /v1/schools/{school_id}/announcements/{announcement_id}": {Tag: "Announcements", Summary: "Correct an announcement", Req: operations.UpdateAnnouncementRequest{}, Resp: model.Announcement{},
		Desc: "Does not send the email again."},
	"DELETE /v1/schools/{school_id}/announcements/{announcement_id}": {Tag: "Announcements", Summary: "Delete an announcement", Status: 204},
	"POST /v1/schools/{school_id}/promotions": {Tag: "People", Summary: "Move one student to another class", Req: operations.PromotionRequest{}, Resp: model.ClassPromotion{}, Status: 201,
		Desc: "Moves the student and records the move in one transaction; the roll number is cleared for the new class. Send `graduate: true` instead of `toClassId` for a student who has passed out. When `fromClassId` is sent and the student is no longer in it, the answer is 409."},
	"POST /v1/schools/{school_id}/promotions/bulk": {Tag: "People", Summary: "Promote a whole class", Req: operations.BulkPromotionRequest{}, Resp: operations.BulkPromotionResult{},
		Desc: "Moves every active student of `fromClassId` to `toClassId` (or out of any class with `graduate: true`), except the students in `holdBack`, in one transaction. Send an `Idempotency-Key` header so a retry does not promote twice."},
	"GET /v1/schools/{school_id}/promotions": {Tag: "People", Summary: "Promotion history", Resp: []model.ClassPromotion{}, Paged: true},

	// --------------------------------------------------------------- fees
	"POST /v1/schools/{school_id}/fee-items": {Tag: "Fees", Summary: "Define a fee item", Req: fees.CreateFeeItemRequest{}, Resp: model.FeeItem{}, Status: 201},
	"GET /v1/schools/{school_id}/fee-items":  {Tag: "Fees", Summary: "Fee items", Resp: []model.FeeItem{}},
	"PUT /v1/schools/{school_id}/fee-items/{fee_item_id}": {Tag: "Fees", Summary: "Update a fee item", Req: fees.UpdateFeeItemRequest{}, Resp: model.FeeItem{},
		Desc: "A new amount applies to fees assigned from now on; fees already assigned keep their amount."},
	"DELETE /v1/schools/{school_id}/fee-items/{fee_item_id}": {Tag: "Fees", Summary: "Delete a fee item", Status: 204,
		Desc: "409 if any student has been charged this item (deleting it would delete payment records)."},
	"POST /v1/schools/{school_id}/student-fees":              {Tag: "Fees", Summary: "Charge a fee to a student", Req: fees.AssignStudentFeeRequest{}, Resp: model.StudentFee{}, Status: 201},
	"GET /v1/schools/{school_id}/students/{student_id}/fees": {Tag: "Fees", Summary: "A student's fees", Resp: []model.StudentFee{}},
	"POST /v1/schools/{school_id}/student-fees/{student_fee_id}/payments": {Tag: "Fees", Summary: "Pay one fee row", Req: fees.RecordPaymentRequest{}, Resp: model.StudentFee{},
		Desc: "Older form of collecting a payment, for one fee row. It issues a receipt like POST .../students/{student_id}/payments and refuses more than is due."},
	"GET /v1/schools/{school_id}/fee-policy": {Tag: "Fees", Summary: "Fee policy of an academic year", Resp: model.FeePolicy{},
		Query: []string{"academicYearId!:The academic year (required)"},
		Desc:  "The school's rules: due day, late fee, partial payments, accepted payment modes, receipt prefix. A year with no saved policy gets the default."},
	"PUT /v1/schools/{school_id}/fee-policy": {Tag: "Fees", Summary: "Save the fee policy of an academic year", Req: fees.PolicyRequest{}, Resp: model.FeePolicy{},
		Query: []string{"academicYearId!:The academic year (required)"},
		Desc:  "Replaces the whole policy. It applies to instalments generated and payments collected afterwards; amounts already charged do not change."},
	"POST /v1/schools/{school_id}/fee-plans": {Tag: "Fees", Summary: "Create a fee plan", Req: fees.CreatePlanRequest{}, Resp: model.FeePlan{}, Status: 201,
		Desc: "Charges a fee item to classes for a year, per instalment: MONTHLY, BI_MONTHLY, QUARTERLY, HALF_YEARLY, ANNUAL or ONE_TIME. `gradeLevels` (e.g. [6]) adds every division of those standards. 409 if another plan of the same item and year covers one of the classes."},
	"POST /v1/schools/{school_id}/fee-plans/{fee_plan_id}/classes": {Tag: "Fees", Summary: "Add divisions to a fee plan", Req: fees.AddPlanClassesRequest{}, Resp: model.FeePlan{},
		Desc: "Adds divisions by id or by standard (`gradeLevels`), e.g. a division opened mid-year. Run generate again to bill its students; instalments that exist are skipped. Audited."},
	"GET /v1/schools/{school_id}/fees/unbilled-divisions": {Tag: "Fees", Summary: "Divisions no fee plan bills", Resp: []repository.UnbilledDivision{},
		Query: []string{"academicYearId!:Academic year (required)"},
		Desc:  "Divisions of the year with active students that no plan of the year charges, with the plans that bill other divisions of the same standard."},
	"GET /v1/schools/{school_id}/fee-plans": {Tag: "Fees", Summary: "Fee plans", Resp: []model.FeePlan{}, Query: []string{"academicYearId:Only plans of this academic year"}},
	"DELETE /v1/schools/{school_id}/fee-plans/{fee_plan_id}": {Tag: "Fees", Summary: "Delete a fee plan", Status: 204,
		Desc: "409 once instalments have been generated from it."},
	"POST /v1/schools/{school_id}/fee-plans/{fee_plan_id}/generate": {Tag: "Fees", Summary: "Generate instalments of a plan", Resp: fees.GenerateResult{},
		Desc: "Charges every active student of the plan's classes one row per instalment, with concessions applied. Safe to run again: it only adds what is missing (e.g. for students admitted later)."},
	"POST /v1/schools/{school_id}/concession-types": {Tag: "Fees", Summary: "Define a concession", Req: fees.ConcessionTypeRequest{}, Resp: model.FeeConcessionType{}, Status: 201,
		Desc: "A percentage off (e.g. SIBLING 10%, STAFF_WARD 50%, EWS 100%), on one fee item or on all."},
	"GET /v1/schools/{school_id}/concession-types": {Tag: "Fees", Summary: "Concessions", Resp: []model.FeeConcessionType{}},
	"DELETE /v1/schools/{school_id}/concession-types/{concession_type_id}": {Tag: "Fees", Summary: "Delete a concession", Status: 204,
		Desc: "409 while a student has it."},
	"POST /v1/schools/{school_id}/students/{student_id}/concessions": {Tag: "Fees", Summary: "Give a student a concession", Req: fees.GrantConcessionRequest{}, Resp: model.StudentConcession{}, Status: 201,
		Desc: "Applies to instalments generated afterwards."},
	"GET /v1/schools/{school_id}/students/{student_id}/concessions":                    {Tag: "Fees", Summary: "A student's concessions", Resp: []model.StudentConcession{}},
	"DELETE /v1/schools/{school_id}/students/{student_id}/concessions/{concession_id}": {Tag: "Fees", Summary: "Remove a student's concession", Status: 204},
	"POST /v1/schools/{school_id}/students/{student_id}/payments": {Tag: "Fees", Summary: "Collect a payment", Req: fees.CollectRequest{}, Resp: model.FeePayment{}, Status: 201,
		Desc: "Issues a receipt number and settles the student's dues, oldest first (or the rows in studentFeeIds). Refuses more than is due. Send an Idempotency-Key header so a retried request cannot charge twice. The child's parents are told at once (amount, date, mode, receipt number), in the app and by email. Separately, every morning families are reminded 3 days before an instalment falls due (with the late fee that applies) and told the day after it falls due unpaid."},
	"GET /v1/schools/{school_id}/students/{student_id}/payments": {Tag: "Fees", Summary: "A student's payments", Resp: []model.FeePayment{}},
	"GET /v1/schools/{school_id}/payments": {Tag: "Fees", Summary: "Day book", Resp: fees.DayBook{},
		Query: []string{"from:First day, YYYY-MM-DD (default today)", "to:Last day, YYYY-MM-DD (default from)", "mode:Only this payment mode", "collectedBy:Only payments collected by this user"},
		Desc:  "Payments received in a period with totals by mode. Reversed payments are listed but not counted."},
	"GET /v1/schools/{school_id}/payments/{payment_id}/receipt": {Tag: "Fees", Summary: "Receipt of a payment", Resp: fees.Receipt{},
		Desc: "Students and parents can fetch only their own (their child's) receipts."},
	"GET /v1/schools/{school_id}/payments/{payment_id}/receipt.pdf": {Tag: "Fees", Summary: "Receipt as PDF", Content: "application/pdf",
		Desc: "A printable A4 receipt. Same access as the JSON receipt."},
	"POST /v1/schools/{school_id}/payments/{payment_id}/reverse": {Tag: "Fees", Summary: "Reverse a payment", Req: fees.ReverseRequest{}, Resp: model.FeePayment{},
		Desc: "For a bounced cheque or a wrong entry. The payment stays on record as REVERSED and the dues it settled are open again. The child's parents are told, with the reason."},
	"POST /v1/schools/{school_id}/student-fees/{student_fee_id}/waive": {Tag: "Fees", Summary: "Waive a fee or its late fee", Req: fees.WaiveRequest{}, Resp: model.StudentFee{}},
	"POST /v1/schools/{school_id}/fees/late-fees/apply": {Tag: "Fees", Summary: "Update late fees", Resp: fees.LateFeeResult{},
		Query: []string{"asOf:Day to compute late fees for, YYYY-MM-DD (default today)"},
		Desc:  "Recomputes the late fee of every open fee row by the policy. Payments do this for the student automatically; run this daily so reports and parents see it."},
	"GET /v1/schools/{school_id}/fees/outstanding": {Tag: "Fees", Summary: "Outstanding dues (defaulters)", Resp: fees.OutstandingReport{},
		Query: []string{"classId:Only this class", "asOf:Day, YYYY-MM-DD (default today)"},
		Desc:  "Students with money due, most overdue first, with overdue amounts by age (0-30, 31-60, 61-90, over 90 days)."},

	// ------------------------------------------------------------- me
	"GET /v1/schools/{school_id}/me/classes": {Tag: "Me", Summary: "My classes (teacher)", Resp: []me.MyClass{},
		Desc: "Classes the signed-in teacher is class teacher of or teaches a subject in, with those subjects."},
	"GET /v1/schools/{school_id}/me/timetable": {Tag: "Me", Summary: "My timetable (teacher)", Resp: []repository.MySlot{},
		Desc: "The signed-in teacher's periods for the week, by day and period."},
	"GET /v1/schools/{school_id}/me/children": {Tag: "Me", Summary: "My children at a glance (parent)", Resp: []me.ChildSummary{},
		Desc: "Each linked child with class, attendance over the last 30 days and fees due."},
	"GET /v1/schools/{school_id}/me/leave-requests": {Tag: "Me", Summary: "My leave requests", Resp: []model.LeaveRequest{}, Paged: true,
		Desc: "The signed-in user's leave requests and, for a parent, their children's; newest first."},
	"GET /v1/schools/{school_id}/parents": {Tag: "People", Summary: "Find parents", Resp: []people.PersonView{}, Paged: true,
		Query: []string{"q:Part of a name or email, or at least 4 digits of a phone number"},
		Desc:  "The school's parents with their linked children, by name."},
	"GET /v1/schools/{school_id}/parents/{parent_id}": {Tag: "People", Summary: "A parent and their children", Resp: people.PersonView{}},
	"PUT /v1/schools/{school_id}/parents/{parent_id}": {Tag: "People", Summary: "Correct a parent's name or phone", Req: people.ContactUpdate{}, Resp: people.PersonView{},
		Desc: "Email is the sign-in name and is not changed here."},
	"PUT /v1/schools/{school_id}/users/{user_id}": {Tag: "Users", Summary: "Correct a person's name or phone", Req: people.ContactUpdate{}, Resp: people.PersonView{},
		Desc: "Corrects a misspelt name or a wrong phone of anyone in the school: parents, accountants, STAFF members, teachers and students; a principal only by the platform administrator. Not for your own account."},
	"POST /v1/schools/{school_id}/me/profile-changes": {Tag: "Profile changes", Summary: "Ask the office to change my phone or a student's address", Req: people.ChangeRequest{}, Resp: model.ProfileChangeRequest{}, Status: 201,
		Desc: "PHONE changes the caller's own number. ADDRESS changes a student's home address: a student's own, or a parent's child's (studentUserId). Nothing changes until the office approves. One pending request per field and person (409)."},
	"GET /v1/schools/{school_id}/me/profile-changes": {Tag: "Profile changes", Summary: "Changes I asked for", Resp: []model.ProfileChangeRequest{}},
	"GET /v1/schools/{school_id}/profile-changes": {Tag: "Profile changes", Summary: "Change requests waiting for the office", Resp: []model.ProfileChangeRequest{}, Paged: true,
		Query: []string{"status:PENDING, APPROVED or REJECTED (all when empty)"}},
	"POST /v1/schools/{school_id}/profile-changes/{change_id}/approve": {Tag: "Profile changes", Summary: "Approve and apply a change", Req: people.ReviewRequest{}, Resp: model.ProfileChangeRequest{},
		Desc: "Applies the new value. A change already reviewed gives 409."},
	"POST /v1/schools/{school_id}/profile-changes/{change_id}/reject": {Tag: "Profile changes", Summary: "Reject a change", Req: people.ReviewRequest{}, Resp: model.ProfileChangeRequest{}},
	"GET /v1/schools/{school_id}/me/class": {Tag: "Students", Summary: "My own division (students)", Resp: myClassView{},
		Desc: "The signed-in student's division, its class teacher and its subjects with their teachers. 404 when the student is in no division."},
	"GET /v1/schools/{school_id}/students/search": {Tag: "Students", Summary: "Find a student", Resp: []repository.StudentInfo{},
		Query: []string{"q!:Part of a name or admission number, or a roll number (2-100 characters)"},
		Desc:  "At most 20 active students. A teacher finds only students of the classes they teach."},

	// --------------------------------------------------------- compliance
	"POST /v1/schools/{school_id}/consents":                      {Tag: "Data protection", Summary: "Record parental consent", Req: compliance.ConsentRequest{}, Resp: model.ConsentRecord{}, Status: 201},
	"GET /v1/schools/{school_id}/students/{student_id}/consents": {Tag: "Data protection", Summary: "A student's consents", Resp: []model.ConsentRecord{}},
	"GET /v1/schools/{school_id}/students/{student_id}/export": {Tag: "Data protection", Summary: "Export all of a student's data", Resp: compliance.StudentDataExport{},
		Desc: "The right of access (DPDP Act s.11): profile, attendance, marks (a parent: published only), fees, consents with their history, " +
			"data requests, the sensitive profile (Aadhaar masked) and who processes the data. The office, or a parent of the student."},
	"POST /v1/schools/{school_id}/students/{student_id}/consents/parent": {Tag: "Data protection", Summary: "Give or withdraw consent (parent)", Req: compliance.ParentConsentRequest{}, Resp: model.ConsentRecord{},
		Desc: "A linked parent gives or withdraws consent in the app after reading the privacy notice; `noticeVersion` must be the newest version (409 otherwise). Withdrawing is as easy as giving. Every change is kept in the history."},
	"GET /v1/schools/{school_id}/students/{student_id}/consents/history": {Tag: "Data protection", Summary: "Every consent given or withdrawn", Resp: []model.ConsentHistory{},
		Desc: "Who, when, how (OFFICE or PARENT_ONLINE), how the parent was verified, and against which notice version. Newest first."},
	"POST /v1/schools/{school_id}/privacy-notices": {Tag: "Data protection", Summary: "Publish a new version of the privacy notice", Req: privacy.PublishNoticeRequest{}, Resp: privacy.NoticeVersion{}, Status: 201,
		Desc: "English is required; add any of the 22 languages of the Eighth Schedule (ISO 639 codes). 409 until the grievance officer's name and email are set in settings."},
	"GET /v1/schools/{school_id}/privacy-notices": {Tag: "Data protection", Summary: "Every version of the privacy notice", Resp: []privacy.NoticeVersion{}},
	"GET /v1/schools/{school_id}/privacy-notice": {Tag: "Data protection", Summary: "The current privacy notice", Resp: privacy.CurrentNotice{},
		Query: []string{"language:ISO 639 code, e.g. hi; English when the notice has no text in it"},
		Desc:  "For everyone signed in, with the grievance officer's contact and the languages available. 404 until one is published."},
	"POST /v1/schools/{school_id}/data-requests": {Tag: "Data protection", Summary: "File a grievance or a data-rights request", Req: privacy.SubmitRequest{}, Resp: model.DataRequest{}, Status: 201,
		Desc: "Types: GRIEVANCE, ACCESS, CORRECTION, ERASURE, NOMINATION. A parent may name their child as `subjectUserId`; anyone else files about their own data. The school must answer within 90 days (`dueOn`)."},
	"GET /v1/schools/{school_id}/data-requests": {Tag: "Data protection", Summary: "The office's queue of requests", Resp: []model.DataRequest{},
		Query: []string{"status:OPEN, IN_PROGRESS, RESOLVED or REJECTED", "open:true for open and in-progress requests only"},
		Desc:  "Oldest due date first; `overdue` marks requests past their 90 days."},
	"GET /v1/schools/{school_id}/me/data-requests": {Tag: "Data protection", Summary: "My requests", Resp: []model.DataRequest{}},
	"GET /v1/schools/{school_id}/data-requests/{request_id}": {Tag: "Data protection", Summary: "One request", Resp: model.DataRequest{},
		Desc: "The office, or the person who filed it (404 for anyone else)."},
	"POST /v1/schools/{school_id}/data-requests/{request_id}/status": {Tag: "Data protection", Summary: "Work on or answer a request", Req: privacy.UpdateRequestStatus{}, Resp: model.DataRequest{},
		Desc: "IN_PROGRESS, or RESOLVED / REJECTED with a `resolution` (10+ characters). A closed request cannot change (409)."},
	"POST /v1/schools/{school_id}/security-incidents": {Tag: "Data protection", Summary: "Record a security incident or data breach", Req: privacy.IncidentRequest{}, Resp: privacy.IncidentView{}, Status: 201,
		Desc: "Starts the clocks: CERT-In within 6 hours of detection, the Data Protection Board within 72 hours. `certInOverdue` and `boardOverdue` show when they are missed."},
	"GET /v1/schools/{school_id}/security-incidents":               {Tag: "Data protection", Summary: "Security incidents", Resp: []privacy.IncidentView{}},
	"GET /v1/schools/{school_id}/security-incidents/{incident_id}": {Tag: "Data protection", Summary: "One security incident", Resp: privacy.IncidentView{}},
	"PUT /v1/schools/{school_id}/security-incidents/{incident_id}": {Tag: "Data protection", Summary: "Update a security incident", Req: privacy.UpdateIncidentRequest{}, Resp: privacy.IncidentView{},
		Desc: "Record the CERT-In and Board reports and move the status (OPEN, CONTAINED, CLOSED). Closing needs both reports (409 otherwise); a closed incident cannot change."},
	"POST /v1/schools/{school_id}/security-incidents/{incident_id}/notify-families": {Tag: "Data protection", Summary: "Tell affected families by email", Req: privacy.NotifyFamiliesRequest{}, Resp: privacy.NotifyResult{},
		Desc: "Choose students by id, by class, or all. Each parent with an email gets one message; a student already told is skipped, so a retry is safe. `withoutContact` lists students no parent email reaches."},
	"POST /v1/schools/{school_id}/meetings": {Tag: "Parent-teacher meetings", Summary: "Schedule a parent-teacher meeting", Req: meeting.CreateRequest{}, Resp: meeting.Meeting{}, Status: 201,
		Desc: "ADMIN, PRINCIPAL or a TEACHER of the division. Invites every student of the division, or `studentIds` of it. `slotMinutes` gives each family a slot in roll order. Every active parent gets an email and an in-app notification. An ONLINE meeting needs an https:// link in `location`."},
	"GET /v1/schools/{school_id}/meetings": {Tag: "Parent-teacher meetings", Summary: "Meetings of the school", Resp: []meeting.Meeting{},
		Query: []string{"classId:one division", "from:YYYY-MM-DD or RFC 3339", "to:YYYY-MM-DD or RFC 3339", "status:SCHEDULED, CANCELLED or COMPLETED"},
		Desc:  "The office sees every division; a teacher only the divisions they teach. Includes who accepted, declined or has not answered."},
	"GET /v1/schools/{school_id}/meetings/{meeting_id}": {Tag: "Parent-teacher meetings", Summary: "One meeting", Resp: meeting.Meeting{},
		Desc: "Office and the division's teachers see every invite. A parent sees only their own children's invites, a student only their own; 404 if not invited."},
	"PUT /v1/schools/{school_id}/meetings/{meeting_id}": {Tag: "Parent-teacher meetings", Summary: "Edit or reschedule a meeting", Req: meeting.UpdateRequest{}, Resp: meeting.Meeting{},
		Desc: "Scheduled meetings only (409 otherwise). A change of time, slots, place or mode recomputes slots and notifies every invited family again, with the optional reason (up to 500 characters). A new date or time also clears every family's answer back to PENDING so they confirm again. The audit log records MEETING_RESCHEDULED (time moved) or MEETING_EDITED, with the meeting before and after."},
	"POST /v1/schools/{school_id}/meetings/{meeting_id}/cancel": {Tag: "Parent-teacher meetings", Summary: "Cancel a meeting", Req: meeting.CancelRequest{}, Resp: meeting.Meeting{},
		Desc: "Every invited family is told, with the reason."},
	"PUT /v1/schools/{school_id}/meetings/{meeting_id}/outcome": {Tag: "Parent-teacher meetings", Summary: "Record attendance and notes", Req: meeting.OutcomeRequest{}, Resp: meeting.Meeting{},
		Desc: "After the meeting has started. Completes the meeting; can be sent again to correct. Families that get notes are notified."},
	"POST /v1/schools/{school_id}/meetings/{meeting_id}/invites/{student_id}/response": {Tag: "Parent-teacher meetings", Summary: "Accept or decline (parent)", Req: meeting.RespondRequest{}, Resp: meeting.Meeting{},
		Desc: "The parent of the invited child, until the meeting ends. A parent under a court-order block cannot answer."},
	"GET /v1/schools/{school_id}/me/meetings": {Tag: "Parent-teacher meetings", Summary: "My meetings (parent or student)", Resp: []meeting.Meeting{},
		Query: []string{"from:YYYY-MM-DD or RFC 3339 (default: yesterday)", "to:YYYY-MM-DD or RFC 3339", "status:SCHEDULED, CANCELLED or COMPLETED", "all:true for past meetings too"},
		Desc:  "A parent sees the meetings of all their children with each child's slot and answer; a student their own."},
	"GET /v1/schools/{school_id}/students/{student_id}/meetings": {Tag: "Parent-teacher meetings", Summary: "A student's meeting dates", Resp: []meeting.Meeting{},
		Query: []string{"from:YYYY-MM-DD or RFC 3339", "to:YYYY-MM-DD or RFC 3339", "status:SCHEDULED, CANCELLED or COMPLETED"},
		Desc:  "Whoever may see the student; only that student's invite is shown."},
	"GET /v1/schools/{school_id}/me/notifications": {Tag: "Notifications", Summary: "My notifications", Resp: meeting.Inbox{},
		Query: []string{"unread:true for unread only"},
		Desc:  "The newest 100 notifications of the signed-in person and the unread count. `linkType`/`linkId` say what to open (e.g. MEETING)."},
	"GET /v1/schools/{school_id}/me/notifications/unread-count": {Tag: "Notifications", Summary: "Unread count (badge)", Resp: unreadCountDoc{}},
	"POST /v1/schools/{school_id}/me/notifications/read-all":    {Tag: "Notifications", Summary: "Mark all my notifications read", Resp: map[string]int64{}},
	"POST /v1/schools/{school_id}/me/notifications/{notification_id}/read": {Tag: "Notifications", Summary: "Mark one notification read", Resp: map[string]bool{},
		Desc: "Another person's notification gives 404."},
	"POST /v1/schools/{school_id}/child-protection-concerns": {Tag: "Child protection", Summary: "Raise a child-protection concern", Req: childprotection.ReportRequest{}, Resp: childprotection.Receipt{}, Status: 201,
		Desc: "Any member of staff (POCSO Act s.19-21: failing to report is an offence). The text is encrypted; the reporter gets a receipt, not the text back. The police must be told within 24 hours."},
	"GET /v1/schools/{school_id}/child-protection-concerns": {Tag: "Child protection", Summary: "Child-protection concerns", Resp: []childprotection.Concern{},
		Query: []string{"status:OPEN, REPORTED or CLOSED"},
		Desc:  "ADMIN, PRINCIPAL and the designated child-protection officer (settings) only. Each read is audited."},
	"GET /v1/schools/{school_id}/child-protection-concerns/{concern_id}": {Tag: "Child protection", Summary: "One concern", Resp: childprotection.Concern{},
		Desc: "ADMIN, PRINCIPAL and the designated officer only. Audited."},
	"POST /v1/schools/{school_id}/child-protection-concerns/{concern_id}/status": {Tag: "Child protection", Summary: "Record the police report or close a concern", Req: childprotection.UpdateRequest{}, Resp: childprotection.Concern{},
		Desc: "REPORTED needs `policeReportedAt` and `policeReference`; CLOSED needs a `closureNote`. A closed concern cannot change (409)."},
	"POST /v1/schools/{school_id}/students/{student_id}/family-concerns": {Tag: "Family concerns", Summary: "Raise a concern about a child", Req: familyconcern.RaiseRequest{}, Resp: familyconcern.Concern{}, Status: 201,
		Desc: "Opens a two-way thread between the child's parents and the school. A parent raises it about their own child (not one a court order bars them from); a teacher about a child they teach; the principal about any child. The other side is told at once in the app and by email (the child's first name and the subject only, never the message). Topics: " + strings.Join(model.FamilyConcernTopics, ", ") + ". Abuse belongs in the complaint box or a child-protection concern."},
	"GET /v1/schools/{school_id}/family-concerns": {Tag: "Family concerns", Summary: "Family concerns I can see", Resp: []model.FamilyConcern{},
		Query: []string{"status:OPEN or CLOSED", "studentId:Only concerns about this child"},
		Desc:  "Principal: every concern of the school. Teacher: concerns they raised, and those about children of a division they are class teacher of. Parent: concerns about their children. Newest activity first, at most 200."},
	"GET /v1/schools/{school_id}/family-concerns/{family_concern_id}": {Tag: "Family concerns", Summary: "One family concern, with its messages", Resp: familyconcern.Concern{},
		Desc: "A concern the caller may not see is 404. Each read is audited."},
	"POST /v1/schools/{school_id}/family-concerns/{family_concern_id}/messages": {Tag: "Family concerns", Summary: "Reply", Req: familyconcern.MessageRequest{}, Resp: familyconcern.Concern{}, Status: 201,
		Desc: "Adds a message (2-4000 characters) and tells the other side. 409 once the concern is closed."},
	"POST /v1/schools/{school_id}/family-concerns/{family_concern_id}/close": {Tag: "Family concerns", Summary: "Close a concern", Req: familyconcern.MessageRequest{}, Resp: familyconcern.Concern{},
		Desc: "Either side may close it, with an optional last message; the other side is told."},
	"POST /v1/schools/{school_id}/emergencies": {Tag: "Emergency button", Summary: "Press the emergency button", Req: emergency.RaiseRequest{}, Resp: emergency.View{}, Status: 201,
		Desc: "For an accident, an injury, a fire or a threat. A STUDENT, TEACHER, ACCOUNTANT, STAFF member or the PRINCIPAL presses it (not parents, not the platform admin). `kind`: ACCIDENT, MEDICAL, FIRE, SAFETY or OTHER; `location` (2 to 200 characters) and an optional `note` (up to 400). Alerted at once, in the app and by email: every principal, the student's class teacher (when a student presses it) and up to 20 `people` the caller picks: anyone working at the school, and students; a student may pick only classmates. Parents and other schools are never alerted; one wrong id refuses the call (400). One open emergency per person (409 while one is open). Audited as EMERGENCY_RAISED with who pressed it (the note stays out of the log). `alerted` is how many were told."},
	// ------------------------------------------------------------ learning ---
	"GET /v1/schools/{school_id}/syllabi": {Tag: "Learning", Summary: "Syllabi", Resp: []learning.Syllabus{},
		Query: []string{"gradeLevel:a standard: -3 Nursery, -2 LKG, -1 UKG, 1 to 12", "academicYear:e.g. 2026-27"},
		Desc:  "The syllabus is open to the whole school: the principal, every teacher, every student and every parent read every standard's syllabus (filter with gradeLevel); the admin reads. Another school's: never."},
	"POST /v1/schools/{school_id}/syllabi": {Tag: "Learning", Summary: "Publish a syllabus", Req: learning.SyllabusRequest{}, Resp: learning.Syllabus{}, Status: 201,
		Desc: "The principal publishes a standard's syllabus for a year: gradeLevel, academicYear, title (3 to 200), optional subject and content (up to 20,000 characters). Attach the PDF with PUT .../file."},
	"GET /v1/schools/{school_id}/syllabi/{syllabus_id}": {Tag: "Learning", Summary: "One syllabus", Resp: learning.Syllabus{},
		Desc: "Any standard, for whoever may read syllabi in the school; 404 for another school's."},
	"PUT /v1/schools/{school_id}/syllabi/{syllabus_id}": {Tag: "Learning", Summary: "Change a syllabus", Req: learning.SyllabusRequest{}, Resp: learning.Syllabus{},
		Desc: "The principal changes any field; omitted fields stay."},
	"DELETE /v1/schools/{school_id}/syllabi/{syllabus_id}": {Tag: "Learning", Summary: "Remove a syllabus", Status: 204,
		Desc: "The principal removes it and its PDF."},
	"PUT /v1/schools/{school_id}/syllabi/{syllabus_id}/file": {Tag: "Learning", Summary: "Attach the syllabus PDF", ReqContent: "application/pdf", Resp: learning.Syllabus{},
		Desc: "The raw PDF as the body (at most 20 MB; checked by its bytes, 415 otherwise). Header X-File-Name gives the name shown. Replaces an earlier PDF."},
	"GET /v1/schools/{school_id}/syllabi/{syllabus_id}/file": {Tag: "Learning", Summary: "Download the syllabus PDF", Content: "application/pdf",
		Desc: "For whoever may read the syllabus."},
	"GET /v1/schools/{school_id}/learning/courses": {Tag: "Learning", Summary: "Courses", Resp: []learning.Course{},
		Query: []string{"kind:GENERAL, SYLLABUS, PREMIUM or PREMIUM_PRO", "gradeLevel:one standard"},
		Desc:  "What the caller may see: GENERAL courses of the school and of the platform (every school); courses with standards (SYLLABUS, PREMIUM, PREMIUM_PRO; `gradeLevels`, one or more) only when the lowest of them is the student's own standard or below, never higher (a course for Class 5 to 7 reaches Class 5 and up; a Class 5 student sees Nursery to Class 5; a parent: what their children see); `gradeLevel` filters to the courses tagged with that standard; the platform's PREMIUM courses while the school's Premium package lasts (for its staff too); the platform's PREMIUM_PRO courses for students and parents only (never the school's staff). Teachers see every published course of the school and their own drafts; the principal everything of the school. `access` says how the caller reaches each course (OPEN, ENROL, AWAITING_PAYMENT, PAYMENT_SUBMITTED, APPROVED, REJECTED, REVOKED, VIEW, STAFF); a student also gets `progress` and, once completed, `certificateId`. `pricePaise` is a Premium Pro course's fee (₹100 = 10000); while the fee is due, `payment` says how to pay it."},
	"POST /v1/schools/{school_id}/learning/courses": {Tag: "Learning", Summary: "Make a course", Req: learning.CourseRequest{}, Resp: learning.Course{}, Status: 201,
		Desc: "A draft course, always free: GENERAL (no standard) or SYLLABUS (gradeLevel). The principal makes either for any standard; a class teacher SYLLABUS courses only for the standard of their own division. PREMIUM and PREMIUM_PRO come from the platform only (403 here); `pricePaise` is refused. Publish it (status PUBLISHED) once a video is ready."},
	"GET /v1/schools/{school_id}/learning/courses/{course_id}": {Tag: "Learning", Summary: "One course with its lessons", Resp: learning.Course{},
		Desc: "404 for a course of another school or standard, or a draft the caller did not make. Each lesson says whether the caller can play it; a student's lessons carry their position and completion."},
	"PUT /v1/schools/{school_id}/learning/courses/{course_id}": {Tag: "Learning", Summary: "Change a course", Req: learning.CourseRequest{}, Resp: learning.Course{},
		Desc: "Title, description, subject, status (DRAFT, PUBLISHED, ARCHIVED). The principal, or the class teacher who made it while still class teacher of that standard. The kind and standard never change. A platform course is the admin's."},
	"POST /v1/schools/{school_id}/learning/courses/{course_id}/videos": {Tag: "Learning", Summary: "Add a lesson", Req: learning.VideoRequest{}, Resp: learning.Lesson{}, Status: 201,
		Desc: "Title (3 to 200), description, position, length. Either a YouTube link (`youtubeUrl`, https; not for PREMIUM or PREMIUM_PRO, since anyone with a link can watch) or upload the file next with PUT .../videos/{video_id}/file."},
	"PUT /v1/schools/{school_id}/learning/videos/{video_id}": {Tag: "Learning", Summary: "Change a lesson", Req: learning.VideoRequest{}, Resp: learning.Lesson{},
		Desc: "Text, order or length, by whoever manages the course."},
	"DELETE /v1/schools/{school_id}/learning/videos/{video_id}": {Tag: "Learning", Summary: "Delete a lesson", Status: 204,
		Desc: "Deletes the file and progress too. 409 for the last ready video of a published course."},
	"PUT /v1/schools/{school_id}/learning/videos/{video_id}/file": {Tag: "Learning", Summary: "Upload a lesson's video", ReqContent: "video/mp4", Resp: learning.Lesson{},
		Desc: "The raw MP4 or WebM as the body (checked by its bytes: 415 otherwise; 413 above LEARNING_MAX_VIDEO_MB, default 500). Stored on the server under a server-chosen name, never at a public URL. Replaces an earlier file."},
	"POST /v1/schools/{school_id}/learning/videos/{video_id}/play": {Tag: "Learning", Summary: "Get a link to play a lesson", Resp: learning.Play{},
		Desc: "For a caller who may watch: an uploaded video gets a link signed for this user and video, valid two hours, re-checked on every request; a YouTube lesson gets its privacy-enhanced embed URL. 403 for a PREMIUM course while the school has no Premium package. A PREMIUM_PRO video is played through POST /v1/learning/pro/videos/{video_id}/play (404 here). A file kept in S3 (MEDIA_S3_URL set) is served by a redirect to a five-minute signed S3 address after the same checks."},
	"POST /v1/schools/{school_id}/learning/videos/{video_id}/progress": {Tag: "Learning", Summary: "Save how far I watched", Req: learning.ProgressRequest{}, Resp: model.LearningProgress{},
		Desc: "Students only, on a video they may play (PREMIUM_PRO: POST /v1/learning/pro/videos/{video_id}/progress; 404 here). Complete when played to the end: 95 per cent of the length (`completed` counts only for a lesson of unknown length, such as YouTube); completion stays when rewatching. When the last lesson of a course is completed, a certificate is issued at once and the student and parents are told."},
	"GET /v1/schools/{school_id}/learning/enrolments": {Tag: "Learning", Summary: "Former paid course enrolments (history)", Resp: []learning.Enrolment{},
		Query: []string{"status:REQUESTED, APPROVED, PAYMENT_DUE (approved, fee unpaid), PAID, REJECTED or REVOKED"},
		Desc:  "The enrolments and fees of the school's former paid courses, kept as history (schools no longer make paid courses; Premium Pro enrolments are never here). The principal, the accountant and the admin see all; a teacher those of the divisions they are class teacher of; a student their own; a parent their children's."},
	"GET /v1/schools/{school_id}/students/{student_id}/certificates": {Tag: "Learning", Summary: "A student's course certificates", Resp: []learning.Certificate{},
		Desc: "Issued automatically when every lesson of a course is watched to the end: the student's name, the course and the date, kept as they were. For the student, their parents, the teachers of their division, the principal and the admin; Premium Pro certificates are left out for the school's staff."},
	"GET /v1/schools/{school_id}/learning/certificates/{certificate_id}/pdf": {Tag: "Learning", Summary: "Download a course certificate", Content: "application/pdf",
		Desc: "The certificate as an A4 PDF, for whoever may see the student (anyone else: 404). A Premium Pro certificate only for the student, their parents and the admin (404 for the school's staff)."},
	"GET /v1/schools/{school_id}/students/{student_id}/learning": {Tag: "Learning", Summary: "A student's courses and progress", Resp: []learning.Course{},
		Desc: "The courses as the student sees them, with progress. For the student, their parents, the teachers of their division, the principal and the admin; Premium Pro courses are left out for the school's staff."},
	"GET /v1/learning/courses": {Tag: "Learning", Summary: "Courses for every school", Resp: []learning.Course{},
		Desc: "The platform admin's courses: GENERAL (first aid, fire safety) shown to every student and staff member of every school once published; PREMIUM for schools with an active Premium package; PREMIUM_PRO, paid by the student to the company."},
	"POST /v1/learning/courses": {Tag: "Learning", Summary: "Make a course for every school", Req: learning.CourseRequest{}, Resp: learning.Course{}, Status: 201,
		Desc: "Admin only. GENERAL, PREMIUM or PREMIUM_PRO (never SYLLABUS); `gradeLevels`: one or more standards (none: every standard; never on GENERAL), the lowest deciding who sees it; `subjectName` (2 to 60 characters, e.g. English) for the subject filter, no `subjectId` (a school's subjects are its own); a standard (gradeLevel) is optional for PREMIUM and PREMIUM_PRO. Only PREMIUM_PRO has a price: `pricePaise` required, at least 100 (₹1)."},
	"GET /v1/learning/courses/{course_id}":         {Tag: "Learning", Summary: "One course for every school", Resp: learning.Course{}},
	"PUT /v1/learning/courses/{course_id}":         {Tag: "Learning", Summary: "Change a course for every school", Req: learning.CourseRequest{}, Resp: learning.Course{}},
	"POST /v1/learning/courses/{course_id}/videos": {Tag: "Learning", Summary: "Add a lesson to a course for every school", Req: learning.VideoRequest{}, Resp: learning.Lesson{}, Status: 201},
	"PUT /v1/learning/videos/{video_id}":           {Tag: "Learning", Summary: "Change a lesson of a course for every school", Req: learning.VideoRequest{}, Resp: learning.Lesson{}},
	"DELETE /v1/learning/videos/{video_id}":        {Tag: "Learning", Summary: "Delete a lesson of a course for every school", Status: 204},
	"PUT /v1/learning/videos/{video_id}/file":      {Tag: "Learning", Summary: "Upload a lesson's video (every school)", ReqContent: "video/mp4", Resp: learning.Lesson{}},
	"POST /v1/learning/videos/{video_id}/play":     {Tag: "Learning", Summary: "Preview a lesson of a course for every school", Resp: learning.Play{}},
	"GET /v1/schools/{school_id}/premium-package": {Tag: "Learning", Summary: "The school's Premium package", Resp: learning.Package{},
		Desc: "Whether the school's students (and staff) watch the platform's PREMIUM courses free, and until which day (the last day included; it switches itself off after it). The admin and the school's principal."},
	"PUT /v1/schools/{school_id}/premium-package": {Tag: "Learning", Summary: "Switch the Premium package on or off", Req: learning.PackageRequest{}, Resp: learning.Package{},
		Desc: "Admin only. `until` YYYY-MM-DD, today to 5 years ahead, switches it on until that day; no `until` switches it off. Audited in the school's trail as PREMIUM_PACKAGE_SET."},
	"GET /v1/learning/premium-packages": {Tag: "Learning", Summary: "Every school's Premium package", Resp: []learning.Package{},
		Desc: "Admin only. Each school with its plans (its own prices or the price list's) and, when it has its own prices, the reason."},
	"GET /v1/learning/premium-package-prices": {Tag: "Learning", Summary: "The Premium package price list", Resp: learning.PriceList{},
		Desc: "Admin only. The price of 1, 2 and 3 years for every school without its own prices; by default Rs. 20,000, 40,000 and 50,000."},
	"PUT /v1/learning/premium-package-prices": {Tag: "Learning", Summary: "Set the Premium package price list", Req: learning.PriceListRequest{}, Resp: learning.PriceList{},
		Desc: "Admin only. All three prices in paise, Rs. 1 up to Rs. 10 lakh a year of the plan. Orders already placed keep their amount. Audited as PREMIUM_PACKAGE_PRICE_LIST_SET."},
	"PUT /v1/schools/{school_id}/premium-package/prices": {Tag: "Learning", Summary: "Give a school its own Premium package prices", Req: learning.SchoolPriceRequest{}, Resp: learning.Package{},
		Desc: "Admin only: a concession (for example for a government school). A missing price is the price list's; no price at all removes the school's own prices. `reason` is required when any is set and only the admin sees it; the principal sees the price and the list price. Orders already placed keep their amount. Audited in the school's trail."},
	"GET /v1/schools/{school_id}/premium-package/orders": {Tag: "Learning", Summary: "The school's Premium package orders", Resp: []learning.PackageOrderView{},
		Desc: "The principal (or the admin), newest first."},
	"POST /v1/schools/{school_id}/premium-package/orders": {Tag: "Learning", Summary: "Order the Premium package", Req: learning.PackageOrderRequest{}, Resp: learning.PackageOrderView{}, Status: 201,
		Desc: "The principal (or the admin). `years` is 1, 2 or 3; the amount is the school's price of that plan now, fixed. 409 while another order waits for payment or approval, or when the package would run more than 5 years ahead. The answer carries how to pay (`payment`)."},
	"POST /v1/schools/{school_id}/premium-package/orders/{order_id}/payment": {Tag: "Learning", Summary: "Give the payment reference of a Premium package order", Req: learning.ProPaymentRequest{}, Resp: learning.PackageOrderView{},
		Desc: "The principal (or the admin), once, while AWAITING_PAYMENT. `reference` is the UPI transaction reference (UTR): 6 to 40 letters, digits or dashes, kept in capitals; 409 when it was already given for any payment (a package order or a Premium Pro enrolment). With the demo gateway it may be empty. 409 PAYMENT_NOT_SET_UP when no UPI ID is set. The order goes to the platform admin to approve."},
	"POST /v1/schools/{school_id}/premium-package/orders/{order_id}/cancel": {Tag: "Learning", Summary: "Cancel a Premium package order", Resp: learning.PackageOrderView{},
		Desc: "The principal (or the admin), only before paying (409 after: the platform admin decides then)."},
	"GET /v1/learning/premium-package-orders": {Tag: "Learning", Summary: "Every school's Premium package orders", Resp: []learning.PackageOrderView{},
		Query: []string{"status:AWAITING_PAYMENT, PAYMENT_SUBMITTED, APPROVED, REJECTED or CANCELLED"},
		Desc:  "Admin only, newest first, with the school's name."},
	"POST /v1/learning/premium-package-orders/{order_id}/approve": {Tag: "Learning", Summary: "Approve a Premium package order", Req: learning.ProDecideRequest{}, Resp: learning.PackageOrderView{},
		Desc: "Admin only, once the payment reference is given (409 otherwise): check the money arrived first. The school's package runs from today, or from the day after its current end while it is on, for the years ordered; it ends by itself after the last day. The principals are told in the app; the school's trail records it."},
	"POST /v1/learning/premium-package-orders/{order_id}/reject": {Tag: "Learning", Summary: "Refuse a Premium package order", Req: learning.ProDecideRequest{}, Resp: learning.PackageOrderView{},
		Desc: "Admin only, while waiting for payment or approval. `reason` is required and shown to the principal (for example: payment not received)."},
	"POST /v1/learning/pro/courses/{course_id}/enrolments": {Tag: "Learning", Summary: "Enrol in a Premium Pro course", Req: learning.ProEnrolRequest{}, Resp: learning.ProEnrolmentView{}, Status: 201,
		Desc: "A student, in a published PREMIUM_PRO course they can see (404 otherwise). The fee is fixed now at the course's price; `payment` says how to pay it (the company's UPI ID, a upi:// link). 409 when already enrolled; enrolling again after a refusal or withdrawal starts over. The school never sees it: no school in the path, audited in the platform's trail only (PRO_ENROLLED)."},
	"GET /v1/learning/pro/my-enrolments": {Tag: "Learning", Summary: "My Premium Pro enrolments", Resp: []learning.ProEnrolmentView{},
		Desc: "The student's own, or a parent's children's."},
	"POST /v1/learning/pro/enrolments/{enrolment_id}/payment": {Tag: "Learning", Summary: "Say the Premium Pro fee is paid", Req: learning.ProPaymentRequest{}, Resp: learning.ProEnrolmentView{},
		Desc: "The student or their own parent (anyone else: 404), once, while AWAITING_PAYMENT. `reference` is the UPI transaction reference (UTR): 6 to 40 letters, digits or dashes, kept in capitals; 409 when another enrolment already gave it. With the demo gateway (LEARNING_PAYMENT_GATEWAY=demo) it may be empty: a test payment. 409 PAYMENT_NOT_SET_UP when no UPI ID is set (LEARNING_PRO_UPI_ID). The enrolment goes to the platform admin to approve."},
	"POST /v1/learning/pro/videos/{video_id}/play": {Tag: "Learning", Summary: "Get a link to play a Premium Pro lesson", Resp: learning.Play{},
		Desc: "A student with an approved enrolment in the video's course (403 otherwise; 404 for a video that is not Premium Pro). As the school's play route otherwise."},
	"POST /v1/learning/pro/videos/{video_id}/progress": {Tag: "Learning", Summary: "Save how far I watched a Premium Pro lesson", Req: learning.ProgressRequest{}, Resp: model.LearningProgress{},
		Desc: "As the school's progress route, for a Premium Pro video."},
	"GET /v1/learning/pro-enrolments": {Tag: "Learning", Summary: "Premium Pro enrolments of every school", Resp: []learning.ProEnrolmentView{},
		Query: []string{"status:AWAITING_PAYMENT, PAYMENT_SUBMITTED, APPROVED, REJECTED or REVOKED"},
		Desc:  "Admin only: with the student, school and course names, the fee and the payment reference to check against the company's account."},
	"POST /v1/learning/pro-enrolments/{enrolment_id}/approve": {Tag: "Learning", Summary: "Approve a Premium Pro enrolment", Req: learning.ProDecideRequest{}, Resp: learning.ProEnrolmentView{},
		Desc: "Admin only, once the payment reference is given (409 otherwise): check the money arrived first. The course opens; the student and parents are told in the app (no email, which would sit in the school's outbox)."},
	"POST /v1/learning/pro-enrolments/{enrolment_id}/reject": {Tag: "Learning", Summary: "Refuse a Premium Pro enrolment", Req: learning.ProDecideRequest{}, Resp: learning.ProEnrolmentView{},
		Desc: "Admin only, while waiting for payment or approval. `reason` is required and shown to the student (for example: payment not received)."},
	"POST /v1/learning/pro-enrolments/{enrolment_id}/revoke": {Tag: "Learning", Summary: "Withdraw an approved Premium Pro enrolment", Req: learning.ProDecideRequest{}, Resp: learning.ProEnrolmentView{},
		Desc: "Admin only, with a reason (for example: refunded). Playback stops at once, even on a link already handed out."},
	"GET /v1/media/videos/{token}": {Tag: "Learning", Summary: "Video bytes behind a play link", Content: "video/mp4",
		Desc: "No bearer token (a <video> element cannot send one): the link from .../play names one user and one video, expires in two hours, and is bound to the browser that asked for it: .../play sets the httpOnly, SameSite=Strict `vidhya_play` cookie (sent only to this path) and the link carries a hash of it, so a link copied to another browser, device or person is 404. The right to watch (for Premium Pro: an approved enrolment) is checked again on every request. Supports Range for seeking. 404 for an expired, altered, revoked or copied link."},
	"GET /v1/schools/{school_id}/emergencies": {Tag: "Emergency button", Summary: "Emergencies", Resp: []emergency.View{},
		Query: []string{"status:ACTIVE (not closed), OPEN, ACKNOWLEDGED or CLOSED; all when left out"},
		Desc:  "The principal and the platform admin see every emergency of the school; anyone else only those they raised or were alerted about. Newest first, with who raised it and who was alerted (names and roles, and who is responding)."},
	"GET /v1/schools/{school_id}/emergencies/people": {Tag: "Emergency button", Summary: "Find people to alert", Resp: []repository.PersonRef{},
		Query: []string{"q:2 to 60 characters of a name (required)"},
		Desc:  "At most 20 people the caller may alert, by name, with their role; no contact details. Staff of the school and students; for a STUDENT, students of their own division only. Never parents, the platform admin or the caller."},
	"GET /v1/schools/{school_id}/emergencies/{emergency_id}": {Tag: "Emergency button", Summary: "One emergency", Resp: emergency.View{},
		Desc: "Only for the principal, the admin, the person who raised it and the people alerted; anyone else gets 404."},
	"POST /v1/schools/{school_id}/emergencies/{emergency_id}/acknowledge": {Tag: "Emergency button", Summary: "I am responding", Resp: emergency.View{},
		Desc: "Someone alerted (or a principal) says help is coming; the first answer turns OPEN into ACKNOWLEDGED. The admin oversees but does not respond (403). 409 once closed. Audited."},
	"POST /v1/schools/{school_id}/emergencies/{emergency_id}/people": {Tag: "Emergency button", Summary: "Alert more people", Req: emergency.PeopleRequest{}, Resp: emergency.View{},
		Desc: "The person who raised it or a principal alerts more people, by the same rules as when raising. People already alerted are not told twice. Audited."},
	"POST /v1/schools/{school_id}/emergencies/{emergency_id}/close": {Tag: "Emergency button", Summary: "Close an emergency", Req: emergency.CloseRequest{}, Resp: emergency.View{},
		Desc: "The person who raised it or a principal closes it, with an optional note (up to 400 characters). Audited."},
	"POST /v1/schools/{school_id}/complaints": {Tag: "Complaint box", Summary: "File a complaint", Req: complaint.FileRequest{}, Resp: complaint.Receipt{}, Status: 201,
		Desc: "Anyone at the school but the principal files, in confidence. A STUDENT about themself (`studentId` may be left out) or a PARENT about a linked child (not if a court order bars them). A TEACHER, ACCOUNTANT or STAFF member may name a student (`studentId`), a person of the school (`aboutUserId`: another teacher, a parent, anyone), or neither. The person it is about never sees it. `category`: PHYSICAL_ABUSE, MENTAL_ABUSE, SEXUAL_ABUSE, BULLYING, HARASSMENT, MISCONDUCT or OTHER. `aboutPrincipal` (or naming the principal) hides it from the principal: only trustees and the platform admin see it. The text is encrypted. The principal and trustees get a notice with the category only. The receipt carries help numbers (112, Childline 1098) and, if nobody can receive the complaint yet, a `notice`."},
	"GET /v1/schools/{school_id}/complaints/people": {Tag: "Complaint box", Summary: "Find whom a complaint is about", Resp: []repository.PersonRef{},
		Query: []string{"q:2 to 60 characters of a name (required)"},
		Desc:  "For filers: at most 20 active members of the school by name, with their role; no contact details. A STUDENT or PARENT chooses among the principal, teachers, accountants and staff; a TEACHER, ACCOUNTANT or STAFF member among everyone. Never the platform admin or the caller."},
	"GET /v1/schools/{school_id}/me/complaints": {Tag: "Complaint box", Summary: "Complaints I filed", Resp: []complaint.Complaint{},
		Desc: "The caller's own complaints with their status and the outcome note."},
	"GET /v1/schools/{school_id}/complaints": {Tag: "Complaint box", Summary: "The complaint box", Resp: []complaint.Complaint{},
		Query: []string{"status:OPEN, IN_PROGRESS or RESOLVED"},
		Desc:  "PRINCIPAL (complaints about the principal are left out), trustees (STAFF with `complaints.handle` for all divisions) and the platform admin (read only) see everything. Complaints about the caller are always left out. Other teachers, accountants and parents cannot. Each read is audited. `mandatoryReport` marks sexual abuse, which must go to the police without delay (POCSO s.19)."},
	"GET /v1/schools/{school_id}/complaints/summary": {Tag: "Complaint box", Summary: "The complaint box in numbers", Resp: repository.ComplaintCounts{},
		Desc: "Total, pending (open + in progress), resolved, new in the last 24 hours, by category, and when the oldest pending complaint was filed. The same numbers go to the principal and trustees every day at 08:00 IST."},
	"GET /v1/schools/{school_id}/complaints/{complaint_id}": {Tag: "Complaint box", Summary: "One complaint", Resp: complaint.Complaint{},
		Desc: "Its filer, the principal (not if it is about the principal), a trustee or the platform admin; never the person it is about. Anyone else gets 404, so its existence does not leak. Audited."},
	"POST /v1/schools/{school_id}/me/complaints/{complaint_id}/resolve": {Tag: "Complaint box", Summary: "Close my complaint", Req: complaint.ResolveRequest{}, Resp: complaint.Complaint{},
		Desc: "The person who filed a complaint marks it resolved (they are satisfied, or no longer want it pursued), with an optional note (up to 2000 characters, encrypted) that the principal and trustees read. It is then final (409 after). Anyone else gets 404, the principal and admin included: the principal resolves through the status route. The principal and trustees are told (category only)."},
	"GET /v1/schools/{school_id}/complaints/invitees": {Tag: "Complaint box", Summary: "Find people to meet", Resp: []repository.PersonRef{},
		Query: []string{"q:2 to 60 characters of a name (required)"},
		Desc:  "For the principal or a trustee setting up a meeting from a complaint: at most 20 active members of the school by name, with their role (anyone but the platform admin and the caller). No contact details. The admin only reads (403)."},
	"POST /v1/schools/{school_id}/complaints/{complaint_id}/meetings": {Tag: "Complaint box", Summary: "Set up a meeting from a complaint", Req: complaint.MeetingRequest{}, Resp: complaint.Meeting{}, Status: 201,
		Desc: "After reading a complaint, the principal (or a trustee, for a complaint about the principal) meets the people concerned: 1 to 20 members of the school (`people`, user ids; not the caller, not the admin). `startsAt` (RFC 3339, in the future, within 180 days), optional `endsAt` (default 30 minutes later, at most 4 hours), `location` (2 to 200), optional `note` for the invitees (up to 400). Each invitee is told when and where in the app and by email (complaint-box tagged), as a confidential matter: never the complaint, its category or who filed it, and the notice links to nothing. An open complaint moves to IN_PROGRESS and the filer is told. 409 once resolved. The admin reads but does not act (403). Audited against the complaint."},
	"POST /v1/schools/{school_id}/complaints/{complaint_id}/meetings/{complaint_meeting_id}/cancel": {Tag: "Complaint box", Summary: "Cancel a complaint meeting", Req: complaint.CancelMeetingRequest{}, Resp: complaint.Meeting{},
		Desc: "The principal or a trustee cancels a scheduled meeting, with an optional reason (up to 400) sent to the invitees. 409 when already cancelled; 404 for a meeting of another complaint. Audited against the complaint."},
	"POST /v1/schools/{school_id}/complaints/{complaint_id}/status": {Tag: "Complaint box", Summary: "Take up or resolve a complaint", Req: complaint.UpdateRequest{}, Resp: complaint.Complaint{},
		Desc: "IN_PROGRESS (optional `note`) or RESOLVED (a `note` of 10 to 2000 characters, shown to the filer). Resolved is final (409). The filer is told there is an update, without the text in the email."},
	"PUT /v1/schools/{school_id}/users/{user_id}/police-verification": {Tag: "People", Summary: "Record a staff member's police verification", Req: records.PoliceVerificationRequest{},
		Desc: "For principals, teachers, accountants and STAFF. An empty `verifiedOn` clears it."},
	"GET /v1/schools/{school_id}/police-verifications/missing": {Tag: "People", Summary: "Staff without police verification", Resp: []repository.StaffVerification{},
		Query: []string{"olderThanYears:Also list verifications older than this many years"}},
	"GET /v1/schools/{school_id}/admission-register": {Tag: "People", Summary: "Admission and withdrawal register", Resp: []repository.RegisterEntry{},
		Query: []string{"from:Admitted on or after (YYYY-MM-DD)", "to:Admitted on or before (YYYY-MM-DD)"},
		Desc:  "Every student ever admitted, leavers included, with date of birth and the proof seen, leaving date and TC number. The register is kept for good. Audited as a read of dates of birth."},
	"GET /v1/schools/{school_id}/fees/approvals/{year_id}": {Tag: "Fees", Summary: "Fee approval of an academic year", Resp: model.FeeApproval{},
		Desc: "404 if the year's fees have not been approved."},
	"POST /v1/schools/{school_id}/fees/approvals/{year_id}": {Tag: "Fees", Summary: "Record the fee approval and lock the year", Req: fees.ApproveRequest{}, Resp: model.FeeApproval{},
		Desc: "After the School Level Fee Regulation Committee (or the Directorate) approves the fees. From then on fee items, plans and the policy of the year cannot change (409); billing from the approved plans goes on."},
	"POST /v1/schools/{school_id}/fees/approvals/{year_id}/unlock": {Tag: "Fees", Summary: "Unlock an approved year (platform admin)", Req: fees.UnlockRequest{}, Resp: model.FeeApproval{},
		Desc: "Only for a revision the committee approved; the reason is kept and audited."},
	"GET /v1/schools/{school_id}/retention-policy": {Tag: "Data protection", Summary: "Data retention policy", Resp: model.DataRetentionPolicy{}},
	"PUT /v1/schools/{school_id}/retention-policy": {Tag: "Data protection", Summary: "Set the data retention policy", Req: model.DataRetentionPolicy{}, Resp: model.DataRetentionPolicy{}},
	"GET /v1/schools/{school_id}/analytics/trends": {Tag: "Reports", Summary: "Attendance and fee collection by month", Resp: []schoolview.MonthTrend{},
		Query: []string{"months:How many months up to this one, 1 to 12 (default 6)"}},
	"GET /v1/schools/{school_id}/analytics/dashboard":             {Tag: "Reports", Summary: "School dashboard numbers", Resp: analytics.DashboardStats{}},
	"GET /v1/schools/{school_id}/teachers/{teacher_id}/expertise": {Tag: "Departments", Summary: "A teacher's subjects (expertise)", Resp: []department.SubjectRef{}},
	"PUT /v1/schools/{school_id}/teachers/{teacher_id}/expertise": {Tag: "Departments", Summary: "Set a teacher's subjects (expertise)", Req: department.SetExpertiseRequest{}, Resp: []department.SubjectRef{},
		Desc: "Replaces the subjects the teacher may teach. Only an expert can be given a subject in a division or a timetable period (400 otherwise). " +
			"A subject the teacher still teaches somewhere, or whose department they head, cannot be removed until that changes (409). Audited."},
	"PUT /v1/schools/{school_id}/subjects/{subject_id}/hod": {Tag: "Departments", Summary: "Appoint the head of department", Req: department.SetHODRequest{}, Resp: department.Department{},
		Desc: "Appoints an active teacher expert in the subject as its head of department (HOD); an empty teacherId removes the head. " +
			"An HOD keeps every teacher's access and gains, for this department only, its teachers, their attendance and their leave. Audited."},
	"GET /v1/schools/{school_id}/departments": {Tag: "Departments", Summary: "Departments with their heads and teachers", Resp: []department.Department{},
		Desc: "Each subject with its head and its teachers (the subject's experts; a teacher expert in two subjects is in both). ADMIN and PRINCIPAL see every department; a teacher only the departments they head (none otherwise)."},
	"GET /v1/schools/{school_id}/departments/{subject_id}/teacher-attendance": {Tag: "Departments", Summary: "The department's teacher attendance", Resp: []model.TeacherAttendance{},
		Query: []string{"from:First day, YYYY-MM-DD (default: the 1st of this month)", "to:Last day, YYYY-MM-DD (default: today)"},
		Desc:  "For the head of the department (or ADMIN, PRINCIPAL). Only the department's teachers."},
	"POST /v1/schools/{school_id}/departments/{subject_id}/teacher-attendance": {Tag: "Departments", Summary: "Mark a department teacher's attendance", Req: operations.TeacherAttendanceRequest{}, Resp: model.TeacherAttendance{}, Status: 201,
		Desc: "For the head of the department (or ADMIN, PRINCIPAL), for a teacher of the department only. An HOD never marks their own attendance."},
	"GET /v1/schools/{school_id}/departments/{subject_id}/leave-requests": {Tag: "Departments", Summary: "The department's teachers' leave", Resp: []model.LeaveRequest{}, Paged: true,
		Query: []string{"status:PENDING, APPROVED or REJECTED"}, Desc: "For the head of the department (or ADMIN, PRINCIPAL). Only the department's teachers, newest first."},
	"POST /v1/schools/{school_id}/departments/{subject_id}/leave-requests/{leave_id}/review": {Tag: "Departments", Summary: "Approve or reject a department teacher's leave", Req: operations.ReviewLeaveRequest{}, Resp: model.LeaveRequest{},
		Desc: "For the head of the department (or ADMIN, PRINCIPAL), for a teacher of the department only. An HOD's own leave goes to the principal."},
	"GET /v1/schools/{school_id}/analytics/insights": {Tag: "Reports", Summary: "School charts: students, gender, staff, attendance", Resp: orgchart.Insights{},
		Desc: "The numbers behind the charts screen, for the current academic year: students by gender, by standard and by division (boys, girls, other or not recorded); " +
			"staff by kind; today's attendance of students and teachers; the attendance rate of each of the last 30 days and of each division. Aggregates only: nothing names a child."},
	"GET /v1/schools/{school_id}/org-chart": {Tag: "Reports", Summary: "Organisation chart", Resp: orgchart.Chart{},
		Desc: "The principal, vice principals, teachers (with the divisions they are class teacher of and the subjects they teach), accountants and staff (with their custom roles), " +
			"and the class-wise chart: each division of the current year with its class teacher, subject teachers and head count by gender. Names and designations only, never contact details. " +
			"A vice principal is a teacher with a title: the designation grants nothing. STAFF holding `staff.directory` get the teacher list only with `teachers.directory`, what teachers teach only with `teachers.workload`, and the divisions only with `reports.read`."},
	"GET /v1/schools/{school_id}/audit-logs": {Tag: "Reports", Summary: "Audit log", Resp: []model.AuditLog{}, Paged: true,
		Desc: "ADMIN and PRINCIPAL only. Every change by any role, refused attempts, sign-ins, and reads of sensitive student data " +
			"(action `SENSITIVE_READ`: one row per request, `details` lists the fields and the students). Newest first.",
		Query: []string{"action:e.g. SENSITIVE_READ, API_POST, CUSTOM_ROLE_ASSIGNED", "actorId:Only this person's actions",
			"actorRole:Only this role (TEACHER, PRINCIPAL, ...)", "studentId:Rows about this student, including list reads that returned them",
			"from:From this day (YYYY-MM-DD)", "to:Up to and including this day (YYYY-MM-DD)"}},
	"GET /v1/schools/{school_id}/audit-logs/verify": {Tag: "Reports", Summary: "Check the audit log has not been changed", Resp: audit.VerifyResult{},
		Desc: "Every finished UTC day is sealed with a SHA-256 hash chained to the day before. This recomputes each sealed day and the chain; `problems` names any day whose rows were changed, added or deleted."},
	"GET /v1/schools/{school_id}/settings": {Tag: "Settings", Summary: "School settings and module switches", Resp: model.SchoolSettings{},
		Desc: "Defaults when the school has saved none: every module on, 75% minimum attendance, an alert after 3 absent days in a row."},
	"PUT /v1/schools/{school_id}/settings": {Tag: "Settings", Summary: "Change school settings", Req: settings.UpdateRequest{}, Resp: model.SchoolSettings{},
		Desc: "Only the fields sent are changed. While a module is in `disabledModules` its routes answer 403 to everyone but the platform admin. Other server instances pick up a change within 30 seconds."},
	"GET /v1/schools/{school_id}/alerts": {Tag: "Reports", Summary: "What needs the principal's attention today", Resp: monitoring.SchoolAlerts{},
		Query: []string{"date:Day to report on, YYYY-MM-DD (default today)"},
		Desc:  "Classes with no attendance marked (school days only), students absent several school days in a row, students below the minimum attendance this academic year, exams held 7 to 60 days ago with marks missing or unpublished, overdue fees and failed emails of the last 7 days. Sections of switched-off modules are empty. Each list holds at most 200 entries; `counts` gives the totals."},
	"GET /v1/platform/health": {Tag: "System", Summary: "Platform health across all schools", Resp: monitoring.PlatformHealth{},
		Desc: "`status` is `degraded` when an email has waited more than 30 minutes or any email failed in the last 24 hours; `problems` says why."},
}

// requiredFields lists request fields the server rejects when missing. It
// is kept with the docs rather than guessed from struct tags.
var requiredFields = map[reflect.Type][]string{
	reflect.TypeOf(auth.LoginRequest{}):                   {"email", "password"},
	reflect.TypeOf(exam.RemarkRequest{}):                  {"remark"},
	reflect.TypeOf(fees.PolicyRequest{}):                  {"dueDay", "lateFeeType", "partialPaymentAllowed", "paymentModes", "receiptPrefix"},
	reflect.TypeOf(fees.CreatePlanRequest{}):              {"academicYearId", "feeItemId", "amount", "frequency", "classIds"},
	reflect.TypeOf(fees.ConcessionTypeRequest{}):          {"code", "name", "percent"},
	reflect.TypeOf(fees.GrantConcessionRequest{}):         {"concessionTypeId"},
	reflect.TypeOf(fees.CollectRequest{}):                 {"amount"},
	reflect.TypeOf(fees.ReverseRequest{}):                 {"reason"},
	reflect.TypeOf(fees.WaiveRequest{}):                   {"reason"},
	reflect.TypeOf(auth.MFAVerifyRequest{}):               {"mfaToken"},
	reflect.TypeOf(auth.RefreshRequest{}):                 {"refreshToken"},
	reflect.TypeOf(auth.PasswordResetRequestRequest{}):    {"email"},
	reflect.TypeOf(auth.PasswordResetConfirmRequest{}):    {"token", "newPassword"},
	reflect.TypeOf(auth.ChangePasswordRequest{}):          {"currentPassword", "newPassword"},
	reflect.TypeOf(auth.MFACodeRequest{}):                 {"code"},
	reflect.TypeOf(auth.MFADisableRequest{}):              {"password", "code"},
	reflect.TypeOf(auth.MFARecoveryCodesRequest{}):        {"password", "code"},
	reflect.TypeOf(onboarding.Request{}):                  {"school", "principal"},
	reflect.TypeOf(onboarding.PersonRequest{}):            {"firstName", "lastName", "email", "phone"},
	reflect.TypeOf(onboarding.TeacherRequest{}):           {"firstName", "lastName", "email", "phone", "employeeNumber"},
	reflect.TypeOf(school.CreateRequest{}):                {"name", "code"},
	reflect.TypeOf(principal.CreateRequest{}):             {"firstName", "lastName", "email", "phone"},
	reflect.TypeOf(parent.CreateRequest{}):                {"firstName", "lastName", "email", "phone"},
	reflect.TypeOf(teacher.CreateRequest{}):               {"firstName", "lastName", "email", "phone", "employeeNumber"},
	reflect.TypeOf(student.CreateRequest{}):               {"firstName", "lastName", "email", "phone", "admissionNumber"},
	reflect.TypeOf(academic.CreateClassRequest{}):         {"name", "academicYear"},
	reflect.TypeOf(academic.CreateSubjectRequest{}):       {"name"},
	reflect.TypeOf(academic.AssignSubjectRequest{}):       {"subjectId"},
	reflect.TypeOf(attendance.MarkRequest{}):              {"studentId", "classId", "date", "status"},
	reflect.TypeOf(attendance.BulkMarkRequest{}):          {"classId"},
	reflect.TypeOf(exam.CreateExamRequest{}):              {"name", "classId", "subjectId", "examType", "examDate", "maxMarks"},
	reflect.TypeOf(exam.RecordMarksRequest{}):             {"studentId", "marksObtained"},
	reflect.TypeOf(exam.BulkRecordMarksRequest{}):         {"results"},
	reflect.TypeOf(calendar.CreateYearRequest{}):          {"name", "startDate", "endDate"},
	reflect.TypeOf(calendar.CreateTermRequest{}):          {"name", "startDate", "endDate"},
	reflect.TypeOf(calendar.CreateHolidayRequest{}):       {"date", "name"},
	reflect.TypeOf(operations.TimetableSlotRequest{}):     {"classId", "subjectId"},
	reflect.TypeOf(operations.HomeworkRequest{}):          {"classId", "subjectId", "title", "dueDate"},
	reflect.TypeOf(operations.LeaveRequestPayload{}):      {"userId", "userType"},
	reflect.TypeOf(operations.AnnouncementRequest{}):      {"title", "body"},
	reflect.TypeOf(operations.TeacherAttendanceRequest{}): {"teacherUserId"},
	reflect.TypeOf(operations.PromotionRequest{}):         {"studentUserId"},
	reflect.TypeOf(operations.BulkPromotionRequest{}):     {"fromClassId"},
	reflect.TypeOf(fees.CreateFeeItemRequest{}):           {"name", "amount"},
	reflect.TypeOf(fees.AssignStudentFeeRequest{}):        {"studentUserId", "feeItemId"},
	reflect.TypeOf(fees.RecordPaymentRequest{}):           {"amount"},
	reflect.TypeOf(compliance.ConsentRequest{}):           {"studentUserId", "consentType"},
	reflect.TypeOf(grading.CreateBandRequest{}):           {"grade"},
	reflect.TypeOf(people.ChangeRequest{}):                {"field", "newValue"},
	reflect.TypeOf(complaint.FileRequest{}):               {"category", "description"},
}

var enumValues = map[reflect.Type][]string{
	reflect.TypeOf(model.Role("")):                    {"ADMIN", "PRINCIPAL", "TEACHER", "STUDENT", "PARENT", "ACCOUNTANT"},
	reflect.TypeOf(model.ExamType("")):                {"UNIT_TEST", "MID_TERM", "FINAL", "QUIZ"},
	reflect.TypeOf(model.AttendanceStatus("")):        {"PRESENT", "ABSENT", "LATE", "HALF_DAY", "LEAVE"},
	reflect.TypeOf(model.LeaveStatus("")):             {"PENDING", "APPROVED", "REJECTED"},
	reflect.TypeOf(model.TeacherAttendanceStatus("")): {"PRESENT", "ABSENT", "LATE", "HALF_DAY", "LEAVE"},
}

// fieldEnums lists the allowed values of plain-string request fields, by
// request type and JSON field. The values come from the same Go lists the
// services validate against, so the spec cannot drift from the server.
// unreadCountDoc documents GET .../me/notifications/unread-count.
type unreadCountDoc struct {
	Unread int64 `json:"unread"`
}

var fieldEnums = map[reflect.Type]map[string][]string{
	reflect.TypeOf(people.ChangeRequest{}):            {"field": model.ProfileChangeFields},
	reflect.TypeOf(complaint.FileRequest{}):           {"category": model.ComplaintCategories},
	reflect.TypeOf(complaint.UpdateRequest{}):         {"status": {model.ComplaintOpen, model.ComplaintInProgress, model.ComplaintResolved}},
	reflect.TypeOf(familyconcern.RaiseRequest{}):      {"topic": model.FamilyConcernTopics},
	reflect.TypeOf(fees.CollectRequest{}):             {"mode": fees.CounterModes},
	reflect.TypeOf(teacher.CreateRequest{}):           {"designation": model.Designations},
	reflect.TypeOf(teacher.UpdateRequest{}):           {"designation": model.Designations},
	reflect.TypeOf(fees.CreatePlanRequest{}):          {"frequency": model.FeeFrequencies},
	reflect.TypeOf(attendance.BulkEntry{}):            {"status": enumValues[reflect.TypeOf(model.AttendanceStatus(""))]},
	reflect.TypeOf(attendance.MarkRequest{}):          {"status": enumValues[reflect.TypeOf(model.AttendanceStatus(""))]},
	reflect.TypeOf(privacy.SubmitRequest{}):           {"requestType": model.DataRequestTypes},
	reflect.TypeOf(privacy.UpdateRequestStatus{}):     {"status": {model.DataRequestOpen, model.DataRequestInProgress, model.DataRequestResolved, model.DataRequestRejected}},
	reflect.TypeOf(privacy.IncidentRequest{}):         {"severity": {model.SeverityLow, model.SeverityMedium, model.SeverityHigh, model.SeverityCritical}},
	reflect.TypeOf(privacy.UpdateIncidentRequest{}):   {"severity": {model.SeverityLow, model.SeverityMedium, model.SeverityHigh, model.SeverityCritical}, "status": {model.IncidentOpen, model.IncidentContained, model.IncidentClosed}},
	reflect.TypeOf(meeting.CreateRequest{}):           {"mode": {model.MeetingInPerson, model.MeetingOnline, model.MeetingPhone}},
	reflect.TypeOf(meeting.UpdateRequest{}):           {"mode": {model.MeetingInPerson, model.MeetingOnline, model.MeetingPhone}},
	reflect.TypeOf(meeting.RespondRequest{}):          {"response": {model.InviteAccepted, model.InviteDeclined}},
	reflect.TypeOf(activity.ActivityRequest{}):        {"category": model.ActivityCategories},
	reflect.TypeOf(activity.UpdateActivityRequest{}):  {"category": model.ActivityCategories},
	reflect.TypeOf(compliance.ConsentRequest{}):       {"consentType": compliance.ConsentTypes},
	reflect.TypeOf(compliance.ParentConsentRequest{}): {"consentType": compliance.ConsentTypes},
	reflect.TypeOf(operations.ReviewLeaveRequest{}):   {"status": {"APPROVED", "REJECTED"}},
	reflect.TypeOf(sensitive.Update{}):                {"category": model.SocialCategories},
}

// ------------------------------------------------------------ generator ---

type schemaGen struct {
	components map[string]interface{}
}

func (g *schemaGen) name(t reflect.Type) string {
	pkg := t.PkgPath()
	pkg = pkg[strings.LastIndex(pkg, "/")+1:]
	n := t.Name()
	if pkg == "web" {
		return strings.ToUpper(n[:1]) + n[1:]
	}
	return strings.ToUpper(pkg[:1]) + pkg[1:] + n
}

func (g *schemaGen) schema(t reflect.Type) map[string]interface{} {
	for t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	if vals, ok := enumValues[t]; ok {
		return map[string]interface{}{"type": "string", "enum": vals}
	}
	if t == reflect.TypeOf(time.Time{}) {
		return map[string]interface{}{"type": "string", "format": "date-time"}
	}
	switch t.Kind() {
	case reflect.String:
		return map[string]interface{}{"type": "string"}
	case reflect.Bool:
		return map[string]interface{}{"type": "boolean"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return map[string]interface{}{"type": "integer"}
	case reflect.Float32, reflect.Float64:
		return map[string]interface{}{"type": "number"}
	case reflect.Slice, reflect.Array:
		return map[string]interface{}{"type": "array", "items": g.schema(t.Elem())}
	case reflect.Map:
		return map[string]interface{}{"type": "object", "additionalProperties": g.schema(t.Elem())}
	case reflect.Interface:
		return map[string]interface{}{}
	case reflect.Struct:
		name := g.name(t)
		if _, done := g.components[name]; !done {
			g.components[name] = nil // reserve: stops infinite recursion
			props := map[string]interface{}{}
			g.fields(t, props)
			s := map[string]interface{}{"type": "object", "properties": props}
			if req := requiredFields[t]; len(req) > 0 {
				s["required"] = req
			}
			g.components[name] = s
		}
		return map[string]interface{}{"$ref": "#/components/schemas/" + name}
	}
	return map[string]interface{}{}
}

func (g *schemaGen) fields(t reflect.Type, props map[string]interface{}) {
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		tag := f.Tag.Get("json")
		name := strings.Split(tag, ",")[0]
		if name == "-" {
			continue
		}
		if f.Anonymous && name == "" {
			ft := f.Type
			for ft.Kind() == reflect.Ptr {
				ft = ft.Elem()
			}
			if ft.Kind() == reflect.Struct {
				g.fields(ft, props)
				continue
			}
		}
		if name == "" {
			name = f.Name
		}
		if vals, ok := fieldEnums[t][name]; ok {
			s := map[string]interface{}{"type": "string", "enum": vals}
			if f.Type.Kind() == reflect.Slice {
				s = map[string]interface{}{"type": "array", "items": s}
			}
			props[name] = s
			continue
		}
		props[name] = g.schema(f.Type)
	}
}

var reBraces = strings.NewReplacer("{", "", "}", "")

func roleText(roles string) string {
	return strings.ReplaceAll(roles, ",", ", ")
}

func generateOpenAPI(t *testing.T) []byte {
	t.Helper()
	routes := routesOf(t)
	g := &schemaGen{components: map[string]interface{}{}}
	paths := map[string]map[string]interface{}{}
	errResp := func(desc string) map[string]interface{} {
		return map[string]interface{}{"description": desc, "content": map[string]interface{}{
			"application/json": map[string]interface{}{"schema": map[string]interface{}{"$ref": "#/components/schemas/Error"}}}}
	}
	for _, key := range routes {
		op, ok := apiDocs[key]
		require.True(t, ok, "route %s has no apiDocs entry", key)
		parts := strings.SplitN(key, " ", 2)
		method, path := strings.ToLower(parts[0]), parts[1]
		o := map[string]interface{}{
			"tags":        []string{op.Tag},
			"summary":     op.Summary,
			"operationId": operationID(parts[0], path),
		}
		desc := op.Desc
		if publicRoutes[key] {
			o["security"] = []interface{}{}
		} else {
			roles := expectedRBAC[key]
			require.NotEmpty(t, roles, "route %s has no expectedRBAC entry", key)
			o["x-roles"] = strings.Split(roles, ",")
			desc = strings.TrimSpace("**Roles:** " + roleText(roles) + ".\n\n" + desc)
			if perm, ok := routePermissions[parts[0]+" "+prefix+path]; ok && perm != "" {
				o["x-staff-permission"] = string(perm)
				desc += "\n\nSTAFF callers need the `" + string(perm) + "` custom-role permission, and reach only the divisions it is assigned for."
			}
		}
		if desc != "" {
			o["description"] = desc
		}
		var params []interface{}
		for _, m := range pathVar.FindAllStringSubmatch(path, -1) {
			params = append(params, map[string]interface{}{"name": m[1], "in": "path", "required": true, "schema": map[string]interface{}{"type": "string"}})
		}
		if op.Paged {
			params = append(params,
				map[string]interface{}{"name": "limit", "in": "query", "description": "Page size (default 25, max 200)", "schema": map[string]interface{}{"type": "integer"}},
				map[string]interface{}{"name": "offset", "in": "query", "description": "Rows to skip", "schema": map[string]interface{}{"type": "integer"}})
		}
		for _, q := range op.Query {
			kv := strings.SplitN(q, ":", 2)
			p := map[string]interface{}{"name": strings.TrimSuffix(kv[0], "!"), "in": "query", "description": kv[1], "schema": map[string]interface{}{"type": "string"}}
			if strings.HasSuffix(kv[0], "!") { // "name!:..." marks a required parameter
				p["required"] = true
			}
			params = append(params, p)
		}
		if len(params) > 0 {
			o["parameters"] = params
		}
		switch {
		case op.ReqContent != "":
			o["requestBody"] = map[string]interface{}{"required": true, "content": map[string]interface{}{
				op.ReqContent: map[string]interface{}{"schema": map[string]interface{}{"type": "string"}}}}
		case op.Req != nil:
			o["requestBody"] = map[string]interface{}{"required": true, "content": map[string]interface{}{
				"application/json": map[string]interface{}{"schema": g.schema(reflect.TypeOf(op.Req))}}}
		}
		status := op.Status
		if status == 0 {
			status = 200
		}
		success := map[string]interface{}{"description": http.StatusText(status)}
		switch {
		case op.Content != "":
			format := "binary"
			if op.Content == "text/csv" {
				format = ""
			}
			s := map[string]interface{}{"type": "string"}
			if format != "" {
				s["format"] = format
			}
			success["content"] = map[string]interface{}{op.Content: map[string]interface{}{"schema": s}}
		case op.Resp != nil && status != 204:
			success["content"] = map[string]interface{}{"application/json": map[string]interface{}{"schema": g.schema(reflect.TypeOf(op.Resp))}}
		}
		responses := map[string]interface{}{fmt.Sprint(status): success}
		if op.Req != nil || op.ReqContent != "" || len(op.Query) > 0 {
			responses["400"] = errResp("Invalid request")
		}
		if !publicRoutes[key] {
			responses["401"] = errResp("Missing, invalid or revoked token")
			responses["403"] = errResp("Role not allowed, or another school")
		}
		if strings.Contains(path, "{") {
			responses["404"] = errResp("Not found (also for IDs of another school)")
		}
		if strings.Contains(desc, "409") || method == "post" && status == 201 {
			responses["409"] = errResp("Conflicts with existing data")
		}
		responses["429"] = errResp("Rate limit exceeded")
		o["responses"] = responses
		if paths[path] == nil {
			paths[path] = map[string]interface{}{}
		}
		paths[path][method] = o
	}
	g.components["Error"] = map[string]interface{}{"type": "object", "properties": map[string]interface{}{
		"error": map[string]interface{}{"type": "object", "properties": map[string]interface{}{
			"code": map[string]interface{}{"type": "string", "example": "NOT_FOUND"}, "message": map[string]interface{}{"type": "string"},
		}},
		"requestId": map[string]interface{}{"type": "string", "description": "Correlation ID of the request (also in the X-Request-Id header). Quote it when reporting a problem."},
	}}

	doc := map[string]interface{}{
		"openapi": "3.0.3",
		"info": map[string]interface{}{
			"title":   "Vidhya Service API",
			"version": "1.0.0",
			"description": "Multi-school ERP API. Generated from the code by src/web/openapi_test.go; do not edit by hand.\n\n" +
				"Every route except the public ones needs `Authorization: Bearer <access token>`. Routes under " +
				"`/v1/schools/{school_id}` work only on the caller's own school (ADMIN: any school); IDs of another " +
				"school answer 404. `x-roles` lists the roles allowed; handlers narrow further (a teacher only for " +
				"classes they teach, a student only for themselves, a parent only for their children). Errors are " +
				"`{\"error\": {\"code\", \"message\"}, \"requestId\"}`.\n\n" +
				"Every response carries `X-Request-Id`, one ID per request. Send your own (up to 64 letters, digits, " +
				"`-`, `_` or `.`) to join your logs to ours; anything else is replaced. The same ID is on the server's " +
				"log lines, audit rows and emails for that request.\n\n" +
				"STAFF users hold custom roles: ADMIN defines a role from a fixed permission catalogue and assigns it " +
				"to a STAFF user for chosen divisions and a limited time. `x-staff-permission` names the permission a " +
				"route needs.",
		},
		"servers": []interface{}{
			map[string]interface{}{"url": "http://localhost:8080/vidhyaservice", "description": "Local"},
		},
		"paths": paths,
		"components": map[string]interface{}{
			"schemas": g.components,
			"securitySchemes": map[string]interface{}{
				"bearerAuth": map[string]interface{}{"type": "http", "scheme": "bearer", "bearerFormat": "JWT"},
			},
		},
		"security": []interface{}{map[string]interface{}{"bearerAuth": []string{}}},
	}
	var sb strings.Builder
	enc := yaml.NewEncoder(&sb)
	enc.SetIndent(2)
	require.NoError(t, enc.Encode(doc))
	require.NoError(t, enc.Close())
	return []byte(sb.String())
}

func operationID(method, path string) string {
	var b strings.Builder
	b.WriteString(strings.ToLower(method))
	for _, seg := range strings.Split(reBraces.Replace(path), "/") {
		for _, w := range strings.FieldsFunc(seg, func(r rune) bool { return r == '-' || r == '_' || r == '.' }) {
			if w == "v1" || w == "" {
				continue
			}
			b.WriteString(strings.ToUpper(w[:1]) + w[1:])
		}
	}
	return b.String()
}

// routesOf returns "METHOD /path" for every route, without the URL prefix.
func routesOf(t *testing.T) []string {
	t.Helper()
	e := newTestEnv(t, nil)
	router, ok := e.h.(*mux.Router)
	require.True(t, ok)
	var out []string
	require.NoError(t, router.Walk(func(route *mux.Route, _ *mux.Router, _ []*mux.Route) error {
		tpl, err := route.GetPathTemplate()
		if err != nil {
			return nil
		}
		methods, err := route.GetMethods()
		if err != nil {
			return nil
		}
		for _, m := range methods {
			out = append(out, m+" "+strings.TrimPrefix(tpl, prefix))
		}
		return nil
	}))
	sort.Strings(out)
	return out
}

func TestOpenAPIDocumentsEveryRoute(t *testing.T) {
	routes := routesOf(t)
	seen := map[string]bool{}
	for _, r := range routes {
		seen[r] = true
		_, ok := apiDocs[r]
		require.True(t, ok, "add %q to apiDocs in src/web/openapi_test.go", r)
	}
	for k := range apiDocs {
		require.True(t, seen[k], "apiDocs has %q but the router does not", k)
	}
}

func TestOpenAPIFileIsUpToDate(t *testing.T) {
	got := generateOpenAPI(t)
	if os.Getenv("UPDATE_OPENAPI") != "" {
		require.NoError(t, os.WriteFile(openAPIPath, got, 0o600))
		return
	}
	want, err := os.ReadFile(openAPIPath)
	require.NoError(t, err)
	require.Equal(t, string(want), string(got),
		"docs/api/openapi.yaml is out of date: run UPDATE_OPENAPI=1 go test ./src/web -run TestOpenAPIFileIsUpToDate")
}

// The generated document is valid YAML with the shape OpenAPI tools expect.
func TestOpenAPIIsWellFormed(t *testing.T) {
	var doc struct {
		OpenAPI string                                       `yaml:"openapi"`
		Paths   map[string]map[string]map[string]interface{} `yaml:"paths"`
	}
	require.NoError(t, yaml.Unmarshal(generateOpenAPI(t), &doc))
	require.Equal(t, "3.0.3", doc.OpenAPI)
	ops := 0
	ids := map[string]bool{}
	for p, methods := range doc.Paths {
		for m, op := range methods {
			ops++
			id, _ := op["operationId"].(string)
			require.NotEmpty(t, id, "%s %s", m, p)
			require.False(t, ids[id], "duplicate operationId %s", id)
			ids[id] = true
			require.NotEmpty(t, op["responses"], "%s %s", m, p)
		}
	}
	require.Equal(t, len(apiDocs), ops)
}

// The spec's attendance statuses are the ones the server accepts, so every
// form built from the spec offers each of them (LEAVE was once missing from
// the one-student form).
func TestAttendanceStatusEnumMatchesModel(t *testing.T) {
	spec := enumValues[reflect.TypeOf(model.AttendanceStatus(""))]
	for _, s := range spec {
		require.True(t, model.AttendanceStatus(s).IsValid(), s)
	}
	for _, s := range []model.AttendanceStatus{model.AttendancePresent, model.AttendanceAbsent, model.AttendanceLate, model.AttendanceHalfDay, model.AttendanceLeave} {
		require.Contains(t, spec, string(s))
	}
}
