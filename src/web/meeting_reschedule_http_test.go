package web

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
)

// Rescheduling a meeting: a new date and time, slots follow, every family
// is told (with the reason) and asked again; the audit log says what moved.
func TestMeeting_RescheduleAsksAgainAndIsAudited(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedPTM("MRS")
	other := e.seedPTM("MRS2")
	base := "/v1/schools/" + w.SchoolID
	start := time.Now().Add(72 * time.Hour).Truncate(time.Minute)
	id := e.must(201, "POST", base+"/meetings", w.Teacher1Tok, ptmBody(w.Class1, start)).m()["id"].(string)
	e.must(200, "POST", base+"/meetings/"+id+"/invites/"+w.Student1+"/response", w.Parent1Tok, map[string]string{"response": "ACCEPTED"})

	// Who may move it: the division's teacher or the office, not others.
	later := start.Add(24 * time.Hour)
	move := map[string]interface{}{"startsAt": later.Format(time.RFC3339), "endsAt": later.Add(90 * time.Minute).Format(time.RFC3339), "reason": "The teacher is on exam duty that day."}
	e.must(403, "PUT", base+"/meetings/"+id, w.Teacher2Tok, move)
	require.True(t, forbiddenByRole(e.req("PUT", base+"/meetings/"+id, w.Parent1Tok, move)))
	require.Contains(t, []int{403, 404}, e.req("PUT", base+"/meetings/"+id, other.PrincipalTok, move).Code)
	e.must(400, "PUT", base+"/meetings/"+id, w.Teacher1Tok, map[string]interface{}{"startsAt": later.Format(time.RFC3339), "endsAt": later.Add(-time.Hour).Format(time.RFC3339)})
	e.must(400, "PUT", base+"/meetings/"+id, w.Teacher1Tok, map[string]interface{}{"reason": strings.Repeat("x", 501)})

	m := e.must(200, "PUT", base+"/meetings/"+id, w.Teacher1Tok, move).m()
	got, _ := time.Parse(time.RFC3339, m["startsAt"].(string))
	require.True(t, got.Equal(later))
	for _, inv := range m["invites"].([]interface{}) {
		iv := inv.(map[string]interface{})
		require.Equal(t, model.InvitePending, iv["response"], "an answer for the old time no longer holds")
		slot, _ := time.Parse(time.RFC3339, iv["slotStart"].(string))
		require.False(t, slot.Before(later), "slots move with the meeting")
	}
	var note model.NotificationOutbox
	require.NoError(t, e.a.DB.Where("subject LIKE ?", "%Meeting changed%").Order("created_at desc").First(&note).Error)
	require.Contains(t, note.Body, "Reason: The teacher is on exam duty that day.")
	require.Contains(t, note.Body, "confirm again")

	// The audit trail: scheduled, rescheduled (old and new time, reason),
	// edited (place only), cancelled (reason); no child's details.
	var rows []model.AuditLog
	require.NoError(t, e.a.DB.Where("entity_id = ? AND action LIKE ?", id, "MEETING_%").Order("created_at").Find(&rows).Error)
	actions := []string{}
	for _, r := range rows {
		actions = append(actions, r.Action)
	}
	require.Equal(t, []string{ActionMeetingScheduled, ActionMeetingResponse, ActionMeetingRescheduled}, actions)
	var before, after meetingAudit
	require.NoError(t, json.Unmarshal([]byte(rows[2].BeforeJSON), &before))
	require.NoError(t, json.Unmarshal([]byte(rows[2].AfterJSON), &after))
	require.Equal(t, start.UTC().Format(time.RFC3339), before.StartsAt)
	require.Equal(t, later.UTC().Format(time.RFC3339), after.StartsAt)
	require.Equal(t, 1, before.Accepted)
	require.Equal(t, 0, after.Accepted)
	require.Equal(t, "The teacher is on exam duty that day.", after.Reason)
	require.NotEmpty(t, *rows[2].ActorID)

	e.must(200, "PUT", base+"/meetings/"+id, w.PrincipalTok, map[string]interface{}{"location": "Library"})
	e.must(200, "POST", base+"/meetings/"+id+"/cancel", w.PrincipalTok, map[string]string{"reason": "School closed for elections."})
	rows = nil
	require.NoError(t, e.a.DB.Where("entity_id = ? AND action LIKE ?", id, "MEETING_%").Order("created_at").Find(&rows).Error)
	require.Equal(t, ActionMeetingEdited, rows[3].Action)
	require.Contains(t, rows[3].AfterJSON, "Library")
	require.Equal(t, ActionMeetingCancelled, rows[4].Action)
	require.Contains(t, rows[4].AfterJSON, "School closed for elections.")
	for _, r := range rows {
		require.NotContains(t, r.AfterJSON+r.BeforeJSON, "firstName")
	}

	// Moving a cancelled meeting: refused.
	e.must(409, "PUT", base+"/meetings/"+id, w.PrincipalTok, move)
	// The audit trail is the principal's; a teacher cannot read it.
	audit := e.must(200, "GET", base+"/audit-logs?action="+ActionMeetingRescheduled, w.PrincipalTok, nil).Body.String()
	require.Contains(t, audit, id)
	require.True(t, forbiddenByRole(e.req("GET", base+"/audit-logs", w.Teacher1Tok, nil)))
}
