package web

import (
	"net/http"
	"time"

	"github.com/gorilla/mux"

	"vidhya-service/src/app"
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

// feeReaders may read a student's fees, payments and receipts; the handler
// narrows students and parents to their own records.
var feeReaders = allRoles

// adminOnly is the platform administrator role.
var adminOnly = []model.Role{model.RoleAdmin}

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
	router := mux.NewRouter().StrictSlash(true)
	router.Use(RecoverMiddleware)
	router.Use(requestid.Middleware)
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
			util.WriteJSON(w, status, map[string]interface{}{"error": map[string]string{"code": code, "message": msg}})
		}), RecoverMiddleware, requestid.Middleware, SecurityHeaders(cfg.IsProduction()), CORSMiddleware(cfg.Server.AllowedOrigins))
	}
	router.NotFoundHandler = fallback(http.StatusNotFound, "NOT_FOUND", "resource not found")
	router.MethodNotAllowedHandler = fallback(http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "method not allowed")

	api := router.PathPrefix(cfg.Server.URLPrefix).Subrouter()
	api.NotFoundHandler = router.NotFoundHandler
	api.MethodNotAllowedHandler = router.MethodNotAllowedHandler

	// Stricter limiter for credential-guessing surfaces.
	authLimiter := NewRateLimiter(cfg.Security.AuthRateLimitPerMinute, time.Minute).Middleware(cfg.Server.TrustProxyHeaders)
	public := func(path string, h http.Handler, method string) {
		api.Handle(path, h).Methods(method)
	}
	publicAuth := func(path string, h http.Handler, method string) {
		api.Handle(path, authLimiter(h)).Methods(method)
	}

	authed := AuthMiddleware(a.JWTIssuer, a.UserRepo)
	// gate refuses routes of a module the caller's school has switched off.
	gate := ModuleGate(a.SettingsService)

	route := func(path string, handler http.Handler, method string, roles ...model.Role) {
		api.Handle(path, Chain(handler, authed, RequireRoles(roles...), gate)).Methods(method)
	}

	// authRoute is route() behind the stricter auth limiter, for signed-in
	// endpoints that check a password or code (guessing surfaces).
	authRoute := func(path string, handler http.Handler, method string, roles ...model.Role) {
		api.Handle(path, Chain(handler, authLimiter, authed, RequireRoles(roles...))).Methods(method)
	}

	bulkRoute := func(path string, handler http.Handler, method string, roles ...model.Role) {
		api.Handle(path, Chain(handler, authed, RequireRoles(roles...), gate, IdempotencyMiddleware(a.IdempotencyStore))).Methods(method)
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
		Chain(handleMetrics(a), authed, RequireRoles(adminOnly...)), handleMetrics(a))).Methods(http.MethodGet)

	// -------------------------------------------------------------- me ---
	route("/v1/auth/me", handleMe(a), http.MethodGet, allRoles...)
	route("/v1/auth/password/change", handleChangePassword(a), http.MethodPost, allRoles...)
	route("/v1/auth/logout", handleLogout(a), http.MethodPost, allRoles...)
	route("/v1/auth/mfa/status", handleMFAStatus(a), http.MethodGet, allRoles...)
	route("/v1/auth/mfa/setup", handleMFASetup(a), http.MethodPost, allRoles...)
	route("/v1/auth/mfa/enable", handleMFAEnable(a), http.MethodPost, allRoles...)
	route("/v1/auth/mfa/disable", handleMFADisable(a), http.MethodPost, allRoles...)
	authRoute("/v1/auth/mfa/recovery-codes", handleMFARecoveryCodes(a), http.MethodPost, allRoles...)

	// ---------------------------------------------- my school (signed-in user) ---
	route("/v1/schools/{school_id}/me/classes", handleMyClasses(a), http.MethodGet, model.RoleAdmin, model.RoleTeacher)
	route("/v1/schools/{school_id}/me/timetable", handleMyTimetable(a), http.MethodGet, model.RoleAdmin, model.RoleTeacher)
	route("/v1/schools/{school_id}/me/children", handleMyChildren(a), http.MethodGet, model.RoleAdmin, model.RoleParent)
	route("/v1/schools/{school_id}/me/leave-requests", handleMyLeave(a), http.MethodGet, allRoles...)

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
	route("/v1/schools/{school_id}/users/{user_id}/deactivate", handleSetUserActive(a, false), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/users/{user_id}/activate", handleSetUserActive(a, true), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/users/{user_id}/mfa/reset", handleResetUserMFA(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/users/{user_id}/unlock", handleUnlockUser(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/users/{user_id}/invite", handleResendInvite(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/notifications", handleListNotifications(a), http.MethodGet, staff...)

	// -------------------------------------------------------- principals ---
	route("/v1/schools/{school_id}/principals", handleCreatePrincipal(a), http.MethodPost, model.RoleAdmin)
	route("/v1/schools/{school_id}/accountants", handleCreateAccountant(a), http.MethodPost, staff...)

	// ----------------------------------------------------------- parents ---
	route("/v1/schools/{school_id}/parents", handleCreateParent(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/parents/{parent_id}/children", handleListParentChildren(a), http.MethodGet, staffTeachersAndParents...)
	route("/v1/schools/{school_id}/parents/{parent_id}/children/{student_id}", handleLinkParentChild(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/parents/{parent_id}/children/{student_id}", handleUnlinkParentChild(a), http.MethodDelete, staff...)

	// ----------------------------------------------------------- classes ---
	route("/v1/schools/{school_id}/classes", handleCreateClass(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/classes", handleListClasses(a), http.MethodGet, staffTeachersAndAccountant...)
	bulkRoute("/v1/schools/{school_id}/classes/divisions", handleCreateDivisions(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/grades", handleListGrades(a), http.MethodGet, allRoles...)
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
	route("/v1/schools/{school_id}/classes/{class_id}/subjects", handleListClassSubjects(a), http.MethodGet, staffAndTeachers...)
	route("/v1/schools/{school_id}/classes/{class_id}/subjects/{class_subject_id}", handleRemoveClassSubject(a), http.MethodDelete, staff...)

	// ---------------------------------------------------------- teachers ---
	route("/v1/schools/{school_id}/teachers", handleCreateTeacher(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/teachers", handleListTeachers(a), http.MethodGet, staff...)
	route("/v1/schools/{school_id}/teachers/{teacher_id}", handleGetTeacher(a), http.MethodGet, staff...)
	route("/v1/schools/{school_id}/teachers/{teacher_id}", handleUpdateTeacher(a), http.MethodPut, staff...)
	route("/v1/schools/{school_id}/teachers/{teacher_id}", handleDeleteTeacher(a), http.MethodDelete, staff...)

	// ---------------------------------------------------------- students ---
	route("/v1/schools/{school_id}/students", handleCreateStudent(a), http.MethodPost, staff...)
	bulkRoute("/v1/schools/{school_id}/students/bulk-import", handleBulkImportStudents(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/students/search", handleSearchStudents(a), http.MethodGet, staffTeachersAndAccountant...)
	route("/v1/schools/{school_id}/students", handleListStudents(a), http.MethodGet, staffTeachersAndAccountant...)
	route("/v1/schools/{school_id}/students/{student_id}", handleGetStudent(a), http.MethodGet, allRoles...)
	route("/v1/schools/{school_id}/students/{student_id}", handleUpdateStudent(a), http.MethodPut, staff...)
	route("/v1/schools/{school_id}/students/{student_id}", handleDeleteStudent(a), http.MethodDelete, staff...)

	// -------------------------------------------------------- attendance ---
	route("/v1/schools/{school_id}/attendance", handleMarkAttendance(a), http.MethodPost, staffAndTeachers...)
	bulkRoute("/v1/schools/{school_id}/attendance/bulk", handleMarkAttendanceBulk(a), http.MethodPost, staffAndTeachers...)
	route("/v1/schools/{school_id}/attendance/{attendance_id}", handleDeleteAttendance(a), http.MethodDelete, staffAndTeachers...)
	route("/v1/schools/{school_id}/classes/{class_id}/attendance", handleGetClassAttendance(a), http.MethodGet, staffAndTeachers...)
	route("/v1/schools/{school_id}/students/{student_id}/attendance", handleGetStudentAttendance(a), http.MethodGet, anyRole...)
	route("/v1/schools/{school_id}/students/{student_id}/attendance/summary", handleGetStudentAttendanceSummary(a), http.MethodGet, anyRole...)
	route("/v1/schools/{school_id}/students/{student_id}/attendance/export.csv", handleExportAttendanceCSV(a), http.MethodGet, anyRole...)

	// -------------------------------------------------------------- exams ---
	route("/v1/schools/{school_id}/exams", handleCreateExam(a), http.MethodPost, staffAndTeachers...)
	route("/v1/schools/{school_id}/classes/{class_id}/exams", handleListClassExams(a), http.MethodGet, anyRole...)
	route("/v1/schools/{school_id}/exams/{exam_id}", handleGetExam(a), http.MethodGet, staffAndTeachers...)
	route("/v1/schools/{school_id}/exams/{exam_id}", handleDeleteExam(a), http.MethodDelete, staffAndTeachers...)
	route("/v1/schools/{school_id}/exams/{exam_id}", handleUpdateExam(a), http.MethodPut, staffAndTeachers...)
	route("/v1/schools/{school_id}/exams/{exam_id}/results", handleRecordExamResult(a), http.MethodPost, staffAndTeachers...)
	bulkRoute("/v1/schools/{school_id}/exams/{exam_id}/results/bulk", handleRecordExamResultsBulk(a), http.MethodPost, staffAndTeachers...)
	route("/v1/schools/{school_id}/exams/{exam_id}/results", handleListExamResults(a), http.MethodGet, staffAndTeachers...)
	route("/v1/schools/{school_id}/exams/{exam_id}/results/{result_id}", handleUpdateExamResult(a), http.MethodPut, staffAndTeachers...)
	route("/v1/schools/{school_id}/exams/{exam_id}/results/{result_id}", handleDeleteExamResult(a), http.MethodDelete, staffAndTeachers...)
	route("/v1/schools/{school_id}/exams/{exam_id}/publish", handlePublishExam(a, true), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/exams/{exam_id}/unpublish", handlePublishExam(a, false), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/students/{student_id}/remarks", handleSaveRemark(a), http.MethodPut, staffAndTeachers...)
	route("/v1/schools/{school_id}/students/{student_id}/marksheet", handleGetMarksheet(a), http.MethodGet, anyRole...)
	route("/v1/schools/{school_id}/students/{student_id}/marksheet/report", handleGetMarksheetReport(a), http.MethodGet, anyRole...)
	route("/v1/schools/{school_id}/students/{student_id}/marksheet/pdf", handleGetMarksheetPDF(a), http.MethodGet, anyRole...)
	route("/v1/schools/{school_id}/students/{student_id}/marks/export.csv", handleExportMarksCSV(a), http.MethodGet, anyRole...)

	// ---------------------------------------------------------- calendar ---
	route("/v1/schools/{school_id}/academic-years", handleCreateAcademicYear(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/academic-years", handleListAcademicYears(a), http.MethodGet, staffTeachersAndAccountant...)
	route("/v1/schools/{school_id}/academic-years/{year_id}/terms", handleCreateTerm(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/academic-years/{year_id}/terms", handleListTerms(a), http.MethodGet, staffAndTeachers...)
	route("/v1/schools/{school_id}/academic-years/{year_id}/terms/{term_id}", handleUpdateTerm(a), http.MethodPut, staff...)
	route("/v1/schools/{school_id}/academic-years/{year_id}/terms/{term_id}", handleDeleteTerm(a), http.MethodDelete, staff...)
	route("/v1/schools/{school_id}/holidays", handleCreateHoliday(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/holidays", handleListHolidays(a), http.MethodGet, staffAndTeachers...)
	route("/v1/schools/{school_id}/holidays/{holiday_id}", handleUpdateHoliday(a), http.MethodPut, staff...)
	route("/v1/schools/{school_id}/holidays/{holiday_id}", handleDeleteHoliday(a), http.MethodDelete, staff...)

	// -------------------------------------------------------- operations ---
	route("/v1/schools/{school_id}/timetable", handleUpsertTimetable(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/classes/{class_id}/timetable", handleListTimetable(a), http.MethodGet, anyRole...)
	route("/v1/schools/{school_id}/homework", handleCreateHomework(a), http.MethodPost, staffAndTeachers...)
	route("/v1/schools/{school_id}/classes/{class_id}/homework", handleListHomework(a), http.MethodGet, anyRole...)
	route("/v1/schools/{school_id}/homework/{homework_id}", handleUpdateHomework(a), http.MethodPut, staffAndTeachers...)
	route("/v1/schools/{school_id}/homework/{homework_id}", handleDeleteHomework(a), http.MethodDelete, staffAndTeachers...)
	route("/v1/schools/{school_id}/leave-requests", handleSubmitLeave(a), http.MethodPost, anyRole...)
	route("/v1/schools/{school_id}/leave-requests", handleListLeave(a), http.MethodGet, staff...)
	route("/v1/schools/{school_id}/leave-requests/{leave_id}/review", handleReviewLeave(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/announcements", handlePublishAnnouncement(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/announcements", handleListAnnouncements(a), http.MethodGet, allRoles...)
	route("/v1/schools/{school_id}/announcements/{announcement_id}", handleUpdateAnnouncement(a), http.MethodPut, staff...)
	route("/v1/schools/{school_id}/announcements/{announcement_id}", handleDeleteAnnouncement(a), http.MethodDelete, staff...)
	route("/v1/schools/{school_id}/teacher-attendance", handleMarkTeacherAttendance(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/teacher-attendance", handleListTeacherAttendance(a), http.MethodGet, staff...)
	route("/v1/schools/{school_id}/promotions", handleRecordPromotion(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/promotions", handleListPromotions(a), http.MethodGet, staff...)
	bulkRoute("/v1/schools/{school_id}/promotions/bulk", handlePromoteClass(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/settings", handleGetSettings(a), http.MethodGet, allRoles...)
	route("/v1/schools/{school_id}/settings", handleUpdateSettings(a), http.MethodPut, staff...)
	route("/v1/schools/{school_id}/alerts", handleSchoolAlerts(a), http.MethodGet, staff...)

	// -------------------------------------------------------------- fees ---
	route("/v1/schools/{school_id}/fee-items", handleCreateFeeItem(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/fee-items", handleListFeeItems(a), http.MethodGet, staffAndAccountant...)
	route("/v1/schools/{school_id}/fee-items/{fee_item_id}", handleUpdateFeeItem(a), http.MethodPut, staff...)
	route("/v1/schools/{school_id}/fee-items/{fee_item_id}", handleDeleteFeeItem(a), http.MethodDelete, staff...)
	route("/v1/schools/{school_id}/student-fees", handleAssignStudentFee(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/students/{student_id}/fees", handleListStudentFees(a), http.MethodGet, feeReaders...)
	route("/v1/schools/{school_id}/student-fees/{student_fee_id}/payments", handleRecordFeePayment(a), http.MethodPost, staffAndAccountant...)

	route("/v1/schools/{school_id}/fee-policy", handleGetFeePolicy(a), http.MethodGet, staffAndAccountant...)
	route("/v1/schools/{school_id}/fee-policy", handlePutFeePolicy(a), http.MethodPut, staff...)
	route("/v1/schools/{school_id}/fee-plans", handleCreateFeePlan(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/fee-plans", handleListFeePlans(a), http.MethodGet, staffAndAccountant...)
	route("/v1/schools/{school_id}/fee-plans/{fee_plan_id}", handleDeleteFeePlan(a), http.MethodDelete, staff...)
	bulkRoute("/v1/schools/{school_id}/fee-plans/{fee_plan_id}/generate", handleGenerateFeePlan(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/concession-types", handleCreateConcessionType(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/concession-types", handleListConcessionTypes(a), http.MethodGet, staffAndAccountant...)
	route("/v1/schools/{school_id}/concession-types/{concession_type_id}", handleDeleteConcessionType(a), http.MethodDelete, staff...)
	route("/v1/schools/{school_id}/students/{student_id}/concessions", handleGrantConcession(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/students/{student_id}/concessions", handleListStudentConcessions(a), http.MethodGet, staffAndAccountant...)
	route("/v1/schools/{school_id}/students/{student_id}/concessions/{concession_id}", handleRevokeConcession(a), http.MethodDelete, staff...)
	bulkRoute("/v1/schools/{school_id}/students/{student_id}/payments", handleCollectPayment(a), http.MethodPost, staffAndAccountant...)
	route("/v1/schools/{school_id}/students/{student_id}/payments", handleListStudentPayments(a), http.MethodGet, feeReaders...)
	route("/v1/schools/{school_id}/payments", handleDayBook(a), http.MethodGet, staffAndAccountant...)
	route("/v1/schools/{school_id}/payments/{payment_id}/receipt", handleGetReceipt(a, false), http.MethodGet, feeReaders...)
	route("/v1/schools/{school_id}/payments/{payment_id}/receipt.pdf", handleGetReceipt(a, true), http.MethodGet, feeReaders...)
	route("/v1/schools/{school_id}/payments/{payment_id}/reverse", handleReversePayment(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/student-fees/{student_fee_id}/waive", handleWaiveFee(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/fees/late-fees/apply", handleApplyLateFees(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/fees/outstanding", handleOutstanding(a), http.MethodGet, staffAndAccountant...)

	// --------------------------------------------------------- compliance ---
	route("/v1/schools/{school_id}/consents", handleRecordConsent(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/students/{student_id}/consents", handleListConsents(a), http.MethodGet, anyRole...)
	route("/v1/schools/{school_id}/students/{student_id}/export", handleExportStudentData(a), http.MethodGet, staff...)
	route("/v1/schools/{school_id}/retention-policy", handleGetRetentionPolicy(a), http.MethodGet, staff...)
	route("/v1/schools/{school_id}/retention-policy", handleUpsertRetentionPolicy(a), http.MethodPut, staff...)

	// ---------------------------------------------------------- analytics ---
	route("/v1/schools/{school_id}/analytics/dashboard", handleSchoolDashboard(a), http.MethodGet, staff...)

	// ------------------------------------------------------------ grading ---
	route("/v1/schools/{school_id}/grading-bands", handleCreateGradingBand(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/grading-bands", handleListGradingBands(a), http.MethodGet, staffAndTeachers...)
	route("/v1/schools/{school_id}/grading-bands/{band_id}", handleUpdateGradingBand(a), http.MethodPut, staff...)
	route("/v1/schools/{school_id}/grading-bands/{band_id}", handleDeleteGradingBand(a), http.MethodDelete, staff...)

	// -------------------------------------------------------------- audit ---
	route("/v1/schools/{school_id}/audit-logs", handleListAuditLogs(a), http.MethodGet, staff...)

	return router
}
