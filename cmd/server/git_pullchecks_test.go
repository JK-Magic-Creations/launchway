package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
)

const (
	pullDefinition = `on: {pull_request: {}}
defaults: {image: 'registry.example/tool:1'}
steps:
  build: {run: build}
  test: {run: test, needs: build}
`
	// looseDefinition is the file as a change rewrites it to be rid of its test.
	looseDefinition = `on: {pull_request: {}}
defaults: {image: 'registry.example/tool:1'}
steps:
  build: {run: build}
`
)

// mergedSteps are steps that also look whether what they have checked out is the change merged with the target: a file of each is there.
type mergedSteps struct {
	walkSteps
	apart atomic.Int32
}

func (e *mergedSteps) Run(ctx context.Context, stdout, stderr io.Writer, s agent.Step) (agent.Outcome, error) {
	_, target := os.Stat(filepath.Join(s.Workspace, "target.txt"))
	_, change := os.Stat(filepath.Join(s.Workspace, "change.txt"))
	if errors.Join(target, change) != nil {
		e.apart.Add(1)
	}
	return e.walkSteps.Run(ctx, stdout, stderr, s)
}

// pullWalk is a pull request of the repository payments with a pipeline that must pass before it is merged.
type pullWalk struct {
	*walk
	dir, remote string
}

// push commits the files and pushes the commit to a branch, and returns it.
func (p *pullWalk) push(branch, say string, files map[string]string) string {
	p.t.Helper()
	commit := p.w.commit(p.t, p.dir, say, files)
	p.w.must(p.t, p.dir, p.w.owner.Text, "push", "-q", p.remote, "HEAD:refs/heads/"+branch)
	return commit
}

// ask calls an operation of the pull request with the Owner's token.
func (p *pullWalk) ask(method, path, body string) (int, map[string]any) {
	p.t.Helper()
	return p.w.callAs(p.t, p.w.owner.Text, method, "/v1/organizations/acme/git/repositories/payments/pulls"+path, body, uuid.NewString())
}

// checks waits until the checks of the commit are as wanted, each as "name state", with a star for one of the change's own file.
func (p *pullWalk) checks(head string, want ...string) {
	p.t.Helper()
	var got []string
	defer func() {
		if p.t.Failed() {
			p.t.Logf("the checks of %s were %q, want %q", head, got, want)
		}
	}()
	lookUntil(p.t, "the checks "+strings.Join(want, ", "), func() bool {
		status, body := p.ask(http.MethodGet, "/1/checks", "")
		if status != http.StatusOK || body["head"] != head {
			return false
		}
		got = nil
		for _, item := range itemsOf3(p.t, body, "items") {
			check := object(p.t, item)
			name := fmt.Sprint(check["name"])
			if saidYes(check, "proposed") {
				name += "*"
			}
			got = append(got, fmt.Sprint(name, " ", check["state"]))
		}
		slices.Sort(got)
		return slices.Equal(got, want)
	})
}

// A push to a pull request runs its pipeline on the change merged with the target, by the target's file, and the merge waits for the result.
// A change that takes the test out of the pipeline file does not get past it: the changed file runs beside, and counts for nothing.
func TestARunOfAPullRequestHoldsItsMergeBack(t *testing.T) {
	w := newCloneWorldOn(t, newSetup(t), "-station-renew-every", "1s")
	repo := w.hosted(t, "payments", pullDefinition)
	cl, _ := w.station(t, "")
	w.register(t, repo)
	steps := &mergedSteps{}
	steps.failTest.Store(true)
	walkStation(t, w, cl, steps, 2)
	w.session.stepUp(t, w.r)
	rule := wholeRule(`{"pattern":"refs/heads/mai*","allow_direct":true,"required_checks":["payments/test"]}`)
	if status, body := w.r.browse(w.session.cookies, http.MethodPost, "/v1/organizations/acme/git/repositories/payments/ref-rules", rule, "Idempotency-Key", uuid.NewString()); status != http.StatusCreated {
		t.Fatalf("the rule: %d %s", status, body)
	}
	p := &pullWalk{walk: &walk{t: t, w: w}, dir: t.TempDir(), remote: w.url("acme", "payments")}
	w.must(t, p.dir, w.owner.Text, "clone", "-q", p.remote, ".")

	w.must(t, p.dir, "", "checkout", "-q", "-b", "topic")
	head := p.push("topic", "Take the test out", map[string]string{"change.txt": "one\n", ".launchway/pipeline.yaml": looseDefinition})
	w.must(t, p.dir, "", "checkout", "-q", "main")
	p.push("main", "The target moves on", map[string]string{"target.txt": "one\n"})
	w.must(t, p.dir, "", "checkout", "-q", "topic")
	if status, got := p.ask(http.MethodPost, "", `{"title":"Take the test out","source_branch":"topic","target_branch":"main"}`); status != http.StatusCreated {
		t.Fatalf("open the pull request: %d %v", status, got)
	}
	p.checks(head, "payments failed", "payments* passed", "payments/build passed", "payments/build* passed", "payments/test failed")
	merge := func(head string) (int, map[string]any) {
		return p.ask(http.MethodPut, "/1/merge", fmt.Sprintf(`{"head":%q,"method":"merge"}`, head))
	}
	if status, got := merge(head); status != http.StatusConflict || !strings.Contains(fmt.Sprint(got["detail"]), "payments/test") {
		t.Errorf("the merge with a failed check: %d %v", status, got)
	}

	steps.failTest.Store(false)
	head = p.push("topic", "Mend it", map[string]string{"change.txt": "two\n"})
	p.checks(head, "payments passed", "payments* passed", "payments/build passed", "payments/build* passed", "payments/test passed")
	if status, got := merge(head); status != http.StatusOK || obj(got["pull_request"])["state"] != "merged" {
		t.Errorf("the merge once the check passed: %d %v", status, got)
	}
	if n := steps.apart.Load(); n != 0 {
		t.Errorf("%d steps did not have the change merged with the target", n)
	}
}
