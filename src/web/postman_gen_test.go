package web

// The Postman collection (docs/postman/vidhya-service.postman_collection.json)
// is GENERATED, like docs/api/openapi.yaml, from the real router, the
// approved role table (expectedRBAC) and the Go request types (apiDocs).
// So it covers every API, cannot drift from the code, and is proved to work:
//
//   - TestPostmanCollectionCoversEveryRoute: every route has a request.
//   - TestPostmanCollectionIsUpToDate: the committed file is what the code
//     generates.
//   - TestPostmanCollectionRunsAgainstTheAPI: every request is sent, in the
//     collection's order, to the real handlers, with the IDs the earlier
//     requests saved. None may fail with a 5xx, and each must get its
//     expected status.
//
// Regenerate after changing routes or request types:
//
//	UPDATE_POSTMAN=1 go test ./src/web -run TestPostmanCollectionIsUpToDate

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
	"vidhya-service/src/services/sensitive"
)

const (
	postmanPath    = "../../docs/postman/vidhya-service.postman_collection.json"
	postmanEnvPath = "../../docs/postman/vidhya-service-local.postman_environment.json"
)

// pmRequest is one generated request. The runner test uses these structs
// directly; the JSON file is rendered from them.
type pmRequest struct {
	Folder, Name, Method, Path string
	Desc                       string
	Body                       string            // raw JSON (or CSV), with {{variables}}
	ContentType                string            // default application/json
	Query                      [][3]string       // key, value, description; value "" = disabled
	Saves                      map[string]string // variable -> JS expression over j (the response JSON)
	SaveFromBody               map[string]string // variable -> request body field
	Expect                     []int             // accepted statuses
	Token                      string            // variable holding the bearer token; "" = accessToken, "-" = none
	Key                        string            // "METHOD /path" of the route, "" for extra requests
	Needs                      []string          // extra variables it must run after (setup ordering)
	Provides                   []string          // extra variables it stands for (setup ordering)
}

const pmSetup = "Set up a sample school"

// folderOrder runs the collection as a story: sign in, create a school,
// its classes and people, then use every module, and only at the end the
// requests that delete, sign out or switch things off.
var folderOrder = []string{
	"Auth", "Two-factor sign-in", "Schools", "Onboarding", "Users", "Calendar", "Classes and subjects", "People", "Students",
	"Timetable and homework", "Attendance", "Exams and marks", "Fees", "Announcements", "Leave",
	"Departments", "Parent-teacher meetings", "Notifications", "Co-curricular activities", "Custom roles", "Role permissions", "Settings",
	"Me", "Profile changes", "Reports", "Data protection", "Child protection", "Family concerns", "Complaint box", "Emergency button", "Learning", "System",
}

// pmAlias maps a request field to the path variable holding its value.
var pmAlias = map[string]string{
	"studentUser": "student", "teacherUser": "teacher", "fromClass": "class", "toClass": "class2",
	"user": "user", "academicYear": "year", "feeItem": "fee_item", "concessionType": "concession_type",
	"parentUser": "parent", "organizer": "teacher", "classSubject": "class_subject",
	"student": "student", "class": "class", "subject": "subject", "exam": "exam", "teacher": "teacher",
	"customRole": "role", "role": "role", "term": "term", "activity": "activity", "plan": "plan",
	"meeting": "meeting", "staff": "staff", "parent": "parent", "classTeacher": "teacher", "inCharge": "teacher",
	"fromAcademicYear": "year", "toAcademicYear": "year", "subjectUser": "student",
	"feePlan": "fee_plan", "studentFee": "student_fee", "payment": "payment", "approver": "user", "reviewer": "user",
}

// pmCanonical: the one create that saves each shared ID. Other routes
// under a create's path (e.g. activities/{activity_id}/registrations/
// {student_id}) must not overwrite it.
var pmCanonical = map[string]string{
	"student_id": "/students", "class_id": "/classes", "teacher_id": "/teachers", "parent_id": "/parents",
	"user_id": "/staff", "year_id": "/academic-years",
}

var camelWord = regexp.MustCompile(`[A-Z]`)

func snake(s string) string {
	return strings.ToLower(camelWord.ReplaceAllStringFunc(s, func(m string) string { return "_" + m }))
}

// idVar is the {{variable}} for an ID field such as classId or studentUserId.
func idVar(field string) string {
	base := strings.TrimSuffix(strings.TrimSuffix(field, "Ids"), "Id")
	if a, ok := pmAlias[base]; ok {
		return a + "_id"
	}
	return snake(base) + "_id"
}

func pmAadhaar() string {
	first := "23412341234"
	return first + string(sensitive.VerhoeffDigit(first))
}

// pmExample builds an example value for a Go type, by field name.
func pmExample(t reflect.Type, field string, depth int) interface{} {
	for t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	if vals, ok := enumValues[t]; ok {
		return vals[0]
	}
	low := strings.ToLower(field)
	if t == reflect.TypeOf(time.Time{}) {
		switch {
		case strings.Contains(low, "end"):
			return "{{soon_end}}"
		default:
			return "{{soon}}"
		}
	}
	switch t.Kind() {
	case reflect.String:
		return pmString(field, low)
	case reflect.Bool:
		return false
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		switch {
		case strings.Contains(low, "max"):
			return 100
		case strings.Contains(low, "marks"):
			return 75
		case strings.Contains(low, "percent"):
			return 10
		case strings.Contains(low, "day"):
			return 10
		case strings.Contains(low, "minutes"):
			return 15
		case strings.Contains(low, "amount") || strings.Contains(low, "fee"):
			return 1500
		case strings.Contains(low, "period"):
			return 1
		case strings.Contains(low, "weekday") || strings.Contains(low, "dayofweek"):
			return 1
		}
		return 1
	case reflect.Float32, reflect.Float64:
		switch {
		case strings.Contains(low, "max"):
			return 100
		case strings.Contains(low, "marks"):
			return 75
		case strings.Contains(low, "percent"):
			return 10
		}
		return 1500
	case reflect.Slice, reflect.Array:
		if depth > 4 {
			return []interface{}{}
		}
		if t.Elem().Kind() == reflect.String && strings.HasSuffix(field, "Ids") {
			return []interface{}{"{{" + idVar(field) + "}}"}
		}
		return []interface{}{pmExample(t.Elem(), strings.TrimSuffix(field, "s"), depth+1)}
	case reflect.Map:
		return map[string]interface{}{}
	case reflect.Interface:
		return nil
	case reflect.Struct:
		if depth > 4 {
			return map[string]interface{}{}
		}
		out := map[string]interface{}{}
		pmFields(t, out, depth)
		return out
	}
	return nil
}

func pmFields(t reflect.Type, out map[string]interface{}, depth int) {
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		name := strings.Split(f.Tag.Get("json"), ",")[0]
		if name == "-" {
			continue
		}
		if f.Anonymous && name == "" {
			ft := f.Type
			for ft.Kind() == reflect.Ptr {
				ft = ft.Elem()
			}
			if ft.Kind() == reflect.Struct {
				pmFields(ft, out, depth)
				continue
			}
		}
		if name == "" {
			name = f.Name
		}
		out[name] = pmExample(f.Type, name, depth+1)
	}
}

func pmString(field, low string) interface{} {
	switch {
	case strings.HasSuffix(field, "Id") || low == "id":
		return "{{" + idVar(field) + "}}"
	case strings.Contains(low, "email"):
		return "{{rand_email}}"
	case strings.Contains(low, "phone") || strings.Contains(low, "mobile"):
		return "{{rand_phone}}"
	case strings.Contains(low, "password"):
		return "{{newUserPassword}}"
	case low == "aadhaar" || low == "aadhaarnumber":
		return pmAadhaar()
	case strings.Contains(low, "dateofbirth") || low == "dob":
		return "2015-06-15"
	case strings.Contains(low, "enddate") || low == "to" || low == "todate" || strings.Contains(low, "until"):
		return "{{next_month}}"
	case strings.Contains(low, "duedate"):
		return "{{next_week}}"
	case strings.HasSuffix(field, "On") || low == "validfrom" || strings.HasPrefix(low, "registration") && !strings.Contains(low, "question"):
		return "{{today}}"
	case low == "status":
		return string(model.AttendancePresent)
	case low == "mode":
		return "CASH"
	case low == "category":
		return "GENERAL"
	case strings.Contains(low, "date") || low == "from" || low == "fromdate" || low == "lefton" || low == "on" || low == "day":
		return "{{today}}"
	case strings.HasSuffix(low, "at") && (strings.Contains(low, "start") || strings.Contains(low, "end")):
		if strings.Contains(low, "end") {
			return "{{soon_end}}"
		}
		return "{{soon}}"
	case strings.Contains(low, "starttime"):
		return "09:00"
	case strings.Contains(low, "endtime"):
		return "09:45"
	case low == "code" || strings.HasSuffix(low, "code") || strings.HasSuffix(low, "prefix"):
		return "{{rand_code}}"
	case strings.Contains(low, "roll"):
		return "{{rand_roll}}" // a number from 1 to 999
	case strings.Contains(low, "number") || strings.Contains(low, "admission"):
		return "{{rand_num}}"
	case strings.Contains(low, "url") || strings.Contains(low, "link"):
		return "https://meet.example.com/vidhya-ptm"
	case low == "firstname":
		return "Riya"
	case low == "lastname":
		return "Sharma"
	case strings.Contains(low, "academicyear") || low == "year":
		return "2026-27"
	case strings.Contains(low, "reason"):
		return "Recorded while testing the API from Postman"
	case strings.Contains(low, "name") || strings.Contains(low, "title"):
		return "Postman sample " + field
	case strings.Contains(low, "gender"):
		return "FEMALE"
	case low == "designation":
		return model.DesignationTeacher
	case strings.Contains(low, "blood"):
		return "O+"
	case strings.Contains(low, "grade"):
		return "A"
	}
	return "Postman sample " + field
}

const sp = "POST /v1/schools/{school_id}"

// pmKeepInFolder: POSTs that save a value but belong in their own folder.
// A court-order block runs in People, just before it is lifted, so the
// sample parent can still answer the meeting invite later.
var pmKeepInFolder = map[string]bool{
	sp + "/students/{student_id}/parent-blocks": true,
}

// pmSaveFromBody saves a request field (e.g. the new parent's email, for
// signing in as that parent).
var pmSaveFromBody = map[string]map[string]string{
	sp + "/parents": {"parentEmail": "email"},
}

// pmTokens: requests made as someone other than the admin.
var pmTokens = map[string]string{
	sp + "/meetings/{meeting_id}/invites/{student_id}/response": "parentToken",
	"GET /v1/schools/{school_id}/me/notifications":              "parentToken",
	"GET /v1/schools/{school_id}/me/notifications/unread-count": "parentToken",
	sp + "/me/notifications/{notification_id}/read":             "parentToken",
	sp + "/me/notifications/read-all":                           "parentToken",
	"GET /v1/schools/{school_id}/me/meetings":                   "parentToken",
	sp + "/data-requests":                                       "parentToken",
	sp + "/students/{student_id}/consents/parent":               "parentToken",
	sp + "/complaints":                                          "parentToken",
	"GET /v1/schools/{school_id}/me/complaints":                 "parentToken",
	"GET /v1/schools/{school_id}/complaints/people":             "parentToken",
	sp + "/me/complaints/{complaint_id}/resolve":                "parentToken",
	sp + "/me/profile-changes":                                  "parentToken",
	"GET /v1/schools/{school_id}/me/profile-changes":            "parentToken",
	"GET /v1/schools/{school_id}/complaints/{complaint_id}":     "parentToken",
}

// pmProvides: requests the setup folder must include, standing for a
// variable later requests need (the parent-child link).
var pmProvides = map[string][]string{
	sp + "/parents/{parent_id}/children/{student_id}": {"parent_link"},
	// The sample teacher is made an expert in the sample subject before
	// any division or timetable period gives it to them.
	"PUT /v1/schools/{school_id}/teachers/{teacher_id}/expertise": {"expertise"},
}

// pmNeeds are extra variables a request must run after.
var pmNeeds = map[string][]string{
	sp + "/timetable":                   {"expertise"},
	sp + "/classes/{class_id}/subjects": {"expertise"},
}

// pmOverrides fix the routes whose example cannot be guessed from field
// names. Each value replaces or adds a top-level field of the example body;
// nil removes the field (it is optional and would conflict).
var pmOverrides = map[string]map[string]interface{}{
	sp + "/academic-years":              {"isCurrent": true, "name": "2026-27"},
	sp + "/custom-roles":                {"name": "Librarian", "permissions": []string{string(model.PermStudentsDirectory)}},
	sp + "/data-requests":               {"requestType": model.DataRequestAccess, "subjectUserId": "{{student_id}}"},
	sp + "/security-incidents":          {"severity": "LOW", "dataCategories": "contact details", "detectedAt": "{{now}}"},
	sp + "/classes":                     {"name": "Class 6", "section": "A", "gradeLevel": 6},
	sp + "/classes/divisions":           {"name": "Class 6", "gradeLevel": 6, "divisions": []interface{}{map[string]interface{}{"section": "B"}, map[string]interface{}{"section": "C"}}},
	sp + "/exams":                       {"examType": string(model.ExamTypeUnitTest), "examDate": "{{today}}"}, // marks go in only once the exam has taken place
	sp + "/fee-plans":                   {"frequency": "ANNUAL", "gradeLevels": nil},
	sp + "/leave-requests":              {"userId": "{{teacher_id}}", "userType": "TEACHER", "toDate": "{{next_week}}"},
	sp + "/students":                    {"parentId": nil, "dobProof": model.DOBProofBirthCertificate},
	sp + "/staff/{user_id}/assignments": {"validFrom": "{{next_week}}", "allDivisions": true, "classIds": nil}, // today in India can already be tomorrow in UTC
	sp + "/activities": {"category": model.ActivitySports, "capacity": 30, "registrationOpens": "{{today}}", "registrationCloses": "{{next_week}}",
		"startDate": "{{next_week}}", "endDate": "{{next_month}}", "audience": map[string]interface{}{"gradeLevels": []int{6}},
		"inCharges": []interface{}{map[string]interface{}{"userId": "{{teacher_id}}", "duty": "Coach"}}},
	sp + "/announcements":                                             {"gradeLevel": nil},
	"POST /v1/learning/courses":                                       {"kind": nil, "gradeLevel": nil, "gradeLevels": nil, "subjectName": "English", "subjectId": nil, "status": "DRAFT", "pricePaise": nil},
	"PUT /v1/learning/courses/{course_id}":                            {"status": nil, "subjectId": nil, "kind": nil, "gradeLevel": nil, "gradeLevels": nil, "subjectName": nil, "pricePaise": nil},
	"PUT /v1/schools/{school_id}/learning/courses/{course_id}":        {"status": nil, "kind": nil, "gradeLevel": nil, "gradeLevels": nil, "subjectName": nil, "pricePaise": nil},
	sp + "/learning/courses":                                          {"kind": "SYLLABUS", "gradeLevel": 6, "gradeLevels": nil, "subjectName": nil, "status": "DRAFT", "pricePaise": nil},
	"PUT /v1/learning/premium-package-prices":                         {"price1yPaise": 2000000, "price2yPaise": 4000000, "price3yPaise": 5000000},
	"PUT /v1/schools/{school_id}/premium-package/prices":              {"price1yPaise": 1500000, "price2yPaise": nil, "price3yPaise": nil, "reason": "Government school"},
	sp + "/premium-package/orders":                                    {"years": 1},
	sp + "/premium-package/orders/{order_id}/payment":                 {"reference": "UTR-POSTMAN-0001"},
	sp + "/syllabi":                                                   {"gradeLevel": 6, "academicYear": "2026-27"},
	"POST /v1/learning/courses/{course_id}/videos":                    {"youtubeUrl": nil},
	"PUT /v1/learning/videos/{video_id}":                              {"youtubeUrl": nil},
	"PUT /v1/schools/{school_id}/learning/videos/{video_id}":          {"youtubeUrl": nil},
	sp + "/learning/courses/{course_id}/videos":                       {"youtubeUrl": nil},
	sp + "/attendance":                                                {"status": string(model.AttendancePresent), "date": "{{today}}"},
	sp + "/meetings":                                                  {"mode": model.MeetingInPerson, "location": "Room 12"},
	sp + "/students/{student_id}/payments":                            {"mode": "CASH", "paidOn": "{{today}}"},
	sp + "/students/{student_id}/parent-blocks":                       {"orderReference": "Family court order 12/2026"},
	"PUT /v1/schools/{school_id}/classes/{class_id}":                  {"name": "Class 6", "section": "A", "gradeLevel": 6},
	"PUT /v1/schools/{school_id}/students/{student_id}":               {"dobProof": model.DOBProofBirthCertificate, "parentId": nil},
	"PUT /v1/schools/{school_id}/exams/{exam_id}":                     {"examType": string(model.ExamTypeUnitTest), "examDate": "{{today}}"},
	sp + "/fee-plans/{fee_plan_id}/classes":                           {"gradeLevels": []int{6}, "classIds": nil},
	sp + "/student-fees/{student_fee_id}/waive":                       {"amount": nil},
	sp + "/leave-requests/{leave_id}/review":                          {"status": "APPROVED"},
	sp + "/departments/{subject_id}/leave-requests/{leave_id}/review": {"status": "APPROVED"},
	sp + "/me/class-leave-requests/{leave_id}/review":                 {"status": "APPROVED"},
	"PUT /v1/schools/{school_id}/teachers/{teacher_id}/expertise":     {"subjectIds": []string{"{{subject_id}}"}},
	"PUT /v1/schools/{school_id}/subjects/{subject_id}/hod":           {"teacherId": "{{teacher_id}}"},
	sp + "/me/profile-changes":                                        {"field": model.ProfileFieldPhone, "newValue": "+91 98100 00999", "studentUserId": nil, "note": "My new mobile number"},
	"PUT /v1/schools/{school_id}/role-permissions/{role}":             {"permissions": map[string]bool{"teacher.fees.view": false}},
	"PUT /v1/schools/{school_id}/custom-roles/{role_id}":              {"permissions": []string{string(model.PermStudentsDirectory)}},
	"PUT /v1/schools/{school_id}/settings":                            {"childProtectionOfficerId": "{{teacher_id}}", "disabledModules": []string{}, "board": "CBSE", "attendanceMinPercent": 75},
	"PUT /v1/schools/{school_id}/fee-policy":                          {"lateFeeType": "FLAT", "paymentModes": []string{"CASH", "UPI"}, "lateFeeMax": 500, "lateFeeAmount": 50},
	sp + "/consents":                                                  {"verification": "SIGNED_FORM", "consentType": "DATA_PROCESSING", "noticeVersion": 1, "studentUserId": "{{student_id}}", "granted": true},
	sp + "/security-incidents/{incident_id}/notify-families":          {"allStudents": true, "studentIds": nil, "classIds": nil},
	"PUT /v1/schools/{school_id}/security-incidents/{incident_id}":    {"severity": "LOW", "status": "CONTAINED", "detectedAt": "{{now}}", "certInReportedAt": nil, "boardReportedAt": nil, "familiesNotifiedAt": nil, "containedAt": nil, "resolvedAt": nil},
	sp + "/child-protection-concerns/{concern_id}/status":             {"status": "CLOSED"},
	sp + "/complaints": {"category": model.ComplaintBullying, "aboutPrincipal": false, "studentId": "{{student_id}}", "aboutUserId": "{{teacher_id}}",
		"description": "Older boys take my son's lunch every day near the bus stop and push him."},
	sp + "/students/{student_id}/family-concerns": {"topic": "WELLBEING", "subject": "Seems quiet after lunch",
		"message": "She has been quiet after the lunch break this week. Is everything all right at home?"},
	sp + "/family-concerns/{family_concern_id}/messages": {"message": "Thank you for telling us. We will talk with her this evening."},
	sp + "/family-concerns/{family_concern_id}/close":    {"message": "She is happier now. Thank you."},
	sp + "/complaints/{complaint_id}/status":             {"status": model.ComplaintInProgress, "note": "We are speaking to the class teacher and the bus staff."},
	sp + "/exams/standard":                               {"examType": string(model.ExamTypeUnitTest), "examDate": "{{next_month}}", "gradeLevel": 6},
	sp + "/promotions/bulk":                              {"holdBack": nil},
	// The run moves the sample student Class 6-A -> 6-B (moves), back to
	// 6-A (promotion), then promotes all of 6-A to 6-B (bulk).
	sp + "/promotions":     {"fromClassId": "{{class2_id}}", "toClassId": "{{class_id}}"},
	sp + "/students/moves": {"moves": []interface{}{map[string]interface{}{"studentId": "{{student_id}}", "toClassId": "{{class2_id}}", "rollNumber": "8"}}},
	sp + "/schools":        {"name": "Postman Public School {{rand_num}}"},
	sp + "/meetings/{meeting_id}/invites/{student_id}/response": {"response": "ACCEPTED", "note": "Both parents will come"},
	"PUT /v1/schools/{school_id}/meetings/{meeting_id}":         {"mode": model.MeetingInPerson, "location": "Room 14"},
	"PUT /v1/schools/{school_id}/activities/{activity_id}": {"category": model.ActivitySports, "capacity": 30, "registrationOpens": "{{today}}", "registrationCloses": "{{next_week}}",
		"startDate": "{{next_week}}", "endDate": "{{next_month}}", "audience": map[string]interface{}{"gradeLevels": []int{6}}},
	sp + "/privacy-notices": {"texts": []interface{}{map[string]interface{}{"language": "en", "title": "How the school uses your family's data",
		"body": "We keep your child's name, class, attendance, marks and fees to run the school. Write to the grievance officer named in the settings with any question or request."}}},
	sp + "/students/{student_id}/exit":                {"reason": "WITHDRAWN", "leftOn": "{{today}}", "tcNumber": nil},
	sp + "/users/{user_id}/exit":                      {"reason": "RESIGNED", "leftOn": "{{today}}", "tcNumber": nil},
	sp + "/students/{student_id}/consents/parent":     {"consentType": "PHOTO", "granted": true},
	sp + "/timetable":                                 {"dayOfWeek": 1, "periodNumber": 1, "startTime": "09:00", "endTime": "09:45"},
	"PUT /v1/schools/{school_id}/timetable/{slot_id}": {"dayOfWeek": 2, "periodNumber": 3, "startTime": "10:30", "endTime": "11:15", "subjectId": nil, "teacherId": nil},
	sp + "/data-requests/{request_id}/status":         {"status": "IN_PROGRESS"},
	"POST /v1/onboarding/schools": {"school": map[string]interface{}{"name": "Onboarded School {{run}}", "code": "{{rand_code}}", "address": "Sector 9, Dwarka, New Delhi"},
		"academicYear": map[string]interface{}{"name": "2027-28", "startDate": "2027-04-01", "endDate": "2028-03-31", "isCurrent": true},
		"principal":    map[string]interface{}{"firstName": "Meera", "lastName": "Kapoor", "email": "principal.{{run}}@vidhya.test", "phone": "{{rand_phone}}"},
		"teachers":     []interface{}{map[string]interface{}{"firstName": "Arjun", "lastName": "Rao", "email": "teacher.{{run}}@vidhya.test", "employeeNumber": "T-{{rand_num}}", "phone": "{{rand_phone}}"}},
		"subjects":     []interface{}{map[string]interface{}{"name": "Mathematics", "code": "MATH"}},
		"classes": []interface{}{map[string]interface{}{"name": "Class 1", "section": "A", "gradeLevel": 1, "classTeacherEmail": "teacher.{{run}}@vidhya.test",
			"subjects": []interface{}{map[string]interface{}{"subject": "Mathematics", "teacherEmail": "teacher.{{run}}@vidhya.test"}}}},
		"gradingBands": []interface{}{map[string]interface{}{"grade": "A", "minPercentage": 90, "maxPercentage": 100, "sortOrder": 1}}},
	"POST /v1/auth/login":           {"email": "{{adminEmail}}", "password": "{{adminPassword}}"},
	"POST /v1/auth/password/change": {"currentPassword": "wrong-on-purpose", "newPassword": "{{adminPassword}}"},
}

// pmBodyOverrides replace a route's whole example body.
var pmBodyOverrides = map[string]string{}

// pmExpect lists the routes that cannot succeed in a scripted run, with the
// status they must give instead (never a 5xx). Each has a reason.
var pmExpect = map[string][]int{
	// The collection signs in as the admin and a parent, never a student:
	// the admin has no division of their own.
	"GET /v1/schools/{school_id}/me/class": {200, 404},
	// Run after the approval, so the change was already reviewed.
	sp + "/profile-changes/{change_id}/reject": {200, 409},
	// Need a real refresh token, a TOTP code from a phone, or a reset link
	// from an email: in a scripted run they must refuse cleanly.
	"POST /v1/auth/refresh":                {200, 401},
	"POST /v1/auth/mfa/verify":             {200, 400, 401},
	"POST /v1/auth/password-reset/confirm": {200, 400, 401},
	"POST /v1/auth/mfa/enable":             {200, 400},
	"POST /v1/auth/mfa/disable":            {200, 400, 401},
	"POST /v1/auth/mfa/recovery-codes":     {200, 400},
	// Sent with a wrong current password on purpose, so running the
	// collection never changes the admin's password.
	"POST /v1/auth/password/change": {400, 401},
	// Notes and results can be recorded only once the meeting or activity
	// has started; the sample ones start in the coming days.
	"PUT /v1/schools/{school_id}/meetings/{meeting_id}/outcome":    {200, 409},
	"PUT /v1/schools/{school_id}/activities/{activity_id}/results": {200, 409},
	sp + "/activities/{activity_id}/complete":                      {200, 409},
	// The run signs in as the platform admin, who reads the complaint box
	// but does not act on it: send this with the principal's token to see 200.
	sp + "/complaints/{complaint_id}/status": {200, 403, 409},
	// The run signs in as the admin, who reads complaints but never acts;
	// the parent who filed the sample complaint closes it (then 409).
	sp + "/me/complaints/{complaint_id}/resolve":                             {200, 409},
	"GET /v1/schools/{school_id}/complaints/invitees":                        {200, 403},
	sp + "/complaints/{complaint_id}/meetings":                               {201, 403},
	sp + "/complaints/{complaint_id}/meetings/{complaint_meeting_id}/cancel": {200, 403, 404},
	// A head decides only pending leave; the sample leave may already be
	// decided by the principal earlier in the run.
	sp + "/departments/{subject_id}/leave-requests/{leave_id}/review": {200, 409},
	// The collection runs as the admin, who is no class teacher: the leave
	// of a student in their class reads as not found.
	sp + "/me/class-leave-requests/{leave_id}/review": {200, 404},
	// The marks lock: the sample exam may not be published yet (finalise
	// needs published results), or already published (the exam itself no
	// longer changes).
	sp + "/exams/{exam_id}/finalise":                                     {200, 409},
	"PUT /v1/schools/{school_id}/exams/{exam_id}":                        {200, 409},
	"DELETE /v1/schools/{school_id}/exams/{exam_id}":                     {204, 409},
	"DELETE /v1/schools/{school_id}/exams/{exam_id}/results/{result_id}": {204, 409},
	// The emergency button is for people at the school; the run signs in as
	// the platform admin, who reads emergencies but never raises or answers
	// one (403), so there is no sample emergency to read either (404). Sign
	// in as a teacher or student to see 201/200.
	sp + "/emergencies": {201, 403},
	"GET /v1/schools/{school_id}/emergencies/people":         {200, 403},
	"GET /v1/schools/{school_id}/emergencies/{emergency_id}": {200, 404},
	sp + "/emergencies/{emergency_id}/acknowledge":           {200, 403},
	sp + "/emergencies/{emergency_id}/people":                {200, 403},
	sp + "/emergencies/{emergency_id}/close":                 {200, 403},
	// Learning: the run signs in as the platform admin, who makes the
	// courses for every school (/v1/learning) and reads a school's
	// syllabi, courses and enrolments, but never writes inside a school:
	// the principal and class teachers do (403 here). Sign in as the
	// principal to see 201/200. Lessons in a school course need one.
	sp + "/syllabi": {201, 403},
	"PUT /v1/schools/{school_id}/syllabi/{syllabus_id}":           {200, 403, 404},
	"DELETE /v1/schools/{school_id}/syllabi/{syllabus_id}":        {204, 403, 404},
	"PUT /v1/schools/{school_id}/syllabi/{syllabus_id}/file":      {200, 403, 404},
	"GET /v1/schools/{school_id}/syllabi/{syllabus_id}":           {200, 404},
	"GET /v1/schools/{school_id}/syllabi/{syllabus_id}/file":      {200, 404},
	sp + "/learning/courses":                                      {201, 403},
	"PUT /v1/schools/{school_id}/learning/courses/{course_id}":    {200, 403, 404},
	sp + "/learning/courses/{course_id}/videos":                   {201, 403, 404},
	"PUT /v1/schools/{school_id}/learning/videos/{video_id}":      {200, 403, 404},
	"DELETE /v1/schools/{school_id}/learning/videos/{video_id}":   {204, 403, 404},
	"PUT /v1/schools/{school_id}/learning/videos/{video_id}/file": {200, 403, 404, 415},
	sp + "/learning/videos/{video_id}/play":                       {200, 403, 404, 409},
	sp + "/learning/videos/{video_id}/progress":                   {200, 403, 404},
	// A certificate exists only after a course is completed.
	// Premium Pro enrolments are made by students (the run signs in as the
	// admin, 403 on the family's routes): the admin's decisions find none.
	"POST /v1/learning/pro/courses/{course_id}/enrolments":                   {201, 403},
	"POST /v1/learning/pro/enrolments/{enrolment_id}/payment":                {200, 403},
	"POST /v1/learning/pro/videos/{video_id}/play":                           {200, 403},
	"POST /v1/learning/pro/videos/{video_id}/progress":                       {200, 403},
	"GET /v1/learning/pro/my-enrolments":                                     {200, 403},
	"POST /v1/learning/pro-enrolments/{enrolment_id}/approve":                {200, 404, 409},
	"POST /v1/learning/pro-enrolments/{enrolment_id}/reject":                 {200, 404, 409},
	"POST /v1/learning/pro-enrolments/{enrolment_id}/revoke":                 {200, 404, 409},
	"GET /v1/schools/{school_id}/learning/certificates/{certificate_id}/pdf": {200, 404},
	// The sample school's Premium package order: the run pays it with a
	// reference, the admin may approve or refuse it first (whichever runs
	// first wins; the other finds it decided), and cancelling needs an
	// order not paid yet.
	sp + "/premium-package/orders/{order_id}/payment":             {200, 409},
	sp + "/premium-package/orders/{order_id}/cancel":              {200, 409},
	"POST /v1/learning/premium-package-orders/{order_id}/approve": {200, 409},
	"POST /v1/learning/premium-package-orders/{order_id}/reject":  {200, 409},
	// A lesson plays only once its video file is uploaded (a raw MP4 body,
	// which the collection does not carry), so the sample lesson has no
	// file: play and stream say 409 or 404.
	"POST /v1/learning/videos/{video_id}/play": {200, 404, 409},
	"PUT /v1/learning/videos/{video_id}/file":  {200, 415},
	"GET /v1/media/videos/{token}":             {200, 404},
	// A draft platform course is the admin's alone until published; it
	// cannot be published without a ready lesson.
	"GET /v1/schools/{school_id}/learning/courses/{course_id}": {200, 404},
	// The sample fee was paid in full in the setup folder.
	sp + "/student-fees/{student_fee_id}/waive": {200, 409},
	// Deleting refuses while the sample data still uses the record
	// (students in a class, an exam's results ...).
	"DELETE /v1/schools/{school_id}/activities/{activity_id}":              {204, 409},
	"DELETE /v1/schools/{school_id}/classes/{class_id}":                    {204, 409},
	"DELETE /v1/schools/{school_id}/concession-types/{concession_type_id}": {204, 409},
	"DELETE /v1/schools/{school_id}/fee-items/{fee_item_id}":               {204, 409},
	"DELETE /v1/schools/{school_id}/fee-plans/{fee_plan_id}":               {204, 409},
}

// pmQuery fills in query parameters the route needs ("key=value").
var pmQuery = map[string][]string{
	"GET /v1/schools/{school_id}/students/search":                        {"q=Riya"},
	"GET /v1/schools/{school_id}/emergencies/people":                     {"q=Riya"},
	"GET /v1/schools/{school_id}/complaints/invitees":                    {"q=Riya"},
	"DELETE /v1/schools/{school_id}/exams/{exam_id}/results/{result_id}": {"reason=re-check"},
	"GET /v1/schools/{school_id}/classes/{class_id}/attendance-register": {"month={{this_month}}"},
}

// pmSaves adds variables saved from a route's response.
var pmSaves = map[string]map[string]string{
	sp + "/students/{student_id}/family-concerns":  {"family_concern_id": "j.id"},
	sp + "/me/profile-changes":                     {"change_id": "j.id"},
	sp + "/students/{student_id}/payments":         {"payment_id": "j.id || (j.payment && j.payment.id)"},
	sp + "/classes/divisions":                      {"class2_id": "j[1].id"},
	"GET /v1/schools/{school_id}/me/notifications": {"notification_id": "j.notifications[0].id"},
	"POST /v1/learning/courses/{course_id}/videos": {"video_id": "j.id"},
	sp + "/learning/courses/{course_id}/videos":    {"video_id": "j.id"},
}

// pmRank fixes the order inside a folder where a state machine needs it
// (an activity is published before students register; results are
// approved before the approval is read). Lower runs first; the defaults
// are POST 0, GET 1, PUT 2, POST on a record 3, DELETE 4.
var pmRank = map[string]int{
	// The filer closes the sample complaint last in its folder.
	sp + "/me/complaints/{complaint_id}/resolve":         6,
	sp + "/family-concerns/{family_concern_id}/messages": 3,
	sp + "/family-concerns/{family_concern_id}/close":    5,
	sp + "/profile-changes/{change_id}/reject":           4,
	// Before the class and subject deletes, which cascade to the period.
	"DELETE /v1/schools/{school_id}/timetable/{slot_id}":                  3,
	"POST /v1/auth/mfa/setup":                                             -2,
	"POST /v1/auth/mfa/enable":                                            -1,
	"POST /v1/auth/mfa/recovery-codes":                                    0,
	sp + "/consents":                                                      2,
	sp + "/students/{student_id}/consents/parent":                         3,
	sp + "/activities/{activity_id}/publish":                              0,
	sp + "/activities/{activity_id}/registrations":                        1,
	"PUT /v1/schools/{school_id}/activities/{activity_id}/results":        2,
	sp + "/activities/{activity_id}/complete":                             3,
	"GET /v1/schools/{school_id}/activities/{activity_id}/results":        4,
	"PUT /v1/schools/{school_id}/activities/{activity_id}":                0,
	"PUT /v1/schools/{school_id}/activities/{activity_id}/in-charges":     0,
	sp + "/fees/approvals/{year_id}":                                      3,
	"GET /v1/schools/{school_id}/fees/approvals/{year_id}":                4,
	sp + "/fees/approvals/{year_id}/unlock":                               5,
	"PUT /v1/schools/{school_id}/students/{student_id}/sensitive-profile": 0,
	"PUT /v1/schools/{school_id}/settings":                                0,
	sp + "/privacy-notices":                                               -1,
	"GET /v1/schools/{school_id}/privacy-notice":                          2,
	"PUT /v1/schools/{school_id}/fee-policy":                              0,
	sp + "/student-fees/{student_fee_id}/waive":                           0,
	sp + "/data-requests/{request_id}/status":                             5,
	"GET /v1/schools/{school_id}/me/notifications":                        0,
	"GET /v1/schools/{school_id}/me/notifications/unread-count":           1,
	sp + "/me/notifications/{notification_id}/read":                       2,
	sp + "/me/notifications/read-all":                                     3,
	sp + "/meetings/{meeting_id}/invites/{student_id}/response":           0,
	"PUT /v1/schools/{school_id}/meetings/{meeting_id}/outcome":           5,
	// In the last folder: undo and delete first, then exits and
	// deactivation, then the sign-in changes, and the school last.
	sp + "/promotions":                                          -40,
	sp + "/promotions/bulk":                                     -39,
	sp + "/students/moves":                                      -41,
	sp + "/meetings/{meeting_id}/cancel":                        -37,
	sp + "/activities/{activity_id}/cancel":                     -36,
	sp + "/students/{student_id}/exit":                          10,
	"DELETE /v1/schools/{school_id}/students/{student_id}/exit": 11,
	sp + "/users/{user_id}/exit":                                12,
	"DELETE /v1/schools/{school_id}/users/{user_id}/exit":       13,
	sp + "/users/{user_id}/deactivate":                          14,
	"POST /v1/auth/mfa/disable":                                 20,
	"POST /v1/auth/password/change":                             21,
	"DELETE /v1/schools/{school_id}":                            30,
	"POST /v1/auth/logout":                                      31,
}

// pmLast marks requests that would break the requests after them (they
// sign out, switch something off or delete); they run in the last folder.
func pmLast(key string) bool {
	return strings.HasPrefix(key, "DELETE ") || strings.Contains(key, "/deactivate") || strings.HasSuffix(key, "/exit") ||
		strings.Contains(key, "/auth/logout") || strings.Contains(key, "/password/change") || strings.Contains(key, "/mfa/disable") ||
		strings.Contains(key, "/archive") || strings.HasSuffix(key, "/cancel") || strings.Contains(key, "/promotions") ||
		strings.HasSuffix(key, "/students/moves")
}

func pmName(op apiOp, key string) string {
	if op.Summary != "" {
		return op.Summary
	}
	return key
}

// generatePostmanRequests builds every request, in run order.
func generatePostmanRequests(t *testing.T) []pmRequest {
	t.Helper()
	routes := routesOf(t)
	exists := map[string]bool{}
	for _, k := range routes {
		exists[strings.SplitN(k, " ", 2)[1]] = true
	}
	rank := map[string]int{}
	for i, f := range folderOrder {
		rank[f] = i
	}
	var reqs []pmRequest
	for _, key := range routes {
		op := apiDocs[key]
		parts := strings.SplitN(key, " ", 2)
		method, path := parts[0], parts[1]
		_, known := rank[op.Tag]
		require.True(t, known, "add tag %q of %s to folderOrder", op.Tag, key)
		r := pmRequest{Folder: op.Tag, Name: pmName(op, key), Method: method, Key: key,
			Path: pathVar.ReplaceAllString(path, "{{$1}}"), Saves: map[string]string{}}
		if publicRoutes[key] {
			r.Token = "-"
		}
		var desc []string
		if !publicRoutes[key] {
			desc = append(desc, "**Roles:** "+roleText(expectedRBAC[key])+".")
		}
		if op.Desc != "" {
			desc = append(desc, op.Desc)
		}
		r.Desc = strings.Join(desc, "\n\n")
		switch {
		case op.ReqContent == "text/csv":
			r.ContentType = "text/csv"
			r.Body = pmCSV(key)
		case op.Req != nil:
			ex := pmExample(reflect.TypeOf(op.Req), "", 0)
			if m, ok := ex.(map[string]interface{}); ok {
				for k, v := range pmOverrides[key] {
					if v == nil {
						delete(m, k)
						continue
					}
					m[k] = v
				}
			}
			b, err := json.MarshalIndent(ex, "", "  ")
			require.NoError(t, err)
			r.Body = string(b)
		}
		if b, ok := pmBodyOverrides[key]; ok {
			r.Body = b
		}
		r.Body = pmNumber(r.Body)
		set := map[string]bool{}
		for _, q := range pmQuery[key] {
			kv := strings.SplitN(q, "=", 2)
			r.Query = append(r.Query, [3]string{kv[0], kv[1], ""})
			set[kv[0]] = true
		}
		for _, q := range op.Query {
			kv := strings.SplitN(q, ":", 2)
			kv[0] = strings.TrimSuffix(kv[0], "!") // "name!" marks a required parameter
			if !set[kv[0]] {
				r.Query = append(r.Query, [3]string{kv[0], pmQueryValue(kv[0], kv[1]), strings.TrimSpace(kv[1])})
			}
		}
		if op.Paged {
			r.Query = append(r.Query, [3]string{"limit", "", "Page size (default 25, max 200)"}, [3]string{"offset", "", "Rows to skip"})
		}
		// A create saves the new ID for the requests that use it.
		if method == "POST" && !strings.HasSuffix(path, "}") {
			for _, k := range routes {
				p := strings.SplitN(k, " ", 2)[1]
				if strings.HasPrefix(p, path+"/{") {
					v := strings.Trim(strings.SplitN(p[len(path)+1:], "/", 2)[0], "{}")
					if c, ok := pmCanonical[v]; ok && !strings.HasSuffix(path, c) {
						continue
					}
					r.Saves[v] = "j.id || j.userId || (j.user && j.user.id)"
				}
			}
		}
		for v, js := range pmSaves[key] {
			r.Saves[v] = js
		}
		r.SaveFromBody = pmSaveFromBody[key]
		r.Token = map[bool]string{true: r.Token, false: pmTokens[key]}[pmTokens[key] == ""]
		r.Provides = pmProvides[key]
		r.Needs = append(r.Needs, pmNeeds[key]...)
		if len(r.Provides) > 0 {
			r.Folder = pmSetup
		}
		status := op.Status
		if status == 0 {
			status = 200
		}
		r.Expect = []int{status}
		if e, ok := pmExpect[key]; ok {
			r.Expect = e
		}
		if pmLast(key) {
			r.Folder = "Last: sign out, switch off and delete"
		} else if len(r.Saves) > 0 && method == "POST" && !pmKeepInFolder[key] {
			r.Folder = pmSetup
		}
		reqs = append(reqs, r)
	}
	reqs = append(reqs, pmStartHere()...)
	reqs = append(reqs, pmRequest{Folder: pmSetup, Name: "Sign in as the sample parent", Method: "POST", Path: "/v1/auth/login", Token: "-",
		Desc:   "Signs in as the parent created above (saves `parentToken`), for the requests a parent makes: answering a meeting invite, the notifications inbox.",
		Body:   "{\n  \"email\": \"{{parentEmail}}\",\n  \"password\": \"{{newUserPassword}}\"\n}",
		Saves:  map[string]string{"parentToken": "j.accessToken"},
		Expect: []int{200}, Needs: []string{"parent_link"}})
	reqs = append(reqs, pmNegativeChecks()...)
	order := func(r pmRequest) (int, int, string) {
		f := rank[r.Folder]
		switch {
		case strings.HasPrefix(r.Folder, "Start here"):
			f = -2
		case r.Folder == pmSetup:
			f = -1
		case strings.HasPrefix(r.Folder, "Negative"):
			f = len(folderOrder)
		case strings.HasPrefix(r.Folder, "Last"):
			f = len(folderOrder) + 1
		}
		m := map[string]int{"POST": 0, "GET": 1, "PUT": 2, "PATCH": 2, "DELETE": 4}[r.Method]
		if r.Method == "POST" && strings.HasSuffix(strings.SplitN(r.Key+" ", " ", 2)[1], "}") {
			m = 3 // actions on an existing record, after it is read
		}
		if rk, ok := pmRank[r.Key]; ok {
			m = rk
		}
		if r.Key == "" {
			m = -1 // hand-written requests keep their place at the start
		}
		depth := strings.Count(r.Path, "/")
		if r.Method == "DELETE" {
			depth = 50 - depth // delete the deepest records first
		}
		return f, m*100 + depth, r.Path
	}
	sort.SliceStable(reqs, func(i, j int) bool {
		fi, mi, pi := order(reqs[i])
		fj, mj, pj := order(reqs[j])
		if fi != fj {
			return fi < fj
		}
		if reqs[i].Key == "" || reqs[j].Key == "" {
			return reqs[i].Key == "" && reqs[j].Key != ""
		}
		if mi != mj {
			return mi < mj
		}
		return pi < pj
	})
	return pmTopo(t, reqs)
}

var pmRef = regexp.MustCompile(`\{\{([a-z0-9_]+_id|parent_link|parentEmail|parentToken)\}\}`)

// pmTopo orders the setup folder so every create runs after the creates
// whose IDs it uses (a class needs its teacher, a student its class).
func pmTopo(t *testing.T, reqs []pmRequest) []pmRequest {
	var setup, rest []pmRequest
	start := 0
	for i, r := range reqs {
		switch {
		case r.Folder == pmSetup:
			setup = append(setup, r)
		case strings.HasPrefix(r.Folder, "Start here"):
			start = i + 1
			rest = append(rest, r)
		default:
			rest = append(rest, r)
		}
	}
	provided := map[string]bool{}
	for _, r := range setup {
		for _, k := range r.Provides {
			provided[k] = true
		}
		for k := range r.Saves {
			provided[k] = true
		}
		for k := range r.SaveFromBody {
			provided[k] = true
		}
	}
	needs := func(r pmRequest) []string {
		var out []string
		for _, m := range pmRef.FindAllStringSubmatch(r.Path+r.Body, -1) {
			if _, own := r.Saves[m[1]]; !own && m[1] != "school_id" {
				out = append(out, m[1])
			}
		}
		if r.Token != "" && r.Token != "-" {
			out = append(out, r.Token)
		}
		if r.Token == "parentToken" {
			out = append(out, "parent_link")
		}
		return append(out, r.Needs...)
	}
	have := map[string]bool{"school_id": true}
	var ordered []pmRequest
	for len(setup) > 0 {
		progressed := false
		for i := 0; i < len(setup); i++ {
			ready := true
			for _, n := range needs(setup[i]) {
				if provided[n] && !have[n] {
					ready = false
				}
			}
			if !ready {
				continue
			}
			for k := range setup[i].Saves {
				have[k] = true
			}
			for _, k := range setup[i].Provides {
				have[k] = true
			}
			for k := range setup[i].SaveFromBody {
				have[k] = true
			}
			ordered = append(ordered, setup[i])
			setup = append(setup[:i], setup[i+1:]...)
			progressed = true
			i--
		}
		require.True(t, progressed, "setup requests wait on each other: %v", setup)
	}
	_ = start
	// The school itself is created first, in the Schools create request.
	var school []pmRequest
	for i := 0; i < len(rest); i++ {
		if rest[i].Key == "POST /v1/schools" {
			school = append(school, rest[i])
			rest = append(rest[:i], rest[i+1:]...)
			break
		}
	}
	var out []pmRequest
	for _, r := range rest {
		if strings.HasPrefix(r.Folder, "Start here") {
			out = append(out, r)
		}
	}
	for _, r := range school {
		r.Folder = pmSetup
		out = append(out, r)
	}
	out = append(out, ordered...)
	for _, r := range rest {
		if !strings.HasPrefix(r.Folder, "Start here") {
			out = append(out, r)
		}
	}
	return out
}

// pmQueryValue fills a query parameter the route needs; optional ones are
// left disabled (blank) for the user to switch on.
func pmQueryValue(name, desc string) string {
	if !strings.Contains(strings.ToLower(desc), "required") {
		return ""
	}
	switch name {
	case "academicYearId":
		return "{{year_id}}"
	case "date":
		return "{{today}}"
	case "q":
		return "Riya"
	}
	if strings.HasSuffix(name, "Id") {
		return "{{" + idVar(name) + "}}"
	}
	return ""
}

// pmNumber gives each fresh value in one body its own variable
// ({{rand_email_1}}, {{rand_email_2}} ...): the pre-request script sets
// them once per request, and two people in one body need two addresses.
func pmNumber(body string) string {
	for _, v := range []string{"rand_email", "rand_phone", "rand_code", "rand_num"} {
		n := 0
		for strings.Contains(body, "{{"+v+"}}") {
			n++
			body = strings.Replace(body, "{{"+v+"}}", fmt.Sprintf("{{%s_%d}}", v, n), 1)
		}
	}
	return body
}

func pmCSV(key string) string {
	return "firstName,lastName,email,phone,admissionNumber,rollNumber,password\nAarav,Verma,{{rand_email}},{{rand_phone}},{{rand_num}},7,{{newUserPassword}}\n"
}

// pmStartHere signs in. Locally run the service with
// APP_MFA_REQUIRED_ROLES=none, or complete two-factor sign-in with the
// second request.
func pmStartHere() []pmRequest {
	return []pmRequest{
		{Folder: "Start here", Name: "Login (admin)", Method: "POST", Path: "/v1/auth/login", Token: "-",
			Desc: "Signs in with `adminEmail` / `adminPassword` from the environment and saves `accessToken` and `refreshToken` for every other request.\n\n" +
				"If the response has `mfaRequired`, run **Two-factor code (if asked)** next with the 6-digit code from your authenticator app in `mfaCode`. " +
				"If it has `mfaSetupRequired`, either enrol (folder Two-factor sign-in) or, on your own computer only, start the service with `APP_MFA_REQUIRED_ROLES=none`.",
			Body:   "{\n  \"email\": \"{{adminEmail}}\",\n  \"password\": \"{{adminPassword}}\"\n}",
			Saves:  map[string]string{"accessToken": "j.accessToken || j.mfaToken", "refreshToken": "j.refreshToken", "mfaToken": "j.mfaToken"},
			Expect: []int{200}},
		{Folder: "Start here", Name: "Two-factor code (if asked)", Method: "POST", Path: "/v1/auth/mfa/verify", Token: "-",
			Desc:   "Only when Login answered `mfaRequired`. Put the current code from your authenticator app in the `mfaCode` variable first. Skip it otherwise (it then answers 400 or 401).",
			Body:   "{\n  \"mfaToken\": \"{{mfaToken}}\",\n  \"code\": \"{{mfaCode}}\"\n}",
			Saves:  map[string]string{"accessToken": "j.accessToken", "refreshToken": "j.refreshToken"},
			Expect: []int{200, 400, 401}},
	}
}

// pmNegativeChecks are requests that MUST be refused; each passes only
// when the API says no.
func pmNegativeChecks() []pmRequest {
	s := "/v1/schools/{{school_id}}"
	f := "Negative checks (must be refused)"
	return []pmRequest{
		{Folder: f, Name: "No token", Method: "GET", Path: s + "/students", Token: "-", Expect: []int{401}},
		{Folder: f, Name: "Garbage token", Method: "GET", Path: s + "/students", Token: "garbageToken", Expect: []int{401}},
		{Folder: f, Name: "Parent lists all students", Method: "GET", Path: s + "/students", Token: "parentToken", Expect: []int{403}},
		{Folder: f, Name: "Parent opens the audit log", Method: "GET", Path: s + "/audit-logs", Token: "parentToken", Expect: []int{403}},
		{Folder: f, Name: "Parent schedules a meeting", Method: "POST", Path: s + "/meetings", Token: "parentToken",
			Body: "{\n  \"classId\": \"{{class_id}}\",\n  \"title\": \"Not allowed\",\n  \"startsAt\": \"{{soon}}\",\n  \"endsAt\": \"{{soon_end}}\"\n}", Expect: []int{403}},
		{Folder: f, Name: "Parent reveals Aadhaar", Method: "POST", Path: s + "/students/{{student_id}}/aadhaar/reveal", Token: "parentToken",
			Body: "{\n  \"reason\": \"Trying to see the full number\"\n}", Expect: []int{403}},
		{Folder: f, Name: "Parent creates a custom role", Method: "POST", Path: s + "/custom-roles", Token: "parentToken",
			Body: "{\n  \"name\": \"Everything\",\n  \"permissions\": [\"students.profile\"]\n}", Expect: []int{403}},
		{Folder: f, Name: "Parent reads another school", Method: "GET", Path: "/v1/schools/{{other_school_id}}/students", Token: "parentToken", Expect: []int{403}},
		{Folder: f, Name: "Malformed JSON", Method: "POST", Path: s + "/meetings", Body: "{not json", Expect: []int{400}},
	}
}

// ------------------------------------------------------------- rendering ---

func renderPostman(t *testing.T, reqs []pmRequest) []byte {
	t.Helper()
	folders := map[string][]interface{}{}
	var names []string
	for _, r := range reqs {
		if _, ok := folders[r.Folder]; !ok {
			names = append(names, r.Folder)
		}
		folders[r.Folder] = append(folders[r.Folder], renderItem(r))
	}
	var items []interface{}
	for i, n := range names {
		items = append(items, map[string]interface{}{
			"name": fmt.Sprintf("%02d - %s", i, n), "item": folders[n], "description": folderDesc[n],
		})
	}
	vars := []interface{}{}
	for _, v := range pmVariables() {
		vars = append(vars, map[string]interface{}{"key": v[0], "value": v[1], "type": "string"})
	}
	coll := map[string]interface{}{
		"info": map[string]interface{}{
			"_postman_id": "vidhya-service-collection",
			"name":        "Vidhya Service API",
			"schema":      "https://schema.getpostman.com/json/collection/v2.1.0/collection.json",
			"description": pmIntro,
		},
		"auth": map[string]interface{}{"type": "bearer", "bearer": []interface{}{
			map[string]interface{}{"key": "token", "value": "{{accessToken}}", "type": "string"}}},
		"event": []interface{}{
			map[string]interface{}{"listen": "prerequest", "script": map[string]interface{}{"type": "text/javascript", "exec": strings.Split(pmPrerequest, "\n")}},
			map[string]interface{}{"listen": "test", "script": map[string]interface{}{"type": "text/javascript", "exec": strings.Split(pmCollectionTest, "\n")}},
		},
		"variable": vars,
		"item":     items,
	}
	b, err := json.MarshalIndent(coll, "", "  ")
	require.NoError(t, err)
	return append(b, '\n')
}

func renderItem(r pmRequest) map[string]interface{} {
	ct := r.ContentType
	if ct == "" {
		ct = "application/json"
	}
	segs := strings.Split(strings.TrimPrefix(r.Path, "/"), "/")
	url := map[string]interface{}{"host": []string{"{{baseUrl}}"}, "path": segs}
	raw := "{{baseUrl}}" + r.Path
	if len(r.Query) > 0 {
		var q []interface{}
		var on []string
		for _, kv := range r.Query {
			e := map[string]interface{}{"key": kv[0], "value": kv[1]}
			if kv[2] != "" {
				e["description"] = kv[2]
			}
			if kv[1] == "" {
				e["disabled"] = true
			} else {
				on = append(on, kv[0]+"="+kv[1])
			}
			q = append(q, e)
		}
		url["query"] = q
		if len(on) > 0 {
			raw += "?" + strings.Join(on, "&")
		}
	}
	url["raw"] = raw
	req := map[string]interface{}{
		"method": r.Method,
		"header": []interface{}{map[string]interface{}{"key": "Content-Type", "value": ct}},
		"url":    url,
	}
	if r.Desc != "" {
		req["description"] = r.Desc
	}
	switch r.Token {
	case "":
	case "-":
		req["auth"] = map[string]interface{}{"type": "noauth"}
	default:
		req["auth"] = map[string]interface{}{"type": "bearer", "bearer": []interface{}{
			map[string]interface{}{"key": "token", "value": "{{" + r.Token + "}}", "type": "string"}}}
	}
	if r.Body != "" {
		req["body"] = map[string]interface{}{"mode": "raw", "raw": r.Body}
	}
	var exec []string
	codes := make([]string, len(r.Expect))
	for i, c := range r.Expect {
		codes[i] = fmt.Sprint(c)
	}
	exec = append(exec, fmt.Sprintf("pm.test('status is %s', function () { pm.expect(pm.response.code).to.be.oneOf([%s]); });",
		strings.Join(codes, " or "), strings.Join(codes, ", ")))
	var keys []string
	for k := range r.Saves {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		exec = append(exec, fmt.Sprintf("if (pm.response.code < 300) { try { var j = pm.response.json(); var v = %s; if (v) pm.collectionVariables.set('%s', v); } catch (e) {} }", r.Saves[k], k))
	}
	keys = keys[:0]
	for k := range r.SaveFromBody {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		exec = append(exec, fmt.Sprintf("if (pm.response.code < 300) { try { var b = JSON.parse(pm.variables.replaceIn(pm.request.body.raw)); if (b.%s) pm.collectionVariables.set('%s', b.%s); } catch (e) {} }", r.SaveFromBody[k], k, r.SaveFromBody[k]))
	}
	return map[string]interface{}{
		"name":    r.Name,
		"request": req,
		"event":   []interface{}{map[string]interface{}{"listen": "test", "script": map[string]interface{}{"type": "text/javascript", "exec": exec}}},
	}
}

// pmVariables are the collection variables with their starting values.
// IDs start empty and are filled by the create requests as the run goes.
func pmVariables() [][2]string {
	vars := [][2]string{{"accessToken", ""}, {"refreshToken", ""}, {"mfaToken", ""}, {"mfaCode", ""},
		{"parentToken", ""}, {"parentEmail", ""}, {"garbageToken", "not.a.jwt"}, {"newUserPassword", "Vidhya@Test2026"},
		{"other_school_id", "00000000-0000-0000-0000-000000000000"}, {"role", "TEACHER"}}
	seen := map[string]bool{}
	for _, v := range vars {
		seen[v[0]] = true
	}
	var ids []string
	for k := range apiDocs {
		for _, m := range pathVar.FindAllStringSubmatch(k, -1) {
			if !seen[m[1]] {
				seen[m[1]] = true
				ids = append(ids, m[1])
			}
		}
	}
	sort.Strings(ids)
	for _, id := range ids {
		vars = append(vars, [2]string{id, ""})
	}
	return vars
}

var folderDesc = map[string]string{
	"Start here":                            "Run first. Signs in and saves the token every other request uses.",
	"Negative checks (must be refused)":     "Worst cases. Each request passes only when the API refuses it (401, 403 or 400).",
	"Last: sign out, switch off and delete": "Deletes, exits, deactivation and sign-out. They run last so they do not break the requests before them.",
}

const pmIntro = "Every API of Vidhya Service, generated from the code (src/web/postman_gen_test.go); do not edit by hand. " +
	"A Go test runs every request in this order against the real handlers before each merge.\n\n" +
	"1. Import this file and `vidhya-service-local.postman_environment.json`, and choose the environment.\n" +
	"2. Set `adminEmail` and `adminPassword` in the environment.\n" +
	"3. Run **Start here → Login (admin)**. Then run any request, or the whole collection with the Collection Runner: " +
	"the create requests save the new IDs (`school_id`, `class_id`, `student_id` …) for the requests after them.\n\n" +
	"Every request sends a fresh `X-Request-Id` (`pm-…`) and the console prints it with the status. Search the server logs " +
	"for that ID to see exactly what the request did. Error bodies carry the same `requestId`.\n\n" +
	"Folders follow a school's story: set up the school, classes and people, then each module. The last folder deletes and signs out."

const pmPrerequest = `// One correlation ID per request, so any request can be found in the server logs.
var id = 'pm-' + ([1e7]+-1e3+-4e3+-8e3+-1e11).replace(/[018]/g, function (c) { return (c ^ Math.random() * 16 >> c / 4).toString(16); });
pm.request.headers.upsert({ key: 'X-Request-Id', value: id });
// Fresh values, so the run can be repeated without "already exists".
var n = String(Date.now()).slice(-8) + String(Math.floor(Math.random() * 90 + 10));
pm.variables.set('run', n); // one value per request, for fields that must match
pm.variables.set('rand_roll', String(Math.floor(Math.random() * 999) + 1));
for (var i = 1; i <= 9; i++) {
  var k = n.slice(0, -1) + i;
  pm.variables.set('rand_email_' + i, 'pm' + k + '@vidhya.test');
  pm.variables.set('rand_phone_' + i, '+919' + k.slice(-9));
  pm.variables.set('rand_code_' + i, 'PM' + k.slice(-6));
  pm.variables.set('rand_num_' + i, 'PM-' + k);
}
function day(offset) { var d = new Date(Date.now() + offset * 86400000); return d.toISOString().slice(0, 10); }
pm.variables.set('today', day(0));
pm.variables.set('now', new Date().toISOString().slice(0, 19) + 'Z');
pm.variables.set('next_week', day(7));
pm.variables.set('next_month', day(30));
pm.variables.set('this_month', day(0).slice(0, 7));
pm.variables.set('soon', new Date(Date.now() + 3 * 86400000).toISOString().slice(0, 16) + ':00Z');
pm.variables.set('soon_end', new Date(Date.now() + 3 * 86400000 + 3600000).toISOString().slice(0, 16) + ':00Z');`

const pmCollectionTest = `// Never a server error; print the correlation ID for the server logs.
pm.test('not a server error', function () { pm.expect(pm.response.code).to.be.below(500); });
console.log(pm.info.requestName + ' -> ' + pm.response.code + '  X-Request-Id: ' + pm.response.headers.get('X-Request-Id'));`

// ---------------------------------------------------------------- tests ---

func TestPostmanCollectionCoversEveryRoute(t *testing.T) {
	covered := map[string]bool{}
	for _, r := range generatePostmanRequests(t) {
		covered[r.Key] = true
	}
	for _, k := range routesOf(t) {
		require.True(t, covered[k], "%s has no Postman request", k)
	}
}

func TestPostmanCollectionIsUpToDate(t *testing.T) {
	got := renderPostman(t, generatePostmanRequests(t))
	if os.Getenv("UPDATE_POSTMAN") != "" {
		require.NoError(t, os.WriteFile(postmanPath, got, 0o644))
		return
	}
	want, err := os.ReadFile(postmanPath)
	require.NoError(t, err)
	require.Equal(t, string(want), string(got),
		"docs/postman collection is stale; run: UPDATE_POSTMAN=1 go test ./src/web -run TestPostmanCollectionIsUpToDate")
}
