package web

import (
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
)

// alwaysOn are rights no school can switch off: signing in and security,
// one's own notifications and permissions, the privacy notice, data
// requests and consents (DPDP Act), the complaint box and child-protection
// reports (POCSO). A role permission must never gate them.
var alwaysOn = []string{
	"/v1/auth/", "/me/notifications", "/me/permissions", "/me/role-permissions", "/privacy-notice",
	"/data-requests", "/consents", "/complaints", "/child-protection-concerns", "GET /v1/schools/{school_id}/role-permissions",
}

// The catalogue is safe by construction: unique keys named after their
// role; every route is one the role already reaches in the frozen role
// table (so switching a permission on never widens access); no route is in
// two permissions of the same role; no always-on right is gated.
func TestRoleCapabilityCatalogueIsSafe(t *testing.T) {
	keys := map[string]bool{}
	perRole := map[string]string{}
	for _, c := range model.RoleCapabilities {
		require.False(t, keys[c.Key], "duplicate key %s", c.Key)
		keys[c.Key] = true
		require.True(t, strings.HasPrefix(c.Key, strings.ToLower(string(c.Role))+"."), c.Key)
		require.Regexp(t, regexp.MustCompile(`^[a-z]+\.[a-z.-]+$`), c.Key)
		require.LessOrEqual(t, len(c.Key), 64)
		require.NotEmpty(t, c.Label, c.Key)
		require.NotEmpty(t, c.Description, c.Key)
		require.NotEmpty(t, c.Routes, c.Key)
		require.Contains(t, model.ConfigurableRoles, c.Role, c.Key)
		for _, r := range c.Routes {
			roles, ok := expectedRBAC[r]
			require.True(t, ok, "%s gates %s, which is not a route", c.Key, r)
			require.Contains(t, strings.Split(roles, ","), string(c.Role), "%s gates %s, which %s cannot reach: switching it on would widen access", c.Key, r, c.Role)
			k := string(c.Role) + " " + r
			require.Empty(t, perRole[k], "%s is gated twice for %s (%s and %s)", r, c.Role, perRole[k], c.Key)
			perRole[k] = c.Key
			for _, p := range alwaysOn {
				require.NotContains(t, r, p, "%s gates the always-on right %s", c.Key, r)
			}
		}
	}
	// Who may configure whom.
	require.True(t, model.CanConfigureRole(model.RolePrincipal, model.RoleTeacher))
	require.False(t, model.CanConfigureRole(model.RolePrincipal, model.RolePrincipal))
	require.True(t, model.CanConfigureRole(model.RoleAdmin, model.RolePrincipal))
	for _, r := range []model.Role{model.RoleAdmin, model.RoleStaff, "NOBODY"} {
		require.False(t, model.CanConfigureRole(model.RoleAdmin, r))
		require.False(t, model.CanConfigureRole(model.RolePrincipal, r))
	}
	for _, actor := range []model.Role{model.RoleTeacher, model.RoleAccountant, model.RoleParent, model.RoleStudent, model.RoleStaff} {
		require.False(t, model.CanConfigureRole(actor, model.RoleTeacher))
	}
}

func fillRoute(route, schoolID string) (method, path string) {
	method, path, _ = strings.Cut(route, " ")
	path = strings.Replace(path, "{school_id}", schoolID, 1)
	return method, pathVar.ReplaceAllString(path, "00000000-0000-0000-0000-000000000000")
}

const switchedOff = "is switched off for"

// Every permission of every role, switched off, refuses every route it
// gates for that role (whatever the IDs: the gate runs before the
// handler), and only at that school; switched back on, none is refused by
// the gate. The principal's are switched by the platform admin.
func TestRolePermissions_EveryPermissionGatesItsRoutes(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedPTM("RPA")
	other := e.seedPTM("RPB")
	base := "/v1/schools/" + w.SchoolID
	tok := map[model.Role]string{
		model.RoleTeacher: w.Teacher1Tok, model.RoleAccountant: w.AccountantTok, model.RoleParent: w.Parent1Tok,
		model.RoleStudent: w.Student1Tok, model.RolePrincipal: w.PrincipalTok,
	}
	otherTok := map[model.Role]string{
		model.RoleTeacher: other.Teacher1Tok, model.RoleAccountant: other.AccountantTok, model.RoleParent: other.Parent1Tok,
		model.RoleStudent: other.Student1Tok, model.RolePrincipal: other.PrincipalTok,
	}
	setter := func(role model.Role) string {
		if role == model.RolePrincipal {
			return e.admin
		}
		return w.PrincipalTok
	}
	checked := 0
	for _, c := range model.RoleCapabilities {
		e.must(200, "PUT", base+"/role-permissions/"+string(c.Role), setter(c.Role), map[string]interface{}{"permissions": map[string]bool{c.Key: false}})
		for _, r := range c.Routes {
			m, p := fillRoute(r, w.SchoolID)
			got := e.req(m, p, tok[c.Role], map[string]interface{}{})
			require.Equal(t, 403, got.Code, "%s off: %s %s", c.Key, r, got.Body.String())
			require.Contains(t, got.Body.String(), "role permission "+c.Key, r)
			// The other school is untouched.
			om, op := fillRoute(r, other.SchoolID)
			require.NotContains(t, e.req(om, op, otherTok[c.Role], map[string]interface{}{}).Body.String(), switchedOff, "%s leaked to another school", c.Key)
			// The platform admin is never gated.
			require.NotContains(t, e.req(m, p, e.admin, map[string]interface{}{}).Body.String(), switchedOff)
			checked++
		}
		// Back on: nothing is refused by the gate.
		e.must(200, "PUT", base+"/role-permissions/"+string(c.Role), setter(c.Role), map[string]interface{}{"permissions": map[string]bool{c.Key: true}})
		for _, r := range c.Routes {
			m, p := fillRoute(r, w.SchoolID)
			require.NotContains(t, e.req(m, p, tok[c.Role], map[string]interface{}{}).Body.String(), switchedOff, "%s on: %s", c.Key, r)
		}
	}
	require.Greater(t, checked, 80)
	require.EqualValues(t, 0, e.count(&model.RolePermissionOverride{}, "school_id = ?", w.SchoolID), "back to defaults stores nothing")
}

// Only the principal and the platform admin set role permissions; the
// principal never their own; nobody for another school; bad input changes
// nothing; every change is audited.
func TestRolePermissions_WhoMaySetThem(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedPTM("RPC")
	other := e.seedSchool("RPD")
	base := "/v1/schools/" + w.SchoolID
	P := w.PrincipalTok
	off := func(keys ...string) map[string]interface{} {
		m := map[string]bool{}
		for _, k := range keys {
			m[k] = false
		}
		return map[string]interface{}{"permissions": m}
	}

	// Defaults: every permission on, nothing changed.
	list := e.must(200, "GET", base+"/role-permissions", P, nil).list()
	require.Len(t, list, len(model.ConfigurableRoles))
	for _, r := range list {
		require.Equal(t, r["role"] != "PRINCIPAL", r["configurable"], r["role"])
		for _, c := range r["capabilities"].([]interface{}) {
			cm := c.(map[string]interface{})
			require.Equal(t, cm["defaultOn"], cm["on"], cm["key"])
			require.Equal(t, false, cm["changed"])
		}
	}
	for _, r := range e.must(200, "GET", base+"/role-permissions", e.admin, nil).list() {
		require.Equal(t, true, r["configurable"], r["role"])
	}

	// The principal sets teachers, accountants, parents and students.
	v := e.must(200, "PUT", base+"/role-permissions/teacher", P, off("teacher.marks.enter", "teacher.fees.view")).m()
	require.Equal(t, "TEACHER", v["role"])
	changed := 0
	for _, c := range v["capabilities"].([]interface{}) {
		if c.(map[string]interface{})["changed"] == true {
			changed++
		}
	}
	require.Equal(t, 2, changed)
	require.EqualValues(t, 1, e.count(&model.AuditLog{}, "action = ? AND entity_id = ? AND school_id = ?", "ROLE_PERMISSIONS_CHANGED", "TEACHER", w.SchoolID))
	// The same again changes nothing and is not audited again.
	e.must(200, "PUT", base+"/role-permissions/TEACHER", P, off("teacher.marks.enter"))
	require.EqualValues(t, 1, e.count(&model.AuditLog{}, "action = ? AND entity_id = ?", "ROLE_PERMISSIONS_CHANGED", "TEACHER"))
	for role, key := range map[string]string{"accountant": "accountant.fees.reports", "parent": "parent.fees.view", "student": "student.fees.view"} {
		e.must(200, "PUT", base+"/role-permissions/"+role, P, off(key))
	}

	// What the teacher's school switched off, for the UI.
	mine := e.must(200, "GET", base+"/me/role-permissions", w.Teacher1Tok, nil).m()
	require.Equal(t, "TEACHER", mine["role"])
	require.Len(t, mine["off"], 2)
	require.Contains(t, mine["blockedRoutes"], "POST /v1/schools/{school_id}/exams/{exam_id}/results")
	staffTok := e.tokenFor(e.staffUser(w.world, "Ravi"))
	require.Empty(t, e.must(200, "GET", base+"/me/role-permissions", staffTok, nil).m()["off"])
	require.Empty(t, e.must(200, "GET", "/v1/schools/"+other.SchoolID+"/me/role-permissions", other.Teacher1Tok, nil).m()["off"])

	// Never the principal's own; never a role outside the catalogue.
	r := e.must(403, "PUT", base+"/role-permissions/principal", P, off("principal.fees.setup"))
	require.Contains(t, r.Body.String(), "platform admin")
	e.must(403, "POST", base+"/role-permissions/principal/reset", P, nil)
	for _, role := range []string{"ADMIN", "STAFF", "nobody"} {
		e.must(400, "PUT", base+"/role-permissions/"+role, e.admin, off("teacher.marks.enter"))
	}
	// Bad keys: unknown, another role's, none, not a map. Nothing changes.
	e.must(400, "PUT", base+"/role-permissions/teacher", P, off("teacher.marks.enter.everything"))
	e.must(400, "PUT", base+"/role-permissions/teacher", P, off("parent.fees.view"))
	e.must(400, "PUT", base+"/role-permissions/teacher", P, map[string]interface{}{"permissions": map[string]bool{"teacher.homework.manage": false, "nope": false}})
	e.must(400, "PUT", base+"/role-permissions/teacher", P, map[string]interface{}{})
	e.must(400, "PUT", base+"/role-permissions/teacher", P, `{"permissions": ["teacher.homework.manage"]}`)
	require.EqualValues(t, 0, e.count(&model.RolePermissionOverride{}, "school_id = ? AND capability = ?", w.SchoolID, "teacher.homework.manage"))

	// Nobody else sets or reads them.
	for _, tk := range []string{w.Teacher1Tok, w.AccountantTok, w.Parent1Tok, w.Student1Tok, staffTok} {
		require.True(t, forbiddenByRole(e.req("GET", base+"/role-permissions", tk, nil)))
		require.True(t, forbiddenByRole(e.req("PUT", base+"/role-permissions/teacher", tk, off("teacher.marks.enter"))))
		require.True(t, forbiddenByRole(e.req("POST", base+"/role-permissions/teacher/reset", tk, nil)))
	}
	// Another school's principal: refused on this school, and their own
	// school is separate.
	for _, c := range []struct{ m, p string }{{"GET", base + "/role-permissions"}, {"PUT", base + "/role-permissions/teacher"}, {"POST", base + "/role-permissions/teacher/reset"}} {
		require.Equal(t, 403, e.req(c.m, c.p, other.PrincipalTok, off("teacher.homework.manage")).Code, c.p)
	}
	require.EqualValues(t, 0, e.count(&model.RolePermissionOverride{}, "school_id = ?", other.SchoolID))

	// The admin sets the principal's: switching off "set role permissions"
	// stops the principal changing any, until the admin switches it back.
	e.must(200, "PUT", base+"/role-permissions/principal", e.admin, off("principal.role-permissions"))
	r = e.must(403, "PUT", base+"/role-permissions/teacher", P, off("teacher.homework.manage"))
	require.Contains(t, r.Body.String(), "platform administrator")
	e.must(403, "POST", base+"/role-permissions/teacher/reset", P, nil)
	e.must(200, "GET", base+"/role-permissions", P, nil) // still sees them
	e.must(200, "PUT", base+"/role-permissions/teacher", e.admin, off("teacher.homework.manage"))
	e.must(200, "POST", base+"/role-permissions/principal/reset", e.admin, nil)

	// Reset: back to the defaults, audited once.
	v = e.must(200, "POST", base+"/role-permissions/teacher/reset", P, nil).m()
	for _, c := range v["capabilities"].([]interface{}) {
		require.Equal(t, true, c.(map[string]interface{})["on"])
	}
	require.EqualValues(t, 0, e.count(&model.RolePermissionOverride{}, "school_id = ? AND role = ?", w.SchoolID, "TEACHER"))
	require.EqualValues(t, 1, e.count(&model.AuditLog{}, "action = ? AND entity_id = ?", "ROLE_PERMISSIONS_RESET", "TEACHER"))
	e.must(200, "POST", base+"/role-permissions/teacher/reset", P, nil)
	require.EqualValues(t, 1, e.count(&model.AuditLog{}, "action = ? AND entity_id = ?", "ROLE_PERMISSIONS_RESET", "TEACHER"), "nothing to reset is not audited")
}

// A school without heads of department switches the whole idea off: no
// teacher, even an appointed head, gets a department; the principal keeps
// it all.
func TestRolePermissions_HeadsOfDepartmentCanBeSwitchedOff(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedDepartments("RPH")
	base := "/v1/schools/" + w.SchoolID
	P := w.PrincipalTok
	e.must(200, "PUT", base+"/subjects/"+w.Maths+"/hod", P, map[string]string{"teacherId": w.Teacher1})
	e.must(200, "GET", base+"/departments/"+w.Maths+"/leave-requests", w.Teacher1Tok, nil)
	e.must(200, "PUT", base+"/role-permissions/teacher", P, map[string]interface{}{"permissions": map[string]bool{"teacher.departments.head": false}})
	for _, p := range []string{"/departments", "/departments/" + w.Maths + "/leave-requests", "/departments/" + w.Maths + "/teacher-attendance"} {
		r := e.must(403, "GET", base+p, w.Teacher1Tok, nil)
		require.Contains(t, r.Body.String(), "Heads of department")
	}
	e.must(200, "GET", base+"/departments/"+w.Maths+"/leave-requests", P, nil)
	l := e.must(201, "POST", base+"/leave-requests", w.Teacher3Tok, map[string]string{"fromDate": dateIn(5), "toDate": dateIn(5)}).m()["id"].(string)
	e.must(200, "POST", base+"/leave-requests/"+l+"/review", P, map[string]string{"status": "APPROVED"})
	// The rest of the head's teaching is untouched.
	e.must(200, "GET", base+"/me/classes", w.Teacher1Tok, nil)
}
