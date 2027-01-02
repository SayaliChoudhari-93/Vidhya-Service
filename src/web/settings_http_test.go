package web

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
)

func TestModuleOfRoute(t *testing.T) {
	cases := map[string]string{
		"/v1/schools/{school_id}/fee-items":                                model.ModuleFees,
		"/v1/schools/{school_id}/payments/{payment_id}/receipt.pdf":        model.ModuleFees,
		"/v1/schools/{school_id}/students/{student_id}/fees":               model.ModuleFees,
		"/v1/schools/{school_id}/students/{student_id}/concessions":        model.ModuleFees,
		"/v1/schools/{school_id}/exams/{exam_id}/results":                  model.ModuleExams,
		"/v1/schools/{school_id}/classes/{class_id}/exams":                 model.ModuleExams,
		"/v1/schools/{school_id}/students/{student_id}/marksheet/pdf":      model.ModuleExams,
		"/v1/schools/{school_id}/students/{student_id}/marks/export.csv":   model.ModuleExams,
		"/v1/schools/{school_id}/students/{student_id}/attendance/summary": model.ModuleAttendance,
		"/v1/schools/{school_id}/teacher-attendance":                       model.ModuleAttendance,
		"/v1/schools/{school_id}/me/timetable":                             model.ModuleTimetable,
		"/v1/schools/{school_id}/classes/{class_id}/homework":              model.ModuleHomework,
		"/v1/schools/{school_id}/announcements/{announcement_id}":          model.ModuleAnnouncements,
		"/v1/schools/{school_id}/me/leave-requests":                        model.ModuleLeave,
		"/v1/schools/{school_id}/settings":                                 "",
		"/v1/schools/{school_id}/students/search":                          "",
		"/v1/schools/{school_id}/students/{student_id}":                    "",
		"/v1/schools/{school_id}/students/{student_id}/export":             "",
		"/v1/schools/{school_id}/classes/{class_id}/subjects":              "",
		"/v1/schools/{school_id}/me/children":                              "",
		"/v1/auth/login":                                                   "",
	}
	for tmpl, want := range cases {
		require.Equal(t, want, moduleOfRoute(tmpl), tmpl)
	}
}

// Every registered route whose path names a feature must be gated by that
// feature's module, so a new route cannot slip past a switched-off module.
func TestEveryFeatureRouteIsGated(t *testing.T) {
	e := newTestEnv(t, nil)
	hints := []struct{ word, module string }{
		// A learning route (even a course fee, or paying for the Premium
		// package) is gated by LEARNING.
		{"learning", model.ModuleLearning}, {"certificate", model.ModuleLearning}, {"premium-package", model.ModuleLearning},
		{"fee", model.ModuleFees}, {"payment", model.ModuleFees}, {"concession", model.ModuleFees},
		{"exam", model.ModuleExams}, {"mark", model.ModuleExams}, {"grading", model.ModuleExams},
		{"attendance", model.ModuleAttendance}, {"timetable", model.ModuleTimetable},
		{"homework", model.ModuleHomework}, {"announcement", model.ModuleAnnouncements}, {"leave", model.ModuleLeave},
	}
	checked := 0
	for _, r := range listRoutes(t, e.h) {
		if !strings.Contains(r.Path, schoolPrefix) {
			continue
		}
		feature := strings.TrimPrefix(r.Path[strings.Index(r.Path, schoolPrefix):], schoolPrefix)
		feature = strings.NewReplacer("{fee_item_id}", "", "{fee_plan_id}", "", "{payment_id}", "", "{concession_id}", "",
			"{concession_type_id}", "", "{exam_id}", "", "{student_fee_id}", "").Replace(feature)
		for _, h := range hints {
			if strings.Contains(feature, h.word) {
				require.Equal(t, h.module, moduleOfRoute(r.Path), r.key())
				checked++
				break
			}
		}
	}
	require.Greater(t, checked, 40)
}

func TestSchoolSettingsAndModuleSwitches(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("SET")
	other := e.seedSchool("SET2")
	base := "/v1/schools/" + w.SchoolID

	var st map[string]interface{}
	e.must(200, "GET", base+"/settings", w.Student1Tok, nil).json(&st)
	require.EqualValues(t, 75, st["attendanceMinPercent"])
	require.EqualValues(t, 3, st["absenceAlertDays"])
	require.Empty(t, st["disabledModules"])

	// Wrong role, other school, bad values.
	for _, tok := range []string{w.Teacher1Tok, w.AccountantTok, w.Parent1Tok, w.Student1Tok} {
		require.Equal(t, http.StatusForbidden, e.req("PUT", base+"/settings", tok, map[string]interface{}{"board": "CBSE"}).Code)
	}
	require.Equal(t, http.StatusForbidden, e.req("PUT", base+"/settings", other.PrincipalTok, map[string]interface{}{"board": "CBSE"}).Code)
	require.Equal(t, http.StatusForbidden, e.req("GET", base+"/settings", other.Student1Tok, nil).Code)
	for _, bad := range []map[string]interface{}{
		{"disabledModules": []string{"TRANSPORT"}}, {"attendanceMinPercent": 101}, {"absenceAlertDays": 0},
		{"board": strings.Repeat("x", 41)},
	} {
		require.Equal(t, http.StatusBadRequest, e.req("PUT", base+"/settings", w.PrincipalTok, bad).Code, bad)
	}

	e.must(200, "PUT", base+"/settings", w.PrincipalTok, map[string]interface{}{
		"disabledModules": []string{"fees", "HOMEWORK", "FEES"}, "board": " CBSE ", "affiliationNo": "2730001", "attendanceMinPercent": 80,
	}).json(&st)
	require.Equal(t, []interface{}{"FEES", "HOMEWORK"}, st["disabledModules"])
	require.Equal(t, "CBSE", st["board"])
	require.EqualValues(t, 80, st["attendanceMinPercent"])
	// A partial update keeps the other fields.
	e.must(200, "PUT", base+"/settings", w.PrincipalTok, map[string]interface{}{"absenceAlertDays": 5}).json(&st)
	require.Equal(t, "CBSE", st["board"])
	require.Len(t, st["disabledModules"], 2)

	// Fees are off: every school role is refused, the platform admin is not,
	// and modules that are on keep working.
	for _, tok := range []string{w.PrincipalTok, w.AccountantTok, w.Parent1Tok} {
		r := e.req("GET", base+"/students/"+w.Student1+"/fees", tok, nil)
		require.Equal(t, http.StatusForbidden, r.Code)
		require.Contains(t, r.Body.String(), "fees module is switched off")
	}
	require.Equal(t, http.StatusForbidden, e.req("GET", base+"/fee-items", w.PrincipalTok, nil).Code)
	e.must(200, "GET", base+"/fee-items", e.admin, nil)
	e.must(200, "GET", base+"/classes/"+w.Class1+"/exams", w.PrincipalTok, nil)
	require.Equal(t, http.StatusForbidden, e.req("GET", base+"/classes/"+w.Class1+"/homework", w.Teacher1Tok, nil).Code)
	// The other school is unaffected.
	e.must(200, "GET", "/v1/schools/"+other.SchoolID+"/fee-items", other.PrincipalTok, nil)

	// Switching it back on takes effect at once on this server.
	e.must(200, "PUT", base+"/settings", w.PrincipalTok, map[string]interface{}{"disabledModules": []string{}})
	e.must(200, "GET", base+"/fee-items", w.PrincipalTok, nil)
	e.must(200, "GET", base+"/students/"+w.Student1+"/fees", w.Parent1Tok, nil)
}
