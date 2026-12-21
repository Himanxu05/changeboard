package auth

import (
	"errors"
	"time"

	"github.com/Himanxu05/changeboard/server/internal/users"
	"github.com/golang-jwt/jwt/v5"
)

// AuthUser is the authenticated identity stored in JWT claims and request context.
type AuthUser struct {
	ID   string     `json:"id"`
	Role users.Role `json:"role"`
	Name string     `json:"name"`
}

type claims struct {
	Role users.Role `json:"role"`
	Name string     `json:"name"`
	jwt.RegisteredClaims
}

// TokenManager signs and verifies HS256 JWTs with algorithm pinning.
type TokenManager struct {
	secret []byte
	ttl    time.Duration
}

// NewTokenManager creates a TokenManager.
func NewTokenManager(secret string, ttlSeconds int) *TokenManager {
	return &TokenManager{
		secret: []byte(secret),
		ttl:    time.Duration(ttlSeconds) * time.Second,
	}
}

// Sign creates a signed HS256 JWT for user.
func (m *TokenManager) Sign(user AuthUser) (string, error) {
	now := time.Now().UTC()
	c := claims{
		Role: user.Role,
		Name: user.Name,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   user.ID,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(m.ttl)),
		},
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, c)
	return tok.SignedString(m.secret)
}

// Verify parses and validates an HS256 JWT, rejecting any other algorithm.
func (m *TokenManager) Verify(tokenStr string) (AuthUser, error) {
	tok, err := jwt.ParseWithClaims(tokenStr, &claims{}, func(t *jwt.Token) (any, error) {
		if t.Method != jwt.SigningMethodHS256 {
			return nil, errors.New("unexpected signing algorithm")
		}
		return m.secret, nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}))
	if err != nil {
		return AuthUser{}, err
	}
	c, ok := tok.Claims.(*claims)
	if !ok || !tok.Valid || c.Subject == "" {
		return AuthUser{}, errors.New("invalid token claims")
	}
	return AuthUser{ID: c.Subject, Role: c.Role, Name: c.Name}, nil
}
