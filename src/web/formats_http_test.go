package web

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// Records keep one format: a standard is Nursery, LKG, UKG or 1 to 12; a
// division is letters (shown 4-A); a year is 2026-27; admission numbers
// are capital letters, digits, / and -, unique in any case; roll numbers
// are 1 to 999; names hold no digits.
func TestRecordFormats(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("FMT")
	base := "/v1/schools/" + w.SchoolID
	class := func(name, section, year string) resp {
		return e.req("POST", base+"/classes", w.PrincipalTok, map[string]interface{}{"name": name, "section": section, "academicYear": year})
	}
	// What the UI was letting through.
	for _, c := range [][3]string{
		{"4th standerd", "A", "2026-27"}, {"4", "4th standerd-A", "2026-27"}, {"Sunflower", "A", "2026-27"},
		{"4", "A1", "2026-27"}, {"4", "A", "2026-28"}, {"4", "A", "26-27"}, {"14", "A", "2026-27"},
	} {
		require.Equal(t, 400, class(c[0], c[1], c[2]).Code, c)
	}
	// Common ways of writing it are stored in one form.
	var got struct {
		ID, Name, Section, AcademicYear string
		GradeLevel                      int
	}
	r := class("4th standard", "a", "2026-2027")
	require.Equal(t, 201, r.Code, r.Body.String())
	r.json(&got)
	require.Equal(t, "4", got.Name)
	require.Equal(t, "A", got.Section)
	require.Equal(t, "2026-27", got.AcademicYear)
	require.Equal(t, 4, got.GradeLevel)
	require.Equal(t, 409, class("Class IV", "A", "2026-27").Code, "4-A exists already, however it is written")
	e.must(400, "POST", base+"/classes", w.PrincipalTok, map[string]interface{}{"name": "4", "section": "B", "academicYear": "2026-27", "gradeLevel": 5})
	e.must(400, "POST", base+"/classes/divisions", w.PrincipalTok, map[string]interface{}{"name": "5", "academicYear": "2026-27",
		"divisions": []map[string]string{{"section": "A"}, {"section": "5th-B"}}})
	e.must(400, "PUT", base+"/classes/"+got.ID, w.PrincipalTok, map[string]string{"section": "A-1"})
	e.must(200, "PUT", base+"/classes/"+got.ID, w.PrincipalTok, map[string]string{"section": "c"})
	// An empty division may change standard; one with students may not.
	e.must(200, "PUT", base+"/classes/"+got.ID, w.PrincipalTok, map[string]string{"name": "5"})
	e.must(409, "PUT", base+"/classes/"+w.Class1, w.PrincipalTok, map[string]string{"name": "9"})
	e.must(200, "PUT", base+"/classes/"+w.Class1, w.PrincipalTok, map[string]string{"name": "10"})

	student := func(adm, roll, last string) resp {
		return e.req("POST", base+"/students", w.PrincipalTok, map[string]interface{}{
			"firstName": "Riya", "lastName": last, "email": "f" + roll + adm + "@fmt.test", "phone": nextPhone(),
			"password": testPass, "admissionNumber": adm, "rollNumber": roll, "classId": got.ID, "gender": "female", "bloodGroup": "o+"})
	}
	for _, c := range [][3]string{
		{"ADM 1", "5", "Rao"}, {"-ADM1", "5", "Rao"}, {"ADM1-", "5", "Rao"}, {"ADM#1", "5", "Rao"},
		{"ADM-1", "R5", "Rao"}, {"ADM-1", "0", "Rao"}, {"ADM-1", "1000", "Rao"}, {"ADM-1", "5", "Rao2"},
	} {
		require.Equal(t, 400, student(c[0], c[1], c[2]).Code, c)
	}
	var s struct {
		UserID, AdmissionNumber, RollNumber, Gender, BloodGroup string
	}
	r = student("adm-2026/014", "07", "D'Souza")
	require.Equal(t, 201, r.Code, r.Body.String())
	r.json(&s)
	require.Equal(t, "ADM-2026/014", s.AdmissionNumber)
	require.Equal(t, "7", s.RollNumber)
	require.Equal(t, "FEMALE", s.Gender)
	require.Equal(t, "O+", s.BloodGroup)
	require.Equal(t, 409, student("ADM-2026/014", "8", "Rao").Code, "same admission number in another case")
	require.Equal(t, 409, student("ADM-15", "7", "Rao").Code, "roll 7 is taken in the division")
	e.must(400, "PUT", base+"/students/"+s.UserID, w.PrincipalTok, map[string]string{"rollNumber": "seven"})
	e.must(400, "PUT", base+"/students/"+s.UserID, w.PrincipalTok, map[string]string{"bloodGroup": "Z"})
	e.must(200, "PUT", base+"/students/"+s.UserID, w.PrincipalTok, map[string]string{"rollNumber": "12"})
}
