package pipelines_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
)

func (w *flightWorld) rerun(t *testing.T, id uuid.UUID, sel pipelines.RerunSelection) (f pipelines.Flight, err error) {
	t.Helper()
	err = w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) (e error) {
		f, e = w.flights.Rerun(ctx, u, id, sel)
		return e
	})
	return f, err
}

func (w *flightWorld) mustRerun(t *testing.T, id uuid.UUID, sel pipelines.RerunSelection) pipelines.Flight {
	t.Helper()
	f, err := w.rerun(t, id, sel)
	if err != nil {
		t.Fatalf("run %s again: %v", id, err)
	}
	return f
}

// factsIn are the facts of an entry by name.
func factsIn(t *testing.T, row entry.Row) (facts map[string]any) {
	t.Helper()
	if err := json.Unmarshal(row.Facts, &facts); err != nil {
		t.Fatal(err)
	}
	return facts
}

func (w *flightWorld) planRerun(t *testing.T, id uuid.UUID, sel pipelines.RerunSelection) (p pipelines.RerunPlan, err error) {
	t.Helper()
	err = w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) (e error) {
		p, e = w.flights.PlanRerun(ctx, u, id, sel)
		return e
	})
	return p, err
}

// runs has the Station run the steps that are given to it until none is left, each to success but for those named, and says which ran.
func (w *flightWorld) runs(t *testing.T, steps int, failing ...string) []string {
	t.Helper()
	var ran []string
	for range steps {
		h := w.take(t)
		in := okResult(h)
		if slices.Contains(failing, h.work.Step) {
			in = failResult(h, pipelines.CodeScriptExit)
		}
		w.mustEnd(t, h, in)
		ran = append(ran, h.work.Step)
	}
	w.wantNothingToClaim(t)
	return ran
}

// wantTaken checks which steps a Flight took over, from which Flight, and that they succeeded; every other step is its own.
func (w *flightWorld) wantTaken(t *testing.T, id uuid.UUID, from map[string]int64) {
	t.Helper()
	for name, s := range w.stepsOf(t, id) {
		number, taken := from[name]
		switch {
		case taken != (s.TakenFrom != nil):
			t.Errorf("the step %s was taken over from %+v, want %v", name, s.TakenFrom, taken)
		case taken && (s.TakenFrom.Number != number || s.Status != flight.StepSucceeded || s.FinishedAt == nil || s.ImageDigest != testDigest):
			t.Errorf("the step %s that was taken over: %+v from %+v, want one that succeeded in Flight %d", name, s, s.TakenFrom, number)
		}
	}
}

// wantPlan checks which steps the plan of a repeat runs, and the numbers of the Flights the others are taken over from, all of them succeeded.
func (w *flightWorld) wantPlan(t *testing.T, id uuid.UUID, sel pipelines.RerunSelection, runs []string, from map[string]int64) {
	t.Helper()
	p, err := w.planRerun(t, id, sel)
	got := map[string]int64{}
	for _, s := range p.Taken {
		if got[s.Step] = s.From.Number; s.Status != flight.StepSucceeded {
			t.Errorf("the plan takes over %s, which is %s", s.Step, s.Status)
		}
	}
	if err != nil || !slices.Equal(p.Runs, runs) || !maps.Equal(got, from) || p.ReadsDefinition {
		t.Fatalf("the plan: %+v, %v, want %v to run and %v taken over", p, err, runs, from)
	}
}

func (w *flightWorld) wantSucceeded(t *testing.T, id uuid.UUID) {
	t.Helper()
	if got := w.flightOf(t, id); got.Status != flight.Succeeded {
		t.Errorf("Flight %d ended %s", got.Number, got.Status)
	}
}

// refusedWith says whether the error is for the reason, with a sentence that holds the words when there are any.
func refusedWith(err, reason error, words string) bool {
	var r *pipelines.Refusal
	return errors.Is(err, reason) && (words == "" || errors.As(err, &r) && strings.Contains(r.Detail, words))
}

// A Flight that ended runs again as a Flight of its own: with the next number, for the same ref and commit, started by the one who asks. No
// Station reads the definition again, and each step runs in the image it ran in before, by its digest. The first Flight stays as it was.
func TestAFlightRunsAgainAtTheSameCommitInTheSameImages(t *testing.T) {
	w := newFlightWorld(t)
	first := w.planFlight(t, "payments", chain)
	w.runs(t, 3)
	again := w.mustRerun(t, first.ID, pipelines.RerunSelection{})
	if again.Number != 2 || again.Status != flight.Queued || again.WaitReason != flight.WaitNoStation || again.Commit != testCommit || again.Ref != first.Ref || again.StartedBy != person || again.Event != pipelines.EventManual {
		t.Errorf("the repeat: %+v", again)
	}
	h := w.take(t)
	if h.work.Step != "a" || h.work.Commit != testCommit || h.work.Image.Digest != testDigest || h.work.Image.Ref != "registry.example/tool@"+testDigest {
		t.Errorf("the first step of the repeat: %+v", h.work)
	}
	w.mustEnd(t, h, okResult(h))
	if ran := w.runs(t, 2); !slices.Equal(ran, []string{"b", "c"}) {
		t.Errorf("the repeat ran %v after its first step", ran)
	}
	w.wantTaken(t, again.ID, nil)
	w.wantSucceeded(t, again.ID)
	w.wantRepeatOf(t, again, first.ID)
}

// wantRepeatOf checks that a Flight names the first Flight of its pipeline as the one it repeats, on its row and in the trail, and that the
// first is as it was.
func (w *flightWorld) wantRepeatOf(t *testing.T, again pipelines.Flight, first uuid.UUID) {
	t.Helper()
	if again.RerunOf == nil || *again.RerunOf != (pipelines.FlightRef{ID: first, Number: 1}) || again.DefinitionID != w.flightOf(t, first).DefinitionID {
		t.Errorf("the repeat names %+v", again.RerunOf)
	}
	if got := w.flightOf(t, first); got.Number != 1 || got.Status != flight.Succeeded || got.RerunOf != nil {
		t.Errorf("the first Flight: %+v", got)
	}
	started := w.entriesOf(pipelines.KindFlightStarted)
	if len(started) != 2 {
		t.Fatalf("%d entries of a start, want 2", len(started))
	}
	facts := factsIn(t, started[1])
	if facts["rerun_of"] != first.String() || facts["taken_over"] != float64(0) {
		t.Errorf("the entry of the repeat: %v", facts)
	}
}

// The steps that failed run again with every step that needs one of them; the rest are taken over with how they ended, and none of them runs.
// The plan says the same before anything is started. A repeat of the repeat names the Flight a step really ran in.
func TestTheFailedStepsRunAgainAndTheRestAreTakenOver(t *testing.T) {
	w := newFlightWorld(t)
	first := w.planFlight(t, "payments", chain)
	w.runs(t, 2, "b")
	sel := pipelines.RerunSelection{Failed: true}
	w.wantPlan(t, first.ID, sel, []string{"b", "c"}, map[string]int64{"a": 1})
	if n := len(w.flightsOf(t, "payments")); n != 1 {
		t.Fatalf("a plan left %d Flights, want 1", n)
	}
	second := w.mustRerun(t, first.ID, sel)
	if ran := w.runs(t, 2, "c"); !slices.Equal(ran, []string{"b", "c"}) {
		t.Errorf("the repeat ran %v", ran)
	}
	w.wantTaken(t, second.ID, map[string]int64{"a": 1})
	w.wantPlan(t, second.ID, sel, []string{"c"}, map[string]int64{"a": 1, "b": 2})
	third := w.mustRerun(t, second.ID, sel)
	if ran := w.runs(t, 1); !slices.Equal(ran, []string{"c"}) {
		t.Errorf("the repeat of the repeat ran %v", ran)
	}
	w.wantTaken(t, third.ID, map[string]int64{"a": 1, "b": 2})
	w.wantSucceeded(t, third.ID)
	if facts := factsIn(t, w.entriesOf(pipelines.KindFlightStarted)[2]); facts["taken_over"] != float64(2) {
		t.Errorf("the entry of the last repeat: %v", facts)
	}
}

// A step that was canceled counts as one to run again, as one that failed does.
func TestACanceledFlightRunsAgainFromWhereItStopped(t *testing.T) {
	w := newFlightWorld(t)
	first := w.planFlight(t, "payments", chain)
	h := w.take(t)
	w.mustEnd(t, h, okResult(h))
	w.mustCancel(t, first.ID, "")
	again := w.mustRerun(t, first.ID, pipelines.RerunSelection{Failed: true})
	if ran := w.runs(t, 2); !slices.Equal(ran, []string{"b", "c"}) {
		t.Errorf("the repeat ran %v", ran)
	}
	w.wantTaken(t, again.ID, map[string]int64{"a": 1})
}

// Steps that are named run again with what needs them, also when nothing failed.
func TestANamedStepRunsAgainWithWhatNeedsIt(t *testing.T) {
	w := newFlightWorld(t)
	first := w.planFlight(t, "payments", diamond)
	w.runs(t, 3)
	again := w.mustRerun(t, first.ID, pipelines.RerunSelection{Steps: []string{"b"}})
	if ran := w.runs(t, 2); !slices.Equal(ran, []string{"b", "c"}) {
		t.Errorf("the repeat ran %v", ran)
	}
	w.wantTaken(t, again.ID, map[string]int64{"a": 1})
}

// What cannot run again is refused with a sentence that says why and what to do, by the plan as by the start, and nothing is started.
func TestARepeatThatCannotBeIsRefusedWithWhatToDo(t *testing.T) {
	w := newFlightWorld(t)
	p := w.planFlight(t, "payments", diamond)
	w.runs(t, 2, "a", "b")
	good := w.planFlight(t, "other", chain)
	w.runs(t, 3)
	open := w.mustStart(t, w.a, "payments", "")
	unread := w.mustStart(t, w.a, "other", "")
	w.mustCancel(t, unread.ID, "")
	started := len(w.entriesOf(pipelines.KindFlightStarted))
	for name, c := range map[string]struct {
		id   uuid.UUID
		sel  pipelines.RerunSelection
		as   error
		says string
	}{
		"no such Flight":                     {uuid.New(), pipelines.RerunSelection{}, pipelines.ErrNoFlight, ""},
		"it has not ended":                   {open.ID, pipelines.RerunSelection{}, pipelines.ErrCannotRerun, "wait for its end or cancel it"},
		"its commit is not known":            {unread.ID, pipelines.RerunSelection{}, pipelines.ErrCannotRerun, "start a new Flight on main"},
		"nothing of it failed":               {good.ID, pipelines.RerunSelection{Failed: true}, pipelines.ErrCannotRerun, "no step of Flight 1 failed"},
		"it has no such step":                {good.ID, pipelines.RerunSelection{Steps: []string{"d"}}, pipelines.ErrInvalid, `no step "d"`},
		"both":                               {good.ID, pipelines.RerunSelection{Failed: true, Steps: []string{"a"}}, pipelines.ErrInvalid, "not both"},
		"another step failed and is no part": {p.ID, pipelines.RerunSelection{Steps: []string{"a"}}, pipelines.ErrCannotRerun, `the step "b" failed`},
	} {
		_, planned := w.planRerun(t, c.id, c.sel)
		_, begun := w.rerun(t, c.id, c.sel)
		for how, err := range map[string]error{"plan": planned, "start": begun} {
			if !refusedWith(err, c.as, c.says) {
				t.Errorf("%s: the %s: %v, want %q", name, how, err, c.says)
			}
		}
	}
	if n := len(w.entriesOf(pipelines.KindFlightStarted)); n != started {
		t.Errorf("%d Flights were started by what was refused", n-started)
	}
}

// A Flight of a push that was canceled before a Station read its definition is repeated from there: the definition is read at the pushed
// commit, and what started the first Flight is what the conditions read. Its parts cannot be chosen, since it had none.
func TestAFlightWithoutADefinitionReadsItAgainAtItsCommit(t *testing.T) {
	const source = "defaults: {image: 'registry.example/tool:1'}\non: {push: {branches: ['*']}}\nsteps:\n  build: {run: make, when: {if: \"flight.event == 'push'\"}}\n"
	w := newFlightWorld(t)
	first := w.pushed(t, "refs/heads/main")
	w.mustCancel(t, first.ID, "")
	if _, err := w.rerun(t, first.ID, pipelines.RerunSelection{Failed: true}); !errors.Is(err, pipelines.ErrCannotRerun) {
		t.Errorf("the failed steps of a Flight that had none: %v", err)
	}
	p, err := w.planRerun(t, first.ID, pipelines.RerunSelection{})
	if err != nil || !p.ReadsDefinition || len(p.Runs)+len(p.Taken) != 0 {
		t.Errorf("the plan: %+v, %v", p, err)
	}
	again := w.mustRerun(t, first.ID, pipelines.RerunSelection{})
	if again.WaitReason != flight.WaitDefinitionPending || again.Event != pipelines.EventPush {
		t.Errorf("the repeat: %+v", again)
	}
	item, fence := w.fix.ClaimQueued(t, w.station)
	var plan pipelines.PlanWork
	if err := w.asStation(t, func(ctx context.Context, u *work.Unit) (e error) {
		plan, e = w.flights.HeldPlan(ctx, u, item, fence)
		return e
	}); err != nil || plan.Ref != pushB || plan.Event != pipelines.EventPush || plan.FlightRef != "refs/heads/main" {
		t.Fatalf("the plan work: %+v, %v", plan, err)
	}
	w.reportPushed(t, item, fence, source)
	h := w.take(t)
	if h.work.Step != "build" || h.work.Commit != pushB || h.work.Event != pipelines.EventPush || h.work.Ref != "refs/heads/main" {
		t.Errorf("the step: %+v", h.work)
	}
}

// A Flight that was started at a commit and canceled before its definition was read is repeated at that commit.
func TestAFlightOfACommitIsRepeatedAtTheCommit(t *testing.T) {
	w := newFlightWorld(t)
	w.pipeline(t, w.a, "payments")
	first := w.mustStart(t, w.a, "payments", testCommit)
	w.mustCancel(t, first.ID, "")
	w.mustRerun(t, first.ID, pipelines.RerunSelection{})
	item, fence := w.fix.ClaimQueued(t, w.station)
	if err := w.asStation(t, func(ctx context.Context, u *work.Unit) error {
		plan, err := w.flights.HeldPlan(ctx, u, item, fence)
		if plan.Ref != testCommit || plan.RefKind != pipelines.RefCommit {
			t.Errorf("the plan work: %+v, want the commit", plan)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// pushed is the Flight a push to a ref starts in a pipeline that is linked to a repository whose secret k it may use.
func (w *flightWorld) pushed(t *testing.T, ref string) pipelines.Flight {
	t.Helper()
	repo := w.repository("repo")
	w.linked(t, "p", repo)
	w.mustGrant(t, "vault", "k", pipelines.GrantToRepository, repo)
	if err := w.onPush(t, push(t, uuid.New(), repo, ref, pushA, pushB, nil, false)); err != nil {
		t.Fatal(err)
	}
	return w.flightsOf(t, "p")[0]
}

func (w *flightWorld) reportPushed(t *testing.T, item uuid.UUID, fence int64, source string) {
	t.Helper()
	r := readResult(fence, source)
	r.Commit, r.RefKind = pushB, pipelines.RefCommit
	if _, err := w.report(t, item, r); err != nil {
		t.Fatal(err)
	}
}

// A repeat is given the secrets of its ref only while the commit is in the history of that ref: a commit that was taken off a protected branch
// does not get the branch's secrets by a repeat, and the Flight and its steps say why. When Git does not answer nothing is started. A repeat
// none of whose steps names a secret does not ask.
func TestARepeatIsGivenSecretsOnlyWhileItsCommitIsOnItsRef(t *testing.T) {
	const source = "defaults: {image: 'registry.example/tool:1'}\non: {push: {branches: ['*']}}\nsteps:\n  deploy: {run: make, secrets: {TOKEN: {store: vault, key: k}}}\n  tell: {run: make, needs: deploy}\n"
	w := newFlightWorld(t)
	first := w.pushed(t, "refs/heads/main")
	item, fence := w.fix.ClaimQueued(t, w.station)
	w.reportPushed(t, item, fence, source)
	w.runs(t, 2)
	var key string
	for id := range w.repos.names {
		key = id.String() + " " + pushB + " refs/heads/main"
	}
	for _, gone := range []bool{false, true} {
		w.repos.gone, w.repos.asked = map[string]bool{key: gone}, nil
		again := w.mustRerun(t, first.ID, pipelines.RerunSelection{})
		asked := slices.Clone(w.repos.asked)
		h := w.take(t)
		why := map[bool]string{true: pipelines.WithheldCommit}[gone]
		if (len(h.work.Secrets) == 1) == gone || h.work.SecretsWithheld != why || again.SecretsWithheld != why || !slices.Equal(asked, []string{key}) {
			t.Errorf("the commit is gone: %v: secrets %v withheld %q, the Flight says %q, Git was asked %q", gone, h.work.Secrets, h.work.SecretsWithheld, again.SecretsWithheld, asked)
		}
		w.mustEnd(t, h, okResult(h))
		w.runs(t, 1)
	}
	w.repos.asked = nil
	if f := w.mustRerun(t, first.ID, pipelines.RerunSelection{Steps: []string{"tell"}}); f.SecretsWithheld != "" || len(w.repos.asked) != 0 {
		t.Errorf("a repeat with no secret: withheld %q, asked %v", f.SecretsWithheld, w.repos.asked)
	}
	w.runs(t, 1)
	w.repos.err = errors.New("no answer")
	flights := len(w.flightsOf(t, "p"))
	if _, err := w.rerun(t, first.ID, pipelines.RerunSelection{}); !errors.Is(err, pipelines.ErrGitSilent) || len(w.flightsOf(t, "p")) != flights {
		t.Errorf("Git does not answer: %v, %d Flights, want %d", err, len(w.flightsOf(t, "p")), flights)
	}
}

// A repeat counts among the open Flights of its pipeline like any other.
func TestARepeatIsHeldToTheLimitOfOpenFlights(t *testing.T) {
	w := newFlightWorld(t)
	first := w.planFlight(t, "payments", chain)
	w.runs(t, 3)
	if err := w.cell.SetModuleSetting(t.Context(), w.a.Organization(), pipelines.Name, pipelines.SettingMaxOpenFlights, "1"); err != nil {
		t.Fatal(err)
	}
	w.mustRerun(t, first.ID, pipelines.RerunSelection{})
	if _, err := w.rerun(t, first.ID, pipelines.RerunSelection{}); !errors.Is(err, pipelines.ErrFlightLimit) {
		t.Errorf("a second repeat at the limit of one: %v", err)
	}
}

// A step that was taken over shows its log and its artifacts, which are the ones of the Flight it ran in: they are stored once and counted
// once. When one of them is gone the step cannot be taken over, and the refusal names it.
func TestAStepThatIsTakenOverShowsItsLogAndItsArtifacts(t *testing.T) {
	b := newBytesWorldOf(t, "payments", strings.TrimSuffix(bytesDefinition, "\n")+"\n  deploy: {run: make, needs: build}\n")
	kept := b.endWithBytes(t)
	b.runs(t, 1, "deploy")
	again := b.mustRerun(t, b.flight.ID, pipelines.RerunSelection{Failed: true})
	step := b.stepsOf(t, again.ID)["build"]
	if !step.HasLog || step.LogBytes != int64(len("line one\nline two\n")) || step.Artifacts != 2 {
		t.Errorf("the step that was taken over: %+v", step)
	}
	first := b.artifacts(t)
	b.flight = again
	shown := b.artifacts(t)
	if len(shown) != 2 || shown[0].Name != "dist" || shown[0].Bytes != 4096 || shown[0].ID == first[0].ID {
		t.Fatalf("the artifacts of the repeat: %+v", shown)
	}
	if text, _, err := b.openArtifact(t, shown[0].ID, api.ByteRange{}); err != nil || len(text) != 4096 {
		t.Errorf("the artifact of the repeat: %d bytes, %v", len(text), err)
	}
	b.runs(t, 1, "deploy")
	delete(b.store.objects, kept.reports)
	if _, err := b.rerun(t, again.ID, pipelines.RerunSelection{Failed: true}); !refusedWith(err, pipelines.ErrCannotRerun, `the artifact "reports" of the step "build" is no longer kept`) {
		t.Errorf("a step whose artifact is gone: %v", err)
	}
}

// When the pipeline is removed for good, what a repeat took over is let go of once, as the Flight it ran in holds it.
func TestThePurgeLetsGoOfWhatWasTakenOverOnce(t *testing.T) {
	b := newBytesWorldOf(t, "payments", strings.TrimSuffix(bytesDefinition, "\n")+"\n  deploy: {run: make, needs: build}\n")
	b.records.WithBytes(b.store, b.queued)
	kept := b.endWithBytes(t)
	b.runs(t, 1, "deploy")
	b.mustRerun(t, b.flight.ID, pipelines.RerunSelection{Failed: true})
	b.runs(t, 1)
	p := b.trash(t, "payments")
	if err := b.purge(t, p, "payments"); err != nil {
		t.Fatal(err)
	}
	b.drain(t, p.ID, 100)
	times := map[uuid.UUID]int{}
	for _, id := range b.store.released {
		times[id]++
	}
	if len(times) != 3 || len(b.store.released) != 3 || times[kept.dist] != 1 || times[kept.reports] != 1 {
		t.Errorf("let go of %v, want the log and the two artifacts once each", times)
	}
	if n := b.rowsOf(t, p.ID); n != 0 {
		t.Errorf("%d rows are left", n)
	}
}

// part is the object a field of an answer holds, or none.
func part(body map[string]any, name string) map[string]any {
	if m, ok := body[name].(map[string]any); ok {
		return m
	}
	return nil
}

// Over the wire: who may start a Flight may repeat one. The plan is read, the repeat is made at an address of its own and says that it is a
// repeat of the first, and the first names it.
func TestAFlightIsRepeatedOverTheWire(t *testing.T) {
	s := newFlightServer(t)
	s.pipeline(t, "payments", s.pool)
	started, _ := s.send(t, "owner", "POST", "/pipelines/payments/flights", `{"ref":"`+testCommit+`"}`)
	first := field(started.body, "id")
	at := "/flights/" + first
	if got, _ := s.send(t, "owner", "POST", at+"/rerun", `{}`); got.status != 409 || !strings.Contains(field(got.body, "detail"), "Flight 1 has not ended") {
		t.Errorf("a repeat of an open Flight: %d %v", got.status, got.body)
	}
	s.send(t, "owner", "POST", at+"/cancel", `{}`)
	for _, c := range []struct {
		method, path, body string
		want               int
	}{{"POST", at + "/rerun", `{}`, 404}, {"GET", at + "/rerun-plan", "", 404}} {
		if got, _ := s.send(t, "maintainer", c.method, c.path, c.body); got.status != c.want {
			t.Errorf("%s %s of who may not start a Flight: %d %v", c.method, c.path, got.status, got.body)
		}
	}
	if got, _ := s.send(t, "owner", "GET", at+"/rerun-plan?steps=a,b", ""); got.status != 409 || !strings.Contains(field(got.body, "detail"), "ended before it had steps") {
		t.Errorf("a plan of parts of a Flight that had none: %d %v", got.status, got.body)
	}
	plan, _ := s.send(t, "owner", "GET", at+"/rerun-plan", "")
	if plan.status != 200 || field(part(plan.body, "rerun_of"), "id") != first || field(plan.body, "secrets_withheld") != pipelines.WithheldUnlinked {
		t.Errorf("the plan: %d %v", plan.status, plan.body)
	}
	made, head := s.send(t, "owner", "POST", at+"/rerun", `{}`)
	says := []string{field(part(made.body, "rerun_of"), "id"), field(made.body, "trigger"), field(made.body, "event")}
	if made.status != 201 || !slices.Equal(says, []string{first, "rerun", "manual"}) || !strings.HasSuffix(head.Get("Location"), field(made.body, "id")) {
		t.Errorf("the repeat: %d %v at %q", made.status, made.body, head.Get("Location"))
	}
	read, _ := s.send(t, "owner", "GET", at, "")
	if all := fmt.Sprint(read.body["reruns"]); strings.Count(all, "number:") != 1 || !strings.Contains(all, field(made.body, "id")) {
		t.Errorf("the first Flight names %v", read.body["reruns"])
	}
}

// stopped runs one step of a Flight and has it end with a status after it was asked to stop, by a cancel or at its timeout.
func (w *flightWorld) stopped(t *testing.T, code string, exit int) (first pipelines.Flight) {
	t.Helper()
	first = w.planFlight(t, "payments", chain)
	h := w.take(t)
	w.mustEnd(t, h, okResult(h))
	h = w.take(t)
	in := failResult(h, code)
	if code == pipelines.CodeCanceled {
		w.mustCancel(t, first.ID, "")
		in = stoppedResult(h)
	}
	in.ExitCode = &exit
	w.mustEnd(t, h, in)
	if s := w.stepsOf(t, first.ID)["b"]; s.ExitCode == nil || *s.ExitCode != exit || s.Status == flight.StepSucceeded {
		t.Fatalf("the step that was stopped: %+v", s)
	}
	return first
}

// A step that ended with 0 after it was asked to stop did not succeed: the failed steps include it, and the plan says so in words. A person who
// knows that its work was done names the steps to run without it, and it is taken over as done, with what stopped it.
func TestAStepThatEndedWithZeroAfterItWasStoppedIsRunAgainUnlessAPersonKnowsBetter(t *testing.T) {
	for _, code := range []string{pipelines.CodeCanceled, pipelines.CodeTimeout} {
		t.Run(code, func(t *testing.T) {
			w := newFlightWorld(t)
			first := w.stopped(t, code, 0)
			p, err := w.planRerun(t, first.ID, pipelines.RerunSelection{Failed: true})
			if err != nil || !slices.Equal(p.Runs, []string{"b", "c"}) || len(p.Notes) != 1 || !strings.Contains(p.Notes[0], `"b" ended with 0 after it was asked to stop`) || !strings.Contains(p.Notes[0], "it runs again") {
				t.Fatalf("the plan of the failed steps: %+v, %v", p, err)
			}
			p, err = w.planRerun(t, first.ID, pipelines.RerunSelection{Steps: []string{"c"}})
			if err != nil || !slices.Equal(p.Runs, []string{"c"}) || len(p.Notes) != 1 || !strings.Contains(p.Notes[0], "taken over as done") {
				t.Fatalf("the plan without the step: %+v, %v", p, err)
			}
			again := w.mustRerun(t, first.ID, pipelines.RerunSelection{Steps: []string{"c"}})
			if ran := w.runs(t, 1); !slices.Equal(ran, []string{"c"}) {
				t.Errorf("the repeat ran %v", ran)
			}
			w.wantSucceeded(t, again.ID)
			if s := w.stepsOf(t, again.ID)["b"]; s.Status != flight.StepSucceeded || s.Cause != code || s.TakenFrom == nil {
				t.Errorf("the step taken over: %+v", s)
			}
		})
	}
}

// A step that ended with another status after it was asked to stop cannot be left out, whoever asks.
func TestAStoppedStepThatDidNotEndWithZeroIsNotTakenOver(t *testing.T) {
	for _, code := range []string{pipelines.CodeCanceled, pipelines.CodeTimeout} {
		w := newFlightWorld(t)
		first := w.stopped(t, code, 143)
		if p, err := w.planRerun(t, first.ID, pipelines.RerunSelection{Steps: []string{"c"}}); !refusedWith(err, pipelines.ErrCannotRerun, `the step "b"`) {
			t.Errorf("%s: the plan without the step: %+v, %v", code, p, err)
		}
		if p, err := w.planRerun(t, first.ID, pipelines.RerunSelection{Failed: true}); err != nil || len(p.Notes) != 0 {
			t.Errorf("%s: the plan of the failed steps: %+v, %v", code, p, err)
		}
	}
}

// A repeat of a push whose Flight ended before its definition was read is held to the on.push of the definition, as the first would have been: a
// push the file does not want is not run as one.
func TestARepeatThatReadsTheDefinitionRunsOnlyAPushTheFileWants(t *testing.T) {
	const steps = "defaults: {image: 'registry.example/tool:1'}\nsteps:\n  build: {run: make}\n"
	for on, wanted := range map[string]bool{
		"":                                false,
		"on: {push: {branches: [other]}}": false,
		"on: {push: {tags: ['*']}}":       false,
		"on: {push: {branches: [main]}}":  true,
		"on: {push: {branches: [main], paths: ['docs/**']}}": true,
	} {
		w := newFlightWorld(t)
		first := w.pushed(t, "refs/heads/main")
		w.mustCancel(t, first.ID, "")
		again := w.mustRerun(t, first.ID, pipelines.RerunSelection{})
		item, fence := w.fix.ClaimQueued(t, w.station)
		w.reportPushed(t, item, fence, on+"\n"+steps)
		if f := w.flightOf(t, again.ID); (f.Status == flight.Running || f.Status == flight.Queued) != wanted || (f.Cause == pipelines.CauseNotTriggered) == wanted {
			t.Errorf("%q: the repeat is %s with the cause %q, wanted %v", on, f.Status, f.Cause, wanted)
		}
	}
}

// Hours can lie between the start of a repeat and a step of it: when the step is read Git is asked again, and a commit that was taken off its ref
// meanwhile gets no secret. While Git does not answer the step is not begun, so a Station can read it later.
func TestAStepOfARepeatIsGivenSecretsOnlyWhileItsCommitIsStillOnItsRef(t *testing.T) {
	const source = "defaults: {image: 'registry.example/tool:1'}\non: {push: {branches: ['*']}}\nsteps:\n  build: {run: make}\n  deploy: {run: make, needs: build, secrets: {TOKEN: {store: vault, key: k}}}\n"
	w := newFlightWorld(t)
	first := w.pushed(t, "refs/heads/main")
	item, fence := w.fix.ClaimQueued(t, w.station)
	w.reportPushed(t, item, fence, source)
	w.runs(t, 2)
	if f := w.mustRerun(t, first.ID, pipelines.RerunSelection{}); f.SecretsWithheld != "" {
		t.Fatalf("the repeat starts without secrets: %q", f.SecretsWithheld)
	}
	w.repos.asked = nil
	h := w.take(t)
	w.mustEnd(t, h, okResult(h))
	if len(w.repos.asked) != 0 {
		t.Errorf("Git was asked %q for a step without a secret", w.repos.asked)
	}
	item, fence = w.fix.ClaimQueued(t, w.station)
	read := func() (got pipelines.StepWork, err error) {
		err = w.asStation(t, func(ctx context.Context, u *work.Unit) (e error) {
			got, e = w.flights.HeldStep(ctx, u, item, fence)
			return e
		})
		return got, err
	}
	w.repos.silent = errors.New("no answer")
	if got, err := read(); !errors.Is(err, pipelines.ErrGitSilent) {
		t.Fatalf("Git does not answer: %+v, %v", got, err)
	}
	w.repos.silent = nil
	for id := range w.repos.names {
		w.repos.gone = map[string]bool{id.String() + " " + pushB + " refs/heads/main": true}
	}
	got, err := read()
	if err != nil || len(got.Secrets) != 0 || got.SecretsWithheld != pipelines.WithheldCommit || len(got.Withheld) != 1 || got.Withheld[0].Name != "TOKEN" {
		t.Errorf("the commit was taken off its ref: %+v, %v", got, err)
	}
	if rows := w.entriesOf(pipelines.KindSecretWithheld); len(rows) != 1 {
		t.Errorf("%d entries of secrets withheld, want 1", len(rows))
	}
}

// A repeated attempt can begin hours after the Flight did as well: its commit is asked for again, and the first attempt's is not.
func TestARepeatedAttemptIsGivenSecretsOnlyWhileItsCommitIsStillOnItsRef(t *testing.T) {
	const source = "defaults: {image: 'registry.example/tool:1'}\non: {push: {branches: ['*']}}\nsteps:\n  deploy: {run: make, retry: 2, secrets: {TOKEN: {store: vault, key: k}}}\n"
	w := newFlightWorld(t)
	w.pushed(t, "refs/heads/main")
	item, fence := w.fix.ClaimQueued(t, w.station)
	w.reportPushed(t, item, fence, source)
	w.repos.asked = nil
	h := w.take(t)
	if len(h.work.Secrets) != 1 || len(w.repos.asked) != 0 {
		t.Fatalf("the first attempt has %d secrets, and Git was asked %q", len(h.work.Secrets), w.repos.asked)
	}
	w.mustEnd(t, h, failResult(h, pipelines.CodeScriptExit))
	h = w.take(t)
	if h.work.Attempt != 2 || len(h.work.Secrets) != 1 || len(w.repos.asked) == 0 {
		t.Fatalf("attempt %d has %d secrets, and Git was asked %q", h.work.Attempt, len(h.work.Secrets), w.repos.asked)
	}
	w.mustEnd(t, h, failResult(h, pipelines.CodeScriptExit))
	for id := range w.repos.names {
		w.repos.gone = map[string]bool{id.String() + " " + pushB + " refs/heads/main": true}
	}
	if h = w.take(t); h.work.Attempt != 3 || len(h.work.Secrets) != 0 || h.work.SecretsWithheld != pipelines.WithheldCommit {
		t.Errorf("the commit was taken off its ref: %+v", h.work)
	}
}

// ownLedger answers what the kit of the module answers (module.Kit.Migrated), from the database of the test.
type ownLedger struct{}

func (ownLedger) Migrated(ctx context.Context, u *work.Unit, name string) (bool, error) {
	return work.Migrated(ctx, u, pipelines.Name, name)
}

// No Flight is run again, and no plan of it is given, while servers of the older build may run: until the operator has run the removing
// migrations. The answer says what to wait for and what to do meanwhile.
func TestNoFlightIsRunAgainBeforeTheOlderBuildIsGone(t *testing.T) {
	man := pipelines.Module{}.Manifest()
	source := wall.SourceOf(man.Name, wall.Migrations{FS: man.Migrations.FS, Dir: man.Migrations.Dir})
	for _, held := range []string{"contract_reruns", "contract_validate_reruns", ""} {
		size := wall.Pool{}
		if held != "" {
			size.Database = testlib.DatabaseURLAwaiting(t, man.Name, held, source)
		}
		s := newFlightServerOn(t, pipelines.Module{}, size, func(tenancy.Scope) api.UnitAuthorizer { return flightRoles })
		s.pipeline(t, "payments", s.pool)
		started, _ := s.send(t, "owner", "POST", "/pipelines/payments/flights", `{"ref":"`+testCommit+`"}`)
		at := "/flights/" + field(started.body, "id")
		s.send(t, "owner", "POST", at+"/cancel", `{}`)
		plan, _ := s.send(t, "owner", "GET", at+"/rerun-plan", "")
		made, _ := s.send(t, "owner", "POST", at+"/rerun", `{}`)
		if held == "" {
			if plan.status != 200 || made.status != 201 {
				t.Errorf("nothing held: the plan %d %v, the repeat %d %v", plan.status, plan.body, made.status, made.body)
			}
			continue
		}
		for what, got := range map[string]answer{"the plan": plan, "the repeat": made} {
			if says := field(got.body, "detail"); got.status != 409 || !strings.Contains(says, "removing migrations") || !strings.Contains(says, "start a new Flight") {
				t.Errorf("%s held: %s: %d %v", held, what, got.status, got.body)
			}
		}
		all, _ := s.send(t, "owner", "GET", "/pipelines/payments/flights", "")
		if items, is := all.body["items"].([]any); !is || len(items) != 1 {
			t.Errorf("%s held: the Flights are %v, want the first alone", held, all.body)
		}
	}
}
