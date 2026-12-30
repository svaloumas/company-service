package auth

import (
	"errors"
	"net/http"

	"github.com/svaloumas/company-service/internal/httpx"
)

// Handler serves the login endpoint.
type Handler struct {
	service *Service
}

// NewHandler returns a handler that uses service.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// Register adds the login endpoint to mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/login", h.login)
}

type loginInput struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type loginResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int    `json:"expires_in"`
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	body, err := httpx.ReadBody(w, r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in loginInput
	if err := httpx.Decode(body, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}

	token, err := h.service.Login(r.Context(), in.Email, in.Password)
	if errors.Is(err, ErrInvalidCredentials) {
		httpx.WriteProblem(w, httpx.Problem{Status: http.StatusUnauthorized, Detail: ErrInvalidCredentials.Error()})
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, loginResponse{
		AccessToken: token,
		TokenType:   "Bearer",
		ExpiresIn:   int(h.service.tokens.TTL().Seconds()),
	})
}
