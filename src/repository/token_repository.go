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

// MarkPasswordResetUsed sets used_at on a password reset token.
func (r *TokenRepository) MarkPasswordResetUsed(ctx context.Context, id string) error {
	now := time.Now()
	if err := r.db.WithContext(ctx).Model(&model.PasswordResetToken{}).
		Where("id = ?", id).Update("used_at", now).Error; err != nil {
		return fmt.Errorf("TokenRepository.MarkPasswordResetUsed: %w", err)
	}
	return nil
}
