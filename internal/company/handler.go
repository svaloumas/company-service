package company

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"uuid"

	"github.com/svaloumas/company-service/internal/httpx"
)

const basePath = "/api/v1/companies"

// Handler serves the company endpoints.
type Handler struct {
	service *Service
}

// NewHandler returns a handler that uses service.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// Register adds the company endpoints to mux. The ones that change companies are
// wrapped with authenticate.
func (h *Handler) Register(mux *http.ServeMux, authenticate func(http.HandlerFunc) http.Handler) {
	mux.Handle("POST "+basePath, authenticate(h.create))
	mux.HandleFunc("GET "+basePath+"/{id}", h.get)
	mux.Handle("PATCH "+basePath+"/{id}", authenticate(h.patch))
	mux.Handle("DELETE "+basePath+"/{id}", authenticate(h.delete))
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	body, err := httpx.ReadBody(w, r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var in Input
	if err := httpx.Decode(body, &in); err != nil {
		writeError(w, r, err)
		return
	}

	c, err := h.service.Create(r.Context(), in)
	if err != nil {
		writeError(w, r, err)
		return
	}
	// The path of the other requests has the ID already, so the log shows it.
	slog.InfoContext(r.Context(), "company created", "company_id", c.ID)
	w.Header().Set("Location", basePath+"/"+c.ID.String())
	writeCompany(w, http.StatusCreated, c)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}

	c, err := h.service.Get(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeCompany(w, http.StatusOK, c)
}

func (h *Handler) patch(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	version, err := ifMatch(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	// Read the body first, so that a slow client does not keep the company locked.
	body, err := httpx.ReadBody(w, r)
	if err != nil {
		writeError(w, r, err)
		return
	}

	c, err := h.service.Patch(r.Context(), id, version, func(in *Input) error {
		return httpx.Decode(body, in)
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeCompany(w, http.StatusOK, c)
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}

	version, err := ifMatch(r)
	if err != nil {
		writeError(w, r, err)
		return
	}

	if err := h.service.Delete(r.Context(), id, version); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func pathID(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return uuid.UUID{}, &httpx.RequestError{Status: http.StatusBadRequest, Detail: "the company ID is not a valid UUID"}
	}
	return id, nil
}

// ifMatch returns the version in the If-Match header, for example "3" with the
// quotes. It returns nil if the client accepts any version.
func ifMatch(r *http.Request) (*int64, error) {
	header := r.Header.Get("If-Match")
	if header == "" || header == "*" {
		return nil, nil
	}

	version, err := strconv.ParseInt(strings.Trim(header, `"`), 10, 64)
	if err != nil || header != etag(version) {
		return nil, &httpx.RequestError{
			Status: http.StatusBadRequest,
			Detail: `the If-Match header must be the ETag of the company, for example "3" with the quotes`,
		}
	}
	return &version, nil
}

func etag(version int64) string {
	return fmt.Sprintf(`"%d"`, version)
}

// writeCompany sends a company, with its version in the ETag header.
func writeCompany(w http.ResponseWriter, status int, c Company) {
	w.Header().Set("ETag", etag(c.Version))
	httpx.WriteJSON(w, status, c)
}

// writeError sends the response for the errors of this package and leaves the
// rest to httpx.
func writeError(w http.ResponseWriter, r *http.Request, err error) {
	var invalid *ValidationError
	switch {
	case errors.As(err, &invalid):
		httpx.WriteProblem(w, httpx.Problem{
			Status: http.StatusUnprocessableEntity,
			Detail: "some fields are invalid",
			Errors: invalid.Fields,
		})
	case errors.Is(err, ErrNotFound):
		httpx.WriteProblem(w, httpx.Problem{Status: http.StatusNotFound, Detail: ErrNotFound.Error()})
	case errors.Is(err, ErrNameTaken):
		httpx.WriteProblem(w, httpx.Problem{Status: http.StatusConflict, Detail: ErrNameTaken.Error()})
	case errors.Is(err, ErrVersionChanged):
		httpx.WriteProblem(w, httpx.Problem{Status: http.StatusPreconditionFailed, Detail: ErrVersionChanged.Error()})
	default:
		httpx.WriteError(w, r, err)
	}
}
