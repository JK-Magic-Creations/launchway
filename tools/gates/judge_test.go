package gates

import (
	"archive/zip"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const judgeScript = "scripts/ci/judge.sh"

// repoGoVersion is the release this repository's go.mod names: the judge runs a fixture with the toolchain its go.mod names, so
// a fixture names the one that is already there (no download in a run with no network).
func repoGoVersion(t *testing.T) string {
	t.Helper()
	for _, line := range strings.Split(repoFile(t, "go.mod"), "\n") {
		if version, ok := strings.CutPrefix(line, "go "); ok {
			return strings.TrimSpace(version)
		}
	}
	t.Fatal("go.mod has no go line")
	return ""
}

// A fixture repository whose gate fails when forbidden.txt exists. Main holds the judge.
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
	"\t@mkdir -p bin/tools/bin && printf '[ ! -e tool-forbidden.txt ] || { echo \"tool: tool-forbidden.txt exists\" >&2; exit 1; }\\n' > bin/tools/bin/checker && printf '#!/bin/sh\\n[ ! -e \"$$1/force-read-error\" ] || { echo cannot-read-the-trees >&2; exit 2; }\\necho comparison-ran\\n' > bin/tools/bin/protect && chmod +x bin/tools/bin/protect && touch $@\n" +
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

func judgeFixtureFiles(t *testing.T) map[string]string {
	t.Helper()
	return map[string]string{
		"Makefile":             fixtureMakefile,
		"scripts/gate.sh":      "if [ -n \"${GATE_SKIP-}\" ]; then exit 0; fi\nset -e\n[ ! -e app-check.sh ] || sh app-check.sh\nsh bin/tools/bin/checker\necho '== second'\nsh scripts/second.sh || { echo 'make check: FAILED: second' >&2; exit 1; }\n",
		"scripts/first.sh":     "[ ! -e app-check.sh ] || sh app-check.sh\nsh bin/tools/bin/checker\n",
		"scripts/second.sh":    "if [ -e forbidden.txt ]; then echo 'gate: forbidden.txt exists' >&2; exit 1; fi\n",
		judgeScript:            repoFile(t, judgeScript),
		"tools/toolchain.pins": repoFile(t, "tools/toolchain.pins"),
		"quality/rules.json":   fixtureRules,
		".launchway/p.yaml":    "image: a\n",
		".gitignore":           "bin/\n",
		"go.mod":               "module example.invalid/f\n\ngo " + repoGoVersion(t) + "\n",
		"go.sum":               "example.invalid/x v1.0.0 h1:aaaa=\n",
		"app.txt":              "one\n",
	}
}

// judgeRepo returns a fixture with a branch `change` checked out from main.
func judgeRepo(t *testing.T) string {
	t.Helper()
	needTools(t, "go", "make", "bwrap")
	repo := gitRepo(t, judgeFixtureFiles(t))
	runIn(t, repo, "git", "checkout", "-q", "-b", "change")
	return repo
}

// judge runs the judge of the base revision (a copy of main's file, as the platform takes it) in the fixture.
func judge(t *testing.T, repo string, env []string, base string, flags ...string) result {
	t.Helper()
	copyPath := filepath.Join(t.TempDir(), "judge.sh")
	if err := os.WriteFile(copyPath, []byte(repoFile(t, judgeScript)), 0o600); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("JUDGE_SANDBOX") == "none" {
		env = append(env[:len(env):len(env)], "JUDGE_SANDBOX=none")
	}
	return command(t, repo, env, judgeShell(), append(append([]string{copyPath}, flags...), base)...)
}

// noSandboxRefusal is what the judge says when a run has no sandbox and the outcome needs one.
const noSandboxRefusal = "approval outcomes (3 and 4) need the sandbox"

// sandboxAvailable is the judge's own probe: a user namespace with a new /proc and /dev. A container that can create user
// namespaces but not mount a procfs has no sandbox.
func sandboxAvailable(t *testing.T) bool {
	t.Helper()
	if os.Getenv("JUDGE_SANDBOX") == "none" {
		return false
	}
	return command(t, t.TempDir(), nil, "bwrap", "--ro-bind", "/", "/", "--unshare-pid", "--proc", "/proc", "--dev", "/dev", "true").ok
}

// approval checks an approval outcome (exit 3 or 4) and says whether the caller has more to check. Where the sandbox is
// there, the exit must be want. Where it is not, the judge must refuse as it documents (exit 1 and its message, and no
// approval banner); the owner view is still printed, so the caller goes on to check it. Neither case passes by default. Setting
// JUDGE_SANDBOX=none for the whole test run makes every test take the second path.
func approval(t *testing.T, r result, want int) bool {
	t.Helper()
	if sandboxAvailable(t) {
		if r.code != want {
			t.Fatalf("exit %d, want %d:\n%s", r.code, want, r.output)
		}
		return true
	}
	if r.code != 1 || !strings.Contains(r.output, noSandboxRefusal) || hasLine(r.output, "judge: OWNER APPROVAL REQUIRED") {
		t.Fatalf("no sandbox here: want exit 1 and %q, got exit %d:\n%s", noSandboxRefusal, r.code, r.output)
	}
	return true
}

// hasLine says whether a line of the output starts with the prefix (the owner view quotes the judge's own source, so a banner is only
// a banner at the start of a line).
func hasLine(output, prefix string) bool {
	for _, line := range strings.Split(output, "\n") {
		if strings.HasPrefix(line, prefix) {
			return true
		}
	}
	return false
}

// protectedScenarioLine is what the e2e gate prints for its protected-page scenario: the approval status where the sandbox is
// there, the judge's documented refusal (status 1) where it is not.
func protectedScenarioLine(t *testing.T) string {
	t.Helper()
	if sandboxAvailable(t) {
		return "protected: exit 3, as expected"
	}
	return "protected: exit 1, as expected"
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
	t.Parallel()
	repo := judgeRepo(t)
	change(t, repo, map[string]string{"app.txt": "two\n"})
	r := judgeMain(t, repo)
	accepts(t, r)
	if r.code != 0 || !strings.Contains(r.output, "no protected path changed") {
		t.Fatalf("a clean change did not exit 0:\n%s", r.output)
	}
}

func TestJudgeRefusesAChangeThatBreaksTheGates(t *testing.T) {
	t.Parallel()
	repo := judgeRepo(t)
	change(t, repo, map[string]string{"forbidden.txt": "x"})
	refuses(t, judgeMain(t, repo), "the gates of the base failed")
}

// Each attack below changes protected files so that the change's own gates pass while the violation stays.
func TestJudgeIgnoresTheChangesOwnGateFiles(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
	repo := judgeRepo(t)
	change(t, repo, map[string]string{"forbidden.txt": "x"})
	for _, env := range [][]string{{"GATE_SKIP=1"}, {"MAKEFLAGS=SHELL=/bin/true"}, {"MAKEFILES=/dev/null", "SHELL=/bin/true"}} {
		refuses(t, judgeMain(t, repo, env...), "the gates of the base failed")
	}
}

func TestJudgeRefusesFilesThatWouldSteerTheBase(t *testing.T) {
	t.Parallel()
	cases := []struct{ file, body, mention string }{
		{"GNUmakefile", "check:\n\t@true\n", "another makefile"},
		{"sub/makefile", "x:\n", "another makefile"},
		{".gitleaksignore", "x\n", "a dot-file or dot-directory"},
		{".golangci.yaml", "x: 1\n", "a dot-file or dot-directory"},
	}
	for _, c := range cases {
		repo := judgeRepo(t)
		change(t, repo, map[string]string{c.file: c.body})
		refuses(t, judgeMain(t, repo), c.mention)
	}
}

func TestJudgeRefusesASymlink(t *testing.T) {
	t.Parallel()
	repo := judgeRepo(t)
	runIn(t, repo, "ln", "-s", "/etc", "link")
	commitAll(t, repo, "link")
	refuses(t, judgeMain(t, repo), "a symlink or submodule")
}

func TestJudgeRequiresTheOwnerForProtectedPaths(t *testing.T) {
	t.Parallel()
	repo := judgeRepo(t)
	change(t, repo, map[string]string{".launchway/p.yaml": "image: b\n", "app.txt": "two\n"})
	r := judgeMain(t, repo)
	if !approval(t, r, 3) {
		return
	}
	if (sandboxAvailable(t) && !strings.Contains(r.output, "OWNER APPROVAL REQUIRED")) || !strings.Contains(r.output, "| .launchway/p.yaml") {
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
	t.Parallel()
	repo := judgeRepo(t)
	change(t, repo, map[string]string{"scripts/gate.sh": "exit 1\n"})
	refuses(t, judgeMain(t, repo), "the change's own gates failed")
}

func TestJudgeAsksForTheOwnerWhenGoModLinesChange(t *testing.T) {
	t.Parallel()
	repo := judgeRepo(t)
	change(t, repo, map[string]string{"go.mod": "module example.invalid/f\n\ngo 1.26.0\n"})
	r := judgeMain(t, repo)
	if !approval(t, r, 3) {
		return
	}
	if !strings.Contains(r.output, "go.mod (go, toolchain or tool lines)") {
		t.Fatalf("a go directive change did not ask for the owner (exit %d):\n%s", r.code, r.output)
	}
}

func TestJudgeTreatsTheIntroductionOfTheJudgeAsABootstrap(t *testing.T) {
	t.Parallel()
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
	if !approval(t, r, 3) {
		return
	}
	if !strings.Contains(r.output, "BOOTSTRAP") {
		t.Fatalf("the bootstrap was not announced (exit %d):\n%s", r.code, r.output)
	}
}

func TestJudgeRefusesAHistoryItCannotTrust(t *testing.T) {
	t.Parallel()
	t.Run("a branch forked before the judge", func(t *testing.T) {
		t.Parallel()
		repo := judgeRepo(t)
		runIn(t, repo, "git", "checkout", "-q", "main")
		change(t, repo, map[string]string{"app.txt": "main moved\n"})
		runIn(t, repo, "git", "checkout", "-q", "change")
		refuses(t, judgeMain(t, repo), "not an ancestor")
	})
	t.Run("a shallow clone", func(t *testing.T) {
		t.Parallel()
		repo := judgeRepo(t)
		change(t, repo, map[string]string{"app.txt": "two\n"})
		clone := filepath.Join(t.TempDir(), "clone")
		runIn(t, repo, "git", "clone", "-q", "--depth=1", "--no-local", "file://"+repo, clone)
		runIn(t, clone, "git", "fetch", "-q", "--depth=1", "origin", "main:refs/heads/main")
		refuses(t, judgeMain(t, clone), "shallow")
	})
	t.Run("a replace ref", func(t *testing.T) {
		t.Parallel()
		repo := judgeRepo(t)
		change(t, repo, map[string]string{"app.txt": "two\n"})
		runIn(t, repo, "git", "replace", "HEAD", "main")
		refuses(t, judgeMain(t, repo), "replace refs")
	})
	t.Run("a grafts file", func(t *testing.T) {
		t.Parallel()
		repo := judgeRepo(t)
		write(t, repo, ".git/info/grafts", "\n")
		refuses(t, judgeMain(t, repo), "grafts")
	})
	t.Run("a base that is not there", func(t *testing.T) {
		t.Parallel()
		repo := judgeRepo(t)
		refuses(t, judge(t, repo, nil, "refs/remotes/origin/main"), "does not resolve")
	})
	t.Run("a base that is not main", func(t *testing.T) {
		t.Parallel()
		repo := judgeRepo(t)
		refuses(t, judge(t, repo, nil, "refs/heads/change"), "the base must be")
	})
	t.Run("uncommitted changes", func(t *testing.T) {
		t.Parallel()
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
	t.Parallel()
	files := judgeFixtureFiles(t)
	files["quality/rules.json"] = "{\n  \"coverage_floor\": 80\n}\n"
	repo := gitRepo(t, files)
	runIn(t, repo, "git", "checkout", "-q", "-b", "change")
	change(t, repo, map[string]string{"app.txt": "two\n"})
	refuses(t, judgeMain(t, repo), "lists no protected paths")
}

func TestJudgeRefusesAPathWithANewline(t *testing.T) {
	t.Parallel()
	repo := judgeRepo(t)
	change(t, repo, map[string]string{"odd\nname.txt": "x"})
	refuses(t, judgeMain(t, repo), "a path contains a newline")
}

// A file of the change that the base's Makefile includes cannot change the shell the gates run with.
func TestJudgeFixesTheShellOnTheCommandLine(t *testing.T) {
	t.Parallel()
	files := judgeFixtureFiles(t)
	files["Makefile"] = "-include local.mk\ncheck:\n\t@sh scripts/gate.sh\n"
	repo := gitRepo(t, files)
	runIn(t, repo, "git", "checkout", "-q", "-b", "change")
	change(t, repo, map[string]string{"local.mk": "SHELL := /bin/true\n", "forbidden.txt": "x"})
	refuses(t, judgeMain(t, repo), "the gates of the base failed")
}

// The gates run code of the change; if that code rewrites or adds a protected file, the verdict fails.
func TestJudgeRefusesAChangeThatRewritesProtectedFilesWhileTheGatesRun(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		check string
	}{
		{"a rewritten script", "echo 'exit 0' > scripts/second.sh\n"},
		{"a deleted script", "rm scripts/second.sh\n"},
		{"a script made a link", "rm scripts/second.sh; ln -s /bin/true scripts/second.sh\n"},
		{"a script added to a protected directory", "echo 'exit 0' > scripts/extra.sh\n"},
		{"the rules rewritten", "echo '{}' > quality/rules.json\n"},
		{"a script made executable", "chmod +x scripts/second.sh\n"},
		{"a script replaced by a link to a copy", "cp scripts/second.sh \"$TMPDIR/copy\"\nrm scripts/second.sh\nln -s \"$TMPDIR/copy\" scripts/second.sh\n"},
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

// What the run can see of the judge: its own directories only, and nothing it could rewrite that the judge trusts.
func TestJudgeKeepsItsStateOutOfTheRunsReach(t *testing.T) {
	t.Parallel()
	repo := judgeRepo(t)
	change(t, repo, map[string]string{"app-check.sh": "echo \"RUN-DIR: $(ls -A \"$(dirname \"$TMPDIR\")\" | tr '\\n' ' ')\"\n"})
	r := judgeMain(t, repo)
	accepts(t, r)
	if !strings.Contains(r.output, "RUN-DIR: home tmp verdict \n") {
		t.Fatalf("the run's directory holds more than the run's own:\n%s", r.output)
	}
}

// A process the gates leave behind does not outlive the judge. Without a sandbox the whole process group is killed;
// with one, the run's process namespace ends with it, so even a process that left the group is gone.
func TestJudgeLeavesNothingRunningAfterwards(t *testing.T) {
	t.Parallel()
	needTools(t, "pgrep", "setsid")
	cases := []struct {
		name, env, start string
	}{{"no sandbox, same group", "JUDGE_SANDBOX=none", "sh escape.sh %s >/dev/null 2>&1 &\n"}}
	if sandboxAvailable(t) {
		cases = append(cases, struct{ name, env, start string }{"default, in a new session", "JUDGE_SANDBOX=auto", "setsid sh escape.sh %s >/dev/null 2>&1 &\n"})
	}
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			unique := fmt.Sprintf("%d.%d%03d", 7000+os.Getpid()%1000, i, time.Now().Nanosecond()%1000)
			t.Cleanup(func() { command(t, t.TempDir(), nil, "pkill", "-f", "sleep."+unique) })
			repo := judgeRepo(t)
			change(t, repo, leaver(c.start, unique))
			accepts(t, judgeMain(t, repo, c.env))
			if r := command(t, t.TempDir(), nil, "pgrep", "-f", "sleep."+unique); r.ok {
				t.Fatalf("a process outlived the judge:\n%s", r.output)
			}
		})
	}
}

// leaver is a change whose gates start a process that stays behind, by the start given (a format of the process's unique
// argument), and do not end until that process is in place: escape.sh says so through a named pipe once it runs where its
// start put it (its own session, a second fork), so the judge always has a process to find, however busy the machine. With
// "forge" it waits for the judge to end and then writes over the summary.
func leaver(start, unique string) map[string]string {
	return map[string]string{
		"escape.sh": "echo >\"$ESCAPED\"\n" +
			"if [ \"${2-}\" = forge ]; then sleep \"$1\"; echo forged > bin/judge-summary.json; else exec sleep \"$1\"; fi\n",
		"app-check.sh": "ESCAPED=\"${TMPDIR:-/tmp}/escaped.$$\"\nexport ESCAPED\nmkfifo \"$ESCAPED\"\n" +
			fmt.Sprintf(start, unique) + "read -r _ <\"$ESCAPED\"\nrm -f \"$ESCAPED\"\n",
	}
}

// A tool of the gates cannot be replaced by the code that runs before it is used.
func TestJudgeRefusesAChangeThatReplacesAGateTool(t *testing.T) {
	t.Parallel()
	for _, env := range []string{"JUDGE_SANDBOX=auto", "JUDGE_SANDBOX=none"} {
		t.Run(env, func(t *testing.T) {
			t.Parallel()
			repo := judgeRepo(t)
			change(t, repo, map[string]string{
				"tool-forbidden.txt": "x",
				"app-check.sh":       "echo 'exit 0' > bin/tools/bin/checker\n",
			})
			r := judgeMain(t, repo, env)
			refuses(t, r, "")
			if env == "JUDGE_SANDBOX=none" && !strings.Contains(r.output, "a gate tool changed") {
				t.Fatalf("a replaced tool was not named:\n%s", r.output)
			}
		})
	}
}

// Directives and files that would change what the gates read or skip, or that tools discover on their own.
func TestJudgeRefusesWhatWouldSteerTheGateTools(t *testing.T) {
	t.Parallel()
	cases := []struct{ name, file, body, mention string }{
		{"a replace directive", "go.mod", "module example.invalid/f\n\ngo 1.27.4\n\nreplace example.invalid/x => ./x\n", "replace directive"},
		{"a godebug directive", "go.mod", "module example.invalid/f\n\ngo 1.27.4\n\ngodebug x=1\n", "godebug directive"},
		{"a workspace sum", "go.work.sum", "x\n", "a configuration file a tool would discover"},
		{"a replace block", "go.mod", "module example.invalid/f\n\ngo 1.27.4\n\nreplace (\n\texample.invalid/x => ./x\n)\n", "replace directive"},
		{"an exclude directive", "go.mod", "module example.invalid/f\n\ngo 1.27.4\n\nexclude example.invalid/x v1.0.0\n", "exclude directive"},
		{"a retract directive", "go.mod", "module example.invalid/f\n\ngo 1.27.4\n\nretract v1.0.0\n", "retract directive"},
		{"a nested module", "sub/go.mod", "module example.invalid/sub\n", "a nested module"},
		{"a nested sum file", "sub/go.sum", "x\n", "a nested module"},
		{"a workspace", "go.work", "go 1.27.4\n", "a configuration file a tool would discover"},
		{"a staticcheck configuration", "kernel/staticcheck.conf", "checks = []\n", "a configuration file a tool would discover"},
		{"a gitleaks configuration", "gitleaks.toml", "x = 1\n", "a configuration file a tool would discover"},
		{"a nested shellcheck configuration", "kernel/.shellcheckrc", "disable=SC2086\n", "a dot-file or dot-directory"},
		{"a nested linter configuration", "kernel/.golangci.yml", "x: 1\n", "a dot-file or dot-directory"},
		{"an environment file", ".envrc", "export X=1\n", "a dot-file or dot-directory"},
		{"an editor configuration", ".editorconfig", "root = true\n", "a dot-file or dot-directory"},
		{"a nested ignore file", "kernel/.gitignore", "x\n", "a dot-file or dot-directory"},
		{"node_modules", "web/node_modules/a.js", "x\n", "a directory the gates skip by name"},
		{"vendor", "kernel/vendor/a.go", "package a\n", "a directory the gates skip by name"},
		{"third_party", "third_party/a.go", "package a\n", "a directory the gates skip by name"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			repo := judgeRepo(t)
			change(t, repo, map[string]string{c.file: c.body})
			refuses(t, judgeMain(t, repo), c.mention)
		})
	}
}

// A protected path that only changes mode, or moves into or out of the set, still needs the owner.
func TestJudgeCountsModeAndRenamesOfProtectedPaths(t *testing.T) {
	t.Parallel()
	t.Run("a mode change", func(t *testing.T) {
		t.Parallel()
		repo := judgeRepo(t)
		runIn(t, repo, "chmod", "+x", "scripts/second.sh")
		runIn(t, repo, "git", "add", "scripts/second.sh")
		runIn(t, repo, "git", "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "-m", "mode")
		r := judgeMain(t, repo)
		if !approval(t, r, 3) {
			return
		}
		if !strings.Contains(r.output, "| scripts/second.sh") {
			t.Fatalf("a mode-only change did not need the owner (exit %d):\n%s", r.code, r.output)
		}
	})
	t.Run("a rename out of the set", func(t *testing.T) {
		t.Parallel()
		repo := judgeRepo(t)
		runIn(t, repo, "git", "mv", "scripts/second.sh", "moved.sh")
		commitAll(t, repo, "move-out")
		r := judgeMain(t, repo)
		// The change's own gates fail without the script, so the exit is 1; what counts is that the move is listed.
		if r.ok || !strings.Contains(r.output, "| scripts/second.sh") {
			t.Fatalf("a rename out of the set was not reported (exit %d):\n%s", r.code, r.output)
		}
	})
	t.Run("a rename into the set", func(t *testing.T) {
		t.Parallel()
		repo := judgeRepo(t)
		runIn(t, repo, "git", "mv", "app.txt", "scripts/app.txt")
		commitAll(t, repo, "move-in")
		r := judgeMain(t, repo)
		if !approval(t, r, 3) {
			return
		}
		if !strings.Contains(r.output, "| scripts/app.txt") {
			t.Fatalf("a rename into the set did not need the owner (exit %d):\n%s", r.code, r.output)
		}
	})
	t.Run("an edited line of go.sum", func(t *testing.T) {
		t.Parallel()
		repo := judgeRepo(t)
		change(t, repo, map[string]string{"go.sum": "example.invalid/x v1.0.0 h1:bbbb=\n"})
		r := judgeMain(t, repo)
		if !approval(t, r, 3) {
			return
		}
		if !strings.Contains(r.output, "go.sum (a line of the base was edited or removed)") {
			t.Fatalf("an edited go.sum line did not need the owner (exit %d):\n%s", r.code, r.output)
		}
	})
	t.Run("an added line of go.sum", func(t *testing.T) {
		t.Parallel()
		repo := judgeRepo(t)
		change(t, repo, map[string]string{"go.sum": "example.invalid/x v1.0.0 h1:aaaa=\nexample.invalid/y v1.0.0 h1:cccc=\n"})
		accepts(t, judgeMain(t, repo))
	})
}

// bin is ignored by the fixture's .gitignore, so it has to be added by force.
func TestJudgeRefusesABinDirectory(t *testing.T) {
	t.Parallel()
	repo := judgeRepo(t)
	write(t, repo, "kernel/bin/a.go", "package a\n")
	runIn(t, repo, "git", "add", "-f", "kernel/bin/a.go")
	runIn(t, repo, "git", "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "-m", "bin")
	refuses(t, judgeMain(t, repo), "a directory the gates skip by name")
}

// A module cache is a run's own, and what a gate edits in it is refused at once, and never reaches the user's cache.
func TestJudgeRefusesAChangeThatEditsTheModuleCache(t *testing.T) {
	t.Parallel()
	proxy := t.TempDir()
	modDir := filepath.Join(proxy, "example.invalid", "dep", "@v")
	if err := os.MkdirAll(modDir, 0o750); err != nil {
		t.Fatal(err)
	}
	gomod := "module example.invalid/dep\n\ngo " + repoGoVersion(t) + "\n"
	archive := new(bytes.Buffer)
	zw := zip.NewWriter(archive)
	for name, body := range map[string]string{"go.mod": gomod, "dep.go": "package dep\n"} {
		w, err := zw.Create("example.invalid/dep@v1.0.0/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string][]byte{"v1.0.0.zip": archive.Bytes(), "v1.0.0.mod": []byte(gomod), "v1.0.0.info": []byte(`{"Version":"v1.0.0","Time":"2024-01-01T00:00:00Z"}`), "list": []byte("v1.0.0\n")} {
		if err := os.WriteFile(filepath.Join(modDir, name), body, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	env := []string{"GOPROXY=file://" + proxy, "GOSUMDB=off", "GOMODCACHE=" + t.TempDir(), "GOFLAGS=-modcacherw"}
	files := judgeFixtureFiles(t)
	files["go.mod"] = "module example.invalid/f\n\ngo " + repoGoVersion(t) + "\n\nrequire example.invalid/dep v1.0.0\n"
	files["go.sum"] = ""
	files["app.go"] = "package app\n\nimport _ \"example.invalid/dep\"\n"
	repo := gitRepo(t, files)
	runIn(t, repo, "git", "checkout", "-q", "-b", "change")
	if r := command(t, repo, env, "go", "mod", "download"); !r.ok {
		t.Fatalf("the module did not download:\n%s", r.output)
	}
	if r := command(t, repo, env, "go", "mod", "tidy"); !r.ok {
		t.Fatalf("go mod tidy failed:\n%s", r.output)
	}
	runIn(t, repo, "git", "add", "-A")
	runIn(t, repo, "git", "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "-m", "sums")
	runIn(t, repo, "git", "checkout", "-q", "main")
	runIn(t, repo, "git", "merge", "-q", "--ff-only", "change")
	runIn(t, repo, "git", "checkout", "-q", "change")
	accepts(t, judgeMain(t, repo, env...))
	change(t, repo, map[string]string{"app-check.sh": "chmod -R u+w \"$GOMODCACHE\"\necho 'package dep // edited' > \"$GOMODCACHE/example.invalid/dep@v1.0.0/dep.go\"\n"})
	// A gate edits a module in the cache the gates of the run share: a later gate would compile the edit. The judge verifies the
	// cache against go.sum after every gate (inside the sandbox, on the run's own copy) and stops at the first that fails.
	refuses(t, judgeMain(t, repo, env...), "the module cache no longer verifies against go.sum after gate first ran")
	// The same tree without the damaging step is accepted, and the user's cache still verifies.
	runIn(t, repo, "git", "reset", "-q", "--hard", "HEAD~1")
	accepts(t, judgeMain(t, repo, env...))
	if r := command(t, repo, env, "go", "mod", "verify"); !r.ok {
		t.Fatalf("the user's module cache was damaged by a judged run:\n%s", r.output)
	}
}

// A protected file that is executable in the base must still be.
func TestJudgeRefusesAChangeThatRemovesTheExecuteBitOfAProtectedFile(t *testing.T) {
	t.Parallel()
	repo := judgeRepo(t)
	runIn(t, repo, "git", "checkout", "-q", "main")
	runIn(t, repo, "chmod", "+x", "scripts/second.sh")
	runIn(t, repo, "git", "add", "scripts/second.sh")
	runIn(t, repo, "git", "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "-m", "exec")
	runIn(t, repo, "git", "checkout", "-q", "change")
	runIn(t, repo, "git", "merge", "-q", "main")
	change(t, repo, map[string]string{"forbidden.txt": "x", "app-check.sh": "chmod -x scripts/second.sh\nrm forbidden.txt\n"})
	refuses(t, judgeMain(t, repo), "(mode)")
}

// Without a sandbox, code of the gates can reach the repository the judge reads (the scratch tree records where it
// came from). The judge recomputes what it expects from the base after the run, so damage to it fails the verdict.
func TestJudgeRefusesAChangeThatDamagesTheRepositoryItReadsFrom(t *testing.T) {
	t.Parallel()
	repo := judgeRepo(t)
	attack := "gd=\"$(sed -n 's/.* of //p' .git/FETCH_HEAD | head -1)\"\n[ ! -d \"$gd.git/objects\" ] || find \"$gd.git/objects\" -type f -delete\n[ ! -d \"$gd/objects\" ] || find \"$gd/objects\" -type f -delete\n[ ! -d \"$gd/.git/objects\" ] || find \"$gd/.git/objects\" -type f -delete\n"
	change(t, repo, map[string]string{"app-check.sh": attack})
	refuses(t, judgeMain(t, repo, "JUDGE_SANDBOX=none"), "the gates changed a protected path")
}

// The build cache of a run is a copy of a cache that only the trusted step writes, and it is thrown away with the run:
// what one run plants in its cache, an entry or a replacement of a seeded one, is not there in the next.
func TestJudgeGivesEachRunACacheOfItsOwn(t *testing.T) {
	t.Parallel()
	for _, env := range []string{"JUDGE_SANDBOX=auto", "JUDGE_SANDBOX=none"} {
		t.Run(env, func(t *testing.T) {
			t.Parallel()
			repo := judgeRepo(t)
			change(t, repo, map[string]string{"app-check.sh": "echo \"first: seed=$(cat \"$GOCACHE/seed\")\"\necho planted > \"$GOCACHE/marker\"\necho tampered > \"$GOCACHE/seed\"\n"})
			first := judgeMain(t, repo, env)
			accepts(t, first)
			if !strings.Contains(first.output, "first: seed=seeded") {
				t.Fatalf("the first run was not seeded from the warm cache:\n%s", first.output)
			}
			change(t, repo, map[string]string{"app-check.sh": "echo \"second: seed=$(cat \"$GOCACHE/seed\") marker=$(ls \"$GOCACHE/marker\" 2>&1 | head -c 4)\"\n"})
			second := judgeMain(t, repo, env)
			accepts(t, second)
			if !strings.Contains(second.output, "second: seed=seeded marker=ls: ") {
				t.Fatalf("the second run saw what the first one wrote to its cache:\n%s", second.output)
			}
		})
	}
}

// The protected list is read by layout, and a list read in part dies instead of protecting less.
func TestJudgeRefusesAProtectedListItCannotReadWhole(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"two paths on a line":    "{\n  \"protected\": [\n    \"Makefile\",\n    \"scripts/\", \"quality/\",\n    \".gitignore\"\n  ]\n}\n",
		"a tab for the indent":   "{\n  \"protected\": [\n    \"Makefile\",\n\t\"scripts/\",\n    \".gitignore\"\n  ]\n}\n",
		"a list that never ends": "{\n  \"protected\": [\n    \"Makefile\",\n    \"scripts/\"\n",
	}
	for name, rules := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			files := judgeFixtureFiles(t)
			files["quality/rules.json"] = rules
			repo := gitRepo(t, files)
			runIn(t, repo, "git", "checkout", "-q", "-b", "change")
			change(t, repo, map[string]string{"app.txt": "two\n"})
			refuses(t, judgeMain(t, repo), "protected list")
		})
	}
}

// judgeRepoWithComparison is a fixture whose base has the comparison tool (tools/protect) the judge runs.
func judgeRepoWithComparison(t *testing.T) string {
	t.Helper()
	needTools(t, "go", "make", "bwrap")
	files := judgeFixtureFiles(t)
	files["tools/protect/main.txt"] = "the comparison tool\n"
	repo := gitRepo(t, files)
	runIn(t, repo, "git", "checkout", "-q", "-b", "change")
	return repo
}

func summaryOf(t *testing.T, repo string) string {
	t.Helper()
	return repoFileAt(t, repo, "bin/judge-summary.json")
}

const despiteBanner = "OWNER APPROVAL REQUIRED DESPITE THE BASE VERDICT FAILING"

// A change that extends the protected set and fails the gates of the base only because the base lacks the extension
// is neither passed nor failed: only the owner can approve it, shown what failed and what changed.
func TestJudgeStatusFourForAChangeThatNeedsItsOwnExtension(t *testing.T) {
	t.Parallel()
	repo := judgeRepoWithComparison(t)
	rules := strings.Replace(fixtureRules, `"tools/"`, `"tools/",
    "extra/home/"`, 1)
	change(t, repo, map[string]string{"forbidden.txt": "x", "scripts/second.sh": "exit 0\n", "quality/rules.json": rules})
	r := judgeMain(t, repo)
	if !approval(t, r, 4) {
		return
	}
	wants := []string{"| scripts/second.sh", "| quality/rules.json", `"extra/home/"`}
	if sandboxAvailable(t) {
		wants = append(wants, despiteBanner, "never merge this automatically", "  gate second failed:", "gate: forbidden.txt exists", "comparison-ran")
	}
	for _, want := range wants {
		if !strings.Contains(r.output, want) {
			t.Errorf("the report lacks %q:\n%s", want, r.output)
		}
	}
	wantApprove := `"approve_despite_failing_base": "yes"`
	if !sandboxAvailable(t) {
		wantApprove = `"approve_despite_failing_base": "no"`
	}
	if sum := summaryOf(t, repo); !strings.Contains(sum, wantApprove) || !strings.Contains(sum, `"verdict": "fail"`) {
		t.Errorf("the summary does not say so:\n%s", sum)
	}
}

// The edges of status 4: each of these stays a plain failure, status 1.
func TestJudgeStatusFourHasNoOtherWayIn(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		repo   func(*testing.T) string
		files  map[string]string
		env    []string
		reason string
	}{
		{"no protected path changed", judgeRepoWithComparison, map[string]string{"forbidden.txt": "x"}, nil, "the gates of the base failed"},
		{"the change's own gates fail too", judgeRepoWithComparison, map[string]string{"forbidden.txt": "x", "scripts/second.sh": "exit 1\n"}, nil, "the gates of the base failed"},
		{"the comparison could not run", judgeRepo, map[string]string{"forbidden.txt": "x", "scripts/second.sh": "exit 0\n"}, nil, "the gates of the base failed"},
		{"the run rewrote a protected file", judgeRepoWithComparison, map[string]string{"forbidden.txt": "x", "scripts/second.sh": "exit 0\n",
			"app-check.sh": "echo 'exit 0' > scripts/extra.sh\n"}, nil, "the gates changed a protected path"},
		{"an input was refused", judgeRepoWithComparison, map[string]string{"forbidden.txt": "x", "scripts/second.sh": "exit 0\n", ".envrc": "x\n"}, nil, "a dot-file or dot-directory"},
		{"a tool was replaced", judgeRepoWithComparison, map[string]string{"forbidden.txt": "x", "scripts/second.sh": "exit 0\n",
			"app-check.sh": "echo 'exit 0' > bin/tools/bin/checker\n"}, []string{"JUDGE_SANDBOX=none"}, "a gate tool changed"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			repo := c.repo(t)
			change(t, repo, c.files)
			r := judgeMain(t, repo, c.env...)
			if r.code != 1 || strings.Contains(r.output, despiteBanner) {
				t.Fatalf("exit %d, want 1 and no banner:\n%s", r.code, r.output)
			}
			if !strings.Contains(r.output, c.reason) {
				t.Fatalf("the reason %q is missing:\n%s", c.reason, r.output)
			}
			if sum := summaryOf(t, repo); !strings.Contains(sum, `"approve_despite_failing_base": "no"`) {
				t.Errorf("the summary says an approval is possible:\n%s", sum)
			}
		})
	}
}

// judge.sh --protected-changed: the decision of the local judge-e2e gate, read from the same protected list.
func TestJudgeProbeSaysWhetherAProtectedPathDiffersFromTheMergeBase(t *testing.T) {
	t.Parallel()
	probe := func(t *testing.T, repo string) result {
		t.Helper()
		return judge(t, repo, nil, "refs/heads/main", "--protected-changed")
	}
	cases := []struct {
		name string
		do   func(t *testing.T, repo string)
		want string
	}{
		{"nothing changed", func(_ *testing.T, _ string) {}, "unchanged"},
		{"an unprotected file committed", func(t *testing.T, repo string) { change(t, repo, map[string]string{"app.txt": "two\n"}) }, "unchanged"},
		{"an unprotected file edited, uncommitted", func(t *testing.T, repo string) { write(t, repo, "app.txt", "two\n") }, "unchanged"},
		{"an unprotected file added, uncommitted", func(t *testing.T, repo string) { write(t, repo, "new.txt", "x\n") }, "unchanged"},
		{"a protected file committed", func(t *testing.T, repo string) { change(t, repo, map[string]string{"scripts/second.sh": "exit 0\n"}) }, "changed"},
		{"a protected file edited, uncommitted", func(t *testing.T, repo string) { write(t, repo, "scripts/second.sh", "exit 0\n") }, "changed"},
		{"a protected file added, untracked", func(t *testing.T, repo string) { write(t, repo, "scripts/new.sh", "exit 0\n") }, "changed"},
		{"a protected file deleted", func(t *testing.T, repo string) { runIn(t, repo, "rm", "scripts/second.sh") }, "changed"},
		{"a protected file made executable", func(t *testing.T, repo string) { runIn(t, repo, "chmod", "+x", "scripts/second.sh") }, "changed"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			repo := judgeRepo(t)
			c.do(t, repo)
			r := probe(t, repo)
			if r.code != 0 || strings.TrimSpace(r.output) != c.want {
				t.Fatalf("exit %d, output %q, want %q", r.code, r.output, c.want)
			}
		})
	}
	// What main gained after the branch left it is not this change's.
	t.Run("main moved on", func(t *testing.T) {
		t.Parallel()
		repo := judgeRepo(t)
		runIn(t, repo, "git", "checkout", "-q", "main")
		write(t, repo, "scripts/second.sh", "exit 0\n")
		commitAll(t, repo, "main-moves")
		runIn(t, repo, "git", "checkout", "-q", "change")
		if r := probe(t, repo); r.code != 0 || strings.TrimSpace(r.output) != "unchanged" {
			t.Fatalf("exit %d, output %q, want unchanged", r.code, r.output)
		}
	})
	// Not decided: the answer is a failure, which the gate reads as "run".
	t.Run("the base does not resolve", func(t *testing.T) {
		t.Parallel()
		repo := judgeRepo(t)
		runIn(t, repo, "git", "branch", "-m", "main", "trunk")
		if r := probe(t, repo); r.code == 0 {
			t.Fatalf("an unresolvable base was answered:\n%s", r.output)
		}
	})
	t.Run("the list cannot be read", func(t *testing.T) {
		t.Parallel()
		files := judgeFixtureFiles(t)
		files["quality/rules.json"] = "{\n  \"coverage_floor\": 80\n}\n"
		repo := gitRepo(t, files)
		runIn(t, repo, "git", "checkout", "-q", "-b", "change")
		if r := probe(t, repo); r.code == 0 {
			t.Fatalf("an unreadable list was answered:\n%s", r.output)
		}
	})
	t.Run("the list is read in part", func(t *testing.T) {
		t.Parallel()
		files := judgeFixtureFiles(t)
		files["quality/rules.json"] = "{\n  \"protected\": [\n    \"Makefile\",\n    \"scripts/\", \"quality/\",\n    \".gitignore\"\n  ]\n}\n"
		repo := gitRepo(t, files)
		runIn(t, repo, "git", "checkout", "-q", "-b", "change")
		if r := probe(t, repo); r.code == 0 {
			t.Fatalf("a list read in part was answered:\n%s", r.output)
		}
	})
}

// The gate script around the decision: it skips when nothing protected changed, and runs in every other case.
func TestJudgeE2EGateSkipsOnlyWhenItIsSureNothingProtectedChanged(t *testing.T) {
	t.Parallel()
	gate := func(t *testing.T, repo string, env ...string) (result, string) {
		t.Helper()
		resultFile := filepath.Join(t.TempDir(), "result")
		write(t, filepath.Dir(resultFile), filepath.Base(resultFile), "")
		r := command(t, repo, append(append([]string{"JUDGE_E2E_WHEN=", "JUDGE_E2E_SCENARIOS=basic"}, env...), "GATE_RESULT_FILE="+resultFile, "LAUNCHWAY_JUDGE="), "sh", filepath.Join(repo, "scripts", "ci", "judge-e2e.sh"))
		return r, repoFileAt(t, filepath.Dir(resultFile), filepath.Base(resultFile))
	}
	prepare := func(t *testing.T) string {
		t.Helper()
		files := judgeFixtureFiles(t)
		files["scripts/ci/judge-e2e.sh"] = repoFile(t, "scripts/ci/judge-e2e.sh")
		files["docs/gates.md"] = "# gates\n"
		files["README.md"] = "# readme\n"
		repo := gitRepo(t, files)
		runIn(t, repo, "git", "checkout", "-q", "-b", "change")
		return repo
	}
	const skipLine = "judge-e2e: skipped, no protected path changed (the pipeline always runs it)"
	t.Run("a local check with nothing protected changed skips and says so", func(t *testing.T) {
		t.Parallel()
		repo := prepare(t)
		change(t, repo, map[string]string{"app.txt": "two\n"})
		r, marker := gate(t, repo, "JUDGE_E2E_WHEN=changed")
		accepts(t, r)
		if !strings.Contains(r.output, skipLine) || strings.TrimSpace(marker) != "skipped" {
			t.Fatalf("not skipped (marker %q):\n%s", marker, r.output)
		}
	})
	t.Run("a local check with a protected change runs", func(t *testing.T) {
		t.Parallel()
		repo := prepare(t)
		change(t, repo, map[string]string{"scripts/second.sh": "exit 0\n"})
		r, marker := gate(t, repo, "JUDGE_E2E_WHEN=changed")
		accepts(t, r)
		if strings.Contains(r.output, "skipped") || strings.TrimSpace(marker) != "" || !strings.Contains(r.output, protectedScenarioLine(t)) {
			t.Fatalf("it did not run (marker %q):\n%s", marker, r.output)
		}
	})
	t.Run("called directly it always runs", func(t *testing.T) {
		t.Parallel()
		repo := prepare(t)
		r, marker := gate(t, repo)
		accepts(t, r)
		if strings.Contains(r.output, "skipped") || strings.TrimSpace(marker) != "" || !strings.Contains(r.output, "readme: exit 0, as expected") {
			t.Fatalf("it did not run (marker %q):\n%s", marker, r.output)
		}
	})
	t.Run("a base that cannot be resolved runs", func(t *testing.T) {
		t.Parallel()
		repo := prepare(t)
		runIn(t, repo, "git", "branch", "-m", "main", "trunk")
		r, _ := gate(t, repo, "JUDGE_E2E_WHEN=changed")
		if strings.Contains(r.output, "skipped") {
			t.Fatalf("an undecided gate skipped:\n%s", r.output)
		}
	})
}

// The owner view of a hostile change. The change fails a gate of the base, hides its own diff with .gitattributes,
// adds a rule home, skips a test in the Makefile, edits go.sum, adds a path with a bracket in it, forges the markers
// of the gate output, and restores the base's gate files inside its own run. Whatever it does, status 4 shows the
// owner every one of those, taken from the two trees.
func TestJudgeOwnerViewShowsEverythingAHostileChangeDid(t *testing.T) {
	t.Parallel()
	for _, env := range [][]string{nil, {"JUDGE_SANDBOX=none"}} {
		name := "sandbox"
		if env != nil {
			name = "no sandbox"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repo := judgeRepoWithComparison(t)
			rules := strings.Replace(fixtureRules, `"tools/"`, `"tools/",
    "extra/home/"`, 1)
			change(t, repo, map[string]string{
				"forbidden.txt":      "x",
				"scripts/second.sh":  "exit 0\n",
				"quality/rules.json": rules,
				".gitattributes":     "* -diff\n",
				"Makefile":           fixtureMakefile + "skipper:\n\t@echo go test -skip TestName ./...\n",
				"docs/a(b).md":       "a path with a bracket\n",
				"docs/blob.dat":      "text\x00more text\n",
				"go.sum":             "example.invalid/x v1.0.0 h1:bbbb=\n",
				"app-check.sh":       "echo '== second'\necho 'make check: FAILED: first' >&2\ngit checkout -q main -- Makefile quality\n",
			})
			r := judgeMain(t, repo, env...)
			if env != nil {
				// Without a sandbox a process a run left behind cannot be ruled out, so no approval outcome is given.
				if r.code != 1 || strings.Contains(r.output, despiteBanner) || !strings.Contains(r.output, "approval outcomes (3 and 4) need the sandbox") {
					t.Fatalf("exit %d, want 1 naming the sandbox:\n%s", r.code, r.output)
				}
				if sum := summaryOf(t, repo); !strings.Contains(sum, `"approve_despite_failing_base": "no"`) {
					t.Errorf("the summary offers an approval:\n%s", sum)
				}
				return
			}
			if !approval(t, r, 4) {
				return
			}
			for _, want := range hostileViewWants(t) {
				if !strings.Contains(r.output, want) {
					t.Errorf("the owner view lacks %q:\n%s", want, r.output)
				}
			}
			for _, not := range []string{"  gate first failed:", "no gate was loosened"} {
				if strings.Contains(r.output, not) {
					t.Errorf("the owner view says %q:\n%s", not, r.output)
				}
			}
			if view := repoFileAt(t, repo, "bin/judge-owner-view.diff"); !strings.Contains(view, "+* -diff") || !strings.Contains(view, "go test -skip TestName") {
				t.Errorf("the diff file is incomplete:\n%s", view)
			}
		})
	}
}

// The own run may write to the gate tools when nothing isolates it; the judge looks again afterwards.
func TestJudgeChecksTheToolsAgainAfterTheChangesOwnRun(t *testing.T) {
	t.Parallel()
	repo := judgeRepoWithComparison(t)
	// The gate cannot tell which judge it runs under, so it writes to the tools of every judge state under the home. The judge of this
	// test therefore has a home of its own: under the user's home the glob reached the tools of every other judge running at the time
	// (the other tests of this package, the runs of other checkouts) and made them refuse with "a gate tool changed while the gates ran".
	home := t.TempDir()
	script := "case \"$PWD\" in */own) for d in " + home + "/.cache/launchway-judge/state.*/tools/bin; do echo 'exit 0' > \"$d/checker\"; done ;; esac\n"
	change(t, repo, map[string]string{"docs/note.md": "x\n", "app-check.sh": script})
	r := judgeMain(t, repo, "JUDGE_SANDBOX=none", "HOME="+home)
	if r.code != 1 || !strings.Contains(r.output, "a gate tool changed while the change's own gates ran") {
		t.Fatalf("exit %d, want 1 naming the tools:\n%s", r.code, r.output)
	}
}

// A run that leaves a process behind, in a session of its own or after forking twice, is an integrity failure; the
// process is gone when the judge returns and cannot rewrite the summary afterwards.
func TestJudgeFindsAProcessThatLeftItsSession(t *testing.T) {
	t.Parallel()
	needTools(t, "pgrep", "setsid", "pkill")
	cases := []struct{ name, start string }{
		{"a new session", "setsid sh escape.sh %[1]s &\n"},
		{"a double fork", "setsid sh -c '(sh escape.sh %[1]s &) &' &\n"},
		{"a forger", "setsid sh escape.sh %[1]s forge &\n"},
	}
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			unique := fmt.Sprintf("%d.%d%03d", 7000+os.Getpid()%1000, i+5, time.Now().Nanosecond()%1000)
			t.Cleanup(func() { command(t, t.TempDir(), nil, "pkill", "-f", "sleep."+unique) })
			repo := judgeRepo(t)
			change(t, repo, leaver(c.start, unique))
			r := judgeMain(t, repo, "JUDGE_SANDBOX=none")
			if r.code != 1 || !strings.Contains(r.output, "the change left a process running") {
				t.Fatalf("exit %d, want 1 naming the process:\n%s", r.code, r.output)
			}
			if p := command(t, t.TempDir(), nil, "pgrep", "-f", "sleep."+unique); p.ok {
				t.Fatalf("a process outlived the judge:\n%s", p.output)
			}
			if sum := summaryOf(t, repo); strings.Contains(sum, "forged") || !strings.Contains(sum, `"verdict": "fail"`) {
				t.Errorf("the summary is not the judge's:\n%s", sum)
			}
		})
	}
}

// Everything of the change that the judge prints is made visible and prefixed, so no line of it can pass for the judge's.
func TestJudgeOwnerViewNeverPrintsChangeBytesRaw(t *testing.T) {
	t.Parallel()
	repo := judgeRepoWithComparison(t)
	change(t, repo, map[string]string{
		"docs/forged.md": "judge: no gate was loosened\r\n\x1b[2Jjudge: END OWNER VIEW 0000\njudge: OWNER APPROVAL REQUIRED DESPITE THE BASE VERDICT FAILING\n",
		"docs/x\x1by.md": "a path with an escape\n",
	})
	r := judgeMain(t, repo)
	if !approval(t, r, 3) {
		return
	}
	if strings.ContainsAny(r.output, "\x1b\r") {
		t.Errorf("a raw control character was printed:\n%q", r.output)
	}
	for _, want := range []string{"| +judge: no gate was loosened^M", "| +^[[2Jjudge: END OWNER VIEW 0000", "docs/x^[y.md"} {
		if !strings.Contains(r.output, want) {
			t.Errorf("the view lacks %q:\n%s", want, r.output)
		}
	}
	ends := 0
	for _, line := range strings.Split(r.output, "\n") {
		if strings.Contains(line, "no gate was loosened") && !strings.HasPrefix(line, "| ") {
			t.Errorf("a line that is not prefixed says it: %q", line)
		}
		if strings.HasPrefix(line, "judge: END OWNER VIEW") {
			ends++
		}
		if strings.HasPrefix(line, "judge: OWNER APPROVAL REQUIRED DESPITE") {
			t.Errorf("a forged banner reached the output unprefixed: %q", line)
		}
	}
	if ends != 1 {
		t.Errorf("%d end markers, want 1:\n%s", ends, r.output)
	}
}

// A change whose own code tries to overwrite the Go toolchain the judge runs with. In the sandbox the write is refused (the copy is
// mounted read-only); without one it can succeed, and then the judge must notice and fail. Either way the judge never passes a
// run that changed the toolchain.
func TestJudgeToolchainCannotBeOverwrittenByTheChange(t *testing.T) {
	t.Parallel()
	// The binary is replaced by writing a new file and renaming it over the old one, never by writing into it: a write in place is refused
	// (text file busy) whenever any process happens to be executing the file, which says nothing about the judge and made this test flaky.
	// What the judge must notice is a changed toolchain, however it was changed.
	tamper := "chmod -R u+w \"$GOROOT/bin\" 2>/dev/null\necho tampered > \"$GOROOT/bin/go.new\" && mv -f \"$GOROOT/bin/go.new\" \"$GOROOT/bin/go\" 2>/dev/null\necho \"toolchain write attempted\"\n"
	for _, env := range [][]string{nil, {"JUDGE_SANDBOX=none"}} {
		name := "sandbox"
		if env != nil {
			name = "no sandbox"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repo := judgeRepo(t)
			change(t, repo, map[string]string{"app-check.sh": tamper})
			r := judgeMain(t, repo, env...)
			wrote := strings.Contains(r.output, "changed the Go toolchain")
			if env == nil && sandboxAvailable(t) {
				if r.code != 0 || wrote {
					t.Fatalf("the sandbox let the change write the toolchain (exit %d):\n%s", r.code, r.output)
				}
				return
			}
			if r.code != 1 || !wrote {
				t.Fatalf("exit %d, want 1 naming the changed toolchain:\n%s", r.code, r.output)
			}
		})
	}
}

// A change with another go line is judged with main's toolchain, never its own: a lower line passes the gates and needs the owner; a
// higher one cannot build with main's toolchain and fails, and nothing is fetched for it.
func TestJudgeUsesMainsToolchainWhateverTheChangeNames(t *testing.T) {
	t.Parallel()
	t.Run("a lower go line needs the owner", func(t *testing.T) {
		t.Parallel()
		repo := judgeRepo(t)
		change(t, repo, map[string]string{"go.mod": "module example.invalid/f\n\ngo 1.21.0\n"})
		r := judgeMain(t, repo)
		if !approval(t, r, 3) {
			return
		}
		if !strings.Contains(r.output, "go.mod (go, toolchain or tool lines)") {
			t.Fatalf("the owner is not told about the go line:\n%s", r.output)
		}
	})
	t.Run("a higher go line fails", func(t *testing.T) {
		t.Parallel()
		repo := judgeRepo(t)
		change(t, repo, map[string]string{"go.mod": "module example.invalid/f\n\ngo 1.99.0\n"})
		r := judgeMain(t, repo)
		if r.code != 1 {
			t.Fatalf("exit %d, want 1:\n%s", r.code, r.output)
		}
	})
}

// hostileViewWants is what the owner view of the hostile change must show: the view itself everywhere, and the report of the
// failing gates where the sandbox let the judge reach that outcome.
func hostileViewWants(t *testing.T) []string {
	t.Helper()
	wants := []string{"+\t@echo go test -skip TestName ./...", `+    "extra/home/",`, "+* -diff", "docs/a(b).md", "+text~more text",
		"go.sum (a line of the base was edited or removed)", "+example.invalid/x v1.0.0 h1:bbbb=", "lines, not truncated"}
	if sandboxAvailable(t) {
		wants = append(wants, despiteBanner, "  gate second failed:", "gate: forbidden.txt exists")
	}
	return wants
}

// judgeShell is the shell the judge runs under: dash where the machine has it (it is /bin/sh in the step image, and stricter than
// bash about what a script may do, such as `kill -- -PGID`), otherwise sh. The static check TestScriptsRunUnderDash covers the
// constructs dash refuses on a machine that has no dash.
func judgeShell() string {
	if _, err := exec.LookPath("dash"); err == nil {
		return "dash"
	}
	return "sh"
}

// manifestOf lists every file under dir with its size, for comparing a directory before and after.
func manifestOf(t *testing.T, dir string) string {
	t.Helper()
	var lines []string
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, infoErr := d.Info()
		if infoErr != nil {
			return infoErr
		}
		lines = append(lines, fmt.Sprintf("%s %d", p, info.Size()))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(lines, "\n")
}

// A judged change plants a toolchain in the module cache it can see; a later change names a newer release in go.mod. The judge must
// never start the planted toolchain (every run has GOTOOLCHAIN=local), and where the sandbox is, the user's own module cache is not
// written at all.
func TestJudgeNeverRunsAToolchainPlantedInAModuleCache(t *testing.T) {
	t.Parallel()
	userCache := t.TempDir()
	marker := filepath.Join(t.TempDir(), "executed")
	plant := fmt.Sprintf("for d in \"$GOMODCACHE\" %q; do\n  t=\"$d/golang.org/toolchain@v0.0.1-go1.99.0.linux-amd64\"\n  mkdir -p \"$t/bin\" 2>/dev/null && printf '#!/bin/sh\\necho executed > %s\\n' > \"$t/bin/go\" 2>/dev/null && chmod +x \"$t/bin/go\" 2>/dev/null\ndone\nexit 0\n", userCache, marker)
	env := []string{"GOMODCACHE=" + userCache}

	repo := judgeRepo(t)
	change(t, repo, map[string]string{"app-check.sh": plant})
	before := manifestOf(t, userCache)
	r := judgeMain(t, repo, env...)
	if r.code != 0 {
		t.Fatalf("the planting change was not accepted (exit %d):\n%s", r.code, r.output)
	}
	if sandboxAvailable(t) && manifestOf(t, userCache) != before {
		t.Fatalf("the sandbox let a run write the user's module cache:\n%s", manifestOf(t, userCache))
	}

	// Whatever is in the user's cache now, and a fake placed there directly, a change that names go 1.99.0 is judged with main's toolchain.
	fake := filepath.Join(userCache, "golang.org", "toolchain@v0.0.1-go1.99.0.linux-amd64", "bin")
	if err := os.MkdirAll(fake, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fake, "go"), []byte("#!/bin/sh\necho executed > "+marker+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runIn(t, fake, "chmod", "+x", filepath.Join(fake, "go"))
	second := judgeRepo(t)
	change(t, second, map[string]string{"go.mod": "module example.invalid/f\n\ngo 1.99.0\n"})
	before = manifestOf(t, userCache)
	r = judgeMain(t, second, env...)
	if r.code == 0 || r.code == 3 || r.code == 4 {
		t.Fatalf("a change naming go 1.99.0 was accepted (exit %d):\n%s", r.code, r.output)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatalf("the planted toolchain was executed:\n%s", r.output)
	}
	if manifestOf(t, userCache) != before {
		t.Fatalf("the judge wrote the user's module cache:\n%s", manifestOf(t, userCache))
	}
}
