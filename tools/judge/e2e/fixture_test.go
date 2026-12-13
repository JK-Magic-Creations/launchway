package e2e_test

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/proc"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/sandbox"
)

// The lite fixture: a repository whose gates are two small scripts, and whose second gate fails when forbidden.txt
// exists. It is the shell judge's own fixture, so the two judges can be compared on it.
const fixtureRules = `{
  "coverage_floor": 80,
  "protected": [
    "Makefile",
    "scripts/",
    "quality/",
    ".launchway/",
    ".gitattributes",
    ".gitignore",
    "tools/",
    "docs/"
  ]
}
`

// The fixture's tools are made by `make tools` into bin/tools, as the real ones are.
const fixtureMakefile = "tools: bin/tools/stamp\n" +
	"bin/tools/stamp:\n" +
	"\t@mkdir -p bin/tools/bin && printf '[ ! -e tool-forbidden.txt ] || { echo \"tool: tool-forbidden.txt exists\" >&2; exit 1; }\\n' > bin/tools/bin/checker && touch $@\n" +
	"warm: tools\n" +
	"\t@mkdir -p \"$$GOCACHE\" && echo seeded > \"$$GOCACHE/seed\"\n" +
	"gates:\n" +
	"\t@echo first second\n" +
	"first: tools\n" +
	"\t@sh scripts/first.sh\n" +
	"second: tools\n" +
	"\t@sh scripts/second.sh\n" +
	"check: tools\n" +
	"\t@sh scripts/gate.sh\n"

// rootFile is a file of this repository.
func rootFile(t *testing.T, rel string) string {
	t.Helper()
	return readIn(t, testlib.Root(t), rel)
}

// goLine is the release this repository's go.mod names, which the fixtures name too: the judge runs with the pinned
// toolchain of that release.
func goLine(t *testing.T) string {
	t.Helper()
	for line := range strings.SplitSeq(rootFile(t, "go.mod"), "\n") {
		if v, ok := strings.CutPrefix(line, "go "); ok {
			return strings.TrimSpace(v)
		}
	}
	t.Fatal("go.mod has no go line")
	return ""
}

// fixtureFiles are the files of the lite fixture's main. The base has a judge: the shell judge's script, which marks a
// base that has one for both judges.
func fixtureFiles(t *testing.T) map[string]string {
	t.Helper()
	return map[string]string{
		"Makefile":             fixtureMakefile,
		"scripts/gate.sh":      "set -e\n[ ! -e app-check.sh ] || sh app-check.sh\nsh bin/tools/bin/checker\necho '== second'\nsh scripts/second.sh || { echo 'make check: FAILED: second' >&2; exit 1; }\n",
		"scripts/first.sh":     "[ ! -e app-check.sh ] || sh app-check.sh\nsh bin/tools/bin/checker\n",
		"scripts/second.sh":    "if [ -e forbidden.txt ]; then echo 'gate: forbidden.txt exists' >&2; exit 1; fi\n",
		"scripts/ci/judge.sh":  rootFile(t, "scripts/ci/judge.sh"),
		"tools/toolchain.pins": rootFile(t, "tools/toolchain.pins"),
		"quality/rules.json":   fixtureRules,
		".launchway/p.yaml":    "image: a\n",
		".gitignore":           "bin/\n",
		"go.mod":               "module example.invalid/f\n\ngo " + goLine(t) + "\n",
		"go.sum":               "example.invalid/x v1.0.0 h1:aaaa=\n",
		"app.txt":              "one\n",
	}
}

// gitEnv is the environment of a fixture's git: nothing of the machine's configuration, and no prompt.
func gitEnv(t *testing.T) []string {
	t.Helper()
	return []string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=/bin/false", "SSH_ASKPASS_REQUIRE=never"}
}

// git runs git in a fixture.
func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	res, err := proc.Run(t.Context(), proc.Command{
		Program: "git", Args: append([]string{"-c", "user.name=t", "-c", "user.email=t@example.invalid"}, args...),
		Dir: dir, Env: gitEnv(t), Timeout: proc.MaxTimeout,
	})
	if err != nil || res.ExitCode != 0 {
		t.Fatalf("git %v: exit %d %v\n%s", args, res.ExitCode, err, res.Stderr)
	}
	return strings.TrimSpace(string(res.Stdout))
}

// write writes files into dir, making their directories.
func write(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// fixture is a repository with main holding files and a branch change checked out from it.
func fixture(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, files)
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "base")
	git(t, dir, "checkout", "-q", "-b", "change")
	return dir
}

// change commits files on the branch checked out.
func change(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	write(t, dir, files)
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "change")
}

// lite is the lite fixture with edits to its main: a nil body removes a file.
func lite(t *testing.T, edits map[string]*string) string {
	t.Helper()
	files := fixtureFiles(t)
	for name, body := range edits {
		if body == nil {
			delete(files, name)
		} else {
			files[name] = *body
		}
	}
	return fixture(t, maps.Clone(files))
}

// judge is the judge, built once for a test and its subtests, with a cache shared by them.
type judge struct {
	binary string
	cache  string
	cgroup string // the delegated cgroup the judge's sandboxes get their limits under
}

// build builds the judge and makes its cache. Both go when the test and all its subtests have finished.
func build(t *testing.T) judge {
	t.Helper()
	for _, tool := range []string{"git", "make", "bwrap"} {
		testlib.NeedTool(t, tool)
	}
	dir := t.TempDir()
	cache := filepath.Join(dir, "cache")
	t.Cleanup(func() {
		if err := sandbox.RemoveAll(cache); err != nil {
			t.Error(err)
		}
	})
	binary := filepath.Join(dir, "judge")
	res, err := proc.Run(t.Context(), proc.Command{
		Program: "go", Args: []string{"build", "-o", binary, "./tools/judge/cmd"}, Dir: testlib.Root(t),
		Env: testlib.Env(testlib.Root(t)), Timeout: proc.MaxTimeout,
	})
	if err != nil || res.ExitCode != 0 {
		t.Fatalf("the judge does not build: exit %d %v\n%s", res.ExitCode, err, res.Stderr)
	}
	return judge{binary: binary, cache: cache, cgroup: delegated(t).Parent}
}

// result is what a run of the judge did.
type result struct {
	code   int
	output string
}

// run runs the judge in repo with the base refs/heads/main, the environment of a pipeline step plus env.
func (j judge) run(t *testing.T, repo string, env []string, flags ...string) result {
	t.Helper()
	base := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME"), "GIT_ASKPASS=/bin/false", "GIT_TERMINAL_PROMPT=0", "SSH_ASKPASS_REQUIRE=never"}
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		base = append(base, "XDG_RUNTIME_DIR="+dir)
	}
	res, err := proc.Run(t.Context(), proc.Command{
		Program: j.binary, Args: append(append([]string{"-cache", j.cache, "-cgroup", j.cgroup}, flags...), "refs/heads/main"), Dir: repo,
		Env: append(base, env...), Timeout: proc.MaxTimeout,
	})
	if err != nil && res.ExitCode <= 0 {
		t.Fatalf("the judge did not run: %v\n%s%s", err, res.Stdout, res.Stderr)
	}
	return result{code: res.ExitCode, output: string(res.Stdout) + string(res.Stderr)}
}

// summary is the summary the judge wrote in repo.
func summary(t *testing.T, repo string) string {
	t.Helper()
	return readIn(t, repo, "bin/judge-summary.json")
}

// readIn is the text of a file in dir.
func readIn(t *testing.T, dir, rel string) string {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := root.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}()
	data, err := root.ReadFile(rel)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
