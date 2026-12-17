package operations

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestDateRange(t *testing.T) {
	now := time.Date(2026, 7, 18, 15, 4, 5, 0, time.UTC)
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

	from, to, err := dateRange("", "", now)
	require.NoError(t, err)
	require.Equal(t, day(2026, 7, 1), from, "defaults to the first of the month")
	require.Equal(t, day(2026, 7, 18), to, "defaults to today, without the time of day")

	from, to, err = dateRange("2026-04-01", "2026-04-30", now)
	require.NoError(t, err)
	require.Equal(t, day(2026, 4, 1), from)
	require.Equal(t, day(2026, 4, 30), to)

	from, to, err = dateRange("2026-05-05", "2026-05-05", now)
	require.NoError(t, err)
	require.Equal(t, from, to, "a single day is allowed")

	for _, bad := range [][2]string{{"01-04-2026", ""}, {"", "2026/04/30"}, {"2026-13-01", ""}, {"2026-05-02", "2026-05-01"}} {
		_, _, err := dateRange(bad[0], bad[1], now)
		require.Error(t, err, "%v", bad)
	}
}
