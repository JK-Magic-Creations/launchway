package archtest

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

// The gates run in places where only the directory the environment names is writable (the judge's sandbox gives a run its own temporary
// directory and nothing else), so a script or a test never names /tmp or /var/tmp: it asks the environment (TMPDIR, t.TempDir, mktemp).
var (
	fixedTempInScript = regexp.MustCompile(`(^|[\s='"(:-])/(var/)?tmp(/|\b)`)
	fixedTempInTest   = regexp.MustCompile("[\"`]/(var/)?tmp(/|\\b)")
)

func fixedTempFindings(rel, text string) []string {
	var out []string
	for i, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "//") {
			continue
		}
		bad := false
		if strings.HasSuffix(rel, ".go") {
			bad = fixedTempInTest.MatchString(line)
		} else {
			// a script of any kind (shell, .mjs, one with no extension); the sandbox's own mount points are the one place the name is needed
			bad = fixedTempInScript.MatchString(line) && !strings.Contains(line, "--tmpfs")
		}
		if bad {
			out = append(out, fmt.Sprintf("%s:%d: a fixed temporary directory is named; use TMPDIR, t.TempDir or mktemp: %s", rel, i+1, trimmed))
		}
	}
	return out
}

func TestNoScriptOrTestNamesAFixedTemporaryDirectory(t *testing.T) {
	root := testlib.Root(t)
	files, err := trackedFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, rel := range files {
		if !judgedForFixedTemp(rel) {
			continue
		}
		data, err := os.ReadFile(filepath.Clean(filepath.Join(root, filepath.FromSlash(rel))))
		if errors.Is(err, fs.ErrNotExist) {
			// The judge's verdict tree lists every file of the change but holds the base's version of the protected ones, so a file the
			// change adds under a protected directory is listed and not there; it is judged where the change's own gates run it.
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if isBinaryText(data) {
			continue
		}
		out = append(out, fixedTempFindings(rel, string(data))...)
	}
	if len(out) > 0 {
		t.Fatal(strings.Join(out, "\n"))
	}
}

func TestFixedTemporaryDirectoryRuleRefusesEachForm(t *testing.T) {
	for name, c := range map[string][2]string{
		"a Go test with /var/tmp":  {"tools/x/x_test.go", `d, _ := os.MkdirTemp("/var/tmp", "x")`},
		"a Go test with /tmp":      {"tools/x/x_test.go", `p := "/tmp/work"`},
		"a script with /var/tmp":   {"scripts/x.sh", `cache="${HOME:-/var/tmp}/.cache"`},
		"a script with /tmp":       {"scripts/x.sh", `out=/tmp/judge.out`},
		"a script writing to /tmp": {"scripts/x.sh", `echo x > /tmp/y`},
	} {
		t.Run(name, func(t *testing.T) {
			if len(fixedTempFindings(c[0], c[1])) == 0 {
				t.Fatalf("accepted: %s", c[1])
			}
		})
	}
	for _, ok := range []string{`bwrap --tmpfs /tmp --tmpfs "${HOME:-/tmp}"`, `# a comment about /tmp`} {
		if f := fixedTempFindings("scripts/x.sh", ok); len(f) != 0 {
			t.Fatalf("refused %q", ok)
		}
	}
}

// judgedForFixedTemp says whether a tracked path is read: everything under scripts/ and tools/ but the check's own file and test data.
// What is binary is passed over by its content (see isBinaryText), never by its name.
func judgedForFixedTemp(rel string) bool {
	if !strings.HasPrefix(rel, "scripts/") && !strings.HasPrefix(rel, "tools/") {
		return false
	}
	return !strings.Contains(rel, "testdata/") && !strings.HasSuffix(rel, "nofixedtmp_test.go")
}

// isBinaryText says whether a file's content is not text: a NUL byte in its first 8 KiB.
func isBinaryText(data []byte) bool {
	return bytes.IndexByte(data[:min(len(data), 8192)], 0) >= 0
}
