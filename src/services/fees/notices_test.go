package fees

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
)

func TestLateFeeText(t *testing.T) {
	due := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	require.Equal(t, "No late fee is charged.", lateFeeText(nil, due))
	require.Equal(t, "No late fee is charged.", lateFeeText(&model.FeePolicy{LateFeeType: "NONE", LateFeeAmount: 50}, due))
	require.Equal(t, "A late fee of ₹100.00 applies from 1 January.",
		lateFeeText(&model.FeePolicy{LateFeeType: "FLAT", LateFeeAmount: 100, LateFeeGraceDays: 6}, due))
	require.Equal(t, "A late fee of ₹10.00 a day applies from 26 December (at most ₹300.00).",
		lateFeeText(&model.FeePolicy{LateFeeType: "PER_DAY", LateFeeAmount: 10, LateFeeMax: 300}, due))
}

func TestReminderText(t *testing.T) {
	due := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	rows := []model.StudentFee{
		{ID: "a", StudentUserID: "s1", FeeItemID: "tuition", AmountDue: 3000, Period: "Q3"},
		{ID: "b", StudentUserID: "s1", FeeItemID: "bus", AmountDue: 1200, AmountPaid: 200},
	}
	names := map[string]string{"tuition": "Tuition", "bus": "Transport"}
	n := reminder(model.NotifyFeeDueSoon, rows, names, nil, due)
	require.Equal(t, "s1", n.StudentID)
	require.Equal(t, "Fees for {child} due on 25 Dec: ₹4000.00", n.Title)
	require.Contains(t, n.Body, "- Tuition (Q3): ₹3000.00")
	require.Contains(t, n.Body, "- Transport: ₹1000.00")
	n = reminder(model.NotifyFeeOverdue, rows, names, nil, due)
	require.Equal(t, "Fees for {child} are overdue: ₹4000.00", n.Title)
	require.Contains(t, n.Body, "already paid")
}
