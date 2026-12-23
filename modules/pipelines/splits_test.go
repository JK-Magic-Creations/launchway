package pipelines_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/definition"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
)

// divided is a step in as many parts as split says, and one that needs all of them.
func divided(split string) string {
	return head + "  test:\n    run: xargs go test\n    list: go list ./...\n    split: " + split +
		"\n    retry: {times: 1, on: [infrastructure]}\n    reports: { tests: tests.json }\n  after: {run: make after, needs: test}\n"
}

var fivePackages = []string{"m/a", "m/b", "m/c", "m/d", "m/e"}

func (w *flightWorld) divide(t *testing.T, h held, items []string) (s pipelines.Share, err error) {
	t.Helper()
	err = w.asStation(t, func(ctx context.Context, u *work.Unit) (e error) {
		s, e = w.flights.DivideStep(ctx, u, h.item, h.fence, items)
		return e
	})
	return s, err
}

func (w *flightWorld) mustDivide(t *testing.T, h held, items []string) pipelines.Share {
	t.Helper()
	s, err := w.divide(t, h, items)
	if err != nil {
		t.Fatalf("divide %s: %v", h.work.Step, err)
	}
	return s
}

// runParts has the Station run n parts with the list given, each item taking what ms says, and answers what each part was given.
func (w *flightWorld) runParts(t *testing.T, n int, items []string, ms map[string]int64) map[string][]string {
	t.Helper()
	given := map[string][]string{}
	for range n {
		h := w.take(t)
		s := w.mustDivide(t, h, items)
		in := okResult(h)
		in.Tests = testsOf(1)
		if in.Idle = len(s.Items) == 0; !in.Idle {
			for _, i := range s.Items {
				took, ok := ms[i]
				if !ok {
					took = -1
				}
				in.ItemTimes = append(in.ItemTimes, took)
			}
		}
		w.mustEnd(t, h, in)
		given[h.work.Step] = s.Items
	}
	return given
}

// planAgain starts another Flight of a pipeline that is there, with the file given.
func (w *flightWorld) planAgain(t *testing.T, name, src string) pipelines.Flight {
	t.Helper()
	f := w.mustStart(t, w.a, name, "")
	item, fence := w.fix.ClaimQueued(t, w.station)
	if _, err := w.report(t, item, readResult(fence, src)); err != nil {
		t.Fatal(err)
	}
	return f
}

func (w *flightWorld) splitOf(t *testing.T, id uuid.UUID) (v pipelines.SplitView) {
	t.Helper()
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
		all, err := w.flights.FlightSplits(ctx, u, id)
		if err == nil && len(all) != 1 {
			err = fmt.Errorf("%d divided steps, want 1", len(all))
		}
		if err == nil {
			v = all[0]
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return v
}

// Each part is given its own items, every item goes to exactly one, and what needs the step waits for all of them.
func TestADividedStepRunsEveryItemInExactlyOnePart(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", divided("3"))
	if steps := w.stepsOf(t, f.ID); len(steps) != 4 || steps["test.3"].Status != flight.StepQueued || steps["after"].Status != flight.StepPending {
		t.Fatalf("the steps: %+v", steps)
	}
	given := w.runParts(t, 3, fivePackages, nil)
	var all []string
	for _, items := range given {
		all = append(all, items...)
	}
	slices.Sort(all)
	if !slices.Equal(all, fivePackages) || len(given) != 3 {
		t.Errorf("the parts were given %v", given)
	}
	if h := w.take(t); h.work.Step != "after" || h.work.Split != nil {
		t.Errorf("after the parts comes %+v", h.work)
	} else {
		w.mustEnd(t, h, okResult(h))
	}
	w.wantSucceeded(t, f.ID)
	if rows := w.entriesOf(pipelines.KindStepDivided); len(rows) != 1 || factsIn(t, rows[0])["dealt_by"] != pipelines.DealtByName {
		t.Errorf("%d entries of the division", len(rows))
	}
	if got := w.flightOf(t, f.ID); len(got.Problems) != 1 || got.Problems[0].Code != "dealt_by_name" {
		t.Errorf("the Flight says %+v", got.Problems)
	}
}

// A Station is told which part it runs and what lists the items; its variables name the step of the file and the part.
func TestAPartIsToldWhatItIs(t *testing.T) {
	w := newFlightWorld(t)
	w.planFlight(t, "payments", divided("2"))
	h := w.take(t)
	if s := h.work.Split; s == nil || s.List != "go list ./..." || s.Parts != 2 || h.work.Step != fmt.Sprintf("test.%d", s.Part) {
		t.Fatalf("the work: %+v", h.work)
	}
	if env := h.work.Env; env["LAUNCHWAY_STEP"] != "test" || env["LAUNCHWAY_PARTS"] != "2" || "test."+env["LAUNCHWAY_PART"] != h.work.Step {
		t.Errorf("the variables: %v", env)
	}
}

// The items are dealt by how long they took in the runs before, and one nobody timed counts as the average of the others.
func TestTheItemsAreDealtByTheTimesOfEarlierRuns(t *testing.T) {
	w := newFlightWorld(t)
	w.planFlight(t, "payments", divided("2"))
	w.runParts(t, 2, fivePackages[:4], map[string]int64{"m/a": 90_000, "m/b": 10_000, "m/c": 20_000, "m/d": 40_000})
	w.take(t)
	f := w.planAgain(t, "payments", divided("2"))
	given := w.runParts(t, 2, fivePackages, nil) // m/e is new: it counts 40 seconds
	if got := fmt.Sprint(given["test.1"], given["test.2"]); got != "[m/a m/b] [m/c m/d m/e]" {
		t.Errorf("dealt %s", got)
	}
	v := w.splitOf(t, f.ID)
	if v.DealtBy != pipelines.DealtByTime || v.Items != 5 || v.ExpectedMs == nil || *v.ExpectedMs != 100_000 || len(v.Parts) != 2 || *v.Parts[1].ExpectedMs != 100_000 || v.SlowestPart == 0 || v.Status != flight.StepSucceeded {
		t.Errorf("the Flight shows %+v", v)
	}
	if got := w.flightOf(t, f.ID); len(got.Problems) != 0 {
		t.Errorf("the Flight says %+v", got.Problems)
	}
}

// With a time the past decides how many parts there are, never more than max and never more than there are items.
func TestATimeDecidesHowManyPartsThereAre(t *testing.T) {
	w := newFlightWorld(t)
	src := divided("{time: 1m, max: 4}")
	f := w.planFlight(t, "payments", src)
	if n := len(w.stepsOf(t, f.ID)); n != 5 {
		t.Fatalf("%d steps without a history, want 4 parts and one more", n)
	}
	w.runParts(t, 4, fivePackages[:2], map[string]int64{"m/a": 50_000, "m/b": 45_000})
	w.take(t)
	f = w.planAgain(t, "payments", src)
	if n := len(w.stepsOf(t, f.ID)); n != 3 {
		t.Errorf("%d steps, want 2 parts for 95 seconds and one more", n)
	}
	w.runParts(t, 2, fivePackages[:2], nil)
	if v := w.splitOf(t, f.ID); v.Parts[0].Items != 1 || *v.Parts[0].ExpectedMs != 50_000 || *v.Parts[1].ExpectedMs != 45_000 || *v.ExpectedMs != 50_000 {
		t.Errorf("the Flight shows %+v", v)
	}
}

// A part whose list names other items than the first is told what differs and gets none, so that nothing is left out in silence.
func TestAPartWhoseListDiffersIsGivenNothing(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", divided("2"))
	one, two := w.take(t), w.take(t)
	first := w.mustDivide(t, one, []string{"m/b", "m/a", "", "m/b"})
	if again := w.mustDivide(t, one, []string{"m/a", "m/b"}); fmt.Sprint(again) != fmt.Sprint(first) || len(first.Items) != 1 {
		t.Errorf("the same list was answered %+v and then %+v", first, again)
	}
	got := w.mustDivide(t, two, []string{"m/a", "m/c"})
	if !got.Differs || len(got.Items) != 0 || !slices.Equal(got.Missing, []string{"m/b"}) || !slices.Equal(got.New, []string{"m/c"}) {
		t.Errorf("another list was answered %+v", got)
	}
	w.mustEnd(t, two, failResult(two, pipelines.CodeListDiffers))
	if s := w.stepsOf(t, f.ID)[two.work.Step]; s.Status != flight.StepFailed || s.Attempt != 1 {
		t.Errorf("the part is %s in attempt %d", s.Status, s.Attempt)
	}
	if p := w.flightOf(t, f.ID).Problems; !slices.ContainsFunc(p, func(x definition.Problem) bool { return string(x.Code) == pipelines.CodeListDiffers }) {
		t.Errorf("the Flight says %+v", p)
	}
}

// A part cannot succeed without its items, nor say it had none when it had, nor name a list out of bounds.
func TestAPartCannotLeaveItsItemsOut(t *testing.T) {
	w := newFlightWorld(t)
	w.planFlight(t, "payments", divided("2"))
	h := w.take(t)
	if _, err := w.endStep(t, h, okResult(h)); !errors.Is(err, pipelines.ErrInvalid) {
		t.Errorf("a success without a list: %v", err)
	}
	for name, items := range map[string][]string{
		"empty":    {},
		"no lines": {"", "  "},
		"long":     {strings.Repeat("a", pipelines.MaxItemBytes+1)},
		"two":      {"a\nb"},
		"control":  {"a\x1b[1m"},
		"too many": manyItems(pipelines.MaxSplitItems + 1),
	} {
		if _, err := w.divide(t, h, items); !errors.Is(err, pipelines.ErrInvalid) {
			t.Errorf("a list that is %s: %v", name, err)
		}
	}
	w.mustDivide(t, h, fivePackages)
	in := okResult(h)
	in.Idle = true
	if _, err := w.endStep(t, h, in); !errors.Is(err, pipelines.ErrInvalid) {
		t.Errorf("a part that says it had nothing to do: %v", err)
	}
	w.mustEnd(t, h, okResult(h))
	if _, err := w.divide(t, h, fivePackages); err == nil {
		t.Error("a part that ended is given items")
	}
}

func manyItems(n int) []string {
	out := make([]string, 0, n)
	for i := range n {
		out = append(out, fmt.Sprintf("i%d", i))
	}
	return out
}

// More parts than items: those with none are done without running.
func TestAPartWithoutItemsIsDone(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", divided("3"))
	given := w.runParts(t, 3, []string{"m/a"}, nil)
	if len(given["test.1"]) != 1 || len(given["test.2"])+len(given["test.3"]) != 0 {
		t.Errorf("given %v", given)
	}
	if v := w.splitOf(t, f.ID); v.Status != flight.StepSucceeded {
		t.Errorf("the step is %s", v.Status)
	}
}

// A list that names nothing gives no part anything, fails its part, and the Flight says why: such a step never succeeds without having run.
func TestAnEmptyListFailsTheStep(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", divided("2"))
	for range 2 {
		h := w.take(t)
		if s, err := w.divide(t, h, nil); !refusedWith(err, pipelines.ErrInvalid, "one item at least") {
			t.Fatalf("a list with nothing in it is answered %+v, %v", s, err)
		}
		idle := okResult(h)
		idle.Idle = true
		if _, err := w.endStep(t, h, idle); !errors.Is(err, pipelines.ErrInvalid) {
			t.Errorf("%s succeeds with nothing to do: %v", h.work.Step, err)
		}
		w.mustEnd(t, h, failResult(h, pipelines.CodeListEmpty))
	}
	got := w.flightOf(t, f.ID)
	if got.Status != flight.Failed || w.stepsOf(t, f.ID)["after"].Status != flight.StepSkipped {
		t.Errorf("the Flight is %s, with %+v", got.Status, w.stepsOf(t, f.ID))
	}
	if !slices.ContainsFunc(got.Problems, func(p definition.Problem) bool {
		return string(p.Code) == pipelines.CodeListEmpty && p.Path == "steps.test.list" && strings.Contains(p.Message, "named nothing")
	}) {
		t.Errorf("the Flight says %+v", got.Problems)
	}
	if v := w.splitOf(t, f.ID); v.Status != flight.StepFailed || v.DealtBy != "" {
		t.Errorf("the step shows %+v", v)
	}
}

// longList is a list of n items that is nearly as long as one may be.
func longList(prefix string) []string {
	out := make([]string, 0, pipelines.MaxSplitBytes/1000)
	for i := range pipelines.MaxSplitBytes / 1000 {
		name := fmt.Sprintf("%s%d", prefix, i)
		out = append(out, name+strings.Repeat("x", 999-len(name)))
	}
	return out
}

// The lists of all divided steps of a Flight are bounded together: the one that would pass the bound is refused as too long, and the ones before keep
// what they have. A repeat takes the divisions over with their length.
func TestTheListsOfAFlightAreBoundedTogether(t *testing.T) {
	w := newFlightWorld(t)
	const lists = pipelines.MaxFlightSplitBytes/pipelines.MaxSplitBytes + 1
	src := head
	for i := range lists {
		src += fmt.Sprintf("  t%02d: {run: xargs test, list: find, split: 2}\n", i)
	}
	f := w.planFlight(t, "payments", src)
	refused := 0
	for range 2 * lists {
		h := w.take(t)
		of, _, _ := definition.PartOf(h.work.Step)
		_, err := w.divide(t, h, longList(of))
		if err == nil {
			w.mustEnd(t, h, okResult(h))
			continue
		}
		if refused++; !refusedWith(err, pipelines.ErrListsTooLong, "8 MiB together") {
			t.Fatalf("%s: %v", h.work.Step, err)
		}
		w.mustEnd(t, h, failResult(h, pipelines.CodeListTooLong))
	}
	if refused != 2 {
		t.Errorf("%d parts were refused, want the two of the last step", refused)
	}
	if p := w.flightOf(t, f.ID).Problems; !slices.ContainsFunc(p, func(x definition.Problem) bool { return strings.Contains(x.Message, "8 MiB") }) {
		t.Errorf("the Flight says %+v", p)
	}
}

// When a Station is lost only its part is repeated, with the same items.
func TestALostStationRepeatsOnlyItsPart(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", divided("2"))
	lost, other := w.take(t), w.take(t)
	had := w.mustDivide(t, lost, fivePackages)
	w.mustDivide(t, other, fivePackages)
	if err := w.lose(t, w.lostRaw(t, w.stepsOf(t, f.ID)[lost.work.Step].ID, "")); err != nil {
		t.Fatal(err)
	}
	w.mustEnd(t, other, okResult(other))
	h := w.take(t)
	if h.work.Step != lost.work.Step || h.work.Attempt != 2 {
		t.Fatalf("repeated: %+v", h.work)
	}
	if got := w.mustDivide(t, h, fivePackages); !slices.Equal(got.Items, had.Items) {
		t.Errorf("the repeat has %v, and the part had %v", got.Items, had.Items)
	}
	w.mustEnd(t, h, okResult(h))
	if s := w.stepsOf(t, f.ID); s[other.work.Step].Attempt != 1 || s["after"].Status != flight.StepQueued {
		t.Errorf("the other part and what follows: %+v", s)
	}
}

// A repeat of the Flight keeps the division, whatever was learned meanwhile, unless a new one is asked for. One part can be repeated alone, and then
// the division cannot change.
func TestARepeatKeepsTheDivision(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", divided("2"))
	times := map[string]int64{"m/a": 90_000, "m/b": 10_000, "m/c": 20_000, "m/d": 30_000, "m/e": 30_000}
	first := w.runParts(t, 2, fivePackages, times)
	w.runs(t, 1)

	w.mustRerun(t, f.ID, pipelines.RerunSelection{Steps: []string{"test"}})
	if again := w.runParts(t, 2, fivePackages, nil); fmt.Sprint(again) != fmt.Sprint(first) {
		t.Errorf("the repeat has %v, and the first had %v", again, first)
	}
	w.runs(t, 1)

	w.mustRerun(t, f.ID, pipelines.RerunSelection{DivideAgain: true})
	if anew := w.runParts(t, 2, fivePackages, nil); fmt.Sprint(anew["test.1"]) != "[m/a]" {
		t.Errorf("divided again: %v", anew)
	}
	w.runs(t, 1)

	if _, err := w.rerun(t, f.ID, pipelines.RerunSelection{Steps: []string{"test.2"}, DivideAgain: true}); !refusedWith(err, pipelines.ErrCannotRerun, "is not divided again") {
		t.Errorf("one part alone with a new division: %v", err)
	}
	alone := w.mustRerun(t, f.ID, pipelines.RerunSelection{Steps: []string{"test.2"}})
	if got := w.runParts(t, 1, fivePackages, nil); fmt.Sprint(got) != fmt.Sprint(map[string][]string{"test.2": first["test.2"]}) {
		t.Errorf("the part alone has %v", got)
	}
	w.wantTaken(t, alone.ID, map[string]int64{"test.1": 1})
}

// The tests of the parts are shown as those of one step, by the last attempt of each.
func TestTheTestsOfThePartsAreAddedUp(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", divided("2"))
	for i := range 2 {
		h := w.take(t)
		w.mustDivide(t, h, fivePackages)
		in := okResult(h)
		in.Tests = testsOf(3 + i)
		if i == 1 {
			in = failResult(h, pipelines.CodeScriptExit)
			in.Tests = testsOf(4, failedTest("writes"))
		}
		w.mustEnd(t, h, in)
	}
	v := w.splitOf(t, f.ID)
	if v.Tests == nil || v.Tests.Total != 8 || v.Tests.Passed != 7 || v.Tests.Failed != 1 || v.Tests.Files != 2 || v.Status != flight.StepFailed {
		t.Errorf("the step shows %+v with the tests %+v", v, v.Tests)
	}
}

// What a part had to do is read in pages, with how long each item usually takes.
func TestTheItemsOfAPartAreRead(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", divided("2"))
	read := func(part int, after string, size int32) (out []pipelines.PartItem, err error) {
		err = w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) (e error) {
			out, e = w.flights.PartItems(ctx, u, f.ID, "test", part, after, size)
			return e
		})
		return out, err
	}
	if _, err := read(1, "", 10); !errors.Is(err, pipelines.ErrNoPart) {
		t.Errorf("before the list ran: %v", err)
	}
	given := w.runParts(t, 2, fivePackages, map[string]int64{"m/a": 1500})
	first := given["test.1"]
	page, err := read(1, "", 2)
	if err != nil || len(page) != 2 || page[0].Item != first[0] || page[0].UsualMs == nil || *page[0].UsualMs != 1500 || page[1].UsualMs != nil {
		t.Fatalf("the first page: %+v, %v", page, err)
	}
	if rest, rerr := read(1, page[1].Item, 2); rerr != nil || len(rest) != len(first)-2 || rest[0].Item != first[2] {
		t.Errorf("the second page: %+v, %v, of %v", rest, rerr, first)
	}
	if _, err = read(3, "", 2); !errors.Is(err, pipelines.ErrNoPart) {
		t.Errorf("a part there is not: %v", err)
	}
}

// A step has times for a bounded number of items: a list whose items are others each time pushes out the oldest, never those of the last run.
func TestTheTimesOfAStepAreBounded(t *testing.T) {
	w := newFlightWorld(t)
	src := divided("2")
	list := func(n int) []string {
		out := manyItems(pipelines.MaxSplitItems)
		for i := range out {
			out[i] = fmt.Sprintf("run%d/%s", n, out[i])
		}
		return out
	}
	timed := func(items []string) map[string]int64 {
		out := map[string]int64{}
		for _, i := range items {
			out[i] = 1000
		}
		return out
	}
	const lists = pipelines.MaxItemTimes/pipelines.MaxSplitItems + 1
	w.planFlight(t, "payments", src)
	for n := range lists {
		w.runParts(t, 2, list(n), timed(list(n)))
		w.runs(t, 1)
		w.planAgain(t, "payments", src)
	}
	dealtBy := func(n int, want string) {
		t.Helper()
		h := w.take(t)
		if s := w.mustDivide(t, h, list(n)); s.DealtBy != want {
			t.Errorf("the list of run %d is dealt by %s, want %s", n, s.DealtBy, want)
		}
		w.mustEnd(t, h, failResult(h, pipelines.CodeScriptExit))
		w.take(t)
		w.planAgain(t, "payments", src)
	}
	dealtBy(0, pipelines.DealtByName)
	dealtBy(1, pipelines.DealtByTime)
	dealtBy(lists-1, pipelines.DealtByTime)
}

// The time of an item no run saw for ninety days is forgotten with the next division of any step of the pipeline, so that a step that is gone from the
// file leaves none behind.
func TestTheTimesNobodyNeedsAreForgotten(t *testing.T) {
	w := newOutageWorld(t)
	src := divided("2")
	w.planFlight(t, "payments", src)
	w.runParts(t, 2, fivePackages, map[string]int64{"m/a": 1000})
	w.runs(t, 1)
	w.pass(91 * 24 * time.Hour)
	w.planAgain(t, "payments", strings.NewReplacer("  test:", "  other:", "needs: test", "needs: other").Replace(src))
	w.runParts(t, 2, fivePackages, nil)
	w.runs(t, 1)
	f := w.planAgain(t, "payments", src)
	w.runParts(t, 2, fivePackages, nil)
	if v := w.splitOf(t, f.ID); v.DealtBy != pipelines.DealtByName {
		t.Errorf("dealt by %s, want by name: the times are ninety days old", v.DealtBy)
	}
}
