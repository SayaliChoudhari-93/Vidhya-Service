package web

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// The "last 30 days" chart lists all 30 days, so its table matches its
// title: a day with no marks says why (Sunday, a holiday, not marked).
// Attendance is also grouped by standard. Staff of the school only.
func TestInsightsAttendanceShowsAllThirtyDaysAndStandards(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("INA")
	other := e.seedSchool("INA2")
	base := "/v1/schools/" + w.SchoolID
	url := base + "/analytics/insights"

	// A holiday two days ago, unless that was a Sunday.
	hol := istToday(-2)
	if d, _ := time.Parse("2006-01-02", hol); d.Weekday() == time.Sunday {
		hol = istToday(-3)
	}
	e.must(201, "POST", base+"/holidays", w.PrincipalTok, map[string]string{"name": "Local festival", "date": hol})

	today := istToday(0)
	if d, _ := time.Parse("2006-01-02", today); d.Weekday() == time.Sunday {
		today = istToday(-1)
	}
	e.must(201, "POST", base+"/attendance/bulk", w.PrincipalTok, map[string]interface{}{
		"classId": w.Class1, "date": today,
		"entries": []map[string]string{{"studentId": w.Student1, "status": "PRESENT"}},
	})

	in := e.must(200, "GET", url, w.PrincipalTok, nil).m()
	trend := in["attendanceTrend"].([]interface{})
	require.Len(t, trend, 30, "every one of the 30 days is listed")
	last := trend[29].(map[string]interface{})
	require.Equal(t, istToday(0), last["date"], "the last day is India's today")
	notes := map[string]string{}
	sundays := 0
	for _, x := range trend {
		d := x.(map[string]interface{})
		n, _ := d["note"].(string)
		notes[d["date"].(string)] = n
		if day, _ := time.Parse("2006-01-02", d["date"].(string)); day.Weekday() == time.Sunday && d["marked"].(float64) == 0 {
			require.Equal(t, "Sunday", n)
			sundays++
		}
	}
	require.GreaterOrEqual(t, sundays, 4)
	require.Equal(t, "Holiday: Local festival", notes[hol])
	marked := int(in["schoolDays"].(float64))
	require.GreaterOrEqual(t, marked, 1)
	require.Empty(t, notes[today], "a marked day has no note")

	// By standard: each standard once, with the divisions added together.
	std := in["attendanceByStandard"].([]interface{})
	require.NotEmpty(t, std)
	divs := in["attendanceByDivision"].([]interface{})
	sum := 0.0
	for _, d := range divs {
		dm := d.(map[string]interface{})
		require.NotEmpty(t, dm["standard"])
		sum += dm["marked"].(float64)
	}
	stdSum := 0.0
	seen := map[string]bool{}
	for _, s := range std {
		sm := s.(map[string]interface{})
		require.False(t, seen[sm["label"].(string)], "a standard is listed once")
		seen[sm["label"].(string)] = true
		stdSum += sm["marked"].(float64)
	}
	require.Equal(t, sum, stdSum)

	// Wrong role and another school see nothing.
	e.must(403, "GET", url, w.Parent1Tok, nil)
	e.must(403, "GET", url, w.Student1Tok, nil)
	e.must(403, "GET", url, other.PrincipalTok, nil)
}
