package daily

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestNextAndToday(t *testing.T) {
	// 01:00 UTC = 06:30 IST -> today 08:00 IST (02:30 UTC).
	require.Equal(t, time.Date(2026, 12, 22, 2, 30, 0, 0, time.UTC), Next(time.Date(2026, 12, 22, 1, 0, 0, 0, time.UTC), 8).UTC())
	require.Equal(t, time.Date(2026, 12, 23, 2, 30, 0, 0, time.UTC), Next(time.Date(2026, 12, 22, 3, 0, 0, 0, time.UTC), 8).UTC())
	// 20:00 UTC on 21 Dec is already 22 Dec in India.
	require.Equal(t, time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC), Today(time.Date(2026, 12, 21, 20, 0, 0, 0, time.UTC)))
}
