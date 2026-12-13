package web

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
)

func onboardingPayload(code string, teachers, classes int) map[string]interface{} {
	lc := code
	ts := make([]map[string]string, 0, teachers)
	for i := 0; i < teachers; i++ {
		ts = append(ts, map[string]string{"firstName": "T", "lastName": fmt.Sprint(i),
			"email": fmt.Sprintf("t%d@%s.test", i, lc), "phone": nextPhone(), "employeeNumber": fmt.Sprintf("E%d", i)})
	}
	cs := make([]map[string]interface{}, 0, classes)
	for i := 0; i < classes; i++ {
		c := map[string]interface{}{"name": fmt.Sprint(1 + i/2), "section": string(rune('A' + i%2)),
			"subjects": []map[string]string{{"subject": "Mathematics"}}}
		if teachers > 0 {
			t := fmt.Sprintf("t%d@%s.test", i%teachers, lc)
			c["classTeacherEmail"] = t
			c["subjects"] = []map[string]string{{"subject": "Mathematics", "teacherEmail": t}}
		}
		cs = append(cs, c)
	}
	return map[string]interface{}{
		"school":       map[string]string{"name": "School " + code, "code": code, "address": "Delhi"},
		"principal":    map[string]string{"firstName": "P", "lastName": code, "email": "principal@" + lc + ".test", "phone": nextPhone()},
		"academicYear": map[string]string{"name": "2026-27", "startDate": "2026-04-01", "endDate": "2027-03-31"},
		"subjects":     []map[string]string{{"name": "Mathematics", "code": "MATH"}},
		"teachers":     ts,
		"classes":      cs,
		"gradingBands": []map[string]interface{}{{"grade": "A", "minPercent": 80, "maxPercent": 100}, {"grade": "B", "minPercent": 0, "maxPercent": 79.99}},
	}
}

func TestOnboardingIsAdminOnlyAndComplete(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("SEED")
	for _, tok := range []string{w.PrincipalTok, w.Teacher1Tok, w.Student1Tok, w.Parent1Tok} {
		require.Equal(t, 403, e.req("POST", "/v1/onboarding/schools", tok, onboardingPayload("x1", 1, 1)).Code)
	}
	require.Equal(t, 401, e.req("POST", "/v1/onboarding/schools", "", onboardingPayload("x1", 1, 1)).Code)

	r := e.must(201, "POST", "/v1/onboarding/schools", e.admin, onboardingPayload("full", 3, 4))
	var res struct {
		SchoolID      string            `json:"schoolId"`
		Teachers      map[string]string `json:"teachers"`
		Classes       []map[string]interface{}
		InvitesQueued int `json:"invitesQueued"`
	}
	r.json(&res)
	require.Len(t, res.Teachers, 3)
	require.Len(t, res.Classes, 4)
	require.Equal(t, 4, res.InvitesQueued, "principal + 3 teachers get set-password invites")
	require.EqualValues(t, 4, e.count(&model.Class{}, "school_id = ?", res.SchoolID))
	require.EqualValues(t, 4, e.count(&model.ClassSubject{}, "class_id IN (SELECT id FROM classes WHERE school_id = ?)", res.SchoolID))
	require.EqualValues(t, 2, e.count(&model.GradingBand{}, "school_id = ?", res.SchoolID))
	require.EqualValues(t, 1, e.count(&model.AcademicYear{}, "school_id = ?", res.SchoolID))
	require.EqualValues(t, 4, e.count(&model.User{}, "school_id = ?", res.SchoolID))
	require.Positive(t, e.count(&model.AuditLog{}, "school_id = ? AND action = ?", res.SchoolID, "SCHOOL_ONBOARDED"))
	require.NotContains(t, r.Body.String(), "password")
}

func TestOnboardingIsAtomic(t *testing.T) {
	e := newTestEnv(t, nil)
	e.must(201, "POST", "/v1/onboarding/schools", e.admin, onboardingPayload("dup", 1, 1))
	users, schools := e.count(&model.User{}), e.count(&model.School{})

	bad := map[string]map[string]interface{}{}
	// Same school code again -> conflict, nothing written.
	bad["duplicate code"] = onboardingPayload("dup", 2, 2)
	// Unknown teacher email in a class -> rejected.
	p := onboardingPayload("unk", 1, 1)
	p["classes"] = []map[string]interface{}{{"name": "1", "section": "A", "classTeacherEmail": "nobody@unk.test"}}
	bad["unknown teacher"] = p
	// Unknown subject in a class.
	p = onboardingPayload("uns", 1, 1)
	p["classes"] = []map[string]interface{}{{"name": "1", "section": "A", "subjects": []map[string]string{{"subject": "Latin"}}}}
	bad["unknown subject"] = p
	// Duplicate teacher emails.
	p = onboardingPayload("dupt", 2, 0)
	p["teachers"].([]map[string]string)[1]["email"] = "t0@dupt.test"
	bad["duplicate teacher"] = p
	// Principal email already used by an existing user.
	p = onboardingPayload("pe", 0, 0)
	p["principal"].(map[string]string)["email"] = "principal@dup.test"
	bad["existing principal email"] = p
	// Missing school name.
	p = onboardingPayload("nn", 0, 0)
	p["school"].(map[string]string)["name"] = ""
	bad["missing name"] = p

	for name, body := range bad {
		r := e.req("POST", "/v1/onboarding/schools", e.admin, body)
		require.Containsf(t, []int{400, 409}, r.Code, "%s: %d %s", name, r.Code, r.Body.String())
	}
	require.Equal(t, users, e.count(&model.User{}), "no partial users")
	require.Equal(t, schools, e.count(&model.School{}), "no partial schools")
}

// TestOnboardHundredSchools proves the platform can host 100 schools in one
// database with complete isolation, using the real onboarding API.
func TestOnboardHundredSchools(t *testing.T) {
	if testing.Short() {
		t.Skip("skipped in -short mode")
	}
	e := newTestEnv(t, nil)
	ids := make([]string, 0, 100)
	for i := 0; i < 100; i++ {
		var res struct {
			SchoolID    string `json:"schoolId"`
			PrincipalID string `json:"principalId"`
		}
		e.must(201, "POST", "/v1/onboarding/schools", e.admin, onboardingPayload(fmt.Sprintf("s%03d", i), 5, 10)).json(&res)
		ids = append(ids, res.SchoolID+"|"+res.PrincipalID)
	}
	require.EqualValues(t, 100, e.count(&model.School{}))
	require.EqualValues(t, 1000, e.count(&model.Class{}))
	require.EqualValues(t, 1+100*6, e.count(&model.User{}))

	// Spot-check isolation between neighbours.
	for i := 0; i < 100; i += 17 {
		var sid, pid, otherSid string
		fmt.Sscanf(replacePipe(ids[i]), "%s %s", &sid, &pid)
		fmt.Sscanf(replacePipe(ids[(i+1)%100]), "%s", &otherSid)
		tok := e.tokenFor(pid)
		require.Len(t, listOf(t, e.must(200, "GET", "/v1/schools/"+sid+"/classes", tok, nil)), 10)
		require.Equal(t, 403, e.req("GET", "/v1/schools/"+otherSid+"/classes", tok, nil).Code)
	}
}

func replacePipe(s string) string {
	b := []byte(s)
	for i := range b {
		if b[i] == '|' {
			b[i] = ' '
		}
	}
	return string(b)
}
