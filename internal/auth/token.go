package auth

import (
	"fmt"
	"time"
	"uuid"

	"github.com/golang-jwt/jwt/v5"

	"github.com/svaloumas/company-service/internal/config"
)

// Tokens issues and verifies the access tokens.
type Tokens struct {
	cfg config.JWT
}

// NewTokens returns Tokens with the settings in cfg.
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

// Verify returns the ID of the user. It returns an error if the token was not
// issued by this service, was changed or has expired.
func (t *Tokens) Verify(token string) (userID string, err error) {
	var claims jwt.RegisteredClaims
	_, err = jwt.ParseWithClaims(token, &claims,
		func(*jwt.Token) (any, error) { return []byte(t.cfg.Secret), nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(t.cfg.Issuer),
		jwt.WithAudience(t.cfg.Audience),
		jwt.WithExpirationRequired(),
	)
	if err != nil {
		return "", err
	}
	return claims.Subject, nil
}
