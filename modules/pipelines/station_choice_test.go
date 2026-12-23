package pipelines_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/stationsfix"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/definition"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
)

// twoPools is a step on the pipeline's own pool and then one that needs it on the pool "cloud", on a Station with a GPU.
const twoPools = head + "  build: {run: make}\n  train: {run: make train, needs: build, station: {pool: cloud, labels: [gpu]}, secrets: {TOKEN: {store: local, key: db}}}\n"

// cloudWorld is a flight world with a second pool "cloud", a Station of it with no labels and one with gpu.
type cloudWorld struct {
	*flightWorld
	cloud      uuid.UUID
	plain, gpu stationsfix.Station
}

func newCloudWorld(t *testing.T) *cloudWorld {
	t.Helper()
	w := &cloudWorld{flightWorld: newFlightWorld(t)}
	w.cloud = w.fix.NewPool(t, "cloud")
	w.plain, w.gpu = w.fix.JoinPool(t, w.cloud), w.fix.JoinPool(t, w.cloud, "gpu", "zone=eu")
	return w
}

// planFor makes a pipeline, lets change prepare the pools for it, starts a Flight and has the pipeline's Station report src.
func (w *cloudWorld) planFor(t *testing.T, name, src string, change func(p pipelines.Pipeline)) (pipelines.Flight, pipelines.Pipeline) {
	t.Helper()
	made := w.pipeline(t, w.a, name)
	if change != nil {
		change(made)
	}
	f := w.mustStart(t, w.a, name, "")
	item, fence := w.fix.ClaimQueued(t, w.station)
	w.givenPlan(t, item, fence)
	if _, err := w.report(t, item, readResult(fence, src)); err != nil {
		t.Fatal(err)
	}
	return f, made
}

func (w *cloudWorld) serves(t *testing.T, p pipelines.Pipeline) { w.fix.Serves(t, w.cloud, listing(p)) }

// listing is a pool's list of the one pipeline, as it reads now.
func listing(p pipelines.Pipeline) stationsfix.PoolServes {
	seen := stationsfix.PoolPipeline{ID: p.ID, RepositoryURL: p.RepositoryURL, DefinitionPath: p.DefinitionPath, DefaultBranch: p.DefaultBranch}
	if p.RepositoryID != uuid.Nil {
		seen.RepositoryID = &p.RepositoryID
	}
	return stationsfix.PoolServes{Pipelines: []stationsfix.PoolPipeline{seen}}
}

// as runs fn in a unit of the first Organization, acting as the Station.
func (w *cloudWorld) as(t *testing.T, st stationsfix.Station, fn func(ctx context.Context, u *work.Unit) error) error {
	t.Helper()
	return w.units.Do(actortest.Station(t.Context(), st.ID, st.TokenRef, uuid.New()), w.a, false, fn)
}

// takeAs claims the next step item as the Station and reads it.
func (w *cloudWorld) takeAs(t *testing.T, st stationsfix.Station) held {
	t.Helper()
	item, fence := w.fix.ClaimQueued(t, st)
	h := held{item: item, fence: fence}
	if err := w.as(t, st, func(ctx context.Context, u *work.Unit) (err error) {
		h.work, err = w.flights.HeldStep(ctx, u, item, fence)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return h
}

func (w *cloudWorld) endAs(t *testing.T, st stationsfix.Station, h held, in pipelines.StepResult) {
	t.Helper()
	if err := w.as(t, st, func(ctx context.Context, u *work.Unit) error {
		_, err := w.flights.FinishStep(ctx, u, h.item, in)
		return err
	}); err != nil {
		t.Fatalf("the report of %s: %v", h.work.Step, err)
	}
}

func (w *cloudWorld) nothingFor(t *testing.T, sts ...stationsfix.Station) {
	t.Helper()
	for _, st := range sts {
		w.fix.NothingQueued(t, st)
	}
}

func TestAStepRunsOnThePoolAndTheLabelsItsStationAsksFor(t *testing.T) {
	w := newCloudWorld(t)
	f, _ := w.planFor(t, "payments", twoPools, func(p pipelines.Pipeline) { w.serves(t, p) })

	w.nothingFor(t, w.plain, w.gpu)
	build := w.take(t)
	w.mustEnd(t, build, okResult(build))

	w.nothingFor(t, w.station, w.plain) // another pool, and no gpu
	train := w.takeAs(t, w.gpu)
	if train.work.Step != "train" {
		t.Fatalf("the cloud Station took %q", train.work.Step)
	}
	steps := w.stepsOf(t, f.ID)
	if steps["build"].Pool != "builders" || steps["build"].StationID != w.station.ID || steps["train"].Pool != "cloud" ||
		steps["train"].StationID != w.gpu.ID || !slices.Equal(steps["train"].Labels, []string{"gpu"}) {
		t.Errorf("where the steps ran: build %+v, train %+v", steps["build"], steps["train"])
	}
	w.endAs(t, w.gpu, train, okResult(train))
	if got := w.flightOf(t, f.ID).Status; got != flight.Succeeded {
		t.Errorf("the Flight ended %s", got)
	}
}

// The station at the top of the file is where every step goes that says nothing else.
func TestTheStationOfTheFileIsTheDefaultOfItsSteps(t *testing.T) {
	w := newCloudWorld(t)
	src := "station: {pool: cloud}\n" + head + "  a: {run: make a}\n  b: {run: make b, station: {labels: [gpu]}}\n"
	f, _ := w.planFor(t, "payments", src, func(p pipelines.Pipeline) { w.serves(t, p) })
	w.wantNothingToClaim(t)
	steps := w.stepsOf(t, f.ID)
	if steps["a"].Pool != "cloud" || steps["b"].Pool != "cloud" || len(steps["a"].Labels) != 0 || !slices.Equal(steps["b"].Labels, []string{"gpu"}) {
		t.Errorf("a %+v, b %+v", steps["a"], steps["b"])
	}
}

// A file cannot send a step to a pool that does not take the pipeline's work, or to one that is not there: the Flight fails at planning
// and names the key. Listing the repository is as good as listing the pipeline.
func TestAFileCannotReachAPoolThatDoesNotServeItsPipeline(t *testing.T) {
	for name, c := range map[string]struct {
		src    string
		events []string
		serves func(p pipelines.Pipeline) stationsfix.PoolServes
		says   string
	}{
		"a pool that lists nothing": {twoPools, nil, nil, "does not serve this pipeline"},
		"a pool that lists another": {twoPools, nil, func(pipelines.Pipeline) stationsfix.PoolServes {
			return stationsfix.PoolServes{Repositories: []uuid.UUID{uuid.New()}}
		}, "does not serve this pipeline"},
		"no such pool":           {head + "  train: {run: x, station: {pool: nowhere}}\n", nil, nil, `no pool of Stations named "nowhere"`},
		"a pool for pushes only": {twoPools, []string{"push"}, listing, "manual"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newCloudWorld(t)
			f, _ := w.planFor(t, "payments", c.src, func(p pipelines.Pipeline) {
				var serves stationsfix.PoolServes
				if c.serves != nil {
					serves = c.serves(p)
				}
				serves.Events = c.events
				w.fix.Serves(t, w.cloud, serves)
			})
			got := w.flightOf(t, f.ID)
			if got.Status != flight.Failed || got.Cause != pipelines.CauseDefinitionInvalid || len(got.Problems) != 1 ||
				!strings.HasPrefix(got.Problems[0].Path, "steps.train.station") || !strings.Contains(got.Problems[0].Message, c.says) || got.Problems[0].Line == 0 {
				t.Errorf("the Flight is %s %s with %+v, want a problem saying %q", got.Status, got.Cause, got.Problems, c.says)
			}
			w.nothingFor(t, w.station, w.plain, w.gpu)
		})
	}
}

// A pool that lists others does not take the work even of the pipelines that chose it: no Flight starts.
func TestAPoolThatListsOthersStartsNoFlightOfItsOwnPipelines(t *testing.T) {
	w := newCloudWorld(t)
	w.pipeline(t, w.a, "payments")
	w.fix.Serves(t, w.pool, stationsfix.PoolServes{Repositories: []uuid.UUID{uuid.New()}})
	_, err := w.start(t, w.a, "payments", "")
	var refused *pipelines.Refusal
	if !errors.Is(err, pipelines.ErrNoPool) || !errors.As(err, &refused) || !strings.Contains(refused.Detail, "does not serve this pipeline") {
		t.Fatalf("a start on a pool that serves others: %v", err)
	}
	w.wantNothingToClaim(t)
}

// What a pool serves is asked again when a step is queued and when a Station reads it, so a change in between holds.
func TestAPoolThatStopsServingIsGivenNoMoreSteps(t *testing.T) {
	t.Run("before the step is queued", func(t *testing.T) {
		w := newCloudWorld(t)
		f, _ := w.planFor(t, "payments", twoPools, func(p pipelines.Pipeline) { w.serves(t, p) })
		build := w.take(t)
		w.fix.Serves(t, w.cloud, stationsfix.PoolServes{})
		w.mustEnd(t, build, okResult(build))
		w.nothingFor(t, w.gpu)
		w.wantPoolRefusal(t, f.ID, "train")
	})
	t.Run("before the Station reads it", func(t *testing.T) {
		w := newCloudWorld(t)
		f, _ := w.planFor(t, "payments", twoPools, func(p pipelines.Pipeline) { w.serves(t, p) })
		build := w.take(t)
		w.mustEnd(t, build, okResult(build))
		item, fence := w.fix.ClaimQueued(t, w.gpu)
		w.fix.Serves(t, w.cloud, stationsfix.PoolServes{Repositories: []uuid.UUID{uuid.New()}})
		var got pipelines.StepWork
		if err := w.as(t, w.gpu, func(ctx context.Context, u *work.Unit) (err error) {
			got, err = w.flights.HeldStep(ctx, u, item, fence)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if !got.Refused || got.Run != "" || got.CloneToken != "" || len(got.Secrets) != 0 {
			t.Errorf("the Station was given %+v, want a refusal and nothing to run", got)
		}
		w.wantPoolRefusal(t, f.ID, "train")
	})
}

func (w *cloudWorld) wantPoolRefusal(t *testing.T, id uuid.UUID, step string) {
	t.Helper()
	s := w.stepsOf(t, id)[step]
	if s.Status != flight.StepFailed || s.Cause != pipelines.CausePoolNotAllowed || w.flightOf(t, id).Status != flight.Failed {
		t.Errorf("the step is %s %s and the Flight %s", s.Status, s.Cause, w.flightOf(t, id).Status)
	}
}

func TestAWaitingStepSaysWhichPoolOrLabelItWaitsFor(t *testing.T) {
	w := newCloudWorld(t)
	src := "station: {pool: cloud}\n" + head + "  gpu: {run: a, station: {labels: [gpu]}}\n  none: {run: b, station: {labels: [arm64]}}\n  both: {run: c, station: {labels: [gpu, big]}}\n  any: {run: d}\n"
	f, _ := w.planFor(t, "payments", src, func(p pipelines.Pipeline) { w.serves(t, p) })
	wait := func(step string) string { return w.stepsOf(t, f.ID)[step].Wait }
	if got := wait("any"); got != `No Station of the pool "cloud" is connected.` {
		t.Errorf("with no Station: %q", got)
	}
	w.fix.TryClaim(t, w.plain) // the Station asks for work, so it is seen
	if got := wait("gpu"); got != `No connected Station of the pool "cloud" has the label "gpu".` {
		t.Errorf("without the label: %q", got)
	}
	w.fix.JoinPool(t, w.cloud, "big")
	for _, st := range []stationsfix.Station{w.gpu, w.fix.JoinPool(t, w.cloud, "big")} {
		w.seen(t, st)
	}
	for step, want := range map[string]string{
		"none": `No connected Station of the pool "cloud" has the label "arm64".`,
		"both": `No one connected Station of the pool "cloud" has all of the labels "big", "gpu".`,
	} {
		if got := wait(step); got != want {
			t.Errorf("%s: %q, want %q", step, got, want)
		}
	}
}

// seen notes that a Station was here, as its requests do.
func (w *cloudWorld) seen(t *testing.T, st stationsfix.Station) { w.fix.Seen(t, st) }

func TestTwoStationsOfAPoolDoNotBothTakeAStep(t *testing.T) {
	w := newCloudWorld(t)
	w.planFor(t, "payments", "station: {pool: cloud}\n"+head+"  a: {run: a}\n", func(p pipelines.Pipeline) { w.serves(t, p) })
	var wg sync.WaitGroup
	got := make(chan bool, 2)
	for _, st := range []stationsfix.Station{w.plain, w.gpu} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, ok := w.fix.TryClaim(t, st)
			got <- ok
		}()
	}
	wg.Wait()
	if a, b := <-got, <-got; a == b {
		t.Errorf("the two claims answered %v and %v, want one of them to take the step", a, b)
	}
}

// Running again only what failed sends the step to its own pool, and cancel reaches steps on both pools.
func TestRunAgainAndCancelAcrossPools(t *testing.T) {
	w := newCloudWorld(t)
	f, _ := w.planFor(t, "payments", twoPools, func(p pipelines.Pipeline) { w.serves(t, p) })
	build := w.take(t)
	w.mustEnd(t, build, okResult(build))
	train := w.takeAs(t, w.gpu)
	w.endAs(t, w.gpu, train, failResult(train, pipelines.CodeScriptExit))

	var again pipelines.Flight
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) (err error) {
		again, err = w.flights.Rerun(ctx, u, f.ID, pipelines.RerunSelection{Failed: true})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	w.wantNothingToClaim(t)
	if s := w.stepsOf(t, again.ID); s["train"].Status != flight.StepQueued || s["train"].Pool != "cloud" || s["build"].Pool != "builders" {
		t.Fatalf("the repeat: %+v", s)
	}
	if _, err := w.cancel(t, person, again.ID, "enough"); err != nil {
		t.Fatal(err)
	}
	w.nothingFor(t, w.gpu)
}

// A step with a secret sent to a pool that does not serve its pipeline is refused by the check of the file and by the planning (the case
// above, and the claim in TestAPoolThatStopsServingIsGivenNoMoreSteps): all with the same definition, whose second step has a secret.
func TestACheckRefusesASecretStepSentToAPoolThatDoesNotServe(t *testing.T) {
	s := newFlightServer(t)
	s.pipeline(t, "payments", s.pool)
	s.fix.NewPool(t, "other")
	got, _ := s.send(t, "owner", "POST", "/pipelines/validate", `{"pipeline":"payments","definition":`+jsonString("steps:\n  a: {image: registry.example.com/i:1, run: x, station: {pool: builders}, secrets: {TOKEN: {store: local, key: db}}}\n  b: {image: registry.example.com/i:1, run: x, station: {pool: other}, secrets: {TOKEN: {store: local, key: db}}}\n")+`}`)
	if got.status != 200 || fmt.Sprint(got.body["valid"]) != "false" || !strings.Contains(fmt.Sprint(got.body["problems"]), `the pool "other" does not serve this pipeline`) {
		t.Errorf("the check: %d %v", got.status, got.body)
	}
}

// The check of a text says what a Flight would: a pool that is not there, and, for a pipeline named, a pool that does not serve it.
func TestACheckNamesThePoolsAFileMayNotUse(t *testing.T) {
	s := newFlightServer(t)
	check := func(body string) (bool, string) {
		t.Helper()
		got, _ := s.send(t, "owner", "POST", "/pipelines/validate", body)
		if got.status != 200 {
			t.Fatalf("the check: %d %v", got.status, got.body)
		}
		return fmt.Sprint(got.body["valid"]) != "false", fmt.Sprint(got.body["problems"])
	}
	if ok, said := check(`{"definition":` + jsonString("steps:\n  a: {image: registry.example.com/i:1, run: x, station: {pool: nowhere}}\n") + `}`); ok || !strings.Contains(said, `no pool of Stations named "nowhere"`) {
		t.Errorf("an unknown pool: %v %s", ok, said)
	}
	if ok, said := check(`{"definition":` + jsonString("steps:\n  a: {image: registry.example.com/i:1, run: x}\n") + `}`); !ok {
		t.Errorf("a file with no station: %s", said)
	}
}

// A pool lists a pipeline as it was: where it reads from and which file. Changing that ends the listing, whoever may change the pipeline.
func TestAChangeOfWhereThePipelineReadsFromEndsThePoolsListing(t *testing.T) {
	w := newCloudWorld(t)
	p := w.pipeline(t, w.a, "payments")
	w.serves(t, p)
	elsewhere := "https://git.example.com/other/repository.git"
	if err := w.units.Do(actortest.User(t.Context(), uuid.New(), uuid.New()), w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.records.Update(ctx, u, p.ID, p.Version, pipelines.Change{RepositoryURL: &elsewhere})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	f := w.mustStart(t, w.a, "payments", "")
	item, fence := w.fix.ClaimQueued(t, w.station)
	w.givenPlan(t, item, fence)
	if _, err := w.report(t, item, readResult(fence, twoPools)); err != nil {
		t.Fatal(err)
	}
	got := w.flightOf(t, f.ID)
	if got.Status != flight.Failed || len(got.Problems) != 1 || !strings.Contains(got.Problems[0].Message, "has ended") {
		t.Errorf("the Flight is %s with %+v, want the listing to have ended", got.Status, got.Problems)
	}
	w.nothingFor(t, w.station, w.plain, w.gpu)
}

// Taking the last pipeline off a pool's list leaves it closed, not open to whatever chose it as its own.
func TestAPoolWhoseLastListingIsRemovedStaysClosed(t *testing.T) {
	w := newCloudWorld(t)
	w.pipeline(t, w.a, "payments")
	w.fix.Serves(t, w.pool, stationsfix.PoolServes{Repositories: []uuid.UUID{uuid.New()}})
	w.fix.Serves(t, w.pool, stationsfix.PoolServes{})
	if _, err := w.start(t, w.a, "payments", ""); !errors.Is(err, pipelines.ErrNoPool) {
		t.Fatalf("a start on a closed pool: %v", err)
	}
}

// A pool that lists a repository is asked whether the pipeline's address is that repository's own, which only the Git server knows. A repeat
// of a run while it does not answer goes by what the run recorded, that its steps were queued for that pool, and a Station is still given
// nothing until the Git server has said so.
func TestARunIsRepeatedOnItsPoolWhileGitDoesNotAnswer(t *testing.T) {
	w := newCloudWorld(t)
	repo := w.repository("payments")
	w.linked0(t, "payments", repo)
	w.fix.Serves(t, w.cloud, stationsfix.PoolServes{Repositories: []uuid.UUID{repo}})
	f := w.mustStart(t, w.a, "payments", "")
	item, fence := w.fix.ClaimQueued(t, w.station)
	w.givenPlan(t, item, fence)
	if _, err := w.report(t, item, readResult(fence, head+"  build: {run: make}\n  train: {run: make train, needs: build, station: {pool: cloud}}\n")); err != nil {
		t.Fatal(err)
	}
	build := w.take(t)
	w.mustEnd(t, build, okResult(build))
	train := w.takeAs(t, w.gpu)
	w.endAs(t, w.gpu, train, failResult(train, pipelines.CodeScriptExit))

	w.repos.err = errors.New("no answer")
	again := w.mustRerun(t, f.ID, pipelines.RerunSelection{Failed: true})
	if s := w.stepsOf(t, again.ID); s["train"].Status != flight.StepQueued || s["train"].Pool != "cloud" {
		t.Fatalf("the repeat: %+v", s)
	}
	queued, held := w.fix.ClaimQueued(t, w.gpu)
	err := w.as(t, w.gpu, func(ctx context.Context, u *work.Unit) error {
		_, err := w.flights.HeldStep(ctx, u, queued, held)
		return err
	})
	if err == nil {
		t.Error("a Station was given the step while nobody could say the pool takes it")
	}
}

// givenPlan is the Station's read of its plan item, at which the run records where its definition is read from.
func (w *cloudWorld) givenPlan(t *testing.T, item uuid.UUID, fence int64) {
	t.Helper()
	if err := w.asStation(t, func(ctx context.Context, u *work.Unit) error {
		_, err := w.flights.HeldPlan(ctx, u, item, fence)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// moved is what somebody who may change a pipeline does between the read of a run's definition and its next step or its repeat.
type moved struct {
	readAt, link   bool // the address is left where the definition was read; a repository is linked afterwards
	repeat, listed bool // the run is repeated; the definition was read where the pipeline still reads it from
}

// readThenMoved starts a run whose definition is read from one place, moves the pipeline as told and limits the pool "cloud" to it.
func (w *cloudWorld) readThenMoved(t *testing.T, c moved) (pipelines.Flight, held) {
	t.Helper()
	const src = head + "  build: {run: make}\n  train: {run: make train, needs: build}\n"
	const own, other = "https://git.example.com/flights-a/payments.git", "https://git.example.com/somebody/else.git"
	repo := w.repository("payments")
	p := w.pipeline(t, w.a, "payments")
	read, address := other, own
	if c.listed || c.link {
		read = own
	}
	if c.readAt {
		address = other
	}
	p = w.change(t, p, pipelines.Change{RepositoryURL: &read, RepositoryID: ptr(uuid.Nil)}) // an address of the server's own is linked by itself, unless this is said
	f := w.mustStart(t, w.a, "payments", "")
	item, fence := w.fix.ClaimQueued(t, w.station)
	w.givenPlan(t, item, fence)
	if _, err := w.report(t, item, readResult(fence, src)); err != nil {
		t.Fatal(err)
	}
	build := w.take(t)
	if c.repeat {
		w.mustEnd(t, build, failResult(build, pipelines.CodeScriptExit))
	}

	after := pipelines.Change{RepositoryURL: &address, PoolID: &w.cloud}
	// The pool lists the pipeline as it reads from its own address, or the repository linked to it.
	serves := listing(p)
	serves.Pipelines[0].RepositoryURL = own
	if c.link {
		after.RepositoryID, serves = &repo, stationsfix.PoolServes{Repositories: []uuid.UUID{repo}}
	}
	w.change(t, p, after)
	w.fix.Serves(t, w.cloud, serves)
	return f, build
}

// Somebody who may change a pipeline reads a definition from a repository of their own on the ordinary pool, then sets the address back
// and the pool to one that lists this pipeline. Neither the next step nor a repeat of the run goes there, and a pool takes the run that
// read its definition where the pipeline still reads it from.
func TestAListedPoolTakesOnlyARunThatReadFromWhereThePipelineReadsNow(t *testing.T) {
	for name, c := range map[string]moved{
		"the next step, address set back":  {},
		"a repeat, address set back":       {repeat: true},
		"the next step, linked afterwards": {link: true},
		"a repeat, linked afterwards":      {link: true, repeat: true},
		"the next step, the address left":  {readAt: true},
		"the next step, read where it is":  {listed: true},
		"a repeat, read where it is":       {listed: true, repeat: true},
	} {
		t.Run(name, func(t *testing.T) {
			w := newCloudWorld(t)
			f, build := w.readThenMoved(t, c)
			switch {
			case c.repeat && !c.listed:
				w.wantNoRepeat(t, f.ID)
			case c.repeat:
				w.wantQueuedOnCloud(t, w.mustRerun(t, f.ID, pipelines.RerunSelection{}).ID, "build")
			case c.listed:
				w.mustEnd(t, build, okResult(build))
				w.wantQueuedOnCloud(t, f.ID, "train")
			default:
				w.mustEnd(t, build, okResult(build))
				w.wantPoolRefusal(t, f.ID, "train")
			}
		})
	}
}

func (w *cloudWorld) wantQueuedOnCloud(t *testing.T, run uuid.UUID, step string) {
	t.Helper()
	if got := w.stepsOf(t, run)[step]; got.Status != flight.StepQueued || got.Pool != "cloud" {
		t.Errorf("%s is %+v, want queued for the pool cloud", step, got)
	}
}

func (w *cloudWorld) wantNoRepeat(t *testing.T, id uuid.UUID) {
	t.Helper()
	flights := len(w.flightsOf(t, "payments"))
	if _, err := w.rerun(t, id, pipelines.RerunSelection{}); !errors.Is(err, pipelines.ErrNoPool) || len(w.flightsOf(t, "payments")) != flights {
		t.Errorf("the repeat: %v", err)
	}
	w.nothingFor(t, w.plain, w.gpu)
}

// A step its pool refuses is answered as refused to a Station of any age, never as work: not even as the commands that tell an older
// Station to be updated.
func TestARefusedStepIsNeverAnsweredAsWork(t *testing.T) {
	w := pipelines.StepWork{Refused: true, Outputs: []definition.Output{{Name: "note"}}}
	if got := w.For(nil); !got.Refused || got.Run != "" {
		t.Errorf("an older Station is answered %+v", got)
	}
}

// A plan item given twice, with the pipeline pointed elsewhere between the two, leaves no source a pool can list: which of the two the
// definition came from is not known.
func TestAPlanGivenFromTwoPlacesGoesToNoListedPool(t *testing.T) {
	w := newCloudWorld(t)
	p := w.pipeline(t, w.a, "payments")
	f := w.mustStart(t, w.a, "payments", "")
	item, fence := w.fix.ClaimQueued(t, w.station)
	own, other := p.RepositoryURL, "https://git.example.com/somebody/else.git"
	w.givenPlan(t, item, fence)
	p = w.change(t, p, pipelines.Change{RepositoryURL: &other})
	w.givenPlan(t, item, fence)
	p = w.change(t, p, pipelines.Change{RepositoryURL: &own})
	w.serves(t, p)
	if _, err := w.report(t, item, readResult(fence, twoPools)); err != nil {
		t.Fatal(err)
	}
	got := w.flightOf(t, f.ID)
	if got.Status != flight.Failed || len(got.Problems) != 1 || !strings.Contains(got.Problems[0].Message, "start a new run") {
		t.Errorf("the Flight is %s with %+v", got.Status, got.Problems)
	}
}

// A step the file or the pool makes strict is handed to its Station with why, and where that is changed; any other with nothing.
func TestAStrictStepIsHandedOutWithWhy(t *testing.T) {
	for name, c := range map[string]struct {
		step   string
		strict bool
		says   string
	}{
		"nothing says":     {"", false, ""},
		"the step says":    {", sandbox: strict", false, "the step says sandbox: strict"},
		"the pool is set":  {"", true, `the pool "builders" is set to strict steps`},
		"both, the step's": {", sandbox: strict", true, `the pool "builders"`},
	} {
		t.Run(name, func(t *testing.T) {
			w := newCloudWorld(t)
			if c.strict {
				w.fix.Installs(t, w.pool, false)
			}
			w.planFor(t, "payments", head+"  build: {run: make"+c.step+"}\n", nil)
			got := w.take(t).work.Strict
			if (got == "") != (c.says == "") || !strings.Contains(got, c.says) {
				t.Errorf("strict is %q, want %q", got, c.says)
			}
		})
	}
}

// A clean-up step keeps the Station and pool it asks for, with its services and the run's variables: after a cancel, and in a repeat.
func TestACleanUpAndARepeatKeepTheStepsStationAndPool(t *testing.T) {
	w := newCloudWorld(t)
	src := "containers:\n  db: {service: true, image: 'registry.example/db:1'}\n" + head +
		"  build: {run: make}\n  clean: {run: make clean, when: always, services: [db], station: {pool: cloud, labels: [gpu]}}\n"
	f, _ := w.planFor(t, "payments", src, func(p pipelines.Pipeline) { w.serves(t, p) })
	build := w.take(t)
	if _, err := w.cancel(t, person, f.ID, "enough"); err != nil {
		t.Fatal(err)
	}
	w.nothingFor(t, w.plain, w.gpu)
	w.mustEnd(t, build, stoppedResult(build))
	w.nothingFor(t, w.station, w.plain)
	clean := w.takeAs(t, w.gpu)
	w.wantOnCloudGPU(t, f.ID, "clean")
	if len(clean.work.Services) != 1 || clean.work.Env["LAUNCHWAY_FLIGHT_STATE"] != "canceled" {
		t.Errorf("the clean-up on the other pool: services %v, state %q", clean.work.Services, clean.work.Env["LAUNCHWAY_FLIGHT_STATE"])
	}
	w.endAs(t, w.gpu, clean, okResult(clean))

	var again pipelines.Flight
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) (err error) {
		again, err = w.flights.Rerun(ctx, u, f.ID, pipelines.RerunSelection{Failed: true})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	build = w.take(t)
	w.mustEnd(t, build, okResult(build))
	w.nothingFor(t, w.station, w.plain)
	w.takeAs(t, w.gpu)
	w.wantOnCloudGPU(t, again.ID, "clean")
}

func (w *cloudWorld) wantOnCloudGPU(t *testing.T, run uuid.UUID, step string) {
	t.Helper()
	if s := w.stepsOf(t, run)[step]; s.Pool != "cloud" || !slices.Equal(s.Labels, []string{"gpu"}) {
		t.Errorf("%s runs on %q with %v", step, s.Pool, s.Labels)
	}
}
