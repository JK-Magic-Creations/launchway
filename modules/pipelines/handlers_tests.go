package pipelines

import (
	"context"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
)

// TestReportBody is how the tests of an attempt ended, as the API shows it.
type TestReportBody struct {
	ID         string          `json:"id"`
	Step       string          `json:"step"`
	Attempt    int             `json:"attempt"`
	Commit     string          `json:"commit"`
	Files      int             `json:"files"`
	Total      int             `json:"total"`
	Passed     int             `json:"passed"`
	Failed     int             `json:"failed"`
	Errored    int             `json:"errored"`
	Skipped    int             `json:"skipped"`
	Flaky      int             `json:"flaky"`
	DurationMs int64           `json:"duration_ms"`
	Listed     int             `json:"listed"`
	HasList    bool            `json:"has_list"`
	ListBytes  int64           `json:"list_bytes"`
	Problems   []ReportProblem `json:"problems"`
	CreatedAt  time.Time       `json:"created_at"`
}

// TestReportPage is a page of the test reports of a Flight.
type TestReportPage struct {
	Untrusted  bool             `json:"untrusted"`
	Source     string           `json:"source"`
	Items      []TestReportBody `json:"items"`
	NextCursor *string          `json:"next_cursor,omitempty"`
}

// TestFailureBody is a test that did not simply pass, as the API shows it.
type TestFailureBody struct {
	ID           string    `json:"id"`
	Key          string    `json:"key"`
	Suite        string    `json:"suite"`
	Name         string    `json:"name"`
	File         string    `json:"file,omitempty"`
	Variant      string    `json:"variant,omitempty"`
	Status       string    `json:"status"`
	Flaky        bool      `json:"flaky"`
	DurationMs   int64     `json:"duration_ms"`
	Message      string    `json:"message"`
	FlightID     string    `json:"flight_id"`
	FlightNumber int64     `json:"flight_number,omitempty"`
	Ref          string    `json:"ref,omitempty"`
	Commit       string    `json:"commit"`
	Step         string    `json:"step"`
	Attempt      int       `json:"attempt,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

// TestFailurePage is a page of tests that did not simply pass.
type TestFailurePage struct {
	Untrusted  bool              `json:"untrusted"`
	Source     string            `json:"source"`
	Items      []TestFailureBody `json:"items"`
	NextCursor *string           `json:"next_cursor,omitempty"`
}

func failurePageOf(rows []TestFailure, next *string) TestFailurePage {
	out := TestFailurePage{Untrusted: true, Source: UntrustedSource, Items: make([]TestFailureBody, 0, len(rows)), NextCursor: next}
	for _, t := range rows {
		out.Items = append(out.Items, TestFailureBody{
			ID: t.ID.String(), Key: t.Key, Suite: t.Suite, Name: t.Name, File: t.File, Variant: t.Variant, Status: t.Status, Flaky: t.IsFlaky, DurationMs: t.DurationMs,
			Message: t.Message, FlightID: t.FlightID.String(), FlightNumber: t.FlightNumber, Ref: t.Ref, Commit: t.Commit, Step: t.Step, Attempt: t.Attempt, CreatedAt: t.CreatedAt,
		})
	}
	return out
}

// attemptPlace reads the step and the attempt a cursor names first.
func attemptPlace(after []string) (step string, attempt int32, err error) {
	n, err := strconv.ParseInt(after[1], 10, 32)
	if err != nil || n < 1 {
		return "", 0, api.ErrCursor
	}
	return after[0], clampInt32(n), nil
}

// SEAM(repository-permissions): the listing of the tests asks for pipelines.read of the Organization; when permissions per repository arrive, it follows them.
func (h *handlers) listFlightTests(ctx context.Context, call *api.OrgCall, _ api.None) (TestReportPage, error) {
	id, err := flightID(call)
	if err != nil {
		return TestReportPage{}, err
	}
	page, err := call.Page()
	if err != nil {
		return TestReportPage{}, err
	}
	var step string
	var attempt int32
	if len(page.After) > 0 {
		if len(page.After) != 2 {
			return TestReportPage{}, api.ErrCursor
		}
		if step, attempt, err = attemptPlace(page.After); err != nil {
			return TestReportPage{}, err
		}
	}
	rows, err := h.ListTests(ctx, call.Unit, id, step, attempt, page.Fetch())
	if err != nil {
		return TestReportPage{}, flightProblem(err)
	}
	rows, next, err := api.Paginate(page, rows, func(r TestReport) []string { return []string{r.Step, strconv.Itoa(r.Attempt)} })
	out := TestReportPage{Untrusted: true, Source: UntrustedSource, Items: make([]TestReportBody, 0, len(rows)), NextCursor: next}
	for _, r := range rows {
		c := r.Counts
		out.Items = append(out.Items, TestReportBody{
			ID: r.ID.String(), Step: r.Step, Attempt: r.Attempt, Commit: r.Commit, Files: c.Files, Total: c.Total, Passed: c.Passed, Failed: c.Failed, Errored: c.Errored,
			Skipped: c.Skipped, Flaky: c.Flaky, DurationMs: c.DurationMs, Listed: c.Listed, HasList: r.HasList, ListBytes: r.Bytes, Problems: r.Problems, CreatedAt: r.CreatedAt,
		})
	}
	return out, err
}

// SEAM(repository-permissions): the listing of the tests asks for pipelines.read of the Organization; when permissions per repository arrive, it follows them.
func (h *handlers) listFlightTestFailures(ctx context.Context, call *api.OrgCall, _ api.None) (TestFailurePage, error) {
	id, err := flightID(call)
	if err != nil {
		return TestFailurePage{}, err
	}
	page, err := call.Page()
	if err != nil {
		return TestFailurePage{}, err
	}
	in := FlightFailures{Size: page.Fetch()}
	in.Step, _ = call.Query("step")
	if len(page.After) > 0 {
		if len(page.After) != 3 {
			return TestFailurePage{}, api.ErrCursor
		}
		if in.AfterStep, in.AfterAttempt, err = attemptPlace(page.After); err != nil {
			return TestFailurePage{}, err
		}
		if in.AfterID, err = uuid.Parse(page.After[2]); err != nil {
			return TestFailurePage{}, api.ErrCursor
		}
	}
	rows, err := h.ListFlightTestFailures(ctx, call.Unit, id, in)
	if err != nil {
		return TestFailurePage{}, flightProblem(err)
	}
	rows, next, err := api.Paginate(page, rows, func(t TestFailure) []string { return []string{t.Step, strconv.Itoa(t.Attempt), t.ID.String()} })
	return failurePageOf(rows, next), err
}

// SEAM(repository-permissions): the listing of the tests asks for pipelines.read of the Organization; when permissions per repository arrive, it follows them.
func (h *handlers) listTestFailures(ctx context.Context, call *api.OrgCall, _ api.None) (TestFailurePage, error) {
	page, err := call.Page()
	if err != nil {
		return TestFailurePage{}, err
	}
	in := PipelineFailures{Size: page.Fetch()}
	in.Key, _ = call.Query("test")
	in.Holds, _ = call.Query("contains")
	flaky, _ := call.Query("flaky")
	in.OnlyFlaky = flaky == "true"
	if len(page.After) > 0 {
		if in.Before, err = uuid.Parse(page.After[0]); err != nil {
			return TestFailurePage{}, api.ErrCursor
		}
	}
	rows, err := h.ListTestFailures(ctx, call.Unit, call.Path("pipeline"), in)
	if err != nil {
		return TestFailurePage{}, flightProblem(err)
	}
	rows, next, err := api.Paginate(page, rows, func(t TestFailure) []string { return []string{t.ID.String()} })
	return failurePageOf(rows, next), err
}

// SEAM(repository-permissions): the download of the tests asks for pipelines.read of the Organization; when permissions per repository arrive, it follows them.
func (h *handlers) downloadTests(ctx context.Context, call *api.OrgCall, _ api.None) (api.File, error) {
	flight, err := flightID(call)
	if err != nil {
		return api.File{}, err
	}
	id, err := uuid.Parse(call.Path("report"))
	if err != nil {
		return api.File{}, flightProblem(ErrNoTests)
	}
	file, err := h.TestsFile(ctx, call.Unit, flight, id)
	if err != nil {
		return api.File{}, flightProblem(err)
	}
	call.SetReadTarget(TargetFlight, flight)
	call.SetReadFacts(map[string]any{"filter_target": id})
	return file, nil
}
