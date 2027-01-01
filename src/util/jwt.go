package util

import (
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"vidhya-service/src/model"
)

// Token purposes. Only PurposeAccess tokens are accepted by AuthMiddleware;
// a PurposeMFAChallenge token can only be exchanged at /auth/mfa/verify.
const (
	PurposeAccess       = "access"
	PurposeMFAChallenge = "mfa_challenge"
)

// mfaChallengeTTL bounds how long a user has to type their 6-digit code.
const mfaChallengeTTL = 5 * time.Minute

// Claims is the JWT payload issued at login. It intentionally carries just
// enough data for RBAC decisions without a DB round-trip per request.
type Claims struct {
	UserID   string     `json:"sub"`
	SchoolID string     `json:"schoolId,omitempty"`
	Role     model.Role `json:"role"`
	Email    string     `json:"email"`
	// Version must equal users.token_version; bumping the column revokes
	// every outstanding token for that user.
	Version int    `json:"ver"`
	Purpose string `json:"pur"`
	// MFASetupRequired marks a token issued to a user whose role requires
	// two-factor sign-in but who has not enrolled yet: it is only accepted
	// by /auth/me and /auth/mfa/* (enforced in AuthMiddleware).
	MFASetupRequired bool `json:"mfaSetup,omitempty"`
	jwt.RegisteredClaims
}

// JWTIssuer issues and verifies HMAC-signed access tokens.
type JWTIssuer struct {
	secret   []byte
	issuer   string
	accessTL time.Duration
}

// NewJWTIssuer creates a JWTIssuer with the given signing secret, issuer name,
// and access-token lifetime.
func NewJWTIssuer(secret, issuer string, accessTokenDuration time.Duration) *JWTIssuer {
	return &JWTIssuer{secret: []byte(secret), issuer: issuer, accessTL: accessTokenDuration}
}

// TokenSubject is the identity a token is issued for.
type TokenSubject struct {
	UserID           string
	SchoolID         string
	Email            string
	Role             model.Role
	Version          int
	MFASetupRequired bool
}

// GenerateAccessToken issues a signed JWT access token for the given user.
func (j *JWTIssuer) GenerateAccessToken(sub TokenSubject) (string, time.Time, error) {
	return j.sign(sub, PurposeAccess, j.accessTL)
}

// GenerateAccessTokenUntil issues an access token that expires at the
// usual lifetime or at until, whichever comes first, so no access token
// outlives the session it belongs to.
func (j *JWTIssuer) GenerateAccessTokenUntil(sub TokenSubject, until time.Time) (string, time.Time, error) {
	ttl := j.accessTL
	if left := time.Until(until); left < ttl {
		ttl = left
	}
	if ttl < time.Second {
		ttl = time.Second
	}
	return j.sign(sub, PurposeAccess, ttl)
}

// GenerateMFAChallengeToken issues a short-lived token proving the password
// step succeeded; it must be exchanged together with a TOTP code.
func (j *JWTIssuer) GenerateMFAChallengeToken(sub TokenSubject) (string, time.Time, error) {
	return j.sign(sub, PurposeMFAChallenge, mfaChallengeTTL)
}

func (j *JWTIssuer) sign(sub TokenSubject, purpose string, ttl time.Duration) (string, time.Time, error) {
	now := time.Now()
	expiresAt := now.Add(ttl)
	claims := Claims{
		UserID:           sub.UserID,
		SchoolID:         sub.SchoolID,
		Role:             sub.Role,
		Email:            sub.Email,
		Version:          sub.Version,
		Purpose:          purpose,
		MFASetupRequired: sub.MFASetupRequired,
		RegisteredClaims: jwt.RegisteredClaims{
			ID:        uuid.NewString(),
			Issuer:    j.issuer,
			Subject:   sub.UserID,
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now.Add(-30 * time.Second)),
			ExpiresAt: jwt.NewNumericDate(expiresAt),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString(j.secret)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("util.GenerateAccessToken: %w", err)
	}
	return signed, expiresAt, nil
}

// ParseAccessToken validates and decodes an access token into Claims.
func (j *JWTIssuer) ParseAccessToken(tokenStr string) (*Claims, error) {
	return j.parse(tokenStr, PurposeAccess)
}

// ParseMFAChallengeToken validates an MFA challenge token.
func (j *JWTIssuer) ParseMFAChallengeToken(tokenStr string) (*Claims, error) {
	return j.parse(tokenStr, PurposeMFAChallenge)
}

func (j *JWTIssuer) parse(tokenStr, purpose string) (*Claims, error) {
	claims := &Claims{}
	token, err := jwt.ParseWithClaims(tokenStr, claims,
		func(t *jwt.Token) (interface{}, error) { return j.secret, nil },
		// Pin the algorithm: rejects "none", RS/HS confusion, etc.
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(j.issuer),
		jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(),
	)
	if err != nil {
		return nil, fmt.Errorf("util.ParseAccessToken: %w", err)
	}
	if !token.Valid {
		return nil, errors.New("util.ParseAccessToken: invalid token")
	}
	if claims.Purpose != purpose {
		return nil, errors.New("util.ParseAccessToken: wrong token purpose")
	}
	if claims.UserID == "" || !claims.Role.IsValid() {
		return nil, errors.New("util.ParseAccessToken: incomplete claims")
	}
	return claims, nil
}
