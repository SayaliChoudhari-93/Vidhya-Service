package web

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/app"
	"vidhya-service/src/config"
	"vidhya-service/src/model"
	"vidhya-service/src/services/auth"
	"vidhya-service/src/testutil"
	"vidhya-service/src/util"
)

const (
	prefix      = "/vidhyaservice"
	testPass    = "Test#Pass2026"
	adminEmail  = "root@platform.test"
	adminPhone  = "+919000000001"
	allTables   = "all"
	phoneSuffix = 1000
)

var phoneSeq atomic.Int64

func nextPhone() string { return fmt.Sprintf("+9198%08d", phoneSuffix+phoneSeq.Add(1)) }

// testEnv is a fully wired service (real router, real services, in-memory
// SQLite) used by every HTTP-level test.
type testEnv struct {
	t       *testing.T
	a       *app.App
	h       http.Handler
	adminID string
	admin   string // bearer token
}

func allModels() []interface{} { return testutil.AllModels() }

func newTestEnv(t *testing.T, env map[string]string) *testEnv {
	t.Helper()
	defaults := map[string]string{
		"APP_ENV":                    "test",
		"JWT_SECRET":                 "integration-test-secret-0123456789abcdef",
		"MFA_ENCRYPTION_KEY":         "integration-test-mfa-key-0123456789abcd",
		"PII_ENCRYPTION_KEY":         "integration-test-pii-key-0123456789abcd",
		"APP_RATE_LIMIT_PER_MINUTE":  "100000",
		"AUTH_RATE_LIMIT_PER_MINUTE": "100000",
		"APP_SERVER_ALLOWED_ORIGINS": "https://app.vidhya.test",
		"APP_PUBLIC_URL":             "https://app.vidhya.test",
		"LOG_LEVEL":                  "ERROR",
		"MEDIA_DIR":                  t.TempDir(),
	}
	for k, v := range env {
		defaults[k] = v
	}
	for k, v := range defaults {
		t.Setenv(k, v)
	}
	cfg, err := config.Read()
	require.NoError(t, err)

	db := testutil.NewDB(t)

	a, err := app.New(context.Background(), cfg, db)
	require.NoError(t, err)

	e := &testEnv{t: t, a: a, h: NewRouter(a)}
	admin, err := a.AuthService.CreateUser(context.Background(), auth.CreateUserRequest{
		Role: model.RoleAdmin, FirstName: "Platform", LastName: "Admin", Email: adminEmail, Phone: adminPhone, Password: testPass,
	})
	require.NoError(t, err)
	e.adminID = admin.ID
	e.admin = e.tokenFor(admin.ID)
	return e
}

// tokenFor mints a valid access token for an existing user.
func (e *testEnv) tokenFor(userID string) string {
	e.t.Helper()
	u, err := e.a.UserRepo.GetByID(context.Background(), userID)
	require.NoError(e.t, err)
	sid := ""
	if u.SchoolID != nil {
		sid = *u.SchoolID
	}
	tok, _, err := e.a.JWTIssuer.GenerateAccessToken(util.TokenSubject{
		UserID: u.ID, SchoolID: sid, Email: u.Email, Role: u.Role, Version: u.TokenVersion,
	})
	require.NoError(e.t, err)
	return tok
}

type resp struct {
	*httptest.ResponseRecorder
	t *testing.T
}

func (r resp) json(v interface{}) {
	r.t.Helper()
	require.NoError(r.t, json.Unmarshal(r.Body.Bytes(), v), r.Body.String())
}

func (r resp) m() map[string]interface{} {
	var out map[string]interface{}
	r.json(&out)
	return out
}

func (r resp) errCode() string {
	var env struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal(r.Body.Bytes(), &env)
	return env.Error.Code
}

func (e *testEnv) req(method, path, token string, body interface{}, headers ...string) resp {
	e.t.Helper()
	var rd io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		rd = strings.NewReader(b)
	default:
		buf, err := json.Marshal(b)
		require.NoError(e.t, err)
		rd = bytes.NewReader(buf)
	}
	r := httptest.NewRequest(method, prefix+path, rd)
	r.Header.Set("Content-Type", "application/json")
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, r)
	return resp{ResponseRecorder: w, t: e.t}
}

func (e *testEnv) must(status int, method, path, token string, body interface{}) resp {
	e.t.Helper()
	r := e.req(method, path, token, body)
	require.Equal(e.t, status, r.Code, "%s %s -> %s", method, path, r.Body.String())
	return r
}

// world is one fully provisioned school with a known cast of users.
type world struct {
	SchoolID, Code                string
	Principal, Teacher1, Teacher2 string // user IDs
	Student1, Student2, Parent1   string
	Class1, Class2                string // Teacher1 teaches Class1 only
	Maths, Science                string // subject IDs
	Exam1                         string // exam in Class1
	Attendance1                   string // attendance row for Student1
	FeeItem, StudentFee           string
	PrincipalTok, Teacher1Tok     string
	Teacher2Tok, Student1Tok      string
	Student2Tok, Parent1Tok       string
	Accountant, AccountantTok     string
}

// seedSchool onboards a school through the real one-call onboarding API and
// then adds students/parent/exam/attendance/fees through the real APIs.
func (e *testEnv) seedSchool(code string) *world {
	e.t.Helper()
	lc := strings.ToLower(code)
	payload := map[string]interface{}{
		"school":       map[string]string{"name": "School " + code, "code": code, "address": "New Delhi"},
		"principal":    map[string]string{"firstName": "Pri", "lastName": code, "email": "principal@" + lc + ".test", "phone": nextPhone()},
		"academicYear": map[string]string{"name": "2026-27", "startDate": "2026-04-01", "endDate": "2027-03-31"},
		"subjects":     []map[string]string{{"name": "Mathematics", "code": "MATH"}, {"name": "Science", "code": "SCI"}},
		"teachers": []map[string]string{
			{"firstName": "Tea", "lastName": "One", "email": "t1@" + lc + ".test", "phone": nextPhone(), "employeeNumber": "E1"},
			{"firstName": "Tea", "lastName": "Two", "email": "t2@" + lc + ".test", "phone": nextPhone(), "employeeNumber": "E2"},
		},
		"classes": []map[string]interface{}{
			{"name": "10", "section": "A", "classTeacherEmail": "t1@" + lc + ".test",
				"subjects": []map[string]string{{"subject": "Mathematics", "teacherEmail": "t1@" + lc + ".test"}}},
			{"name": "10", "section": "B", "subjects": []map[string]string{{"subject": "Science", "teacherEmail": "t2@" + lc + ".test"}}},
		},
	}
	var ob struct {
		SchoolID    string            `json:"schoolId"`
		PrincipalID string            `json:"principalId"`
		Subjects    map[string]string `json:"subjects"`
		Teachers    map[string]string `json:"teachers"`
		Classes     []struct {
			ID, Section string
		} `json:"classes"`
	}
	e.must(201, "POST", "/v1/onboarding/schools", e.admin, payload).json(&ob)

	w := &world{SchoolID: ob.SchoolID, Code: code, Principal: ob.PrincipalID,
		Teacher1: ob.Teachers["t1@"+lc+".test"], Teacher2: ob.Teachers["t2@"+lc+".test"],
		Maths: ob.Subjects["Mathematics"], Science: ob.Subjects["Science"]}
	for _, c := range ob.Classes {
		if c.Section == "A" {
			w.Class1 = c.ID
		} else {
			w.Class2 = c.ID
		}
	}
	w.PrincipalTok = e.tokenFor(w.Principal)
	base := "/v1/schools/" + w.SchoolID

	student := func(n, class string) string {
		var s struct {
			UserID string `json:"userId"`
		}
		e.must(201, "POST", base+"/students", w.PrincipalTok, map[string]interface{}{
			"firstName": "Stu", "lastName": nm(n + code), "email": "s" + n + "@" + lc + ".test", "phone": nextPhone(),
			"password": testPass, "admissionNumber": "ADM-" + n, "rollNumber": n, "classId": class,
		}).json(&s)
		return s.UserID
	}
	w.Student1 = student("1", w.Class1)
	w.Student2 = student("2", w.Class2)

	var p struct {
		ID string `json:"id"`
	}
	e.must(201, "POST", base+"/parents", w.PrincipalTok, map[string]string{
		"firstName": "Par", "lastName": "Ent" + nm(code), "email": "p1@" + lc + ".test", "phone": nextPhone(), "password": testPass,
	}).json(&p)
	w.Parent1 = p.ID
	e.must(201, "POST", base+"/parents/"+w.Parent1+"/children/"+w.Student1, w.PrincipalTok, nil)

	var ex struct {
		ID string `json:"id"`
	}
	e.must(201, "POST", base+"/exams", w.PrincipalTok, map[string]interface{}{
		"name": "Unit 1", "classId": w.Class1, "subjectId": w.Maths, "examType": "UNIT_TEST", "examDate": "2026-07-10", "maxMarks": 50,
	}).json(&ex)
	w.Exam1 = ex.ID

	var att struct {
		ID string `json:"id"`
	}
	e.must(201, "POST", base+"/attendance", w.PrincipalTok, map[string]string{
		"studentId": w.Student1, "classId": w.Class1, "date": "2026-07-01", "status": "PRESENT",
	}).json(&att)
	w.Attendance1 = att.ID

	var fi struct {
		ID string `json:"id"`
	}
	e.must(201, "POST", base+"/fee-items", w.PrincipalTok, map[string]interface{}{"name": "Tuition", "amount": 12000}).json(&fi)
	w.FeeItem = fi.ID
	var sf struct {
		ID string `json:"id"`
	}
	e.must(201, "POST", base+"/student-fees", w.PrincipalTok, map[string]interface{}{
		"studentUserId": w.Student1, "feeItemId": w.FeeItem,
	}).json(&sf)
	w.StudentFee = sf.ID

	w.Teacher1Tok = e.tokenFor(w.Teacher1)
	w.Teacher2Tok = e.tokenFor(w.Teacher2)
	w.Student1Tok = e.tokenFor(w.Student1)
	w.Student2Tok = e.tokenFor(w.Student2)
	w.Parent1Tok = e.tokenFor(w.Parent1)

	var acc struct {
		ID string `json:"id"`
	}
	e.must(201, "POST", base+"/accountants", w.PrincipalTok, map[string]string{
		"firstName": "Acc", "lastName": "Ount" + nm(code), "email": "acc@" + lc + ".test", "phone": nextPhone(), "password": testPass,
	}).json(&acc)
	w.Accountant = acc.ID
	w.AccountantTok = e.tokenFor(w.Accountant)
	return w
}

func (e *testEnv) count(m interface{}, where ...interface{}) int64 {
	e.t.Helper()
	var n int64
	q := e.a.DB.Model(m)
	if len(where) > 0 {
		q = q.Where(where[0], where[1:]...)
	}
	require.NoError(e.t, q.Count(&n).Error)
	return n
}

func jsonUnmarshal(b []byte, v interface{}) error { return json.Unmarshal(b, v) }

func okHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
}

func httpHandlerFunc(f func()) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { f(); w.WriteHeader(http.StatusOK) })
}

func (e *testEnv) serve(h http.Handler, method, path string) resp {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(method, path, nil))
	return resp{ResponseRecorder: w, t: e.t}
}

// expert records the teacher as expert in the subjects (keeping any
// expertise they already have), as the principal does before giving them
// a subject in a division or a timetable period.
func (e *testEnv) expert(w *world, teacherID string, subjectIDs ...string) {
	e.t.Helper()
	var have []struct {
		SubjectID string `json:"subjectId"`
	}
	e.must(200, "GET", "/v1/schools/"+w.SchoolID+"/teachers/"+teacherID+"/expertise", w.PrincipalTok, nil).json(&have)
	ids := append([]string{}, subjectIDs...)
	for _, h := range have {
		ids = append(ids, h.SubjectID)
	}
	e.must(200, "PUT", "/v1/schools/"+w.SchoolID+"/teachers/"+teacherID+"/expertise", w.PrincipalTok, map[string]interface{}{"subjectIds": ids})
}

// nm turns a school code into letters for a person's name (names hold no
// digits): "LCO2" -> "LCOC".
func nm(code string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return 'A' + (r - '0')
		}
		return r
	}, code)
}
