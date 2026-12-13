package repository

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"vidhya-service/src/model"
)

// TokenRepository persists refresh and password-reset tokens.
type TokenRepository struct {
	db *gorm.DB
}

// NewTokenRepository creates a TokenRepository.
func NewTokenRepository(db *gorm.DB) *TokenRepository {
	return &TokenRepository{db: db}
}

// CreateRefreshToken inserts a refresh token row.
func (r *TokenRepository) CreateRefreshToken(ctx context.Context, t *model.RefreshToken) error {
	if err := r.db.WithContext(ctx).Create(t).Error; err != nil {
		return fmt.Errorf("TokenRepository.CreateRefreshToken: %w", err)
	}
	return nil
}

// GetRefreshTokenByHash fetches a refresh token by its hash.
func (r *TokenRepository) GetRefreshTokenByHash(ctx context.Context, hash string) (*model.RefreshToken, error) {
	var t model.RefreshToken
	if err := r.db.WithContext(ctx).First(&t, "token_hash = ?", hash).Error; err != nil {
		return nil, fmt.Errorf("TokenRepository.GetRefreshTokenByHash: %w", err)
	}
	return &t, nil
}

// DeleteRefreshToken removes a refresh token by ID.
func (r *TokenRepository) DeleteRefreshToken(ctx context.Context, id string) error {
	if err := r.db.WithContext(ctx).Delete(&model.RefreshToken{}, "id = ?", id).Error; err != nil {
		return fmt.Errorf("TokenRepository.DeleteRefreshToken: %w", err)
	}
	return nil
}

// DeleteRefreshTokensForUser removes all refresh tokens for a user.
func (r *TokenRepository) DeleteRefreshTokensForUser(ctx context.Context, userID string) error {
	if err := r.db.WithContext(ctx).Delete(&model.RefreshToken{}, "user_id = ?", userID).Error; err != nil {
		return fmt.Errorf("TokenRepository.DeleteRefreshTokensForUser: %w", err)
	}
	return nil
}

// CreatePasswordResetToken inserts a password reset token row.
func (r *TokenRepository) CreatePasswordResetToken(ctx context.Context, t *model.PasswordResetToken) error {
	if err := r.db.WithContext(ctx).Create(t).Error; err != nil {
		return fmt.Errorf("TokenRepository.CreatePasswordResetToken: %w", err)
	}
	return nil
}

// GetPasswordResetTokenByHash fetches a password reset token by hash.
func (r *TokenRepository) GetPasswordResetTokenByHash(ctx context.Context, hash string) (*model.PasswordResetToken, error) {
	var t model.PasswordResetToken
	if err := r.db.WithContext(ctx).First(&t, "token_hash = ?", hash).Error; err != nil {
		return nil, fmt.Errorf("TokenRepository.GetPasswordResetTokenByHash: %w", err)
	}
	return &t, nil
}

// ConsumePasswordResetToken atomically marks an unused token as used.
// It returns false if another request already consumed it (prevents a
// race where the same link is used twice concurrently).
func (r *TokenRepository) ConsumePasswordResetToken(ctx context.Context, id string) (bool, error) {
	res := r.db.WithContext(ctx).Model(&model.PasswordResetToken{}).
		Where("id = ? AND used_at IS NULL", id).Update("used_at", time.Now())
	if res.Error != nil {
		return false, fmt.Errorf("TokenRepository.ConsumePasswordResetToken: %w", res.Error)
	}
	return res.RowsAffected == 1, nil
}

// DeletePasswordResetTokensForUser removes every outstanding reset/invite
// token for a user so only the most recently issued link works.
func (r *TokenRepository) DeletePasswordResetTokensForUser(ctx context.Context, userID string) error {
	if err := r.db.WithContext(ctx).Where("user_id = ? AND used_at IS NULL", userID).
		Delete(&model.PasswordResetToken{}).Error; err != nil {
		return fmt.Errorf("TokenRepository.DeletePasswordResetTokensForUser: %w", err)
	}
	return nil
}

// ConsumeRefreshToken atomically deletes a refresh token row and reports
// whether this call was the one that removed it (refresh-token rotation:
// each token can be exchanged exactly once).
func (r *TokenRepository) ConsumeRefreshToken(ctx context.Context, id string) (bool, error) {
	res := r.db.WithContext(ctx).Delete(&model.RefreshToken{}, "id = ?", id)
	if res.Error != nil {
		return false, fmt.Errorf("TokenRepository.ConsumeRefreshToken: %w", res.Error)
	}
	return res.RowsAffected == 1, nil
}
