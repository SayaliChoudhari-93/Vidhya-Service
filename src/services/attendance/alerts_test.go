package attendance

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
)

func TestAlertKind(t *testing.T) {
	A, P, L, H := model.AttendanceAbsent, model.AttendancePresent, model.AttendanceLate, model.AttendanceHalfDay
	cases := []struct {
		before, after model.AttendanceStatus
		want          string
	}{
		{"", A, model.NotifyAbsent},
		{P, A, model.NotifyAbsent},
		{L, A, model.NotifyAbsent},
		{A, A, ""},
		{A, P, model.NotifyAbsenceCorrected},
		{A, H, model.NotifyAbsenceCorrected},
		{"", P, ""},
		{P, L, ""},
	}
	for _, c := range cases {
		require.Equal(t, c.want, alertKind(change{before: c.before, after: c.after}), "%s -> %s", c.before, c.after)
	}
}

func TestInWindowUsesIndianDate(t *testing.T) {
	// 23:00 UTC on 21 Dec is already 22 Dec in India.
	now := time.Date(2026, 12, 21, 23, 0, 0, 0, time.UTC)
	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }
	require.True(t, inWindow(day(22), now))
	require.True(t, inWindow(day(20), now))
	require.False(t, inWindow(day(19), now), "three days back is too old")
	require.False(t, inWindow(day(23), now), "future dates never alert")
}

func TestAbsenceMessage(t *testing.T) {
	d := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	title, body := absenceMessage(model.NotifyAbsent, "Riya", d)
	require.Equal(t, "Riya was marked absent on 22 Dec", title)
	require.Contains(t, body, "Tuesday 22 December 2026")
	require.Contains(t, body, "apply for leave")
	title, body = absenceMessage(model.NotifyAbsenceCorrected, "Riya", d)
	require.Contains(t, title, "Correction")
	require.Contains(t, body, "please ignore the earlier message")
	title, _ = absenceMessage(model.NotifyAbsent, "", d)
	require.Contains(t, title, "Your child")
}

func TestNoAlertsWhenDisabled(t *testing.T) {
	// A service without EnableFamilyAlerts must not touch anything.
	s := &Service{now: time.Now}
	s.alertFamilies(context.Background(), "school", time.Now(), nil, []change{{studentID: "x", after: model.AttendanceAbsent}})
}
