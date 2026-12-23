package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

const graph = `{"ImportPath":"m/a","Dir":"/r/a","Module":{"Dir":"/r"}}
{"ImportPath":"m/b","Dir":"/r/b","Imports":["m/a"],"Module":{"Dir":"/r"}}
{"ImportPath":"m/c","Dir":"/r/c","XTestImports":["m/b"],"Module":{"Dir":"/r"}}
{"ImportPath":"m/d","Dir":"/r/d","TestImports":["m/x"],"Module":{"Dir":"/r"}}
`

func affectedBy(t *testing.T, changed, packages string) (int, string) {
	t.Helper()
	dir := testlib.WriteTree(t, map[string]string{"changed": changed})
	var out, errOut bytes.Buffer
	code := run([]string{filepath.Join(dir, "changed")}, strings.NewReader(packages), &out, &errOut)
	return code, out.String()
}

func TestAChangeAffectsItsPackageAndWhoeverImportsIt(t *testing.T) {
	const all = "m/a\nm/b\nm/c\nm/d\n"
	for changed, want := range map[string]string{
		"a/a.go\n":              "m/a\nm/b\nm/c\n",
		"b/queries/q.sql\n":     "m/b\nm/c\n",
		"d/d_test.go\n":         "m/d\n",
		"":                      "",
		"go.mod\n":              all,
		"Makefile\n":            all,
		"b/migrations/1.sql\n":  all,
		"internal/testlib/x.go": all,
		"scripts/ci/x.sh\n":     all,
		"quality/rules.json\n":  all,
		"docs/x.md\n":           all,
		"d/d.go\ndocs/x.md\n":   all,
	} {
		if code, out := affectedBy(t, changed, graph); code != 0 || out != want {
			t.Errorf("%q: exit %d, %q, want %q", changed, code, out, want)
		}
	}
}

func TestBadInputIsAUsageError(t *testing.T) {
	for _, packages := range []string{"", "{", `{"ImportPath":"m/a"}`} {
		if code, _ := affectedBy(t, "a/a.go", packages); code != 2 {
			t.Errorf("%q: exit %d", packages, code)
		}
	}
	var out bytes.Buffer
	if run(nil, strings.NewReader(""), &out, &out) != 2 || run([]string{filepath.Join(t.TempDir(), "no")}, strings.NewReader(""), &out, &out) != 2 {
		t.Error("a missing argument or file was accepted")
	}
}
