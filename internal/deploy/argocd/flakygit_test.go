package argocd

import (
	"context"
	"errors"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/engine"
)

// flakyGit serves a bare repository over HTTP with Git's own backend and
// breaks it on demand, like a Git host that is restarting.
type flakyGit struct {
	URL string

	mu sync.Mutex
	// failPushes is how many pushes are answered 502 before the server works.
	// atPost says where: false, the first request of the push (the
	// advertisement); true, the request that carries the objects.
	failPushes int
	atPost     bool
	// loseAnswers is how many pushes are carried out and then not answered:
	// the connection is cut after the branch moved.
	loseAnswers int
	// deny answers every push 403.
	deny bool
	// pushes counts the pushes that reached the server (advertisements asked).
	pushes int
	// requests counts every request.
	requests int
}

func newFlakyGit(t *testing.T, bare string) *flakyGit {
	t.Helper()
	exe, err := exec.Command("git", "--exec-path").Output()
	if err != nil {
		t.Skip("no git")
	}
	backend := filepath.Join(strings.TrimSpace(string(exe)), "git-http-backend")
	if out, err := exec.Command("git", "-C", bare, "config", "http.receivepack", "true").CombinedOutput(); err != nil {
		t.Fatalf("%s", out)
	}
	f := &flakyGit{}
	h := &cgi.Handler{Path: backend, InheritEnv: []string{"PATH"},
		Env: []string{"GIT_PROJECT_ROOT=" + filepath.Dir(bare), "GIT_HTTP_EXPORT_ALL=1"}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.requests++
		advert := r.Method == http.MethodGet && r.URL.Query().Get("service") == "git-receive-pack"
		post := r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/git-receive-pack")
		if advert {
			f.pushes++
		}
		var fail, lose bool
		switch {
		case f.deny && (advert || post):
			f.mu.Unlock()
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		case f.failPushes > 0 && ((advert && !f.atPost) || (post && f.atPost)):
			f.failPushes--
			fail = true
		case f.loseAnswers > 0 && post:
			f.loseAnswers--
			lose = true
		}
		f.mu.Unlock()
		switch {
		case fail:
			http.Error(w, "bad gateway", http.StatusBadGateway)
		case lose:
			h.ServeHTTP(httptest.NewRecorder(), r) // the push is done; nobody hears it
			// Some of the answer is sent, so the client cannot simply send
			// the request again on a new connection; then it is cut.
			c, b, _ := w.(http.Hijacker).Hijack()
			b.WriteString("HTTP/1.1 200 OK\r\nContent-Type: application/x-git-receive-pack-result\r\nContent-Length: 500\r\n\r\n000eunpack ok\n")
			b.Flush()
			c.Close()
		default:
			h.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	f.URL = srv.URL + "/" + filepath.Base(bare)
	return f
}

// set changes how the server misbehaves.
func (f *flakyGit) set(change func(f *flakyGit)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change(f)
}

func (f *flakyGit) counts() (pushes, requests int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.pushes, f.requests
}

func commitsWithTrailer(t *testing.T, bare, deployment string) int {
	t.Helper()
	out, err := exec.Command("git", "-C", bare, "log", "main", "--format=%H", "--grep=Launchway-Deployment: "+deployment+"$").CombinedOutput()
	if err != nil {
		t.Fatalf("%s", out)
	}
	return len(strings.Fields(string(out)))
}

func commitCount(t *testing.T, bare string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", bare, "rev-list", "--count", "main").CombinedOutput()
	if err != nil {
		t.Fatalf("%s", out)
	}
	return strings.TrimSpace(string(out))
}

// flakyAgent is an agent whose repository is the flaky server's.
func flakyAgent(t *testing.T, bare string) (*Agent, *flakyGit) {
	t.Helper()
	_, cl := fakeCluster(t, map[string]any{"apiVersion": "argoproj.io/v1alpha1", "kind": "Application",
		"metadata": map[string]any{"name": "shop", "namespace": "argocd"}})
	a := agentFor(t, bare, cl)
	f := newFlakyGit(t, bare)
	rc := a.Config.Repos["gitops"]
	rc.URL, rc.ArgoCDURL = f.URL, f.URL
	a.Config.Repos["gitops"] = rc
	return a, f
}

// retried does what the runner does with an action that cannot reach what
// it needs: it is done again, up to tries times in all. It returns the
// errors of the tries that failed.
func retried(t *testing.T, tries int, do func() (*engine.DeployFacts, error)) (*engine.DeployFacts, []error) {
	t.Helper()
	var failed []error
	for range tries {
		facts, err := do()
		if err == nil {
			return facts, failed
		}
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("a failure that will not pass by waiting was made retryable, or the reverse: %v", err)
		}
		failed = append(failed, err)
	}
	t.Fatalf("still failing after %d tries: %v", tries, failed)
	return nil, nil
}

func applyJob(dep, tag string) *engine.Job {
	j := job("never")
	j.Deploy.Deployment, j.Deploy.Version, j.Deploy.Message = dep, tag, "Deploy "+tag
	j.Deploy.Changes = []engine.DeployChange{{File: "a.yaml", Image: "team/shop", Tag: tag}}
	return j
}

func TestApplyRetriesAGitHostThatIsRestarting(t *testing.T) {
	for name, atPost := range map[string]bool{"refused at the start of the push": false, "refused when the objects are sent": true} {
		t.Run(name, func(t *testing.T) {
			bare, _ := bareRepo(t)
			a, f := flakyAgent(t, bare)
			f.set(func(f *flakyGit) { f.failPushes, f.atPost = 2, atPost })
			facts, failed := retried(t, 5, func() (*engine.DeployFacts, error) {
				return a.Apply(context.Background(), applyJob("dep_1", "2"), func(string, ...any) {})
			})
			if len(failed) != 2 {
				t.Fatalf("%d tries failed, want 2: %v", len(failed), failed)
			}
			if n := commitsWithTrailer(t, bare, "dep_1"); n != 1 || commitCount(t, bare) != "2" {
				t.Fatalf("%d commits of the deployment, %s in all; want 1 and 2", n, commitCount(t, bare))
			}
			if facts.Commit == "" || bareFile(t, bare) != "image: team/shop:2" {
				t.Fatalf("%+v, a.yaml %q", facts, bareFile(t, bare))
			}
		})
	}
}

func TestApplyAfterALostAnswerFindsItsCommit(t *testing.T) {
	bare, _ := bareRepo(t)
	a, f := flakyAgent(t, bare)
	f.set(func(f *flakyGit) { f.loseAnswers = 1 })
	facts, failed := retried(t, 3, func() (*engine.DeployFacts, error) {
		return a.Apply(context.Background(), applyJob("dep_1", "2"), func(string, ...any) {})
	})
	if len(failed) != 1 {
		t.Fatalf("%d tries failed, want 1: %v", len(failed), failed)
	}
	if !facts.Existing {
		t.Fatalf("the retry made a commit instead of finding its own: %+v", facts)
	}
	if n := commitsWithTrailer(t, bare, "dep_1"); n != 1 || commitCount(t, bare) != "2" {
		t.Fatalf("%d commits of the deployment, %s in all; want 1 and 2", n, commitCount(t, bare))
	}
}

func TestApplyDoesNotRetryWhatWaitingCannotFix(t *testing.T) {
	t.Run("the server refuses the credentials", func(t *testing.T) {
		bare, _ := bareRepo(t)
		a, f := flakyAgent(t, bare)
		f.set(func(f *flakyGit) { f.deny = true })
		_, err := a.Apply(context.Background(), applyJob("dep_1", "2"), func(string, ...any) {})
		if err == nil || errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), "403") {
			t.Fatalf("got %v; want a plain failure naming 403", err)
		}
		if pushes, _ := f.counts(); pushes != 1 {
			t.Fatalf("%d pushes reached the server, want 1", pushes)
		}
	})
	t.Run("a path the rules refuse", func(t *testing.T) {
		bare, _ := bareRepo(t)
		a, f := flakyAgent(t, bare)
		rc := a.Config.Repos["gitops"]
		rc.Paths = []PathRule{{Projects: []string{"shop"}, Files: []string{"apps/shop/**"}}}
		a.Config.Repos["gitops"] = rc
		_, err := a.Apply(context.Background(), applyJob("dep_1", "2"), func(string, ...any) {})
		if err == nil || errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), "may not change a.yaml") {
			t.Fatalf("got %v; want the path refusal", err)
		}
		if _, n := f.counts(); n != 0 {
			t.Fatalf("a refused change reached the Git server (%d requests)", n)
		}
	})
}

// applied makes a deployment's commit while the server works.
func applied(t *testing.T, a *Agent, dep, tag string) {
	t.Helper()
	if _, err := a.Apply(context.Background(), applyJob(dep, tag), func(string, ...any) {}); err != nil {
		t.Fatal(err)
	}
}

func revertOf(dep string) *engine.Job {
	j := job("never")
	j.Deploy.Action, j.Deploy.Deployment, j.Deploy.Version = engine.ActionRevert, dep, "2"
	j.Deploy.Message = "Revert " + dep
	return j
}

func revertsOf(t *testing.T, bare, dep string) int {
	t.Helper()
	out, err := exec.Command("git", "-C", bare, "log", "main", "--format=%H", "--grep=Launchway-Revert: "+dep+"$").CombinedOutput()
	if err != nil {
		t.Fatalf("%s", out)
	}
	return len(strings.Fields(string(out)))
}

func TestRevertRetriesAGitHostThatIsRestarting(t *testing.T) {
	for name, atPost := range map[string]bool{"refused at the start of the push": false, "refused when the objects are sent": true} {
		t.Run(name, func(t *testing.T) {
			bare, _ := bareRepo(t)
			a, f := flakyAgent(t, bare)
			applied(t, a, "dep_1", "2")
			f.set(func(f *flakyGit) { f.failPushes, f.atPost = 2, atPost })
			facts, failed := retried(t, 5, func() (*engine.DeployFacts, error) {
				return a.Revert(context.Background(), revertOf("dep_1"), func(string, ...any) {})
			})
			if len(failed) != 2 || !facts.Reverted {
				t.Fatalf("%d tries failed (want 2), facts %+v", len(failed), facts)
			}
			if revertsOf(t, bare, "dep_1") != 1 || commitCount(t, bare) != "3" || bareFile(t, bare) != "image: team/shop:1" {
				t.Fatalf("reverts %d, commits %s, a.yaml %q", revertsOf(t, bare, "dep_1"), commitCount(t, bare), bareFile(t, bare))
			}
		})
	}
}

func TestRevertAfterALostAnswerFindsItsCommit(t *testing.T) {
	bare, _ := bareRepo(t)
	a, f := flakyAgent(t, bare)
	applied(t, a, "dep_1", "2")
	f.set(func(f *flakyGit) { f.loseAnswers = 1 })
	facts, failed := retried(t, 3, func() (*engine.DeployFacts, error) {
		return a.Revert(context.Background(), revertOf("dep_1"), func(string, ...any) {})
	})
	if len(failed) != 1 || !facts.Existing {
		t.Fatalf("%d tries failed (want 1), facts %+v", len(failed), facts)
	}
	if revertsOf(t, bare, "dep_1") != 1 || commitCount(t, bare) != "3" {
		t.Fatalf("reverts %d, commits %s", revertsOf(t, bare, "dep_1"), commitCount(t, bare))
	}
}

func TestRevertDoesNotRetryWhatWaitingCannotFix(t *testing.T) {
	t.Run("the server refuses the credentials", func(t *testing.T) {
		bare, _ := bareRepo(t)
		a, f := flakyAgent(t, bare)
		applied(t, a, "dep_1", "2")
		f.set(func(f *flakyGit) { f.deny = true })
		before, _ := f.counts()
		_, err := a.Revert(context.Background(), revertOf("dep_1"), func(string, ...any) {})
		if err == nil || errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), "403") {
			t.Fatalf("got %v; want a plain failure naming 403", err)
		}
		if pushes, _ := f.counts(); pushes-before != 1 {
			t.Fatalf("%d pushes reached the server, want 1", pushes-before)
		}
	})
	t.Run("an application the rules refuse", func(t *testing.T) {
		bare, _ := bareRepo(t)
		a, f := flakyAgent(t, bare)
		j := revertOf("dep_1")
		j.Project = "other"
		_, err := a.Revert(context.Background(), j, func(string, ...any) {})
		if err == nil || errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), "may not deploy application shop") {
			t.Fatalf("got %v; want the refusal", err)
		}
		if _, n := f.counts(); n != 0 {
			t.Fatalf("a refused revert reached the Git server (%d requests)", n)
		}
	})
}

// A Git server that never answers is not waited for until the step's
// deadline: after GitRetries failures in a row the action fails.
func TestGitRetriesAreBounded(t *testing.T) {
	bare, _ := bareRepo(t)
	a, f := flakyAgent(t, bare)
	a.GitRetries = 3
	f.set(func(f *flakyGit) { f.failPushes = 1000 })
	do := func() error {
		_, err := a.Apply(context.Background(), applyJob("dep_1", "2"), func(string, ...any) {})
		return err
	}
	for i := 1; i <= 2; i++ {
		if err := do(); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("failure %d: %v, want a retryable one", i, err)
		}
	}
	err := do()
	if err == nil || errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), "giving up") {
		t.Fatalf("failure 3: %v, want a final one", err)
	}
	// The count starts again after that, and also after any other outcome.
	if err := do(); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("after giving up: %v", err)
	}
	rc := a.Config.Repos["gitops"]
	rc.Paths = []PathRule{{Projects: []string{"shop"}, Files: []string{"none.yaml"}}}
	a.Config.Repos["gitops"] = rc
	if err := do(); err == nil || errors.Is(err, ErrUnavailable) {
		t.Fatalf("a refusal: %v", err)
	}
	rc.Paths = []PathRule{{Projects: []string{"shop"}, Files: []string{"**"}}}
	a.Config.Repos["gitops"] = rc
	for i := 1; i <= 2; i++ {
		if err := do(); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("failure %d after the refusal: %v, want a retryable one", i, err)
		}
	}
}
