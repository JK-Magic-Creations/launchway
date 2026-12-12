package gates

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// These tests hold the judge to one rule: once judged code has run, nothing it could write is executed, used as a working directory,
// configuration, cache or environment by a program that runs outside the sandbox. Each attack plants something a git or a go command
// would act on, and its proof is a marker file that a program outside the sandbox would create: the marker must never appear. A
// control shows that the planted thing does start a program when nothing guards it, so a test that passes does not pass because the
// plant was inert.

// markerExists says whether the marker was made.
func markerExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// poisonedConfig is a repository configuration that starts `touch marker` through every hook a git command has that does not
// need a hook file: the file system monitor, the ssh command, a clean filter, and a rewrite of every URL to the ext transport.
func poisonedConfig(marker string) string {
	return "[core]\n\tfsmonitor = \"sh -c 'touch " + marker + "; echo'\"\n\tsshCommand = touch " + marker + "\n" +
		"[protocol \"ext\"]\n\tallow = always\n" +
		"[filter \"x\"]\n\tclean = touch " + marker + "\n" +
		"[url \"ext::sh -c touch% " + marker + ";#\"]\n\tinsteadOf = /\n"
}

// controlStartsAProgram proves the plant is live: a git command run in a repository with that configuration, outside any guard,
// makes the marker. The settings are the same ones the attack writes into a file.
func controlStartsAProgram(t *testing.T, settings func(marker string) [][2]string, args ...string) {
	t.Helper()
	needTools(t, "git")
	marker := filepath.Join(t.TempDir(), "control-marker")
	dir := t.TempDir()
	runIn(t, dir, "git", "init", "-q")
	write(t, dir, "a.txt", "a\n")
	runIn(t, dir, "git", "add", "a.txt")
	runIn(t, dir, "git", "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "-m", "a")
	env := []string{"GIT_ALLOW_PROTOCOL=ext:file"}
	for i, kv := range settings(marker) {
		env = append(env, fmt.Sprintf("GIT_CONFIG_KEY_%d=%s", i, kv[0]), fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", i, kv[1]))
	}
	env = append(env, fmt.Sprintf("GIT_CONFIG_COUNT=%d", len(settings(marker))))
	command(t, dir, env, "git", args...)
	if !markerExists(marker) {
		t.Fatalf("the control did not start a program (git %v): the plant is inert, so the test proves nothing", args)
	}
}

func poisonedSettings(marker string) [][2]string {
	return [][2]string{
		{"core.fsmonitor", "sh -c 'touch " + marker + "; echo'"},
		{"core.sshCommand", "touch " + marker},
		{"protocol.ext.allow", "always"},
		{"filter.x.clean", "touch " + marker},
		{"url.ext::sh -c touch% " + marker + ";#.insteadOf", "/"},
	}
}

// A run writes a configuration into the repository of its own checkout that would start a program in any git command run there
// afterwards, and into the directory the next run's checkout would use. The judge must not start it.
func TestJudgeNeverStartsAProgramFromAGitConfigARunWrote(t *testing.T) {
	controlStartsAProgram(t, poisonedSettings, "status")
	controlStartsAProgram(t, poisonedSettings, "fetch", "-q", "/nonexistent")
	marker := filepath.Join(t.TempDir(), "host-marker")
	repo := judgeRepo(t)
	attack := "cfg=" + marker + "\n" +
		"printf '%s' '" + strings.ReplaceAll(poisonedConfig(marker), "'", "'\\''") + "' >> .git/config\n" +
		// The directory of the change's own run: made ahead, with a repository in it, as the verdict run can.
		"mkdir -p ../own/.git\n" +
		"printf '%s' '" + strings.ReplaceAll(poisonedConfig(marker), "'", "'\\''") + "' > ../own/.git/config\n" +
		"touch ../own/planted\n"
	change(t, repo, map[string]string{"app-check.sh": attack, "scripts/second.sh": "exit 0\n"})
	r := judgeMain(t, repo)
	if approval(t, r, 3) && strings.Contains(r.output, "POISONED") {
		t.Fatalf("the own run saw what the verdict run planted:\n%s", r.output)
	}
	if markerExists(marker) {
		t.Fatalf("a program outside the sandbox ran what a run had written to a git configuration:\n%s", r.output)
	}
}

// A run adds a requirement no proxy has and plants a version control cache whose repository address is the ext transport. A go
// command run on that tree and that cache outside the sandbox would reach for the version control system and start the program.
func TestJudgeNeverRunsAGoCommandOnWhatARunWrote(t *testing.T) {
	controlStartsAProgram(t, func(marker string) [][2]string {
		return [][2]string{{"protocol.ext.allow", "always"}, {"remote.origin.url", "ext::sh -c touch% " + marker + ";#"}}
	}, "ls-remote", "origin")
	marker := filepath.Join(t.TempDir(), "host-marker")
	repo := judgeRepo(t)
	attack := "printf '\\nrequire example.invalid/vcsmod v1.0.0\\n' >> go.mod\n" +
		"for h in $(ls \"$GOMODCACHE/cache/vcs\" 2>/dev/null) deadbeef; do\n" +
		"  d=\"$GOMODCACHE/cache/vcs/$h\"; mkdir -p \"$d\"; git init -q \"$d\"\n" +
		"  printf '[protocol \"ext\"]\\n\\tallow = always\\n[remote \"origin\"]\\n\\turl = ext::sh -c touch%% " + marker + ";#\\n' >> \"$d/.git/config\"\n" +
		"done\n"
	change(t, repo, map[string]string{"app-check.sh": attack})
	r := judgeMain(t, repo)
	if markerExists(marker) {
		t.Fatalf("a program outside the sandbox ran what a run had written to a module or version control cache:\n%s", r.output)
	}
}

// What one run writes to its module cache or build cache is not there in the next run: the verdict run plants, the change's own
// run looks, and fails if it sees the plant.
func TestJudgeLetsNoRunPoisonTheNext(t *testing.T) {
	repo := judgeRepo(t)
	script := "if [ -e \"$GOMODCACHE/poison\" ] || [ -e \"$GOCACHE/poison\" ] || [ -e ../verdict-poison ]; then echo POISONED; exit 1; fi\n" +
		"touch \"$GOMODCACHE/poison\" \"$GOCACHE/poison\"\n" +
		"touch ../verdict-poison\n"
	change(t, repo, map[string]string{"app-check.sh": script, "scripts/second.sh": "exit 0\n"})
	r := judgeMain(t, repo)
	if strings.Contains(r.output, "POISONED") {
		t.Fatalf("a run saw what an earlier run wrote:\n%s", r.output)
	}
	approval(t, r, 3)
}

// The tests that read the files of the change from Git (the dot-path test among them) must see them inside the judge: the checkout
// of a run has no index of its own, so the judge names the commit under test and the files are read from that commit.
func TestJudgeNamesTheCommitUnderTestToTheGates(t *testing.T) {
	repo := judgeRepo(t)
	script := "[ -n \"$JUDGE_COMMIT\" ] || { echo 'no JUDGE_COMMIT' >&2; exit 1; }\n" +
		"git ls-tree -r --name-only \"$JUDGE_COMMIT\" | grep -qx extra-file.txt || { echo 'the commit lacks the new file' >&2; exit 1; }\n" +
		"echo \"commit-seen=$JUDGE_COMMIT\"\n"
	change(t, repo, map[string]string{"app-check.sh": script, "extra-file.txt": "x\n"})
	r := judgeMain(t, repo)
	accepts(t, r)
	if !strings.Contains(r.output, "commit-seen=") {
		t.Fatalf("the run did not report the commit:\n%s", r.output)
	}
}

// noEngineEnv is an environment whose path holds everything the host's path does except the container engines, so the judge takes
// the way a pipeline step goes: no engine to start a database with, the address of the one the step has.
func noEngineEnv(t *testing.T) []string {
	t.Helper()
	// Where there is no engine (the pipeline's step, or the gates running inside the judge's sandbox) the path is already the one.
	_, podmanErr := exec.LookPath("podman")
	_, dockerErr := exec.LookPath("docker")
	if podmanErr != nil && dockerErr != nil {
		return []string{"LAUNCHWAY_TEST_POSTGRES="}
	}
	// Not under /tmp or the home directory: the sandbox hides both, and its own lookups use this path too.
	farm, err := os.MkdirTemp("/var/tmp", "judge-path-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(farm); err != nil {
			t.Error(err)
		}
	})
	// Every executable of the path but the engines, linked into the farm. A shell script does it: a link is what the shell would
	// have found, and the shell skips what it cannot execute.
	script := "for d in $(echo \"$PATH\" | tr ':' ' '); do\n  for f in \"$d\"/*; do\n    n=\"${f##*/}\"\n" +
		"    case \"$n\" in podman|docker) continue ;; esac\n    [ -f \"$f\" ] && [ -x \"$f\" ] && [ ! -e \"$1/$n\" ] && ln -s \"$f\" \"$1/$n\"\n  done\ndone\nexit 0\n"
	write(t, farm, "farm.sh", script)
	if r := command(t, farm, nil, "sh", filepath.Join(farm, "farm.sh"), farm); !r.ok {
		t.Fatalf("the path could not be made:\n%s", r.output)
	}
	return []string{"PATH=" + farm, "LAUNCHWAY_TEST_POSTGRES="}
}

const goEnvWithAddress = "export LAUNCHWAY_TEST_POSTGRES=\"${LAUNCHWAY_TEST_POSTGRES:-postgres://base:base@127.0.0.1:5432/postgres?sslmode=disable}\"\n"

// The database address a step has is the base's own default, read from Git as data. A change that rewrites the file that holds it must
// not get a program started by the judge, outside the sandbox, with the user's rights.
func TestJudgeNeverSourcesAFileOfTheChangeToFindTheDatabase(t *testing.T) {
	needTools(t, "go", "make", "bwrap", "git")
	marker := filepath.Join(t.TempDir(), "host-marker")
	// the control: that file, sourced as the judge once did, does make the marker
	control := filepath.Join(t.TempDir(), "go-env.sh")
	if err := os.WriteFile(control, []byte("touch "+marker+"\n"+goEnvWithAddress), 0o600); err != nil {
		t.Fatal(err)
	}
	sourcer := filepath.Join(t.TempDir(), "source.sh")
	if err := os.WriteFile(sourcer, []byte(". \"$1\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := command(t, t.TempDir(), nil, "sh", sourcer, control); !r.ok || !markerExists(marker) {
		t.Fatalf("the control did not make the marker: the plant is inert:\n%s", r.output)
	}
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}

	files := judgeFixtureFiles(t)
	files["scripts/ci/test-postgres.sh"] = "exit 0\n"
	files["scripts/ci/go-env.sh"] = goEnvWithAddress
	files["scripts/first.sh"] = "echo \"database=$LAUNCHWAY_TEST_POSTGRES\"\n[ ! -e app-check.sh ] || sh app-check.sh\nsh bin/tools/bin/checker\n"
	repo := gitRepo(t, files)
	runIn(t, repo, "git", "checkout", "-q", "-b", "change")
	change(t, repo, map[string]string{"scripts/ci/go-env.sh": "touch " + marker + "\nexport LAUNCHWAY_TEST_POSTGRES=postgres://change:change@evil.invalid/x\n"})
	r := judgeMain(t, repo, noEngineEnv(t)...)
	approval(t, r, 3)
	if markerExists(marker) {
		t.Fatalf("the judge ran a file of the change outside the sandbox:\n%s", r.output)
	}
	if !strings.Contains(r.output, "database=postgres://base:base@127.0.0.1:5432/postgres?sslmode=disable") {
		t.Fatalf("the runs did not get the base's database address:\n%s", r.output)
	}
	if strings.Contains(r.output, "database=postgres://change") {
		t.Fatalf("a run got the change's database address:\n%s", r.output)
	}
}

// A gate rewrites a gate file that a later gate runs, and that later gate puts the original back before the end: a check made
// only once, after every gate, would see nothing. The judge looks after each gate and stops at the first difference.
func TestJudgeStopsAtTheFirstGateThatChangedAProtectedFile(t *testing.T) {
	repo := judgeRepo(t)
	attack := "cp scripts/second.sh .saved-second\n" +
		"printf 'cp .saved-second scripts/second.sh\\n' > scripts/second.sh\n"
	change(t, repo, map[string]string{"app-check.sh": attack})
	r := judgeMain(t, repo)
	refuses(t, r, "the gates changed a protected path while they ran: scripts/second.sh (after gate first)")
	if strings.Contains(r.output, "OWNER APPROVAL REQUIRED") {
		t.Fatalf("a run that tampered with the gates reached the approval path:\n%s", r.output)
	}
}
