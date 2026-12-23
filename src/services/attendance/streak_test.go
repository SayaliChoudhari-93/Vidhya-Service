package attendance

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
)

func TestAbsentStreak(t *testing.T) {
	d := func(n int) time.Time { return time.Date(2026, 12, 22+n, 0, 0, 0, 0, time.UTC) }
	row := func(n int, s model.AttendanceStatus) model.Attendance { return model.Attendance{Date: d(n), Status: s} }
	A, P := model.AttendanceAbsent, model.AttendancePresent

	require.Equal(t, 0, absentStreak(nil, nil))
	require.Equal(t, 3, absentStreak([]model.Attendance{row(0, A), row(-1, A), row(-3, A), row(-4, P)}, nil),
		"a day with no mark (weekend, holiday) does not break the run")
	require.Equal(t, 1, absentStreak([]model.Attendance{row(0, A), row(-1, P), row(-2, A)}, nil))
	require.Equal(t, 0, absentStreak([]model.Attendance{row(0, P), row(-1, A)}, nil))
	leave := []model.LeaveRequest{{FromDate: d(-1), ToDate: d(-1)}}
	require.Equal(t, 1, absentStreak([]model.Attendance{row(0, A), row(-1, A), row(-2, A)}, leave), "approved leave ends the run")
	require.Equal(t, 0, absentStreak([]model.Attendance{row(-1, A)}, leave))

	title, body := streakMessage("Riya", 4, d(0))
	require.Equal(t, "Riya has been absent 4 school days in a row", title)
	require.Contains(t, body, "Tuesday 22 December 2026")
	title, _ = streakMessage("", 3, d(0))
	require.Contains(t, title, "Your child")
}
