package secrets

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/station/mask"
)

type fakeReader func(context.Context, string, string) (string, error)

func (f fakeReader) Read(ctx context.Context, key, field string) (string, error) {
	return f(ctx, key, field)
}

func TestResolveDispatchesExactReference(t *testing.T) {
	for _, field := range []string{"", " Field/Name "} {
		ctx := t.Context()
		ref := Ref{Store: "local", Key: " apps/example/Name ", Field: field}
		value := strings.Repeat("界", mask.MinMask)
		r := New(map[string]Reader{
			"other": fakeReader(func(context.Context, string, string) (string, error) {
				t.Fatal("read from the wrong store")
				return "", nil
			}),
			ref.Store: fakeReader(func(readCtx context.Context, key, field string) (string, error) {
				if readCtx != ctx || key != ref.Key || field != ref.Field {
					t.Fatal("read did not receive the exact context, key and field")
				}
				return value, nil
			}),
		})
		got, err := r.Resolve(ctx, ref)
		if err != nil || got != value || mask.New(got).Mask(got) != "***" {
			t.Fatalf("expected a maskable value unchanged, got error %v", err)
		}
	}
}

func TestResolveRefusesInvalidAndUnknownReferences(t *testing.T) {
	r := New(map[string]Reader{"local": fakeReader(func(context.Context, string, string) (string, error) {
		t.Fatal("read for an invalid or unknown reference")
		return "", nil
	})})
	for _, tc := range []struct {
		ref  Ref
		want error
	}{
		{Ref{Key: "name"}, ErrInvalidReference},
		{Ref{Store: "local"}, ErrInvalidReference},
		{Ref{Store: "Local", Key: "name"}, ErrUnknownStore},
		{Ref{Store: " local ", Key: "name"}, ErrUnknownStore},
	} {
		if got, err := r.Resolve(t.Context(), tc.ref); got != "" || err != tc.want {
			t.Errorf("expected no value and %v, got error %v", tc.want, err)
		}
	}
}

func TestResolveRefusesEmptyAndUnmaskableValues(t *testing.T) {
	ref := Ref{Store: "local", Key: "name"}
	for _, tc := range []struct {
		name, value string
		want        error
	}{
		{"empty", "", ErrEmptyValue},
		{"too few runes even with enough bytes", strings.Repeat("界", mask.MinMask-1), ErrUnmaskableValue},
		{"line feed", "test-only\nnot-a-secret", ErrUnmaskableValue},
		{"carriage return", "test-only\rnot-a-secret", ErrUnmaskableValue},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := New(map[string]Reader{"local": fakeReader(func(context.Context, string, string) (string, error) {
				return tc.value, nil
			})})
			if got, err := r.Resolve(t.Context(), ref); got != "" || err != tc.want {
				t.Fatalf("expected no value and %v, got error %v", tc.want, err)
			}
		})
	}
}

func TestResolveDiscardsProviderErrorAndValue(t *testing.T) {
	const sensitive = "test-only-not-a-secret"
	providerErr := fmt.Errorf("provider mentioned %s: %w", sensitive, context.Canceled)
	r := New(map[string]Reader{"local": fakeReader(func(context.Context, string, string) (string, error) {
		return sensitive, providerErr
	})})
	ref := Ref{Store: "local", Key: sensitive, Field: sensitive}
	got, err := r.Resolve(t.Context(), ref)
	if got != "" || err != ErrRead {
		t.Fatal("read failure did not return only the sanitized category")
	}
}

func TestResolveHonorsCancellation(t *testing.T) {
	for _, before := range []bool{true, false} {
		ctx, cancel := context.WithCancel(t.Context())
		r := New(map[string]Reader{"local": fakeReader(func(context.Context, string, string) (string, error) {
			if before {
				t.Fatal("called the reader with an already canceled context")
			}
			cancel()
			return "test-only-not-a-secret", nil
		})})
		if before {
			cancel()
		}
		got, err := r.Resolve(ctx, Ref{Store: "local", Key: "name"})
		cancel()
		if got != "" || err != context.Canceled {
			t.Fatalf("expected cancellation without a value, got error %v", err)
		}
	}
}

func TestResolveReadsCurrentValueEachTime(t *testing.T) {
	current := "test-only-first-value"
	reads := 0
	stores := map[string]Reader{"local": fakeReader(func(context.Context, string, string) (string, error) {
		reads++
		return current, nil
	})}
	r := New(stores)
	delete(stores, "local")
	ref := Ref{Store: "local", Key: "name"}
	if got, err := r.Resolve(t.Context(), ref); got != current || err != nil {
		t.Fatalf("first read did not return the current value, got error %v", err)
	}
	current = "test-only-second-value"
	if got, err := r.Resolve(t.Context(), ref); got != current || err != nil || reads != 2 {
		t.Fatalf("second resolution did not read the current value (reads: %d, error: %v)", reads, err)
	}
}
