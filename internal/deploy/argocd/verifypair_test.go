package argocd

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynfake "k8s.io/client-go/dynamic/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/jk-magic-creations/launchway/internal/engine"
)

// valuesCommit seeds the GitOps repository and adds one more commit (the
// deployment's values commit). It returns the commit before and the values commit.
func valuesCommit(t *testing.T) (bare, before, values string) {
	t.Helper()
	bare = pairRepo(t)
	rev := func(dir string, args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
		return strings.TrimSpace(string(out))
	}
	before = rev(bare, "rev-parse", "main")
	work := filepath.Join(t.TempDir(), "w")
	rev(filepath.Dir(work), "clone", bare, work)
	os.WriteFile(filepath.Join(work, "values", "shop.yaml"), []byte("image:\n  tag: \"2\"\n"), 0o644)
	rev(work, "commit", "-am", "values")
	rev(work, "push", "origin", "HEAD:main")
	return bare, before, rev(bare, "rev-parse", "main")
}

// syncState is the application as the cluster shows it: the spec already holds
// the new chart pin; the last recorded sync is whatever revisions says, and from
// look number consistentAt on it is the intended set.
type syncState struct {
	mu           sync.Mutex
	bare         string
	revisions    []any
	intended     []any
	consistentAt int // 0: never
	looks        int
	denyPatch    bool
	dyn          *dynfake.FakeDynamicClient
	applied      []any // the revisions the last sync operation applied (it Succeeded); nil: none recorded
}

func (s *syncState) app() map[string]any {
	revs := s.revisions
	if s.consistentAt > 0 && s.looks >= s.consistentAt {
		revs = s.intended
	}
	status := map[string]any{"sync": map[string]any{"status": "OutOfSync", "revisions": revs}}
	if s.applied != nil {
		status["operationState"] = map[string]any{"phase": "Succeeded", "syncResult": map[string]any{"revisions": s.applied}}
	}
	return map[string]any{"apiVersion": "argoproj.io/v1alpha1", "kind": "Application",
		"metadata": map[string]any{"name": "shop", "namespace": "argocd", "resourceVersion": "7"},
		"spec": map[string]any{"sources": []any{
			map[string]any{"repoURL": "https://charts.example", "chart": "shop", "targetRevision": "2.0.0"},
			map[string]any{"repoURL": s.bare, "targetRevision": "main"}}},
		"status": status}
}

func (s *syncState) setup(t *testing.T) (*Agent, func() int) {
	t.Helper()
	dyn, cl := fakeCluster(t, s.app())
	s.dyn = dyn
	dyn.PrependReactor("get", "applications", func(k8stesting.Action) (bool, runtime.Object, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.looks++
		return true, &unstructured.Unstructured{Object: s.app()}, nil
	})
	if s.denyPatch {
		dyn.PrependReactor("patch", "applications", func(k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, apierrors.NewForbidden(schema.GroupResource{Group: "argoproj.io", Resource: "applications"}, "shop", fmt.Errorf("cannot patch"))
		})
	}
	a := agentFor(t, s.bare, cl)
	a.PairEvery, a.PairTimeout = 5*time.Millisecond, 400*time.Millisecond
	return a, func() int { // sync operations asked of the application; a refresh is a patch too but not a sync
		n := 0
		for _, p := range patches(dyn) {
			if _, ok := p["operation"]; ok {
				n++
			}
		}
		return n
	}
}

var chartPin = []pinned{{Index: 0, Chart: "shop", Revision: "2.0.0"}}

func collect(lines *[]string) func(string, ...any) {
	return func(f string, args ...any) { *lines = append(*lines, fmt.Sprintf(f, args...)) }
}

// The scenario of a real deployment that failed: the last recorded sync is the
// state before the deployment (old chart, GitOps revision before the values
// commit), the spec shows the new pin, the values were just written, and the
// runner may not patch the application. That earlier sync is consistent with
// itself: nothing is mixed, nothing is asked, the step goes on.
func TestAnEarlierSyncIsNotAMixedRender(t *testing.T) {
	bare, before, values := valuesCommit(t)
	s := &syncState{bare: bare, denyPatch: true, revisions: []any{"1.0.0", before}, intended: []any{"2.0.0", values}}
	a, patched := s.setup(t)
	for _, request := range []string{"never", "always"} {
		var lines []string
		j := pairJob()
		j.Deploy.Sync.Request = request
		note, err := a.verifyPair(context.Background(), j, chartPin, values, collect(&lines))
		if err != nil || note != "" || strings.Contains(strings.Join(lines, "\n"), "MIXED") {
			t.Fatalf("%s: %q %v %v", request, note, err, lines)
		}
	}
	if patched() != 0 {
		t.Fatal("a corrective sync was asked for an earlier, consistent sync")
	}
	// When the sync of the intended set arrives the step stays quiet and succeeds.
	s.mu.Lock()
	s.revisions = s.intended
	s.mu.Unlock()
	if note, err := a.verifyPair(context.Background(), pairJob(), chartPin, values, func(string, ...any) {}); err != nil || note != "" {
		t.Fatalf("%q %v", note, err)
	}
}

// The same scenario through the whole step (Apply, sync.request: never).
func TestApplyWithAnEarlierSyncDoesNotFailOnAMixedRender(t *testing.T) {
	bare := pairRepo(t)
	seed := strings.TrimSpace(gitOut(t, bare, "rev-parse", "main"))
	ctl := &controller{t: t, bare: bare, looksAfter: 2, revisionsAt: func(bool) []any { return []any{"1.0.0", seed} }}
	a, cl := pairSetup(t, ctl)
	_ = cl
	j := pairJob()
	j.Deploy.Sync.Request = "never"
	var lines []string
	facts, err := a.Apply(context.Background(), j, collect(&lines))
	if err != nil || strings.Contains(strings.Join(lines, "\n"), "MIXED") || strings.Contains(facts.Sync, "mixed") {
		t.Fatalf("%v %v %v", err, facts, lines)
	}
}

func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %s", args, out)
	}
	return string(out)
}

// A sync of the GitOps revision that holds the values commit, with the chart
// still at the old pin, is a mixed render; a runner that may sync asks for the
// corrective sync, naming the intended chart revision.
func TestARealMixedRenderIsCorrectedWhereTheRunnerMaySync(t *testing.T) {
	bare, _, values := valuesCommit(t)
	s := &syncState{bare: bare, revisions: []any{"1.0.0", values}, intended: []any{"2.0.0", values}}
	a, patched := s.setup(t)
	var lines []string
	note, err := a.verifyPair(context.Background(), pairJob(), chartPin, values, collect(&lines))
	if err != nil || !strings.Contains(note, "corrective sync was requested") || !strings.Contains(strings.Join(lines, "\n"), "MIXED RENDER") || patched() != 1 {
		t.Fatalf("%q %v %v %d", note, err, lines, patched())
	}
}

// Where the runner may not sync (sync.request: never, or no right to patch) a
// real mixed render does not fail at once: the step says so and waits for the
// controller's own sync, and succeeds when that arrives.
func TestARealMixedRenderWaitsWhereTheRunnerMayNotSync(t *testing.T) {
	for _, tc := range []struct {
		name, request string
		deny          bool
	}{{"sync.request never", "never", false}, {"no right to patch", "always", true}} {
		t.Run(tc.name, func(t *testing.T) {
			bare, _, values := valuesCommit(t)
			s := &syncState{bare: bare, denyPatch: tc.deny, consistentAt: 6, revisions: []any{"1.0.0", values}, intended: []any{"2.0.0", values}}
			a, patched := s.setup(t)
			j := pairJob()
			j.Deploy.Sync.Request = tc.request
			var lines []string
			note, err := a.verifyPair(context.Background(), j, chartPin, values, collect(&lines))
			all := strings.Join(lines, "\n")
			if err != nil || strings.Contains(note, "corrective") || !strings.Contains(all, "waiting") || !strings.Contains(all, "hard refresh") {
				t.Fatalf("%q %v\n%s", note, err, all)
			}
			s.mu.Lock()
			looks := s.looks
			s.mu.Unlock()
			if looks < 6 {
				t.Fatalf("returned after %d looks, while the last sync was still mixed", looks)
			}
			if tc.request == "never" && patched() != 0 {
				t.Fatal("sync.request: never but a patch was sent")
			}
		})
	}
}

// If the controller never syncs the intended set the step fails at its deadline,
// saying what happened and what a person can do; it never reports success.
func TestARealMixedRenderFailsAtTheDeadlineWithAClearMessage(t *testing.T) {
	bare, _, values := valuesCommit(t)
	s := &syncState{bare: bare, revisions: []any{"1.0.0", values}, intended: []any{"2.0.0", values}}
	a, _ := s.setup(t)
	j := pairJob()
	j.Deploy.Sync.Request = "never"
	note, err := a.verifyPair(context.Background(), j, chartPin, values, func(string, ...any) {})
	if err == nil || note != "" {
		t.Fatalf("a mixed state was reported as success: %q %v", note, err)
	}
	for _, want := range []string{"a mixed render happened", "no sync with the intended sources arrived", "sync.request: never", "hard refresh", "run the deploy step again"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the message lacks %q: %v", want, err)
		}
	}
}

// What the last sync really APPLIED (operationState) can be mixed while the last comparison already shows the
// intended set: it is judged too, and corrected where the runner may sync.
func TestAnAppliedMixedRenderIsFoundWhereTheComparisonIsRight(t *testing.T) {
	bare, before, values := valuesCommit(t)
	s := &syncState{bare: bare, revisions: []any{"2.0.0", values}, intended: []any{"2.0.0", values},
		applied: []any{"1.0.0", values}}
	a, patched := s.setup(t)
	var lines []string
	note, err := a.verifyPair(context.Background(), pairJob(), chartPin, values, collect(&lines))
	all := strings.Join(lines, "\n")
	if err != nil || !strings.Contains(note, "corrective sync was requested") || !strings.Contains(all, "was applied at 1.0.0") || patched() != 1 {
		t.Fatalf("%q %v %v", note, err, lines)
	}
	// An applied sync from before the values commit is an earlier state, not mixed.
	s2 := &syncState{bare: bare, revisions: []any{"2.0.0", values}, applied: []any{"1.0.0", before}}
	a2, patched2 := s2.setup(t)
	if note, err := a2.verifyPair(context.Background(), pairJob(), chartPin, values, func(string, ...any) {}); err != nil || note != "" || patched2() != 0 {
		t.Fatalf("%q %v", note, err)
	}
}

// A synced revision the runner cannot resolve (the Git host is restarting, the commit is gone) is not judged: no
// MIXED RENDER, no corrective sync, no failure; it is looked at again, and at the deadline the watch decides.
func TestAnUnresolvableSyncedRevisionIsNotJudged(t *testing.T) {
	bare, _, values := valuesCommit(t)
	unknown := strings.Repeat("ab", 20)
	s := &syncState{bare: bare, revisions: []any{"1.0.0", unknown}, intended: []any{"2.0.0", values}, consistentAt: 5}
	a, patched := s.setup(t)
	var lines []string
	note, err := a.verifyPair(context.Background(), pairJob(), chartPin, values, collect(&lines))
	if err != nil || note != "" || patched() != 0 || strings.Contains(strings.Join(lines, "\n"), "MIXED") {
		t.Fatalf("%q %v %v", note, err, lines)
	}
	s.mu.Lock()
	looks := s.looks
	s.mu.Unlock()
	if looks < 5 {
		t.Fatalf("gave up after %d looks", looks)
	}
	// Never resolved, never consistent, runner that may not sync: it ends at the deadline without a verdict or a failure.
	s2 := &syncState{bare: bare, revisions: []any{"1.0.0", unknown}}
	a2, _ := s2.setup(t)
	j := pairJob()
	j.Deploy.Sync.Request = "never"
	if note, err := a2.verifyPair(context.Background(), j, chartPin, values, func(string, ...any) {}); err != nil || note != "" {
		t.Fatalf("%q %v", note, err)
	}
}

// While it waits where the runner may not sync, the step asks for a hard refresh once, not at every look.
func TestTheRefreshWhileWaitingIsAskedForOnce(t *testing.T) {
	bare, _, values := valuesCommit(t)
	s := &syncState{bare: bare, revisions: []any{"1.0.0", values}}
	a, _ := s.setup(t)
	j := pairJob()
	j.Deploy.Sync.Request = "never"
	var lines []string
	if _, err := a.verifyPair(context.Background(), j, chartPin, values, collect(&lines)); err == nil {
		t.Fatal("expected the deadline")
	}
	n := 0
	for _, l := range lines {
		if strings.Contains(l, "Asked Argo CD to refresh") {
			n++
		}
	}
	if n != 1 || len(patches(s.dyn)) < 1 {
		t.Fatalf("%d lines, %d patches: %v", n, len(patches(s.dyn)), lines)
	}
}

// No refresh is asked where the target turns refreshing off or the step says sync.refresh: never.
func TestNoRefreshWhileWaitingWhereRefreshIsOff(t *testing.T) {
	for _, tc := range []string{"target refresh false", "sync.refresh never"} {
		t.Run(tc, func(t *testing.T) {
			bare, _, values := valuesCommit(t)
			s := &syncState{bare: bare, revisions: []any{"1.0.0", values}}
			a, _ := s.setup(t)
			j := pairJob()
			j.Deploy.Sync.Request = "never"
			if tc == "sync.refresh never" {
				j.Deploy.Sync.Refresh = "never"
			} else {
				off := false
				tg := a.Config.Targets["cluster-a"]
				tg.RefreshAnnotation = &off
				a.Config.Targets["cluster-a"] = tg
			}
			if _, err := a.verifyPair(context.Background(), j, chartPin, values, func(string, ...any) {}); err == nil {
				t.Fatal("expected the deadline")
			}
			if n := len(patches(s.dyn)); n != 0 {
				t.Fatalf("%d patches sent: %v", n, patches(s.dyn))
			}
		})
	}
}

// Someone changes the chart pin while the deployment is watched: the runner that wrote the pin sees it in the
// snapshot, and that is a failure, not a wait.
func TestAChangedPinIsInTheSnapshot(t *testing.T) {
	bare, _, values := valuesCommit(t)
	s := &syncState{bare: bare, revisions: []any{"1.0.0", values}}
	a, _ := s.setup(t)
	it := engine.WatchItem{Key: "k", Deployment: "dep_1", Project: "shop", Target: "cluster-a", Application: "shop", Repo: "gitops", Branch: "main"}
	it.Spec.Kind, it.Spec.Commit, it.Spec.Health, it.Spec.Windows = "deploy", values, "application", "wait"
	if snap := a.Observe(context.Background(), it); snap.App == nil || len(snap.App.PinChanged) != 0 {
		t.Fatalf("no pin was written yet: %+v", snap.App)
	}
	a.intended.Store("dep_1", []pinned{{Index: 0, Chart: "shop", Revision: "3.0.0"}}) // the spec shows 2.0.0
	snap := a.Observe(context.Background(), it)
	if snap.App == nil || len(snap.App.PinChanged) != 1 || !strings.Contains(snap.App.PinChanged[0], "wants \"3.0.0\"") {
		t.Fatalf("%+v", snap.App)
	}
}

// The pins kept for a deployment end with its watch, so a long-lived runner does not collect them.
func TestThePinsKeptForADeploymentEndWithItsWatch(t *testing.T) {
	bare, _, values := valuesCommit(t)
	s := &syncState{bare: bare, revisions: []any{"2.0.0", values}}
	a, _ := s.setup(t)
	a.intended.Store("dep_1", chartPin)
	a.intended.Store("dep_other", chartPin)
	it := engine.WatchItem{Key: "k", Deployment: "dep_1", Project: "shop", Target: "cluster-a", Application: "shop", Repo: "gitops", Branch: "main"}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { a.Watch(ctx, it, make(chan struct{}, 1)); close(done) }()
	if _, ok := a.intended.Load("dep_1"); !ok {
		t.Fatal("the pins went while the watch was running")
	}
	cancel()
	<-done
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, ok := a.intended.Load("dep_1"); !ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the pins of the deployment are still kept after its watch ended")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if _, ok := a.intended.Load("dep_other"); !ok {
		t.Fatal("another deployment's pins were dropped")
	}
}
