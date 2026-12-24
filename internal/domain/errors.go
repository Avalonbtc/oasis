package domain

import (
	"errors"
	"fmt"
)

// ErrorCode is a stable, machine-readable error code returned across service and API boundaries.
type ErrorCode string

const (
	ErrUnauthorized       ErrorCode = "unauthorized"
	ErrForbidden          ErrorCode = "forbidden"
	ErrNotFound           ErrorCode = "not_found"
	ErrConflict           ErrorCode = "conflict"
	ErrValidation         ErrorCode = "validation"
	ErrRateLimited        ErrorCode = "rate_limited"
	ErrInternal           ErrorCode = "internal"
	ErrInvalidCredentials ErrorCode = "invalid_credentials"
	ErrCSRFInvalid        ErrorCode = "csrf_invalid"
	ErrTokenExpired       ErrorCode = "token_expired"
	ErrTokenRevoked       ErrorCode = "token_revoked"
	ErrRefreshReuse       ErrorCode = "refresh_reuse"
)

// Error is a structured domain error carrying a code, safe user-facing message, optional details, and cause.
type Error struct {
	Code    ErrorCode
	Message string
	Details map[string]any
	Err     error
}

// Error implements the standard error interface.
func (e *Error) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.Message != "" {
		if e.Err != nil {
			return fmt.Sprintf("%s: %s: %v", e.Code, e.Message, e.Err)
		}
		return fmt.Sprintf("%s: %s", e.Code, e.Message)
	}
	if e.Err != nil {
		return fmt.Sprintf("%s: %v", e.Code, e.Err)
	}
	return string(e.Code)
}

// Unwrap returns the underlying wrapped error, if any.
func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// WithDetails returns a shallow copy of the error with additional detail fields.
func (e *Error) WithDetails(details map[string]any) *Error {
	if e == nil {
		return nil
	}
	cp := *e
	cp.Details = make(map[string]any, len(e.Details)+len(details))
	for k, v := range e.Details {
		cp.Details[k] = v
	}
	for k, v := range details {
		cp.Details[k] = v
	}
	return &cp
}

// NewError creates a new structured domain error without a wrapped cause.
func NewError(code ErrorCode, message string) *Error {
	return &Error{Code: code, Message: message}
}

// WrapError wraps an existing error with a domain error code and message.
func WrapError(code ErrorCode, message string, err error) *Error {
	return &Error{Code: code, Message: message, Err: err}
}

// AsError extracts a *Error from err if present.
func AsError(err error) (*Error, bool) {
	var de *Error
	if errors.As(err, &de) {
		return de, true
	}
	return nil, false
}

// IsCode reports whether err is (or wraps) a domain *Error with the specified code.
func IsCode(err error, code ErrorCode) bool {
	de, ok := AsError(err)
	return ok && de.Code == code
}
