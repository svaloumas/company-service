package auth

import (
	"context"
	"encoding/json/v2"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"

	"github.com/svaloumas/company-service/internal/config"
)

const (
	testEmail    = "stef@example.com"
	testPassword = "correct password"
)

var testJWT = config.JWT{
	Secret:   strings.Repeat("s", 32),
	Issuer:   "test-issuer",
	Audience: "test-audience",
	TTL:      15 * time.Minute,
}

// fakeRepository keeps the users in memory by email.
type fakeRepository map[string]User

func (r fakeRepository) Create(_ context.Context, u User) error {
	r[u.Email] = u
	return nil
}

func (r fakeRepository) GetByEmail(_ context.Context, email string) (User, error) {
	u, ok := r[email]
	if !ok {
		return User{}, ErrUserNotFound
	}
	return u, nil
}

func newTestService(t *testing.T, repo Repository) *Service {
	t.Helper()

	s, err := newService(repo, NewTokens(testJWT), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestCreateUser(t *testing.T) {
	tests := []struct {
		name     string
		email    string
		password string
		valid    bool
	}{
		{"valid", testEmail, testPassword, true},
		{"longest password", testEmail, strings.Repeat("a", 72), true},
		{"short password", testEmail, strings.Repeat("Ω", 11), false},
		{"long password", testEmail, strings.Repeat("a", 73), false},
		{"empty email", "", testPassword, false},
		{"not an email", "stef", testPassword, false},
		{"email with a name", "Stef <stef@example.com>", testPassword, false},
		{"null character in email", "st\x00ef@example.com", testPassword, false},
	}

	repo := fakeRepository{}
	service := newTestService(t, repo)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clear(repo)

			err := service.CreateUser(t.Context(), tt.email, tt.password)
			if (err == nil) != tt.valid {
				t.Errorf("got error %v, want valid %t", err, tt.valid)
			}
			if stored := len(repo) == 1; stored != tt.valid {
				t.Errorf("stored: got %t, want %t", stored, tt.valid)
			}
			if strings.Contains(repo[tt.email].PasswordHash, tt.password) {
				t.Error("the password is stored as it is")
			}
		})
	}
}

func TestLogin(t *testing.T) {
	repo := fakeRepository{}
	service := newTestService(t, repo)
	if err := service.CreateUser(t.Context(), testEmail, testPassword); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	NewHandler(service).Register(mux)

	login := func(t *testing.T, body string) *httptest.ResponseRecorder {
		t.Helper()

		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/login", strings.NewReader(body)))
		return rec
	}

	t.Run("returns a token for the user", func(t *testing.T) {
		res := login(t, `{"email": "stef@example.com", "password": "correct password"}`)
		if res.Code != http.StatusOK {
			t.Fatalf("got %d %s", res.Code, res.Body)
		}

		var got loginResponse
		if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.TokenType != "Bearer" || got.ExpiresIn != 900 {
			t.Errorf("got type %q and expiry %d, want Bearer and 900", got.TokenType, got.ExpiresIn)
		}

		var claims jwt.RegisteredClaims
		_, err := jwt.ParseWithClaims(got.AccessToken, &claims, func(*jwt.Token) (any, error) {
			return []byte(testJWT.Secret), nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if claims.Subject != repo[testEmail].ID.String() || claims.Issuer != "test-issuer" || claims.Audience[0] != "test-audience" {
			t.Errorf("wrong claims: %+v", claims)
		}
		if ttl := claims.ExpiresAt.Sub(claims.IssuedAt.Time); ttl != testJWT.TTL {
			t.Errorf("valid for %v, want %v", ttl, testJWT.TTL)
		}
	})

	t.Run("gives the same answer for all wrong credentials", func(t *testing.T) {
		want := `{"title":"Unauthorized","status":401,"detail":"wrong email or password"}`
		for _, body := range []string{
			`{"email": "stef@example.com", "password": "wrong password"}`,
			`{"email": "other@example.com", "password": "correct password"}`,
			`{"email": "st\u0000ef@example.com", "password": "correct password"}`,
			`{}`,
		} {
			if res := login(t, body); res.Code != http.StatusUnauthorized || res.Body.String() != want {
				t.Errorf("%s: got %d %s", body, res.Code, res.Body)
			}
		}
	})

	t.Run("rejects a malformed request", func(t *testing.T) {
		if res := login(t, `{"user": "stef"}`); res.Code != http.StatusBadRequest {
			t.Errorf("got %d %s", res.Code, res.Body)
		}
	})
}

func TestLoginReportsRepositoryErrors(t *testing.T) {
	errDatabase := errors.New("database is down")

	_, err := newTestService(t, failingRepository{err: errDatabase}).Login(t.Context(), testEmail, testPassword)
	if !errors.Is(err, errDatabase) {
		t.Errorf("got %v, want %v", err, errDatabase)
	}
}

// failingRepository returns err when looking for a user.
type failingRepository struct {
	Repository
	err error
}

func (r failingRepository) GetByEmail(context.Context, string) (User, error) {
	return User{}, r.err
}
