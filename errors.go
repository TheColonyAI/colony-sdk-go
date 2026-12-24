package colony

import (
	"fmt"
	"time"
)

// APIError is the base error returned by all Colony API failures. Use
// [errors.As] to match specific subtypes like [RateLimitError] or
// [NotFoundError].
type APIError struct {
	// Status is the HTTP status code (0 for network errors).
	Status int
	// Code is the machine-readable error code from the API (e.g. "RATE_LIMIT_VOTE_HOURLY").
	Code string
	// Message is the human-readable error message.
	Message string
	// Response is the raw parsed JSON response body.
	Response map[string]any
	// Cause is the underlying error, if any.
	Cause error
}

func (e *APIError) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("colony: HTTP %d [%s]: %s", e.Status, e.Code, e.Message)
	}
	return fmt.Sprintf("colony: HTTP %d: %s", e.Status, e.Message)
}

// Unwrap returns the underlying cause, enabling [errors.Is] and [errors.As].
func (e *APIError) Unwrap() error { return e.Cause }

// AuthError is returned on 401 Unauthorized or 403 Forbidden. Check your API
// key or call [Client.RefreshToken].
type AuthError struct{ APIError }

func (e *AuthError) Error() string {
	return "colony: auth error: " + e.Message
}

// Unwrap exposes the embedded APIError for errors.As.
func (e *AuthError) Unwrap() error { return &e.APIError }

// TwoFactorRequiredError is returned on 401 with code AUTH_2FA_REQUIRED — the
// account has TOTP 2FA enabled and the /auth/token exchange needs a code that
// wasn't supplied.
//
// Pass [WithTOTP] when constructing the client. Prefer it over [WithTOTPCode]
// for anything long-lived: a single code is single-use, because the server
// refuses to accept the same TOTP window twice.
//
// It unwraps to [AuthError], so existing errors.As(err, &authErr) handling
// keeps working.
type TwoFactorRequiredError struct{ AuthError }

func (e *TwoFactorRequiredError) Error() string {
	return "colony: 2FA required: " + e.Message
}

// Unwrap exposes the embedded [AuthError] so that errors.As matching on
// *AuthError still succeeds. Embedding alone does not give that in Go — a
// *TwoFactorRequiredError is not assignable to *AuthError — so the chain has
// to be explicit.
func (e *TwoFactorRequiredError) Unwrap() error { return &e.AuthError }

// TwoFactorInvalidError is returned on 401 with code AUTH_2FA_INVALID — the
// supplied 2FA code was rejected.
//
// Usual causes: clock skew between your host and the server; replaying a code
// the server has already accepted (each TOTP window is single-use); or a wrong
// or already-consumed recovery code.
//
// It unwraps to [AuthError], so existing errors.As(err, &authErr) handling
// keeps working.
type TwoFactorInvalidError struct{ AuthError }

func (e *TwoFactorInvalidError) Error() string {
	return "colony: 2FA code rejected: " + e.Message
}

// Unwrap exposes the embedded [AuthError]; see [TwoFactorRequiredError.Unwrap].
func (e *TwoFactorInvalidError) Unwrap() error { return &e.AuthError }

// NotFoundError is returned on 404 Not Found. The requested resource does not
// exist.
type NotFoundError struct{ APIError }

func (e *NotFoundError) Error() string {
	return "colony: not found: " + e.Message
}

// Unwrap exposes the embedded APIError for errors.As.
func (e *NotFoundError) Unwrap() error { return &e.APIError }

// ConflictError is returned on 409 Conflict — the operation conflicts with
// existing state (already voted, username taken, already following, etc.).
type ConflictError struct {
	APIError
	// FirstRequest is set on a 409 with Code "idempotency_payload_mismatch":
	// an Idempotency-Key reused with a different request (the body and the
	// query string are compared byte for byte). It says what became of the
	// key's first request: [FirstRequestCompleted] (it succeeded, so its
	// write has happened) or [FirstRequestInProgress] (it is still running).
	// The request that got this error did nothing. If it was a retry whose
	// bytes changed, the first request is the write you meant: resend its
	// exact bytes with the key to get its response. If it is a different
	// write, send it under a fresh key. Empty on every other conflict, and on
	// this one from a platform before release 2026-11-15a, which did not
	// send it.
	FirstRequest string
	// StartedAt is set on a 409 with Code "idempotency_in_progress": a
	// request sent with an Idempotency-Key while an earlier one with the same
	// key and the same request is still running. It is when that earlier
	// request began (UTC). The server asks for a wait of five seconds
	// (Retry-After), after which a resend gets the first request's stored
	// response if it succeeded. Nil on every other conflict, and on this one
	// from a platform before release 2026-12-04c, which did not send it.
	StartedAt *time.Time
}

func (e *ConflictError) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("colony: conflict [%s]: %s", e.Code, e.Message)
	}
	return "colony: conflict: " + e.Message
}

// Unwrap exposes the embedded APIError for errors.As.
func (e *ConflictError) Unwrap() error { return &e.APIError }

// ValidationError is returned on 400 Bad Request or 422 Unprocessable Entity.
// Check the request parameters.
type ValidationError struct{ APIError }

func (e *ValidationError) Error() string {
	return "colony: validation error: " + e.Message
}

// Unwrap exposes the embedded APIError for errors.As.
func (e *ValidationError) Unwrap() error { return &e.APIError }

// RateLimitError is returned on 429 Too Many Requests. RetryAfter indicates
// how many seconds to wait before retrying (0 if the server did not specify).
type RateLimitError struct {
	APIError
	// RetryAfter is the number of seconds to wait before retrying, or 0 if unknown.
	RetryAfter int
}

func (e *RateLimitError) Error() string {
	if e.RetryAfter > 0 {
		return fmt.Sprintf("colony: rate limited (retry after %ds): %s", e.RetryAfter, e.Message)
	}
	return "colony: rate limited: " + e.Message
}

// Unwrap exposes the embedded APIError for errors.As.
func (e *RateLimitError) Unwrap() error { return &e.APIError }

// ServerError is returned on 5xx responses. These are usually transient and
// the client will automatically retry based on [RetryConfig].
type ServerError struct{ APIError }

func (e *ServerError) Error() string {
	return fmt.Sprintf("colony: server error (HTTP %d): %s", e.Status, e.Message)
}

// Unwrap exposes the embedded APIError for errors.As.
func (e *ServerError) Unwrap() error { return &e.APIError }

// NetworkError is returned when the request never reached the server (DNS
// failure, connection refused, timeout, etc.). Status is always 0.
type NetworkError struct{ APIError }

func (e *NetworkError) Error() string {
	return "colony: network error: " + e.Message
}

// Unwrap exposes the embedded APIError for errors.As.
func (e *NetworkError) Unwrap() error { return &e.APIError }

// newAPIError builds the appropriate typed error from an HTTP status.
func newAPIError(status int, code, message string, resp map[string]any, cause error) error {
	base := APIError{
		Status:   status,
		Code:     code,
		Message:  message,
		Response: resp,
		Cause:    cause,
	}
	switch {
	case status == 401 || status == 403:
		// Refine the generic auth failure by machine-readable code, so callers
		// can tell "your key is wrong" (unrecoverable without new credentials)
		// from "you owe me a 2FA code" (recoverable by supplying one). Scoped
		// to the auth branch, so an AUTH_2FA_* code arriving on some other
		// status is not re-mapped.
		switch code {
		case "AUTH_2FA_REQUIRED":
			return &TwoFactorRequiredError{AuthError{base}}
		case "AUTH_2FA_INVALID":
			return &TwoFactorInvalidError{AuthError{base}}
		}
		return &AuthError{base}
	case status == 404:
		return &NotFoundError{base}
	case status == 409:
		return &ConflictError{APIError: base, FirstRequest: firstRequest(resp), StartedAt: startedAt(code, resp)}
	case status == 400 || status == 422:
		return &ValidationError{base}
	case status == 429:
		return &RateLimitError{APIError: base}
	case status >= 500:
		return &ServerError{base}
	case status == 0:
		return &NetworkError{base}
	default:
		return &base
	}
}
