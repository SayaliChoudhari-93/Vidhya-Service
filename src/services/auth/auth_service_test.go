package auth_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"vidhya-service/src/model"
	"vidhya-service/src/platform/notify"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/auth"
	"vidhya-service/src/util"
)

func TestLoginSuccess(t *testing.T) {
	db := openTestDB(t)
	userRepo := repository.NewUserRepository(db)
	tokenRepo := repository.NewTokenRepository(db)
	issuer := util.NewJWTIssuer("test-secret", "vidhya-test", time.Hour)
	outbox := notify.NewOutbox(db)
	svc := auth.NewService(userRepo, tokenRepo, issuer, outbox, 24*time.Hour, false)

	hash, err := util.HashPassword("Secret@123")
	require.NoError(t, err)
	require.NoError(t, userRepo.Create(context.Background(), &model.User{
		ID: "user-1", Email: "teacher@school.test", Role: model.RoleTeacher,
		FirstName: "T", LastName: "One", Phone: "+10000000001",
		PasswordHash: hash, IsActive: true,
	}))

	resp, err := svc.Login(context.Background(), auth.LoginRequest{
		Email: "teacher@school.test", Password: "Secret@123",
	})
	require.NoError(t, err)
	require.NotEmpty(t, resp.AccessToken)
	require.Equal(t, "user-1", resp.User.ID)
}

func TestLoginInvalidPassword(t *testing.T) {
	db := openTestDB(t)
	userRepo := repository.NewUserRepository(db)
	tokenRepo := repository.NewTokenRepository(db)
	issuer := util.NewJWTIssuer("test-secret", "vidhya-test", time.Hour)
	svc := auth.NewService(userRepo, tokenRepo, issuer, nil, 24*time.Hour, false)

	hash, _ := util.HashPassword("Secret@123")
	_ = userRepo.Create(context.Background(), &model.User{
		ID: "user-2", Email: "x@test.local", Role: model.RoleStudent,
		FirstName: "S", LastName: "T", Phone: "+10000000002",
		PasswordHash: hash, IsActive: true,
	})

	_, err := svc.Login(context.Background(), auth.LoginRequest{
		Email: "x@test.local", Password: "wrong",
	})
	require.Error(t, err)
}

func openTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&model.User{},
		&model.RefreshToken{},
		&model.PasswordResetToken{},
		&model.NotificationOutbox{},
	))
	return db
}
