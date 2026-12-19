package secrets

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/jk-magic-creations/launchway-kernel/kernel/keys"
	"github.com/jk-magic-creations/launchway-kernel/station/mask"
)

type ctxKey struct{}

type fakeReader func(context.Context, string, string) (string, error)

func (f fakeReader) Read(ctx context.Context, key, field string) (string, error) {
	return f(ctx, key, field)
}

func TestResolveDispatchesExactReference(t *testing.T) {
	for _, field := range []string{"", " Field/Name "} {
		ctx := context.WithValue(t.Context(), ctxKey{}, "mine")
		ref := keys.SecretRef{Store: "local", Key: " apps/example/Name ", Field: field}
		value := strings.Repeat("界", mask.MinMask)
		r := New(map[string]Reader{
			"other": fakeReader(func(context.Context, string, string) (string, error) {
				t.Fatal("read from the wrong store")
				return "", nil
			}),
			ref.Store: fakeReader(func(readCtx context.Context, key, field string) (string, error) {
				if readCtx.Value(ctxKey{}) != "mine" || key != ref.Key || field != ref.Field {
					t.Fatal("read did not receive the caller's context, key and field")
				}
				return value, nil
			}),
		})
		got, err := r.Resolve(ctx, ref)
		if err != nil || got != value || mustMask(t, got).Mask(got) != "***" {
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
		ref  keys.SecretRef
		want error
	}{
		{keys.SecretRef{Key: "name"}, ErrInvalidReference},
		{keys.SecretRef{Store: "local"}, ErrInvalidReference},
		{keys.SecretRef{Store: "Local", Key: "name"}, ErrUnknownStore},
		{keys.SecretRef{Store: " local ", Key: "name"}, ErrUnknownStore},
	} {
		if got, err := r.Resolve(t.Context(), tc.ref); got != "" || !errors.Is(err, tc.want) {
			t.Errorf("expected no value and %v, got error %v", tc.want, err)
		}
	}
}

func TestResolveRefusesEmptyAndUnmaskableValues(t *testing.T) {
	ref := keys.SecretRef{Store: "local", Key: "name"}
	for _, tc := range []struct {
		name, value string
		want        error
	}{
		{"empty", "", ErrEmptyValue},
		{"too few runes even with enough bytes", strings.Repeat("界", mask.MinMask-1), ErrTooShort},
		{"NUL byte", "test-only\x00not-a-secret", ErrNulByte},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := New(map[string]Reader{"local": fakeReader(func(context.Context, string, string) (string, error) {
				return tc.value, nil
			})})
			if got, err := r.Resolve(t.Context(), ref); got != "" || !errors.Is(err, tc.want) {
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
	ref := keys.SecretRef{Store: "local", Key: sensitive, Field: sensitive}
	got, err := r.Resolve(t.Context(), ref)
	if got != "" || !errors.Is(err, ErrRead) {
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
		got, err := r.Resolve(ctx, keys.SecretRef{Store: "local", Key: "name"})
		cancel()
		if got != "" || !errors.Is(err, context.Canceled) {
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
	ref := keys.SecretRef{Store: "local", Key: "name"}
	if got, err := r.Resolve(t.Context(), ref); got != current || err != nil {
		t.Fatalf("first read did not return the current value, got error %v", err)
	}
	current = "test-only-second-value"
	if got, err := r.Resolve(t.Context(), ref); got != current || err != nil || reads != 2 {
		t.Fatalf("second resolution did not read the current value (reads: %d, error: %v)", reads, err)
	}
}

func readerOf(value string, err error) map[string]Reader {
	return map[string]Reader{"local": fakeReader(func(context.Context, string, string) (string, error) { return value, err })}
}

func TestANotFoundAndAnUnavailableStoreAreTwoCauses(t *testing.T) {
	ref := keys.SecretRef{Store: "local", Key: "name"}
	for _, tc := range []struct {
		name string
		err  error
		want error
		not  error
	}{
		{"not found", fmt.Errorf("x: %w", ErrReaderNotFound), ErrNotFound, ErrUnavailable},
		{"unavailable", fmt.Errorf("x: %w", ErrReaderUnavailable), ErrUnavailable, ErrNotFound},
		{"unclassified", errors.New("boom"), ErrRead, ErrNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := New(readerOf("", tc.err)).Resolve(t.Context(), ref)
			if !errors.Is(err, tc.want) || errors.Is(err, tc.not) || errors.Is(err, ErrRefused) {
				t.Fatalf("expected %v alone, got %v", tc.want, err)
			}
		})
	}
	_, err := New(readerOf("", nil)).Resolve(t.Context(), ref)
	if !errors.Is(err, ErrRefused) || errors.Is(err, ErrNotFound) {
		t.Fatalf("a refusal must be its own class, got %v", err)
	}
}

func TestAReaderErrorsTextNeverReachesTheCaller(t *testing.T) {
	const sensitive = "test-only-not-a-secret"
	sentinels := []error{ErrNotFound, ErrUnavailable, ErrRead}
	for _, tc := range []struct{ base, want error }{
		{ErrReaderNotFound, ErrNotFound},
		{ErrReaderUnavailable, ErrUnavailable},
		{errors.New("plain"), ErrRead},
	} {
		_, err := New(readerOf("", fmt.Errorf("%s %w", sensitive, tc.base))).Resolve(t.Context(), keys.SecretRef{Store: "local", Key: "k"})
		if !errors.Is(err, tc.want) || !slices.Contains(sentinels, err) {
			t.Fatal("the caller did not get exactly the fixed cause for the reader's failure")
		}
	}
}

func TestAValueOver64KiBIsRefused(t *testing.T) {
	ref := keys.SecretRef{Store: "local", Key: "k"}
	if _, err := New(readerOf(strings.Repeat("a", MaxValueBytes), nil)).Resolve(t.Context(), ref); err != nil {
		t.Fatalf("a value of exactly the limit must pass, got %v", err)
	}
	_, err := New(readerOf(strings.Repeat("a", MaxValueBytes+1), nil)).Resolve(t.Context(), ref)
	if !errors.Is(err, ErrTooLarge) || !errors.Is(err, ErrRefused) {
		t.Fatalf("expected ErrTooLarge, got %v", err)
	}
}

func TestASlowReaderIsCutAtItsDeadline(t *testing.T) {
	r := New(map[string]Reader{"local": fakeReader(func(ctx context.Context, _, _ string) (string, error) {
		<-ctx.Done()
		return "", ctx.Err()
	})})
	r.timeout = 20 * time.Millisecond
	_, err := r.Resolve(t.Context(), keys.SecretRef{Store: "local", Key: "k"})
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable, got %v", err)
	}
	if ReadTimeout != 10*time.Second {
		t.Fatalf("the default deadline is 10 s, got %v", ReadTimeout)
	}
}

func TestTheResolverAndTheMaskerAgreeOnWhatCanBeMasked(t *testing.T) {
	for _, v := range []string{"abc", "abcd", "界界界界", "界界界", "a\nbcdef", "a\rbcdef", "ab\x00cdef", "a\nb\nc\nd", "line-one\r\nline-two\nline-three", strings.Repeat("x", 100)} {
		_, err := New(readerOf(v, nil)).Resolve(t.Context(), keys.SecretRef{Store: "local", Key: "k"})
		if (err == nil) != mask.Maskable(v) {
			t.Fatalf("the resolver and the masker disagree on %q", v)
		}
		if !mask.Maskable(v) {
			continue
		}
		var buf bytes.Buffer
		w := mustMask(t, v).Writer(&buf)
		for i := range len(v) { // a program's output reaches the writer in pieces, so a value is written a byte at a time
			if _, err := w.Write([]byte{v[i]}); err != nil {
				t.Fatal("the masking writer failed")
			}
		}
		if w.Flush() != nil {
			t.Fatal("the masking writer failed")
		}
		out := buf.String()
		lines := strings.FieldsFunc(v, func(r rune) bool { return r == '\r' || r == '\n' })
		hidden := out == "***" || (len(lines) > 1 && !strings.Contains(out, v))
		for _, line := range lines {
			if line = strings.TrimSpace(line); utf8.RuneCountInString(line) >= mask.MinMask && strings.Contains(out, line) {
				hidden = false
			}
		}
		if !hidden {
			t.Fatalf("the resolver took %q and a step's writer does not hide it: %q", v, out)
		}
	}
}

func mustMask(t *testing.T, values ...string) *mask.Masker {
	t.Helper()
	m, err := mask.New(values...)
	if err != nil {
		t.Fatal(err)
	}
	return m
}
