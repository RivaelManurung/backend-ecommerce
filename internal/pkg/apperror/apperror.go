// Package apperror provides typed application errors that carry an HTTP status,
// a stable machine code, and an optional field-level details map.
package apperror

import "net/http"

const (
	CodeValidation   = "VALIDATION_ERROR"
	CodeUnauthorized = "UNAUTHORIZED"
	CodeForbidden    = "FORBIDDEN"
	CodeNotFound     = "NOT_FOUND"
	CodeConflict     = "CONFLICT"
	CodeBadRequest   = "BAD_REQUEST"
	CodeInternal     = "INTERNAL"
)

// Error is the canonical application error.
type Error struct {
	Status  int               `json:"-"`
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Details map[string]string `json:"details,omitempty"`
}

func (e *Error) Error() string { return e.Message }

func New(status int, code, message string) *Error {
	return &Error{Status: status, Code: code, Message: message}
}

// WithDetails attaches field-level details and returns the same error.
func (e *Error) WithDetails(details map[string]string) *Error {
	e.Details = details
	return e
}

func Validation(message string, details map[string]string) *Error {
	if message == "" {
		message = "Validation failed"
	}
	return &Error{Status: http.StatusUnprocessableEntity, Code: CodeValidation, Message: message, Details: details}
}

func BadRequest(message string) *Error {
	return New(http.StatusBadRequest, CodeBadRequest, fallback(message, "Bad request"))
}

func Unauthorized(message string) *Error {
	return New(http.StatusUnauthorized, CodeUnauthorized, fallback(message, "Unauthorized"))
}

func Forbidden(message string) *Error {
	return New(http.StatusForbidden, CodeForbidden, fallback(message, "Forbidden"))
}

func NotFound(message string) *Error {
	return New(http.StatusNotFound, CodeNotFound, fallback(message, "Resource not found"))
}

func Conflict(message string) *Error {
	return New(http.StatusConflict, CodeConflict, fallback(message, "Conflict"))
}

func Internal(message string) *Error {
	return New(http.StatusInternalServerError, CodeInternal, fallback(message, "Internal server error"))
}

func fallback(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
