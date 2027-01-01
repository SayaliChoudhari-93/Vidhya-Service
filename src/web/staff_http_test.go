package web

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
	"vidhya-service/src/platform/daily"
)

// dateIn is a date days from today in India, as the API reads dates (in UTC
// it would be a day behind between midnight and 5:30 IST).
func dateIn(days int) string { return daily.Today(time.Now()).AddDate(0, 0, days).Format("2006-01-02") }

// customRole creates a custom role as ADMIN and returns its id.
func (e *testEnv) customRole(w *world, name string, perms ...model.Permission) string {
	e.t.Helper()
	var role struct {
		ID string `json:"id"`
	}
	e.must(201, "POST", "/v1/schools/"+w.SchoolID+"/custom-roles", e.admin, map[string]interface{}{
		"name": name, "permissions": perms,
	}).json(&role)
	return role.ID
}

// staffUser creates a STAFF user as ADMIN.
func (e *testEnv) staffUser(w *world, first string) string {
	e.t.Helper()
	var u struct {
		ID string `json:"id"`
	}
	e.must(201, "POST", "/v1/schools/"+w.SchoolID+"/staff", e.admin, map[string]string{
		"firstName": first, "lastName": "Staff", "email": strings.ToLower(first) + "@" + strings.ToLower(w.Code) + ".staff.test", "phone": nextPhone(),
	}).json(&u)
	return u.ID
}

// assign gives a STAFF user a role for the divisions (all when none given).
func (e *testEnv) assign(w *world, userID, roleID string, classIDs ...string) string {
	e.t.Helper()
	body := map[string]interface{}{"customRoleId": roleID, "validUntil": dateIn(30)}
	if len(classIDs) == 0 {
		body["allDivisions"] = true
	} else {
		body["classIds"] = classIDs
	}
	var as struct {
		ID string `json:"id"`
	}
	e.must(201, "POST", "/v1/schools/"+w.SchoolID+"/staff/"+userID+"/assignments", e.admin, body).json(&as)
	return as.ID
}

func forbiddenByRole(r resp) bool {
	return r.Code == http.StatusForbidden && strings.Contains(r.Body.String(), "is not permitted")
}

// Only ADMIN and PRINCIPAL manage custom roles and STAFF users (the
// owner's decision). Teachers, vice principals, accountants, families and
// STAFF themselves never do, and a principal never for another school.
func TestCustomRoles_OnlyAdminAndPrincipalManage(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("CRA")
	other := e.seedSchool("CRZ")
	base := "/v1/schools/" + w.SchoolID
	body := map[string]interface{}{"name": "Substitute teacher", "permissions": []string{"attendance.mark"}}

	// The principal: their own school only.
	pRole := e.must(201, "POST", base+"/custom-roles", w.PrincipalTok, map[string]interface{}{
		"name": "Office assistant", "permissions": []string{"teachers.directory"}}).m()["id"].(string)
	var staffRow map[string]interface{}
	e.must(201, "POST", base+"/staff", w.PrincipalTok, map[string]string{
		"firstName": "Asha", "lastName": "Office", "email": "asha.office@cra.test", "phone": "9876500001"}).json(&staffRow)
	staffID := staffRow["id"].(string)
	e.must(201, "POST", base+"/staff/"+staffID+"/assignments", w.PrincipalTok, map[string]interface{}{
		"customRoleId": pRole, "validUntil": dateIn(30)})
	require.Equal(t, 403, e.req("POST", "/v1/schools/"+other.SchoolID+"/custom-roles", w.PrincipalTok, body).Code)
	require.Equal(t, 403, e.req("GET", "/v1/schools/"+other.SchoolID+"/staff", w.PrincipalTok, nil).Code)
	// A principal (or any built-in role) can never take a custom role.
	require.Equal(t, 400, e.req("POST", base+"/staff/"+w.Principal+"/assignments", w.PrincipalTok, map[string]interface{}{
		"customRoleId": pRole, "validUntil": dateIn(30)}).Code)

	// The STAFF user just made cannot manage roles either.
	staffTok := e.tokenFor(staffID)
	for _, tok := range []string{w.Teacher1Tok, w.AccountantTok, w.Parent1Tok, w.Student1Tok, staffTok} {
		require.True(t, forbiddenByRole(e.req("POST", base+"/custom-roles", tok, body)))
		require.True(t, forbiddenByRole(e.req("POST", base+"/staff", tok, map[string]string{"firstName": "X"})))
		require.True(t, forbiddenByRole(e.req("GET", base+"/custom-roles", tok, nil)))
	}

	roleID := e.customRole(w, "Substitute teacher", model.PermAttendanceMark, model.PermStudentsDirectory)
	got := e.must(200, "GET", base+"/custom-roles/"+roleID, e.admin, nil).m()
	require.Equal(t, "Substitute teacher", got["name"])
	require.ElementsMatch(t, []interface{}{"attendance.mark", "students.directory"}, got["permissions"])

	var cat []map[string]interface{}
	e.must(200, "GET", base+"/custom-roles/permissions", e.admin, nil).json(&cat)
	require.Len(t, cat, len(model.Catalogue))

	// Validation: no escalation beyond the catalogue, no built-in names,
	// no duplicates, at least one permission.
	e.must(400, "POST", base+"/custom-roles", e.admin, map[string]interface{}{"name": "Boss", "permissions": []string{"users.manage"}})
	e.must(400, "POST", base+"/custom-roles", e.admin, map[string]interface{}{"name": "Empty", "permissions": []string{}})
	e.must(400, "POST", base+"/custom-roles", e.admin, map[string]interface{}{"name": "principal", "permissions": []string{"marks.read"}})
	e.must(400, "POST", base+"/custom-roles", e.admin, map[string]interface{}{"name": "X", "permissions": []string{"marks.read"}})
	e.must(409, "POST", base+"/custom-roles", e.admin, map[string]interface{}{"name": "SUBSTITUTE teacher", "permissions": []string{"marks.read"}})

	upd := e.must(200, "PUT", base+"/custom-roles/"+roleID, e.admin, map[string]interface{}{"permissions": []string{"attendance.read"}}).m()
	require.Equal(t, []interface{}{"attendance.read"}, upd["permissions"])

	// Both roles (the principal's and the admin's) are in the audit log.
	require.EqualValues(t, 2, e.count(&model.AuditLog{}, "action = ?", "CUSTOM_ROLE_CREATED"))
	require.EqualValues(t, 1, e.count(&model.AuditLog{}, "action = ?", "CUSTOM_ROLE_UPDATED"))
	require.EqualValues(t, 1, e.count(&model.AuditLog{}, "action = ? AND actor_id = ?", "CUSTOM_ROLE_CREATED", w.Principal))
}

func TestCustomRoles_AssignmentRules(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("CRB")
	base := "/v1/schools/" + w.SchoolID
	roleID := e.customRole(w, "Librarian", model.PermStudentsDirectory)
	staffID := e.staffUser(w, "Lib")
	path := base + "/staff/" + staffID + "/assignments"

	ok := func(extra map[string]interface{}) map[string]interface{} {
		b := map[string]interface{}{"customRoleId": roleID, "allDivisions": true, "validUntil": dateIn(10)}
		for k, v := range extra {
			b[k] = v
		}
		return b
	}
	e.must(400, "POST", path, e.admin, ok(map[string]interface{}{"validUntil": ""}))                                // no end date
	e.must(400, "POST", path, e.admin, ok(map[string]interface{}{"validUntil": dateIn(400)}))                       // too long
	e.must(400, "POST", path, e.admin, ok(map[string]interface{}{"validFrom": dateIn(-1)}))                         // backdated
	e.must(400, "POST", path, e.admin, ok(map[string]interface{}{"validFrom": dateIn(5), "validUntil": dateIn(4)})) // ends before start
	e.must(400, "POST", path, e.admin, ok(map[string]interface{}{"classIds": []string{w.Class1}}))                  // both scopes
	e.must(400, "POST", path, e.admin, ok(map[string]interface{}{"allDivisions": false}))                           // no scope
	e.must(404, "POST", path, e.admin, ok(map[string]interface{}{"customRoleId": "00000000-0000-0000-0000-000000000000"}))

	// Only STAFF users hold custom roles.
	e.must(400, "POST", base+"/staff/"+w.Teacher1+"/assignments", e.admin, ok(nil))

	// A switched-off role cannot be assigned.
	e.must(200, "PUT", base+"/custom-roles/"+roleID, e.admin, map[string]interface{}{"isActive": false})
	e.must(400, "POST", path, e.admin, ok(nil))
	e.must(200, "PUT", base+"/custom-roles/"+roleID, e.admin, map[string]interface{}{"isActive": true})

	asID := e.assign(w, staffID, roleID, w.Class1)
	var list []map[string]interface{}
	e.must(200, "GET", path, e.admin, nil).json(&list)
	require.Len(t, list, 1)
	require.Equal(t, asID, list[0]["id"])
	require.Equal(t, []interface{}{w.Class1}, list[0]["classIds"])

	var staffList []map[string]interface{}
	e.must(200, "GET", base+"/staff", e.admin, nil).json(&staffList)
	require.Len(t, staffList, 1)
	require.Equal(t, "STAFF", staffList[0]["role"])

	e.must(204, "DELETE", path+"/"+asID, e.admin, nil)
	e.must(404, "DELETE", path+"/"+asID, e.admin, nil)
	require.EqualValues(t, 1, e.count(&model.AuditLog{}, "action = ?", "STAFF_CREATED"))
	require.EqualValues(t, 1, e.count(&model.AuditLog{}, "action = ?", "CUSTOM_ROLE_ASSIGNED"))
	require.EqualValues(t, 1, e.count(&model.AuditLog{}, "action = ?", "CUSTOM_ROLE_REVOKED"))
}

func TestCustomRoles_CrossSchool(t *testing.T) {
	e := newTestEnv(t, nil)
	a := e.seedSchool("CRC")
	b := e.seedSchool("CRD")
	roleA := e.customRole(a, "Helper", model.PermAttendanceRead)
	staffA := e.staffUser(a, "Hel")
	staffB := e.staffUser(b, "Hol")

	// A role, a user or a division of another school is not found.
	require.Equal(t, 404, e.req("GET", "/v1/schools/"+b.SchoolID+"/custom-roles/"+roleA, e.admin, nil).Code)
	body := map[string]interface{}{"customRoleId": roleA, "classIds": []string{b.Class1}, "validUntil": dateIn(5)}
	require.Contains(t, []int{403, 404}, e.req("POST", "/v1/schools/"+a.SchoolID+"/staff/"+staffA+"/assignments", e.admin, body).Code)
	body = map[string]interface{}{"customRoleId": roleA, "allDivisions": true, "validUntil": dateIn(5)}
	require.Contains(t, []int{403, 404}, e.req("POST", "/v1/schools/"+a.SchoolID+"/staff/"+staffB+"/assignments", e.admin, body).Code)
	require.Contains(t, []int{403, 404}, e.req("POST", "/v1/schools/"+b.SchoolID+"/staff/"+staffB+"/assignments", e.admin, body).Code)

	// A STAFF user of school A with all divisions cannot reach school B.
	e.assign(a, staffA, roleA)
	tok := e.tokenFor(staffA)
	e.must(200, "GET", "/v1/schools/"+a.SchoolID+"/students/"+a.Student1+"/attendance", tok, nil)
	require.Equal(t, 403, e.req("GET", "/v1/schools/"+b.SchoolID+"/students/"+b.Student1+"/attendance", tok, nil).Code)
	// An id of another school never resolves.
	require.Contains(t, []int{403, 404}, e.req("GET", "/v1/schools/"+a.SchoolID+"/students/"+b.Student1+"/attendance", tok, nil).Code)
}

// A STAFF user with no assignment reaches only self-service routes.
func TestCustomRoles_NoAssignmentNoAccess(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("CRE")
	tok := e.tokenFor(e.staffUser(w, "Nob"))
	require.NotEmpty(t, routePermissions)
	for key, perm := range routePermissions {
		if perm == "" {
			continue
		}
		parts := strings.SplitN(key, " ", 2)
		r := e.req(parts[0], fillPath(strings.TrimPrefix(parts[1], prefix), w.SchoolID), tok, nil)
		require.True(t, forbiddenByRole(r), "%s should need %s: %d %s", key, perm, r.Code, r.Body.String())
	}
	e.must(200, "GET", "/v1/auth/me", tok, nil)
	var perms []interface{}
	e.must(200, "GET", "/v1/schools/"+w.SchoolID+"/me/permissions", tok, nil).json(&perms)
	require.Empty(t, perms)
	require.True(t, forbiddenByRole(e.req("GET", "/v1/schools/"+w.SchoolID+"/students", tok, nil)))
	var ann []interface{}
	e.must(200, "GET", "/v1/schools/"+w.SchoolID+"/announcements", tok, nil).json(&ann)
	// Admin-only and staff-only routes stay closed.
	require.True(t, forbiddenByRole(e.req("GET", "/v1/schools/"+w.SchoolID+"/users", tok, nil)))
	require.True(t, forbiddenByRole(e.req("POST", "/v1/schools/"+w.SchoolID+"/custom-roles", tok, map[string]interface{}{})))
}

// A substitute teacher for 10-A marks attendance there and nowhere else.
func TestCustomRoles_SubstituteTeacherScopedToDivision(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("CRF")
	base := "/v1/schools/" + w.SchoolID
	roleID := e.customRole(w, "Substitute teacher", model.PermAttendanceMark, model.PermStudentsDirectory, model.PermHomeworkRead)
	staffID := e.staffUser(w, "Sub")
	asID := e.assign(w, staffID, roleID, w.Class1)
	tok := e.tokenFor(staffID)

	e.must(200, "GET", base+"/classes/"+w.Class1+"/attendance?date=2026-07-01", tok, nil)
	require.Equal(t, 403, e.req("GET", base+"/classes/"+w.Class2+"/attendance?date=2026-07-01", tok, nil).Code)
	e.must(201, "POST", base+"/attendance", tok, map[string]string{
		"studentId": w.Student1, "classId": w.Class1, "date": istToday(0), "status": "ABSENT",
	})
	require.Equal(t, 403, e.req("POST", base+"/attendance", tok, map[string]string{
		"studentId": w.Student2, "classId": w.Class2, "date": "2026-07-02", "status": "ABSENT",
	}).Code)
	e.must(200, "GET", base+"/students/"+w.Student1+"/attendance", tok, nil)
	require.Equal(t, 403, e.req("GET", base+"/students/"+w.Student2+"/attendance", tok, nil).Code)
	e.must(200, "GET", base+"/classes/"+w.Class1+"/homework", tok, nil)
	require.Equal(t, 403, e.req("GET", base+"/classes/"+w.Class2+"/homework", tok, nil).Code)

	// Directory only: the list holds 10-A only, without contact details.
	var students []map[string]interface{}
	e.must(200, "GET", base+"/students", tok, nil).json(&students)
	require.Len(t, students, 1)
	require.Equal(t, w.Student1, students[0]["userId"])
	require.Empty(t, students[0]["email"])
	require.Nil(t, students[0]["parentId"])
	require.NotEmpty(t, students[0]["firstName"])
	require.Equal(t, 403, e.req("GET", base+"/students?classId="+w.Class2, tok, nil).Code)
	one := e.must(200, "GET", base+"/students/"+w.Student1, tok, nil).m()
	require.Empty(t, one["email"])
	require.Equal(t, 403, e.req("GET", base+"/students/"+w.Student2, tok, nil).Code)
	var found []map[string]interface{}
	e.must(200, "GET", base+"/students/search?q=Stu", tok, nil).json(&found)
	require.Len(t, found, 1)
	require.Equal(t, w.Student1, found[0]["studentUserId"])

	// Permissions it does not hold.
	require.True(t, forbiddenByRole(e.req("GET", base+"/exams/"+w.Exam1+"/results", tok, nil)))
	require.True(t, forbiddenByRole(e.req("GET", base+"/students/"+w.Student1+"/fees", tok, nil)))
	require.True(t, forbiddenByRole(e.req("POST", base+"/students", tok, map[string]string{})))

	var perms []map[string]interface{}
	e.must(200, "GET", base+"/me/permissions", tok, nil).json(&perms)
	keys := []string{}
	for _, p := range perms {
		keys = append(keys, p["permission"].(string))
	}
	require.ElementsMatch(t, []string{"attendance.read", "attendance.mark", "students.directory", "homework.read"}, keys)

	// Revocation takes effect on the next request.
	e.must(204, "DELETE", base+"/staff/"+staffID+"/assignments/"+asID, e.admin, nil)
	require.True(t, forbiddenByRole(e.req("GET", base+"/classes/"+w.Class1+"/attendance?date=2026-07-01", tok, nil)))
}

func TestCustomRoles_DeactivationAndFutureStart(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("CRG")
	base := "/v1/schools/" + w.SchoolID
	roleID := e.customRole(w, "Exam helper", model.PermMarksRead)
	staffID := e.staffUser(w, "Exa")
	tok := e.tokenFor(staffID)

	// Starts tomorrow: nothing today.
	e.must(201, "POST", base+"/staff/"+staffID+"/assignments", e.admin, map[string]interface{}{
		"customRoleId": roleID, "allDivisions": true, "validFrom": dateIn(1), "validUntil": dateIn(5),
	})
	require.True(t, forbiddenByRole(e.req("GET", base+"/exams/"+w.Exam1, tok, nil)))

	e.assign(w, staffID, roleID)
	e.must(200, "GET", base+"/exams/"+w.Exam1, tok, nil)
	e.must(200, "GET", base+"/exams/"+w.Exam1+"/results", tok, nil)
	require.True(t, forbiddenByRole(e.req("POST", base+"/exams/"+w.Exam1+"/results", tok, map[string]interface{}{})))

	// Switching the role off ends every assignment of it at once.
	e.must(200, "PUT", base+"/custom-roles/"+roleID, e.admin, map[string]interface{}{"isActive": false})
	require.True(t, forbiddenByRole(e.req("GET", base+"/exams/"+w.Exam1, tok, nil)))

	// Deactivating the user ends access too.
	e.must(200, "PUT", base+"/custom-roles/"+roleID, e.admin, map[string]interface{}{"isActive": true})
	e.must(200, "GET", base+"/exams/"+w.Exam1, tok, nil)
	e.must(204, "POST", base+"/users/"+staffID+"/deactivate", w.PrincipalTok, nil)
	require.Equal(t, 401, e.req("GET", base+"/exams/"+w.Exam1, tok, nil).Code)
}

// Each permission covers only the divisions of the assignment that grants
// it: combining two assignments does not spread one onto the other's.
func TestCustomRoles_PermissionScopeDoesNotLeak(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("CRH")
	base := "/v1/schools/" + w.SchoolID
	attRole := e.customRole(w, "Attendance 10A", model.PermAttendanceRead, model.PermStudentsProfile)
	feeRole := e.customRole(w, "Fee desk 10B", model.PermFeesRead)
	staffID := e.staffUser(w, "Mix")
	e.assign(w, staffID, attRole, w.Class1)
	e.assign(w, staffID, feeRole, w.Class2)
	tok := e.tokenFor(staffID)

	e.must(200, "GET", base+"/students/"+w.Student1+"/attendance", tok, nil)
	require.Equal(t, 403, e.req("GET", base+"/students/"+w.Student2+"/attendance", tok, nil).Code)
	e.must(200, "GET", base+"/students/"+w.Student2+"/fees", tok, nil)
	require.Equal(t, 403, e.req("GET", base+"/students/"+w.Student1+"/fees", tok, nil).Code)

	// students.profile: full record for 10-A.
	one := e.must(200, "GET", base+"/students/"+w.Student1, tok, nil).m()
	require.NotEmpty(t, one["email"])
	require.Equal(t, 403, e.req("GET", base+"/students/"+w.Student2, tok, nil).Code)
}
