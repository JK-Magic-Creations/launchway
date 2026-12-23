package pipelines

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/definition"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// The tests of a step. The Station reads the result files the definition names (reports.tests) and says with the step's result how many tests ended
// each way and which did not simply pass; the list of every test is one stored object, written like an artifact. This module keeps the counts and
// a row for each test that did not simply pass. What a report says never changes the outcome of the step: its commands decide that.

const (
	testFailuresTable = "pipelines.test_failures"
	testMessageColumn = "message_sealed"
	// The bounds of what a Station sends of one test; the contract holds the number of them.
	maxTestText    = 1000
	maxTestFile    = 500
	maxTestVariant = 100
	maxTestMessage = 2000
	// codeTestsNotRead is the code of the problem of a step whose tests are not known.
	codeTestsNotRead definition.Code = "tests_not_read"
)

// The statuses of a test that did not simply pass.
const (
	TestFailed  = "failed"
	TestErrored = "errored"
	// TestPassed is of a test that passed when its tool tried it again.
	TestPassed = "passed"
)

// ErrNoTests says the Flight has no such test report, or its list was not kept.
var ErrNoTests = errors.New("pipelines: the Flight has no such list of tests")

// messageSealer is what the module uses of the kernel's sealer (Kit.Sealer).
type messageSealer interface {
	SealIn(ctx context.Context, u *work.Unit, table, column string, row uuid.UUID, plaintext []byte) ([]byte, error)
	OpenIn(ctx context.Context, u *work.Unit, table, column string, row uuid.UUID, stored []byte) ([]byte, error)
	WarmIn(ctx context.Context, u *work.Unit) error
}

// TestsResult is what a Station says the test result files of a step hold.
type TestsResult struct {
	Files        int             `json:"files"`
	Total        int             `json:"total"`
	Passed       int             `json:"passed"`
	Failed       int             `json:"failed"`
	Errored      int             `json:"errored"`
	Skipped      int             `json:"skipped"`
	Flaky        int             `json:"flaky"`
	DurationMs   int64           `json:"duration_ms"`
	Listed       int             `json:"listed"`
	Unsuccessful []TestResult    `json:"unsuccessful,omitempty"`
	Problems     []ReportProblem `json:"problems,omitempty"`
}

// TestResult is a test that did not simply pass, as a Station says it.
type TestResult struct {
	Suite      string `json:"suite"`
	Name       string `json:"name"`
	File       string `json:"file,omitempty"`
	Variant    string `json:"variant,omitempty"`
	Status     string `json:"status"`
	DurationMs int64  `json:"duration_ms"`
	Message    string `json:"message,omitempty"`
}

// ReportProblem is a result file that could not be read, or not whole, and why. The path is empty for what is said of all of them.
type ReportProblem struct {
	Path string `json:"path"`
	Text string `json:"text"`
}

// check refuses counts that do not add up and a status that is none.
func (r *TestsResult) check() error {
	if r == nil {
		return nil
	}
	if r.Total != r.Passed+r.Failed+r.Errored+r.Skipped || r.Flaky > r.Passed || r.Listed > r.Total || min(r.Passed, r.Failed, r.Errored, r.Skipped, r.Flaky, r.Listed, r.Files) < 0 || r.DurationMs < 0 {
		return refuse(ErrInvalid, "the counts of the tests do not add up")
	}
	if len(r.Unsuccessful) > r.Failed+r.Errored+r.Flaky {
		return refuse(ErrInvalid, "more tests are named than did not succeed")
	}
	for _, t := range r.Unsuccessful {
		if t.Status != TestFailed && t.Status != TestErrored && t.Status != TestPassed {
			return refuse(ErrInvalid, "the status of a test that did not simply pass is failed, errored or passed")
		}
	}
	return nil
}

// usable is the tests of a result, or in place of a list the server cannot use one that only says so: the step ended as its Station says, whatever is
// wrong with the list.
func (r *TestsResult) usable() *TestsResult {
	if err := r.check(); err != nil {
		return &TestsResult{Problems: []ReportProblem{{Text: "The tests of the step were not kept, because what its Station sent of them does not fit together: " + detailOf(err) + "."}}}
	}
	return r
}

// complete says that a test the result does not name succeeded or was skipped: every file was read whole, the commands came to their end, and every
// test that did not succeed is named.
func (r *TestsResult) complete(code string) bool {
	return r.Files > 0 && len(r.Problems) == 0 && len(r.Unsuccessful) == r.Failed+r.Errored+r.Flaky && (code == CodeStepOk || code == CodeScriptExit)
}

// testKey is the same for the same test in every run.
func testKey(t TestResult) string {
	h := sha256.New()
	for _, s := range []string{t.Suite, t.Name, t.File, t.Variant} {
		h.Write(append(strconv.AppendInt(nil, int64(len(s)), 10), ':')) // with its length: two parts never read as one
		h.Write([]byte(s))
	}
	return hex.EncodeToString(h.Sum(nil)[:16])
}

// boundText is text of a Station with nothing in it but characters to show, cut to at most n bytes.
func boundText(s string, n int) string {
	s = plainText(s)
	if len(s) <= n {
		return s
	}
	cut := 0
	for i := range s {
		if i > n {
			break
		}
		cut = i
	}
	return s[:cut]
}

func bounded(t TestResult) TestResult {
	t.Suite, t.Name = boundText(t.Suite, maxTestText), boundText(t.Name, maxTestText)
	t.File, t.Variant = boundText(t.File, maxTestFile), boundText(t.Variant, maxTestVariant)
	t.Message, t.DurationMs = boundText(t.Message, maxTestMessage), max(t.DurationMs, 0)
	if t.Name == "" {
		t.Name = "(no name)"
	}
	return t
}

// keepTests notes what the tests of an attempt say, in the unit that finishes it, and marks which failures at this commit are flaky. list is the
// object of the list the Station wrote; when it is kept it is added to those the attempt keeps.
func (f *Flights) keepTests(ctx context.Context, u *work.Unit, s stepOf, list uuid.UUID, in StepResult, kept map[uuid.UUID]bool) error {
	if in.Tests == nil || len(s.tests()) == 0 {
		return nil
	}
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	r := in.Tests
	for i := range r.Problems {
		r.Problems[i] = ReportProblem{Path: boundText(r.Problems[i].Path, maxTestText), Text: boundText(r.Problems[i].Text, maxTestFile)}
	}
	problems, err := json.Marshal(append([]ReportProblem{}, r.Problems...))
	if err != nil {
		return err
	}
	params := pipelinesdb.InsertTestReportParams{
		OrgID: u.Organization(), ID: id, AttemptID: s.attempt.ID, Files: clampInt32(int64(r.Files)), Total: clampInt32(int64(r.Total)), Passed: clampInt32(int64(r.Passed)),
		Failed: clampInt32(int64(r.Failed)), Errored: clampInt32(int64(r.Errored)), Skipped: clampInt32(int64(r.Skipped)), Flaky: clampInt32(int64(r.Flaky)),
		DurationMs: r.DurationMs, IsComplete: r.complete(in.Code), Problems: problems,
	}
	if s.hasPart {
		digest := digestOf(s.part.Items)
		params.ItemsKey = &digest
	}
	size, ok, err := f.listOfTests(ctx, u, list)
	if err != nil {
		return err
	}
	if ok {
		params.ObjectID, params.Bytes, params.Listed = &list, size, clampInt32(int64(r.Listed))
		kept[list] = true
	}
	db := pipelinesdb.New(u.Tx())
	row, err := db.InsertTestReport(ctx, params)
	if err != nil {
		return fmt.Errorf("the tests of a step: %w", err)
	}
	if err = f.keepFailures(ctx, u, id, r.Unsuccessful); err != nil {
		return err
	}
	_, err = db.MarkFlakyTests(ctx, pipelinesdb.MarkFlakyTestsParams{OrgID: u.Organization(), PipelineID: row.PipelineID, Revision: row.Revision, Step: row.Step})
	return err
}

// listOfTests says how long the stored list is, and whether there is one that the Station ended.
func (f *Flights) listOfTests(ctx context.Context, u *work.Unit, list uuid.UUID) (size int64, ok bool, err error) {
	if list == uuid.Nil {
		return 0, false, nil
	}
	rd, err := f.blobs.Read(ctx, u, list)
	if errors.Is(err, blob.ErrNotFound) {
		return 0, false, nil
	}
	if err != nil || !rd.State().Final {
		return 0, false, err
	}
	return rd.State().Size, true, nil
}

// keepFailures makes the rows of the tests that did not simply pass.
func (f *Flights) keepFailures(ctx context.Context, u *work.Unit, report uuid.UUID, tests []TestResult) error {
	if len(tests) == 0 {
		return nil
	}
	if f.sealer == nil {
		return errNoSealer
	}
	db := pipelinesdb.New(u.Tx())
	for _, t := range tests {
		t = bounded(t)
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		sealed, err := f.sealer.SealIn(ctx, u, testFailuresTable, testMessageColumn, id, []byte(t.Message))
		if err != nil {
			return err
		}
		message, err := module.ParseSealed(sealed)
		if err != nil {
			return err
		}
		if _, err = db.InsertTestFailure(ctx, pipelinesdb.InsertTestFailureParams{
			OrgID: u.Organization(), ReportID: report, ID: id, TestKey: testKey(t), Suite: t.Suite, Name: t.Name, File: t.File, Variant: t.Variant,
			Status: t.Status, DurationMs: t.DurationMs, MessageSealed: message, IsFlaky: t.Status == TestPassed,
		}); err != nil {
			return err
		}
	}
	return nil
}

var errNoSealer = errors.New("pipelines: the module was given no key service for the messages of tests")

// tests are the patterns of the test result files the step names.
func (s stepOf) tests() []string {
	if r := s.step().Reports; r != nil && r.Tests != nil {
		return r.Tests.Paths
	}
	return nil
}

// testsNotRead is the problem of a step that names test results and has none: no file matched, or its Station does not read them. A step that did not
// come to run its commands says why it failed, and nothing of its tests.
func testsNotRead(s stepOf, in StepResult) (definition.Problem, bool) {
	p := definition.Problem{Severity: definition.SeverityWarning, Code: codeTestsNotRead}
	switch {
	case in.Idle || len(s.tests()) == 0 || in.Code != CodeStepOk && in.Code != CodeScriptExit:
		return p, false
	case in.Tests == nil:
		p.Message = fmt.Sprintf("The test results of step %q were not read: its Station runs an older version that does not read them. Update the Station.", s.attempt.Step)
	case in.Tests.Files == 0 && len(in.Tests.Problems) == 0:
		p.Message = fmt.Sprintf("Step %q names test results, and wrote no file that matches reports.tests.", s.attempt.Step)
	case in.Tests.Files == 0:
		p.Message = fmt.Sprintf("No test result file of step %q could be read. The tests of the step say why.", s.attempt.Step)
	default:
		return p, false
	}
	return p, true
}

// TestReport is how the tests of an attempt ended.
type TestReport struct {
	ID       uuid.UUID
	Step     string
	Attempt  int
	Commit   string
	Counts   TestsResult
	Problems []ReportProblem
	// HasList says the list of all tests can be downloaded, and Bytes how long it is.
	HasList   bool
	Bytes     int64
	CreatedAt time.Time
}

func reportOf(r pipelinesdb.PipelinesTestReport) (TestReport, error) {
	out := TestReport{
		ID: r.ID, Step: r.Step, Attempt: int(r.Attempt), Commit: r.Revision, HasList: r.ObjectID != nil, Bytes: r.Bytes, CreatedAt: r.CreatedAt,
		Counts: TestsResult{
			Files: int(r.Files), Total: int(r.Total), Passed: int(r.Passed), Failed: int(r.Failed), Errored: int(r.Errored), Skipped: int(r.Skipped), Flaky: int(r.Flaky),
			DurationMs: r.DurationMs, Listed: int(r.Listed),
		},
	}
	if err := json.Unmarshal(r.Problems, &out.Problems); err != nil {
		return out, fmt.Errorf("the problems of a test report: %w", err)
	}
	return out, nil
}

// ListTests is a page of the test reports of a Flight, by step and attempt after the place given.
func (f *Flights) ListTests(ctx context.Context, u *work.Unit, flightID uuid.UUID, afterStep string, afterAttempt, size int32) ([]TestReport, error) {
	if _, err := f.GetFlight(ctx, u, flightID); err != nil {
		return nil, err
	}
	rows, err := pipelinesdb.New(u.Tx()).ListTestReports(ctx, pipelinesdb.ListTestReportsParams{
		OrgID: u.Organization(), FlightID: flightID, AfterStep: afterStep, AfterAttempt: afterAttempt, PageSize: size,
	})
	if err != nil {
		return nil, err
	}
	out := make([]TestReport, 0, len(rows))
	for _, r := range rows {
		report, rerr := reportOf(r)
		if rerr != nil {
			return nil, rerr
		}
		if f.blobs != nil && r.ObjectID != nil {
			if _, rerr = f.blobs.Read(ctx, u, *r.ObjectID); errors.Is(rerr, blob.ErrNotFound) || module.IsQuarantined(rerr) {
				report.HasList = false // its lifetime ended
			} else if rerr != nil {
				return nil, rerr
			}
		}
		out = append(out, report)
	}
	return out, nil
}

// TestFailure is a test that did not simply pass: where it ran, and what it said.
type TestFailure struct {
	TestResult

	ID       uuid.UUID
	Key      string
	FlightID uuid.UUID
	Step     string
	// Attempt is the try of the step in the list of a Flight; zero in the list of a pipeline.
	Attempt int
	// FlightNumber and Ref are of the Flight, in the list of a pipeline.
	FlightNumber int64
	Ref          string
	Commit       string
	// IsFlaky says the test also passed at the same commit.
	IsFlaky   bool
	CreatedAt time.Time
}

func (f *Flights) failureOf(ctx context.Context, u *work.Unit, t pipelinesdb.PipelinesTestFailure) (TestFailure, error) {
	if f.sealer == nil {
		return TestFailure{}, errNoSealer
	}
	message, err := f.sealer.OpenIn(ctx, u, testFailuresTable, testMessageColumn, t.ID, t.MessageSealed.Bytes())
	if err != nil {
		return TestFailure{}, err
	}
	return TestFailure{
		TestResult: TestResult{Suite: t.Suite, Name: t.Name, File: t.File, Variant: t.Variant, Status: t.Status, DurationMs: t.DurationMs, Message: string(message)},
		ID:         t.ID, Key: t.TestKey, FlightID: t.FlightID, Step: t.Step, Commit: t.Revision, IsFlaky: t.IsFlaky, CreatedAt: t.CreatedAt,
	}, nil
}

// FlightFailures is what a page of the tests of a Flight that did not simply pass asks for: the step, or all of them, and the place it follows.
type FlightFailures struct {
	Step         string
	AfterStep    string
	AfterAttempt int32
	AfterID      uuid.UUID
	Size         int32
}

// ListFlightTestFailures is a page of the tests of a Flight that did not simply pass, by step, attempt and place in the report.
func (f *Flights) ListFlightTestFailures(ctx context.Context, u *work.Unit, flightID uuid.UUID, in FlightFailures) ([]TestFailure, error) {
	if _, err := f.GetFlight(ctx, u, flightID); err != nil {
		return nil, err
	}
	rows, err := pipelinesdb.New(u.Tx()).ListFlightTestFailures(ctx, pipelinesdb.ListFlightTestFailuresParams{
		OrgID: u.Organization(), FlightID: flightID, OnlyStep: in.Step, AfterStep: in.AfterStep, AfterAttempt: in.AfterAttempt, AfterID: in.AfterID, PageSize: in.Size,
	})
	if err != nil {
		return nil, err
	}
	out := make([]TestFailure, 0, len(rows))
	for _, r := range rows {
		t, terr := f.failureOf(ctx, u, pipelinesdb.PipelinesTestFailure{
			ID: r.ID, FlightID: r.FlightID, Step: r.Step, Revision: r.Revision, TestKey: r.TestKey, Suite: r.Suite, Name: r.Name, File: r.File, Variant: r.Variant,
			Status: r.Status, DurationMs: r.DurationMs, MessageSealed: r.MessageSealed, IsFlaky: r.IsFlaky, CreatedAt: r.CreatedAt,
		})
		if terr != nil {
			return nil, terr
		}
		t.Step, t.Attempt, t.FlightID = r.ShownStep, int(r.ShownAttempt), flightID
		out = append(out, t)
	}
	return out, nil
}

// PipelineFailures is what a page of the tests of a pipeline that did not simply pass asks for: one test by its key, those whose suite or name holds
// a text, only the flaky ones, and the id it goes on before.
type PipelineFailures struct {
	Key, Holds string
	OnlyFlaky  bool
	Before     uuid.UUID
	Size       int32
}

// ListTestFailures is a page of the tests of a live pipeline that did not simply pass, newest first.
func (f *Flights) ListTestFailures(ctx context.Context, u *work.Unit, pipeline string, in PipelineFailures) ([]TestFailure, error) {
	p, err := f.records.Find(ctx, u, pipeline)
	if err != nil {
		return nil, err
	}
	if in.Before == uuid.Nil {
		in.Before = uuid.Max
	}
	rows, err := pipelinesdb.New(u.Tx()).ListTestFailures(ctx, pipelinesdb.ListTestFailuresParams{
		OrgID: u.Organization(), PipelineID: p.ID, BeforeID: in.Before, TestKey: in.Key, Holds: in.Holds, OnlyFlaky: in.OnlyFlaky, PageSize: in.Size,
	})
	if err != nil {
		return nil, err
	}
	out := make([]TestFailure, 0, len(rows))
	for _, r := range rows {
		t, terr := f.failureOf(ctx, u, pipelinesdb.PipelinesTestFailure{
			ID: r.ID, FlightID: r.FlightID, Step: r.Step, Revision: r.Revision, TestKey: r.TestKey, Suite: r.Suite, Name: r.Name, File: r.File, Variant: r.Variant,
			Status: r.Status, DurationMs: r.DurationMs, MessageSealed: r.MessageSealed, IsFlaky: r.IsFlaky, CreatedAt: r.CreatedAt,
		})
		if terr != nil {
			return nil, terr
		}
		t.FlightNumber, t.Ref = r.FlightNumber, r.FlightRef
		out = append(out, t)
	}
	return out, nil
}

// TestsFile decides, in the unit, the download of the list of all tests of a report, one line of JSON for each, and gives the file the server
// streams after it.
func (f *Flights) TestsFile(ctx context.Context, u *work.Unit, flightID, id uuid.UUID) (api.File, error) {
	if _, err := f.GetFlight(ctx, u, flightID); err != nil {
		return api.File{}, err
	}
	row, err := pipelinesdb.New(u.Tx()).GetTestReport(ctx, pipelinesdb.GetTestReportParams{OrgID: u.Organization(), FlightID: flightID, ID: id})
	if err != nil {
		if tenancy.IsNoRows(err) {
			err = ErrNoTests
		}
		return api.File{}, err
	}
	if f.blobs == nil || row.ObjectID == nil {
		return api.File{}, ErrNoTests
	}
	return f.storedFile(ctx, u, *row.ObjectID, row.Step+"-tests.jsonl", ErrNoTests)
}
