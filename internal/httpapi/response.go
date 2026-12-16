package httpapi

import (
	"encoding/json"
	"net/http"
)

// Unified error codes matching docs/INTEGRATION_CONTRACTS.md.
const (
	CodeInvalidInput       = "INVALID_INPUT"
	CodeUnauthenticated    = "UNAUTHENTICATED"
	CodeForbidden          = "FORBIDDEN"
	CodeNotFound           = "NOT_FOUND"
	CodeConflict           = "CONFLICT"
	CodeRateLimited        = "RATE_LIMITED"
	CodeTimeout            = "TIMEOUT"
	CodeServiceUnavailable = "SERVICE_UNAVAILABLE"
	CodeUnknown            = "UNKNOWN"
)

// ErrorBody matches the unified error contract expected by the Android adapter.
type ErrorBody struct {
	Code        string            `json:"code"`
	Message     string            `json:"message"`
	FieldErrors map[string]string `json:"fieldErrors,omitempty"`
	Retryable   bool              `json:"retryable"`
	RequestID   string            `json:"requestId,omitempty"`
}

type ErrorEnvelope struct {
	Error ErrorBody `json:"error"`
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, r *http.Request, status int, code, message string, fieldErrors map[string]string, retryable bool) {
	writeJSON(w, status, ErrorEnvelope{
		Error: ErrorBody{
			Code:        code,
			Message:     message,
			FieldErrors: fieldErrors,
			Retryable:   retryable,
			RequestID:   RequestIDFromContext(r.Context()),
		},
	})
}
