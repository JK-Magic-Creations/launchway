package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	gitmodule "github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
)

// callAs sends a request to the API of the server with the token and answers the status and the body as an object.
func (w *gitTokenWorld) callAs(t *testing.T, token, method, path, body, key string) (int, map[string]any) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, w.base+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	res, err := w.client.Do(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(res.Body)
	if cerr := res.Body.Close(); err != nil || cerr != nil {
		t.Fatal(err, cerr)
	}
	out := map[string]any{}
	if len(raw) > 0 {
		if err = json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("%s %s: %d %s", method, path, res.StatusCode, raw)
		}
	}
	return res.StatusCode, out
}

// makePipelines makes a pool, and in it a pipeline of each name linked to the repository named, with the owner's token.
func (w *gitTokenWorld) makePipelines(t *testing.T, repository string, names ...string) {
	t.Helper()
	status, repo := w.callAs(t, w.owner.Text, "GET", "/v1/organizations/acme/git/repositories/"+repository, "", "")
	if status != http.StatusOK {
		t.Fatalf("the repository %s: %d %v", repository, status, repo)
	}
	status, pool := w.callAs(t, w.owner.Text, "POST", "/v1/organizations/acme/station-pools", `{"name":"pool-`+repository+`"}`, "pool-"+repository)
	if status != http.StatusCreated {
		t.Fatalf("the pool: %d %v", status, pool)
	}
	for _, name := range names {
		body := fmt.Sprintf(`{"name":%q,"repository_url":%q,"repository_id":%q,"pool_id":%q}`, name, publicGitURL+"/acme/"+repository+".git", repo["id"], pool["id"])
		if status, got := w.callAs(t, w.owner.Text, "POST", "/v1/organizations/acme/pipelines", body, "pipeline-"+name); status != http.StatusCreated {
			t.Fatalf("the pipeline %s: %d %v", name, status, got)
		}
	}
}

// flightsOf reads the Flights of the pipeline from the server's own cell, newest first, with what started them.
func (w *gitTokenWorld) flightsOf(ctx context.Context, t *testing.T, pipeline string) []pipelines.Flight {
	t.Helper()
	var out []pipelines.Flight
	units := worktest.Units{Module: pipelines.Name, Recorder: w.p.rec, Checker: w.p.units}
	flights := pipelines.NewFlights(pipelines.New(w.p.set.Settings(pipelines.Name)), nil, gitDoorClock{})
	if err := units.Do(actortest.User(ctx, uuid.New(), uuid.New()), w.acme, true, func(ctx context.Context, u *work.Unit) (err error) {
		out, err = flights.ListFlights(ctx, u, pipeline, 0, 100, false)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// waitForNumber waits for the newest Flight of the pipeline in the default list to have a number of n or more: the job of the push makes it
// after the push's unit has committed.
func (w *gitTokenWorld) waitForNumber(t *testing.T, pipeline string, n int64) pipelines.Flight {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	var got pipelines.Flight
	found := false
	if err := wait.Every(ctx, 25*time.Millisecond, func(ctx context.Context) {
		if all := w.flightsOf(ctx, t, pipeline); len(all) > 0 && all[0].Number >= n {
			got, found = all[0], true
			cancel()
		}
	}); err != nil && !found && ctx.Err() == nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatalf("the pipeline %s has no Flight numbered %d: %+v", pipeline, n, w.flightsOf(t.Context(), t, pipeline))
	}
	return got
}

// commit writes the files into the working copy, commits them and answers the commit.
func (w *gitTokenWorld) commit(t *testing.T, dir, message string, files map[string]string) string {
	t.Helper()
	for name, text := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	w.must(t, dir, "", "add", "-A")
	w.must(t, dir, "", "commit", "-q", "-m", message)
	return w.must(t, dir, "", "rev-parse", "HEAD")
}

// A push with the Git program over HTTP with a real token of the Owner moves the ref; the module records it and its signal in the unit of
// the record, and the job of the pipelines module starts a queued Flight of the pipeline linked to the repository, as the member the token
// belongs to, at the pushed commit, with the paths the push changed, and no Flight of a pipeline linked to another repository. A push of the
// same move again (a tag deleted and made again at the same commit) is another push and starts another Flight; the pushes are numbered in
// order. A viewer's token, which may not push, starts nothing.
func TestAGitPushWithATokenStartsAQueuedFlightOfTheLinkedPipeline(t *testing.T) {
	w := newGitTokenWorld(t)
	w.repository(t, "open", gitmodule.Private)
	w.repository(t, "other", gitmodule.Private)
	w.makePipelines(t, "open", "linked")
	w.makePipelines(t, "other", "elsewhere")
	dir := t.TempDir()
	w.must(t, dir, "", "init", "-q", ".")
	first := w.commit(t, dir, "one", map[string]string{"a.txt": "one"})
	remote := w.url("acme", "open")
	if out, err := w.git(t, dir, w.viewer.Text, "push", remote, "main"); err == nil {
		t.Fatalf("a viewer's push was taken: %s", out)
	}
	w.must(t, dir, w.owner.Text, "push", "-q", remote, "main")

	f := w.waitForNumber(t, "linked", 1)
	w.checkFirstFlight(t, f, first)

	second := w.commit(t, dir, "two", map[string]string{"a.txt": "two", "src/b.go": "package b"})
	w.must(t, dir, w.owner.Text, "push", "-q", remote, "main")
	newest := w.waitForNumber(t, "linked", 2)
	if newest.Trigger == nil || newest.Trigger.Commit != second || !newest.Trigger.ChangedKnown || !slices.Equal(newest.Trigger.Changed, []string{"a.txt", "src/b.go"}) {
		t.Fatalf("the Flight of the second push: %+v %+v", newest, newest.Trigger)
	}
	// The pushes are numbered in the order their units committed, whatever the clock says: each is after the one before.
	checkPushOrder(t, f, newest)

	w.pushTagTwice(t, dir, remote, second)
	if got := w.flightsOf(t.Context(), t, "elsewhere"); len(got) != 0 {
		t.Errorf("a pipeline linked to no repository of this push started %d Flights", len(got))
	}
}

// A repository is pushed to, and a pipeline is linked to it right after, as the page that makes a pipeline does: the push it was made with starts
// no Flight, and the next one starts the first.
func TestAPushRightBeforeThePipelineIsMadeStartsNoFlight(t *testing.T) {
	w := newGitTokenWorld(t)
	w.repository(t, "open", gitmodule.Private)
	dir := t.TempDir()
	w.must(t, dir, "", "init", "-q", ".")
	w.commit(t, dir, "one", map[string]string{"a.txt": "one"})
	w.must(t, dir, w.owner.Text, "push", "-q", w.url("acme", "open"), "main")
	w.makePipelines(t, "open", "made")
	second := w.commit(t, dir, "two", map[string]string{"a.txt": "two"})
	w.must(t, dir, w.owner.Text, "push", "-q", w.url("acme", "open"), "main")
	if f := w.waitForNumber(t, "made", 1); f.Number != 1 || f.Trigger == nil || f.Trigger.Commit != second {
		t.Errorf("the newest Flight of the new pipeline: %+v %+v, want the first, of the push after it was made", f, f.Trigger)
	}
}

// checkPushOrder checks that the second push was numbered after the first.
func checkPushOrder(t *testing.T, first, second pipelines.Flight) {
	t.Helper()
	if first.Trigger.Order < 1 || second.Trigger.Order <= first.Trigger.Order {
		t.Errorf("the numbers of the pushes: %d then %d", first.Trigger.Order, second.Trigger.Order)
	}
}

// publicGitURL is the address the server tells a pipeline its repositories have, which is not the address the test's Git client dials.
const publicGitURL = "https://git.example.invalid"

// pushTagTwice pushes a tag at the commit, deletes it (a rule lets it be) and pushes it again at the same commit: the second push is another push, so it starts
// another Flight, which is the one the pipeline lists newest.
func (w *gitTokenWorld) pushTagTwice(t *testing.T, dir, remote, commit string) {
	t.Helper()
	w.must(t, dir, "", "tag", "v1")
	w.must(t, dir, w.owner.Text, "push", "-q", remote, "v1")
	if got := w.waitForNumber(t, "linked", 3); got.Trigger == nil || got.Trigger.RefKind != pipelines.RefTag || got.Ref != "v1" {
		t.Fatalf("the Flight of the tag: %+v %+v", got, got.Trigger)
	}
	// A tag is not removed unless a rule covers it and says it may be.
	w.makeRule(t, "open", `{"pattern":"refs/tags/v1","allow_delete":true,"allow_direct":true}`)
	w.must(t, dir, w.owner.Text, "push", "-q", remote, ":refs/tags/v1")
	w.must(t, dir, w.owner.Text, "push", "-q", remote, "v1")
	if got := w.waitForNumber(t, "linked", 4); got.Trigger == nil || got.Trigger.Commit != commit || got.Ref != "v1" {
		t.Fatalf("the Flight of the same move again: %+v", got)
	}
}

// checkFirstFlight checks the Flight of the first push: queued, at the pushed commit on the branch, with no paths known (the ref was new),
// and run as the member the token belongs to.
func (w *gitTokenWorld) checkFirstFlight(t *testing.T, f pipelines.Flight, commit string) {
	t.Helper()
	if f.Status != flight.Queued || f.Ref != "main" || f.Trigger == nil || f.Trigger.Commit != commit || f.Trigger.RefKind != pipelines.RefBranch || f.Trigger.ChangedKnown {
		t.Fatalf("the Flight of the first push: %+v %+v", f, f.Trigger)
	}
	member, err := w.svc.SoleOwner(t.Context(), w.acme.Organization().ID())
	if err != nil {
		t.Fatal(err)
	}
	if f.StartedBy != member || f.StartedByKind != entry.ActorPerson {
		t.Errorf("the Flight runs as %s %s, want the member the token belongs to (%s)", f.StartedByKind, f.StartedBy, member)
	}
}
