package academic

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGradeLevelOf(t *testing.T) {
	cases := map[string]interface{}{
		"1": 1, "2": 2, "10": 10, "12": 12, " 6 ": 6, "Class 9": 9, "std 4": 4,
		"Nursery": -3, "LKG": -2, "ukg": -1,
		"13": nil, "0": nil, "Science": nil, "": nil,
	}
	for name, want := range cases {
		got := GradeLevelOf(name)
		if want == nil {
			require.Nil(t, got, name)
			continue
		}
		require.NotNil(t, got, name)
		require.Equal(t, want, *got, name)
	}
}

func TestCheckClassFields(t *testing.T) {
	l, err := checkClassFields("7", "A", "2026-27", nil)
	require.NoError(t, err)
	require.Equal(t, 7, *l)
	over := 3
	l, err = checkClassFields("Sunflower", "A", "2026-27", &over)
	require.NoError(t, err)
	require.Equal(t, 3, *l)
	bad := 21
	_, err = checkClassFields("7", "A", "2026-27", &bad)
	require.Error(t, err)
	_, err = checkClassFields(string(make([]byte, 51)), "A", "2026-27", nil)
	require.Error(t, err)
}
