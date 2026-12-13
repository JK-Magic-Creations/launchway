package judging

import (
	"slices"
	"testing"
)

// A change of what the tools are made from is named pin by pin: a version of the Makefile, a package of a lock, a
// requirement of go.mod, a line of a pins file; any other file by its name.
func TestPinChangesNameEachPin(t *testing.T) {
	for name, c := range map[string]struct {
		path, before, after string
		want                []string
	}{
		"a Makefile version": {"Makefile", "GOLANGCI_LINT_VERSION := v2.15.0\nX := 1\nSQLC_VERSION ?= v1\n",
			"GOLANGCI_LINT_VERSION := v2.16.0\nX := 2\nSQLC_VERSION ?= v1\nNEW_VERSION := v3\n",
			[]string{"Makefile: GOLANGCI_LINT_VERSION v2.15.0 -> v2.16.0", "Makefile: NEW_VERSION (none) -> v3"}},
		"a web lock": {"web/package-lock.json",
			`{"packages": {"": {"version": "1"}, "node_modules/a": {"version": "1.0.0"}, "node_modules/b": {"version": "2.0.0"}}}`,
			`{"packages": {"": {"version": "1"}, "node_modules/a": {"version": "1.1.0"}, "node_modules/c": {"version": "3.0.0"}}}`,
			[]string{"web/package-lock.json: a 1.0.0 -> 1.1.0", "web/package-lock.json: b 2.0.0 -> (none)", "web/package-lock.json: c (none) -> 3.0.0"}},
		"a lock that is not JSON": {"web/package-lock.json", "{", "{}", []string{"web/package-lock.json: changed (it cannot be read as a lock)"}},
		"go.mod": {"go.mod", "module m\n\nrequire (\n\tgopkg.in/yaml.v3 v3.0.1\n\tgolang.org/x/mod v0.20.0\n)\n",
			"module m\n\nrequire (\n\tgopkg.in/yaml.v3 v3.0.1\n\tgolang.org/x/mod v0.21.0 // indirect\n)\n",
			[]string{"go.mod: golang.org/x/mod v0.20.0 -> v0.21.0"}},
		"a pins file": {"tools/toolchain.pins", "# c\ngo1.27.5 linux/amd64 a b\n", "# c\ngo1.27.6 linux/amd64 c d\n",
			[]string{"tools/toolchain.pins: -go1.27.5 linux/amd64 a b", "tools/toolchain.pins: +go1.27.6 linux/amd64 c d"}},
		"another file": {"scripts/web/install.sh", "a\n", "b\n", []string{"scripts/web/install.sh: changed"}},
	} {
		if got := pinChanges(c.path, []byte(c.before), []byte(c.after)); !slices.Equal(got, c.want) {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
}
