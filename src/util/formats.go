package util

// Formats every school record must follow, in one place so the API, the
// onboarding upload and the web forms agree. Each Normalize function
// accepts the common ways people type a value and returns the one stored
// form, or an error message a person can act on.

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// Standards are the stored names of the standards a school can have, in
// order, with their grade levels.
var Standards = []struct {
	Name  string
	Level int
}{
	{"Nursery", -3}, {"LKG", -2}, {"UKG", -1},
	{"1", 1}, {"2", 2}, {"3", 3}, {"4", 4}, {"5", 5}, {"6", 6},
	{"7", 7}, {"8", 8}, {"9", 9}, {"10", 10}, {"11", 11}, {"12", 12},
}

var romanStandards = map[string]int{"I": 1, "II": 2, "III": 3, "IV": 4, "V": 5, "VI": 6, "VII": 7, "VIII": 8, "IX": 9, "X": 10, "XI": 11, "XII": 12}

var ordinalSuffix = regexp.MustCompile(`^(\d{1,2})(ST|ND|RD|TH)?$`)

// NormalizeStandard reads a standard ("4", "04", "4th", "Class 4", "Std
// IV", "4th standard", "nursery") and returns its stored name ("4",
// "Nursery") and grade level. Anything else is refused.
func NormalizeStandard(raw string) (string, int, error) {
	n := strings.ToUpper(strings.Join(strings.Fields(raw), " "))
	for _, p := range []string{"CLASS ", "STD. ", "STD ", "STANDARD ", "GRADE "} {
		n = strings.TrimPrefix(n, p)
	}
	for _, p := range []string{" STANDARD", " STD", " CLASS", " GRADE"} {
		n = strings.TrimSuffix(n, p)
	}
	switch n {
	case "NURSERY", "PRE-NURSERY", "PREP", "PRE NURSERY":
		return "Nursery", -3, nil
	case "LKG":
		return "LKG", -2, nil
	case "UKG":
		return "UKG", -1, nil
	}
	if v, ok := romanStandards[n]; ok {
		return strconv.Itoa(v), v, nil
	}
	if m := ordinalSuffix.FindStringSubmatch(n); m != nil {
		v, _ := strconv.Atoi(m[1])
		if v >= 1 && v <= 12 {
			return strconv.Itoa(v), v, nil
		}
	}
	return "", 0, fmt.Errorf("the standard must be Nursery, LKG, UKG or 1 to 12 (for example 4, not %q)", strings.TrimSpace(raw))
}

// StandardName is the stored name of a grade level ("" if none).
func StandardName(level int) string {
	for _, s := range Standards {
		if s.Level == level {
			return s.Name
		}
	}
	return ""
}

var sectionRe = regexp.MustCompile(`^[A-Z]{1,2}$`)

// NormalizeSection reads a division letter ("a", " B ") and returns it in
// capitals: one or two letters, so divisions read 4-A, 10-B.
func NormalizeSection(raw string) (string, error) {
	s := strings.ToUpper(strings.TrimSpace(raw))
	if !sectionRe.MatchString(s) {
		return "", fmt.Errorf("the division must be one or two letters, such as A or B (it is shown as 4-A), not %q", strings.TrimSpace(raw))
	}
	return s, nil
}

var yearRe = regexp.MustCompile(`^(20\d\d)\s*[-/]\s*(\d\d|20\d\d)$`)

// NormalizeAcademicYear reads "2026-27", "2026-2027" or "2026/27" and
// returns "2026-27". The second year must follow the first.
func NormalizeAcademicYear(raw string) (string, error) {
	m := yearRe.FindStringSubmatch(strings.TrimSpace(raw))
	if m == nil {
		return "", fmt.Errorf("the academic year must look like 2026-27, not %q", strings.TrimSpace(raw))
	}
	first, _ := strconv.Atoi(m[1])
	second, _ := strconv.Atoi(m[2])
	if second >= 100 {
		second %= 100
	}
	if second != (first+1)%100 {
		return "", fmt.Errorf("the academic year must be two years in a row, such as %d-%02d", first, (first+1)%100)
	}
	return fmt.Sprintf("%d-%02d", first, second), nil
}

var admissionRe = regexp.MustCompile(`^[A-Z0-9][A-Z0-9/-]{0,29}$`)

// NormalizeAdmissionNumber reads an admission number: letters, digits, "/"
// and "-", up to 30, starting with a letter or digit; stored in capitals,
// so "adm-12" and "ADM-12" are the same number.
func NormalizeAdmissionNumber(raw string) (string, error) {
	s := strings.ToUpper(strings.TrimSpace(raw))
	if !admissionRe.MatchString(s) || strings.HasSuffix(s, "-") || strings.HasSuffix(s, "/") {
		return "", fmt.Errorf("the admission number must be letters, digits, / or - (such as ADM-2026-014), up to 30, not %q", strings.TrimSpace(raw))
	}
	return s, nil
}

var rollRe = regexp.MustCompile(`^0*([1-9][0-9]{0,2})$`)

// NormalizeRollNumber reads a roll number: a whole number from 1 to 999
// ("07" is stored as "7"). Empty stays empty (not yet given).
func NormalizeRollNumber(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil
	}
	m := rollRe.FindStringSubmatch(s)
	if m == nil {
		return "", fmt.Errorf("the roll number must be a number from 1 to 999, not %q", s)
	}
	return m[1], nil
}

// Genders and BloodGroups are the values a student record may hold.
var (
	Genders     = []string{"MALE", "FEMALE", "OTHER"}
	BloodGroups = []string{"A+", "A-", "B+", "B-", "AB+", "AB-", "O+", "O-"}
)

// NormalizeChoice returns raw in capitals if it is one of allowed (empty
// stays empty).
func NormalizeChoice(field, raw string, allowed []string) (string, error) {
	s := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(raw), " ", ""))
	if s == "" {
		return "", nil
	}
	for _, a := range allowed {
		if s == a {
			return s, nil
		}
	}
	return "", fmt.Errorf("%s must be one of %s", field, strings.Join(allowed, ", "))
}

// CheckPersonName refuses a name with digits or symbols: letters (any
// script), spaces, and . ' - only, with at least one letter.
func CheckPersonName(field, name string) error {
	letters := 0
	for _, r := range name {
		switch {
		case unicode.IsLetter(r) || unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Mc, r):
			letters++
		case r == ' ' || r == '.' || r == '\'' || r == '-':
		default:
			return fmt.Errorf("%s may hold only letters, spaces, . ' and -", field)
		}
	}
	if letters == 0 && strings.TrimSpace(name) != "" {
		return fmt.Errorf("%s must contain letters", field)
	}
	return nil
}
