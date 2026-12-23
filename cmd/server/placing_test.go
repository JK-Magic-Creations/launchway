package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/operate"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
)

// placingWorld is the two modules started on a database an earlier build left and this one upgraded, with their queue.
type placingWorld struct {
	t      *testing.T
	url    string
	scope  tenancy.Scope
	places *projects.Service
	set    *module.Set
	reg    *operate.Registry
	cfg    operate.Config
	queue  *operate.Queue
	runner *operate.Running
	runs   chan operate.Outcome
	look   func(context.Context, tenancy.Tx, tenancy.Scope) error
}

// The rows of the earlier build: a production database's schema, with the Organization's repositories and pipelines in it.
func newPlacingWorld(t *testing.T) *placingWorld {
	t.Helper()
	sources := moduleSources(t)
	url := testlib.DatabaseURLAt(t, map[string]int32{data.KernelName: 86, git.Name: 6, pipelines.Name: 17}, sources...)
	cell, _ := wall.NewCellWith(t, wall.Pool{Database: url})
	keys := crypttest.New(t)
	scope := wall.NewOrganization(t, cell, "acme")
	crypttest.Provision(t, keys, scope)
	seed, err := os.ReadFile("testdata/before_placing.sql")
	if err != nil {
		t.Fatal(err)
	}
	testlib.Seed(t, url, scope.Organization().ID(), string(seed))
	testlib.Upgrade(t, url, sources...)
	w := startPlacing(t, cell, scope, keys)
	w.url = url
	return w
}

func startPlacing(t *testing.T, cell *admin.Cell, scope tenancy.Scope, keys *crypt.Service) *placingWorld {
	t.Helper()
	set, err := module.Load(git.Module{}, pipelines.Module{})
	if err != nil {
		t.Fatal(err)
	}
	softwareGraph, err := set.NewGraph(graph.Settings{})
	if err != nil {
		t.Fatal(err)
	}
	kinds := entry.NewRegistry()
	if err = errors.Join(api.DeclareKinds(kinds), set.DeclareKinds(kinds), projects.DeclareKinds(kinds)); err != nil {
		t.Fatal(err)
	}
	rec, err := records.New(t.Context(), kinds, wall.Housekeep(cell), entry.WithClock(gitDoorClock{}))
	if err != nil {
		t.Fatal(err)
	}
	places, err := projects.New(projects.Config{Recorder: rec, Clock: gitDoorClock{}, Kinds: set.ResourceKinds(), Graph: softwareGraph})
	if err != nil {
		t.Fatal(err)
	}
	reg, late := operate.NewRegistry(), &jobs.Late{}
	if _, err = set.Start(t.Context(), module.Deps{Graph: softwareGraph, Jobs: jobs.RegistryOf(reg), Queue: late.Units(), Clock: gitDoorClock{},
		Logger: slog.New(slog.DiscardHandler), Projects: places.Units(), Crypt: keys}); err != nil {
		t.Fatal(err)
	}
	w := &placingWorld{t: t, scope: scope, places: places, set: set, reg: reg, runs: make(chan operate.Outcome, 64)}
	w.cfg = operate.Config{Cell: cell, Registry: reg, Crypt: keys, Recorder: rec, Units: wall.Checker(t, cell), Clock: gitDoorClock{},
		Observer: outcomes{runs: w.runs}, Poll: 5 * time.Millisecond, Tick: 5 * time.Millisecond, Retry: operate.Retry{Base: time.Millisecond, Limit: time.Millisecond}}
	w.newQueue()
	if err = late.Set(jobs.QueueOf(w.queue)); err != nil {
		t.Fatal(err)
	}
	w.look = lookAndPlace(func(context.Context, tenancy.Tx, tenancy.Scope) error { return nil }, jobs.QueueOf(w.queue), set.PlaceJobs())
	return w
}

func (w *placingWorld) newQueue() {
	w.t.Helper()
	queue, err := operate.NewQueue(w.cfg)
	if err != nil {
		w.t.Fatal(err)
	}
	w.queue = queue
}

func (w *placingWorld) start() {
	w.t.Helper()
	runner, err := w.queue.Start(w.t.Context())
	if err != nil {
		w.t.Fatal(err)
	}
	w.runner = runner
}

func (w *placingWorld) stop() {
	w.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := w.runner.Stop(ctx); err != nil {
		w.t.Error(err)
	}
}

// queueThePass does what the server does for the Organization after a change of build.
func (w *placingWorld) queueThePass() {
	w.t.Helper()
	if err := admin.Operate(w.t.Context(), w.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		return w.look(ctx, tx, w.scope)
	}); err != nil {
		w.t.Fatal(err)
	}
}

// idle waits until no job of the Organization waits or runs, and fails the test on a job that failed.
func (w *placingWorld) idle() {
	w.t.Helper()
	deadline, cancel := context.WithTimeout(w.t.Context(), 2*time.Minute)
	defer cancel()
	for {
		var stats operate.Stats
		if err := wall.InOrg(w.t.Context(), w.scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) (err error) {
			stats, err = w.queue.Stats(ctx, tx, w.scope)
			return err
		}); err != nil {
			w.t.Fatal(err)
		}
		if stats.Failed+stats.Parked > 0 {
			w.t.Fatalf("jobs failed: %+v", stats)
		}
		if stats.Pending+stats.Running+stats.Scheduled == 0 {
			return
		}
		select {
		case <-w.runs:
		case <-deadline.Done():
			w.t.Fatalf("the jobs did not end: %+v", stats)
		}
	}
}

// held are the resources of a kind in a Project, by id.
func (w *placingWorld) held(project uuid.UUID, kind string) map[uuid.UUID]bool {
	w.t.Helper()
	out := map[uuid.UUID]bool{}
	after := uuid.Nil
	for {
		var page []projects.Resource
		if err := wall.InOrg(w.t.Context(), w.scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) (err error) {
			page, err = w.places.Resources(ctx, tx, w.scope, project, kind, after, 200)
			return err
		}); err != nil {
			w.t.Fatal(err)
		}
		if len(page) == 0 {
			return out
		}
		for _, r := range page {
			out[r.ID], after = true, r.ID
		}
	}
}

func (w *placingWorld) expectHeld(project uuid.UUID, repositories, pipelinesHeld int) {
	w.t.Helper()
	if got := len(w.held(project, "git.repository")); got != repositories {
		w.t.Errorf("%d repositories are held, not %d", got, repositories)
	}
	if got := len(w.held(project, "pipelines.pipeline")); got != pipelinesHeld {
		w.t.Errorf("%d pipelines are held, not %d", got, pipelinesHeld)
	}
}

// expectWork holds what the runs of the two first pipelines of the seed add up to: the second never ran.
func (w *placingWorld) expectWork() {
	w.t.Helper()
	ran, idle := uuid.MustParse("0192a3b4-0002-7000-8000-000000000001"), uuid.MustParse("0192a3b4-0002-7000-8000-000000000002")
	if err := wall.InOrg(w.t.Context(), w.scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		got, err := w.places.WorkOf(ctx, tx, w.scope, []uuid.UUID{ran, idle})
		if err != nil {
			return err
		}
		if work := got[ran]; len(got) != 1 || work.Runs != 2 || work.Failed != 1 || !work.IsFailing || work.LastRunNumber != 3 || work.LastRunStatus != "" {
			w.t.Errorf("the runs add up to %+v", got)
		}
		return nil
	}); err != nil {
		w.t.Fatal(err)
	}
}

// expectVisibility holds the Organization's say over public resources and what the register holds of the repositories named by
// their number in the seed.
func (w *placingWorld) expectVisibility(allowed bool, repositories map[int]projects.Listing) {
	w.t.Helper()
	if err := wall.InOrg(w.t.Context(), w.scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		got, err := w.places.AllowsPublic(ctx, tx, w.scope)
		if err != nil {
			return err
		}
		if got != allowed {
			w.t.Errorf("public resources allowed: %v, want %v", got, allowed)
		}
		for number, want := range repositories {
			id := uuid.MustParse(fmt.Sprintf("0192a3b4-0001-7000-8000-%012d", number))
			listed, err := w.places.Listings(ctx, tx, w.scope, []uuid.UUID{id})
			if err != nil {
				return err
			}
			if listed[id] != want {
				w.t.Errorf("repository %d is held as %+v, want %+v", number, listed[id], want)
			}
		}
		return nil
	}); err != nil {
		w.t.Fatal(err)
	}
}

func TestWhatAnEarlierBuildMadeIsGivenAPlaceOnceEvenAfterAStop(t *testing.T) {
	w := newPlacingWorld(t)
	home := projects.DefaultID(w.scope.Organization().ID())
	w.expectHeld(home, 0, 0)

	// The server stops after the first page of the pass, and the next one goes on.
	w.queueThePass()
	w.start()
	first, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	select {
	case <-w.runs:
	case <-first.Done():
		t.Fatal("no job ran")
	}
	w.stop()
	w.newQueue()
	w.start()
	defer w.stop()
	w.idle()
	w.expectHeld(home, 159, 59) // the one in the trash is listed by no list

	// The runs the earlier build made, which it reported to nobody, are read and counted.
	w.expectWork()

	// The pass runs again at the next change of build and changes nothing.
	w.queueThePass()
	w.idle()
	w.expectWork()
	w.expectHeld(home, 159, 59) // the one in the trash is listed by no list

	// The Organization had public repositories, so it goes on allowing them; each is held with who may read it.
	// Every one of the 160 is held exactly as its own row said it before: nobody gains or loses the right to read one.
	held := map[int]projects.Listing{}
	for i := 1; i <= 160; i++ {
		held[i] = projects.Listing{Visibility: projects.VisibilityPrivate}
	}
	held[2], held[3] = projects.Listing{Visibility: projects.VisibilityPublic}, projects.Listing{Visibility: projects.VisibilityPublic}
	held[4] = projects.Listing{Visibility: projects.VisibilityOrganization}
	held[160] = projects.Listing{Visibility: projects.VisibilityPrivate, Hidden: true}
	w.expectVisibility(true, held)

	// A person who turns it off is not undone by the next pass.
	if err := admin.Operate(actortest.User(t.Context(), uuid.New(), uuid.New()), w.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		cur, err := w.places.Settings(ctx, tx, w.scope)
		if err != nil {
			return err
		}
		cur.AllowPublic = false
		_, err = w.places.SetSettings(ctx, tx, w.scope, cur, nil)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	w.queueThePass()
	w.idle()
	w.expectVisibility(false, map[int]projects.Listing{2: {Visibility: projects.VisibilityPublic}})

	// Each has its node of the software graph, and a pipeline follows its repository.
	var other projects.Project
	repository, pipeline := uuid.MustParse("0192a3b4-0001-7000-8000-000000000001"), uuid.MustParse("0192a3b4-0002-7000-8000-000000000001")
	if err := admin.Operate(actortest.User(t.Context(), uuid.New(), uuid.New()), w.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) (err error) {
		if other, err = w.places.Create(ctx, tx, w.scope, uuid.Nil, "payments"); err != nil {
			return err
		}
		_, err = w.places.MoveResourceOf(ctx, tx, w.scope, home, repository, other.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	w.expectHeld(other.ID, 1, 1)
	if !w.held(other.ID, "pipelines.pipeline")[pipeline] {
		t.Error("the pipeline of the repository did not go with it")
	}
}

// repositoryOf is the id of the repository of the seed with a number.
func repositoryOf(number int) uuid.UUID {
	return uuid.MustParse(fmt.Sprintf("0192a3b4-0001-7000-8000-%012d", number))
}

func (w *placingWorld) pass() {
	w.t.Helper()
	w.queueThePass()
	w.start()
	defer w.stop()
	w.idle()
}

// A repository that was put in a Project which was archived before its pipeline had a place stops nothing: that pipeline is
// given the default Project, and every other one its place.
func TestAPipelineBesideARepositoryInAnArchivedProjectStopsNothing(t *testing.T) {
	w := newPlacingWorld(t)
	home := projects.DefaultID(w.scope.Organization().ID())
	w.pass()
	var frozen projects.Project
	// As a rollout leaves it: the repository has its place and is put away, and its pipeline has none yet.
	if err := admin.Operate(actortest.User(t.Context(), uuid.New(), uuid.New()), w.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) (err error) {
		if err = w.places.Remove(ctx, tx, w.scope, pipelines.Name, "pipeline", uuid.MustParse("0192a3b4-0002-7000-8000-000000000001")); err != nil {
			return err
		}
		if frozen, err = w.places.Create(ctx, tx, w.scope, uuid.Nil, "frozen"); err != nil {
			return err
		}
		if _, err = w.places.MoveResourceOf(ctx, tx, w.scope, home, repositoryOf(1), frozen.ID); err != nil {
			return err
		}
		archived := true
		_, err = w.places.Update(ctx, tx, w.scope, frozen.ID, projects.Change{Archived: &archived}, nil)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	w.expectHeld(home, 158, 58)
	w.newQueue()
	w.pass()
	w.expectHeld(home, 158, 59)
	w.expectHeld(frozen.ID, 1, 0)
}

// A build from before places removes a repository and leaves its place: the next pass takes it out.
func TestThePlaceOfARepositoryThatIsGoneIsTakenOut(t *testing.T) {
	w := newPlacingWorld(t)
	home := projects.DefaultID(w.scope.Organization().ID())
	w.pass()
	w.expectHeld(home, 159, 59)
	testlib.Seed(t, w.url, w.scope.Organization().ID(), "DELETE FROM git.repositories WHERE id = '"+repositoryOf(100).String()+"'")
	w.newQueue()
	w.pass()
	w.expectHeld(home, 158, 59)
}
