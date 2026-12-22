package api

import (
	"context"
	"errors"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// Error is a problem a handler or the framework answers with: a code of the contract's catalogue, a sentence that holds no
// internal detail, and where a request did not fit, the violations. The framework turns it into a problem document
// (RFC 9457) whose status is the code's status in the catalogue.
type Error struct {
	code       string
	detail     string
	violations []contract.Violation
	retryAfter int
	cause      error
	// rangeTotal is one more than the length of the file a refused range was asked of; zero when none.
	rangeTotal int64
}

// NewError makes an Error. The code must be in the catalogue of the contract (and declared by the operation, or universal):
// an Error with any other code is answered as internal_error and logged. The detail is sent to the caller, so it must say
// nothing about the inside of the server.
func NewError(code, detail string) *Error { return &Error{code: code, detail: detail} }

// WithCause records the error that led to this one. The cause is logged and never sent.
func (e *Error) WithCause(cause error) *Error {
	out := *e
	out.cause = cause
	return &out
}

// Violation is a place in a request that did not fit, and why. A module names it here, as it does not import the contract part.
type Violation = contract.Violation

// WithViolations adds the places where a request did not fit.
func (e *Error) WithViolations(v []contract.Violation) *Error {
	out := *e
	out.violations = v
	return &out
}

// WithRetryAfter sets the Retry-After header, in seconds.
func (e *Error) WithRetryAfter(seconds int) *Error {
	out := *e
	out.retryAfter = seconds
	return &out
}

// Code is the code of the catalogue.
func (e *Error) Code() string { return e.code }

// Error describes the problem for a log, with its cause.
func (e *Error) Error() string {
	if e.cause != nil {
		return "api: " + e.code + ": " + e.detail + ": " + e.cause.Error()
	}
	return "api: " + e.code + ": " + e.detail
}

// Unwrap returns the cause.
func (e *Error) Unwrap() error { return e.cause }

// ErrUnauthenticated is what an Authenticator returns when the caller sent no credential or one that is not accepted.
var ErrUnauthenticated = errors.New("api: not authenticated")

// ErrNeedsSignIn is what an Authenticator returns for a good API token on a route that takes only a signed-in person's session: the
// caller is told why (sign_in_required), rather than that a credential is missing. A credential that is not good is ErrUnauthenticated.
var ErrNeedsSignIn = errors.New("api: the operation needs a signed-in person")

// ErrClockSkew is what an Authenticator returns for a credential that is good and was made at a time too far from the server's clock: its holder
// is told to set the clock, and not that the credential is refused. It is told only once everything else about the credential holds.
var ErrClockSkew = errors.New("api: the credential was made at a time too far from the server's clock")

// errAuthenticatorPrincipal is the cause of a request whose authenticator returned a principal the ledger cannot name (no id, an
// unknown kind or way in, or the system).
var errAuthenticatorPrincipal = errors.New("api: the authenticator returned a principal the ledger cannot name")

// ErrDenied is what an Authorizer returns when the caller may not do what it asked.
var ErrDenied = errors.New("api: not allowed")

// ErrRateLimited is what a transport gives its backend, as a RateLimited, when the caller's token has used its limit: the backend
// answers that the caller is going too fast and says when to try again.
var ErrRateLimited = errors.New("api: too many requests")

// RateLimited is ErrRateLimited with the time the limiter says until a request of the token is likely to be allowed.
type RateLimited struct{ RetryAfter time.Duration }

func (RateLimited) Error() string { return ErrRateLimited.Error() }

// Is says a RateLimited is ErrRateLimited.
func (RateLimited) Is(target error) bool { return target == ErrRateLimited }

// notFound is the one answer for a route, an Organization or an object that is not there or that the caller may not know about.
func notFound() *Error {
	return NewError("not_found", "There is no such route, Organization or object.")
}

func internal() *Error {
	return NewError("internal_error", "The server failed. Quote the request id when you report it.")
}

func badRequest(detail string, violations []contract.Violation) *Error {
	return NewError("invalid_request", detail).WithViolations(violations)
}

// asProblem turns any error a handler or the data layer returned into the Error the caller sees. An Error is returned as it
// is; the errors of the tenancy part and the data layer are mapped to their codes; anything else is an internal error, whose
// text is logged and never sent. A handler may return the three errors the pipeline itself maps: ErrDenied (a decision the
// handler found at the object, which is not_found inside an Organization, as everywhere in it, and forbidden outside one),
// ErrUnauthenticated (a credential that no longer holds: unauthenticated) and ErrCursor (invalid_cursor). They are client
// answers, so a handler that returns them is not reported as a failure of the server.
func asProblem(err error, inOrg bool) *Error {
	var apiErr *Error
	if errors.As(err, &apiErr) {
		return apiErr
	}
	switch {
	case errors.Is(err, ErrDenied) && inOrg:
		return notFound().WithCause(err)
	case errors.Is(err, ErrDenied), errors.Is(err, admin.ErrNotOperator):
		// A change to the whole installation is an operator's: the installation's trail names the system or an operator, no one else.
		return NewError("forbidden", "You may not do this.").WithCause(err)
	case errors.Is(err, ErrUnauthenticated):
		return NewError("unauthenticated", "A valid credential is required.").WithCause(err)
	case errors.Is(err, ErrCursor):
		return NewError("invalid_cursor", "The cursor is not valid for this list. Start again from the first page.").WithCause(err)
	}
	if mapped := mapTenancy(err); mapped != nil {
		return mapped.WithCause(err)
	}
	if mapped := mapData(err); mapped != nil {
		return mapped.WithCause(err)
	}
	return internal().WithCause(err)
}

func mapTenancy(err error) *Error {
	switch {
	case errors.Is(err, tenancy.ErrNotFound), errors.Is(err, tenancy.ErrNotHere), tenancy.IsNoRows(err):
		return notFound()
	case errors.Is(err, tenancy.ErrSuspended):
		return NewError("organization_suspended", "The Organization is suspended: it can be read and not changed.")
	case errors.Is(err, tenancy.ErrGone):
		return NewError("gone", "The Organization is being deleted or is deleted.")
	case errors.Is(err, tenancy.ErrConflict), errors.Is(err, tenancy.ErrInvalidState):
		return NewError("conflict", "The request conflicts with the current state. Read the object again.")
	case tenancy.IsDuplicate(err):
		return NewError("already_exists", "An object with the same unique name already exists.")
	case tenancy.IsRefusedValue(err):
		return NewError("unprocessable", "A rule of the object refuses these values.")
	}
	return nil
}

// The details of a timeout's answer. A change that ran out of time may still complete (its commit may have been sent); a read
// changed nothing, so it is narrowed or tried again (Server.problem tells them apart by the method).
const (
	timeoutOfAChange = "The request took too long. The change may still complete."
	timeoutOfARead   = "The request took too long and changed nothing. Narrow it (a shorter window, a filter, a smaller page) or try again."
)

func mapData(err error) *Error {
	switch {
	case tenancy.IsConflicting(err):
		return NewError("conflict", "The request conflicts with a concurrent change. Read the object again.")
	case tenancy.IsBusy(err):
		return NewError("unavailable", "The server is busy. Try again.").WithRetryAfter(1)
	case tenancy.IsTimeout(err), errors.Is(err, context.DeadlineExceeded):
		return NewError("timeout", timeoutOfAChange)
	case tenancy.IsOutcomeUnknown(err):
		return NewError("outcome_unknown", "The change may or may not have been made. Read before you try again.")
	}
	return nil
}
