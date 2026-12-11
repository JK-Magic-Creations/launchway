package gates

import (
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

// linters the strict configuration must make fire on lintSource.
var lintersThatMustFire = []string{
	"errcheck", "errorlint", "gosec", "revive", "gocyclo", "funlen", "dupl", "misspell", "bodyclose",
	"sqlclosecheck", "unused", "staticcheck", "contextcheck", "noctx", "nilerr", "unconvert", "ineffassign", "govet",
}

func TestLintGateRefusesEachLinter(t *testing.T) {
	needTools(t, "golangci-lint")
	dir := testlib.WriteTree(t, map[string]string{
		"go.mod": goMod,
		"a.go":   strings.Replace(lintSource(), "%s", "rec"+"ieve", 1),
	})
	r := runScript(t, dir, nil, "scripts/quality/lint-go.sh", dir)
	refuses(t, r, "")
	for _, linter := range lintersThatMustFire {
		if !strings.Contains(r.output, "("+linter+")") {
			t.Errorf("linter %s did not fire on its violation:\n%s", linter, r.output)
		}
	}
}

func TestLintGateAcceptsCompliantCode(t *testing.T) {
	needTools(t, "golangci-lint")
	dir := testlib.WriteTree(t, map[string]string{"go.mod": goMod, "a.go": goodSrc})
	accepts(t, runScript(t, dir, nil, "scripts/quality/lint-go.sh", dir))
}

func TestLintGateRefusesAnAbsentTool(t *testing.T) {
	dir := testlib.WriteTree(t, map[string]string{"go.mod": goMod, "a.go": goodSrc})
	refuses(t, runScript(t, dir, []string{"PATH=/nonexistent"}, "scripts/quality/lint-go.sh", dir), "")
}

// The configuration cannot be swapped for another by an environment variable.
func TestLintGateHasNoConfigurationOverride(t *testing.T) {
	needTools(t, "golangci-lint")
	empty := testlib.WriteTree(t, map[string]string{"empty.yml": "version: \"2\"\nlinters:\n  default: none\n  enable: [gocyclo]\n  settings:\n    gocyclo:\n      min-complexity: 1000\n"})
	dir := testlib.WriteTree(t, map[string]string{"go.mod": goMod, "a.go": strings.Replace(lintSource(), "%s", "rec"+"ieve", 1)})
	// The control: the other configuration really would let this code through.
	accepts(t, command(t, dir, nil, "golangci-lint", "run", "--config", empty+"/empty.yml", "./..."))
	refuses(t, runScript(t, dir, []string{"LINT_CONFIG=" + empty + "/empty.yml"}, "scripts/quality/lint-go.sh", dir), "")
}

// A configuration file next to the code is never discovered: the gate names its own.
func TestLintGateIgnoresConfigurationFilesInTheCode(t *testing.T) {
	needTools(t, "golangci-lint")
	quiet := "version: \"2\"\nlinters:\n  default: none\n  enable: [gocyclo]\n  settings:\n    gocyclo:\n      min-complexity: 1000\n"
	for _, name := range []string{".golangci.yml", ".golangci.yaml"} {
		t.Run(name, func(t *testing.T) {
			dir := testlib.WriteTree(t, map[string]string{"go.mod": goMod, "a.go": strings.Replace(lintSource(), "%s", "rec"+"ieve", 1), name: quiet})
			// The control: discovery would really let this code through.
			accepts(t, command(t, dir, nil, "golangci-lint", "run", "./..."))
			refuses(t, runScript(t, dir, nil, "scripts/quality/lint-go.sh", dir), "")
		})
	}
}
