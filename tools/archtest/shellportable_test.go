package archtest

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

// dashKill matches a kill that names a process group after "--": Debian's dash, which is /bin/sh in the step image, reads the
// group as an option and fails ("kill: Illegal number: -"). The portable form is `kill -KILL -PGID`.
var dashKill = regexp.MustCompile(`\bkill\s+(-\S+\s+)?--\s`)

// shellPortabilityFindings lists the scripts' lines that only some shells run.
func shellPortabilityFindings(name, text string) []string {
	var out []string
	for i, line := range strings.Split(text, "\n") {
		if dashKill.MatchString(line) {
			out = append(out, fmt.Sprintf("%s:%d: `kill ... --` fails under dash (the step image's sh): write kill -KILL -PGID", name, i+1))
		}
	}
	return out
}

func TestScriptsRunUnderDash(t *testing.T) {
	root := testlib.Root(t)
	var files []string
	err := filepath.WalkDir(filepath.Join(root, "scripts"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".sh") {
			files = append(files, p)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, p := range files {
		rel, relErr := filepath.Rel(root, p)
		if relErr != nil {
			t.Fatal(relErr)
		}
		out = append(out, shellPortabilityFindings(rel, repoFile(t, filepath.ToSlash(rel)))...)
	}
	if len(out) > 0 {
		t.Fatal(strings.Join(out, "\n"))
	}
}

func TestShellPortabilityRefusesAGroupKillAfterDoubleDash(t *testing.T) {
	for _, bad := range []string{`kill -KILL -- "-$pid"`, `kill -- -$pid`, `if kill -9 -- -1; then :; fi`} {
		if len(shellPortabilityFindings("x.sh", bad+"\n")) == 0 {
			t.Errorf("accepted %q", bad)
		}
	}
	for _, good := range []string{`kill -KILL "-$pid"`, `kill "$pid"`, `echo "--"`} {
		if f := shellPortabilityFindings("x.sh", good+"\n"); len(f) != 0 {
			t.Errorf("refused %q: %v", good, f)
		}
	}
}

var (
	goCall        = regexp.MustCompile(`(^|[\s(;&|"'=])go (env|mod|build|test|version|install|list|run|vet)\b`)
	toolchainSet  = regexp.MustCompile(`GOTOOLCHAIN=("?)([^\s"]*)`)
	judgeGoExport = "export GOTOOLCHAIN=local GOENV=off"
)

// judgeGoFindings checks the one rule of the judge's Go environment: before any go command the script exports a local toolchain and
// no go.env, every go command before the toolchain copy runs from the judge's state directory (never inside the change's tree), and
// the only other toolchain a line may name is the one main's go.mod gives, for the trusted fetch.
func judgeGoFindings(text string) []string {
	var out []string
	exported := false
	copied := false
	for i, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") {
			continue
		}
		where := fmt.Sprintf("judge.sh:%d", i+1)
		if strings.HasPrefix(trimmed, judgeGoExport) {
			exported = true
		}
		if strings.HasPrefix(trimmed, `goroot="$state/goroot"`) {
			copied = true
		}
		for _, m := range toolchainSet.FindAllStringSubmatch(line, -1) {
			if m[2] != "local" && m[2] != "go$tcwant" {
				out = append(out, where+": GOTOOLCHAIN="+m[2]+": only local (or main's release, in the trusted fetch) may be named")
			}
		}
		if !goCall.MatchString(line) || strings.Contains(line, "die \"") || strings.Contains(trimmed, "echo ") {
			continue
		}
		if !exported {
			out = append(out, where+": a go command before the Go environment is fixed (GOTOOLCHAIN=local, GOENV=off)")
		}
		if !copied && !strings.Contains(line, `cd "$state`) {
			out = append(out, where+": a go command before the toolchain copy must run from the judge's state directory")
		}
	}
	if !exported {
		out = append(out, "judge.sh never exports GOTOOLCHAIN=local and GOENV=off")
	}
	return out
}

func TestJudgeFixesTheGoEnvironmentBeforeAnyGoCommand(t *testing.T) {
	if f := judgeGoFindings(repoFile(t, "scripts/ci/judge.sh")); len(f) != 0 {
		t.Fatal(strings.Join(f, "\n"))
	}
}

func TestJudgeGoEnvironmentRuleRefusesViolations(t *testing.T) {
	good := "export GOTOOLCHAIN=local GOENV=off GOFLAGS=''\nx=\"$(cd \"$state\" && go env GOROOT)\"\ngoroot=\"$state/goroot\"\n(cd \"$tree\" && go build ./...)\n"
	if f := judgeGoFindings(good); len(f) != 0 {
		t.Fatalf("refused a good script: %v", f)
	}
	for name, bad := range map[string]string{
		"a go call before the export":   "x=\"$(go env GOROOT)\"\n" + good,
		"a go call in the change tree":  strings.Replace(good, "cd \"$state\" && go env", "go env", 1),
		"another toolchain":             good + "GOTOOLCHAIN=auto go version\n",
		"no export":                     strings.Replace(good, "export GOTOOLCHAIN=local GOENV=off GOFLAGS=''\n", "", 1),
		"a toolchain from the variable": good + "env GOTOOLCHAIN=$want go env\n",
	} {
		if len(judgeGoFindings(bad)) == 0 {
			t.Errorf("%s: accepted", name)
		}
	}
}
