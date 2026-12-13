package store

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

func digest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func TestVerifyingChecksSizeAndDigestAtTheEnd(t *testing.T) {
	const body = "hello, blob"
	for name, tc := range map[string]struct {
		body   io.Reader
		size   int64
		digest string
		want   error
	}{
		"exact":             {strings.NewReader(body), int64(len(body)), digest(body), nil},
		"empty":             {strings.NewReader(""), 0, digest(""), nil},
		"one byte at once":  {iotest.OneByteReader(strings.NewReader(body)), int64(len(body)), digest(body), nil},
		"a short body":      {strings.NewReader(body[:5]), int64(len(body)), digest(body), ErrSizeMismatch},
		"a long body":       {strings.NewReader(body + "x"), int64(len(body)), digest(body), ErrSizeMismatch},
		"a wrong digest":    {strings.NewReader(body), int64(len(body)), digest("other"), ErrDigestMismatch},
		"an empty but long": {strings.NewReader("x"), 0, digest(""), ErrSizeMismatch},
	} {
		_, err := io.Copy(io.Discard, Verifying(tc.body, tc.size, tc.digest))
		if !errors.Is(err, tc.want) || (tc.want == nil && err != nil) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
}

// A reader that stops at the declared length, as an HTTP transport does, still finds a body that is longer.
func TestVerifyingFindsALongBodyWhenTheReaderStopsAtTheDeclaredLength(t *testing.T) {
	v := Verifying(strings.NewReader("0123456789"), 4, digest("0123"))
	n, err := v.Read(make([]byte, 4))
	if n != 4 || !errors.Is(err, ErrSizeMismatch) {
		t.Errorf("reading the declared length of a longer body: %v", err)
	}
}

func TestValidateKey(t *testing.T) {
	for _, k := range []string{"a", "artifacts/run-1/step_2/out.tar.gz", "0", "a.b", "x/.hidden", strings.Repeat("a", MaxKeyLen)} {
		if err := ValidateKey(k); err != nil {
			t.Errorf("ValidateKey(%q): %v", k, err)
		}
	}
	for _, k := range []string{"", "../x", "a/../b", "a..b", "..", "/x", "x/", "a//b", "./a", "a/./b", ".",
		"A", "a b", "a\x00b", "a\\b", "a~b", "a:b", "é", "a\nb", strings.Repeat("a", MaxKeyLen+1)} {
		if err := ValidateKey(k); err == nil {
			t.Errorf("ValidateKey(%q) accepted a bad key", k)
		}
	}
}

func TestCheckParts(t *testing.T) {
	for _, parts := range [][]Part{nil, {{Number: 0, ETag: "e"}}, {{Number: 10001, ETag: "e"}}, {{Number: 2, ETag: "e"}, {Number: 1, ETag: "e"}},
		{{Number: 1, ETag: "e"}, {Number: 1, ETag: "e"}}, {{Number: 1}}} {
		if err := CheckParts(parts); err == nil {
			t.Errorf("CheckParts(%v) accepted", parts)
		}
	}
	if err := CheckParts([]Part{{Number: 1, ETag: "a"}, {Number: 3, ETag: "b"}, {Number: 10000, ETag: "c"}}); err != nil {
		t.Error(err)
	}
}

func TestCheckDeclared(t *testing.T) {
	for _, tc := range []struct {
		size   int64
		digest string
		ok     bool
	}{{0, digest(""), true}, {-1, digest(""), false}, {1, "abc", false}, {1, strings.ToUpper(digest("x")), false}, {1, strings.Repeat("g", 64), false}} {
		if err := CheckDeclared(tc.size, tc.digest); (err == nil) != tc.ok {
			t.Errorf("CheckDeclared(%d, %q): %v", tc.size, tc.digest, err)
		}
	}
}
