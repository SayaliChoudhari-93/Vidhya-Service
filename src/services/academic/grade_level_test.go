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
	f, err := checkClassFields("7", "a", "2026-2027", nil)
	require.NoError(t, err)
	require.Equal(t, classFields{Name: "7", Section: "A", AcademicYear: "2026-27", Level: 7}, f)
	for in, want := range map[string]string{"4th standard": "4", "Class 4": "4", "IV": "4", "04": "4", "std 10": "10", "nursery": "Nursery", "lkg": "LKG"} {
		f, err := checkClassFields(in, "B", "2026-27", nil)
		require.NoError(t, err, in)
		require.Equal(t, want, f.Name, in)
	}
	four := 4
	_, err = checkClassFields("4", "A", "2026-27", &four)
	require.NoError(t, err)
	// Refused: names that are not a standard, divisions that are not
	// letters ("4th standerd-A" from the UI), bad years, a level that
	// does not match.
	for _, c := range [][3]string{
		{"Sunflower", "A", "2026-27"}, {"4th standerd", "A", "2026-27"}, {"13", "A", "2026-27"}, {"0", "A", "2026-27"},
		{"4", "4th standerd-A", "2026-27"}, {"4", "A1", "2026-27"}, {"4", "", "2026-27"}, {"4", "ABC", "2026-27"},
		{"4", "A", "2026"}, {"4", "A", "2026-28"}, {"4", "A", "year"},
	} {
		_, err := checkClassFields(c[0], c[1], c[2], nil)
		require.Error(t, err, c)
	}
	bad := 5
	_, err = checkClassFields("7", "A", "2026-27", &bad)
	require.Error(t, err)
}
