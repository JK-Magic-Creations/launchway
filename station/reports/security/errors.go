package security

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
	if e.cause == nil || errors.Is(e.cause, ErrNotSARIF) || errors.Is(e.cause, ErrNotSBOM) {
		return e.Message
	}
	return e.Message + ": " + e.cause.Error()
}

// Unwrap gives ErrNotSARIF, ErrNotSBOM, or the error of the caller's context.
func (e *Error) Unwrap() error { return e.cause }

// notSARIF is the error for content that is not a SARIF report.
func notSARIF(format string, args ...any) error {
	return &Error{Message: "not a SARIF report: " + fmt.Sprintf(format, args...), cause: ErrNotSARIF}
}

// notSBOM is the error for content that is not a CycloneDX SBOM.
func notSBOM(format string, args ...any) error {
	return &Error{Message: "not a CycloneDX SBOM: " + fmt.Sprintf(format, args...), cause: ErrNotSBOM}
}
