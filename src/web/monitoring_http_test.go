package web

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
)

type alertsBody struct {
	Date                     string `json:"date"`
	SchoolDay                bool   `json:"schoolDay"`
	ClassesWithoutAttendance []struct {
		ClassID string `json:"classId"`
	} `json:"classesWithoutAttendance"`
	LongAbsences []struct {
		StudentUserID         string `json:"studentUserId"`
		FirstName             string `json:"firstName"`
		ConsecutiveAbsentDays int    `json:"consecutiveAbsentDays"`
		Since                 string `json:"since"`
	} `json:"longAbsences"`
	LowAttendance []struct {
		StudentUserID string  `json:"studentUserId"`
		Percent       float64 `json:"percent"`
		DaysMarked    int     `json:"daysMarked"`
	} `json:"lowAttendance"`
	PendingResults []struct {
		ExamID    string `json:"examId"`
		Students  int    `json:"students"`
		Results   int    `json:"results"`
		Published bool   `json:"published"`
	} `json:"pendingResults"`
	FeesOverdue *struct {
		Students int     `json:"students"`
		Amount   float64 `json:"amount"`
	} `json:"feesOverdue"`
	FailedEmailsLast7Days int64 `json:"failedEmailsLast7Days"`
}

func TestSchoolAlerts(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("ALR")
	other := e.seedSchool("ALR2")
	base := "/v1/schools/" + w.SchoolID
	alerts := func(date string) alertsBody {
		var b alertsBody
		e.must(200, "GET", base+"/alerts?date="+date, w.PrincipalTok, nil).json(&b)
		return b
	}

	// Student2 (Class2): present twice, then absent on nine school days.
	days := []string{"2026-06-24", "2026-06-25", "2026-06-26", "2026-06-29", "2026-06-30",
		"2026-07-01", "2026-07-02", "2026-07-03", "2026-07-06", "2026-07-07", "2026-07-08"}
	for i, d := range days {
		status := "ABSENT"
		if i < 2 {
			status = "PRESENT"
		}
		e.must(201, "POST", base+"/attendance", w.PrincipalTok, map[string]string{ // old dates: the principal
			"studentId": w.Student2, "classId": w.Class2, "date": d, "status": status})
	}

	b := alerts("2026-07-08")
	require.True(t, b.SchoolDay)
	require.Len(t, b.ClassesWithoutAttendance, 1, "Class1 has no attendance on 8 July")
	require.Equal(t, w.Class1, b.ClassesWithoutAttendance[0].ClassID)
	require.Len(t, b.LongAbsences, 1)
	require.Equal(t, w.Student2, b.LongAbsences[0].StudentUserID)
	require.Equal(t, "Stu", b.LongAbsences[0].FirstName)
	require.Equal(t, 9, b.LongAbsences[0].ConsecutiveAbsentDays)
	require.Equal(t, "2026-06-26", b.LongAbsences[0].Since)
	require.Len(t, b.LowAttendance, 1, "Student1 has too few marked days to judge")
	require.Equal(t, 18.2, b.LowAttendance[0].Percent)
	require.Equal(t, 11, b.LowAttendance[0].DaysMarked)
	require.Empty(t, b.PendingResults, "Exam1 (10 July) is not yet a week old")
	require.NotNil(t, b.FeesOverdue)

	// A week after Exam1 with no marks entered it is pending.
	b = alerts("2026-07-20")
	require.Len(t, b.PendingResults, 1)
	require.Equal(t, w.Exam1, b.PendingResults[0].ExamID)
	require.Equal(t, 1, b.PendingResults[0].Students)
	require.Equal(t, 0, b.PendingResults[0].Results)
	require.False(t, b.PendingResults[0].Published)

	// Sundays and holidays are not school days.
	b = alerts("2026-07-05")
	require.False(t, b.SchoolDay)
	require.Empty(t, b.ClassesWithoutAttendance)
	e.must(201, "POST", base+"/holidays", w.PrincipalTok, map[string]string{"date": "2026-07-09", "name": "Local holiday"})
	require.False(t, alerts("2026-07-09").SchoolDay)

	// The school's own thresholds apply, and switched-off modules are skipped.
	e.must(200, "PUT", base+"/settings", w.PrincipalTok, map[string]interface{}{"absenceAlertDays": 10, "attendanceMinPercent": 10})
	b = alerts("2026-07-08")
	require.Empty(t, b.LongAbsences)
	require.Empty(t, b.LowAttendance)
	e.must(200, "PUT", base+"/settings", w.PrincipalTok, map[string]interface{}{"disabledModules": []string{"ATTENDANCE", "FEES", "EXAMS"}})
	b = alerts("2026-07-20")
	require.Empty(t, b.ClassesWithoutAttendance)
	require.Empty(t, b.PendingResults)
	require.Nil(t, b.FeesOverdue)

	// Failed emails of this school only.
	sid := w.SchoolID
	require.NoError(t, e.a.DB.WithContext(context.Background()).Create(&model.NotificationOutbox{
		ID: uuid.NewString(), SchoolID: &sid, Channel: "EMAIL", Recipient: "x@alr.test", Status: model.OutboxFailed,
		CreatedAt: time.Date(2026, 7, 18, 0, 0, 0, 0, time.UTC)}).Error)
	require.EqualValues(t, 1, alerts("2026-07-20").FailedEmailsLast7Days)
	require.EqualValues(t, 0, alerts("2026-08-20").FailedEmailsLast7Days)

	// Roles and schools.
	for _, tok := range []string{w.Teacher1Tok, w.AccountantTok, w.Parent1Tok, w.Student1Tok} {
		require.Equal(t, http.StatusForbidden, e.req("GET", base+"/alerts", tok, nil).Code)
	}
	require.Equal(t, http.StatusForbidden, e.req("GET", base+"/alerts", other.PrincipalTok, nil).Code)
	require.Equal(t, http.StatusBadRequest, e.req("GET", base+"/alerts?date=08-07-2026", w.PrincipalTok, nil).Code)
	e.must(200, "GET", base+"/alerts", e.admin, nil)
}

func TestPlatformHealth(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("PLH")
	var h struct {
		Status        string   `json:"status"`
		Problems      []string `json:"problems"`
		ActiveSchools int64    `json:"activeSchools"`
		Outbox        struct {
			Pending              int64 `json:"pending"`
			OldestPendingMinutes *int  `json:"oldestPendingMinutes"`
			FailedLast24h        int64 `json:"failedLast24h"`
		} `json:"outbox"`
	}
	e.must(200, "GET", "/v1/platform/health", e.admin, nil).json(&h)
	require.EqualValues(t, 1, h.ActiveSchools)
	require.Positive(t, h.Outbox.Pending, "seeding queued invitation emails")

	old := time.Now().UTC().Add(-2 * time.Hour)
	require.NoError(t, e.a.DB.Model(&model.NotificationOutbox{}).Where("status = ?", model.OutboxPending).
		Update("created_at", old).Error)
	require.NoError(t, e.a.DB.Create(&model.NotificationOutbox{ID: uuid.NewString(), Channel: "EMAIL",
		Recipient: "y@plh.test", Status: model.OutboxFailed, CreatedAt: time.Now().UTC()}).Error)
	e.must(200, "GET", "/v1/platform/health", e.admin, nil).json(&h)
	require.Equal(t, "degraded", h.Status)
	require.Len(t, h.Problems, 2)
	require.GreaterOrEqual(t, *h.Outbox.OldestPendingMinutes, 119)
	require.EqualValues(t, 1, h.Outbox.FailedLast24h)

	for _, tok := range []string{w.PrincipalTok, w.Teacher1Tok, w.AccountantTok, w.Parent1Tok, w.Student1Tok} {
		require.Equal(t, http.StatusForbidden, e.req("GET", "/v1/platform/health", tok, nil).Code)
	}
}
