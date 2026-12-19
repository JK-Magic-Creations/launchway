package secrets

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFileReaderReadsOneLineAndNothingOutside(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside")
	for p, body := range map[string]string{outside: "test-only-not-a-secret", filepath.Join(dir, "deploy"): "test-only-not-a-secret\n", filepath.Join(dir, "crlf"): "test-only-not-a-secret\r\n"} {
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(outside, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	r := FileReader{Dir: dir}
	ctx := t.Context()
	for _, name := range []string{"deploy", "crlf"} {
		if v, err := r.Read(ctx, name, ""); err != nil || v != "test-only-not-a-secret" {
			t.Fatalf("%s: one trailing line break is removed: %q, %v", name, v, err)
		}
	}
	// Every way out, and a file that is not there, gives the same answer, so it does not say what exists.
	for _, name := range []string{"../outside", outside, "link", "missing", "sub/../../outside"} {
		if _, err := r.Read(ctx, name, ""); !errors.Is(err, ErrReaderNotFound) {
			t.Fatalf("%q must read as not found, got %v", name, err)
		}
	}
	if _, err := r.Read(ctx, "deploy", "field"); !errors.Is(err, ErrReaderNotFound) {
		t.Fatalf("a file has no field: %v", err)
	}
	if _, err := (FileReader{Dir: filepath.Join(dir, "none")}).Read(ctx, "deploy", ""); !errors.Is(err, ErrReaderUnavailable) {
		t.Fatalf("a missing directory is an unavailable store, got %v", err)
	}
}

func TestFileReaderStopsAtTheValueBound(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "big"), []byte(strings.Repeat("a", 4*MaxValueBytes)), 0o600); err != nil {
		t.Fatal(err)
	}
	v, err := FileReader{Dir: dir}.Read(t.Context(), "big", "")
	if err != nil || len(v) != MaxValueBytes+1 {
		t.Fatalf("the reader stops one byte past the bound: %d bytes, %v", len(v), err)
	}
	layer := NewLayer(map[string]Reader{"f": FileReader{Dir: dir}}, wideCeiling(t))
	if _, err := layer.Resolve(t.Context(), gitRequest("f", "big", "h.example.invalid", "", "h.example.invalid")); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("the layer refuses it as too large: %v", err)
	}
}

func TestFileReaderHonorsACanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := (FileReader{Dir: t.TempDir()}).Read(ctx, "x", ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("a canceled read says so: %v", err)
	}
}

func TestInlineReaderGivesOnlyWhatItHolds(t *testing.T) {
	r := InlineReader{Values: map[string]string{"deploy": "test-only-not-a-secret"}}
	if v, err := r.Read(t.Context(), "deploy", ""); err != nil || v != "test-only-not-a-secret" {
		t.Fatalf("the value given is returned: %q, %v", v, err)
	}
	for _, k := range [][2]string{{"other", ""}, {"deploy", "field"}} {
		if _, err := r.Read(t.Context(), k[0], k[1]); !errors.Is(err, ErrReaderNotFound) {
			t.Fatalf("%v is not found: %v", k, err)
		}
	}
}
