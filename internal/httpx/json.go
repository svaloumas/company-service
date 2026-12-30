package httpx

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
)

const maxBodySize = 64 << 10 // 64 KiB

// Problem is the body of every error response.
type Problem struct {
	Title  string `json:"title"`
	Status int    `json:"status"`
	Detail string `json:"detail,omitzero"`
	Errors any    `json:"errors,omitzero"` // the invalid fields, if any
}

// RequestError means that the request itself is wrong. Its detail is safe to
// show to the client.
type RequestError struct {
	Status int
	Detail string
}

func (e *RequestError) Error() string {
	return e.Detail
}

// ReadBody reads the whole request body, up to 64 KiB.
func ReadBody(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodySize))

	var maxBytesErr *http.MaxBytesError
	switch {
	case errors.As(err, &maxBytesErr):
		return nil, &RequestError{
			Status: http.StatusRequestEntityTooLarge,
			Detail: fmt.Sprintf("the body must have at most %d bytes", maxBodySize),
		}
	case err != nil:
		return nil, &RequestError{Status: http.StatusBadRequest, Detail: "the body could not be read"}
	}
	return body, nil
}

// Decode reads the JSON object in body into dst. Fields missing from the body
// keep the value they have in dst.
func Decode(body []byte, dst any) error {
	err := json.Unmarshal(body, dst, json.RejectUnknownMembers(true))
	if err == nil {
		return nil
	}

	detail := "the body is not valid JSON"
	var semantic *json.SemanticError
	if errors.As(err, &semantic) {
		field := semantic.JSONPointer.LastToken()
		switch {
		case errors.Is(err, json.ErrUnknownName):
			detail = fmt.Sprintf("unknown field %q", field)
		case field != "":
			detail = fmt.Sprintf("field %q has the wrong type", field)
		default:
			detail = "the body must be a JSON object"
		}
	}
	return &RequestError{Status: http.StatusBadRequest, Detail: detail}
}

// WriteJSON sends v as the response.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	write(w, status, "application/json", v)
}

// WriteProblem sends an error response. The title comes from the status.
func WriteProblem(w http.ResponseWriter, p Problem) {
	p.Title = http.StatusText(p.Status)
	write(w, p.Status, "application/problem+json", p)
}

// WriteError sends the response for err. Only the detail of a RequestError is
// shown to the client, everything else goes to the logs.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	var reqErr *RequestError
	switch {
	case errors.As(err, &reqErr):
		WriteProblem(w, Problem{Status: reqErr.Status, Detail: reqErr.Detail})
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		slog.WarnContext(r.Context(), "request timed out or was cancelled", "error", err)
		WriteProblem(w, Problem{Status: http.StatusServiceUnavailable, Detail: "the request took too long"})
	default:
		slog.ErrorContext(r.Context(), "unexpected error", "error", err)
		WriteProblem(w, Problem{Status: http.StatusInternalServerError})
	}
}

func write(w http.ResponseWriter, status int, contentType string, v any) {
	w.Header().Set("Content-Type", contentType)
	w.WriteHeader(status)
	if err := json.MarshalWrite(w, v); err != nil {
		slog.Error("write response", "error", err)
	}
}
