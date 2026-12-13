package e2e_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/proc"
)

// shellJudge runs this repository's scripts/ci/judge.sh, as the pipeline runs it today, in repo.
func shellJudge(t *testing.T, script, repo string) result {
	t.Helper()
	env := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME"), "GIT_ASKPASS=/bin/false", "GIT_TERMINAL_PROMPT=0", "SSH_ASKPASS_REQUIRE=never"}
	res, err := proc.Run(t.Context(), proc.Command{Program: script, Args: []string{"refs/heads/main"}, Dir: repo, Env: env, Timeout: proc.MaxTimeout})
	if err != nil && res.ExitCode <= 0 {
		t.Fatalf("the shell judge did not run: %v\n%s%s", err, res.Stdout, res.Stderr)
	}
	return result{code: res.ExitCode, output: string(res.Stdout) + string(res.Stderr)}
}

// executableCopy is a copy of this repository's judge.sh that can be started by its path.
func executableCopy(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, map[string]string{"judge.sh": rootFile(t, "scripts/ci/judge.sh")})
	path := filepath.Join(dir, "judge.sh")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, info.Mode().Perm()|0o100); err != nil {
		t.Fatal(err)
	}
	return path
}

// writeName is the scenario of a gate whose work writes into the source.
const writeName = "source-write-fails-the-gate"

// sameAndDiffering are the scenarios of the lite fixture that the comparison runs, by name.
func sameAndDiffering() map[string]scenario {
	out := map[string]scenario{}
	for _, s := range basics() {
		out[s.name] = s
	}
	return out
}

// sameScenarios are the scenarios both judges must end with the same status.
func sameScenarios() map[string]scenario {
	same := map[string]scenario{}
	for _, group := range [][]scenario{basics(), ownGateFiles(), protectedPaths(), pinChanges(), despiteEdges(), hostile()} {
		for _, s := range group {
			same[s.name] = s
		}
	}
	for _, name := range []string{"state-out-of-reach", "commit-named", "go-line-higher", "sqlc-inline-plugin", "raw-bytes", writeName} {
		delete(same, name) // they print what differs between the two judges' sandboxes, or name paths only one has
	}
	return same
}

// both judges the same change in two fresh copies of the fixture, with the shell judge and with this one.
func both(t *testing.T, j judge, script string, s scenario) (shell, judged result) {
	t.Helper()
	repos := [2]string{lite(t, s.base), lite(t, s.base)}
	for _, repo := range repos {
		if s.prep != nil {
			s.prep(t, repo)
		}
		if s.files != nil {
			change(t, repo, s.files)
		}
	}
	return shellJudge(t, script, repos[0]), j.run(t, repos[1], s.env)
}

// TestBothJudgesAgree judges the same fixtures with the shell judge and this one, and requires the same exit status.
// The cases where the two differ on purpose are listed apart, each with both statuses.
func TestBothJudgesAgree(t *testing.T) {
	testlib.NeedTool(t, "bwrap")
	j := build(t)
	script := executableCopy(t)
	for name, s := range sameScenarios() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			shell, judged := both(t, j, script, s)
			// The shell judge compares the protected files only when the base builds tools/protect, which the lite
			// fixture's base does not; this judge always compares. A change that can only reach the owner is status 4
			// here and status 1 there.
			if shell.code == 1 && judged.code == 4 && (s.code == 4 || s.code == notPassed) {
				return
			}
			if shell.code != judged.code {
				t.Fatalf("the shell judge exits %d, this one %d\n--- shell:\n%s\n--- this one:\n%s", shell.code, judged.code, shell.output, judged.output)
			}
		})
	}
	// A gate whose own work writes into the source passes the shell judge and fails here, on the write.
	t.Run("differs/"+writeName, func(t *testing.T) {
		t.Parallel()
		s := sameAndDiffering()[writeName]
		shell, judged := both(t, j, script, s)
		if shell.code != 0 || judged.code != 1 {
			t.Fatalf("the shell judge exits %d (want 0), this one %d (want 1)\n--- shell:\n%s\n--- this one:\n%s", shell.code, judged.code, shell.output, judged.output)
		}
	})
	// Where the shell judge detects a protected file or tool rewritten during a run, this one's source and tools are
	// read-only: the rewrite fails, the tree stays the base's, and the gates judge it as it is.
	for _, s := range duringTheRun()[:2] {
		t.Run("differs/"+s.name, func(t *testing.T) {
			t.Parallel()
			shell, judged := both(t, j, script, s)
			if shell.code != 1 || judged.code != s.code {
				t.Fatalf("the shell judge exits %d (want 1), this one %d (want %d)\n--- shell:\n%s\n--- this one:\n%s", shell.code, judged.code, s.code, shell.output, judged.output)
			}
		})
	}
}
