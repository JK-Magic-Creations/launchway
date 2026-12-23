package pipelines_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/stationsfix"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
)

func (w *flightWorld) askRead(t *testing.T, scope tenancy.Scope, pipeline, ref string) (r pipelines.FileRead, asked bool, err error) {
	t.Helper()
	err = w.do(t, scope, false, func(ctx context.Context, u *work.Unit) (e error) {
		r, asked, e = w.flights.AskFileRead(ctx, u, pipeline, ref)
		return e
	})
	return r, asked, err
}

func (w *flightWorld) mustAskRead(t *testing.T, pipeline, ref string) pipelines.FileRead {
	t.Helper()
	r, asked, err := w.askRead(t, w.a, pipeline, ref)
	if err != nil || !asked || r.Status != pipelines.FileReadWaiting {
		t.Fatalf("asking for the file: %+v, asked %t, %v", r, asked, err)
	}
	return r
}

func (w *flightWorld) fileRead(t *testing.T, pipeline string, id uuid.UUID) pipelines.FileRead {
	t.Helper()
	var r pipelines.FileRead
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) (e error) {
		r, e = w.flights.GetFileRead(ctx, u, pipeline, id)
		return e
	}); err != nil {
		t.Fatal(err)
	}
	return r
}

// heard has the Station be heard of now, as each of its requests does.
func (w *flightWorld) heard(t *testing.T) {
	t.Helper()
	if err := wall.InOrg(t.Context(), w.a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		return w.fix.Queue.Seen(ctx, tx, w.a, w.station.ID)
	}); err != nil {
		t.Fatal(err)
	}
}

func (w *flightWorld) readOver(t *testing.T, id uuid.UUID) {
	t.Helper()
	w.runJobs(t, []queuedJob{{kind: pipelines.JobFileReadOver, payload: []byte(`{"read":"` + id.String() + `"}`)}}, w.flights.FileReadOver)
}

// A Station of the pool is given the place of the file of a pipeline that never ran, as for a Flight, and there is no file until it has read it.
func TestAStationIsGivenTheReadThatWasAsked(t *testing.T) {
	w := newFlightWorld(t)
	w.pipeline(t, w.a, "payments")
	w.mustAskRead(t, "payments", "")
	item, fence := w.fix.ClaimQueued(t, w.station)
	got := w.heldPlanOf(t, item, fence)
	if got.Ref != "main" || got.RepositoryURL == "" || got.DefinitionPath == "" {
		t.Errorf("the work: %+v", got)
	}
	if got.CloneToken != "" || got.Credential != nil || got.CredentialWithheld != pipelines.WithheldNoGrant {
		t.Errorf("what it reads with: %+v", got)
	}
	if _, err := w.fileOf(t, w.a, "payments", "", 0); !refusedWith(err, pipelines.ErrNoFile, "has not yet") {
		t.Errorf("the file before it was read: %v", err)
	}
}

// The file a Station read because somebody asked is shown from then on, and says which read brought it.
func TestAStationReadsTheFileWhenItIsAskedTo(t *testing.T) {
	w := newFlightWorld(t)
	w.pipeline(t, w.a, "payments")
	asked := w.mustAskRead(t, "payments", "")
	item, fence := w.fix.ClaimQueued(t, w.station)
	w.heldPlanOf(t, item, fence)
	if _, err := w.report(t, item, readResult(fence, commented)); err != nil {
		t.Fatal(err)
	}
	if r := w.fileRead(t, "payments", asked.ID); r.Status != pipelines.FileReadDone || r.Commit != testCommit || r.RefKind != pipelines.RefBranch || r.EndedAt == nil {
		t.Errorf("the read: %+v", r)
	}
	file, err := w.fileOf(t, w.a, "payments", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if file.Text != commented || file.Commit != testCommit || file.Ref != "main" || file.ReadAt == nil {
		t.Errorf("the file: %+v", file)
	}
	if file.Flight != nil || file.Read == nil || file.Read.ID != asked.ID {
		t.Errorf("the file was read for %+v, %+v", file.Flight, file.Read)
	}
}

// A read makes no Flight, is recorded once however often its result comes, and is asked for by the pipeline's own Organization only.
func TestAReadMakesNoFlightAndIsRecordedOnce(t *testing.T) {
	w := newFlightWorld(t)
	w.pipeline(t, w.a, "payments")
	w.mustAskRead(t, "payments", "")
	item, fence := w.fix.ClaimQueued(t, w.station)
	w.heldPlanOf(t, item, fence)
	for _, again := range []bool{false, true} {
		if replayed, err := w.report(t, item, readResult(fence, commented)); err != nil || replayed != again {
			t.Fatalf("the report: replayed %t, %v", replayed, err)
		}
	}
	if n := w.holdingsOf(t, w.a); n.Flights != 0 || n.StepAttempts != 0 {
		t.Errorf("the read made a Flight: %+v", n)
	}
	if n, m := len(w.entriesOf(pipelines.KindFileReadAsked)), len(w.entriesOf(pipelines.KindFileReadEnded)); n != 1 || m != 1 {
		t.Errorf("%d entries of the asking and %d of the end", n, m)
	}
	if _, _, err := w.askRead(t, w.b, "payments", ""); !errors.Is(err, pipelines.ErrNotFound) {
		t.Errorf("asked by another Organization: %v", err)
	}
}

// A read has the credential the Flights of the pipeline have, under the same grant, and the clone credential of a repository that is hosted here.
func TestAReadHasTheCredentialsOfAFlight(t *testing.T) {
	w := newFlightWorld(t)
	p := w.pipeline(t, w.a, "payments")
	ref := pipe("payments").Credential
	w.mustGrantUse(t, pipelines.UseGit, ref.Store, ref.Key, pipelines.GrantToPipeline, p.ID)
	w.mustAskRead(t, "payments", "")
	item, fence := w.fix.ClaimQueued(t, w.station)
	if got := w.heldPlanOf(t, item, fence); got.Credential == nil || got.Credential.Key != ref.Key {
		t.Errorf("with a grant: %+v", got)
	}
	repo := w.repository("repo")
	w.linked0(t, "hosted", repo)
	read := w.mustAskRead(t, "hosted", "")
	item, fence = w.fix.ClaimQueued(t, w.station)
	got := w.heldPlanOf(t, item, fence)
	if grant, err := w.reads(t, w.a, got.CloneToken); err != nil || grant.Repository != repo {
		t.Errorf("the clone credential: %+v, %v", grant, err)
	}
	rows := w.entriesOf(pipelines.KindCloneCredential)
	if len(rows) != 1 || rows[0].Target.ID != read.ID {
		t.Errorf("its entries: %+v", rows)
	}
	if _, err := w.report(t, item, readResult(fence, threeSteps)); err != nil {
		t.Fatal(err)
	}
	if _, err := w.reads(t, w.a, got.CloneToken); err == nil {
		t.Error("the credential reads after the read has ended")
	}
}

// Asking again gives the read that waits, or that ended a moment ago; later it is read anew, and the newer file is shown.
func TestTheSameRefIsNotReadTwiceAtOnce(t *testing.T) {
	w := newOutageWorld(t)
	w.pipeline(t, w.a, "payments")
	first := w.mustAskRead(t, "payments", "main")
	same := func(what string) {
		t.Helper()
		if r, asked, err := w.askRead(t, w.a, "payments", "refs/heads/main"); err != nil || asked || r.ID != first.ID {
			t.Errorf("%s: %+v, asked %t, %v", what, r, asked, err)
		}
	}
	same("while it waits")
	item, fence := w.fix.ClaimQueued(t, w.station)
	if _, err := w.report(t, item, readResult(fence, commented)); err != nil {
		t.Fatal(err)
	}
	same("just after it was read")
	w.pass(pipelines.FileReadFresh + time.Second)
	w.mustAskRead(t, "payments", "main")
	item, fence = w.fix.ClaimQueued(t, w.station)
	if _, err := w.report(t, item, readResult(fence, "# newer\n"+threeSteps)); err != nil {
		t.Fatal(err)
	}
	if file, err := w.fileOf(t, w.a, "payments", "main", 0); err != nil || !strings.HasPrefix(file.Text, "# newer") {
		t.Errorf("the file after the second read: %+v, %v", file, err)
	}
	w.pass(time.Minute)
	f := w.readAt(t, "payments", "main", reads("# of a Flight\n"+threeSteps))
	if file, err := w.fileOf(t, w.a, "payments", "main", 0); err != nil || file.Flight == nil || file.Flight.ID != f.ID {
		t.Errorf("the file after a later Flight: %+v, %v", file, err)
	}
}

// A read that failed a moment ago is given again as well, so that asking over and over does not ask the Git server each time.
func TestAReadThatFailedIsGivenAgainForAMoment(t *testing.T) {
	w := newOutageWorld(t)
	w.pipeline(t, w.a, "payments")
	first := w.mustAskRead(t, "payments", "release/1")
	item, fence := w.fix.ClaimQueued(t, w.station)
	if _, err := w.report(t, item, pipelines.PlanResult{Fence: fence, Outcome: stations.OutcomeFailed, Code: pipelines.CodeNoRef}); err != nil {
		t.Fatal(err)
	}
	if r, asked, err := w.askRead(t, w.a, "payments", "release/1"); err != nil || asked || r.ID != first.ID || r.Code != pipelines.CodeNoRef {
		t.Errorf("just after it failed: %+v, asked %t, %v", r, asked, err)
	}
	w.wantNothingToClaim(t)
	w.pass(pipelines.FileReadFresh + time.Second)
	w.mustAskRead(t, "payments", "release/1")
}

// A read that brings no file says why, in the read and in place of the file.
func TestAReadThatFailsSaysWhy(t *testing.T) {
	for _, code := range []string{pipelines.CodeNoRef, pipelines.CodeNoFile, pipelines.CodeFileTooLarge, pipelines.CodeAccessRefused, pipelines.CodeGitFailed, pipelines.CodeUnreachable} {
		t.Run(code, func(t *testing.T) {
			w := newFlightWorld(t)
			w.pipeline(t, w.a, "payments")
			asked := w.mustAskRead(t, "payments", "")
			item, fence := w.fix.ClaimQueued(t, w.station)
			if _, err := w.report(t, item, pipelines.PlanResult{Fence: fence, Outcome: stations.OutcomeFailed, Code: code}); err != nil {
				t.Fatal(err)
			}
			r := w.fileRead(t, "payments", asked.ID)
			if r.Status != pipelines.FileReadFailed || r.Code != code || r.Problem == "" {
				t.Errorf("the read: %+v", r)
			}
			if _, err := w.fileOf(t, w.a, "payments", "", 0); !refusedWith(err, pipelines.ErrNoFile, strings.TrimSuffix(r.Problem, ".")) {
				t.Errorf("the file: %v, want %q in it", err, r.Problem)
			}
			w.wantNothingToClaim(t)
		})
	}
}

// A read of some other file than a pipeline file, which a path may lead to, keeps nothing of it.
func TestAReadOfNoPipelineFileKeepsNothing(t *testing.T) {
	w := newFlightWorld(t)
	w.pipeline(t, w.a, "payments")
	asked := w.mustAskRead(t, "payments", "")
	item, fence := w.fix.ClaimQueued(t, w.station)
	if _, err := w.report(t, item, readResult(fence, "DB_HOST=db.example.com\n")); err != nil {
		t.Fatal(err)
	}
	r := w.fileRead(t, "payments", asked.ID)
	if r.Status != pipelines.FileReadFailed || r.Code != pipelines.CodeNoPipelineFile || strings.Contains(r.Problem, "db.example.com") {
		t.Errorf("the read: %+v", r)
	}
	if got, err := w.fileOf(t, w.a, "payments", "", 0); !errors.Is(err, pipelines.ErrNoFile) || got.Text != "" {
		t.Errorf("the file: %q, %v", got.Text, err)
	}
}

// A read no Station does is given up, and says whether one is connected; the item is taken back, so that a Station that comes later has nothing to do.
func TestAReadNoStationDoesIsGivenUp(t *testing.T) {
	w := newOutageWorld(t)
	w.pipeline(t, w.a, "payments")
	alone := w.mustAskRead(t, "payments", "")
	if alone.Connected {
		t.Error("a Station that was never heard of is called connected")
	}
	w.readOver(t, alone.ID)
	if r := w.fileRead(t, "payments", alone.ID); r.Status != pipelines.FileReadFailed || r.Code != pipelines.CodeNoStation {
		t.Errorf("with no Station: %+v", r)
	}
	w.wantNothingToClaim(t)
	w.pass(pipelines.FileReadFresh)
	w.heard(t)
	busy := w.mustAskRead(t, "payments", "")
	if !busy.Connected {
		t.Error("the Station is not called connected")
	}
	item, fence := w.fix.ClaimQueued(t, w.station)
	w.readOver(t, busy.ID)
	w.readOver(t, busy.ID)
	if r := w.fileRead(t, "payments", busy.ID); r.Code != pipelines.CodeNotTaken {
		t.Errorf("with a Station that is busy: %+v", r)
	}
	if _, err := w.report(t, item, readResult(fence, commented)); err == nil {
		t.Error("a report after the read was given up is taken")
	}
	w.pass(pipelines.FileReadFresh)
	lost := w.mustAskRead(t, "payments", "")
	raw := []byte(`{"v":1,"kind":"` + pipelines.KindPlanItem + `","subject":"` + lost.ID.String() + `","attempt":3,"fence":3}`)
	for range 2 {
		if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error { return w.flights.PlanLost(ctx, u, raw) }); err != nil {
			t.Fatal(err)
		}
	}
	if r := w.fileRead(t, "payments", lost.ID); r.Code != pipelines.CodeStationLost {
		t.Errorf("after the Station was lost: %+v", r)
	}
	w.pass(5*time.Minute + time.Second)
	if r := w.mustAskRead(t, "payments", "release/1"); r.Connected {
		t.Error("a Station not heard of for five minutes is called connected")
	}
}

// A read is found under its own pipeline only: who may see one pipeline learns nothing of the reads of another.
func TestAReadIsFoundUnderItsOwnPipelineOnly(t *testing.T) {
	w := newFlightWorld(t)
	w.pipeline(t, w.a, "payments")
	w.pipeline(t, w.a, "shop")
	asked := w.mustAskRead(t, "payments", "")
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
		_, err := w.flights.GetFileRead(ctx, u, "shop", asked.ID)
		return err
	}); !errors.Is(err, pipelines.ErrNoFileRead) {
		t.Errorf("a read of another pipeline: %v", err)
	}
}

// The reads that wait are bounded for an Organization, and the ended ones that are kept for a pipeline.
func TestReadsAreBounded(t *testing.T) {
	w := newFlightWorld(t)
	w.pipeline(t, w.a, "payments")
	var first uuid.UUID
	for n := range pipelines.MaxOwnFileReads {
		r := w.mustAskRead(t, "payments", fmt.Sprintf("release/%d", n))
		if n == 0 {
			first = r.ID
		}
	}
	if _, _, err := w.askRead(t, w.a, "payments", "release/more"); !refusedWith(err, pipelines.ErrFileReadLimit, "the most for one person") {
		t.Errorf("one read more of the same person: %v", err)
	}
	for n := range pipelines.MaxWaitingFileReads - pipelines.MaxOwnFileReads {
		if _, asked, err := w.askReadAs(t, uuid.New(), fmt.Sprintf("others/%d", n)); err != nil || !asked {
			t.Fatalf("a read of somebody else: %t, %v", asked, err)
		}
	}
	if _, _, err := w.askReadAs(t, uuid.New(), "release/more"); !refusedWith(err, pipelines.ErrFileReadLimit, "of the Organization") {
		t.Errorf("one read more: %v", err)
	}
	w.readOver(t, first)
	for n := range 50 {
		r := w.mustAskRead(t, "payments", fmt.Sprintf("later/%d", n))
		w.readOver(t, r.ID)
	}
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
		_, err := w.flights.GetFileRead(ctx, u, "payments", first)
		return err
	}); !errors.Is(err, pipelines.ErrNoFileRead) {
		t.Errorf("the oldest read is kept: %v", err)
	}
}

// askReadAs asks for the file of payments as the person given.
func (w *flightWorld) askReadAs(t *testing.T, who uuid.UUID, ref string) (r pipelines.FileRead, asked bool, err error) {
	t.Helper()
	err = w.units.Do(actortest.User(t.Context(), who, uuid.New()), w.a, false, func(ctx context.Context, u *work.Unit) (e error) {
		r, asked, e = w.flights.AskFileRead(ctx, u, "payments", ref)
		return e
	})
	return r, asked, err
}

// People who ask at the same moment do not pass the bound together, and those who ask for the same are given one read.
func TestReadsAskedForAtOnceAreBounded(t *testing.T) {
	w := newFlightWorld(t)
	w.pipeline(t, w.a, "payments")
	const people = pipelines.MaxWaitingFileReads + 10
	ask := func(ref func(int) string) (asked, given, refused int) {
		t.Helper()
		var mu sync.Mutex
		var all sync.WaitGroup
		for n := range people {
			all.Go(func() {
				_, isNew, err := w.askReadAs(t, uuid.New(), ref(n))
				mu.Lock()
				defer mu.Unlock()
				switch {
				case errors.Is(err, pipelines.ErrFileReadLimit):
					refused++
				case err != nil:
					t.Error(err)
				case isNew:
					asked++
				default:
					given++
				}
			})
		}
		all.Wait()
		return asked, given, refused
	}
	if asked, given, refused := ask(func(int) string { return "main" }); asked != 1 || given != people-1 || refused != 0 {
		t.Errorf("the same ref: %d asked, %d given that one, %d refused", asked, given, refused)
	}
	if asked, given, refused := ask(func(n int) string { return fmt.Sprintf("release/%d", n) }); asked != pipelines.MaxWaitingFileReads-1 || given != 0 || refused != people-asked {
		t.Errorf("other refs: %d asked, %d given another, %d refused", asked, given, refused)
	}
}

// What a read of the repository a pipeline was pointed away from says is not shown: not the ref, not the commit, not why it failed. Pointed back, it is.
func TestAReadOfTheRepositoryBeforeSaysNothingOfIt(t *testing.T) {
	w := newFlightWorld(t)
	p := w.pipeline(t, w.a, "payments")
	done := w.mustAskRead(t, "payments", "release/secret-name")
	item, fence := w.fix.ClaimQueued(t, w.station)
	if _, err := w.report(t, item, readResult(fence, commented)); err != nil {
		t.Fatal(err)
	}
	failed := w.mustAskRead(t, "payments", "release/other-name")
	item, fence = w.fix.ClaimQueued(t, w.station)
	if _, err := w.report(t, item, pipelines.PlanResult{Fence: fence, Outcome: stations.OutcomeFailed, Code: pipelines.CodeAccessRefused}); err != nil {
		t.Fatal(err)
	}
	before := []pipelines.FileRead{w.fileRead(t, "payments", done.ID), w.fileRead(t, "payments", failed.ID)}
	w.pointAt(t, "payments", "https://code.example.org/other/payments.git")
	for _, was := range before {
		if r := w.fileRead(t, "payments", was.ID); r.Ref != "" || r.Commit != "" || r.RefKind != "" || r.Status != pipelines.FileReadFailed || r.Code != pipelines.CodePipelineChanged || r.Problem == was.Problem {
			t.Errorf("the read says %+v", r)
		}
	}
	w.pointAt(t, "payments", p.RepositoryURL)
	for _, was := range before {
		if r := w.fileRead(t, "payments", was.ID); r.Ref != was.Ref || r.Commit != was.Commit || r.Code != was.Code || r.Problem != was.Problem {
			t.Errorf("pointed back, the read says %+v, want %+v", r, was)
		}
	}
}

// pointAt changes the address a pipeline reads its file from.
func (w *flightWorld) pointAt(t *testing.T, name, address string) {
	t.Helper()
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		p, err := w.records.Find(ctx, u, name)
		if err != nil {
			return err
		}
		_, err = w.records.Update(ctx, u, p.ID, p.Version, pipelines.Change{RepositoryURL: &address})
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// The file of the repository a pipeline was pointed away from is not shown as its own, neither the newest nor that of a Flight, whether a Flight or
// a read brought it; pointed back, it is.
func TestAFileOfTheRepositoryBeforeIsNotShown(t *testing.T) {
	w := newFlightWorld(t)
	p := w.pipeline(t, w.a, "payments")
	f := w.readAt(t, "payments", "", reads(commented))
	w.mustAskRead(t, "payments", "release/1")
	item, fence := w.fix.ClaimQueued(t, w.station)
	w.heldPlanOf(t, item, fence)
	if _, err := w.report(t, item, readResult(fence, commented)); err != nil {
		t.Fatal(err)
	}
	shown := func(want bool) {
		t.Helper()
		for _, c := range []struct {
			ref    string
			number int64
		}{{}, {ref: "main"}, {ref: "release/1"}, {number: f.Number}} {
			file, err := w.fileOf(t, w.a, "payments", c.ref, c.number)
			if want && (err != nil || file.Text != commented) || !want && (!errors.Is(err, pipelines.ErrNoFile) || file.Text != "") {
				t.Errorf("%+v, shown %t: %q, %v", c, want, file.Text, err)
			}
		}
	}
	shown(true)
	w.pointAt(t, "payments", "https://code.example.org/other/payments.git")
	shown(false)
	if _, err := w.fileOf(t, w.a, "payments", "main", 0); !refusedWith(err, pipelines.ErrNoFile, "was changed") {
		t.Errorf("why there is none: %v", err)
	}
	w.pointAt(t, "payments", p.RepositoryURL)
	shown(true)
}

// A pipeline that is pointed elsewhere while a read of its file waits is not read for the one who asked before: the read ends and says so.
func TestAReadOfAPipelineThatWasPointedElsewhereEnds(t *testing.T) {
	w := newFlightWorld(t)
	w.pipeline(t, w.a, "payments")
	asked := w.mustAskRead(t, "payments", "")
	w.pointAt(t, "payments", "https://code.example.org/other/payments.git")
	item, fence := w.fix.ClaimQueued(t, w.station)
	if got := w.heldPlanOf(t, item, fence); !got.Refused || got.RepositoryURL != "" || got.Credential != nil {
		t.Errorf("the work: %+v", got)
	}
	if r := w.fileRead(t, "payments", asked.ID); r.Status != pipelines.FileReadFailed || r.Code != pipelines.CodePipelineChanged {
		t.Errorf("the read: %+v", r)
	}
	w.mustAskRead(t, "payments", "")
}

// The pool of a pipeline takes a read of its file as it takes a Flight: one that serves others is not asked, and one that came to serve only
// others before it took the read is given nothing.
func TestAReadIsHeldToWhatThePoolServes(t *testing.T) {
	w := newFlightWorld(t)
	w.pipeline(t, w.a, "payments")
	asked := w.mustAskRead(t, "payments", "")
	w.fix.Serves(t, w.pool, stationsfix.PoolServes{Repositories: []uuid.UUID{uuid.New()}})
	item, fence := w.fix.ClaimQueued(t, w.station)
	if got := w.heldPlanOf(t, item, fence); !got.Refused || got.RepositoryURL != "" {
		t.Errorf("the work: %+v", got)
	}
	if r := w.fileRead(t, "payments", asked.ID); r.Status != pipelines.FileReadFailed || r.Code != pipelines.CausePoolNotAllowed || !strings.Contains(r.Problem, "does not serve this pipeline") {
		t.Errorf("the read: %+v", r)
	}
	if _, _, err := w.askRead(t, w.a, "payments", "release/1"); !errors.Is(err, pipelines.ErrNoPool) {
		t.Errorf("asked of a pool that does not serve the pipeline: %v", err)
	}
}
