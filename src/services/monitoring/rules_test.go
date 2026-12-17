package monitoring

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
	"vidhya-service/src/repository"
)

func d(s string) time.Time { t, _ := time.Parse("2006-01-02", s); return t }

func TestLongAbsences(t *testing.T) {
	A, P := model.AttendanceAbsent, model.AttendancePresent
	marks := []repository.DayMark{
		// s1: absent on the last three marked days.
		{StudentID: "s1", Date: d("2026-07-08"), Status: A},
		{StudentID: "s1", Date: d("2026-07-07"), Status: A},
		{StudentID: "s1", Date: d("2026-07-06"), Status: A},
		{StudentID: "s1", Date: d("2026-07-03"), Status: P},
		{StudentID: "s1", Date: d("2026-07-02"), Status: A},
		// s2: absent five days in a row.
		{StudentID: "s2", Date: d("2026-07-08"), Status: A},
		{StudentID: "s2", Date: d("2026-07-07"), Status: A},
		{StudentID: "s2", Date: d("2026-07-06"), Status: A},
		{StudentID: "s2", Date: d("2026-07-03"), Status: A},
		{StudentID: "s2", Date: d("2026-07-02"), Status: A},
		// s3: came back today, so no alert however long the run before.
		{StudentID: "s3", Date: d("2026-07-08"), Status: P},
		{StudentID: "s3", Date: d("2026-07-07"), Status: A},
		{StudentID: "s3", Date: d("2026-07-06"), Status: A},
		{StudentID: "s3", Date: d("2026-07-03"), Status: A},
		// s4: late is not absent.
		{StudentID: "s4", Date: d("2026-07-08"), Status: model.AttendanceLate},
		{StudentID: "s4", Date: d("2026-07-07"), Status: A},
	}
	got := LongAbsences(marks, 3)
	require.Len(t, got, 2)
	require.Equal(t, "s2", got[0].UserID, "longest run first")
	require.Equal(t, 5, got[0].ConsecutiveAbsentDays)
	require.Equal(t, "2026-07-02", got[0].Since)
	require.Equal(t, "s1", got[1].UserID)
	require.Equal(t, 3, got[1].ConsecutiveAbsentDays)
	require.Equal(t, "2026-07-06", got[1].Since)

	require.Len(t, LongAbsences(marks, 6), 0)
	require.Empty(t, LongAbsences(nil, 3))
}

func TestLowAttendance(t *testing.T) {
	totals := []repository.AttendanceTotals{
		{StudentID: "a", Marked: 20, Present: 14},   // 70%
		{StudentID: "b", Marked: 20, Present: 15},   // 75%: at the line, not below
		{StudentID: "c", Marked: 9, Present: 0},     // too few days to judge
		{StudentID: "d", Marked: 30, Present: 12.5}, // 41.7% with half days
	}
	got := LowAttendance(totals, 75)
	require.Len(t, got, 2)
	require.Equal(t, "d", got[0].UserID)
	require.Equal(t, 41.7, got[0].Percent)
	require.Equal(t, "a", got[1].UserID)
	require.Equal(t, 70.0, got[1].Percent)
	require.Equal(t, 20, got[1].DaysMarked)
	require.Empty(t, LowAttendance(totals, 0))
}

func TestCapList(t *testing.T) {
	in := make([]int, maxListed+5)
	require.Len(t, capList(in), maxListed)
	require.Len(t, capList([]int{1}), 1)
}
