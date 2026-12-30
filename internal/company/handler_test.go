package company

import (
	"context"
	"encoding/json/v2"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"uuid"

	"github.com/svaloumas/company-service/internal/httpx"
)

const validBody = `{"name": "test-company", "employees": 10, "registered": true, "type": "NonProfit"}`

// failingRepository returns err from every operation.
type failingRepository struct {
	Repository
	err error
}

func (r failingRepository) Create(context.Context, Company) (Company, error) {
	return Company{}, r.err
}

func send(t *testing.T, repo Repository, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()

	mux := http.NewServeMux()
	allowAll := func(next http.HandlerFunc) http.Handler { return next }
	NewHandler(NewService(repo)).Register(mux, allowAll)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body)))
	return rec
}

func decode[T any](t *testing.T, res *httptest.ResponseRecorder) T {
	t.Helper()

	var v T
	if err := json.Unmarshal(res.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %q: %v", res.Body, err)
	}
	return v
}

func TestHandlerLifecycle(t *testing.T) {
	repo := fakeRepository{}

	res := send(t, repo, http.MethodPost, basePath, validBody)
	if res.Code != http.StatusCreated {
		t.Fatalf("create: got %d %s", res.Code, res.Body)
	}
	created := decode[Company](t, res)
	path := basePath + "/" + created.ID.String()
	if got := res.Header().Get("Location"); got != path {
		t.Errorf("location: got %q, want %q", got, path)
	}

	res = send(t, repo, http.MethodPatch, path, `{"employees": 0, "description": "new"}`)
	want := created
	want.Employees, want.Description, want.Version = 0, "new", 2
	if got := decode[Company](t, res); res.Code != http.StatusOK || got != want {
		t.Errorf("patch: got %d %+v, want %+v", res.Code, got, want)
	}

	res = send(t, repo, http.MethodPatch, path, `{"description": null}`)
	want.Description, want.Version = "", 3
	if got := decode[Company](t, res); res.Code != http.StatusOK || got != want {
		t.Errorf("clear description: got %d %+v, want %+v", res.Code, got, want)
	}

	res = send(t, repo, http.MethodGet, path, "")
	if got := decode[Company](t, res); res.Code != http.StatusOK || got != want {
		t.Errorf("get: got %d %+v, want %+v", res.Code, got, want)
	}

	if res = send(t, repo, http.MethodDelete, path, ""); res.Code != http.StatusNoContent {
		t.Errorf("delete: got %d %s", res.Code, res.Body)
	}
	if res = send(t, repo, http.MethodGet, path, ""); res.Code != http.StatusNotFound {
		t.Errorf("get after delete: got %d %s", res.Code, res.Body)
	}
}

func TestHandlerErrors(t *testing.T) {
	existing := Company{ID: uuid.New(), Name: "test-company", Employees: 10, Type: NonProfit, Version: 1}
	repo := fakeRepository{existing.ID: existing}
	path := basePath + "/" + existing.ID.String()
	unknown := basePath + "/" + uuid.New().String()

	tests := []struct {
		name   string
		repo   Repository
		method string
		path   string
		body   string
		status int
		detail string
	}{
		{"invalid json", repo, "POST", basePath, `{"name":`, 400, "the body is not valid JSON"},
		{"empty body", repo, "POST", basePath, ``, 400, "the body is not valid JSON"},
		{"not an object", repo, "POST", basePath, `[]`, 400, "the body must be a JSON object"},
		{"unknown field", repo, "POST", basePath, `{"nme": "x"}`, 400, `unknown field "nme"`},
		{"wrong type", repo, "POST", basePath, `{"employees": "ten"}`, 400, `field "employees" has the wrong type`},
		{"invalid values", repo, "POST", basePath, `{}`, 422, "some fields are invalid"},
		{"body too large", repo, "POST", basePath, strings.Repeat(" ", 64<<10) + validBody, 413, "the body must have at most 65536 bytes"},
		{"name taken", failingRepository{err: ErrNameTaken}, "POST", basePath, validBody, 409, "company name is already taken"},
		{"timeout", failingRepository{err: context.DeadlineExceeded}, "POST", basePath, validBody, 503, "the request took too long"},
		{"unexpected error", failingRepository{err: errors.New("private details")}, "POST", basePath, validBody, 500, ""},

		{"get invalid id", repo, "GET", basePath + "/1", "", 400, "the company ID is not a valid UUID"},
		{"get unknown", repo, "GET", unknown, "", 404, "company not found"},
		{"delete invalid id", repo, "DELETE", basePath + "/1", "", 400, "the company ID is not a valid UUID"},
		{"delete unknown", repo, "DELETE", unknown, "", 404, "company not found"},
		{"patch invalid id", repo, "PATCH", basePath + "/1", `{}`, 400, "the company ID is not a valid UUID"},
		{"patch unknown", repo, "PATCH", unknown, `{}`, 404, "company not found"},
		{"patch the id", repo, "PATCH", path, `{"id": "1"}`, 400, `unknown field "id"`},
		{"patch required field to null", repo, "PATCH", path, `{"name": null}`, 422, "some fields are invalid"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := send(t, tt.repo, tt.method, tt.path, tt.body)

			if got := res.Header().Get("Content-Type"); got != "application/problem+json" {
				t.Errorf("content type: got %q", got)
			}
			problem := decode[httpx.Problem](t, res)
			if res.Code != tt.status || problem.Status != tt.status || problem.Detail != tt.detail {
				t.Errorf("got %d %+v, want %d %q", res.Code, problem, tt.status, tt.detail)
			}
		})
	}

	if len(repo) != 1 || repo[existing.ID] != existing {
		t.Errorf("a failed request changed the companies: %+v", repo)
	}
}

func TestHandlerListsInvalidFields(t *testing.T) {
	res := send(t, fakeRepository{}, http.MethodPost, basePath, `{"name": "test-company", "employees": -1, "type": "NonProfit"}`)

	want := `"errors":[{"field":"employees","message":"must be between 0 and 10000000"},{"field":"registered","message":"is required"}]`
	if !strings.Contains(res.Body.String(), want) {
		t.Errorf("got %s, want it to contain %s", res.Body, want)
	}
}
