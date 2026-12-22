package coverage

import (
	"errors"
	"fmt"
)

// Error is why nothing was read from a file.
type Error struct {
	// Message says it in words for a person, without the text of the cause.
	Message string
	cause   error
}

func (e *Error) Error() string {
	if e.cause == nil || errors.Is(e.cause, ErrNotReport) {
		return e.Message
	}
	return e.Message + ": " + e.cause.Error()
}

// Unwrap gives ErrNotReport, or the error of the caller's context.
func (e *Error) Unwrap() error { return e.cause }

// notReport is the error for content that is not a coverage report.
func notReport(format string, args ...any) error {
	return &Error{Message: "not a coverage report: " + fmt.Sprintf(format, args...), cause: ErrNotReport}
}
