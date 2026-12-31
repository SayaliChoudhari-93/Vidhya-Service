package web

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
)

// A full co-curricular activity: the principal creates a debate for
// standard 6 with a teacher in charge, publishes and announces it, students
// register themselves (a parent registers a child) until it is full, the
// in-charge records the winners and completes it, and students see the
// results and their record.
func TestActivityLifecycle(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("ACT")
	other := e.seedSchool("ACT2")
	base := "/v1/schools/" + w.SchoolID
	c6 := e.createDivisions(w, "6", sections(2))
	s6a := e.addStudent(w, "61", c6["A"])
	s6b := e.addStudent(w, "62", c6["B"])
	s6c := e.addStudent(w, "63", c6["A"])
	tokA, tokB, tokC := e.tokenFor(s6a), e.tokenFor(s6b), e.tokenFor(s6c)
	e.must(201, "POST", base+"/parents/"+w.Parent1+"/children/"+s6b, w.PrincipalTok, nil)
	// Teacher1 teaches 10-A only; Teacher2 is put in charge.
	e.expert(w, w.Teacher1, w.Science)
	e.must(201, "POST", base+"/classes/"+c6["B"]+"/subjects", w.PrincipalTok, map[string]string{"subjectId": w.Science, "teacherId": w.Teacher1})

	body := map[string]interface{}{
		"title": "Inter-house debate", "category": "DEBATE", "venue": "Main hall",
		"description": "Motion: technology does more good than harm.", "startDate": dateIn(10),
		"capacity": 2, "registrationQuestion": "For or against the motion?",
		"audience":  map[string]interface{}{"gradeLevels": []int{6}},
		"inCharges": []map[string]string{{"userId": w.Teacher2, "duty": "coordinator"}},
	}
	// Only ADMIN and PRINCIPAL create.
	e.must(403, "POST", base+"/activities", w.Teacher2Tok, body)
	e.must(403, "POST", base+"/activities", tokA, body)
	e.must(403, "POST", base+"/activities", other.PrincipalTok, body)
	bad := map[string]interface{}{"title": "X", "category": "JUGGLING", "startDate": dateIn(3)}
	e.must(400, "POST", base+"/activities", w.PrincipalTok, bad)
	e.must(400, "POST", base+"/activities", w.PrincipalTok, map[string]interface{}{"title": "X", "category": "QUIZ", "startDate": dateIn(-1)})
	e.must(400, "POST", base+"/activities", w.PrincipalTok, map[string]interface{}{"title": "X", "category": "QUIZ", "startDate": dateIn(3),
		"audience": map[string]interface{}{"classIds": []string{other.Class1}}})
	e.must(400, "POST", base+"/activities", w.PrincipalTok, map[string]interface{}{"title": "X", "category": "QUIZ", "startDate": dateIn(3),
		"inCharges": []map[string]string{{"userId": s6a}}})

	act := e.must(201, "POST", base+"/activities", w.PrincipalTok, body).m()
	id := act["id"].(string)
	one := base + "/activities/" + id
	require.Equal(t, model.ActivityDraft, act["status"])
	require.Equal(t, false, act["wholeSchool"])
	require.Len(t, act["inCharges"], 1)

	// A draft is hidden from students and other teachers, not from the in-charge.
	e.must(404, "GET", one, tokA, nil)
	e.must(404, "GET", one, w.Teacher1Tok, nil)
	e.must(200, "GET", one, w.Teacher2Tok, nil)
	require.Empty(t, e.must(200, "GET", base+"/activities", tokA, nil).list())
	e.must(404, "POST", one+"/registrations", tokA, map[string]string{"response": "For"})

	// Publish and announce to standard 6.
	e.must(403, "POST", one+"/publish", w.Teacher2Tok, nil)
	pub := e.must(200, "POST", one+"/publish", w.PrincipalTok, map[string]interface{}{"announce": true}).m()
	require.Len(t, pub["announcements"], 1)
	e.must(409, "POST", one+"/publish", w.PrincipalTok, nil)
	require.Equal(t, 1, len(e.must(200, "GET", base+"/announcements", tokA, nil).list()))

	// The banner: standard 6 sees it with registration open; class 10 does not.
	feed := e.must(200, "GET", base+"/me/activities", tokA, nil).list()
	require.Len(t, feed, 1)
	require.Equal(t, true, feed[0]["registrationOpen"])
	require.Empty(t, e.must(200, "GET", base+"/me/activities", w.Student1Tok, nil).list())
	e.must(404, "GET", one, w.Student1Tok, nil)
	e.must(404, "POST", one+"/registrations", w.Student1Tok, map[string]string{"response": "For"})
	e.must(200, "GET", one, w.Teacher1Tok, nil) // teachers see published activities

	// Registration: the question must be answered, once, and capacity holds.
	e.must(400, "POST", one+"/registrations", tokA, nil)
	e.must(403, "POST", one+"/registrations", tokA, map[string]string{"studentUserId": s6c, "response": "For"})
	reg := e.must(201, "POST", one+"/registrations", tokA, map[string]string{"response": "For"}).m()
	require.Equal(t, s6a, reg["studentUserId"])
	e.must(409, "POST", one+"/registrations", tokA, map[string]string{"response": "For"})
	e.must(403, "POST", one+"/registrations", w.Parent1Tok, map[string]string{"studentUserId": s6c, "response": "Against"})
	e.must(201, "POST", one+"/registrations", w.Parent1Tok, map[string]string{"studentUserId": s6b, "response": "Against"})
	e.must(409, "POST", one+"/registrations", tokC, map[string]string{"response": "For"}) // full
	e.must(403, "POST", one+"/registrations", w.Teacher1Tok, map[string]string{"studentUserId": s6c})
	e.must(403, "DELETE", one+"/registrations/"+s6a, tokB, nil)
	e.must(204, "DELETE", one+"/registrations/"+s6a, tokA, nil)
	e.must(201, "POST", one+"/registrations", tokC, map[string]string{"response": "For"})
	e.must(403, "POST", "/v1/schools/"+w.SchoolID+"/activities/"+id+"/registrations", other.PrincipalTok, map[string]string{"studentUserId": s6a})

	// Who registered: everyone counts; names by role.
	all := e.must(200, "GET", one+"/registrations", w.PrincipalTok, nil).m()
	require.EqualValues(t, 2, all["total"])
	require.Len(t, all["registrations"], 2)
	require.Len(t, all["byDivision"], 2)
	require.Len(t, e.must(200, "GET", one+"/registrations", w.Teacher2Tok, nil).m()["registrations"], 2)
	t1 := e.must(200, "GET", one+"/registrations", w.Teacher1Tok, nil).m() // teaches 6-B only
	require.EqualValues(t, 2, t1["total"])
	require.Len(t, t1["registrations"], 1)
	acc := e.must(200, "GET", one+"/registrations", w.AccountantTok, nil).m()
	require.EqualValues(t, 2, acc["total"])
	require.Empty(t, acc["registrations"])
	e.must(403, "GET", one+"/registrations", tokA, nil)
	e.must(403, "GET", one+"/registrations", other.PrincipalTok, nil)
	withdrawn := e.must(200, "GET", one+"/registrations?withdrawn=true", w.PrincipalTok, nil).m()
	require.Len(t, withdrawn["registrations"], 3)

	// Editing: the in-charge edits details, not audience or capacity.
	e.must(403, "PUT", one, w.Teacher1Tok, map[string]string{"venue": "Lab"})
	require.Equal(t, "Auditorium", e.must(200, "PUT", one, w.Teacher2Tok, map[string]string{"venue": "Auditorium"}).m()["venue"])
	e.must(403, "PUT", one, w.Teacher2Tok, map[string]int{"capacity": 5})
	e.must(400, "PUT", one, w.PrincipalTok, map[string]string{"endDate": dateIn(1)})

	// Results: not before the start date.
	win, ru := model.PositionWinner, model.PositionFirstRunnerUp
	results := map[string]interface{}{"results": []map[string]interface{}{
		{"studentUserId": s6b, "position": win, "award": "Best speaker", "attended": true},
		{"studentUserId": s6c, "position": ru, "attended": true},
	}}
	e.must(409, "PUT", one+"/results", w.Teacher2Tok, results)
	e.a.ActivityService.SetClock(func() time.Time { return time.Now().AddDate(0, 0, 11) })
	e.must(403, "PUT", one+"/results", w.Teacher1Tok, results)
	e.must(400, "PUT", one+"/results", w.Teacher2Tok, map[string]interface{}{"results": []map[string]interface{}{{"studentUserId": s6a, "position": win}}})
	e.must(400, "PUT", one+"/results", w.Teacher2Tok, map[string]interface{}{"results": []map[string]interface{}{{"studentUserId": s6b, "position": "GOLD"}}})
	e.must(200, "PUT", one+"/results", w.Teacher2Tok, results)

	// Students do not see results until the activity is completed.
	board := e.must(200, "GET", one+"/results", tokB, nil).m()
	require.Equal(t, false, board["published"])
	require.Empty(t, board["winners"])
	require.Len(t, e.must(200, "GET", one+"/results", w.Teacher2Tok, nil).m()["winners"], 1)
	hist := e.must(200, "GET", base+"/students/"+s6b+"/activities", tokB, nil).list()
	require.Len(t, hist, 1)
	require.NotContains(t, hist[0]["registration"], "position")

	e.must(403, "POST", one+"/complete", w.Teacher1Tok, nil)
	require.Equal(t, model.ActivityCompleted, e.must(200, "POST", one+"/complete", w.Teacher2Tok, nil).m()["status"])
	e.must(409, "PUT", one, w.PrincipalTok, map[string]string{"venue": "Lab"})

	board = e.must(200, "GET", one+"/results", tokB, nil).m()
	require.Equal(t, true, board["published"])
	winners := board["winners"].([]interface{})
	require.Len(t, winners, 1)
	require.Equal(t, s6b, winners[0].(map[string]interface{})["studentUserId"])
	require.Equal(t, "Best speaker", winners[0].(map[string]interface{})["award"])
	require.Len(t, board["firstRunnersUp"], 1)

	hist = e.must(200, "GET", base+"/students/"+s6b+"/activities", w.Parent1Tok, nil).list()
	require.Equal(t, win, hist[0]["registration"].(map[string]interface{})["position"])
	e.must(403, "GET", base+"/students/"+s6b+"/activities", tokA, nil)
	e.must(403, "GET", base+"/students/"+s6b+"/activities", w.Teacher2Tok, nil) // does not teach 6-B
	e.must(200, "GET", base+"/students/"+s6b+"/activities", w.Teacher1Tok, nil)
	feed = e.must(200, "GET", base+"/me/activities", w.Parent1Tok, nil).list()
	require.Len(t, feed, 1, "the parent sees the completed activity their child took part in")

	// Every responsibility allocation and registration is audited by name.
	for _, action := range []string{"ACTIVITY_CREATED", "ACTIVITY_IN_CHARGES_SET", "ACTIVITY_PUBLISHED", "ACTIVITY_REGISTERED",
		"ACTIVITY_WITHDRAWN", "ACTIVITY_UPDATED", "ACTIVITY_RESULTS_RECORDED", "ACTIVITY_COMPLETED"} {
		require.NotZero(t, e.count(&model.AuditLog{}, "action = ? AND school_id = ?", action, w.SchoolID), action)
	}
}

// In-charges, drafts, cancelling and the whole-school audience.
func TestActivityInChargesCancelAndDelete(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("ACI")
	base := "/v1/schools/" + w.SchoolID
	act := e.must(201, "POST", base+"/activities", w.PrincipalTok, map[string]interface{}{
		"title": "Science exhibition", "category": "SCIENCE_EXHIBITION", "startDate": dateIn(5), "endDate": dateIn(6)}).m()
	one := base + "/activities/" + act["id"].(string)
	require.Equal(t, true, act["wholeSchool"])

	// A STAFF user can be put in charge; a student or another school's teacher cannot.
	role := e.customRole(w, "Lab assistant", model.PermStudentsDirectory)
	staff := e.staffUser(w, "Lab")
	e.assign(w, staff, role)
	other := e.seedSchool("ACI2")
	e.must(400, "PUT", one+"/in-charges", w.PrincipalTok, map[string]interface{}{"inCharges": []map[string]string{{"userId": other.Teacher1}}})
	e.must(400, "PUT", one+"/in-charges", w.PrincipalTok, map[string]interface{}{"inCharges": []map[string]string{{"userId": w.Student1}}})
	e.must(403, "PUT", one+"/in-charges", w.Teacher1Tok, map[string]interface{}{"inCharges": []map[string]string{{"userId": w.Teacher1}}})
	e.must(200, "PUT", one+"/in-charges", w.PrincipalTok, map[string]interface{}{"inCharges": []map[string]string{{"userId": staff, "duty": "judge"}}})
	staffTok := e.tokenFor(staff)
	mine := e.must(200, "GET", base+"/activities?inCharge=true", staffTok, nil).list()
	require.Len(t, mine, 1)
	require.Equal(t, true, mine[0]["youAreInCharge"])
	e.must(200, "PUT", one, staffTok, map[string]string{"venue": "Lab 2"})

	// Whole-school activity: every student sees it once published.
	e.must(200, "POST", one+"/publish", w.PrincipalTok, nil)
	require.Len(t, e.must(200, "GET", base+"/me/activities", w.Student1Tok, nil).list(), 1)
	require.Len(t, e.must(200, "GET", base+"/activities?status=UPCOMING", w.Student2Tok, nil).list(), 1)
	require.Empty(t, e.must(200, "GET", base+"/activities?status=COMPLETED", w.Student2Tok, nil).list())
	e.must(400, "GET", base+"/activities?status=SOON", w.Student2Tok, nil)
	e.must(201, "POST", one+"/registrations", w.Student1Tok, nil)
	e.must(201, "POST", one+"/registrations", staffTok, map[string]string{"studentUserId": w.Student2}) // in-charge registers on behalf

	// A published activity cannot be deleted, only cancelled with a reason.
	e.must(409, "DELETE", one, w.PrincipalTok, nil)
	e.must(400, "POST", one+"/cancel", w.PrincipalTok, map[string]string{"reason": " "})
	require.Equal(t, model.ActivityCancelled, e.must(200, "POST", one+"/cancel", w.PrincipalTok, map[string]string{"reason": "Rain"}).m()["status"])
	e.must(409, "POST", one+"/registrations", w.Student2Tok, nil)

	// A draft can be deleted, with everything under it.
	d := e.must(201, "POST", base+"/activities", w.PrincipalTok, map[string]interface{}{"title": "Quiz", "category": "QUIZ", "startDate": dateIn(2)}).m()
	e.must(403, "DELETE", base+"/activities/"+d["id"].(string), w.Teacher1Tok, nil)
	e.must(403, "DELETE", base+"/activities/"+d["id"].(string), other.PrincipalTok, nil)
	e.must(204, "DELETE", base+"/activities/"+d["id"].(string), w.PrincipalTok, nil)
	e.must(404, "GET", base+"/activities/"+d["id"].(string), w.PrincipalTok, nil)

	// The categories list is for the UI's dropdown.
	require.Contains(t, e.must(200, "GET", base+"/activities/categories", w.Student1Tok, nil).m()["categories"], "SCIENCE_RESEARCH")
}

// A school can switch the activities module off.
func TestActivitiesModuleSwitch(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("ACM")
	base := "/v1/schools/" + w.SchoolID
	e.must(200, "PUT", base+"/settings", w.PrincipalTok, map[string]interface{}{"disabledModules": []string{model.ModuleActivities}})
	e.must(403, "GET", base+"/me/activities", w.Student1Tok, nil)
	e.must(403, "POST", base+"/activities", w.PrincipalTok, map[string]interface{}{"title": "Quiz", "category": "QUIZ", "startDate": dateIn(2)})
}
