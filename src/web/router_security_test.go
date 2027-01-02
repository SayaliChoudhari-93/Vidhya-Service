package web

import (
	"net/http"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
)

// publicRoutes is the complete allow-list of unauthenticated endpoints.
// Adding to it requires security review (see docs/engineering/RULES.md).
var publicRoutes = map[string]bool{
	"GET /health":                          true,
	"GET /version":                         true,
	"GET /livez":                           true,
	"GET /readyz":                          true,
	"POST /v1/auth/login":                  true,
	"POST /v1/auth/mfa/verify":             true,
	"POST /v1/auth/refresh":                true,
	"POST /v1/auth/password-reset/request": true,
	"POST /v1/auth/password-reset/confirm": true,
	// A signed play link for one user and one video, re-checked on every
	// request (services/learning OpenStream).
	"GET /v1/media/videos/{token}": true,
}

type routeInfo struct{ Method, Path string }

func (r routeInfo) key() string { return r.Method + " " + r.Path }

func listRoutes(t *testing.T, h http.Handler) []routeInfo {
	t.Helper()
	var out []routeInfo
	router := h.(*mux.Router)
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
			out = append(out, routeInfo{Method: m, Path: strings.TrimPrefix(tpl, prefix)})
		}
		return nil
	}))
	sort.Slice(out, func(i, j int) bool { return out[i].key() < out[j].key() })
	return out
}

var pathVar = regexp.MustCompile(`\{([a-z_]+)\}`)

func fillPath(path, schoolID string) string {
	return pathVar.ReplaceAllStringFunc(path, func(v string) string {
		if v == "{school_id}" {
			return schoolID
		}
		return "00000000-0000-0000-0000-000000000000"
	})
}

// TestEveryProtectedRouteRequiresAuthentication is the safety net that
// makes "security of an API can not be compromised" testable: any new route
// that forgets authentication fails CI.
func TestEveryProtectedRouteRequiresAuthentication(t *testing.T) {
	e := newTestEnv(t, nil)
	routes := listRoutes(t, e.h)
	require.Greater(t, len(routes), 90)
	for _, r := range routes {
		if publicRoutes[r.key()] {
			continue
		}
		path := fillPath(r.Path, "11111111-1111-1111-1111-111111111111")
		for name, tok := range map[string]string{"none": "", "garbage": "not.a.jwt", "alg-none": "eyJhbGciOiJub25lIn0.eyJzdWIiOiJ4In0."} {
			res := e.req(r.Method, path, tok, nil)
			require.Equal(t, http.StatusUnauthorized, res.Code, "%s with %s token must be 401, got %d", r.key(), name, res.Code)
		}
	}
	for k := range publicRoutes {
		found := false
		for _, r := range routes {
			found = found || r.key() == k
		}
		require.True(t, found, "public route %s no longer exists; update the allow-list", k)
	}
}

func rolesString(roles []model.Role) string {
	s := make([]string, len(roles))
	for i, r := range roles {
		s[i] = string(r)
	}
	sort.Strings(s)
	return strings.Join(s, ",")
}

// observedRBAC calls every protected route as each role and records which
// roles get past RequireRoles (anything other than the RBAC 403).
func observedRBAC(t *testing.T) map[string]string {
	e := newTestEnv(t, nil)
	w := e.seedSchool("RBAC")
	users := map[model.Role]string{
		model.RoleAdmin: e.adminID, model.RolePrincipal: w.Principal, model.RoleTeacher: w.Teacher1,
		model.RoleStudent: w.Student1, model.RoleParent: w.Parent1, model.RoleAccountant: w.Accountant,
	}
	// STAFF holds every catalogue permission for every division, so the
	// matrix shows the most a custom role can ever reach.
	all := []model.Permission{}
	for _, p := range model.Catalogue {
		all = append(all, p.Key)
	}
	users[model.RoleStaff] = e.staffUser(w, "Rbac")
	e.assign(w, users[model.RoleStaff], e.customRole(w, "Everything", all...))
	out := map[string]string{}
	for _, r := range listRoutes(t, e.h) {
		if publicRoutes[r.key()] {
			continue
		}
		var allowed []model.Role
		for role, uid := range users {
			res := e.req(r.Method, fillPath(r.Path, w.SchoolID), e.tokenFor(uid), nil)
			deniedByRBAC := res.Code == http.StatusForbidden && strings.Contains(res.Body.String(), "is not permitted")
			if !deniedByRBAC {
				allowed = append(allowed, role)
			}
		}
		out[r.key()] = rolesString(allowed)
	}
	return out
}

// expectedRBAC is the APPROVED role policy for every protected endpoint.
// It is the single, reviewable source of truth for "who can call what":
// any change to a route's roles fails TestRBACPolicyMatrix until this table
// is updated in the same pull request (and so gets reviewed).
// Regenerate after an intentional change with:
//
//	GEN=1 go test ./src/web -run TestGenRBACMatrix -v
var expectedRBAC = map[string]string{
	// Legal compliance (DATA-10..DATA-13, legal-compliance.md).
	"PUT /v1/schools/{school_id}/users/{user_id}/police-verification":               "ADMIN,PRINCIPAL",
	"GET /v1/schools/{school_id}/police-verifications/missing":                      "ADMIN,PRINCIPAL",
	"GET /v1/schools/{school_id}/admission-register":                                "ADMIN,PRINCIPAL",
	"GET /v1/schools/{school_id}/fees/approvals/{year_id}":                          "ACCOUNTANT,ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/fees/approvals/{year_id}":                         "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/fees/approvals/{year_id}/unlock":                  "ADMIN",
	"POST /v1/schools/{school_id}/students/{student_id}/consents/parent":            "ADMIN,PARENT",
	"GET /v1/schools/{school_id}/students/{student_id}/consents/history":            "ADMIN,PARENT,PRINCIPAL",
	"POST /v1/schools/{school_id}/privacy-notices":                                  "ADMIN,PRINCIPAL",
	"GET /v1/schools/{school_id}/privacy-notices":                                   "ADMIN,PRINCIPAL",
	"GET /v1/schools/{school_id}/privacy-notice":                                    "ACCOUNTANT,ADMIN,PARENT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"POST /v1/schools/{school_id}/data-requests":                                    "ACCOUNTANT,ADMIN,PARENT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/data-requests":                                     "ADMIN,PRINCIPAL",
	"GET /v1/schools/{school_id}/me/data-requests":                                  "ACCOUNTANT,ADMIN,PARENT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/data-requests/{request_id}":                        "ACCOUNTANT,ADMIN,PARENT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"POST /v1/schools/{school_id}/data-requests/{request_id}/status":                "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/security-incidents":                               "ADMIN,PRINCIPAL",
	"GET /v1/schools/{school_id}/security-incidents":                                "ADMIN,PRINCIPAL",
	"GET /v1/schools/{school_id}/security-incidents/{incident_id}":                  "ADMIN,PRINCIPAL",
	"PUT /v1/schools/{school_id}/security-incidents/{incident_id}":                  "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/security-incidents/{incident_id}/notify-families": "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/child-protection-concerns":                        "ACCOUNTANT,ADMIN,PRINCIPAL,STAFF,TEACHER",
	"GET /v1/schools/{school_id}/child-protection-concerns":                         "ADMIN,PRINCIPAL,TEACHER",
	"GET /v1/schools/{school_id}/child-protection-concerns/{concern_id}":            "ADMIN,PRINCIPAL,TEACHER",
	"POST /v1/schools/{school_id}/child-protection-concerns/{concern_id}/status":    "ADMIN,PRINCIPAL,TEACHER",
	// Complaint box (owner's decision): everyone at the school files and
	// follows their own; the principal, trustees (STAFF with
	// complaints.handle for all divisions) and the platform admin read the
	// box. TEACHER and ACCOUNTANT open only their own complaint (the
	// service answers 404 otherwise); the admin reads but never acts.
	// Family concerns: parents, teachers and the principal; the service
	// decides which concerns each may see (class teacher, raiser, parents).
	"POST /v1/schools/{school_id}/students/{student_id}/family-concerns":        "ADMIN,PARENT,PRINCIPAL,TEACHER",
	"GET /v1/schools/{school_id}/family-concerns":                               "ADMIN,PARENT,PRINCIPAL,TEACHER",
	"GET /v1/schools/{school_id}/family-concerns/{family_concern_id}":           "ADMIN,PARENT,PRINCIPAL,TEACHER",
	"POST /v1/schools/{school_id}/family-concerns/{family_concern_id}/messages": "ADMIN,PARENT,PRINCIPAL,TEACHER",
	"POST /v1/schools/{school_id}/family-concerns/{family_concern_id}/close":    "ADMIN,PARENT,PRINCIPAL,TEACHER",
	"POST /v1/schools/{school_id}/complaints":                                   "ACCOUNTANT,PARENT,STAFF,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/me/complaints":                                 "ACCOUNTANT,PARENT,STAFF,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/complaints":                                    "ADMIN,PRINCIPAL,STAFF",
	"GET /v1/schools/{school_id}/complaints/people":                             "ACCOUNTANT,PARENT,STAFF,STUDENT,TEACHER",
	"POST /v1/schools/{school_id}/emergencies":                                  "ACCOUNTANT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/emergencies":                                   "ACCOUNTANT,ADMIN,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/emergencies/people":                            "ACCOUNTANT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/emergencies/{emergency_id}":                    "ACCOUNTANT,ADMIN,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"POST /v1/schools/{school_id}/emergencies/{emergency_id}/acknowledge":       "ACCOUNTANT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"POST /v1/schools/{school_id}/emergencies/{emergency_id}/people":            "ACCOUNTANT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"POST /v1/schools/{school_id}/emergencies/{emergency_id}/close":             "ACCOUNTANT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	// Learning: each role sees only its share (services/learning).
	"GET /v1/schools/{school_id}/syllabi":                                    "ADMIN,PARENT,PRINCIPAL,STUDENT,TEACHER",
	"POST /v1/schools/{school_id}/syllabi":                                   "PRINCIPAL",
	"GET /v1/schools/{school_id}/syllabi/{syllabus_id}":                      "ADMIN,PARENT,PRINCIPAL,STUDENT,TEACHER",
	"PUT /v1/schools/{school_id}/syllabi/{syllabus_id}":                      "PRINCIPAL",
	"DELETE /v1/schools/{school_id}/syllabi/{syllabus_id}":                   "PRINCIPAL",
	"PUT /v1/schools/{school_id}/syllabi/{syllabus_id}/file":                 "PRINCIPAL",
	"GET /v1/schools/{school_id}/syllabi/{syllabus_id}/file":                 "ADMIN,PARENT,PRINCIPAL,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/learning/courses":                           "ADMIN,PARENT,PRINCIPAL,STUDENT,TEACHER",
	"POST /v1/schools/{school_id}/learning/courses":                          "PRINCIPAL,TEACHER",
	"GET /v1/schools/{school_id}/learning/courses/{course_id}":               "ADMIN,PARENT,PRINCIPAL,STUDENT,TEACHER",
	"PUT /v1/schools/{school_id}/learning/courses/{course_id}":               "PRINCIPAL,TEACHER",
	"POST /v1/schools/{school_id}/learning/courses/{course_id}/videos":       "PRINCIPAL,TEACHER",
	"PUT /v1/schools/{school_id}/learning/videos/{video_id}":                 "PRINCIPAL,TEACHER",
	"DELETE /v1/schools/{school_id}/learning/videos/{video_id}":              "PRINCIPAL,TEACHER",
	"PUT /v1/schools/{school_id}/learning/videos/{video_id}/file":            "PRINCIPAL,TEACHER",
	"POST /v1/schools/{school_id}/learning/videos/{video_id}/play":           "ADMIN,PARENT,PRINCIPAL,STUDENT,TEACHER",
	"POST /v1/schools/{school_id}/learning/videos/{video_id}/progress":       "STUDENT",
	"GET /v1/schools/{school_id}/learning/enrolments":                        "ACCOUNTANT,ADMIN,PARENT,PRINCIPAL,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/students/{student_id}/certificates":         "ADMIN,PARENT,PRINCIPAL,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/learning/certificates/{certificate_id}/pdf": "ADMIN,PARENT,PRINCIPAL,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/students/{student_id}/learning":             "ADMIN,PARENT,PRINCIPAL,STUDENT,TEACHER",
	"GET /v1/learning/courses":                                               "ADMIN",
	"POST /v1/learning/courses":                                              "ADMIN",
	"GET /v1/learning/courses/{course_id}":                                   "ADMIN",
	"PUT /v1/learning/courses/{course_id}":                                   "ADMIN",
	"POST /v1/learning/courses/{course_id}/videos":                           "ADMIN",
	"PUT /v1/learning/videos/{video_id}":                                     "ADMIN",
	"DELETE /v1/learning/videos/{video_id}":                                  "ADMIN",
	"PUT /v1/learning/videos/{video_id}/file":                                "ADMIN",
	"POST /v1/learning/videos/{video_id}/play":                               "ADMIN",
	// The Premium package: the admin sets it, the principal reads it.
	"GET /v1/schools/{school_id}/premium-package":                            "ADMIN,PRINCIPAL",
	"PUT /v1/schools/{school_id}/premium-package":                            "ADMIN",
	"GET /v1/learning/premium-packages":                                      "ADMIN",
	"GET /v1/learning/premium-package-prices":                                "ADMIN",
	"PUT /v1/learning/premium-package-prices":                                "ADMIN",
	"PUT /v1/schools/{school_id}/premium-package/prices":                     "ADMIN",
	"GET /v1/schools/{school_id}/premium-package/orders":                     "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/premium-package/orders":                    "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/premium-package/orders/{order_id}/payment": "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/premium-package/orders/{order_id}/cancel":  "ADMIN,PRINCIPAL",
	"GET /v1/learning/premium-package-orders":                                "ADMIN",
	"POST /v1/learning/premium-package-orders/{order_id}/approve":            "ADMIN",
	"POST /v1/learning/premium-package-orders/{order_id}/reject":             "ADMIN",
	// Premium Pro: the student (and parent) with the company; only the
	// platform admin decides. No school staff role on any of it.
	"POST /v1/learning/pro/courses/{course_id}/enrolments":                                          "STUDENT",
	"GET /v1/learning/pro/my-enrolments":                                                            "PARENT,STUDENT",
	"POST /v1/learning/pro/enrolments/{enrolment_id}/payment":                                       "PARENT,STUDENT",
	"POST /v1/learning/pro/videos/{video_id}/play":                                                  "STUDENT",
	"POST /v1/learning/pro/videos/{video_id}/progress":                                              "STUDENT",
	"GET /v1/learning/pro-enrolments":                                                               "ADMIN",
	"POST /v1/learning/pro-enrolments/{enrolment_id}/approve":                                       "ADMIN",
	"POST /v1/learning/pro-enrolments/{enrolment_id}/reject":                                        "ADMIN",
	"POST /v1/learning/pro-enrolments/{enrolment_id}/revoke":                                        "ADMIN",
	"GET /v1/schools/{school_id}/complaints/summary":                                                "ADMIN,PRINCIPAL,STAFF",
	"GET /v1/schools/{school_id}/complaints/{complaint_id}":                                         "ACCOUNTANT,ADMIN,PARENT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"POST /v1/schools/{school_id}/complaints/{complaint_id}/status":                                 "PRINCIPAL,STAFF",
	"POST /v1/schools/{school_id}/me/complaints/{complaint_id}/resolve":                             "ACCOUNTANT,PARENT,STAFF,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/complaints/invitees":                                               "PRINCIPAL,STAFF",
	"POST /v1/schools/{school_id}/complaints/{complaint_id}/meetings":                               "PRINCIPAL,STAFF",
	"POST /v1/schools/{school_id}/complaints/{complaint_id}/meetings/{complaint_meeting_id}/cancel": "PRINCIPAL,STAFF",
	"GET /v1/schools/{school_id}/audit-logs/verify":                                                 "ADMIN,PRINCIPAL",
	"GET /v1/schools/{school_id}/students/{student_id}/parents":                                     "ACCOUNTANT,ADMIN,PRINCIPAL,TEACHER",
	"GET /v1/schools/{school_id}/students/{student_id}/sensitive-profile":                           "ACCOUNTANT,ADMIN,PARENT,PRINCIPAL,STUDENT,TEACHER",
	"PUT /v1/schools/{school_id}/students/{student_id}/sensitive-profile":                           "ADMIN,PARENT,PRINCIPAL",
	"POST /v1/schools/{school_id}/students/{student_id}/aadhaar/reveal":                             "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/students/{student_id}/exit":                                       "ADMIN,PRINCIPAL",
	"DELETE /v1/schools/{school_id}/students/{student_id}/exit":                                     "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/users/{user_id}/exit":                                             "ADMIN,PRINCIPAL",
	"DELETE /v1/schools/{school_id}/users/{user_id}/exit":                                           "ADMIN,PRINCIPAL",
	"GET /v1/schools/{school_id}/departures":                                                        "ADMIN,PRINCIPAL",
	"GET /v1/schools/{school_id}/consents/missing":                                                  "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/students/{student_id}/parent-blocks":                              "ADMIN,PRINCIPAL",
	"GET /v1/schools/{school_id}/students/{student_id}/parent-blocks":                               "ADMIN,PRINCIPAL,TEACHER",
	"POST /v1/schools/{school_id}/students/{student_id}/parent-blocks/{block_id}/lift":              "ADMIN,PRINCIPAL",
	// Co-curricular activities (December 2026).
	"GET /v1/schools/{school_id}/activities/categories":                                  "ACCOUNTANT,ADMIN,PARENT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"POST /v1/schools/{school_id}/activities":                                            "ADMIN,PRINCIPAL",
	"GET /v1/schools/{school_id}/activities":                                             "ACCOUNTANT,ADMIN,PARENT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/activities/{activity_id}":                               "ACCOUNTANT,ADMIN,PARENT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"PUT /v1/schools/{school_id}/activities/{activity_id}":                               "ADMIN,PRINCIPAL,STAFF,TEACHER",
	"DELETE /v1/schools/{school_id}/activities/{activity_id}":                            "ADMIN,PRINCIPAL",
	"PUT /v1/schools/{school_id}/activities/{activity_id}/in-charges":                    "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/activities/{activity_id}/publish":                      "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/activities/{activity_id}/cancel":                       "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/activities/{activity_id}/complete":                     "ADMIN,PRINCIPAL,STAFF,TEACHER",
	"POST /v1/schools/{school_id}/activities/{activity_id}/registrations":                "ADMIN,PARENT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/activities/{activity_id}/registrations":                 "ACCOUNTANT,ADMIN,PRINCIPAL,STAFF,TEACHER",
	"DELETE /v1/schools/{school_id}/activities/{activity_id}/registrations/{student_id}": "ADMIN,PARENT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"PUT /v1/schools/{school_id}/activities/{activity_id}/results":                       "ADMIN,PRINCIPAL,STAFF,TEACHER",
	"GET /v1/schools/{school_id}/activities/{activity_id}/results":                       "ACCOUNTANT,ADMIN,PARENT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/me/activities":                                          "ADMIN,PARENT,STUDENT",
	"GET /v1/schools/{school_id}/students/{student_id}/activities":                       "ADMIN,PARENT,PRINCIPAL,STUDENT,TEACHER",
	"POST /v1/schools/{school_id}/fee-plans/{fee_plan_id}/classes":                       "ADMIN,PRINCIPAL",
	"GET /v1/schools/{school_id}/fees/unbilled-divisions":                                "ACCOUNTANT,ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/exams/standard":                                        "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/students/moves":                                        "ADMIN,PRINCIPAL",
	"DELETE /v1/schools/{school_id}":                                                     "ADMIN",
	"DELETE /v1/schools/{school_id}/academic-years/{year_id}/terms/{term_id}":            "ADMIN,PRINCIPAL",
	"DELETE /v1/schools/{school_id}/announcements/{announcement_id}":                     "ADMIN,PRINCIPAL",
	"DELETE /v1/schools/{school_id}/attendance/{attendance_id}":                          "ADMIN,PRINCIPAL,STAFF,TEACHER",
	"DELETE /v1/schools/{school_id}/classes/{class_id}":                                  "ADMIN,PRINCIPAL",
	"DELETE /v1/schools/{school_id}/classes/{class_id}/subjects/{class_subject_id}":      "ADMIN,PRINCIPAL",
	"DELETE /v1/schools/{school_id}/concession-types/{concession_type_id}":               "ADMIN,PRINCIPAL",
	"DELETE /v1/schools/{school_id}/exams/{exam_id}":                                     "ADMIN,PRINCIPAL,TEACHER",
	"DELETE /v1/schools/{school_id}/exams/{exam_id}/results/{result_id}":                 "ADMIN,PRINCIPAL,TEACHER",
	"DELETE /v1/schools/{school_id}/fee-items/{fee_item_id}":                             "ADMIN,PRINCIPAL",
	"DELETE /v1/schools/{school_id}/fee-plans/{fee_plan_id}":                             "ADMIN,PRINCIPAL",
	"DELETE /v1/schools/{school_id}/grading-bands/{band_id}":                             "ADMIN,PRINCIPAL",
	"DELETE /v1/schools/{school_id}/holidays/{holiday_id}":                               "ADMIN,PRINCIPAL",
	"DELETE /v1/schools/{school_id}/homework/{homework_id}":                              "ADMIN,PRINCIPAL,TEACHER",
	"DELETE /v1/schools/{school_id}/parents/{parent_id}/children/{student_id}":           "ADMIN,PRINCIPAL",
	"DELETE /v1/schools/{school_id}/staff/{user_id}/assignments/{assignment_id}":         "ADMIN,PRINCIPAL",
	"DELETE /v1/schools/{school_id}/students/{student_id}":                               "ADMIN,PRINCIPAL",
	"DELETE /v1/schools/{school_id}/students/{student_id}/concessions/{concession_id}":   "ADMIN,PRINCIPAL",
	"DELETE /v1/schools/{school_id}/subjects/{subject_id}":                               "ADMIN,PRINCIPAL",
	"DELETE /v1/schools/{school_id}/teachers/{teacher_id}":                               "ADMIN,PRINCIPAL",
	"GET /metrics":                               "ADMIN",
	"GET /v1/auth/me":                            "ACCOUNTANT,ADMIN,PARENT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"GET /v1/auth/mfa/status":                    "ACCOUNTANT,ADMIN,PARENT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"GET /v1/platform/health":                    "ADMIN",
	"GET /v1/schools":                            "ADMIN",
	"GET /v1/schools/{school_id}":                "ACCOUNTANT,ADMIN,PARENT,PRINCIPAL,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/academic-years": "ACCOUNTANT,ADMIN,PRINCIPAL,TEACHER",
	"GET /v1/schools/{school_id}/academic-years/{year_id}/terms":                             "ACCOUNTANT,ADMIN,PARENT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/alerts":                                                     "ADMIN,PRINCIPAL",
	"GET /v1/schools/{school_id}/analytics/dashboard":                                        "ADMIN,PRINCIPAL,STAFF",
	"GET /v1/schools/{school_id}/announcements":                                              "ACCOUNTANT,ADMIN,PARENT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/audit-logs":                                                 "ADMIN,PRINCIPAL",
	"GET /v1/schools/{school_id}/classes":                                                    "ACCOUNTANT,ADMIN,PRINCIPAL,STAFF,TEACHER",
	"GET /v1/schools/{school_id}/classes/{class_id}":                                         "ADMIN,PARENT,PRINCIPAL,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/classes/{class_id}/attendance":                              "ADMIN,PRINCIPAL,STAFF,TEACHER",
	"GET /v1/schools/{school_id}/classes/{class_id}/exams":                                   "ADMIN,PARENT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/classes/{class_id}/homework":                                "ADMIN,PARENT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/classes/{class_id}/subjects":                                "ADMIN,PRINCIPAL,STAFF,TEACHER",
	"GET /v1/schools/{school_id}/classes/{class_id}/timetable":                               "ADMIN,PARENT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/concession-types":                                           "ACCOUNTANT,ADMIN,PRINCIPAL",
	"GET /v1/schools/{school_id}/custom-roles":                                               "ADMIN,PRINCIPAL",
	"GET /v1/schools/{school_id}/custom-roles/permissions":                                   "ADMIN,PRINCIPAL",
	"GET /v1/schools/{school_id}/custom-roles/{role_id}":                                     "ADMIN,PRINCIPAL",
	"GET /v1/schools/{school_id}/exams/{exam_id}":                                            "ADMIN,PRINCIPAL,STAFF,TEACHER",
	"GET /v1/schools/{school_id}/exams/{exam_id}/results":                                    "ADMIN,PRINCIPAL,STAFF,TEACHER",
	"GET /v1/schools/{school_id}/fee-items":                                                  "ACCOUNTANT,ADMIN,PRINCIPAL",
	"GET /v1/schools/{school_id}/fee-plans":                                                  "ACCOUNTANT,ADMIN,PRINCIPAL",
	"GET /v1/schools/{school_id}/fee-policy":                                                 "ACCOUNTANT,ADMIN,PRINCIPAL",
	"GET /v1/schools/{school_id}/fees/outstanding":                                           "ACCOUNTANT,ADMIN,PRINCIPAL",
	"GET /v1/schools/{school_id}/grades":                                                     "ACCOUNTANT,ADMIN,PARENT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/grading-bands":                                              "ADMIN,PRINCIPAL,TEACHER",
	"GET /v1/schools/{school_id}/holidays":                                                   "ACCOUNTANT,ADMIN,PARENT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"POST /v1/schools/{school_id}/meetings":                                                  "ADMIN,PRINCIPAL,TEACHER",
	"GET /v1/schools/{school_id}/meetings":                                                   "ADMIN,PRINCIPAL,TEACHER",
	"GET /v1/schools/{school_id}/meetings/{meeting_id}":                                      "ADMIN,PARENT,PRINCIPAL,STUDENT,TEACHER",
	"PUT /v1/schools/{school_id}/meetings/{meeting_id}":                                      "ADMIN,PRINCIPAL,TEACHER",
	"POST /v1/schools/{school_id}/meetings/{meeting_id}/cancel":                              "ADMIN,PRINCIPAL,TEACHER",
	"PUT /v1/schools/{school_id}/meetings/{meeting_id}/outcome":                              "ADMIN,PRINCIPAL,TEACHER",
	"POST /v1/schools/{school_id}/meetings/{meeting_id}/invites/{student_id}/response":       "ADMIN,PARENT",
	"GET /v1/schools/{school_id}/me/meetings":                                                "ADMIN,PARENT,STUDENT",
	"GET /v1/schools/{school_id}/students/{student_id}/meetings":                             "ADMIN,PARENT,PRINCIPAL,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/me/notifications":                                           "ACCOUNTANT,ADMIN,PARENT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/me/notifications/unread-count":                              "ACCOUNTANT,ADMIN,PARENT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"POST /v1/schools/{school_id}/me/notifications/read-all":                                 "ACCOUNTANT,ADMIN,PARENT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"POST /v1/schools/{school_id}/me/notifications/{notification_id}/read":                   "ACCOUNTANT,ADMIN,PARENT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/leave-requests":                                             "ADMIN,PRINCIPAL",
	"GET /v1/schools/{school_id}/me/class":                                                   "ADMIN,STUDENT",
	"GET /v1/schools/{school_id}/timetable":                                                  "ADMIN,PRINCIPAL,STAFF",
	"PUT /v1/schools/{school_id}/timetable/{slot_id}":                                        "ADMIN,PRINCIPAL",
	"DELETE /v1/schools/{school_id}/timetable/{slot_id}":                                     "ADMIN,PRINCIPAL",
	"GET /v1/schools/{school_id}/exams":                                                      "ADMIN,PRINCIPAL",
	"GET /v1/schools/{school_id}/classes/{class_id}/attendance-register":                     "ADMIN,PRINCIPAL,STAFF,TEACHER",
	"GET /v1/schools/{school_id}/analytics/trends":                                           "ADMIN,PRINCIPAL,STAFF",
	"GET /v1/schools/{school_id}/parents":                                                    "ADMIN,PRINCIPAL,STAFF",
	"GET /v1/schools/{school_id}/parents/{parent_id}":                                        "ADMIN,PRINCIPAL,STAFF",
	"PUT /v1/schools/{school_id}/parents/{parent_id}":                                        "ADMIN,PRINCIPAL",
	"PUT /v1/schools/{school_id}/users/{user_id}":                                            "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/me/profile-changes":                                        "ACCOUNTANT,ADMIN,PARENT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/me/profile-changes":                                         "ACCOUNTANT,ADMIN,PARENT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/profile-changes":                                            "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/profile-changes/{change_id}/approve":                       "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/profile-changes/{change_id}/reject":                        "ADMIN,PRINCIPAL",
	"GET /v1/schools/{school_id}/me/children":                                                "ADMIN,PARENT",
	"GET /v1/schools/{school_id}/me/classes":                                                 "ADMIN,TEACHER",
	"GET /v1/schools/{school_id}/me/leave-requests":                                          "ACCOUNTANT,ADMIN,PARENT,PRINCIPAL,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/me/class-leave-requests":                                    "ADMIN,TEACHER",
	"POST /v1/schools/{school_id}/me/class-leave-requests/{leave_id}/review":                 "ADMIN,TEACHER",
	"GET /v1/schools/{school_id}/me/permissions":                                             "ACCOUNTANT,ADMIN,PARENT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/me/role-permissions":                                        "ACCOUNTANT,ADMIN,PARENT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/role-permissions":                                           "ADMIN,PRINCIPAL",
	"PUT /v1/schools/{school_id}/role-permissions/{role}":                                    "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/role-permissions/{role}/reset":                             "ADMIN,PRINCIPAL",
	"GET /v1/schools/{school_id}/me/timetable":                                               "ADMIN,TEACHER",
	"GET /v1/schools/{school_id}/notifications":                                              "ADMIN,PRINCIPAL",
	"GET /v1/schools/{school_id}/parents/{parent_id}/children":                               "ADMIN,PARENT,PRINCIPAL,TEACHER",
	"GET /v1/schools/{school_id}/payments":                                                   "ACCOUNTANT,ADMIN,PRINCIPAL",
	"GET /v1/schools/{school_id}/payments/{payment_id}/receipt":                              "ACCOUNTANT,ADMIN,PARENT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/payments/{payment_id}/receipt.pdf":                          "ACCOUNTANT,ADMIN,PARENT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/promotions":                                                 "ADMIN,PRINCIPAL",
	"GET /v1/schools/{school_id}/retention-policy":                                           "ADMIN,PRINCIPAL",
	"GET /v1/schools/{school_id}/settings":                                                   "ACCOUNTANT,ADMIN,PARENT,PRINCIPAL,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/staff":                                                      "ADMIN,PRINCIPAL,STAFF",
	"GET /v1/schools/{school_id}/staff/{user_id}/assignments":                                "ADMIN,PRINCIPAL",
	"GET /v1/schools/{school_id}/students":                                                   "ACCOUNTANT,ADMIN,PRINCIPAL,STAFF,TEACHER",
	"GET /v1/schools/{school_id}/students/search":                                            "ACCOUNTANT,ADMIN,PRINCIPAL,STAFF,TEACHER",
	"GET /v1/schools/{school_id}/students/{student_id}":                                      "ACCOUNTANT,ADMIN,PARENT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/students/{student_id}/attendance":                           "ADMIN,PARENT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/students/{student_id}/attendance/export.csv":                "ADMIN,PARENT,PRINCIPAL,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/students/{student_id}/attendance/summary":                   "ADMIN,PARENT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/students/{student_id}/concessions":                          "ACCOUNTANT,ADMIN,PRINCIPAL",
	"GET /v1/schools/{school_id}/students/{student_id}/consents":                             "ADMIN,PARENT,PRINCIPAL,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/students/{student_id}/export":                               "ADMIN,PARENT,PRINCIPAL",
	"GET /v1/schools/{school_id}/students/{student_id}/fees":                                 "ACCOUNTANT,ADMIN,PARENT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/students/{student_id}/marks/export.csv":                     "ADMIN,PARENT,PRINCIPAL,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/students/{student_id}/marksheet":                            "ADMIN,PARENT,PRINCIPAL,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/students/{student_id}/marksheet/pdf":                        "ADMIN,PARENT,PRINCIPAL,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/students/{student_id}/marksheet/report":                     "ADMIN,PARENT,PRINCIPAL,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/students/{student_id}/payments":                             "ACCOUNTANT,ADMIN,PARENT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"GET /v1/schools/{school_id}/subjects":                                                   "ADMIN,PRINCIPAL,TEACHER",
	"GET /v1/schools/{school_id}/teacher-attendance":                                         "ADMIN,PRINCIPAL,STAFF",
	"GET /v1/schools/{school_id}/teachers":                                                   "ADMIN,PRINCIPAL,STAFF",
	"GET /v1/schools/{school_id}/teachers/{teacher_id}":                                      "ADMIN,PRINCIPAL,STAFF",
	"GET /v1/schools/{school_id}/users":                                                      "ADMIN,PRINCIPAL",
	"POST /v1/auth/logout":                                                                   "ACCOUNTANT,ADMIN,PARENT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"POST /v1/auth/mfa/disable":                                                              "ACCOUNTANT,ADMIN,PARENT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"POST /v1/auth/mfa/enable":                                                               "ACCOUNTANT,ADMIN,PARENT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"POST /v1/auth/mfa/recovery-codes":                                                       "ACCOUNTANT,ADMIN,PARENT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"POST /v1/auth/mfa/setup":                                                                "ACCOUNTANT,ADMIN,PARENT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"POST /v1/auth/password/change":                                                          "ACCOUNTANT,ADMIN,PARENT,PRINCIPAL,STAFF,STUDENT,TEACHER",
	"POST /v1/onboarding/schools":                                                            "ADMIN",
	"POST /v1/schools":                                                                       "ADMIN",
	"POST /v1/schools/{school_id}/academic-years":                                            "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/academic-years/{year_id}/terms":                            "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/accountants":                                               "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/activate":                                                  "ADMIN",
	"POST /v1/schools/{school_id}/announcements":                                             "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/attendance":                                                "ADMIN,PRINCIPAL,STAFF,TEACHER",
	"POST /v1/schools/{school_id}/attendance/bulk":                                           "ADMIN,PRINCIPAL,STAFF,TEACHER",
	"POST /v1/schools/{school_id}/classes":                                                   "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/classes/divisions":                                         "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/classes/{class_id}/subjects":                               "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/concession-types":                                          "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/consents":                                                  "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/custom-roles":                                              "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/exams":                                                     "ADMIN,PRINCIPAL,TEACHER",
	"POST /v1/schools/{school_id}/exams/{exam_id}/publish":                                   "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/exams/{exam_id}/results":                                   "ADMIN,PRINCIPAL,TEACHER",
	"POST /v1/schools/{school_id}/exams/{exam_id}/results/bulk":                              "ADMIN,PRINCIPAL,TEACHER",
	"POST /v1/schools/{school_id}/exams/{exam_id}/unpublish":                                 "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/exams/{exam_id}/finalise":                                  "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/fee-items":                                                 "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/fee-plans":                                                 "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/fee-plans/{fee_plan_id}/generate":                          "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/fees/late-fees/apply":                                      "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/grading-bands":                                             "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/holidays":                                                  "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/homework":                                                  "ADMIN,PRINCIPAL,TEACHER",
	"POST /v1/schools/{school_id}/leave-requests":                                            "ADMIN,PARENT,PRINCIPAL,STUDENT,TEACHER",
	"POST /v1/schools/{school_id}/leave-requests/{leave_id}/review":                          "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/parents":                                                   "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/parents/{parent_id}/children/{student_id}":                 "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/payments/{payment_id}/reverse":                             "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/principals":                                                "ADMIN",
	"POST /v1/schools/{school_id}/promotions":                                                "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/promotions/bulk":                                           "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/staff":                                                     "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/staff/{user_id}/assignments":                               "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/student-fees":                                              "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/student-fees/{student_fee_id}/payments":                    "ACCOUNTANT,ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/student-fees/{student_fee_id}/waive":                       "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/students":                                                  "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/students/bulk-import":                                      "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/students/{student_id}/concessions":                         "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/students/{student_id}/payments":                            "ACCOUNTANT,ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/subjects":                                                  "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/teacher-attendance":                                        "ADMIN,PRINCIPAL,STAFF",
	"POST /v1/schools/{school_id}/teachers":                                                  "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/timetable":                                                 "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/users/{user_id}/activate":                                  "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/users/{user_id}/deactivate":                                "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/users/{user_id}/invite":                                    "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/users/{user_id}/mfa/reset":                                 "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/users/{user_id}/unlock":                                    "ADMIN,PRINCIPAL",
	"PUT /v1/schools/{school_id}":                                                            "ADMIN,PRINCIPAL",
	"PUT /v1/schools/{school_id}/academic-years/{year_id}/terms/{term_id}":                   "ADMIN,PRINCIPAL",
	"PUT /v1/schools/{school_id}/announcements/{announcement_id}":                            "ADMIN,PRINCIPAL",
	"PUT /v1/schools/{school_id}/classes/{class_id}":                                         "ADMIN,PRINCIPAL",
	"PUT /v1/schools/{school_id}/custom-roles/{role_id}":                                     "ADMIN,PRINCIPAL",
	"PUT /v1/schools/{school_id}/exams/{exam_id}":                                            "ADMIN,PRINCIPAL,TEACHER",
	"PUT /v1/schools/{school_id}/exams/{exam_id}/results/{result_id}":                        "ADMIN,PRINCIPAL,TEACHER",
	"PUT /v1/schools/{school_id}/fee-items/{fee_item_id}":                                    "ADMIN,PRINCIPAL",
	"PUT /v1/schools/{school_id}/fee-policy":                                                 "ADMIN,PRINCIPAL",
	"PUT /v1/schools/{school_id}/grading-bands/{band_id}":                                    "ADMIN,PRINCIPAL",
	"PUT /v1/schools/{school_id}/holidays/{holiday_id}":                                      "ADMIN,PRINCIPAL",
	"PUT /v1/schools/{school_id}/homework/{homework_id}":                                     "ADMIN,PRINCIPAL,TEACHER",
	"PUT /v1/schools/{school_id}/retention-policy":                                           "ADMIN,PRINCIPAL",
	"PUT /v1/schools/{school_id}/settings":                                                   "ADMIN,PRINCIPAL",
	"PUT /v1/schools/{school_id}/students/{student_id}":                                      "ADMIN,PRINCIPAL",
	"PUT /v1/schools/{school_id}/students/{student_id}/remarks":                              "ADMIN,PRINCIPAL,TEACHER",
	"PUT /v1/schools/{school_id}/subjects/{subject_id}":                                      "ADMIN,PRINCIPAL",
	"PUT /v1/schools/{school_id}/teachers/{teacher_id}":                                      "ADMIN,PRINCIPAL",
	"GET /v1/schools/{school_id}/analytics/insights":                                         "ADMIN,PRINCIPAL,STAFF",
	"GET /v1/schools/{school_id}/org-chart":                                                  "ADMIN,PRINCIPAL,STAFF",
	"GET /v1/schools/{school_id}/departments":                                                "ADMIN,PRINCIPAL,TEACHER",
	"GET /v1/schools/{school_id}/departments/{subject_id}/leave-requests":                    "ADMIN,PRINCIPAL,TEACHER",
	"GET /v1/schools/{school_id}/departments/{subject_id}/teacher-attendance":                "ADMIN,PRINCIPAL,TEACHER",
	"GET /v1/schools/{school_id}/teachers/{teacher_id}/expertise":                            "ADMIN,PRINCIPAL",
	"POST /v1/schools/{school_id}/departments/{subject_id}/leave-requests/{leave_id}/review": "ADMIN,PRINCIPAL,TEACHER",
	"POST /v1/schools/{school_id}/departments/{subject_id}/teacher-attendance":               "ADMIN,PRINCIPAL,TEACHER",
	"PUT /v1/schools/{school_id}/subjects/{subject_id}/hod":                                  "ADMIN,PRINCIPAL",
	"PUT /v1/schools/{school_id}/teachers/{teacher_id}/expertise":                            "ADMIN,PRINCIPAL",
}

// adminExcluded are the only routes the platform admin may not use, in
// the complaint box: filing (the admin is outside the school), "my
// complaints", and acting on a complaint (the principal or a trustee
// acts; the admin reads the box, by the owner's decision). Adding a route
// here needs a security review.
var adminExcluded = map[string]bool{
	"POST /v1/schools/{school_id}/complaints":                       true,
	"GET /v1/schools/{school_id}/me/complaints":                     true,
	"GET /v1/schools/{school_id}/complaints/people":                 true,
	"POST /v1/schools/{school_id}/complaints/{complaint_id}/status": true,
	// Resolving by the filer, and meetings: the admin reads, never acts.
	"POST /v1/schools/{school_id}/me/complaints/{complaint_id}/resolve":                             true,
	"GET /v1/schools/{school_id}/complaints/invitees":                                               true,
	"POST /v1/schools/{school_id}/complaints/{complaint_id}/meetings":                               true,
	"POST /v1/schools/{school_id}/complaints/{complaint_id}/meetings/{complaint_meeting_id}/cancel": true,
	// The emergency button is pressed and answered by people at the
	// school; the admin reads every emergency but does not raise or respond.
	"POST /v1/schools/{school_id}/emergencies":                            true,
	"GET /v1/schools/{school_id}/emergencies/people":                      true,
	"POST /v1/schools/{school_id}/emergencies/{emergency_id}/acknowledge": true,
	"POST /v1/schools/{school_id}/emergencies/{emergency_id}/people":      true,
	"POST /v1/schools/{school_id}/emergencies/{emergency_id}/close":       true,
	// Learning: the school's own staff write, the admin reads; students
	// record their own progress.
	"POST /v1/schools/{school_id}/syllabi":                             true,
	"PUT /v1/schools/{school_id}/syllabi/{syllabus_id}":                true,
	"DELETE /v1/schools/{school_id}/syllabi/{syllabus_id}":             true,
	"PUT /v1/schools/{school_id}/syllabi/{syllabus_id}/file":           true,
	"POST /v1/schools/{school_id}/learning/courses":                    true,
	"PUT /v1/schools/{school_id}/learning/courses/{course_id}":         true,
	"POST /v1/schools/{school_id}/learning/courses/{course_id}/videos": true,
	"PUT /v1/schools/{school_id}/learning/videos/{video_id}":           true,
	"DELETE /v1/schools/{school_id}/learning/videos/{video_id}":        true,
	"PUT /v1/schools/{school_id}/learning/videos/{video_id}/file":      true,
	"POST /v1/schools/{school_id}/learning/videos/{video_id}/progress": true,
	// Premium Pro: the student enrols, pays and watches, a parent pays; the
	// admin approves on its own routes and never acts as the family.
	"POST /v1/learning/pro/courses/{course_id}/enrolments":    true,
	"GET /v1/learning/pro/my-enrolments":                      true,
	"POST /v1/learning/pro/enrolments/{enrolment_id}/payment": true,
	"POST /v1/learning/pro/videos/{video_id}/play":            true,
	"POST /v1/learning/pro/videos/{video_id}/progress":        true,
}

func TestRBACPolicyMatrix(t *testing.T) {
	observed := observedRBAC(t)
	for route, roles := range observed {
		want, ok := expectedRBAC[route]
		require.True(t, ok, "new route %s (allowed: %s) is missing from expectedRBAC - add it after security review", route, roles)
		require.Equal(t, want, roles, "RBAC for %s changed", route)
	}
	for route := range expectedRBAC {
		_, ok := observed[route]
		require.True(t, ok, "route %s in expectedRBAC no longer exists", route)
	}
	// ADMIN must be able to do everything for a school, except the
	// complaint box, which by the school's own rule only the filer, the
	// principal and trustees may open (adminExcluded).
	for route, roles := range observed {
		if adminExcluded[route] {
			require.NotContains(t, roles, "ADMIN", "ADMIN must not reach %s", route)
			continue
		}
		require.Contains(t, roles, "ADMIN", "ADMIN must be allowed on %s", route)
	}
}
