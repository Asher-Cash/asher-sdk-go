package asher

import (
	"encoding/json"
	"errors"
	"fmt"
)

// APIError is the base error type returned for any non-2xx HTTP response from
// the Asher API. The more specific error types below (AuthenticationError,
// PermissionError, NotFoundError, InvalidRequestError, RateLimitError) all
// embed *APIError, so a type switch or errors.As on *APIError matches any of
// them; match the specific type first if you need to distinguish.
type APIError struct {
	// StatusCode is the HTTP status code of the response.
	StatusCode int
	// Message is the server-provided "message" field, or a generic fallback
	// derived from the status code if the body couldn't be parsed.
	Message string
	// Body is the raw, unparsed response body.
	Body []byte
}

// Error implements the error interface.
func (e *APIError) Error() string {
	return fmt.Sprintf("asher: %s (status %d)", e.Message, e.StatusCode)
}

// AuthenticationError is returned for HTTP 401 responses — the secret key is
// missing, malformed, or invalid/inactive.
type AuthenticationError struct {
	*APIError
}

// PermissionError is returned for HTTP 403 responses — the API key is valid
// but lacks the scope required for the requested operation.
type PermissionError struct {
	*APIError
}

// NotFoundError is returned for HTTP 404 responses.
type NotFoundError struct {
	*APIError
}

// InvalidRequestError is returned for HTTP 400/422 responses. The Asher API
// returns generic, non-field-level validation messages (e.g. "Bad request."),
// so this type does not attempt to expose per-field errors.
type InvalidRequestError struct {
	*APIError
}

// RateLimitError is returned for HTTP 429 responses.
type RateLimitError struct {
	*APIError
	// RetryAfter is the server-suggested number of seconds to wait before
	// retrying, taken from the response body's "retry_after" field. It is 0
	// if the server didn't provide one.
	RetryAfter float64
	// Rule is the name of the rate-limit rule that was triggered, if provided.
	Rule string
}

// ConnectionError indicates the request never received a response — a DNS
// failure, connection refusal, TLS error, timeout, or similar network-level
// failure, after all configured retries were exhausted.
type ConnectionError struct {
	// Message describes the failure.
	Message string
	// Err is the underlying error, if any, and is exposed via Unwrap so
	// errors.Is/errors.As can inspect it.
	Err error
}

// Error implements the error interface.
func (e *ConnectionError) Error() string {
	return fmt.Sprintf("asher: connection error: %s", e.Message)
}

// Unwrap returns the underlying network error, if any.
func (e *ConnectionError) Unwrap() error {
	return e.Err
}

// errorEnvelope mirrors the JSON shape of Asher's error responses, including
// the extra fields present on 429 rate-limit bodies.
type errorEnvelope struct {
	Status     bool    `json:"status"`
	Message    string  `json:"message"`
	Error      string  `json:"error"`
	Rule       string  `json:"rule"`
	RetryAfter float64 `json:"retry_after"`
}

// newAPIError builds the appropriate typed error for a non-2xx HTTP response.
func newAPIError(statusCode int, body []byte) error {
	var env errorEnvelope
	_ = json.Unmarshal(body, &env)

	msg := env.Message
	if msg == "" {
		msg = fmt.Sprintf("request failed with status %d", statusCode)
	}

	base := &APIError{StatusCode: statusCode, Message: msg, Body: body}

	switch statusCode {
	case 401:
		return &AuthenticationError{base}
	case 403:
		return &PermissionError{base}
	case 404:
		return &NotFoundError{base}
	case 400, 422:
		return &InvalidRequestError{base}
	case 429:
		return &RateLimitError{APIError: base, RetryAfter: env.RetryAfter, Rule: env.Rule}
	default:
		return base
	}
}

// IsAuthenticationError reports whether err is (or wraps) an *AuthenticationError.
func IsAuthenticationError(err error) bool {
	var target *AuthenticationError
	return errors.As(err, &target)
}

// IsPermissionError reports whether err is (or wraps) a *PermissionError.
func IsPermissionError(err error) bool {
	var target *PermissionError
	return errors.As(err, &target)
}

// IsNotFoundError reports whether err is (or wraps) a *NotFoundError.
func IsNotFoundError(err error) bool {
	var target *NotFoundError
	return errors.As(err, &target)
}

// IsInvalidRequestError reports whether err is (or wraps) an *InvalidRequestError.
func IsInvalidRequestError(err error) bool {
	var target *InvalidRequestError
	return errors.As(err, &target)
}

// IsRateLimitError reports whether err is (or wraps) a *RateLimitError.
func IsRateLimitError(err error) bool {
	var target *RateLimitError
	return errors.As(err, &target)
}

// IsConnectionError reports whether err is (or wraps) a *ConnectionError.
func IsConnectionError(err error) bool {
	var target *ConnectionError
	return errors.As(err, &target)
}

// IsAPIError reports whether err is (or wraps) an *APIError (or one of its
// subtypes, since they all embed *APIError).
func IsAPIError(err error) bool {
	var target *APIError
	return errors.As(err, &target)
}
