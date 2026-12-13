package e2e_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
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
	gates := strings.Count("\n"+out.String(), "\n== ")
	if status != 0 || !strings.Contains(out.String(), "\n== test\n") {
		t.Fatalf("exit %d after %d gates, want a pass of the whole list:\n%s", status, gates, out.String())
	}
	t.Logf("%d gates passed", gates)
}
