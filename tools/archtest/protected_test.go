package archtest

import (
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/tools/internal/report"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

// requiredProtected is the least the protected set must name: the gate files, the judge's own files and the
// documentation of the gates. The judge (scripts/ci/judge.sh) reads the list from quality/rules.json.
var requiredProtected = []string{
	"Makefile", "scripts/", "tools/", "quality/", ".golangci.yml", ".launchway/", ".gitattributes", ".gitignore",
	"internal/testlib/", "docs/gates.md",
}

var (
	protectedEntry = regexp.MustCompile(`^    "([^",\\]*)",?$`)
	pinCall        = regexp.MustCompile(`testlib\.PinSurface\(`)
)

// extractProtected reads the list the way scripts/ci/judge.sh does: the lines between `  "protected": [` and the
// first line that starts with `  ]`, each of the form `    "path",`.
func extractProtected(raw string) []string {
	var out []string
	in := false
	for _, line := range strings.Split(raw, "\n") {
		switch {
		case line == `  "protected": [`:
			in = true
		case in && strings.HasPrefix(line, "  ]"):
			return out
		case in:
			if m := protectedEntry.FindStringSubmatch(line); m != nil {
				out = append(out, m[1])
			}
		}
	}
	return out
}

// protectedProblems checks the protected set: its form, that the judge reads all of it, that it names the
// required paths and every test file that pins the surface of a home.
func protectedProblems(root, raw string, list []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, p := range list {
		switch {
		case p == "" || strings.HasPrefix(p, "/") || strings.HasPrefix(p, "./") || strings.Contains(p, "..") || strings.ContainsAny(p, "*?[ "):
			out = append(out, fmt.Sprintf("protected path %q is not a plain relative path", p))
		case seen[p]:
			out = append(out, fmt.Sprintf("protected path %q is listed twice", p))
		}
		seen[p] = true
	}
	if got := extractProtected(raw); strings.Join(got, "\n") != strings.Join(list, "\n") {
		out = append(out, "the judge would read a different protected list than the file holds: write one \"path\", per line")
	}
	for _, p := range requiredProtected {
		if !seen[p] {
			out = append(out, "the protected set lacks "+p)
		}
	}
	return append(out, unprotectedPins(root, seen)...)
}

// unprotectedPins lists the test files that pin an exported surface and are not protected.
func unprotectedPins(root string, seen map[string]bool) []string {
	r, err := os.OpenRoot(root)
	if err != nil {
		return []string{"opening the repository: " + report.Text(err)}
	}
	var out []string
	err = fs.WalkDir(r.FS(), ".", func(rel string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (strings.HasPrefix(d.Name(), ".") && rel != "." || d.Name() == "bin") {
			return fs.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(rel, "_test.go") || seen[rel] || underProtectedDir(rel, seen) {
			return nil
		}
		data, readErr := r.ReadFile(rel)
		if readErr != nil {
			return readErr
		}
		if pinCall.Match(data) {
			out = append(out, rel+" pins an exported surface and is not protected")
		}
		return nil
	})
	if err != nil {
		out = append(out, "walking the repository: "+report.Text(err))
	}
	if err := r.Close(); err != nil {
		out = append(out, "closing the repository: "+report.Text(err))
	}
	return out
}

func underProtectedDir(rel string, seen map[string]bool) bool {
	for p := range seen {
		if strings.HasSuffix(p, "/") && strings.HasPrefix(rel, p) {
			return true
		}
	}
	return false
}

func TestProtectedSetHoldsInRepository(t *testing.T) {
	root := testlib.Root(t)
	raw := readRules(t, root)
	for _, p := range protectedProblems(root, raw, repoRuleFile(t).Protected) {
		t.Error(p)
	}
}

const protectedHead = "{\n  \"protected\": [\n"
const protectedTail = "  ]\n}\n"

func protectedBody(paths ...string) string {
	var b strings.Builder
	b.WriteString(protectedHead)
	for i, p := range paths {
		sep := ","
		if i == len(paths)-1 {
			sep = ""
		}
		fmt.Fprintf(&b, "    %q%s\n", p, sep)
	}
	return b.String() + protectedTail
}

func TestProtectedSetRefusesWeakeningForms(t *testing.T) {
	complete := append([]string{}, requiredProtected...)
	pinned := map[string]string{"kernel/x/x_test.go": "package x\n\nimport \"testing\"\n\nfunc TestX(t *testing.T) {\n\ttestlib.PinSurface(t, \"x\")\n}\n"}
	cases := []struct {
		name  string
		paths []string
		raw   func([]string) string
		files map[string]string
		want  string
	}{
		{"a complete set", complete, nil, nil, ""},
		{"a missing required path", complete[1:], nil, nil, "lacks Makefile"},
		{"a glob", append([]string{"scripts/*"}, complete...), nil, nil, "not a plain relative path"},
		{"a parent path", append([]string{"../x"}, complete...), nil, nil, "not a plain relative path"},
		{"a repeat", append([]string{"Makefile"}, complete...), nil, nil, "listed twice"},
		{"a list the judge cannot read", complete, func([]string) string {
			return strings.Replace(protectedBody(complete...), "    \"Makefile\",", "    \"Makefile\" ,", 1)
		}, nil, "different protected list"},
		{"a pin test left out", complete, nil, pinned, "pins an exported surface"},
		{"a pin test inside a protected directory", append([]string{"kernel/x/"}, complete...), nil, pinned, ""},
	}
	for _, c := range cases {
		root := writeTree(t, withFiles(c.files))
		raw := protectedBody(c.paths...)
		if c.raw != nil {
			raw = c.raw(c.paths)
		}
		got := strings.Join(protectedProblems(root, raw, c.paths), "\n")
		if c.want == "" && got != "" || c.want != "" && !strings.Contains(got, c.want) {
			t.Errorf("%s: want %q, got %q", c.name, c.want, got)
		}
	}
}

func withFiles(files map[string]string) map[string]string {
	if files == nil {
		return map[string]string{}
	}
	return files
}

func readRules(t *testing.T, root string) string {
	t.Helper()
	r, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := r.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	data, err := r.ReadFile("quality/rules.json")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
