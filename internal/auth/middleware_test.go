package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/golang-jwt/jwt/v5"
)

func TestAuthenticate(t *testing.T) {
	service := newTestService(t, fakeRepository{})

	// sign returns a valid token after edit has changed its claims.
	sign := func(method jwt.SigningMethod, key any, edit func(*jwt.RegisteredClaims)) string {
		claims := jwt.RegisteredClaims{
			Subject:   uuid.New().String(),
			Issuer:    testJWT.Issuer,
			Audience:  jwt.ClaimStrings{testJWT.Audience},
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute)),
		}
		edit(&claims)

		token, err := jwt.NewWithClaims(method, claims).SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	unchanged := func(*jwt.RegisteredClaims) {}
	secret := []byte(testJWT.Secret)
	valid := sign(jwt.SigningMethodHS256, secret, unchanged)

	issued, err := service.tokens.Issue(uuid.New())
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name    string
		header  string
		allowed bool
	}{
		{"token from login", "Bearer " + issued, true},
		{"valid token", "Bearer " + valid, true},
		{"lowercase scheme", "bearer " + valid, true},

		{"no header", "", false},
		{"no token", "Bearer", false},
		{"other scheme", "Basic " + valid, false},
		{"not a token", "Bearer abc", false},
		{"other secret", "Bearer " + sign(jwt.SigningMethodHS256, []byte(strings.Repeat("x", 32)), unchanged), false},
		{"other algorithm", "Bearer " + sign(jwt.SigningMethodHS512, secret, unchanged), false},
		{"no signature", "Bearer " + sign(jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, unchanged), false},
		{"expired", "Bearer " + sign(jwt.SigningMethodHS256, secret, func(c *jwt.RegisteredClaims) {
			c.ExpiresAt = jwt.NewNumericDate(time.Now().Add(-time.Second))
		}), false},
		{"never expires", "Bearer " + sign(jwt.SigningMethodHS256, secret, func(c *jwt.RegisteredClaims) {
			c.ExpiresAt = nil
		}), false},
		{"other issuer", "Bearer " + sign(jwt.SigningMethodHS256, secret, func(c *jwt.RegisteredClaims) {
			c.Issuer = "other"
		}), false},
		{"other audience", "Bearer " + sign(jwt.SigningMethodHS256, secret, func(c *jwt.RegisteredClaims) {
			c.Audience = jwt.ClaimStrings{"other"}
		}), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			called := false
			handler := service.Authenticate(func(http.ResponseWriter, *http.Request) { called = true })

			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", nil)
			req.Header.Set("Authorization", tt.header)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if called != tt.allowed {
				t.Errorf("allowed: got %t, want %t", called, tt.allowed)
			}
			if tt.allowed {
				return
			}
			want := `{"title":"Unauthorized","status":401,"detail":"missing or invalid access token"}`
			if rec.Code != http.StatusUnauthorized || rec.Body.String() != want {
				t.Errorf("got %d %s", rec.Code, rec.Body)
			}
			if got := rec.Header().Get("WWW-Authenticate"); got != "Bearer" {
				t.Errorf("WWW-Authenticate: got %q, want Bearer", got)
			}
		})
	}
}
