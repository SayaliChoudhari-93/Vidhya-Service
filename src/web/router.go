package web

import (
	"net/http"

	"github.com/gorilla/mux"

	"vidhya-service/src/app"
	"vidhya-service/src/model"
	"vidhya-service/src/platform/metrics"
	"vidhya-service/src/requestid"
)

// staff is the set of roles that can manage a school's academic/RBAC data.
var staff = []model.Role{model.RoleAdmin, model.RolePrincipal}

// staffAndTeachers additionally includes teachers.
var staffAndTeachers = []model.Role{model.RoleAdmin, model.RolePrincipal, model.RoleTeacher}

// anyRole includes every role for read endpoints with handler-level narrowing.
var anyRole = []model.Role{model.RoleAdmin, model.RolePrincipal, model.RoleTeacher, model.RoleStudent, model.RoleParent}

// NewRouter builds the full HTTP routing table for Vidhya Service.
func NewRouter(a *app.App) *mux.Router { //nolint:funlen // route table is intentionally linear and easy to scan
	router := mux.NewRouter().StrictSlash(true)
	router.Use(requestid.Middleware)
	router.Use(metrics.Global().Wrap)
	router.Use(CORSMiddleware(a.Config.Server.AllowedOrigins))

	api := router.PathPrefix(a.Config.Server.URLPrefix).Subrouter()

	// ---------------------------------------------------------- public ---
	api.Handle("/health", handleHealth(a)).Methods(http.MethodGet)
	api.HandleFunc("/version", handleVersion).Methods(http.MethodGet)
	api.Handle("/metrics", handleMetrics()).Methods(http.MethodGet)
	api.Handle("/v1/auth/login", handleLogin(a)).Methods(http.MethodPost)
	api.Handle("/v1/auth/refresh", handleRefresh(a)).Methods(http.MethodPost)
	api.Handle("/v1/auth/password-reset/request", handlePasswordResetRequest(a)).Methods(http.MethodPost)
	api.Handle("/v1/auth/password-reset/confirm", handlePasswordResetConfirm(a)).Methods(http.MethodPost)
	api.Handle("/v1/auth/mfa/status", handleMFAStatus(a)).Methods(http.MethodGet)

	authed := AuthMiddleware(a.JWTIssuer)

	route := func(path string, handler http.Handler, method string, roles ...model.Role) {
		api.Handle(path, Chain(handler, authed, RequireRoles(roles...))).Methods(method)
	}

	bulkRoute := func(path string, handler http.Handler, method string, roles ...model.Role) {
		api.Handle(path, Chain(handler, authed, RequireRoles(roles...), IdempotencyMiddleware(a.IdempotencyStore))).Methods(method)
	}

	// -------------------------------------------------------------- me ---
	route("/v1/auth/me", handleMe(a), http.MethodGet, anyRole...)
	route("/v1/auth/password/change", handleChangePassword(a), http.MethodPost, anyRole...)

	// ---------------------------------------------------------- schools ---
	route("/v1/schools", handleCreateSchool(a), http.MethodPost, model.RoleAdmin)
	route("/v1/schools", handleListSchools(a), http.MethodGet, model.RoleAdmin)
	route("/v1/schools/{school_id}", handleGetSchool(a), http.MethodGet, anyRole...)
	route("/v1/schools/{school_id}", handleUpdateSchool(a), http.MethodPut, model.RoleAdmin, model.RolePrincipal)
	route("/v1/schools/{school_id}", handleDeleteSchool(a), http.MethodDelete, model.RoleAdmin)

	// -------------------------------------------------------- principals ---
	route("/v1/schools/{school_id}/principals", handleCreatePrincipal(a), http.MethodPost, model.RoleAdmin)

	// ----------------------------------------------------------- parents ---
	route("/v1/schools/{school_id}/parents", handleCreateParent(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/parents/{parent_id}/children", handleListParentChildren(a), http.MethodGet, anyRole...)
	route("/v1/schools/{school_id}/parents/{parent_id}/children/{student_id}", handleLinkParentChild(a), http.MethodPost, staff...)

	// ----------------------------------------------------------- classes ---
	route("/v1/schools/{school_id}/classes", handleCreateClass(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/classes", handleListClasses(a), http.MethodGet, staffAndTeachers...)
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
	route("/v1/schools/{school_id}/teachers/{teacher_id}", handleDeleteTeacher(a), http.MethodDelete, staff...)

	// ---------------------------------------------------------- students ---
	route("/v1/schools/{school_id}/students", handleCreateStudent(a), http.MethodPost, staff...)
	bulkRoute("/v1/schools/{school_id}/students/bulk-import", handleBulkImportStudents(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/students", handleListStudents(a), http.MethodGet, staffAndTeachers...)
	route("/v1/schools/{school_id}/students/{student_id}", handleGetStudent(a), http.MethodGet, anyRole...)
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
	route("/v1/schools/{school_id}/exams/{exam_id}/results", handleRecordExamResult(a), http.MethodPost, staffAndTeachers...)
	bulkRoute("/v1/schools/{school_id}/exams/{exam_id}/results/bulk", handleRecordExamResultsBulk(a), http.MethodPost, staffAndTeachers...)
	route("/v1/schools/{school_id}/exams/{exam_id}/results", handleListExamResults(a), http.MethodGet, staffAndTeachers...)
	route("/v1/schools/{school_id}/students/{student_id}/marksheet", handleGetMarksheet(a), http.MethodGet, anyRole...)
	route("/v1/schools/{school_id}/students/{student_id}/marksheet/report", handleGetMarksheetReport(a), http.MethodGet, anyRole...)
	route("/v1/schools/{school_id}/students/{student_id}/marksheet/pdf", handleGetMarksheetPDF(a), http.MethodGet, anyRole...)
	route("/v1/schools/{school_id}/students/{student_id}/marks/export.csv", handleExportMarksCSV(a), http.MethodGet, anyRole...)

	// ---------------------------------------------------------- calendar ---
	route("/v1/schools/{school_id}/academic-years", handleCreateAcademicYear(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/academic-years", handleListAcademicYears(a), http.MethodGet, staffAndTeachers...)
	route("/v1/schools/{school_id}/academic-years/{year_id}/terms", handleCreateTerm(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/academic-years/{year_id}/terms", handleListTerms(a), http.MethodGet, staffAndTeachers...)
	route("/v1/schools/{school_id}/holidays", handleCreateHoliday(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/holidays", handleListHolidays(a), http.MethodGet, staffAndTeachers...)

	// -------------------------------------------------------- operations ---
	route("/v1/schools/{school_id}/timetable", handleUpsertTimetable(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/classes/{class_id}/timetable", handleListTimetable(a), http.MethodGet, anyRole...)
	route("/v1/schools/{school_id}/homework", handleCreateHomework(a), http.MethodPost, staffAndTeachers...)
	route("/v1/schools/{school_id}/classes/{class_id}/homework", handleListHomework(a), http.MethodGet, anyRole...)
	route("/v1/schools/{school_id}/leave-requests", handleSubmitLeave(a), http.MethodPost, anyRole...)
	route("/v1/schools/{school_id}/leave-requests", handleListLeave(a), http.MethodGet, staff...)
	route("/v1/schools/{school_id}/leave-requests/{leave_id}/review", handleReviewLeave(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/announcements", handlePublishAnnouncement(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/announcements", handleListAnnouncements(a), http.MethodGet, anyRole...)
	route("/v1/schools/{school_id}/teacher-attendance", handleMarkTeacherAttendance(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/teacher-attendance", handleListTeacherAttendance(a), http.MethodGet, staff...)
	route("/v1/schools/{school_id}/promotions", handleRecordPromotion(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/promotions", handleListPromotions(a), http.MethodGet, staff...)

	// -------------------------------------------------------------- fees ---
	route("/v1/schools/{school_id}/fee-items", handleCreateFeeItem(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/fee-items", handleListFeeItems(a), http.MethodGet, staff...)
	route("/v1/schools/{school_id}/student-fees", handleAssignStudentFee(a), http.MethodPost, staff...)
	route("/v1/schools/{school_id}/students/{student_id}/fees", handleListStudentFees(a), http.MethodGet, anyRole...)
	route("/v1/schools/{school_id}/student-fees/{student_fee_id}/payments", handleRecordFeePayment(a), http.MethodPost, staff...)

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
