package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/moduletest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/stationsfix"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/operate"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/proc"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	gitmodule "github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/role"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
)

// pushWorld is the Git module and the pipelines module started as the server starts them, over a real job queue that runs, a real Git
// listener and a real Git on disk: a push with the Git program moves a ref, the module records it and sends its signal in the same unit,
// and the job of the pipelines module starts the Flight.
type pushWorld struct {
	*gitDoorWorld
	records *pipelines.Records
	flights *pipelines.Flights
	fix     *stationsfix.Fixture
	pool    uuid.UUID
	station stationsfix.Station
	address string
	// runs hears of each end of a run of a job.
	runs chan operate.Outcome
}

func newPushWorld(t *testing.T) *pushWorld {
	t.Helper()
	keys := crypttest.New(t)
	set, err := module.Load(pipelines.Module{}, gitmodule.Module{})
	if err != nil {
		t.Fatal(err)
	}
	participants := []tenancy.Participant{keys.Participant()}
	participants = append(participants, set.Participants(clock.NewFake(time.Unix(1_700_000_000, 0)))...)
	gm, pm := gitmodule.Module{}.Manifest(), pipelines.Module{}.Manifest()
	cell, url := wall.NewCellWith(t, wall.Pool{Participants: participants, Settings: set},
		wall.SourceOf(gm.Name, wall.Migrations{FS: gm.Migrations.FS, Dir: gm.Migrations.Dir}),
		wall.SourceOf(pm.Name, wall.Migrations{FS: pm.Migrations.FS, Dir: pm.Migrations.Dir}))
	scope := wall.NewOrganization(t, cell, "acme")
	crypttest.Provision(t, keys, scope)
	rec := recordtest.Memory()
	if err = errors.Join(api.DeclareKinds(rec.Registry()), set.DeclareKinds(rec.Registry())); err != nil {
		t.Fatal(err)
	}
	fix := stationsfix.New(t, cell, keys, scope, map[string]string{pipelines.KindPlanItem: pipelines.Name, pipelines.KindStepItem: pipelines.Name})
	pool, station := fix.Provision(t)
	late := &jobs.Late{}
	reg := operate.NewRegistry()
	deps := moduletest.Deps()
	deps.Jobs, deps.Queue, deps.Stations = jobs.RegistryOf(reg), late.Units(), fix.Units()
	started, err := set.Start(t.Context(), deps)
	if err != nil {
		t.Fatal(err)
	}
	units := wall.Checker(t, cell)
	runs := runQueue(t, operate.Config{Cell: cell, Registry: reg, Crypt: keys, Recorder: rec, Units: units}, late)
	root, binary := privateRoot(t), testlib.NeedTool(t, "git")
	runner := &gitDoorRunner{setup: true}
	storage, err := role.NewStorage(t.Context(), root, binary, runner)
	if err != nil {
		t.Fatal(err)
	}
	hosting, err := gitmodule.NewOnDisk(gitmodule.Config{}, doorDisk{}, doorQueue{})
	if err != nil {
		t.Fatal(err)
	}
	parts := gitDoorParts{started: started, cell: cell, rec: rec, units: units}
	door := &gitDoorWorld{started: moduletest.Started{Started: started, Set: set, Jobs: reg}, cell: cell, scope: scope, rec: rec, units: units, parts: parts,
		storage: storage, runner: runner, root: root, binary: binary, url: url, hosting: hosting, clk: clock.NewFake(time.Unix(1_700_000_000, 0))}
	records := pipelines.New(set.Settings(pipelines.Name))
	return &pushWorld{gitDoorWorld: door, records: records, flights: pipelines.NewFlights(records, fix.Units()), fix: fix, pool: pool, station: station, runs: runs}
}

// runQueue starts the job queue of the config, which runs jobs as they come and tells each end of a run to the channel it answers, and
// hands it to the late queue the modules were started with.
func runQueue(t *testing.T, cfg operate.Config, late *jobs.Late) chan operate.Outcome {
	t.Helper()
	runs := make(chan operate.Outcome, 1024)
	cfg.Observer, cfg.Poll, cfg.Tick = outcomes{runs: runs}, 5*time.Millisecond, 5*time.Millisecond
	cfg.Clock = clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	op, err := operate.NewQueue(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err = late.Set(jobs.QueueOf(op)); err != nil {
		t.Fatal(err)
	}
	running, err := op.Start(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		if stopErr := running.Stop(ctx); stopErr != nil && !errors.Is(stopErr, context.Canceled) {
			t.Errorf("stopping the job queue: %v", stopErr)
		}
	})
	return runs
}

// listen serves the Git transport on a real listener for a caller who holds the one credential the test's authenticator knows, and may push.
func (w *pushWorld) listen(t *testing.T) {
	t.Helper()
	w.handOver(t)
	var log lockedBuffer
	wrap := func(srv *role.Server) (http.Handler, error) {
		return tuneGitDoor(w.parts, gitDoorAuthn{}, pushPermission{}, gitDoorClock{}, srv, allowPush)
	}
	stop, err := startGit(t.Context(), slog.New(slog.NewTextHandler(&log, nil)), gitDoorClock{},
		gitArgs{listen: "127.0.0.1:0", root: w.root, binary: w.binary}, w.runner, wrap)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		if stopErr := stop(ctx); stopErr != nil && !errors.Is(stopErr, context.Canceled) {
			t.Errorf("stopping the listener: %v", stopErr)
		}
	})
	match := listenerAddress.FindStringSubmatch(log.String())
	if match == nil {
		t.Fatalf("the listener log has no address: %q", log.String())
	}
	w.address = match[1] + match[2]
}

func (w *pushWorld) flightsOf(t *testing.T, pipeline string) []pipelines.Flight {
	t.Helper()
	var out []pipelines.Flight
	units := worktest.Units{Module: pipelines.Name, Recorder: w.rec, Checker: w.units}
	if err := units.Do(actortest.User(t.Context(), uuid.New(), uuid.New()), w.scope, true, func(ctx context.Context, u *work.Unit) (err error) {
		out, err = w.flights.ListFlights(ctx, u, pipeline, 0, 100)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// waitForFlights waits for the pipeline to hold n Flights, which the job of the push makes after the push's unit has committed: it looks
// when a job of the queue has ended, and not before the first look.
func (w *pushWorld) waitForFlights(t *testing.T, pipeline string, n int) []pipelines.Flight {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	for {
		if got := w.flightsOf(t, pipeline); len(got) >= n {
			return got
		}
		select {
		case <-w.runs:
		case <-ctx.Done():
			t.Fatalf("the pipeline %s holds %d Flights, want %d", pipeline, len(w.flightsOf(t, pipeline)), n)
		}
	}
}

// git runs the Git program in dir with no configuration of the machine and the one credential of the test's authenticator.
func (w *pushWorld) git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	base := []string{"-c", "http.extraHeader=Authorization: test-only-not-a-secret", "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "init.defaultBranch=main"}
	out, err := proc.Run(t.Context(), proc.Command{Program: w.binary, Args: append(base, args...), Dir: dir,
		Env: []string{"PATH=" + filepath.Dir(w.binary), "HOME=" + t.TempDir(), "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0"}, Timeout: 30 * time.Second})
	if err != nil {
		t.Fatalf("git %s: %v\n%s%s", strings.Join(args, " "), err, out.Stdout, out.Stderr)
	}
	return strings.TrimSpace(string(out.Stdout))
}

// makePipelines makes a pipeline of the world's pool for each name, linked to the repository it names.
func (w *pushWorld) makePipelines(t *testing.T, links map[string]uuid.UUID) {
	t.Helper()
	units := worktest.Units{Module: pipelines.Name, Recorder: w.rec, Checker: w.units}
	for name, link := range links {
		in := pipelines.NewPipeline{Name: name, RepositoryURL: "https://git.example.com/acme/open.git", PoolID: w.pool, RepositoryID: link}
		if err := units.Do(actortest.User(t.Context(), uuid.New(), uuid.New()), w.scope, false, func(ctx context.Context, u *work.Unit) error {
			_, err := w.records.Create(ctx, u, in)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
}

// commit writes the files into the working directory, commits them and answers the commit.
func (w *pushWorld) commit(t *testing.T, dir, message string, files map[string]string) string {
	t.Helper()
	for name, text := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	w.git(t, dir, "add", "-A")
	w.git(t, dir, "commit", "--quiet", "-m", message)
	return w.git(t, dir, "rev-parse", "HEAD")
}

// A push with the Git program over HTTP, with the credential, moves the ref; the module records it and its signal in the unit of the
// record, and the job of the pipelines module starts a queued Flight of the pipeline linked to the repository, at the pushed commit,
// with the paths the push changed read by Git when the ref moved, and no Flight of a pipeline that is not linked.
func TestAGitPushStartsAQueuedFlightOfTheLinkedPipeline(t *testing.T) {
	w := newPushWorld(t)
	made := w.create(t, "open", gitmodule.Private)
	w.makePipelines(t, map[string]uuid.UUID{"linked": made.ID, "elsewhere": uuid.New()})
	w.runner.set(true, nil)
	w.listen(t)
	dir := t.TempDir()
	w.git(t, dir, "init", "--quiet")
	first := w.commit(t, dir, "one", map[string]string{"a.txt": "one"})
	remote := "http://" + w.address + "/acme/open.git"
	w.git(t, dir, "push", "--quiet", remote, "main")

	f := w.waitForFlights(t, "linked", 1)[0]
	if f.Status != flight.Queued || f.Ref != "main" || f.Trigger == nil || f.Trigger.Commit != first || f.Trigger.RefKind != pipelines.RefBranch || f.Trigger.ChangedKnown {
		t.Fatalf("the Flight of the first push: %+v %+v", f, f.Trigger)
	}
	if item, _ := w.fix.ClaimQueued(t, w.station); item == uuid.Nil {
		t.Error("no plan work was queued for the Flight")
	}

	second := w.commit(t, dir, "two", map[string]string{"a.txt": "two", "src/b.go": "package b"})
	w.git(t, dir, "push", "--quiet", remote, "main")
	newest := w.waitForFlights(t, "linked", 2)[0]
	if newest.Trigger == nil || newest.Trigger.Commit != second || !newest.Trigger.ChangedKnown || !slices.Equal(newest.Trigger.Changed, []string{"a.txt", "src/b.go"}) {
		t.Fatalf("the Flight of the second push: %+v %+v", newest, newest.Trigger)
	}
	if got := w.flightsOf(t, "elsewhere"); len(got) != 0 {
		t.Errorf("a pipeline linked to no repository of this push started %d Flights", len(got))
	}
}
