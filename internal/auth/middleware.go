package auth

import (
	"log/slog"
	"net/http"
	"strings"

	"github.com/svaloumas/company-service/internal/httpx"
)

// Authenticate runs next only if the request has a valid access token. The client
// does not learn why a token is rejected, the reason goes to the logs.
func (s *Service) Authenticate(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userID, err := s.tokens.Verify(bearerToken(r))
		if err != nil {
			slog.InfoContext(r.Context(), "access token rejected", "reason", err)
			w.Header().Set("WWW-Authenticate", "Bearer")
			httpx.WriteProblem(w, httpx.Problem{
				Status: http.StatusUnauthorized,
				Detail: "missing or invalid access token",
			})
			return
		}
		httpx.SetUserID(r.Context(), userID)
		next(w, r)
	})
}

// bearerToken returns the token of the Authorization header, or an empty string.
func bearerToken(r *http.Request) string {
	scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return token
}
