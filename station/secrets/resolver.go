// Package secrets resolves secret references at the moment of use on a Station. A failure reaches the caller as one of a few typed
// causes that carry no text from the store, so a reader's message, which may hold a value or a path, can never leak.
package secrets

import (
	"context"
	"errors"
	"maps"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/keys"
	"github.com/jk-magic-creations/launchway-kernel/station/mask"
)

// MaxValueBytes is the largest value the Station will hand on. It bounds what is masked, not memory: a reader has already
// read the value, so a reader must itself stop after MaxValueBytes+1 bytes. A larger answer is refused before it is masked.
const MaxValueBytes = 64 << 10

// ReadTimeout is how long one read may take before the store counts as unavailable.
const ReadTimeout = 10 * time.Second

// Refusal is an error of a fixed text that comes from the Station's own rules; it is in the class ErrRefused and never holds text
// from a store.
type Refusal string

// Error returns the fixed text.
func (r Refusal) Error() string { return string(r) }

// Is puts every Refusal in the class ErrRefused.
func (Refusal) Is(target error) bool { return target == ErrRefused }

// The refusals the resolver makes before it asks a store, or after it has an answer it will not use.
const (
	// ErrInvalidReference means the store or key is empty.
	ErrInvalidReference Refusal = "secrets: a reference needs a store and key"
	// ErrUnknownStore means no reader is configured for the named store.
	ErrUnknownStore Refusal = "secrets: the store is not configured on this Station"
	// ErrEmptyValue means the store returned an empty value.
	ErrEmptyValue Refusal = "secrets: the secret is empty"
	// ErrTooLarge means the value is over MaxValueBytes.
	ErrTooLarge Refusal = "secrets: the secret is larger than the Station accepts"
	// ErrTooShort means the value has fewer characters than the masker hides, so it could not be hidden in output.
	ErrTooShort Refusal = "secrets: the secret is too short to be hidden in output"
	// ErrNulByte means the value has a NUL byte, which no process can take in an environment or a header.
	ErrNulByte Refusal = "secrets: the secret has a NUL byte"
	// ErrMultiLine means the value has a line break, which the masker cannot yet hide.
	ErrMultiLine Refusal = "secrets: the secret has more than one line"
)

var (
	// ErrRefused is the class of every Refusal.
	ErrRefused = errors.New("secrets: refused")
	// ErrNotFound means the store answered and has no such secret. The step fails; asking again will not help.
	ErrNotFound = errors.New("secrets: the store has no such secret")
	// ErrUnavailable means the store could not be reached or did not answer in time. Asking again later may help.
	ErrUnavailable = errors.New("secrets: the store is not available")
	// ErrRead means the reader failed in a way it did not classify. Its error may contain sensitive text and is not returned. A caller
	// fails the step and does not retry: only ErrUnavailable is worth another attempt.
	ErrRead = errors.New("secrets: the store could not read the secret")

	// ErrReaderNotFound is what a reader wraps to say the store has no such secret. Resolve turns it into ErrNotFound.
	ErrReaderNotFound = errors.New("secrets: not found")
	// ErrReaderUnavailable is what a reader wraps to say the store could not be reached. Resolve turns it into ErrUnavailable.
	ErrReaderUnavailable = errors.New("secrets: unavailable")
)

// Reader reads one value from a store. It receives the key and optional field unchanged. It must return when ctx ends, must stop
// reading after MaxValueBytes+1 bytes so a hostile store cannot fill memory, and must never panic with text from the store (a panic is
// not recovered here and would carry that text out). It wraps ErrReaderNotFound or
// ErrReaderUnavailable in the error it returns when it knows which of the two happened.
type Reader interface {
	Read(ctx context.Context, key, field string) (string, error)
}

// Resolver reads from a fixed set of named stores. It does not retain values.
type Resolver struct {
	stores  map[string]Reader
	timeout time.Duration
}

// New makes a resolver from the Station's named readers. It copies the map.
func New(stores map[string]Reader) *Resolver {
	return &Resolver{stores: maps.Clone(stores), timeout: ReadTimeout}
}

// Resolve reads the exact reference. The returned value is for local use only; the caller must register it for masking
// before letting the consumer produce output. An error is one of the causes above and never carries the store's text.
func (r *Resolver) Resolve(ctx context.Context, ref keys.SecretRef) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if ref.Store == "" || ref.Key == "" {
		return "", ErrInvalidReference
	}
	reader := r.stores[ref.Store]
	if reader == nil {
		return "", ErrUnknownStore
	}
	readCtx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	value, err := reader.Read(readCtx, ref.Key, ref.Field)
	if canceled := ctx.Err(); canceled != nil {
		return "", canceled
	}
	if err != nil {
		switch {
		case errors.Is(err, ErrReaderNotFound):
			return "", ErrNotFound
		case errors.Is(err, ErrReaderUnavailable), readCtx.Err() != nil:
			return "", ErrUnavailable
		}
		return "", ErrRead
	}
	switch {
	case value == "":
		return "", ErrEmptyValue
	case len(value) > MaxValueBytes:
		return "", ErrTooLarge
	case !mask.Maskable(value):
		if strings.Contains(value, "\x00") {
			return "", ErrNulByte
		}
		if strings.ContainsAny(value, "\r\n") {
			return "", ErrMultiLine
		}
		return "", ErrTooShort
	}
	return value, nil
}
