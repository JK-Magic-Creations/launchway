package verdict_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/tools/judge/export"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/verdict"
)

func TestParseProtected(t *testing.T) {
	good := "{\n  \"x\": 1,\n  \"protected\": [\n    \"Makefile\",\n    \"scripts/\",\n    \".gitignore\"\n  ],\n  \"y\": 2\n}\n"
	got, err := verdict.ParseProtected([]byte(good))
	if err != nil || !slices.Equal(got, []string{"Makefile", "scripts/", ".gitignore"}) {
		t.Fatalf("got %q, %v", got, err)
	}
	last := "{\n  \"protected\": [\n    \"Makefile\"\n  ]\n}\n"
	if got, err := verdict.ParseProtected([]byte(last)); err != nil || !slices.Equal(got, []string{"Makefile"}) {
		t.Fatalf("a list that is the last key: %q, %v", got, err)
	}
	cases := map[string]struct {
		text string
		want error
	}{
		"no list":                {"{\n  \"coverage_floor\": 80\n}\n", verdict.ErrNoProtected},
		"an empty list":          {"{\n  \"protected\": [\n  ]\n}\n", verdict.ErrNoProtected},
		"two paths on a line":    {"{\n  \"protected\": [\n    \"Makefile\",\n    \"scripts/\", \"quality/\",\n    \".gitignore\"\n  ]\n}\n", verdict.ErrProtectedLine},
		"a tab for the indent":   {"{\n  \"protected\": [\n    \"Makefile\",\n\t\"scripts/\",\n    \".gitignore\"\n  ]\n}\n", verdict.ErrProtectedLine},
		"more after the bracket": {"{\n  \"protected\": [\n    \"Makefile\"\n  ]}\n", verdict.ErrProtectedEnd},
		"a list that never ends": {"{\n  \"protected\": [\n    \"Makefile\",\n    \"scripts/\"\n", verdict.ErrProtectedEnd},
		"a quote in a path":      {"{\n  \"protected\": [\n    \"a\\\"b\"\n  ]\n}\n", verdict.ErrProtectedLine},
	}
	for name, c := range cases {
		if _, err := verdict.ParseProtected([]byte(c.text)); !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", name, err, c.want)
		}
	}
}

func TestIsProtected(t *testing.T) {
	list := []string{"Makefile", "scripts/", "kernel/clock/clock_test.go"}
	for path, want := range map[string]bool{
		"Makefile": true, "scripts/a.sh": true, "scripts/ci/x": true, "kernel/clock/clock_test.go": true,
		"Makefile.old": false, "scriptsx/a": false, "kernel/clock/clock.go": false, "sub/Makefile": false,
	} {
		if verdict.IsProtected(list, path) != want {
			t.Errorf("%s: want %v", path, want)
		}
	}
}

func entry(mode, object, path string) export.Entry {
	return export.Entry{Mode: mode, Type: "blob", Object: object, Path: path}
}

// TestChanged: content, mode, addition, removal and renames into or out of the set are all changes; other paths are not.
func TestChanged(t *testing.T) {
	list := []string{"scripts/", "Makefile"}
	base := []export.Entry{entry("100644", "a1", "scripts/a.sh"), entry("100644", "b1", "scripts/b.sh"), entry("100644", "m1", "Makefile"),
		entry("100644", "r1", "app.txt"), entry("100644", "o1", "scripts/out.sh")}
	head := []export.Entry{entry("100755", "a1", "scripts/a.sh"), entry("100644", "b2", "scripts/b.sh"), entry("100644", "m1", "Makefile"),
		entry("100644", "r2", "app.txt"), entry("100644", "o1", "moved.sh"), entry("100644", "n1", "scripts/new.sh")}
	got := verdict.Changed(base, head, list)
	want := []string{"scripts/a.sh", "scripts/b.sh", "scripts/new.sh", "scripts/out.sh"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	if got := verdict.Changed(base, base, list); len(got) != 0 {
		t.Fatalf("an unchanged tree: %q", got)
	}
}

func TestModFindings(t *testing.T) {
	mod := "module m\n\ngo 1.27.5\n\nrequire a v1.0.0\n"
	sum := "a v1.0.0 h1:aaaa=\n"
	cases := map[string]struct {
		mod, sum string
		want     []string
	}{
		"nothing":               {mod, sum, nil},
		"a lower go line":       {"module m\n\ngo 1.21.0\n\nrequire a v1.0.0\n", sum, []string{"go.mod (go, toolchain or tool lines)", "go.mod (a line of the base was edited or removed)"}},
		"a toolchain line":      {mod + "toolchain go1.28.0\n", sum, []string{"go.mod (go, toolchain or tool lines)"}},
		"a tool block":          {mod + "tool (\n\tx\n)\n", sum, []string{"go.mod (go, toolchain or tool lines)"}},
		"an added requirement":  {mod + "require b v1.0.0\n", sum, nil},
		"an edited sum line":    {mod, "a v1.0.0 h1:bbbb=\n", []string{"go.sum (a line of the base was edited or removed)"}},
		"an added sum line":     {mod, sum + "b v1.0.0 h1:cccc=\n", nil},
		"a removed requirement": {"module m\n\ngo 1.27.5\n", sum, []string{"go.mod (a line of the base was edited or removed)"}},
	}
	for name, c := range cases {
		got := verdict.ModFindings([]byte(mod), []byte(c.mod), []byte(sum), []byte(c.sum))
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
}

func TestRefusedInputs(t *testing.T) {
	mod := []byte("module m\n\ngo 1.27.5\n")
	cases := []struct {
		entry   export.Entry
		mod     string
		mention string
	}{
		{entry(export.Symlink, "x", "link"), "", "a symlink or submodule: link"},
		{entry(export.Submodule, "x", "sub"), "", "a symlink or submodule: sub"},
		{entry("100644", "x", "GNUmakefile"), "", "another makefile: GNUmakefile"},
		{entry("100644", "x", "sub/makefile"), "", "another makefile: sub/makefile"},
		{entry("100644", "x", "a/Makefile.in"), "", "another makefile"},
		{entry("100644", "x", ".gitleaksignore"), "", "a dot-file or dot-directory that no protected path names: .gitleaksignore"},
		{entry("100644", "x", ".golangci.yaml"), "", "a dot-file or dot-directory"},
		{entry("100644", "x", "kernel/.shellcheckrc"), "", "a dot-file or dot-directory"},
		{entry("100644", "x", ".envrc"), "", "a dot-file or dot-directory"},
		{entry("100644", "x", "go.work.sum"), "", "a configuration file a tool would discover"},
		{entry("100644", "x", "go.work"), "", "a configuration file a tool would discover"},
		{entry("100644", "x", "kernel/staticcheck.conf"), "", "a configuration file a tool would discover"},
		{entry("100644", "x", "gitleaks.toml"), "", "a configuration file a tool would discover"},
		{entry("100644", "x", "sub/go.mod"), "", "a nested module: sub/go.mod"},
		{entry("100644", "x", "sub/go.sum"), "", "a nested module"},
		{entry("100644", "x", "web/node_modules/a.js"), "", "a directory the gates skip by name"},
		{entry("100644", "x", "kernel/vendor/a.go"), "", "a directory the gates skip by name"},
		{entry("100644", "x", "third_party/a.go"), "", "a directory the gates skip by name"},
		{entry("100644", "x", "kernel/bin/a.go"), "", "a directory the gates skip by name"},
		{entry("100644", "x", "app.go"), "module m\n\ngo 1.27.5\n\nreplace a => ./a\n", "go.mod has a replace directive"},
		{entry("100644", "x", "app.go"), "module m\n\ngo 1.27.5\n\nreplace (\n\ta => ./a\n)\n", "go.mod has a replace directive"},
		{entry("100644", "x", "app.go"), "module m\n\nexclude a v1.0.0\n", "go.mod has a exclude directive"},
		{entry("100644", "x", "app.go"), "module m\n\nretract v1.0.0\n", "go.mod has a retract directive"},
		{entry("100644", "x", "app.go"), "module m\n\ngodebug x=1\n", "go.mod has a godebug directive"},
		{entry("100644", "x", "app.go"), "module m\n\ngo 1.27.5\n\nignore ./hidden\n", "go.mod has a ignore directive"},
		{entry("100644", "x", "app.go"), "module m\n\nignore (\n\t./hidden\n)\n", "go.mod has a ignore directive"},
		{entry("100644", "x", "app.go"), "module m\n\ngo 1.27.5\n\nlater x\n", "go.mod does not parse"},
	}
	for _, c := range cases {
		m := mod
		if c.mod != "" {
			m = []byte(c.mod)
		}
		got := verdict.Refused([]export.Entry{entry("100644", "a", "README.md"), c.entry}, m)
		if got == "" || !contains(got, c.mention) {
			t.Errorf("%s: got %q, want %q", c.entry.Path, got, c.mention)
		}
	}
	if got := verdict.Refused([]export.Entry{entry("100755", "a", "kernel/a.go"), entry("100644", "b", "docs/a.md")}, mod); got != "" {
		t.Errorf("a plain tree was refused: %s", got)
	}
	allowed := "module m\n\ngo 1.27.5\n\ntoolchain go1.27.5\n\nrequire (\n\ta v1.0.0 // indirect\n)\n\ntool a/cmd\n"
	if got := verdict.Refused([]export.Entry{entry("100644", "a", "README.md")}, []byte(allowed)); got != "" {
		t.Errorf("a go.mod with only the allowed directives was refused: %s", got)
	}
}

func TestNewlineInAPath(t *testing.T) {
	if !verdict.NewlineInPath([]export.Entry{entry("100644", "a", "odd\nname.txt")}) {
		t.Fatal("a newline was not seen")
	}
	if verdict.NewlineInPath([]export.Entry{entry("100644", "a", "plain.txt")}) {
		t.Fatal("a plain path was refused")
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
