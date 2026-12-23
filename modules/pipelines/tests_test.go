package pipelines_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

const testedDefinition = head + "  build:\n    run: make\n    reports: { tests: out/junit.xml }\n"

// testsOf is what a Station says of a run with passed tests and those named.
func testsOf(passed int, named ...pipelines.TestResult) *pipelines.TestsResult {
	r := &pipelines.TestsResult{Files: 1, Passed: passed, Unsuccessful: named}
	for _, t := range named {
		switch t.Status {
		case pipelines.TestFailed:
			r.Failed++
		case pipelines.TestErrored:
			r.Errored++
		default:
			r.Passed++
			r.Flaky++
		}
	}
	r.Total = r.Passed + r.Failed + r.Errored
	r.Listed = r.Total
	return r
}

func failedTest(name string) pipelines.TestResult {
	return pipelines.TestResult{Suite: "api", Name: name, Status: pipelines.TestFailed, DurationMs: 12, Message: "want 200, got 500 in " + name}
}

// failedWith ends the step the world holds as one whose commands failed, with the tests given.
func (b *bytesWorld) failedWith(t *testing.T, tests *pipelines.TestsResult) {
	t.Helper()
	in := failResult(b.held, pipelines.CodeScriptExit)
	in.Tests = tests
	b.mustEnd(t, b.held, in)
}

// runAgain starts another Flight of the pipeline at the same commit and takes its step.
func (b *bytesWorld) runAgain(t *testing.T, name string) {
	t.Helper()
	b.flight = b.mustStart(t, b.a, name, "")
	item, fence := b.fix.ClaimQueued(t, b.station)
	if _, err := b.report(t, item, readResult(fence, testedDefinition)); err != nil {
		t.Fatal(err)
	}
	b.held = b.take(t)
	b.store.current[b.held.item] = b.held.fence
}

func (b *bytesWorld) reports(t *testing.T) (out []pipelines.TestReport) {
	t.Helper()
	if err := b.do(t, b.a, true, func(ctx context.Context, u *work.Unit) (err error) {
		out, err = b.flights.ListTests(ctx, u, b.flight.ID, "", 0, 100)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func (b *bytesWorld) flightFailures(t *testing.T, in pipelines.FlightFailures) (out []pipelines.TestFailure) {
	t.Helper()
	in.Size = 100
	if err := b.do(t, b.a, true, func(ctx context.Context, u *work.Unit) (err error) {
		out, err = b.flights.ListFlightTestFailures(ctx, u, b.flight.ID, in)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func (b *bytesWorld) failures(t *testing.T, name string, in pipelines.PipelineFailures) (out []pipelines.TestFailure) {
	t.Helper()
	in.Size = 100
	if err := b.do(t, b.a, true, func(ctx context.Context, u *work.Unit) (err error) {
		out, err = b.flights.ListTestFailures(ctx, u, name, in)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// testRows are the rows of the tests of the Flight, as the database holds them.
func (b *bytesWorld) testRows(t *testing.T) (reports []pipelinesdb.PipelinesTestReport, failures []pipelinesdb.ListFlightTestFailuresRow) {
	t.Helper()
	if err := b.do(t, b.a, true, func(ctx context.Context, u *work.Unit) (err error) {
		db := pipelinesdb.New(u.Tx())
		if reports, err = db.ListTestReports(ctx, pipelinesdb.ListTestReportsParams{OrgID: u.Organization(), FlightID: b.flight.ID, PageSize: 10}); err != nil {
			return err
		}
		failures, err = db.ListFlightTestFailures(ctx, pipelinesdb.ListFlightTestFailuresParams{OrgID: u.Organization(), FlightID: b.flight.ID, PageSize: 10})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return reports, failures
}

func (b *bytesWorld) openTests(t *testing.T, scope tenancy.Scope, id uuid.UUID) (string, api.FileInfo, error) {
	t.Helper()
	var file api.File
	if err := b.do(t, scope, true, func(ctx context.Context, u *work.Unit) (err error) {
		file, err = b.flights.TestsFile(ctx, u, b.flight.ID, id)
		return err
	}); err != nil {
		return "", api.FileInfo{}, err
	}
	rc, info, err := file.Open(t.Context(), api.ByteRange{})
	if err != nil {
		return "", info, err
	}
	data, err := io.ReadAll(rc)
	return string(data), info, errors.Join(err, rc.Close())
}

// The Station is told which files to read, and what it says of them is kept: the counts, each test that did not succeed with its message, and the
// list of all of them to download.
func TestTheTestsOfAStepAreKeptWithItsResult(t *testing.T) {
	b := newBytesWorldOf(t, "payments", testedDefinition)
	if got := b.held.work.Tests; len(got) != 1 || got[0] != "out/junit.xml" {
		t.Fatalf("the Station is told to read %v", got)
	}
	list := b.store.put(b.held.item, b.held.fence, pipelines.WriteTests, newObject("{}\n{}\n", true))
	tests := testsOf(3, failedTest("writes"), pipelines.TestResult{Suite: "api", Name: "reads", Status: pipelines.TestErrored})
	tests.DurationMs = 40
	b.failedWith(t, tests)
	got := b.reports(t)
	if len(got) != 1 {
		t.Fatalf("%d reports, want 1", len(got))
	}
	r := got[0]
	checkTheReport(t, r)
	named := b.flightFailures(t, pipelines.FlightFailures{})
	if len(named) != 2 || named[0].Name != "writes" || named[0].Message != "want 200, got 500 in writes" || named[0].IsFlaky || named[0].Attempt != 1 || named[1].Status != pipelines.TestErrored {
		t.Errorf("the tests that did not succeed: %+v", named)
	}
	if text, info, err := b.openTests(t, b.a, r.ID); err != nil || text != "{}\n{}\n" || info.Name != "build-tests.jsonl" {
		t.Errorf("the list: %q %+v %v", text, info, err)
	}
	if _, kept := b.store.objects[list]; !kept || len(b.store.released) != 0 {
		t.Errorf("the list was let go of: %v", b.store.released)
	}
}

// checkTheReport checks the report of the step that three tests passed in, one failed and one could not run.
func checkTheReport(t *testing.T, r pipelines.TestReport) {
	t.Helper()
	if r.Step != "build" || r.Attempt != 1 || r.Commit != testCommit || !r.HasList || r.Bytes != 6 {
		t.Errorf("the report: %+v", r)
	}
	c := r.Counts
	if counts := fmt.Sprint(c.Files, c.Total, c.Passed, c.Failed, c.Errored, c.DurationMs); counts != "1 5 3 1 1 40" {
		t.Errorf("the counts: %s of %+v", counts, c)
	}
}

// The message of a test is the output of the customer's code: the database holds it sealed.
func TestTheMessageOfATestIsSealedInTheDatabase(t *testing.T) {
	b := newBytesWorldOf(t, "payments", testedDefinition)
	b.failedWith(t, testsOf(0, failedTest("writes")))
	_, rows := b.testRows(t)
	if len(rows) != 1 || len(rows[0].MessageSealed.Bytes()) < 62 || strings.Contains(string(rows[0].MessageSealed.Bytes()), "want 200") {
		t.Errorf("the stored rows: %+v", rows)
	}
}

// A test that failed and also passed at the same commit is flaky, whichever of the two came first; one that failed both times is not.
func TestATestThatFailedAndPassedAtTheSameCommitIsFlaky(t *testing.T) {
	for name, runs := range map[string][]*pipelines.TestsResult{
		"failed first": {testsOf(2, failedTest("writes"), failedTest("always")), testsOf(3, failedTest("always"))},
		"passed first": {testsOf(3, failedTest("always")), testsOf(2, failedTest("writes"), failedTest("always"))},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBytesWorldOf(t, "payments", testedDefinition)
			b.failedWith(t, runs[0])
			b.runAgain(t, "payments")
			b.failedWith(t, runs[1])
			all := b.failures(t, "payments", pipelines.PipelineFailures{})
			if len(all) != 3 {
				t.Fatalf("%d failures, want 3: %+v", len(all), all)
			}
			for _, f := range all {
				if f.IsFlaky != (f.Name == "writes") {
					t.Errorf("%s of Flight %d: flaky is %t", f.Name, f.FlightNumber, f.IsFlaky)
				}
			}
			if only := b.failures(t, "payments", pipelines.PipelineFailures{OnlyFlaky: true}); len(only) != 1 || only[0].Name != "writes" {
				t.Errorf("only the flaky ones: %+v", only)
			}
		})
	}
}

// A run that does not say how a test ended is no proof that it passed: one that read a file in part, ran fewer tests, or skipped more.
func TestARunThatDoesNotSayHowATestEndedMakesNoneFlaky(t *testing.T) {
	inPart := testsOf(3)
	inPart.Problems = []pipelines.ReportProblem{{Path: "out/b.xml", Text: "is not whole"}}
	skipped := testsOf(2)
	skipped.Skipped, skipped.Total, skipped.Listed = 1, 3, 3
	for name, second := range map[string]*pipelines.TestsResult{"read in part": inPart, "fewer tests": testsOf(2), "skipped more": skipped} {
		t.Run(name, func(t *testing.T) {
			b := newBytesWorldOf(t, "payments", testedDefinition)
			b.failedWith(t, testsOf(2, failedTest("writes")))
			b.runAgain(t, "payments")
			b.failedWith(t, second)
			if got := b.failures(t, "payments", pipelines.PipelineFailures{}); len(got) != 1 || got[0].IsFlaky {
				t.Errorf("the failure: %+v", got)
			}
		})
	}
}

// The failures of a pipeline are read newest first, by the key of one test, and by a text of the suite or the name.
func TestTheFailuresOfAPipelineAreFoundByTestAndByText(t *testing.T) {
	b := newBytesWorldOf(t, "payments", testedDefinition)
	b.failedWith(t, testsOf(0, failedTest("writes"), failedTest("Reads all")))
	b.runAgain(t, "payments")
	b.failedWith(t, testsOf(1, failedTest("writes")))
	all := b.failures(t, "payments", pipelines.PipelineFailures{})
	if len(all) != 3 || all[0].FlightNumber != 2 || all[0].Name != "writes" || all[0].Ref != "main" {
		t.Fatalf("all failures: %+v", all)
	}
	if one := b.failures(t, "payments", pipelines.PipelineFailures{Key: all[0].Key}); len(one) != 2 || one[1].FlightNumber != 1 || one[1].Name != "writes" {
		t.Errorf("the history of one test: %+v", one)
	}
	if text := b.failures(t, "payments", pipelines.PipelineFailures{Holds: "api reads"}); len(text) != 1 || text[0].Name != "Reads all" {
		t.Errorf("by a text: %+v", text)
	}
	if next := b.failures(t, "payments", pipelines.PipelineFailures{Before: all[0].ID}); len(next) != 2 || next[0].ID != all[1].ID {
		t.Errorf("the next page: %+v", next)
	}
	if none := b.flightFailures(t, pipelines.FlightFailures{Step: "deploy"}); len(none) != 0 {
		t.Errorf("the tests of another step: %+v", none)
	}
}

// What a Station says of tests is not trusted: counts that do not add up and a status that is none are not kept, and text is cut and cleaned. The step
// ends as its commands did all the same, with a sentence in place of its tests.
func TestWhatAStationSaysOfTestsIsChecked(t *testing.T) {
	off, negative, crowd, status := testsOf(1), testsOf(1), testsOf(1), testsOf(1, failedTest("writes"))
	off.Total = 7
	negative.Passed, negative.Failed, negative.Listed = 2, -1, 0
	crowd.Unsuccessful = []pipelines.TestResult{failedTest("writes")}
	status.Unsuccessful[0].Status = "broken"
	for name, tests := range map[string]*pipelines.TestsResult{"counts": off, "a negative count": negative, "more named than failed": crowd, "a status": status} {
		t.Run(name, func(t *testing.T) {
			b := newBytesWorldOf(t, "payments", testedDefinition)
			b.store.put(b.held.item, b.held.fence, pipelines.WriteTests, newObject("{}\n", true))
			in := okResult(b.held)
			in.Tests = tests
			b.mustEnd(t, b.held, in)
			b.wantSucceeded(t, b.flight.ID)
			got := b.reports(t)
			if len(got) != 1 || got[0].Counts.Total != 0 || got[0].Counts.Listed != 0 || len(got[0].Problems) != 1 || !strings.Contains(got[0].Problems[0].Text, "does not fit together") {
				t.Errorf("the tests of the step: %+v", got)
			}
			if failed := b.flightFailures(t, pipelines.FlightFailures{}); len(failed) != 0 {
				t.Errorf("tests are named: %+v", failed)
			}
		})
	}
	b := newBytesWorldOf(t, "payments", testedDefinition)
	long := failedTest("a\x1b[31mred")
	long.Suite, long.Message = strings.Repeat("é", 900), "one\ntwo\x00"
	b.failedWith(t, testsOf(0, long))
	got := b.flightFailures(t, pipelines.FlightFailures{})
	if len(got) != 1 || strings.ContainsAny(got[0].Name+got[0].Message, "\x1b\x00") || got[0].Suite != strings.Repeat("é", 500) || !strings.HasPrefix(got[0].Message, "one\ntwo") {
		t.Errorf("the text that is kept: %+v", got)
	}
}

// A step that names test results and has none says so on the Flight: its Station is older and does not read them, or no file matched. Its outcome
// stays the one of its commands.
func TestAStepWithoutTheTestsItNamesSaysSoOnTheFlight(t *testing.T) {
	for name, c := range map[string]struct {
		tests *pipelines.TestsResult
		want  string
	}{
		"an older Station": {nil, "runs an older version that does not read them"},
		"no file":          {&pipelines.TestsResult{}, "wrote no file that matches reports.tests"},
		"no file read":     {&pipelines.TestsResult{Problems: []pipelines.ReportProblem{{Path: "out/junit.xml", Text: "is not a test report"}}}, "could be read"},
		"tests":            {testsOf(1), ""},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBytesWorldOf(t, "payments", testedDefinition)
			in := okResult(b.held)
			in.Tests = c.tests
			b.mustEnd(t, b.held, in)
			b.wantSucceeded(t, b.flight.ID)
			said := ""
			for _, p := range b.flightOf(t, b.flight.ID).Problems {
				said += p.Message
			}
			if c.want == "" && said != "" || !strings.Contains(said, c.want) {
				t.Errorf("the Flight says %q, want %q", said, c.want)
			}
		})
	}
}

// A repeat that takes a step over shows its tests, and a purge lets go of the stored list once.
func TestAStepThatIsTakenOverShowsItsTestsAndThePurgeLetsGoOfTheListOnce(t *testing.T) {
	b := newBytesWorldOf(t, "payments", testedDefinition+"  deploy: {run: make, needs: build}\n")
	b.records.WithBytes(b.store, b.queued)
	list := b.store.put(b.held.item, b.held.fence, pipelines.WriteTests, newObject("{}\n", true))
	in := okResult(b.held)
	flaky := pipelines.TestResult{Suite: "api", Name: "slow", Status: pipelines.TestPassed}
	in.Tests = testsOf(1, flaky)
	b.mustEnd(t, b.held, in)
	b.runs(t, 1, "deploy")
	b.flight = b.mustRerun(t, b.flight.ID, pipelines.RerunSelection{Failed: true})
	b.runs(t, 1)
	shown := b.reports(t)
	if len(shown) != 1 || shown[0].Counts.Total != 2 || shown[0].Counts.Flaky != 1 || !shown[0].HasList {
		t.Fatalf("the report of the repeat: %+v", shown)
	}
	if named := b.flightFailures(t, pipelines.FlightFailures{}); len(named) != 1 || named[0].Name != "slow" || !named[0].IsFlaky || named[0].FlightID != b.flight.ID {
		t.Errorf("the tests of the repeat: %+v", named)
	}
	if text, _, err := b.openTests(t, b.a, shown[0].ID); err != nil || text != "{}\n" {
		t.Errorf("the list of the repeat: %q %v", text, err)
	}
	p := b.trash(t, "payments")
	if err := b.purge(t, p, "payments"); err != nil {
		t.Fatal(err)
	}
	b.drain(t, p.ID, 100)
	if times := len(b.store.released) - len(slices.DeleteFunc(slices.Clone(b.store.released), func(id uuid.UUID) bool { return id == list })); times != 1 {
		t.Errorf("the list was let go of %d times, want 1", times)
	}
	if reports, rows := b.testRows(t); len(reports)+len(rows) != 0 {
		t.Errorf("%d reports and %d tests are left", len(reports), len(rows))
	}
}

// The tests of a Flight are not there for another Organization, and a list whose lifetime ended is not offered.
func TestTheTestsOfAFlightAreItsOrganizationsAndAListThatIsGoneIsNotOffered(t *testing.T) {
	b := newBytesWorldOf(t, "payments", testedDefinition)
	list := b.store.put(b.held.item, b.held.fence, pipelines.WriteTests, newObject("{}\n", true))
	b.failedWith(t, testsOf(1, failedTest("writes")))
	id := b.reports(t)[0].ID
	if _, _, err := b.openTests(t, b.b, id); !errors.Is(err, pipelines.ErrNoFlight) {
		t.Errorf("another Organization: %v", err)
	}
	if _, _, err := b.openTests(t, b.a, uuid.New()); !errors.Is(err, pipelines.ErrNoTests) {
		t.Errorf("a report that is none: %v", err)
	}
	delete(b.store.objects, list)
	if got := b.reports(t); len(got) != 1 || got[0].HasList || got[0].Counts.Failed != 1 {
		t.Errorf("the report without its list: %+v", got)
	}
	if _, _, err := b.openTests(t, b.a, id); !errors.Is(err, pipelines.ErrNoTests) {
		t.Errorf("a list that is gone: %v", err)
	}
}

// Each attempt of a step has its report, and a test that failed in one and passed in the next is flaky.
func TestATestThatPassesWhenTheStepIsRetriedIsFlaky(t *testing.T) {
	const source = head + "  build:\n    run: make\n    retry: 1\n    reports: { tests: out/junit.xml }\n"
	b := newBytesWorldOf(t, "payments", source)
	b.failedWith(t, testsOf(2, failedTest("writes")))
	b.held = b.take(t)
	in := okResult(b.held)
	in.Tests = testsOf(3)
	b.mustEnd(t, b.held, in)
	if got := b.reports(t); len(got) != 2 || got[0].Attempt != 1 || got[0].Counts.Failed != 1 || got[1].Attempt != 2 || got[1].Counts.Failed != 0 {
		t.Errorf("the reports of the attempts: %+v", got)
	}
	if got := b.flightFailures(t, pipelines.FlightFailures{}); len(got) != 1 || !got[0].IsFlaky || got[0].Attempt != 1 {
		t.Errorf("the test that failed first: %+v", got)
	}
}

// A step that was canceled while it ran keeps the tests it had written, which prove nothing about those that are missing.
func TestACanceledStepKeepsItsTests(t *testing.T) {
	b := newBytesWorldOf(t, "payments", testedDefinition)
	if _, err := b.cancel(t, person, b.flight.ID, ""); err != nil {
		t.Fatal(err)
	}
	in := failResult(b.held, pipelines.CodeCanceled)
	in.Tests = testsOf(1, failedTest("writes"))
	b.mustEnd(t, b.held, in)
	if got := b.reports(t); len(got) != 1 || got[0].Counts.Total != 2 {
		t.Errorf("the report of a canceled step: %+v", got)
	}
	if reports, _ := b.testRows(t); len(reports) != 1 || reports[0].IsComplete {
		t.Errorf("a canceled step is said to have run every test: %+v", reports)
	}
}

// A step that names no test results keeps none, whatever its Station sends.
func TestTestsOfAStepThatNamesNoneAreNotKept(t *testing.T) {
	b := newBytesWorldOf(t, "payments", head+"  build: {run: make}\n")
	b.failedWith(t, testsOf(1, failedTest("writes")))
	if got := b.reports(t); len(got) != 0 {
		t.Errorf("reports of a step that names none: %+v", got)
	}
}
