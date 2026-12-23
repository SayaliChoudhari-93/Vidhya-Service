package complaint

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/repository"
)

func TestNewServiceNeedsAKey(t *testing.T) {
	_, err := NewService(nil, "short", nil, nil, nil)
	require.Error(t, err)
}

func TestNextDigestIsEightAMIndia(t *testing.T) {
	// 01:00 UTC = 06:30 IST: today at 08:00 IST (02:30 UTC).
	n := nextDigest(time.Date(2026, 12, 22, 1, 0, 0, 0, time.UTC))
	require.Equal(t, time.Date(2026, 12, 22, 2, 30, 0, 0, time.UTC), n.UTC())
	// 03:00 UTC = 08:30 IST: tomorrow.
	n = nextDigest(time.Date(2026, 12, 22, 3, 0, 0, 0, time.UTC))
	require.Equal(t, time.Date(2026, 12, 23, 2, 30, 0, 0, time.UTC), n.UTC())
}

func TestCheckStatus(t *testing.T) {
	for _, ok := range []string{"", "open", " IN_PROGRESS ", "RESOLVED"} {
		_, err := checkStatus(ok)
		require.NoError(t, err, ok)
	}
	_, err := checkStatus("CLOSED")
	require.Error(t, err)
}

func TestDigestTextIsNumbersOnly(t *testing.T) {
	now := time.Date(2026, 12, 22, 3, 0, 0, 0, time.UTC)
	since := now.Add(-72 * time.Hour)
	title, body := digestText(now, &repository.ComplaintCounts{Total: 5, Open: 1, InProgress: 1, Pending: 2, Resolved: 3, NewToday: 1, OldestPendingSince: &since}, now)
	require.Equal(t, "Complaint box, 22 Dec: 2 pending, 3 resolved", title)
	require.Contains(t, body, "Total complaints: 5")
	require.Contains(t, body, "Pending: 2 (1 open, 1 in progress)")
	require.Contains(t, body, "waiting 3 day(s)")
	_, body = digestText(now, &repository.ComplaintCounts{}, now)
	require.NotContains(t, body, "Oldest")
}

func TestCheckText(t *testing.T) {
	v := "  short  "
	require.Error(t, checkText(&v, 10, 20, "note"))
	v = "ten letters ok"
	require.NoError(t, checkText(&v, 10, 20, "note"))
	v = "bell\x07 character here"
	require.Error(t, checkText(&v, 10, 40, "note"))
}
