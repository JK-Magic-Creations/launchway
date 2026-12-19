// Package secrets resolves secret references at the moment of use on a Station. A failure reaches the caller as one of a few typed
// causes that carry no text from the store, so a reader's message, which may hold a value or a path, can never leak.
package secrets

import (
	"context"
	"errors"
	"maps"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/station/mask"
)

// MaxValueBytes is the largest value the Station accepts from a store. A larger answer is refused before it is masked.
const MaxValueBytes = 64 << 10

// ReadTimeout is how long one read may take before the store counts as unavailable.
const ReadTimeout = 10 * time.Second

// Ref names one secret: the Station's store, the key in it and, for a store that keeps several values under a key, the field.
type Ref struct {
	Store, Key, Field string
}

// cause is an error of a fixed text that belongs to a class. It never holds text from a store.
type cause struct {
	text  string
	class error
}

func (c *cause) Error() string        { return c.text }
func (c *cause) Is(target error) bool { return c.class != nil && target == c.class }

var (
	// ErrRefused is the class of every refusal that comes from the Station's own rules, before or after the store is asked.
	ErrRefused = errors.New("secrets: refused")
	// ErrNotFound means the store answered and has no such secret. The step fails; asking again will not help.
	ErrNotFound = errors.New("secrets: the store has no such secret")
	// ErrUnavailable means the store could not be reached or did not answer in time. Asking again later may help.
	ErrUnavailable = errors.New("secrets: the store is not available")
	// ErrRead means the reader failed in a way it did not classify. Its error may contain sensitive text and is not returned.
	ErrRead = errors.New("secrets: the store could not read the secret")

	// ErrInvalidReference means the store or key is empty.
	ErrInvalidReference error = &cause{"secrets: a reference needs a store and key", ErrRefused}
	// ErrUnknownStore means no reader is configured for the named store.
	ErrUnknownStore error = &cause{"secrets: the store is not configured on this Station", ErrRefused}
	// ErrEmptyValue means the store returned an empty value.
	ErrEmptyValue error = &cause{"secrets: the secret is empty", ErrRefused}
	// ErrTooLarge means the value is over MaxValueBytes.
	ErrTooLarge error = &cause{"secrets: the secret is larger than the Station accepts", ErrRefused}
	// ErrUnmaskableValue means the value cannot be hidden by the Station's masker.
	ErrUnmaskableValue error = &cause{"secrets: the secret cannot be masked", ErrRefused}

	// ErrReaderNotFound is what a reader wraps to say the store has no such secret. Resolve turns it into ErrNotFound.
	ErrReaderNotFound = errors.New("secrets: not found")
	// ErrReaderUnavailable is what a reader wraps to say the store could not be reached. Resolve turns it into ErrUnavailable.
	ErrReaderUnavailable = errors.New("secrets: unavailable")
)

// Reader reads one value from a store. It honors ctx and receives the key and optional field unchanged. It wraps ErrReaderNotFound or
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
func (r *Resolver) Resolve(ctx context.Context, ref Ref) (string, error) {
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
		return "", ErrUnmaskableValue
	}
	return value, nil
}
