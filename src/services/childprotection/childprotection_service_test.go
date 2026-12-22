package childprotection

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/testutil"
)

func code(err error) string {
	if e, ok := err.(*apperrors.AppError); ok {
		return e.Code
	}
	return ""
}

const text = "Child told the class teacher that an adult at the bus stop follows her home."

func TestConcernLifecycle(t *testing.T) {
	db := testutil.NewDB(t)
	testutil.Schools(t, db, "s1", "s2")
	testutil.Users(t, db, "s1", model.RoleTeacher, "t1")
	testutil.Classes(t, db, "s1", "c1")
	testutil.Students(t, db, "s1", "c1", "a")
	_, err := NewService(repository.NewChildProtectionRepository(db), "short")
	require.Error(t, err)
	s, err := NewService(repository.NewChildProtectionRepository(db), "unit-test-pii-key-0123456789abcdef")
	require.NoError(t, err)
	now := time.Date(2026, 12, 1, 5, 0, 0, 0, time.UTC)
	s.SetClock(func() time.Time { return now })
	ctx := context.Background()

	_, err = s.Report(ctx, "s1", "t1", ReportRequest{StudentID: "a", Description: "too short"})
	require.Equal(t, "INVALID_PAYLOAD", code(err))
	_, err = s.Report(ctx, "s1", "t1", ReportRequest{StudentID: "a", Description: strings.Repeat("x", MaxDescription+1)})
	require.Equal(t, "INVALID_PAYLOAD", code(err))
	rec, err := s.Report(ctx, "s1", "t1", ReportRequest{StudentID: "a", Description: "  " + text + "  "})
	require.NoError(t, err)
	require.Equal(t, model.ConcernOpen, rec.Status)

	// Encrypted, and bound to its row: the text cannot be moved to another concern.
	var raw map[string]interface{}
	require.NoError(t, db.Table("child_protection_concerns").Where("id = ?", rec.ID).Take(&raw).Error)
	dump, _ := json.Marshal(raw)
	require.NotContains(t, string(dump), "bus stop")
	rec2, err := s.Report(ctx, "s1", "t1", ReportRequest{StudentID: "a", Description: "Bruises on both arms again this week, says he fell."})
	require.NoError(t, err)
	require.NoError(t, db.Model(&model.ChildProtectionConcern{}).Where("id = ?", rec2.ID).Update("description_enc", raw["description_enc"]).Error)
	_, err = s.Get(ctx, "s1", rec2.ID)
	require.Error(t, err, "ciphertext from another concern does not open")
	require.NoError(t, db.Where("id = ?", rec2.ID).Delete(&model.ChildProtectionConcern{}).Error)

	c, err := s.Get(ctx, "s1", rec.ID)
	require.NoError(t, err)
	require.Equal(t, text, c.Description)
	require.Equal(t, "Test a", c.StudentName)
	require.True(t, now.Add(24*time.Hour).Equal(c.PoliceReportDueBy), c.PoliceReportDueBy)
	require.False(t, c.PoliceOverdue)
	_, err = s.Get(ctx, "s2", rec.ID)
	require.Equal(t, "NOT_FOUND", code(err))
	_, err = s.Update(ctx, "s2", rec.ID, "t1", UpdateRequest{Status: "CLOSED", ClosureNote: "Not ours to close"})
	require.Equal(t, "NOT_FOUND", code(err))

	now = now.Add(25 * time.Hour)
	c, _ = s.Get(ctx, "s1", rec.ID)
	require.True(t, c.PoliceOverdue)

	_, err = s.Update(ctx, "s1", rec.ID, "t1", UpdateRequest{Status: "REPORTED", PoliceReference: "SJPU 1"})
	require.Equal(t, "INVALID_PAYLOAD", code(err), "when is required")
	future := now.Add(time.Hour)
	_, err = s.Update(ctx, "s1", rec.ID, "t1", UpdateRequest{Status: "REPORTED", PoliceReportedAt: &future, PoliceReference: "SJPU 1"})
	require.Equal(t, "INVALID_PAYLOAD", code(err))
	_, err = s.Update(ctx, "s1", rec.ID, "t1", UpdateRequest{Status: "ESCALATED"})
	require.Equal(t, "INVALID_PAYLOAD", code(err))
	when := now
	c, err = s.Update(ctx, "s1", rec.ID, "t1", UpdateRequest{Status: "reported", PoliceReportedAt: &when, PoliceReference: "SJPU Dwarka DD 14"})
	require.NoError(t, err)
	require.Equal(t, model.ConcernReported, c.Status)
	require.False(t, c.PoliceOverdue)
	_, err = s.Update(ctx, "s1", rec.ID, "t1", UpdateRequest{Status: "REPORTED", PoliceReportedAt: &when, PoliceReference: "Again"})
	require.Equal(t, "CONFLICT", code(err))
	_, err = s.Update(ctx, "s1", rec.ID, "t1", UpdateRequest{Status: "CLOSED", ClosureNote: "done"})
	require.Equal(t, "INVALID_PAYLOAD", code(err))
	c, err = s.Update(ctx, "s1", rec.ID, "t1", UpdateRequest{Status: "CLOSED", ClosureNote: "Police took over the case."})
	require.NoError(t, err)
	require.Equal(t, "Police took over the case.", c.ClosureNote)
	require.Equal(t, "SJPU Dwarka DD 14", c.PoliceReference)
	_, err = s.Update(ctx, "s1", rec.ID, "t1", UpdateRequest{Status: "CLOSED", ClosureNote: "Closing it again"})
	require.Equal(t, "CONFLICT", code(err))

	all, err := s.List(ctx, "s1", "")
	require.NoError(t, err)
	require.Len(t, all, 1)
	open, err := s.List(ctx, "s1", "open")
	require.NoError(t, err)
	require.Empty(t, open)
	_, err = s.List(ctx, "s1", "LOST")
	require.Equal(t, "INVALID_PAYLOAD", code(err))
	none, err := s.List(ctx, "s2", "")
	require.NoError(t, err)
	require.Empty(t, none)
}
