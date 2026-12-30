package auth

import (
	"fmt"
	"time"
	"uuid"

	"github.com/golang-jwt/jwt/v5"

	"github.com/svaloumas/company-service/internal/config"
)

// Tokens issues the access tokens.
type Tokens struct {
	cfg config.JWT
}

// NewTokens returns an issuer that uses the settings in cfg.
func NewTokens(cfg config.JWT) *Tokens {
	return &Tokens{cfg: cfg}
}

// Issue returns a signed token for the user.
func (t *Tokens) Issue(userID uuid.UUID) (string, error) {
	now := time.Now()
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{
		Subject:   userID.String(),
		Issuer:    t.cfg.Issuer,
		Audience:  jwt.ClaimStrings{t.cfg.Audience},
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(t.cfg.TTL)),
	})

	signed, err := token.SignedString([]byte(t.cfg.Secret))
	if err != nil {
		return "", fmt.Errorf("sign token: %w", err)
	}
	return signed, nil
}

// TTL returns how long a token is valid.
func (t *Tokens) TTL() time.Duration {
	return t.cfg.TTL
}
