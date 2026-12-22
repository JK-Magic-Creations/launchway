package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func keyOrSums(t *testing.T, body string, mode os.FileMode) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
	return path
}

func macOf(t *testing.T, key, file string) string {
	t.Helper()
	var out, errOut bytes.Buffer
	if code := run(t.Context(), t.Context(), []string{"backup-mac", "-key-file", key, "-file", file}, &out, &errOut, wiring{}); code != 0 {
		t.Fatalf("backup-mac: exit %d, %s", code, errOut.String())
	}
	return strings.TrimSpace(out.String())
}

func TestTheBackupMacChangesWithTheFileAndWithThePassphraseAndNothingElse(t *testing.T) {
	const pass = "a passphrase of the backup, long enough"
	key := keyOrSums(t, pass+"\n", 0o600)
	file := keyOrSums(t, "one\n", 0o600)
	first := macOf(t, key, file)
	if len(first) != 64 || first != macOf(t, key, file) {
		t.Fatalf("the mac is %q and does not repeat", first)
	}
	// The newline a secret store adds is not part of the passphrase.
	if macOf(t, keyOrSums(t, pass, 0o600), file) != first {
		t.Error("a final newline of the passphrase changed the mac")
	}
	if macOf(t, keyOrSums(t, "another passphrase of the same length!!", 0o600), file) == first {
		t.Error("another passphrase made the same mac")
	}
	if macOf(t, key, keyOrSums(t, "two\n", 0o600)) == first {
		t.Error("another file made the same mac")
	}
}

func TestTheBackupMacRefusesAKeyOthersCanReadAnEmptyKeyAndAMissingFile(t *testing.T) {
	file := keyOrSums(t, "one\n", 0o600)
	long := strings.Repeat("x", 32)
	good := keyOrSums(t, long, 0o600)
	for name, args := range map[string][]string{
		"no arguments":       nil,
		"no file":            {"-key-file", good},
		"an extra argument":  {"-key-file", good, "-file", file, "more"},
		"a shared key":       {"-key-file", keyOrSums(t, long, 0o644), "-file", file},
		"a short key":        {"-key-file", keyOrSums(t, long[1:], 0o600), "-file", file},
		"a key of two lines": {"-key-file", keyOrSums(t, long+"\n"+long, 0o600), "-file", file},
		"a key of bytes":     {"-key-file", keyOrSums(t, long+"\x01", 0o600), "-file", file},
		"a key too long":     {"-key-file", keyOrSums(t, strings.Repeat("x", 1001), 0o600), "-file", file},
		"an empty key":       {"-key-file", keyOrSums(t, "\n", 0o600), "-file", file},
		"a file not there":   {"-key-file", good, "-file", file + ".gone"},
		"a key not there":    {"-key-file", file + ".gone", "-file", file},
		"a directory to sum": {"-key-file", good, "-file", t.TempDir()},
	} {
		var out bytes.Buffer
		if code := run(t.Context(), t.Context(), append([]string{"backup-mac"}, args...), &out, io.Discard, wiring{}); code == 0 || out.Len() != 0 {
			t.Errorf("%s: exit %d, printed %q", name, code, out.String())
		}
	}
}
