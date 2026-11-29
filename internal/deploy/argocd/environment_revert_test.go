package argocd

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/engine"
)

// envAgent has a production file and a sandbox file, each bound to its own
// environment, and applies the production deployment as production.
func envAgent(t *testing.T) (*Agent, string) {
	t.Helper()
	bare, _ := bareRepo(t)
	_, cl := fakeCluster(t, map[string]any{"apiVersion": "argoproj.io/v1alpha1", "kind": "Application",
		"metadata": map[string]any{"name": "shop", "namespace": "argocd"}})
	a := agentFor(t, bare, cl)
	rc := a.Config.Repos["gitops"]
	rc.Paths = []PathRule{
		{Projects: []string{"shop"}, Files: []string{"a.yaml"}, Environments: []string{"shop-prod"}},
		{Projects: []string{"shop"}, Files: []string{"sandbox.yaml"}, Environments: []string{"shop-sandbox"}},
	}
	a.Config.Repos["gitops"] = rc
	return a, bare
}

func inEnv(j *engine.Job, env string) *engine.Job { j.Deploy.Environment = env; return j }

func applyProd(t *testing.T, a *Agent, dep string) {
	t.Helper()
	if _, err := a.Apply(context.Background(), inEnv(applyJob(dep, "2"), "shop-prod"), func(string, ...any) {}); err != nil {
		t.Fatal(err)
	}
}

const refusal = "may not revert"

// A revert is held to the files of the commit it undoes: a step for the
// sandbox may not revert a production commit even though its trailer matches.
func TestRevertRefusesFilesOfAnotherEnvironment(t *testing.T) {
	a, bare := envAgent(t)
	applyProd(t, a, "dep_1")
	log := func(string, ...any) {}
	_, err := a.Revert(context.Background(), inEnv(revertOf("dep_1"), "shop-sandbox"), log)
	if err == nil || !strings.Contains(err.Error(), refusal) {
		t.Fatalf("a sandbox revert of a production commit: %v", err)
	}
	if bareFile(t, bare) != "image: team/shop:2" || commitCount(t, bare) != "2" {
		t.Fatalf("Git was changed: %q, %s commits", bareFile(t, bare), commitCount(t, bare))
	}
	if _, err := a.Revert(context.Background(), inEnv(revertOf("dep_1"), "shop-prod"), log); err != nil {
		t.Fatalf("the production revert: %v", err)
	}
	if bareFile(t, bare) != "image: team/shop:1" {
		t.Fatalf("a.yaml = %q", bareFile(t, bare))
	}
}

func TestRevertSeriesRefusesFilesOfAnotherEnvironment(t *testing.T) {
	a, bare := envAgent(t)
	applyProd(t, a, "dep_1")
	j := inEnv(revertJob("1", engine.DeployRevert{Deployment: "dep_1", Version: "2", Message: "x"}), "shop-sandbox")
	_, err := a.Revert(context.Background(), j, func(string, ...any) {})
	if err == nil || !strings.Contains(err.Error(), refusal) {
		t.Fatalf("got %v", err)
	}
	if bareFile(t, bare) != "image: team/shop:2" {
		t.Fatalf("Git was changed: %q", bareFile(t, bare))
	}
	j = inEnv(revertJob("1", engine.DeployRevert{Deployment: "dep_1", Version: "2", Message: "x"}), "shop-prod")
	if _, err := a.Revert(context.Background(), j, func(string, ...any) {}); err != nil {
		t.Fatal(err)
	}
}

// The pin revert and the pin restore are held to the same rule.
func TestPinRevertsRefuseFilesOfAnotherEnvironment(t *testing.T) {
	a, bare := envAgent(t)
	ctx := context.Background()
	log := func(string, ...any) {}
	if _, err := a.Apply(ctx, inEnv(applyJob("dep_1-pin", "2"), "shop-prod"), log); err != nil {
		t.Fatal(err)
	}
	tipOut, err := exec.Command("git", "-C", bare, "rev-parse", "main").Output()
	if err != nil {
		t.Fatal(err)
	}
	tip := strings.TrimSpace(string(tipOut))
	sandbox := inEnv(revertOf("dep_1"), "shop-sandbox")
	if _, err := a.revertPin(ctx, sandbox, []string{"a.yaml"}, log); err == nil || !strings.Contains(err.Error(), refusal) {
		t.Fatalf("revertPin: %v", err)
	}
	if _, err := a.restorePin(ctx, sandbox, tip, log); err == nil || !strings.Contains(err.Error(), refusal) {
		t.Fatalf("restorePin: %v", err)
	}
	if commitCount(t, bare) != "2" {
		t.Fatalf("Git was changed: %s commits", commitCount(t, bare))
	}
}

// The parent application is synced only when the rule for it holds for the
// step's environment.
func TestSyncParentIsBoundToTheEnvironment(t *testing.T) {
	bare, _ := bareRepo(t)
	_, cl := fakeCluster(t, map[string]any{"apiVersion": "argoproj.io/v1alpha1", "kind": "Application",
		"metadata": map[string]any{"name": "parent", "namespace": "argocd", "resourceVersion": "1"},
		"spec":     map[string]any{"source": map[string]any{"repoURL": bare, "targetRevision": "main"}}})
	a := agentFor(t, bare, cl)
	tg := a.Config.Targets["cluster-a"]
	tg.Applications = []AppRule{{Projects: []string{"shop"}, Names: []string{"parent"}, Environments: []string{"shop-prod"}}}
	a.Config.Targets["cluster-a"] = tg
	for env, refused := range map[string]bool{"shop-sandbox": true, "": true, "shop-prod": false} {
		var lines []string
		j := inEnv(job("never"), env)
		a.syncParent(context.Background(), cl, tg, j, "parent", func(f string, args ...any) { lines = append(lines, f) })
		got := strings.Contains(strings.Join(lines, "\n"), "may not sync it")
		if got != refused {
			t.Errorf("environment %q: refused = %v, want %v (%v)", env, got, refused, lines)
		}
	}
}

// A rollback whose pin commit is refused pushes nothing, not even the revert
// of the main commit.
func TestRollbackRefusedForItsPinPushesNothing(t *testing.T) {
	a, bare := envAgent(t)
	rc := a.Config.Repos["gitops"]
	rc.Paths = append(rc.Paths, PathRule{Projects: []string{"shop"}, Files: []string{"p.yaml"}, Environments: []string{"shop-ops"}})
	a.Config.Repos["gitops"] = rc
	work := t.TempDir()
	for _, args := range [][]string{{"clone", "-q", bare, work}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("%s", out)
		}
	}
	if err := os.WriteFile(filepath.Join(work, "p.yaml"), []byte("image: team/shop:1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "-A"}, {"-c", "user.name=h", "-c", "user.email=h@h", "commit", "-qm", "pin file"}, {"push", "-q", "origin", "HEAD:main"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = work
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s", out)
		}
	}
	ctx, log := context.Background(), func(string, ...any) {}
	applyProd(t, a, "dep_1")
	pj := inEnv(applyJob("dep_1-pin", "2"), "shop-ops")
	pj.Deploy.Changes = []engine.DeployChange{{File: "p.yaml", Image: "team/shop", Tag: "2"}}
	if _, err := a.Apply(ctx, pj, log); err != nil {
		t.Fatal(err)
	}
	before := commitCount(t, bare)
	_, err := a.Revert(ctx, inEnv(revertOf("dep_1"), "shop-prod"), log)
	if err == nil || !strings.Contains(err.Error(), refusal) {
		t.Fatalf("got %v", err)
	}
	if commitCount(t, bare) != before || bareFile(t, bare) != "image: team/shop:2" {
		t.Fatalf("a refused rollback pushed: %s commits (was %s), a.yaml %q", commitCount(t, bare), before, bareFile(t, bare))
	}
}

// The retry count of an action goes when the action's context ends.
func TestGitRetryCountGoesWhenTheActionEnds(t *testing.T) {
	bare, _ := bareRepo(t)
	a, f := flakyAgent(t, bare)
	f.set(func(f *flakyGit) { f.failPushes = 1000 })
	size := func() int {
		n := 0
		a.gitFails.Range(func(any, any) bool { n++; return true })
		return n
	}
	ctx, cancel := context.WithCancel(context.Background())
	if _, err := a.Apply(ctx, applyJob("dep_1", "2"), func(string, ...any) {}); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if size() != 1 {
		t.Fatalf("%d counts after a failure, want 1", size())
	}
	cancel()
	for i := 0; i < 200 && size() != 0; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if size() != 0 {
		t.Fatalf("%d counts after the action ended, want 0", size())
	}
}
