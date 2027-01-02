package web

import (
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/mux"

	"vidhya-service/src/app"
	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/platform/metrics"
	"vidhya-service/src/requestid"
	"vidhya-service/src/util"
)

// staff is the set of roles that can manage a school's academic/RBAC data.
var staff = []model.Role{model.RoleAdmin, model.RolePrincipal}

// staffAndTeachers additionally includes teachers.
var staffAndTeachers = []model.Role{model.RoleAdmin, model.RolePrincipal, model.RoleTeacher}

// staffTeachersAndParents excludes students (e.g. a parent's list of children).
var staffTeachersAndParents = []model.Role{model.RoleAdmin, model.RolePrincipal, model.RoleTeacher, model.RoleParent}

// anyRole includes every role for read endpoints with handler-level narrowing.
var anyRole = []model.Role{model.RoleAdmin, model.RolePrincipal, model.RoleTeacher, model.RoleStudent, model.RoleParent}

// allRoles is anyRole plus ACCOUNTANT: sign-in, profile and school-wide
// notices that every signed-in user of a school may use.
var allRoles = []model.Role{model.RoleAdmin, model.RolePrincipal, model.RoleTeacher, model.RoleStudent, model.RoleParent, model.RoleAccountant}

// staffTeachersAndAccountant may read class and student lists.
var staffTeachersAndAccountant = []model.Role{model.RoleAdmin, model.RolePrincipal, model.RoleTeacher, model.RoleAccountant}

// staffAndAccountant may collect fees and read fee reports.
var staffAndAccountant = []model.Role{model.RoleAdmin, model.RolePrincipal, model.RoleAccountant}

// activityEditors may edit an activity, record results and complete it; the
// service allows TEACHER and STAFF only for activities they are in charge of.
var activityEditors = []model.Role{model.RoleAdmin, model.RolePrincipal, model.RoleTeacher, model.RoleStaff}

// activityRegistrants may register a student: students themselves, parents
// for their children, the principal and in-charges for anyone.
var activityRegistrants = []model.Role{model.RoleAdmin, model.RolePrincipal, model.RoleTeacher, model.RoleStaff, model.RoleStudent, model.RoleParent}

// activityStaffReaders may see who registered (teachers and STAFF for their
// own divisions, accountants the numbers only).
var activityStaffReaders = []model.Role{model.RoleAdmin, model.RolePrincipal, model.RoleTeacher, model.RoleStaff, model.RoleAccountant}

// feeReaders may read a student's fees, payments and receipts; the handler
// narrows students and parents to their own records.
var feeReaders = allRoles

// sensitiveEditors may change a student's sensitive profile: the office
// everything, a parent of the student the medical details only.
var sensitiveEditors = []model.Role{model.RoleAdmin, model.RolePrincipal, model.RoleParent}

// consentGivers are the office and a parent of the student (the handler's
// studentScope narrows a parent to their own children): consent history and
// the full data export (DPDP s.11).
var consentGivers = []model.Role{model.RoleAdmin, model.RolePrincipal, model.RoleParent}

// concernReporters may raise a child-protection concern: every member of
// staff (a STAFF custom-role holder too, e.g. a bus attendant).
var concernReporters = withStaff(staffTeachersAndAccountant)

// adminOnly is the platform administrator role.
var adminOnly = []model.Role{model.RoleAdmin}

// concernParties take part in family concerns: parents, teachers and the
// principal (the service decides which concerns each may see).
var concernParties = []model.Role{model.RoleAdmin, model.RolePrincipal, model.RoleTeacher, model.RoleParent}

// complaintFilers file in the complaint box and follow what they filed:
// everyone at the school but the principal, who reads it (STAFF with any
// custom role in force).
// emergencyRaisers press the emergency button: students and everyone
// working at the school. emergencyReaders also include the platform admin,
// who oversees (reads) but does not raise or respond.
var emergencyRaisers = withStaff([]model.Role{model.RoleStudent, model.RoleTeacher, model.RoleAccountant, model.RolePrincipal})
var emergencyReaders = append(append([]model.Role{}, emergencyRaisers...), model.RoleAdmin)

var complaintFilers = withStaff([]model.Role{model.RoleStudent, model.RoleParent, model.RoleTeacher, model.RoleAccountant})

// complaintOverseers read the whole box: the principal and the platform
// admin (read only; the service refuses the admin's status changes).
var complaintOverseers = []model.Role{model.RoleAdmin, model.RolePrincipal}

// principalOnly acts on a complaint.
var principalOnly = []model.Role{model.RolePrincipal}

// learningReaders read syllabi and courses (each sees only what their role
// and standard allow; services/learning). courseMakers make courses: the
// principal, and class teachers for their own standard.
var learningReaders = []model.Role{model.RoleAdmin, model.RolePrincipal, model.RoleTeacher, model.RoleStudent, model.RoleParent}
var courseMakers = []model.Role{model.RolePrincipal, model.RoleTeacher}

// complaintReaders open one complaint: the overseers, or its filer.
var complaintReaders = []model.Role{model.RoleAdmin, model.RolePrincipal, model.RoleStudent, model.RoleParent, model.RoleTeacher, model.RoleAccountant}

// withStaff adds STAFF (custom-role holders) to a role list. STAFF reaches
// such a route only through the custom-role checks in StaffGrants.
func withStaff(roles []model.Role) []model.Role {
	out := append([]model.Role{}, roles...)
	return append(out, model.RoleStaff)
}

// signedIn is every role, STAFF included: self-service and notices.
var signedIn = withStaff(allRoles)

// routePermissions records the custom-role permission each STAFF-reachable
// route needs ("METHOD path" -> permission; "" = any assignment in force).
// Tests use it to prove STAFF reaches nothing else.
var routePermissions = map[string]model.Permission{}

// NewRouter builds the full HTTP routing table for Vidhya Service.
//
// RULES (enforced by tests in router_security_test.go and by
// tools/rulecheck):
//   - Only the routes in the "public" block may skip authentication.
//   - Every other route is registered through route()/bulkRoute(), which
//     always applies AuthMiddleware + RequireRoles with an explicit role list.
//   - Handlers under /v1/schools/{school_id} must call resolveSchoolID and
//     own(...) for every referenced ID.
func NewRouter(a *app.App) *mux.Router { //nolint:funlen // route table is intentionally linear and easy to scan
	cfg := a.Config
	// Mark changes are audited with the old and new mark (see marks lock).
	a.ExamService.OnMarksChanged(marksChangeAuditor(a))
	a.AttendanceService.OnChanged(attendanceChangeAuditor(a))
	router := mux.NewRouter().StrictSlash(true)
	// Order matters: the correlation ID is assigned first, so the access
	// log and a recovered panic both carry it, and AccessLog sits outside
	// RecoverMiddleware so a panic is still logged as one 500 line.
	router.Use(requestid.Middleware)
	router.Use(AccessLog)
	router.Use(RecoverMiddleware)
	router.Use(SecurityHeaders(cfg.IsProduction()))
	router.Use(metrics.Global().Wrap)
	router.Use(CORSMiddleware(cfg.Server.AllowedOrigins))
	router.Use(BodyLimitMiddleware(cfg.Server.MaxBodyBytes))
	router.Use(NewRateLimiter(cfg.Server.RateLimitPerMinute, time.Minute).Middleware(cfg.Server.TrustProxyHeaders))

	// gorilla/mux does not run router.Use middleware when no route matches
	// (404) or only the method differs (405) - which includes every browser
	// CORS preflight (OPTIONS). Give those paths the same protective stack.
	fallback := func(status int, code, msg string) http.Handler {
		return Chain(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			util.WriteJSON(w, status, util.ErrorBody(r.Context(), apperrors.AppError{Code: code, Message: msg}))
		}), requestid.Middleware, AccessLog, RecoverMiddleware, SecurityHeaders(cfg.IsProduction()), CORSMiddleware(cfg.Server.AllowedOrigins))
	}
	router.NotFoundHandler = fallback(http.StatusNotFound, "NOT_FOUND", "resource not found")
	router.MethodNotAllowedHandler = fallback(http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "method not allowed")

	api := router.PathPrefix(cfg.Server.URLPrefix).Subrouter()
	api.NotFoundHandler = router.NotFoundHandler
	api.MethodNotAllowedHandler = router.MethodNotAllowedHandler

	// Stricter limiter for credential-guessing surfaces.
	signInLimiter := NewRateLimiter(cfg.Security.AuthRateLimitPerMinute, time.Minute).Middleware(cfg.Server.TrustProxyHeaders)
	// Refresh has its own, wider limit: it carries a 256-bit single-use
	// token (nothing to guess), and a whole school behind one Wi-Fi address
	// refreshes every 15 minutes. Sharing the 20-a-minute sign-in limit
	// signed people out mid-work (a refused refresh ends the session).
	refreshLimiter := NewRateLimiter(cfg.Security.AuthRateLimitPerMinute*10, time.Minute).Middleware(cfg.Server.TrustProxyHeaders)
	authLimiter := func(h http.Handler) http.Handler {
		strict, wide := signInLimiter(h), refreshLimiter(h)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/v1/auth/refresh") {
				wide.ServeHTTP(w, r)
				return
			}
			strict.ServeHTTP(w, r)
		})
	}
	public := func(path string, h http.Handler, method string) {
		api.Handle(path, h).Methods(method)
	}
	// Every write is audited (AuditWrites); see audit_writes.go.
	audited := AuditWrites(a)
	publicAuth := func(path string, h http.Handler, method string) {
		h = audited(h)
		api.Handle(path, authLimiter(h)).Methods(method)
	}

	authed := AuthMiddleware(a.JWTIssuer, a.UserRepo)
	// gate refuses routes of a module the caller's school has switched off.
	gate := ModuleGate(a.SettingsService)
	// roleGate refuses routes whose role permission the school switched off
	// for the caller's role (role_gate.go); it never widens access.
	roleGate := RoleGate(a.RolePolicy)

	// StaffGrants(a, "") is a no-op for every role but STAFF; for STAFF it
	// loads the custom-role grants so handlers can narrow to their divisions.
	anyGrant := StaffGrants(a, "")
	noteStaff := func(path, method string, perm model.Permission, roles []model.Role) {
		for _, r := range roles {
			if r == model.RoleStaff {
				routePermissions[method+" "+cfg.Server.URLPrefix+path] = perm
			}
		}
	}
	route := func(path string, handler http.Handler, method string, roles ...model.Role) {
		noteStaff(path, method, "", roles)
		api.Handle(path, Chain(handler, authed, audited, RequireRoles(roles...), anyGrant, gate, roleGate)).Methods(method)
	}
	// permRoute opens a route to STAFF holding perm (on top of roles); the
	// handler's division checks then use the divisions perm covers.
	permRoute := func(path string, handler http.Handler, method string, perm model.Permission, roles ...model.Role) {
		roles = withStaff(roles)
		noteStaff(path, method, perm, roles)
		api.Handle(path, Chain(handler, authed, audited, RequireRoles(roles...), StaffGrants(a, perm), gate, roleGate)).Methods(method)
	}
	permBulkRoute := func(path string, handler http.Handler, method string, perm model.Permission, roles ...model.Role) {
		roles = withStaff(roles)
		noteStaff(path, method, perm, roles)
		api.Handle(path, Chain(handler, authed, audited, RequireRoles(roles...), StaffGrants(a, perm), gate, roleGate, IdempotencyMiddleware(a.IdempotencyStore))).Methods(method)
	}

	// authRoute is route() behind the stricter auth limiter, for signed-in
	// endpoints that check a password or code (guessing surfaces).
	authRoute := func(path string, handler http.Handler, method string, roles ...model.Role) {
		noteStaff(path, method, "", roles)
		api.Handle(path, Chain(handler, authLimiter, authed, audited, RequireRoles(roles...))).Methods(method)
	}

	// uploadRoute is route() for a raw file body: named so the global body
	// limit skips it; the handler caps the size itself (limitUpload).
	uploadRoute := func(path string, handler http.Handler, method string, roles ...model.Role) {
		noteStaff(path, method, "", roles)
		api.Handle(path, Chain(handler, authed, audited, RequireRoles(roles...), anyGrant, gate, roleGate)).Methods(method).Name(uploadRouteName)
	}

	bulkRoute := func(path string, handler http.Handler, method string, roles ...model.Role) {
		noteStaff(path, method, "", roles)
		api.Handle(path, Chain(handler, authed, audited, RequireRoles(roles...), gate, roleGate, IdempotencyMiddleware(a.IdempotencyStore))).Methods(method)
	}

	// ---------------------------------------------------------- public ---
	public("/health", handleHealth(a), http.MethodGet)
	public("/version", http.HandlerFunc(handleVersion), http.MethodGet)
	public("/livez", http.HandlerFunc(handleLivez), http.MethodGet)
	public("/readyz", handleReadyz(a), http.MethodGet)
	publicAuth("/v1/auth/login", handleLogin(a), http.MethodPost)
	publicAuth("/v1/auth/mfa/verify", handleMFAVerify(a), http.MethodPost)
	publicAuth("/v1/auth/refresh", handleRefresh(a), http.MethodPost)
	publicAuth("/v1/auth/password-reset/request", handlePasswordResetRequest(a), http.MethodPost)
	publicAuth("/v1/auth/password-reset/confirm", handlePasswordResetConfirm(a), http.MethodPost)

	// /metrics: METRICS_TOKEN bearer for scrapers, else ADMIN JWT.
	api.Handle("/metrics", requireMetricsAccess(cfg.Security.MetricsToken,
		Chain(handleMetrics(a), authed, audited, RequireRoles(adminOnly...)), handleMetrics(a))).Methods(http.MethodGet)

	// -------------------------------------------------------------- me ---
	route("/v1/auth/me", handleMe(a), http.MethodGet, signedIn...)
	route("/v1/auth/password/change", handleChangePassword(a), http.MethodPost, signedIn...)
	route("/v1/auth/logout", handleLogout(a), http.MethodPost, signedIn...)
	route("/v1/auth/mfa/status", handleMFAStatus(a), http.MethodGet, signedIn...)
	route("/v1/auth/mfa/setup", handleMFASetup(a), http.MethodPost, signedIn...)
	route("/v1/auth/mfa/enable", handleMFAEnable(a), http.MethodPost, signedIn...)
	route("/v1/auth/mfa/disable", handleMFADisable(a), http.MethodPost, signedIn...)
	authRoute("/v1/auth/mfa/recovery-codes", handleMFARecoveryCodes(a), http.MethodPost, signedIn...)

	// ---------------------------------------------- my school (signed-in user) ---
	route("/v1/schools/{school_id}/me/classes", handleMyClasses(a), http.MethodGet, model.RoleAdmin, model.RoleTeacher)
	route("/v1/schools/{school_id}/me/timetable", handleMyTimetable(a), http.MethodGet, model.RoleAdmin, model.RoleTeacher)
	route("/v1/schools/{school_id}/me/children", handleMyChildren(a), http.MethodGet, model.RoleAdmin, model.RoleParent)
	route("/v1/schools/{school_id}/me/class", handleMyClass(a), http.MethodGet, model.RoleAdmin, model.RoleStudent)
	route("/v1/schools/{school_id}/me/leave-requests", handleMyLeave(a), http.MethodGet, allRoles...)
	// The class teacher approves the leave of the students in their divisions.
	route("/v1/schools/{school_id}/me/class-leave-requests", handleClassLeave(a), http.MethodGet, model.RoleAdmin, model.RoleTeacher)
	route("/v1/schools/{school_id}/me/class-leave-requests/{leave_id}/review", handleReviewClassLeave(a), http.MethodPost, model.RoleAdmin, model.RoleTeacher)

	// ------------------------------------------------------- onboarding ---
	bulkRoute("/v1/onboarding/schools", handleOnboardSchool(a), http.MethodPost, adminOnly...)
	route("/v1/platform/health", handlePlatformHealth(a), http.MethodGet, adminOnly...)

	// ---------------------------------------------------------- schools ---
	route("/v1/schools", handleCreateSchool(a), http.MethodPost, model.RoleAdmin)
	route("/v1/schools", handleListSchools(a), http.MethodGet, model.RoleAdmin)
	route("/v1/schools/{school_id}", handleGetSchool(a), http.MethodGet, allRoles...)
	route("/v1/schools/{school_id}", handleUpdateSchool(a), http.MethodPut, model.RoleAdmin, model.RolePrincipal)
	route("/v1/schools/{school_id}", handleDeleteSchool(a), http.MethodDelete, model.RoleAdmin)
	route("/v1/schools/{school_id}/activate", handleActivateSchool(a), http.MethodPost, model.RoleAdmin)

	// ------------------------------------------------------------- users ---
	route("/v1/schools/{school_id}/users", handleListUsers(a), http.MethodGet, staff...)
	route("/v1/schools/{school_id}/users/{user_id}", handleUpdateUserContact(a), http.MethodPut, staff...)
	route("/v1/schools/{school_id}/users/{user_id}/deactivate", handleSetUserActive(a, false), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/users/{user_id}/activate", handleSetUserActive(a, true), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/users/{user_id}/mfa/reset", handleResetUserMFA(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/users/{user_id}/unlock", handleUnlockUser(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/users/{user_id}/invite", handleResendInvite(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/users/{user_id}/exit", handleStaffExit(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/users/{user_id}/exit", handleUndoStaffExit(a), http.MethodDelete, staff...)
	route("/v1/schools/{school_id}/departures", handleListLeavers(a), http.MethodGet, staff...)
	route("/v1/schools/{school_id}/users/{user_id}/police-verification", handleSetPoliceVerification(a), http.MethodPut, staff...)
	route("/v1/schools/{school_id}/police-verifications/missing", handleUnverifiedStaff(a), http.MethodGet, staff...)
	route("/v1/schools/{school_id}/admission-register", handleAdmissionRegister(a), http.MethodGet, staff...)
	route("/v1/schools/{school_id}/notifications", handleListNotifications(a), http.MethodGet, staff...)

	// ------------------------- custom roles (ADMIN and PRINCIPAL only) ---
	// A custom role (e.g. "Assistant teacher", "Office assistant") is a
	// named set of read-mostly permissions from a fixed catalogue. Only
	// ADMIN and PRINCIPAL define one, create STAFF users and assign roles
	// to them, for a limited time and for chosen divisions. A STAFF user
	// never manages roles, and nothing here can raise a built-in role.
	route("/v1/schools/{school_id}/custom-roles/permissions", handlePermissionCatalogue(a), http.MethodGet, staff...)
	route("/v1/schools/{school_id}/custom-roles", handleCreateCustomRole(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/custom-roles", handleListCustomRoles(a), http.MethodGet, staff...)
	route("/v1/schools/{school_id}/custom-roles/{role_id}", handleGetCustomRole(a), http.MethodGet, staff...)
	route("/v1/schools/{school_id}/custom-roles/{role_id}", handleUpdateCustomRole(a), http.MethodPut, staff...)
	route("/v1/schools/{school_id}/staff", handleCreateStaff(a), http.MethodPost, staff...)
	permRoute("/v1/schools/{school_id}/staff", handleListStaff(a), http.MethodGet, model.PermStaffDirectory, staff...)
	route("/v1/schools/{school_id}/staff/{user_id}/assignments", handleAssignCustomRole(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/staff/{user_id}/assignments", handleListAssignments(a), http.MethodGet, staff...)
	route("/v1/schools/{school_id}/staff/{user_id}/assignments/{assignment_id}", handleRevokeAssignment(a), http.MethodDelete, staff...)
	route("/v1/schools/{school_id}/me/permissions", handleMyPermissions(a), http.MethodGet, signedIn...)
	route("/v1/schools/{school_id}/me/role-permissions", handleMyRolePermissions(a), http.MethodGet, signedIn...)

	// Role permissions: the principal switches teachers', accountants',
	// parents' and students' permissions on or off for the school; the
	// platform admin also the principal's (the service checks who may set
	// which role; role_gate.go enforces them).
	route("/v1/schools/{school_id}/role-permissions", handleListRolePermissions(a), http.MethodGet, staff...)
	route("/v1/schools/{school_id}/role-permissions/{role}", handleSetRolePermissions(a), http.MethodPut, staff...)
	route("/v1/schools/{school_id}/role-permissions/{role}/reset", handleResetRolePermissions(a), http.MethodPost, staff...)

	// -------------------------------------------------------- principals ---
	route("/v1/schools/{school_id}/principals", handleCreatePrincipal(a), http.MethodPost, model.RoleAdmin)
	route("/v1/schools/{school_id}/accountants", handleCreateAccountant(a), http.MethodPost, staff...)

	// ----------------------------------------------------------- parents ---
	route("/v1/schools/{school_id}/parents", handleCreateParent(a), http.MethodPost, staff...)
	permRoute("/v1/schools/{school_id}/parents", handleListParents(a), http.MethodGet, model.PermParentsDirectory, staff...)
	permRoute("/v1/schools/{school_id}/parents/{parent_id}", handleGetParent(a), http.MethodGet, model.PermParentsDirectory, staff...)
	route("/v1/schools/{school_id}/parents/{parent_id}", handleUpdateParent(a), http.MethodPut, staff...)
	route("/v1/schools/{school_id}/parents/{parent_id}/children", handleListParentChildren(a), http.MethodGet, staffTeachersAndParents...)
	route("/v1/schools/{school_id}/parents/{parent_id}/children/{student_id}", handleLinkParentChild(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/parents/{parent_id}/children/{student_id}", handleUnlinkParentChild(a), http.MethodDelete, staff...)

	// ----------------------------------------------------------- classes ---
	route("/v1/schools/{school_id}/classes", handleCreateClass(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/classes", handleListClasses(a), http.MethodGet, withStaff(staffTeachersAndAccountant)...)
	bulkRoute("/v1/schools/{school_id}/classes/divisions", handleCreateDivisions(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/grades", handleListGrades(a), http.MethodGet, signedIn...)
	route("/v1/schools/{school_id}/classes/{class_id}", handleGetClass(a), http.MethodGet, anyRole...)
	route("/v1/schools/{school_id}/classes/{class_id}", handleUpdateClass(a), http.MethodPut, staff...)
	route("/v1/schools/{school_id}/classes/{class_id}", handleDeleteClass(a), http.MethodDelete, staff...)

	// ---------------------------------------------------------- subjects ---
	route("/v1/schools/{school_id}/subjects", handleCreateSubject(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/subjects", handleListSubjects(a), http.MethodGet, staffAndTeachers...)
	route("/v1/schools/{school_id}/subjects/{subject_id}", handleUpdateSubject(a), http.MethodPut, staff...)
	route("/v1/schools/{school_id}/subjects/{subject_id}", handleDeleteSubject(a), http.MethodDelete, staff...)

	// ---------------------------------------------------- class-subjects ---
	route("/v1/schools/{school_id}/classes/{class_id}/subjects", handleAssignSubjectToClass(a), http.MethodPost, staff...)
	permRoute("/v1/schools/{school_id}/classes/{class_id}/subjects", handleListClassSubjects(a), http.MethodGet, model.PermTimetableRead, staffAndTeachers...)
	route("/v1/schools/{school_id}/classes/{class_id}/subjects/{class_subject_id}", handleRemoveClassSubject(a), http.MethodDelete, staff...)

	// ---------------------------------------------------------- teachers ---
	route("/v1/schools/{school_id}/teachers", handleCreateTeacher(a), http.MethodPost, staff...)
	permRoute("/v1/schools/{school_id}/teachers", handleListTeachers(a), http.MethodGet, model.PermTeachersDirectory, staff...)
	permRoute("/v1/schools/{school_id}/teachers/{teacher_id}", handleGetTeacher(a), http.MethodGet, model.PermTeachersDirectory, staff...)
	route("/v1/schools/{school_id}/teachers/{teacher_id}", handleUpdateTeacher(a), http.MethodPut, staff...)
	route("/v1/schools/{school_id}/teachers/{teacher_id}", handleDeleteTeacher(a), http.MethodDelete, staff...)
	// Subject expertise: only an expert may teach a subject in a division or
	// a timetable period. Set by ADMIN and PRINCIPAL.
	route("/v1/schools/{school_id}/teachers/{teacher_id}/expertise", handleGetExpertise(a), http.MethodGet, staff...)
	route("/v1/schools/{school_id}/teachers/{teacher_id}/expertise", handleSetExpertise(a), http.MethodPut, staff...)

	// ------------------------------------- departments and their heads ---
	// The principal appoints a head of department (HOD) for each subject
	// from its experts. An HOD is a TEACHER; for their own department only
	// they see its teachers, their attendance and leave, mark that
	// attendance and approve that leave (never their own). The handlers
	// narrow a teacher to the departments they head (requireHead).
	route("/v1/schools/{school_id}/subjects/{subject_id}/hod", handleSetHOD(a), http.MethodPut, staff...)
	route("/v1/schools/{school_id}/departments", handleListDepartments(a), http.MethodGet, staffAndTeachers...)
	route("/v1/schools/{school_id}/departments/{subject_id}/teacher-attendance", handleDepartmentAttendance(a), http.MethodGet, staffAndTeachers...)
	route("/v1/schools/{school_id}/departments/{subject_id}/teacher-attendance", handleDepartmentMarkAttendance(a), http.MethodPost, staffAndTeachers...)
	route("/v1/schools/{school_id}/departments/{subject_id}/leave-requests", handleDepartmentLeave(a), http.MethodGet, staffAndTeachers...)
	route("/v1/schools/{school_id}/departments/{subject_id}/leave-requests/{leave_id}/review", handleDepartmentReviewLeave(a), http.MethodPost, staffAndTeachers...)

	// ---------------------------------------------------------- students ---
	route("/v1/schools/{school_id}/students", handleCreateStudent(a), http.MethodPost, staff...)
	bulkRoute("/v1/schools/{school_id}/students/bulk-import", handleBulkImportStudents(a), http.MethodPost, staff...)
	bulkRoute("/v1/schools/{school_id}/students/moves", handleMoveStudents(a), http.MethodPost, staff...)
	permRoute("/v1/schools/{school_id}/students/search", handleSearchStudents(a), http.MethodGet, model.PermStudentsDirectory, staffTeachersAndAccountant...)
	permRoute("/v1/schools/{school_id}/students", handleListStudents(a), http.MethodGet, model.PermStudentsDirectory, staffTeachersAndAccountant...)
	permRoute("/v1/schools/{school_id}/students/{student_id}", handleGetStudent(a), http.MethodGet, model.PermStudentsDirectory, allRoles...)
	route("/v1/schools/{school_id}/students/{student_id}/parents", handleStudentParents(a), http.MethodGet, staffTeachersAndAccountant...)
	route("/v1/schools/{school_id}/students/{student_id}/sensitive-profile", handleGetSensitiveProfile(a), http.MethodGet, allRoles...)
	route("/v1/schools/{school_id}/students/{student_id}/sensitive-profile", handleUpdateSensitiveProfile(a), http.MethodPut, sensitiveEditors...)
	route("/v1/schools/{school_id}/students/{student_id}/aadhaar/reveal", handleRevealAadhaar(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/students/{student_id}/exit", handleStudentExit(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/students/{student_id}/exit", handleUndoStudentExit(a), http.MethodDelete, staff...)
	route("/v1/schools/{school_id}/students/{student_id}/parent-blocks", handleBlockParent(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/students/{student_id}/parent-blocks", handleListParentBlocks(a), http.MethodGet, staffAndTeachers...)
	route("/v1/schools/{school_id}/students/{student_id}/parent-blocks/{block_id}/lift", handleLiftParentBlock(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/students/{student_id}", handleUpdateStudent(a), http.MethodPut, staff...)
	route("/v1/schools/{school_id}/students/{student_id}", handleDeleteStudent(a), http.MethodDelete, staff...)

	// -------------------------------------------------------- attendance ---
	permRoute("/v1/schools/{school_id}/attendance", handleMarkAttendance(a), http.MethodPost, model.PermAttendanceMark, staffAndTeachers...)
	permBulkRoute("/v1/schools/{school_id}/attendance/bulk", handleMarkAttendanceBulk(a), http.MethodPost, model.PermAttendanceMark, staffAndTeachers...)
	permRoute("/v1/schools/{school_id}/attendance/{attendance_id}", handleDeleteAttendance(a), http.MethodDelete, model.PermAttendanceMark, staffAndTeachers...)
	permRoute("/v1/schools/{school_id}/classes/{class_id}/attendance", handleGetClassAttendance(a), http.MethodGet, model.PermAttendanceRead, staffAndTeachers...)
	permRoute("/v1/schools/{school_id}/classes/{class_id}/attendance-register", handleAttendanceRegister(a), http.MethodGet, model.PermAttendanceRead, staffAndTeachers...)
	permRoute("/v1/schools/{school_id}/students/{student_id}/attendance", handleGetStudentAttendance(a), http.MethodGet, model.PermAttendanceRead, anyRole...)
	permRoute("/v1/schools/{school_id}/students/{student_id}/attendance/summary", handleGetStudentAttendanceSummary(a), http.MethodGet, model.PermAttendanceRead, anyRole...)
	route("/v1/schools/{school_id}/students/{student_id}/attendance/export.csv", handleExportAttendanceCSV(a), http.MethodGet, anyRole...)

	// -------------------------------------------------------------- exams ---
	route("/v1/schools/{school_id}/exams", handleCreateExam(a), http.MethodPost, staffAndTeachers...)
	route("/v1/schools/{school_id}/exams", handleSchoolExams(a), http.MethodGet, staff...)
	bulkRoute("/v1/schools/{school_id}/exams/standard", handleCreateStandardExam(a), http.MethodPost, staff...)
	permRoute("/v1/schools/{school_id}/classes/{class_id}/exams", handleListClassExams(a), http.MethodGet, model.PermExamsRead, anyRole...)
	permRoute("/v1/schools/{school_id}/exams/{exam_id}", handleGetExam(a), http.MethodGet, model.PermExamsRead, staffAndTeachers...)
	route("/v1/schools/{school_id}/exams/{exam_id}", handleDeleteExam(a), http.MethodDelete, staffAndTeachers...)
	route("/v1/schools/{school_id}/exams/{exam_id}", handleUpdateExam(a), http.MethodPut, staffAndTeachers...)
	route("/v1/schools/{school_id}/exams/{exam_id}/results", handleRecordExamResult(a), http.MethodPost, staffAndTeachers...)
	bulkRoute("/v1/schools/{school_id}/exams/{exam_id}/results/bulk", handleRecordExamResultsBulk(a), http.MethodPost, staffAndTeachers...)
	permRoute("/v1/schools/{school_id}/exams/{exam_id}/results", handleListExamResults(a), http.MethodGet, model.PermMarksRead, staffAndTeachers...)
	route("/v1/schools/{school_id}/exams/{exam_id}/results/{result_id}", handleUpdateExamResult(a), http.MethodPut, staffAndTeachers...)
	route("/v1/schools/{school_id}/exams/{exam_id}/results/{result_id}", handleDeleteExamResult(a), http.MethodDelete, staffAndTeachers...)
	route("/v1/schools/{school_id}/exams/{exam_id}/publish", handlePublishExam(a, true), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/exams/{exam_id}/unpublish", handlePublishExam(a, false), http.MethodPost, staff...)
	// Lock the marks before the 10-day correction window ends (it locks by
	// itself then). Final marks never change, for anyone.
	route("/v1/schools/{school_id}/exams/{exam_id}/finalise", handleFinaliseExam(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/students/{student_id}/remarks", handleSaveRemark(a), http.MethodPut, staffAndTeachers...)
	route("/v1/schools/{school_id}/students/{student_id}/marksheet", handleGetMarksheet(a), http.MethodGet, anyRole...)
	route("/v1/schools/{school_id}/students/{student_id}/marksheet/report", handleGetMarksheetReport(a), http.MethodGet, anyRole...)
	route("/v1/schools/{school_id}/students/{student_id}/marksheet/pdf", handleGetMarksheetPDF(a), http.MethodGet, anyRole...)
	route("/v1/schools/{school_id}/students/{student_id}/marks/export.csv", handleExportMarksCSV(a), http.MethodGet, anyRole...)

	// ---------------------------------------------------------- calendar ---
	route("/v1/schools/{school_id}/academic-years", handleCreateAcademicYear(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/academic-years", handleListAcademicYears(a), http.MethodGet, staffTeachersAndAccountant...)
	route("/v1/schools/{school_id}/academic-years/{year_id}/terms", handleCreateTerm(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/academic-years/{year_id}/terms", handleListTerms(a), http.MethodGet, signedIn...) // the school calendar: nothing personal
	route("/v1/schools/{school_id}/academic-years/{year_id}/terms/{term_id}", handleUpdateTerm(a), http.MethodPut, staff...)
	route("/v1/schools/{school_id}/academic-years/{year_id}/terms/{term_id}", handleDeleteTerm(a), http.MethodDelete, staff...)
	route("/v1/schools/{school_id}/holidays", handleCreateHoliday(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/holidays", handleListHolidays(a), http.MethodGet, signedIn...) // the school calendar: nothing personal
	route("/v1/schools/{school_id}/holidays/{holiday_id}", handleUpdateHoliday(a), http.MethodPut, staff...)
	route("/v1/schools/{school_id}/holidays/{holiday_id}", handleDeleteHoliday(a), http.MethodDelete, staff...)

	// -------------------------------------------------------- operations ---
	route("/v1/schools/{school_id}/timetable", handleUpsertTimetable(a), http.MethodPost, staff...)
	permRoute("/v1/schools/{school_id}/timetable", handleSchoolTimetable(a), http.MethodGet, model.PermTeachersTimetable, staff...)
	route("/v1/schools/{school_id}/timetable/{slot_id}", handleUpdateTimetableSlot(a), http.MethodPut, staff...)
	route("/v1/schools/{school_id}/timetable/{slot_id}", handleDeleteTimetableSlot(a), http.MethodDelete, staff...)
	permRoute("/v1/schools/{school_id}/classes/{class_id}/timetable", handleListTimetable(a), http.MethodGet, model.PermTimetableRead, anyRole...)
	route("/v1/schools/{school_id}/homework", handleCreateHomework(a), http.MethodPost, staffAndTeachers...)
	permRoute("/v1/schools/{school_id}/classes/{class_id}/homework", handleListHomework(a), http.MethodGet, model.PermHomeworkRead, anyRole...)
	route("/v1/schools/{school_id}/homework/{homework_id}", handleUpdateHomework(a), http.MethodPut, staffAndTeachers...)
	route("/v1/schools/{school_id}/homework/{homework_id}", handleDeleteHomework(a), http.MethodDelete, staffAndTeachers...)
	// ----------------------------------- parent-teacher meetings (PTM) ---
	// A teacher of the division or the principal schedules a meeting with an
	// agenda; parents get an email and an in-app notification, accept or
	// decline, and read the teacher's notes afterwards. Teachers are
	// narrowed to the divisions they teach, parents to their own children.
	// See handlers_meetings.go and services/meeting.
	route("/v1/schools/{school_id}/meetings", handleCreateMeeting(a), http.MethodPost, staffAndTeachers...)
	route("/v1/schools/{school_id}/meetings", handleListMeetings(a), http.MethodGet, staffAndTeachers...)
	route("/v1/schools/{school_id}/meetings/{meeting_id}", handleGetMeeting(a), http.MethodGet, anyRole...)
	route("/v1/schools/{school_id}/meetings/{meeting_id}", handleUpdateMeeting(a), http.MethodPut, staffAndTeachers...)
	route("/v1/schools/{school_id}/meetings/{meeting_id}/cancel", handleCancelMeeting(a), http.MethodPost, staffAndTeachers...)
	route("/v1/schools/{school_id}/meetings/{meeting_id}/outcome", handleRecordMeetingOutcome(a), http.MethodPut, staffAndTeachers...)
	route("/v1/schools/{school_id}/meetings/{meeting_id}/invites/{student_id}/response", handleRespondToMeeting(a), http.MethodPost, model.RoleAdmin, model.RoleParent)
	route("/v1/schools/{school_id}/me/meetings", handleMyMeetings(a), http.MethodGet, model.RoleAdmin, model.RoleParent, model.RoleStudent)
	route("/v1/schools/{school_id}/students/{student_id}/meetings", handleStudentMeetings(a), http.MethodGet, anyRole...)

	// -------------------------------------------- in-app notifications ---
	// Every signed-in person's own inbox (the app's notifications page).
	route("/v1/schools/{school_id}/me/notifications", handleMyNotifications(a), http.MethodGet, signedIn...)
	route("/v1/schools/{school_id}/me/notifications/unread-count", handleUnreadNotifications(a), http.MethodGet, signedIn...)
	route("/v1/schools/{school_id}/me/notifications/read-all", handleReadAllNotifications(a), http.MethodPost, signedIn...)
	route("/v1/schools/{school_id}/me/notifications/{notification_id}/read", handleReadNotification(a), http.MethodPost, signedIn...)

	route("/v1/schools/{school_id}/leave-requests", handleSubmitLeave(a), http.MethodPost, anyRole...)
	route("/v1/schools/{school_id}/leave-requests", handleListLeave(a), http.MethodGet, staff...)
	route("/v1/schools/{school_id}/leave-requests/{leave_id}/review", handleReviewLeave(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/announcements", handlePublishAnnouncement(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/announcements", handleListAnnouncements(a), http.MethodGet, signedIn...)
	route("/v1/schools/{school_id}/announcements/{announcement_id}", handleUpdateAnnouncement(a), http.MethodPut, staff...)
	route("/v1/schools/{school_id}/announcements/{announcement_id}", handleDeleteAnnouncement(a), http.MethodDelete, staff...)
	permRoute("/v1/schools/{school_id}/teacher-attendance", handleMarkTeacherAttendance(a), http.MethodPost, model.PermTeachersAttendanceMark, staff...)
	permRoute("/v1/schools/{school_id}/teacher-attendance", handleListTeacherAttendance(a), http.MethodGet, model.PermTeachersAttendanceRead, staff...)
	route("/v1/schools/{school_id}/promotions", handleRecordPromotion(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/promotions", handleListPromotions(a), http.MethodGet, staff...)
	bulkRoute("/v1/schools/{school_id}/promotions/bulk", handlePromoteClass(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/settings", handleGetSettings(a), http.MethodGet, allRoles...)
	route("/v1/schools/{school_id}/settings", handleUpdateSettings(a), http.MethodPut, staff...)
	route("/v1/schools/{school_id}/alerts", handleSchoolAlerts(a), http.MethodGet, staff...)

	// ---------------------------------------------- co-curricular activities ---
	// Roles are the outer gate; the activity service decides by status,
	// audience and who is in charge.
	route("/v1/schools/{school_id}/activities/categories", handleActivityCategories(a), http.MethodGet, signedIn...)
	route("/v1/schools/{school_id}/activities", handleCreateActivity(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/activities", handleListActivities(a), http.MethodGet, signedIn...)
	route("/v1/schools/{school_id}/activities/{activity_id}", handleGetActivity(a), http.MethodGet, signedIn...)
	route("/v1/schools/{school_id}/activities/{activity_id}", handleUpdateActivity(a), http.MethodPut, activityEditors...)
	route("/v1/schools/{school_id}/activities/{activity_id}", handleDeleteActivity(a), http.MethodDelete, staff...)
	route("/v1/schools/{school_id}/activities/{activity_id}/in-charges", handleSetActivityInCharges(a), http.MethodPut, staff...)
	route("/v1/schools/{school_id}/activities/{activity_id}/publish", handlePublishActivity(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/activities/{activity_id}/cancel", handleCancelActivity(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/activities/{activity_id}/complete", handleCompleteActivity(a), http.MethodPost, activityEditors...)
	route("/v1/schools/{school_id}/activities/{activity_id}/registrations", handleRegisterForActivity(a), http.MethodPost, activityRegistrants...)
	route("/v1/schools/{school_id}/activities/{activity_id}/registrations", handleListActivityRegistrations(a), http.MethodGet, activityStaffReaders...)
	route("/v1/schools/{school_id}/activities/{activity_id}/registrations/{student_id}", handleWithdrawFromActivity(a), http.MethodDelete, activityRegistrants...)
	route("/v1/schools/{school_id}/activities/{activity_id}/results", handleRecordActivityResults(a), http.MethodPut, activityEditors...)
	route("/v1/schools/{school_id}/activities/{activity_id}/results", handleActivityResults(a), http.MethodGet, signedIn...)
	route("/v1/schools/{school_id}/me/activities", handleMyActivities(a), http.MethodGet, model.RoleAdmin, model.RoleStudent, model.RoleParent)
	route("/v1/schools/{school_id}/students/{student_id}/activities", handleStudentActivities(a), http.MethodGet, anyRole...)

	// -------------------------------------------------------------- fees ---
	route("/v1/schools/{school_id}/fee-items", handleCreateFeeItem(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/fee-items", handleListFeeItems(a), http.MethodGet, staffAndAccountant...)
	route("/v1/schools/{school_id}/fee-items/{fee_item_id}", handleUpdateFeeItem(a), http.MethodPut, staff...)
	route("/v1/schools/{school_id}/fee-items/{fee_item_id}", handleDeleteFeeItem(a), http.MethodDelete, staff...)
	route("/v1/schools/{school_id}/student-fees", handleAssignStudentFee(a), http.MethodPost, staff...)
	permRoute("/v1/schools/{school_id}/students/{student_id}/fees", handleListStudentFees(a), http.MethodGet, model.PermFeesRead, feeReaders...)
	route("/v1/schools/{school_id}/student-fees/{student_fee_id}/payments", handleRecordFeePayment(a), http.MethodPost, staffAndAccountant...)

	route("/v1/schools/{school_id}/fee-policy", handleGetFeePolicy(a), http.MethodGet, staffAndAccountant...)
	route("/v1/schools/{school_id}/fee-policy", handlePutFeePolicy(a), http.MethodPut, staff...)
	route("/v1/schools/{school_id}/fee-plans", handleCreateFeePlan(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/fee-plans", handleListFeePlans(a), http.MethodGet, staffAndAccountant...)
	route("/v1/schools/{school_id}/fee-plans/{fee_plan_id}", handleDeleteFeePlan(a), http.MethodDelete, staff...)
	bulkRoute("/v1/schools/{school_id}/fee-plans/{fee_plan_id}/generate", handleGenerateFeePlan(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/fee-plans/{fee_plan_id}/classes", handleAddFeePlanClasses(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/fees/unbilled-divisions", handleUnbilledDivisions(a), http.MethodGet, staffAndAccountant...)
	route("/v1/schools/{school_id}/concession-types", handleCreateConcessionType(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/concession-types", handleListConcessionTypes(a), http.MethodGet, staffAndAccountant...)
	route("/v1/schools/{school_id}/concession-types/{concession_type_id}", handleDeleteConcessionType(a), http.MethodDelete, staff...)
	route("/v1/schools/{school_id}/students/{student_id}/concessions", handleGrantConcession(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/students/{student_id}/concessions", handleListStudentConcessions(a), http.MethodGet, staffAndAccountant...)
	route("/v1/schools/{school_id}/students/{student_id}/concessions/{concession_id}", handleRevokeConcession(a), http.MethodDelete, staff...)
	bulkRoute("/v1/schools/{school_id}/students/{student_id}/payments", handleCollectPayment(a), http.MethodPost, staffAndAccountant...)
	permRoute("/v1/schools/{school_id}/students/{student_id}/payments", handleListStudentPayments(a), http.MethodGet, model.PermFeesRead, feeReaders...)
	route("/v1/schools/{school_id}/payments", handleDayBook(a), http.MethodGet, staffAndAccountant...)
	permRoute("/v1/schools/{school_id}/payments/{payment_id}/receipt", handleGetReceipt(a, false), http.MethodGet, model.PermFeesRead, feeReaders...)
	permRoute("/v1/schools/{school_id}/payments/{payment_id}/receipt.pdf", handleGetReceipt(a, true), http.MethodGet, model.PermFeesRead, feeReaders...)
	route("/v1/schools/{school_id}/payments/{payment_id}/reverse", handleReversePayment(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/student-fees/{student_fee_id}/waive", handleWaiveFee(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/fees/late-fees/apply", handleApplyLateFees(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/fees/outstanding", handleOutstanding(a), http.MethodGet, staffAndAccountant...)
	// Delhi fee law: an approved year's fees are locked; only ADMIN unlocks.
	route("/v1/schools/{school_id}/fees/approvals/{year_id}", handleGetFeeApproval(a), http.MethodGet, staffAndAccountant...)
	route("/v1/schools/{school_id}/fees/approvals/{year_id}", handleApproveFees(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/fees/approvals/{year_id}/unlock", handleUnlockFees(a), http.MethodPost, adminOnly...)

	// --------------------------------------------------------- compliance ---
	route("/v1/schools/{school_id}/consents", handleRecordConsent(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/consents/missing", handleStudentsWithoutConsent(a), http.MethodGet, staff...)
	route("/v1/schools/{school_id}/students/{student_id}/consents", handleListConsents(a), http.MethodGet, anyRole...)
	route("/v1/schools/{school_id}/students/{student_id}/export", handleExportStudentData(a), http.MethodGet, consentGivers...)
	route("/v1/schools/{school_id}/students/{student_id}/consents/parent", handleGiveConsent(a), http.MethodPost, model.RoleAdmin, model.RoleParent)
	route("/v1/schools/{school_id}/students/{student_id}/consents/history", handleConsentHistory(a), http.MethodGet, consentGivers...)
	route("/v1/schools/{school_id}/retention-policy", handleGetRetentionPolicy(a), http.MethodGet, staff...)
	route("/v1/schools/{school_id}/retention-policy", handleUpsertRetentionPolicy(a), http.MethodPut, staff...)

	// ------------------------------------------ privacy (DPDP Act 2023) ---
	// The notice families read before data is collected; grievances and
	// data-rights requests answered within 90 days; personal data breaches.
	route("/v1/schools/{school_id}/privacy-notices", handlePublishPrivacyNotice(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/privacy-notices", handleListPrivacyNotices(a), http.MethodGet, staff...)
	route("/v1/schools/{school_id}/privacy-notice", handleCurrentPrivacyNotice(a), http.MethodGet, signedIn...)
	route("/v1/schools/{school_id}/data-requests", handleSubmitDataRequest(a), http.MethodPost, signedIn...)
	route("/v1/schools/{school_id}/data-requests", handleListDataRequests(a), http.MethodGet, staff...)
	// Profile changes: a user asks, the office approves (services/people).
	route("/v1/schools/{school_id}/me/profile-changes", handleRequestProfileChange(a), http.MethodPost, signedIn...)
	route("/v1/schools/{school_id}/me/profile-changes", handleMyProfileChanges(a), http.MethodGet, signedIn...)
	route("/v1/schools/{school_id}/profile-changes", handleListProfileChanges(a), http.MethodGet, staff...)
	route("/v1/schools/{school_id}/profile-changes/{change_id}/approve", handleReviewProfileChange(a, true), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/profile-changes/{change_id}/reject", handleReviewProfileChange(a, false), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/me/data-requests", handleMyDataRequests(a), http.MethodGet, signedIn...)
	route("/v1/schools/{school_id}/data-requests/{request_id}", handleGetDataRequest(a), http.MethodGet, signedIn...)
	route("/v1/schools/{school_id}/data-requests/{request_id}/status", handleUpdateDataRequest(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/security-incidents", handleCreateIncident(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/security-incidents", handleListIncidents(a), http.MethodGet, staff...)
	route("/v1/schools/{school_id}/security-incidents/{incident_id}", handleGetIncident(a), http.MethodGet, staff...)
	route("/v1/schools/{school_id}/security-incidents/{incident_id}", handleUpdateIncident(a), http.MethodPut, staff...)
	bulkRoute("/v1/schools/{school_id}/security-incidents/{incident_id}/notify-families", handleNotifyFamilies(a), http.MethodPost, staff...)

	// ------------------------------------------- child protection (POCSO) ---
	// Any member of staff raises a concern; the principal and the designated
	// child-protection officer read and act on it.
	route("/v1/schools/{school_id}/child-protection-concerns", handleReportConcern(a), http.MethodPost, concernReporters...)
	route("/v1/schools/{school_id}/child-protection-concerns", handleListConcerns(a), http.MethodGet, staffAndTeachers...)
	route("/v1/schools/{school_id}/child-protection-concerns/{concern_id}", handleGetConcern(a), http.MethodGet, staffAndTeachers...)
	route("/v1/schools/{school_id}/child-protection-concerns/{concern_id}/status", handleUpdateConcern(a), http.MethodPost, staffAndTeachers...)

	// ------------------------------------------------- emergency button ---
	route("/v1/schools/{school_id}/emergencies", handleRaiseEmergency(a), http.MethodPost, emergencyRaisers...)
	route("/v1/schools/{school_id}/emergencies", handleListEmergencies(a), http.MethodGet, emergencyReaders...)
	route("/v1/schools/{school_id}/emergencies/people", handleEmergencyPeople(a), http.MethodGet, emergencyRaisers...)
	route("/v1/schools/{school_id}/emergencies/{emergency_id}", handleGetEmergency(a), http.MethodGet, emergencyReaders...)
	route("/v1/schools/{school_id}/emergencies/{emergency_id}/acknowledge", handleAcknowledgeEmergency(a), http.MethodPost, emergencyRaisers...)
	route("/v1/schools/{school_id}/emergencies/{emergency_id}/people", handleAddEmergencyPeople(a), http.MethodPost, emergencyRaisers...)
	route("/v1/schools/{school_id}/emergencies/{emergency_id}/close", handleCloseEmergency(a), http.MethodPost, emergencyRaisers...)

	// Complaint box: everyone at the school files; only the filer, the
	// principal, trustees (STAFF with complaints.handle) and the platform
	// admin (read only) read; never the person it is about.
	route("/v1/schools/{school_id}/complaints", handleFileComplaint(a), http.MethodPost, complaintFilers...)
	// Family concerns: a two-way thread about a child between the parents
	// and the school (class teacher, the raiser, the principal).
	route("/v1/schools/{school_id}/students/{student_id}/family-concerns", handleRaiseFamilyConcern(a), http.MethodPost, concernParties...)
	route("/v1/schools/{school_id}/family-concerns", handleListFamilyConcerns(a), http.MethodGet, concernParties...)
	route("/v1/schools/{school_id}/family-concerns/{family_concern_id}", handleGetFamilyConcern(a), http.MethodGet, concernParties...)
	route("/v1/schools/{school_id}/family-concerns/{family_concern_id}/messages", handleReplyFamilyConcern(a), http.MethodPost, concernParties...)
	route("/v1/schools/{school_id}/family-concerns/{family_concern_id}/close", handleCloseFamilyConcern(a), http.MethodPost, concernParties...)
	route("/v1/schools/{school_id}/me/complaints", handleMyComplaints(a), http.MethodGet, complaintFilers...)
	route("/v1/schools/{school_id}/complaints/people", handleComplaintPeople(a), http.MethodGet, complaintFilers...)
	permRoute("/v1/schools/{school_id}/complaints", handleListComplaints(a), http.MethodGet, model.PermComplaintsHandle, complaintOverseers...)
	permRoute("/v1/schools/{school_id}/complaints/summary", handleComplaintSummary(a), http.MethodGet, model.PermComplaintsHandle, complaintOverseers...)
	permRoute("/v1/schools/{school_id}/complaints/invitees", handleComplaintInvitees(a), http.MethodGet, model.PermComplaintsHandle, principalOnly...)
	permRoute("/v1/schools/{school_id}/complaints/{complaint_id}", handleGetComplaint(a), http.MethodGet, model.PermComplaintsHandle, complaintReaders...)
	permRoute("/v1/schools/{school_id}/complaints/{complaint_id}/status", handleUpdateComplaint(a), http.MethodPost, model.PermComplaintsHandle, principalOnly...)
	// Resolved by the filer or by the principal (or a trustee); the principal
	// or a trustee sets up a meeting with the people concerned.
	route("/v1/schools/{school_id}/me/complaints/{complaint_id}/resolve", handleResolveMyComplaint(a), http.MethodPost, complaintFilers...)
	permRoute("/v1/schools/{school_id}/complaints/{complaint_id}/meetings", handleScheduleComplaintMeeting(a), http.MethodPost, model.PermComplaintsHandle, principalOnly...)
	permRoute("/v1/schools/{school_id}/complaints/{complaint_id}/meetings/{complaint_meeting_id}/cancel", handleCancelComplaintMeeting(a), http.MethodPost, model.PermComplaintsHandle, principalOnly...)

	// --------------------------------------------------------- learning ---
	// Syllabus of each standard (the principal writes; staff read all, a
	// student their standard, a parent their children's) and courses of
	// videos in four kinds (docs/product/learning.md). The enrolments list is
	// the history of the school's former paid courses.
	route("/v1/schools/{school_id}/syllabi", handleListSyllabi(a), http.MethodGet, learningReaders...)
	route("/v1/schools/{school_id}/syllabi", handleCreateSyllabus(a), http.MethodPost, principalOnly...)
	route("/v1/schools/{school_id}/syllabi/{syllabus_id}", handleGetSyllabus(a), http.MethodGet, learningReaders...)
	route("/v1/schools/{school_id}/syllabi/{syllabus_id}", handleUpdateSyllabus(a), http.MethodPut, principalOnly...)
	route("/v1/schools/{school_id}/syllabi/{syllabus_id}", handleDeleteSyllabus(a), http.MethodDelete, principalOnly...)
	uploadRoute("/v1/schools/{school_id}/syllabi/{syllabus_id}/file", handleUploadSyllabusFile(a), http.MethodPut, principalOnly...)
	route("/v1/schools/{school_id}/syllabi/{syllabus_id}/file", handleSyllabusFile(a), http.MethodGet, learningReaders...)
	route("/v1/schools/{school_id}/learning/courses", handleListCourses(a), http.MethodGet, learningReaders...)
	route("/v1/schools/{school_id}/learning/courses", handleCreateCourse(a), http.MethodPost, courseMakers...)
	route("/v1/schools/{school_id}/learning/courses/{course_id}", handleGetCourse(a), http.MethodGet, learningReaders...)
	route("/v1/schools/{school_id}/learning/courses/{course_id}", handleUpdateCourse(a), http.MethodPut, courseMakers...)
	route("/v1/schools/{school_id}/learning/courses/{course_id}/videos", handleAddVideo(a), http.MethodPost, courseMakers...)
	route("/v1/schools/{school_id}/learning/videos/{video_id}", handleUpdateVideo(a), http.MethodPut, courseMakers...)
	route("/v1/schools/{school_id}/learning/videos/{video_id}", handleDeleteVideo(a), http.MethodDelete, courseMakers...)
	uploadRoute("/v1/schools/{school_id}/learning/videos/{video_id}/file", handleUploadVideo(a), http.MethodPut, courseMakers...)
	route("/v1/schools/{school_id}/learning/videos/{video_id}/play", handlePlayVideo(a), http.MethodPost, learningReaders...)
	route("/v1/schools/{school_id}/learning/videos/{video_id}/progress", handleVideoProgress(a), http.MethodPost, model.RoleStudent)
	route("/v1/schools/{school_id}/learning/enrolments", handleListEnrolments(a), http.MethodGet, append(learningReaders, model.RoleAccountant)...)
	route("/v1/schools/{school_id}/students/{student_id}/learning", handleStudentLearning(a), http.MethodGet, learningReaders...)
	route("/v1/schools/{school_id}/students/{student_id}/certificates", handleStudentCertificates(a), http.MethodGet, learningReaders...)
	route("/v1/schools/{school_id}/learning/certificates/{certificate_id}/pdf", handleCertificatePDF(a), http.MethodGet, learningReaders...)
	// Courses for every school, made by the platform admin.
	route("/v1/learning/courses", handlePlatformCourses(a), http.MethodGet, adminOnly...)
	route("/v1/learning/courses", handleCreatePlatformCourse(a), http.MethodPost, adminOnly...)
	route("/v1/learning/courses/{course_id}", handleGetPlatformCourse(a), http.MethodGet, adminOnly...)
	route("/v1/learning/courses/{course_id}", handleUpdatePlatformCourse(a), http.MethodPut, adminOnly...)
	route("/v1/learning/courses/{course_id}/videos", handleAddPlatformVideo(a), http.MethodPost, adminOnly...)
	route("/v1/learning/videos/{video_id}", handleUpdatePlatformVideo(a), http.MethodPut, adminOnly...)
	route("/v1/learning/videos/{video_id}", handleDeletePlatformVideo(a), http.MethodDelete, adminOnly...)
	uploadRoute("/v1/learning/videos/{video_id}/file", handleUploadPlatformVideo(a), http.MethodPut, adminOnly...)
	route("/v1/learning/videos/{video_id}/play", handlePlayPlatformVideo(a), http.MethodPost, adminOnly...)
	// The school's Premium package: the admin sets it; the principal reads it.
	route("/v1/schools/{school_id}/premium-package", handleGetPremiumPackage(a), http.MethodGet, staff...)
	route("/v1/schools/{school_id}/premium-package", handleSetPremiumPackage(a), http.MethodPut, adminOnly...)
	route("/v1/learning/premium-packages", handlePremiumPackages(a), http.MethodGet, adminOnly...)
	// Buying the package: the platform admin alone sets prices (the price
	// list, and a school's own prices) and decides orders; the principal
	// orders, pays and may cancel before paying.
	route("/v1/learning/premium-package-prices", handlePackagePriceList(a), http.MethodGet, adminOnly...)
	route("/v1/learning/premium-package-prices", handleSetPackagePriceList(a), http.MethodPut, adminOnly...)
	route("/v1/schools/{school_id}/premium-package/prices", handleSetSchoolPackagePrice(a), http.MethodPut, adminOnly...)
	route("/v1/schools/{school_id}/premium-package/orders", handleSchoolPackageOrders(a), http.MethodGet, staff...)
	route("/v1/schools/{school_id}/premium-package/orders", handleOrderPackage(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/premium-package/orders/{order_id}/payment", handlePackagePayment(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/premium-package/orders/{order_id}/cancel", handleCancelPackageOrder(a), http.MethodPost, staff...)
	route("/v1/learning/premium-package-orders", handleAdminPackageOrders(a), http.MethodGet, adminOnly...)
	route("/v1/learning/premium-package-orders/{order_id}/approve", handleDecidePackageOrder(a, model.OrderApproved), http.MethodPost, adminOnly...)
	route("/v1/learning/premium-package-orders/{order_id}/reject", handleDecidePackageOrder(a, model.OrderRejected), http.MethodPost, adminOnly...)
	// Premium Pro: the company's paid courses. The student's and parent's
	// routes carry no school, so their audit entries stay out of the
	// school's trail; the school's staff have no route to any of it.
	route("/v1/learning/pro/courses/{course_id}/enrolments", handleProEnrol(a), http.MethodPost, model.RoleStudent)
	route("/v1/learning/pro/my-enrolments", handleMyProEnrolments(a), http.MethodGet, model.RoleStudent, model.RoleParent)
	route("/v1/learning/pro/enrolments/{enrolment_id}/payment", handleProPayment(a), http.MethodPost, model.RoleStudent, model.RoleParent)
	route("/v1/learning/pro/videos/{video_id}/play", handleProPlay(a), http.MethodPost, model.RoleStudent)
	route("/v1/learning/pro/videos/{video_id}/progress", handleProProgress(a), http.MethodPost, model.RoleStudent)
	// Premium Pro approvals: the platform admin only, never the principal.
	route("/v1/learning/pro-enrolments", handleAdminProEnrolments(a), http.MethodGet, adminOnly...)
	route("/v1/learning/pro-enrolments/{enrolment_id}/approve", handleDecidePro(a, model.ProApproved), http.MethodPost, adminOnly...)
	route("/v1/learning/pro-enrolments/{enrolment_id}/reject", handleDecidePro(a, model.ProRejected), http.MethodPost, adminOnly...)
	route("/v1/learning/pro-enrolments/{enrolment_id}/revoke", handleDecidePro(a, model.ProRevoked), http.MethodPost, adminOnly...)
	// The video bytes behind a signed play link (a <video> element sends no
	// bearer token). Reviewed public route: the link names one user and one
	// video, expires in 2 hours, and the user's right to watch is checked
	// again on every request (services/learning OpenStream).
	public("/v1/media/videos/{token}", handleStreamVideo(a), http.MethodGet)

	// ---------------------------------------------------------- analytics ---
	// Trustees and management-committee members get a custom role with
	// reports.read (all divisions): totals only, no child's record.
	permRoute("/v1/schools/{school_id}/analytics/dashboard", handleSchoolDashboard(a), http.MethodGet, model.PermReportsRead, staff...)
	permRoute("/v1/schools/{school_id}/analytics/trends", handleSchoolTrends(a), http.MethodGet, model.PermReportsRead, staff...)
	permRoute("/v1/schools/{school_id}/analytics/insights", handleSchoolInsights(a), http.MethodGet, model.PermReportsRead, staff...)
	// Organisation chart: principal, vice principals, teachers, accountants,
	// staff and divisions. Names and designations only.
	permRoute("/v1/schools/{school_id}/org-chart", handleOrgChart(a), http.MethodGet, model.PermStaffDirectory, staff...)

	// ------------------------------------------------------------ grading ---
	route("/v1/schools/{school_id}/grading-bands", handleCreateGradingBand(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/grading-bands", handleListGradingBands(a), http.MethodGet, staffAndTeachers...)
	route("/v1/schools/{school_id}/grading-bands/{band_id}", handleUpdateGradingBand(a), http.MethodPut, staff...)
	route("/v1/schools/{school_id}/grading-bands/{band_id}", handleDeleteGradingBand(a), http.MethodDelete, staff...)

	// -------------------------------------------------------------- audit ---
	route("/v1/schools/{school_id}/audit-logs", handleListAuditLogs(a), http.MethodGet, staff...)
	route("/v1/schools/{school_id}/audit-logs/verify", handleVerifyAuditLog(a), http.MethodGet, staff...)
	// The audit log is for the principal and the platform admin only (the
	// owner's decision): no teacher, student, parent or staff member reads
	// it, not even their own rows.

	return router
}
