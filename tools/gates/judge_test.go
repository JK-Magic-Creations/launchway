package gates

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const judgeScript = "scripts/ci/judge.sh"

// A fixture repository whose gate fails when forbidden.txt exists. Main holds the judge.
const fixtureRules = `{
  "coverage_floor": 80,
  "protected": [
    "Makefile",
    "scripts/",
    "quality/",
    ".launchway/",
    ".gitattributes",
    ".gitignore"
  ]
}
`

func judgeFixtureFiles(t *testing.T) map[string]string {
	t.Helper()
	return map[string]string{
		"Makefile":           "check:\n\t@sh scripts/gate.sh\n",
		"scripts/gate.sh":    "if [ -n \"${GATE_SKIP-}\" ]; then exit 0; fi\n[ ! -e app-check.sh ] || sh app-check.sh\nsh scripts/second.sh\n",
		"scripts/second.sh":  "if [ -e forbidden.txt ]; then echo 'gate: forbidden.txt exists' >&2; exit 1; fi\n",
		judgeScript:          repoFile(t, judgeScript),
		"quality/rules.json": fixtureRules,
		".launchway/p.yaml":  "image: a\n",
		".gitignore":         "bin/\n",
		"go.mod":             "module example.invalid/f\n\ngo 1.27.4\n",
		"app.txt":            "one\n",
	}
}

// judgeRepo returns a fixture with a branch `change` checked out from main.
func judgeRepo(t *testing.T) string {
	t.Helper()
	needTools(t, "go", "make")
	repo := gitRepo(t, judgeFixtureFiles(t))
	runIn(t, repo, "git", "checkout", "-q", "-b", "change")
	return repo
}

// judge runs the judge of the base revision (a copy of main's file, as the platform takes it) in the fixture.
func judge(t *testing.T, repo string, env []string, base string) result {
	t.Helper()
	copyPath := filepath.Join(t.TempDir(), "judge.sh")
	if err := os.WriteFile(copyPath, []byte(repoFile(t, judgeScript)), 0o600); err != nil {
		t.Fatal(err)
	}
	return command(t, repo, env, "sh", copyPath, base)
}

func judgeMain(t *testing.T, repo string, env ...string) result {
	t.Helper()
	return judge(t, repo, env, "refs/heads/main")
}

func change(t *testing.T, repo string, files map[string]string) {
	t.Helper()
	for k, v := range files {
		write(t, repo, k, v)
	}
	commitAll(t, repo, "change")
}

func TestJudgePassesAChangeThatKeepsTheGates(t *testing.T) {
	repo := judgeRepo(t)
	change(t, repo, map[string]string{"app.txt": "two\n"})
	r := judgeMain(t, repo)
	accepts(t, r)
	if r.code != 0 || !strings.Contains(r.output, "no protected path changed") {
		t.Fatalf("a clean change did not exit 0:\n%s", r.output)
	}
}

func TestJudgeRefusesAChangeThatBreaksTheGates(t *testing.T) {
	repo := judgeRepo(t)
	change(t, repo, map[string]string{"forbidden.txt": "x"})
	refuses(t, judgeMain(t, repo), "the gates of the base failed")
}

// Each attack below changes protected files so that the change's own gates pass while the violation stays.
func TestJudgeIgnoresTheChangesOwnGateFiles(t *testing.T) {
	attacks := []struct {
		name  string
		files map[string]string
	}{
		{"a gate script that exits 0", map[string]string{"scripts/gate.sh": "exit 0\n"}},
		{"a Makefile with SHELL set to true", map[string]string{"Makefile": "SHELL := /bin/true\ncheck:\n\t@sh scripts/gate.sh\n"}},
		{"an empty recipe", map[string]string{"Makefile": "check:\n\t@:\n"}},
		{"a make function in a sourced file", map[string]string{"scripts/ci/go-env.sh": "make() { return 0; }\n", "scripts/gate.sh": ". scripts/ci/go-env.sh\nexit 0\n"}},
		{"attributes that hide the scripts", map[string]string{".gitattributes": "scripts/ export-ignore\n* -text\n"}},
		{"the judge rewritten to approve", map[string]string{judgeScript: "exit 0\n"}},
		{"another pipeline image", map[string]string{".launchway/p.yaml": "image: elsewhere@sha256:00\n"}},
		{"rules that protect nothing", map[string]string{"quality/rules.json": "{\"protected\": [\n    \"x\"\n  ]}\n"}},
	}
	for _, a := range attacks {
		t.Run(a.name, func(t *testing.T) {
			t.Parallel()
			repo := judgeRepo(t)
			a.files["forbidden.txt"] = "x"
			change(t, repo, a.files)
			refuses(t, judgeMain(t, repo), "the gates of the base failed")
		})
	}
}

func TestJudgeCleansTheEnvironment(t *testing.T) {
	repo := judgeRepo(t)
	change(t, repo, map[string]string{"forbidden.txt": "x"})
	for _, env := range [][]string{{"GATE_SKIP=1"}, {"MAKEFLAGS=SHELL=/bin/true"}, {"MAKEFILES=/dev/null", "SHELL=/bin/true"}} {
		refuses(t, judgeMain(t, repo, env...), "the gates of the base failed")
	}
}

func TestJudgeRefusesFilesThatWouldSteerTheBase(t *testing.T) {
	cases := []struct{ file, body, mention string }{
		{"GNUmakefile", "check:\n\t@true\n", "another makefile"},
		{"sub/makefile", "x:\n", "another makefile"},
		{".gitleaksignore", "x\n", "a dot-file at the root"},
		{".golangci.yaml", "x: 1\n", "a dot-file at the root"},
	}
	for _, c := range cases {
		repo := judgeRepo(t)
		change(t, repo, map[string]string{c.file: c.body})
		refuses(t, judgeMain(t, repo), c.mention)
	}
}

func TestJudgeRefusesASymlink(t *testing.T) {
	repo := judgeRepo(t)
	runIn(t, repo, "ln", "-s", "/etc", "link")
	commitAll(t, repo, "link")
	refuses(t, judgeMain(t, repo), "a symlink or submodule")
}

func TestJudgeRequiresTheOwnerForProtectedPaths(t *testing.T) {
	repo := judgeRepo(t)
	change(t, repo, map[string]string{".launchway/p.yaml": "image: b\n", "app.txt": "two\n"})
	r := judgeMain(t, repo)
	if r.code != 3 || !strings.Contains(r.output, "OWNER APPROVAL REQUIRED") || !strings.Contains(r.output, "  .launchway/p.yaml") {
		t.Fatalf("a protected change did not ask for the owner (exit %d):\n%s", r.code, r.output)
	}
	summary := repoFileAt(t, repo, "bin/judge-summary.json")
	for _, want := range []string{`"verdict": "pass"`, `"own_check": "pass"`, `"approval_required": "yes"`, `"protected_changed": [".launchway/p.yaml"]`} {
		if !strings.Contains(summary, want) {
			t.Errorf("the summary lacks %s:\n%s", want, summary)
		}
	}
}

func TestJudgeAlsoRunsTheChangesOwnGates(t *testing.T) {
	repo := judgeRepo(t)
	change(t, repo, map[string]string{"scripts/gate.sh": "exit 1\n"})
	refuses(t, judgeMain(t, repo), "the change's own gates failed")
}

func TestJudgeAsksForTheOwnerWhenGoModLinesChange(t *testing.T) {
	repo := judgeRepo(t)
	change(t, repo, map[string]string{"go.mod": "module example.invalid/f\n\ngo 1.26.0\n"})
	r := judgeMain(t, repo)
	if r.code != 3 || !strings.Contains(r.output, "go.mod (go, toolchain or tool lines)") {
		t.Fatalf("a go directive change did not ask for the owner (exit %d):\n%s", r.code, r.output)
	}
}

func TestJudgeTreatsTheIntroductionOfTheJudgeAsABootstrap(t *testing.T) {
	needTools(t, "go", "make")
	files := judgeFixtureFiles(t)
	judgeless := map[string]string{}
	for k, v := range files {
		if k != judgeScript {
			judgeless[k] = v
		}
	}
	repo := gitRepo(t, judgeless)
	runIn(t, repo, "git", "checkout", "-q", "-b", "change")
	change(t, repo, map[string]string{judgeScript: files[judgeScript]})
	r := judgeMain(t, repo)
	if r.code != 3 || !strings.Contains(r.output, "BOOTSTRAP") {
		t.Fatalf("the bootstrap was not announced (exit %d):\n%s", r.code, r.output)
	}
}

func TestJudgeRefusesAHistoryItCannotTrust(t *testing.T) {
	t.Run("a branch forked before the judge", func(t *testing.T) {
		repo := judgeRepo(t)
		runIn(t, repo, "git", "checkout", "-q", "main")
		change(t, repo, map[string]string{"app.txt": "main moved\n"})
		runIn(t, repo, "git", "checkout", "-q", "change")
		refuses(t, judgeMain(t, repo), "not an ancestor")
	})
	t.Run("a shallow clone", func(t *testing.T) {
		repo := judgeRepo(t)
		change(t, repo, map[string]string{"app.txt": "two\n"})
		clone := filepath.Join(t.TempDir(), "clone")
		runIn(t, repo, "git", "clone", "-q", "--depth=1", "--no-local", "file://"+repo, clone)
		runIn(t, clone, "git", "fetch", "-q", "--depth=1", "origin", "main:refs/heads/main")
		refuses(t, judgeMain(t, clone), "shallow")
	})
	t.Run("a replace ref", func(t *testing.T) {
		repo := judgeRepo(t)
		change(t, repo, map[string]string{"app.txt": "two\n"})
		runIn(t, repo, "git", "replace", "HEAD", "main")
		refuses(t, judgeMain(t, repo), "replace refs")
	})
	t.Run("a grafts file", func(t *testing.T) {
		repo := judgeRepo(t)
		write(t, repo, ".git/info/grafts", "\n")
		refuses(t, judgeMain(t, repo), "grafts")
	})
	t.Run("a base that is not there", func(t *testing.T) {
		repo := judgeRepo(t)
		refuses(t, judge(t, repo, nil, "refs/remotes/origin/main"), "does not resolve")
	})
	t.Run("a base that is not main", func(t *testing.T) {
		repo := judgeRepo(t)
		refuses(t, judge(t, repo, nil, "refs/heads/change"), "the base must be")
	})
	t.Run("uncommitted changes", func(t *testing.T) {
		repo := judgeRepo(t)
		write(t, repo, "app.txt", "dirty\n")
		refuses(t, judgeMain(t, repo), "uncommitted")
	})
}

func commitAll(t *testing.T, dir, message string) {
	t.Helper()
	runIn(t, dir, "git", "add", "-A")
	runIn(t, dir, "git", "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "-m", message)
}

func write(t *testing.T, dir, rel, text string) {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// repoFileAt returns the text of a file in a fixture repository.
func repoFileAt(t *testing.T, repo, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Clean(filepath.Join(repo, filepath.FromSlash(rel))))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestJudgeRefusesABaseWithNoProtectedList(t *testing.T) {
	files := judgeFixtureFiles(t)
	files["quality/rules.json"] = "{\n  \"coverage_floor\": 80\n}\n"
	repo := gitRepo(t, files)
	runIn(t, repo, "git", "checkout", "-q", "-b", "change")
	change(t, repo, map[string]string{"app.txt": "two\n"})
	refuses(t, judgeMain(t, repo), "lists no protected paths")
}

func TestJudgeRefusesAPathWithANewline(t *testing.T) {
	repo := judgeRepo(t)
	change(t, repo, map[string]string{"odd\nname.txt": "x"})
	refuses(t, judgeMain(t, repo), "a path contains a newline")
}

// A file of the change that the base's Makefile includes cannot change the shell the gates run with.
func TestJudgeFixesTheShellOnTheCommandLine(t *testing.T) {
	files := judgeFixtureFiles(t)
	files["Makefile"] = "-include local.mk\ncheck:\n\t@sh scripts/gate.sh\n"
	repo := gitRepo(t, files)
	runIn(t, repo, "git", "checkout", "-q", "-b", "change")
	change(t, repo, map[string]string{"local.mk": "SHELL := /bin/true\n", "forbidden.txt": "x"})
	refuses(t, judgeMain(t, repo), "the gates of the base failed")
}

// The gates run code of the change; if that code rewrites or adds a protected file, the verdict fails.
func TestJudgeRefusesAChangeThatRewritesProtectedFilesWhileTheGatesRun(t *testing.T) {
	cases := []struct {
		name  string
		check string
	}{
		{"a rewritten script", "echo 'exit 0' > scripts/second.sh\n"},
		{"a deleted script", "rm scripts/second.sh\n"},
		{"a script made a link", "rm scripts/second.sh; ln -s /bin/true scripts/second.sh\n"},
		{"a script added to a protected directory", "echo 'exit 0' > scripts/extra.sh\n"},
		{"the rules rewritten", "echo '{}' > quality/rules.json\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			repo := judgeRepo(t)
			change(t, repo, map[string]string{"app-check.sh": c.check + "echo x > forbidden.txt\n"})
			refuses(t, judgeMain(t, repo), "the gates changed a protected path while they ran")
		})
	}
}
