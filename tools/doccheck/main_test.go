package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func docDir(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.md"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestRunPassesGoodLinks(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{docDir(t, "# A\n\n[a](#a)\n")}, &out, &errOut); code != 0 {
		t.Fatalf("code %d: %s", code, errOut.String())
	}
}

func TestRunRefusesBrokenLinks(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{docDir(t, "[a](missing.md)\n")}, &out, &errOut); code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
}

func TestRunRefusesAQuotedNameThatIsNotThere(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{docDir(t, "---\nstatus: exists\n---\n\n`MadeUpNameGone`\n")}, &out, &errOut); code != 1 {
		t.Fatalf("code %d, want 1: %s", code, errOut.String())
	}
}

func TestRunRefusesBadUsage(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run(nil, &out, &errOut); code != 2 {
		t.Fatalf("code %d, want 2", code)
	}
	if code := run([]string{filepath.Join(t.TempDir(), "missing")}, &out, &errOut); code != 2 {
		t.Fatalf("code %d, want 2", code)
	}
}
