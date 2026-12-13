// Package idempotency stores prior responses for safe HTTP retries.
package idempotency

import (
	"context"
	"time"

	"gorm.io/gorm"

	"vidhya-service/src/model"
)

// Store persists idempotency key responses.
type Store struct {
	db  *gorm.DB
	ttl time.Duration
}

// NewStore creates an idempotency Store with the given TTL.
func NewStore(db *gorm.DB, ttl time.Duration) *Store {
	return &Store{db: db, ttl: ttl}
}

// Get returns a cached response if the key exists and is not expired.
func (s *Store) Get(ctx context.Context, key string) (*model.IdempotencyKey, error) {
	var row model.IdempotencyKey
	err := s.db.WithContext(ctx).First(&row, "key = ? AND expires_at > ?", key, time.Now()).Error
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// Save stores a response for a key.
func (s *Store) Save(ctx context.Context, key, schoolID, path string, status int, body string) error {
	row := &model.IdempotencyKey{
		Key:            key,
		SchoolID:       schoolID,
		Path:           path,
		ResponseStatus: status,
		ResponseBody:   body,
		CreatedAt:      time.Now(),
		ExpiresAt:      time.Now().Add(s.ttl),
	}
	return s.db.WithContext(ctx).Create(row).Error
}
