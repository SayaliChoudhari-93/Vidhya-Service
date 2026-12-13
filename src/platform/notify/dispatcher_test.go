package notify_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"vidhya-service/src/model"
	"vidhya-service/src/platform/notify"
)

type fakeSender struct {
	mu   sync.Mutex
	fail bool
	sent []string
}

func (f *fakeSender) Send(_ context.Context, to, subject, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail {
		return errors.New("smtp down")
	}
	f.sent = append(f.sent, to+"|"+subject)
	return nil
}

func openDB(t *testing.T) *gorm.DB {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	require.NoError(t, err)
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&model.NotificationOutbox{}))
	return db
}

func TestDispatcherDeliversAndClearsBody(t *testing.T) {
	db := openDB(t)
	ob := notify.NewOutbox(db)
	ctx := context.Background()
	require.NoError(t, ob.EnqueueEmail(ctx, nil, "a@x.in", notify.PasswordResetEmail("A", "https://x/reset?token=secret")))
	require.NoError(t, ob.EnqueueEmail(ctx, nil, "b@x.in", notify.InviteEmail("B", "DPS", "TEACHER", "https://x/i", "72h")))

	s := &fakeSender{}
	d := notify.NewDispatcher(db, s, time.Second, 3)
	n, err := d.DispatchOnce(ctx)
	require.NoError(t, err)
	require.Equal(t, 2, n)
	require.Len(t, s.sent, 2)

	var rows []model.NotificationOutbox
	require.NoError(t, db.Find(&rows).Error)
	for _, r := range rows {
		require.Equal(t, model.OutboxSent, r.Status)
		require.NotNil(t, r.SentAt)
		require.Empty(t, r.Body, "one-time links must not be retained after delivery")
	}

	n, _ = d.DispatchOnce(ctx)
	require.Zero(t, n, "sent mail is never re-sent")
}

func TestDispatcherRetriesWithBackoffThenFails(t *testing.T) {
	db := openDB(t)
	ob := notify.NewOutbox(db)
	ctx := context.Background()
	require.NoError(t, ob.EnqueueEmail(ctx, nil, "a@x.in", notify.PasswordChangedEmail("A")))

	s := &fakeSender{fail: true}
	d := notify.NewDispatcher(db, s, time.Second, 2)

	_, _ = d.DispatchOnce(ctx)
	var row model.NotificationOutbox
	require.NoError(t, db.First(&row).Error)
	require.Equal(t, model.OutboxPending, row.Status)
	require.Equal(t, 1, row.Attempts)
	require.Contains(t, row.LastError, "smtp down")
	require.True(t, row.NextAttempt.After(time.Now()), "back-off scheduled")

	// Not due yet -> not retried.
	_, _ = d.DispatchOnce(ctx)
	require.NoError(t, db.First(&row).Error)
	require.Equal(t, 1, row.Attempts)

	// Make it due; second failure reaches maxAttempts=2.
	require.NoError(t, db.Model(&row).Update("next_attempt_at", time.Now().Add(-time.Second)).Error)
	_, _ = d.DispatchOnce(ctx)
	require.NoError(t, db.First(&row).Error)
	require.Equal(t, model.OutboxFailed, row.Status)
	require.Equal(t, 2, row.Attempts)
}

func TestMaskEmailAndTemplates(t *testing.T) {
	require.Equal(t, "r***@school.in", notify.MaskEmail("riya@school.in"))
	require.Equal(t, "***", notify.MaskEmail("bad"))
	m := notify.InviteEmail("Riya", "Delhi Public School", "TEACHER", "https://app/accept?token=t", "72h0m0s")
	require.Contains(t, m.Subject, "Delhi Public School")
	require.Contains(t, m.Body, "https://app/accept?token=t")
	require.Contains(t, notify.MFAChangedEmail("A", true).Subject, "enabled")
	require.Contains(t, notify.AccountLockedEmail("A", "15m").Body, "15m")
	require.Contains(t, notify.AnnouncementEmail("DPS", "Holiday", "School closed").Subject, "[DPS] Holiday")
}

func TestLogSenderAndSMTPValidation(t *testing.T) {
	require.NoError(t, notify.LogSender{}.Send(context.Background(), "a@b.in", "s", "b"))
	smtp := &notify.SMTPSender{}
	require.Error(t, smtp.Send(context.Background(), "not-an-email", "s", "b"))
}
