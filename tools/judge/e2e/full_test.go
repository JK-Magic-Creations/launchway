package e2e_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/cleanup"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/judging"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/sandbox"
)

// TestJudgeFullGateList judges a one-line change of an unprotected file to a copy of this repository with every gate
// of the real list, each in its own sandbox under the long deadline of a gate. It is the judge in this process (not
// a child under the limit of a test's command), in the daily gate judge-go-e2e. It runs
// alone, not beside the lite scenarios: a hundred judges at once would stretch the time of its gates.
func TestJudgeFullGateList(t *testing.T) {
	for _, tool := range []string{"git", "make", "bwrap"} {
		testlib.NeedTool(t, tool)
	}
	repo := t.TempDir()
	git(t, repo, "clone", "-q", "--no-local", testlib.Root(t), ".")
	git(t, repo, "checkout", "-q", "-B", "main")
	git(t, repo, "checkout", "-q", "-b", "change")
	root, err := os.OpenRoot(repo)
	if err != nil {
		t.Fatal(err)
	}
	readme, err := root.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	if err = errors.Join(root.WriteFile("README.md", append(readme, '\n'), 0o600), root.Close()); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "commit", "-q", "-am", "change")
	cache := filepath.Join(t.TempDir(), "cache")
	t.Cleanup(func() {
		if rmErr := sandbox.RemoveAll(cache); rmErr != nil {
			t.Error(rmErr)
		}
	})
	var out bytes.Buffer
	stop, cancel := cleanup.Context()
	defer cancel()
	caches, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	c := judging.Config{BaseRef: "refs/heads/main", Dir: repo, Cache: cache, GoRoot: "/usr/local/go",
		Archives: filepath.Join(caches, "launchway-judge", "toolchain-dl"), Bwrap: "bwrap", Postgres: postgresRoot(t), Cgroup: delegated(t).Parent, Scratch: writable(t)}
	status := judging.Judge(t.Context(), stop, c, &out, &out)
	if problems := fullListProblems(status, out.String(), gateList(t, repo)); len(problems) > 0 {
		t.Fatalf("%s\n%s", strings.Join(problems, "\n"), out.String())
	}
}

// gateList is the GATES of a checkout's Makefile.
func gateList(t *testing.T, repo string) []string {
	t.Helper()
	root, err := os.OpenRoot(repo)
	if err != nil {
		t.Fatal(err)
	}
	makefile, err := root.ReadFile("Makefile")
	if err = errors.Join(err, root.Close()); err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^GATES := (.+)$`).FindSubmatch(makefile)
	if m == nil {
		t.Fatal("the Makefile has no GATES")
	}
	return strings.Fields(string(m[1]))
}

// fullListProblems names what keeps a judge's output from being a pass of every gate of the list, each run alone in a
// fresh copy of the commit: a gate that did not run, each gate that failed by name, and a status other than 0. A gate
// that passes only after another has written something fails here by name.
func fullListProblems(status int, out string, gates []string) []string {
	var problems []string
	for _, g := range gates {
		if !strings.Contains("\n"+out, "\n== "+g+"\n") {
			problems = append(problems, "the gate "+g+" did not run")
		}
	}
	for _, m := range regexp.MustCompile(`the gates of the (?:base|change) that failed[^:\n]*:\s*([^\n]+)`).FindAllStringSubmatch(out, -1) {
		problems = append(problems, "failed, run alone on a clean copy of the commit: "+strings.TrimSpace(m[1]))
	}
	if status != 0 {
		problems = append(problems, fmt.Sprintf("the judge exited %d, want 0", status))
	}
	return problems
}

func TestFullListProblemsNameTheFailingGate(t *testing.T) {
	out := "== fmt\nok\n== test\nFAIL\njudge: the gates of the base that failed, by the exit statuses the judge observed: test\n"
	got := fullListProblems(1, out, []string{"fmt", "test", "docs"})
	want := []string{"the gate docs did not run", "failed, run alone on a clean copy of the commit: test", "the judge exited 1, want 0"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	if got := fullListProblems(0, "== fmt\n== test\n", []string{"fmt", "test"}); len(got) != 0 {
		t.Fatalf("a pass: %q", got)
	}
}
