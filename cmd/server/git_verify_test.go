package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	gitmodule "github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/role"
)

// secondOrganization makes a repository record in another Organization of the world's cell, with no directory.
func (w *gitDoorWorld) secondOrganization(t *testing.T) gitmodule.Repository {
	t.Helper()
	scope := wall.NewOrganization(t, w.cell, "other")
	units := worktest.Units{Module: gitmodule.Name, Recorder: w.rec, Checker: w.units}
	var made gitmodule.Repository
	if err := units.Do(actortest.User(t.Context(), uuid.New(), uuid.New()), scope, false, func(ctx context.Context, u *work.Unit) (err error) {
		made, err = w.hosting.Create(ctx, u, gitmodule.NewRepository{Name: "elsewhere"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return made
}

// The walk looks for the directory of every repository of every Organization and says how many are missing and which: each
// Organization's own rows, and all of them.
func TestThePresenceWalkLooksForEveryRepositoryOfEveryOrganization(t *testing.T) {
	w := newGitDoorWorld(t)
	one, two := w.create(t, "one", gitmodule.Private), w.create(t, "two", gitmodule.Private)
	far := w.secondOrganization(t)
	var logged bytes.Buffer
	later := clock.NewFake(time.Now().Add(2 * time.Hour)) // after the records were made, and their grace
	census := &gitCensus{cell: w.cell, clock: later, log: slog.New(slog.NewTextHandler(&logged, nil))}
	looked := map[uuid.UUID]int{}
	walk := census.presence(func(_, repo uuid.UUID) (bool, error) {
		looked[repo]++
		return repo != two.ID && repo != far.ID, nil
	})
	got, err := walk.Check(t.Context())
	if err != nil || got.Listed != 3 || got.Missing != 2 || got.Truncated {
		t.Fatalf("the walk: %+v, %v (two Organizations, three repositories, two missing)", got, err)
	}
	if looked[one.ID] != 1 || looked[two.ID] != 1 || looked[far.ID] != 1 {
		t.Errorf("the lookups: %v, want one for each repository", looked)
	}
	if text := logged.String(); !strings.Contains(text, two.ID.String()) || !strings.Contains(text, far.ID.String()) || !strings.Contains(text, "missing=2") {
		t.Errorf("the log of the result does not name what is missing: %s", text)
	}
}

// The walk stops at its budget and says so, with the repositories it did look at counted; a claim or a start that is cut is refused.
func TestThePresenceWalkStopsAtItsBudgetAndSaysSo(t *testing.T) {
	w := newGitDoorWorld(t)
	w.create(t, "one", gitmodule.Private)
	w.secondOrganization(t)
	later := clock.NewFake(time.Now().Add(2 * time.Hour))
	census := &gitCensus{cell: w.cell, clock: later, log: slog.New(slog.DiscardHandler), budget: time.Second}
	got, err := census.presence(func(uuid.UUID, uuid.UUID) (bool, error) {
		later.Advance(2 * time.Second) // each lookup takes longer than the whole budget
		return true, nil
	}).Check(t.Context())
	if err != nil || !got.Truncated || got.Listed != 1 {
		t.Fatalf("a walk over its budget: %+v, %v (the first Organization was looked at, the second not)", got, err)
	}
	if err = data.CheckStoragePresence(t.Context(), fixedPresence{got}); !errors.Is(err, data.ErrRepositoriesMissing) {
		t.Errorf("a start whose check was cut: %v, want ErrRepositoriesMissing", err)
	}
}

type fixedPresence struct{ r data.PresenceReport }

func (f fixedPresence) Check(context.Context) (data.PresenceReport, error) { return f.r, nil }

// Until the storage is verified, and for good if it fails, the transport answers every request 503 and says why; once it is
// verified the request goes through.
func TestTheGateAnswersStorageNotVerifiedUntilTheCheckPasses(t *testing.T) {
	reached := 0
	gate := newVerifyGate(false)
	h := gate.wrap(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached++ }))
	ask := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/acme/one.git/info/refs?service=git-upload-pack", nil))
		return rec
	}
	if rec := ask(); rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "Storage not verified") || rec.Header().Get("Retry-After") == "" || reached != 0 {
		t.Fatalf("while it checks: %d %q, reached %d", rec.Code, rec.Body.String(), reached)
	}
	gate.fail()
	if rec := ask(); rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "failed its check") || reached != 0 {
		t.Fatalf("after it failed: %d %q, reached %d", rec.Code, rec.Body.String(), reached)
	}
	gate.open()
	if rec := ask(); rec.Code != http.StatusOK || reached != 1 {
		t.Fatalf("once verified: %d, reached %d", rec.Code, reached)
	}
}

// A root that lacks a repository the database lists is not bound to the module: no job of the module can make the directory and so
// make the check pass, and the transport is never opened.
func TestAStorageThatFailsItsCheckIsNotBoundToTheModule(t *testing.T) {
	w := newGitDoorWorld(t)
	w.create(t, "one", gitmodule.Private)
	pool, err := data.Open(t.Context(), data.Config{URL: w.url, Name: "launchway-verify-test"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	link := gitmodule.NewDiskLink()
	g := gitArgs{pool: pool, disk: link, census: &gitCensus{cell: w.cell, clock: clock.NewFake(time.Now().Add(2 * time.Hour)), log: slog.New(slog.DiscardHandler)}}
	empty := privateRoot(t)
	w.handOver(t)
	if err = completeStorage(t.Context(), slog.New(slog.DiscardHandler), g, newStorageOf(t, empty, w.binary, w.runner)); !errors.Is(err, data.ErrRepositoriesMissing) {
		t.Fatalf("a storage that lacks the repository: %v, want ErrRepositoriesMissing", err)
	}
	if _, err = link.Exists(uuid.New(), uuid.New()); !errors.Is(err, gitmodule.ErrDiskNotReady) {
		t.Errorf("the disk after the failed check: %v, want ErrDiskNotReady", err)
	}
	if err = completeStorage(t.Context(), slog.New(slog.DiscardHandler), g, newStorageOf(t, w.root, w.binary, w.runner)); err != nil {
		t.Fatalf("the storage that holds it: %v", err)
	}
	if _, err = link.Exists(uuid.New(), uuid.New()); errors.Is(err, gitmodule.ErrDiskNotReady) {
		t.Error("the disk was not bound after the check passed")
	}
}

// newStorageOf opens the storage of a root, closed with the test.
func newStorageOf(t *testing.T, root, binary string, runner role.Runner) *role.Storage {
	t.Helper()
	s, err := role.NewStorage(t.Context(), root, binary, runner)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cerr := s.Close(); cerr != nil {
			t.Error(cerr)
		}
	})
	return s
}

// A budget spent inside one Organization stops the walk between two of its pages, not only between Organizations.
func TestThePresenceWalkStopsBetweenThePagesOfOneOrganization(t *testing.T) {
	w := newGitDoorWorld(t)
	for _, n := range []string{"one", "two", "three"} {
		w.create(t, n, gitmodule.Private)
	}
	later := clock.NewFake(time.Now().Add(2 * time.Hour))
	census := &gitCensus{cell: w.cell, clock: later, log: slog.New(slog.DiscardHandler), budget: time.Second, repoPage: 1}
	got, err := census.presence(func(uuid.UUID, uuid.UUID) (bool, error) {
		later.Advance(2 * time.Second)
		return true, nil
	}).Check(t.Context())
	if err != nil || !got.Truncated && got.Listed != 1 || got.Listed != 1 {
		t.Fatalf("a walk over its budget after the first page of one Organization: %+v, %v", got, err)
	}
	census.budget = 0
	got, err = census.presence(func(uuid.UUID, uuid.UUID) (bool, error) { return true, nil }).Check(t.Context())
	if err != nil || got.Listed != 3 || got.Truncated {
		t.Errorf("the same walk with no budget, a page of one: %+v, %v", got, err)
	}
}

// A repository made after the walk began, or in the grace before it, is not looked for: its directory comes from its own job. A
// repository made earlier is.
func TestThePresenceWalkLeavesOutWhatWasMadeAfterItsCutoff(t *testing.T) {
	w := newGitDoorWorld(t)
	w.create(t, "young", gitmodule.Private)
	w.secondOrganization(t)
	look := func(at time.Time) data.PresenceReport {
		census := &gitCensus{cell: w.cell, clock: clock.NewFake(at), log: slog.New(slog.DiscardHandler)}
		got, err := census.presence(func(uuid.UUID, uuid.UUID) (bool, error) { return false, nil }).Check(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := look(time.Now().Add(-time.Minute)); got.Listed != 0 || got.Missing != 0 {
		t.Errorf("a walk that began before the records were made: %+v, want nothing looked for", got)
	}
	if got := look(time.Now().Add(30 * time.Minute)); got.Listed != 0 {
		t.Errorf("a walk that began within the grace of the records: %+v, want nothing looked for", got)
	}
	if got := look(time.Now().Add(2 * time.Hour)); got.Listed != 2 || got.Missing != 2 {
		t.Errorf("a walk that began after the grace: %+v, want both looked for", got)
	}
}

// The check's end is announced once, however often the gate is told: a second close would end the process.
func TestTheGateSettlesOnceHoweverOftenItIsOpenedOrFailed(t *testing.T) {
	for _, gate := range []*verifyGate{newVerifyGate(true), newVerifyGate(false)} {
		gate.fail()
		gate.open()
		gate.open()
		gate.fail()
		select {
		case <-gate.settled:
		default:
			t.Error("a gate that was told the outcome is not settled")
		}
	}
}
